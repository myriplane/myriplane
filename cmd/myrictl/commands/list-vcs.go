// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/myriplane/config"
	"github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	vcspec "github.com/myriplane/pkg/apispec/v1/vc"
	"github.com/myriplane/pkg/utils"
	"github.com/spf13/cobra"
	"google.golang.org/protobuf/encoding/protojson"
)

func CmdListVcs(cmd *cobra.Command, args []string) error {

	SetLogLevel()
	conf := config.GetCtlConfig()
	logcmd := log.GetSubLogger("status")
	//	var noconfig bool
	wideoutput := config.GetCtlRuntimeConfig().Wide
	verboseOutput, _ := cmd.Flags().GetBool("verbose")
	readerr, processerr := config.GetCtlConfigStatus()
	if readerr != nil {
		logcmd.Errorf("Config read error: %v", readerr)
		fmt.Fprintf(os.Stderr, "Is a config setup? Use init.\n")
		os.Exit(2)
		//		log.Warnf("Error reading config file: %v", readerr)
	}
	if processerr != nil {
		log.Errorf("Error processing config file: %v", processerr)
		os.Exit(2)
	}

	if conf.APIUrl == "" {
		fmt.Printf("Need API URL. Have your ran config?\n")
		os.Exit(2)
	}

	if config.GetCtlRuntimeConfig().LoginAdmin {
		fmt.Printf("Logging in as admin\n")
	} else {
		fmt.Printf("Logging in as user\n")
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(config.GetCtlRuntimeConfig().Timeout)*time.Second)
	defer cancel()

	// make a reqfactory
	//	reqfactory, err := request.NewReqFactory(opts...)
	reqfactory, err := GetReqFactoryForConfig()
	if err != nil {
		err = fmt.Errorf("could not create request: %v", err)
		return err
	}

	var res *vcspec.GetVirtualClusterResponse

	if config.GetCtlRuntimeConfig().GrpcIfPossible {
		grpcaddr := config.CtlBaseURL()
		logcmd.Debugf("Connecting to GRPC @ %s", grpcaddr)
		grpcconn, err := reqfactory.GetGRPCConn(grpcaddr)
		// clusterspec.NewClusterServiceClient(grpcconn)
		if err != nil {
			logcmd.Errorf("Error creating grpc connection: %v", err)
			return err
		}
		defer func() { _ = grpcconn.Close() }()

		svc := vcspec.NewVirtualClusterServiceClient(grpcconn)
		res, err = svc.GetVirtualClusterStats(ctx, &vcspec.GetVirtualClusterRequest{
			Wide: wideoutput,
		})
		if err != nil {
			logcmd.Errorf("Error sending request: %v", err)
			return err
		}
		logcmd.Debugf("response: %+v", res)
	} else {
		//		fmt.Printf("not implemented. use grpc\n")
		// TODO - make REST call to myriplane API to allocate for new cluster, and get a YAML template
		if reqfactory.HaveAuth() {
			resp, err := reqfactory.Send(ctx, http.MethodPost, config.CtlAPIPath("api", "v1", "virtualclusters", "stats"), &vcspec.GetVirtualClusterRequest{
				Wide: wideoutput,
			})
			if err != nil {
				logcmd.Errorf("Error sending request: %v", err)
				return err
			}
			defer func() { _ = resp.Body.Close() }()

			if resp.StatusCode != http.StatusOK {
				logcmd.Errorf("Error on request. %s\n%v", resp.Status, resp.Body)
			} else {
				var respinfo vcspec.GetVirtualClusterResponse
				if resp.Body != nil {
					bodyb, err := utils.ReadCloserToBytes(resp.Body)
					if err != nil {
						logcmd.Errorf("Error reading response: %v", err)
						return err
					} else {
						err = protojson.Unmarshal(bodyb, &respinfo)
						if err != nil {
							logcmd.Errorf("Error unmarshalling response: %v", err)
							return err
						}
						res = &respinfo
					}
				}
			}
		} else {
			fmt.Fprintf(os.Stderr, "Need auth credentials. Have you logged in?\n")
			os.Exit(2)
		}

	}

	if res.Vc != nil {
		for _, vc := range res.Vc {
			// sform, err := apiobjects.ClusterUuidToShortForm(cluster.Uuid)
			// if err != nil {
			// 	logcmd.Errorf("Error creating short form name for cluster: %v", err)
			// 	sform = cluster.Uuid
			// }
			fmt.Printf("Virtual cluster: %s\n", vc.VcId)
			fmt.Printf("  Name: %s\n", vc.VcName)
			fmt.Printf("  Status: %s\n", vc.Status)
			fmt.Printf("  Holding cluster: %s (%s)\n", vc.ClusterId, vc.ClusterName)
			if vc.Vc != nil {
				fmt.Printf("  Details:\n")
				fmt.Printf("    Name: %s\n", vc.Vc.Name)
				fmt.Printf("    Namespace: %s\n", vc.Vc.InClusterNamespace)
				fmt.Printf("    Last status change: %s ago\n", utils.FormatDuration(time.Since(nanosToTime(int64(vc.Vc.LastStatusChange)))))
				fmt.Printf("    Last updated: %s\n", utils.FormatDuration(time.Since(nanosToTime(int64(vc.Vc.Updated)))))
				if len(vc.Vc.Deployments) > 0 {
					fmt.Printf("    Deployments:\n")
					for _, deployment := range vc.Vc.Deployments {
						fmt.Printf("      Name: %s\n", deployment.Name)
						fmt.Printf("      Status: %s\n", deployment.Status)
						if verboseOutput && deployment.Tracking != nil {
							fmt.Printf("      Tracking:\n")
							for _, tracking := range deployment.Tracking {
								fmt.Printf("        -> %s\n", tracking)
								obj, ok := vc.Trackedobjs[tracking]
								if ok {
									fmt.Printf("          %s\n", obj.PrettyString())
								} else {
									fmt.Printf("          missing?\n")
								}
							}
						}
						if verboseOutput && deployment.Log != nil {
							fmt.Printf("      Log:\n")
							transa := apiobjects.TranscriptAttach(deployment.Log)
							fmt.Printf("        %s\n", transa.PrettyStringANSI())
						}
					}
				}
				if verboseOutput && vc.Vc.HookRuns != nil { //&& len(vc.Vc.HookRuns) > 0 {
					fmt.Printf("    Hook runs:\n")
					for id, hookrun := range vc.Vc.HookRuns {
						fmt.Printf("      id: %s\n", id)
						fmt.Printf("      Status: %d\n", hookrun.Status)
						fmt.Printf("      Error: %s\n", hookrun.ErrorVal)
						if hookrun.Log != nil {
							fmt.Printf("      Log:\n")
							transa := apiobjects.TranscriptAttach(hookrun.Log)
							fmt.Printf("        %s\n", transa.PrettyStringANSI())
						}
					}
				}
			}
		}
	}

	// TODO - make REST call to myriplane API to allocate for new cluster, and get a YAML template
	return nil
}
