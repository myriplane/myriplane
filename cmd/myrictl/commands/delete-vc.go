// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/myriplane/config"
	"github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	vcspec "github.com/myriplane/pkg/apispec/v1/vc"
	"github.com/myriplane/pkg/utils"
	"github.com/spf13/cobra"
	"google.golang.org/protobuf/encoding/protojson"
)

func getVcIdFromString(str string) *apiobjects.VCId {
	// Define regex to match two groups separated by a literal '.'
	re := regexp.MustCompile(`^([^\.]+)\.(.+)$`)

	// Apply regex
	matches := re.FindStringSubmatch(str)
	if len(matches) != 3 {
		ExitWithError("Invalid vc id format. Format: cluster-name.vc-name or cluster-id.vc-name", nil)
	}
	vcId := &apiobjects.VCId{}
	part1 := matches[1]
	vcId.Name = matches[2]

	// Define a case-insensitive regex for a UUID (canonical form)
	uuidRegex := regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

	// For the first part: if it is a UUID, assign to ClusterId; otherwise, to ClusterName.
	if uuidRegex.MatchString(part1) {
		vcId.ClusterUuid = part1
	} else {
		vcId.ClusterName = part1
	}

	return vcId
}

func CmdDeleteVC(cmd *cobra.Command, args []string) error {

	SetLogLevel()
	conf := config.GetCtlConfig()
	logcmd := log.GetSubLogger("vc")

	if len(args) < 1 {
		ExitWithError("Usage: delete-vc [<[cluster-name|cluster-id].[vc-name][,...]>", nil)
	}
	//	var noconfig bool
	readerr, processerr := config.GetCtlConfigStatus()
	if readerr != nil {
		ExitWithError("Config read error. Is config setup? Use init command.", readerr)
		// logcmd.Errorf("Config read error: %v", readerr)
		// fmt.Fprintf(os.Stderr, "Is a config setup? Use init.\n")
		// os.Exit(2)
		//		log.Warnf("Error reading config file: %v", readerr)
	}
	if processerr != nil {
		ExitWithError("Error processing config file", processerr)
	}

	if conf.APIUrl == "" {
		ExitWithError("Need API URL. Have your ran config?", nil)
	}

	if config.GetCtlRuntimeConfig().LoginAdmin {
		fmt.Printf("Logging in as admin\n")
	} else {
		fmt.Printf("Logging in as user\n")
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(config.GetCtlRuntimeConfig().Timeout)*time.Second)
	defer cancel()

	vcs := make([]*apiobjects.VCId, 0)
	vcidstrs := strings.Split(args[0], ",")
	for _, str := range vcidstrs {
		vcs = append(vcs, getVcIdFromString(str))
	}

	// make a reqfactory
	//	reqfactory, err := request.NewReqFactory(opts...)
	reqfactory, err := GetReqFactoryForConfig()
	if err != nil {
		err = fmt.Errorf("could not create request: %v", err)
		return err
	}

	// parse arg

	if config.GetCtlRuntimeConfig().GrpcIfPossible {
		grpcaddr := config.CtlBaseURL()
		logcmd.Debugf("Connecting to GRPC @ %s", grpcaddr)
		grpcconn, err := reqfactory.GetGRPCConn(grpcaddr)

		if err != nil {
			logcmd.Errorf("Error creating grpc connection: %v", err)
			return err
		}
		defer func() { _ = grpcconn.Close() }()

		svc := vcspec.NewVirtualClusterServiceClient(grpcconn)
		res, err := svc.DeleteVirtualClusters(ctx, &vcspec.DeleteVirtualClusterRequest{
			Vc: vcs,
		})

		if err != nil {
			ExitWithError("Error sending request", err)
		}
		logcmd.Debugf("Response: %+v", res)
		if len(res.Status) > 0 {
			for _, s := range res.Status {
				fmt.Printf("%+v\n", s)
			}
		}

	} else {
		req := &vcspec.DeleteVirtualClusterRequest{
			Vc: vcs,
		}
		log.Debugf("DeleteVC: Request: %+v", req)
		reqBody, err := protojson.Marshal(req)
		if err != nil {
			log.Errorf("DeleteVC: Error marshalling request: %v", err)
			return err
		}
		log.Debugf("DeleteVC: Request: %s", string(reqBody))
		resp, err := reqfactory.Send(ctx, http.MethodPost, config.CtlAPIPath("api", "v1", "virtualclusters", "delete"), req)
		if err != nil {
			log.Errorf("DeleteVC: Error sending request: %v", err)
			return err
		}
		log.Debugf("DeleteVC: Response: %+v", resp)
		if resp.StatusCode != http.StatusOK {
			log.Errorf("DeleteVC: Error on request. %s\n%v", resp.Status, resp.Body)
		} else {
			var respinfo vcspec.DeleteVirtualClusterResponse
			if resp.Body != nil {
				bodyb, err := utils.ReadCloserToBytes(resp.Body)
				if err != nil {
					log.Errorf("DeleteVC: Error reading response: %v", err)
					return fmt.Errorf("error reading response: %v", err)
				}
				err = protojson.Unmarshal(bodyb, &respinfo)
				if err != nil {
					log.Errorf("DeleteVC: Error unmarshalling the response to DeleteVirtualClusterResponse: %v", err)
					return fmt.Errorf("error unmarshalling the response to DeleteVirtualClusterResponse: %v", err)
				}
			}
			log.Debugf("DeleteVC: Response: %+v", respinfo.String())
			if respinfo.Status != nil {
				for _, s := range respinfo.Status {
					fmt.Printf("%+v\n", s)
				}
			}
		}
	}
	return nil
}
