// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/myriplane/config"
	"github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	mdspec "github.com/myriplane/pkg/apispec/v1/metadeployment"
	"github.com/myriplane/pkg/utils"
	"github.com/myriplane/pkg/utils/request"
	"github.com/spf13/cobra"
	"google.golang.org/protobuf/encoding/protojson"
)

func CmdDeleteMD(cmd *cobra.Command, args []string) error {
	SetLogLevel()
	conf := config.GetCtlConfig()
	logcmd := log.GetSubLogger("md")

	if len(args) < 2 {
		ExitWithError("Usage: delete-md <tenant-name> <md-name>", nil)
	}
	tenantName := args[0]
	mdName := args[1]

	readerr, processerr := config.GetCtlConfigStatus()
	if readerr != nil {
		ExitWithError("Config read error. Is config setup? Use init command.", readerr)
	}
	if processerr != nil {
		ExitWithError("Error processing config file", processerr)
	}

	if conf.APIUrl == "" {
		ExitWithError("Need API URL. Have you ran config?", nil)
	}

	if config.GetCtlRuntimeConfig().LoginAdmin {
		fmt.Printf("Logging in as admin\n")
	} else {
		fmt.Printf("Logging in as user\n")
	}

	runtimeopts := config.GetCtlRuntimeConfig()
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(runtimeopts.Timeout)*time.Second)
	defer cancel()

	reqfactory, err := GetReqFactoryForConfig()
	if err != nil {
		return fmt.Errorf("could not create request factory: %w", err)
	}

	req := &mdspec.PatchMDRequest{
		TenantName: tenantName,
		MetaDeployment: &apiobjects.MetaDeployment{
			Name: mdName,
		},
		Force: runtimeopts.Force,
	}

	logcmd.Debugf("Deleting MetaDeployment '%s' for tenant '%s'", mdName, tenantName)

	if runtimeopts.GrpcIfPossible {
		err = deleteMDViaGRPC(ctx, reqfactory, req, logcmd)
	} else {
		err = deleteMDViaHTTP(ctx, reqfactory, req, logcmd)
	}

	if err != nil {
		logcmd.Errorf("Error deleting MetaDeployment: %v", err)
		ExitWithError("Error deleting MetaDeployment", err)
	}

	return nil
}

func deleteMDViaGRPC(ctx context.Context, reqfactory *request.ReqFactory,
	req *mdspec.PatchMDRequest, logcmd *log.Sublogger) error {

	grpcaddr := config.CtlBaseURL()
	logcmd.Debugf("Connecting to GRPC @ %s", grpcaddr)

	grpcconn, err := reqfactory.GetGRPCConn(grpcaddr)
	if err != nil {
		return fmt.Errorf("error creating grpc connection: %w", err)
	}
	defer func() { _ = grpcconn.Close() }()

	svc := mdspec.NewMetaDeploymentServiceClient(grpcconn)
	res, err := svc.DeleteMetaDeployment(ctx, req)
	if err != nil {
		return fmt.Errorf("error sending gRPC request: %w", err)
	}

	formatDeleteMDResponse(res, logcmd)
	return nil
}

func deleteMDViaHTTP(ctx context.Context, reqfactory *request.ReqFactory,
	req *mdspec.PatchMDRequest, logcmd *log.Sublogger) error {

	if !reqfactory.HaveAuth() {
		return fmt.Errorf("need auth credentials. Have you logged in?")
	}

	logcmd.Debugf("Sending HTTP request to %s", config.CtlAPIPath("api", "v1", "meta", "delete"))
	resp, err := reqfactory.Send(ctx, http.MethodPost, config.CtlAPIPath("api", "v1", "meta", "delete"), req)
	if err != nil {
		return fmt.Errorf("error sending HTTP request: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		if resp.Body != nil {
			bodyb, readErr := utils.ReadCloserToBytes(resp.Body)
			if readErr == nil && len(bodyb) > 0 {
				return fmt.Errorf("error on request: %s - %s", resp.Status, string(bodyb))
			}
		}
		return fmt.Errorf("error on request: %s", resp.Status)
	}

	if resp.Body != nil {
		bodyb, err := utils.ReadCloserToBytes(resp.Body)
		if err != nil {
			return fmt.Errorf("error reading response: %w", err)
		}
		var respinfo mdspec.PatchMDResponse
		if err := protojson.Unmarshal(bodyb, &respinfo); err != nil {
			logcmd.Debugf("Response body: %s", string(bodyb))
			return fmt.Errorf("error unmarshalling response: %w", err)
		}
		formatDeleteMDResponse(&respinfo, logcmd)
	}

	return nil
}

func formatDeleteMDResponse(resp *mdspec.PatchMDResponse, logcmd *log.Sublogger) {
	if resp == nil {
		return
	}
	logcmd.Debugf("Response: %+v", resp)

	switch resp.Status {
	case "pending":
		fmt.Printf("MetaDeployment deletion initiated successfully\n")
		if resp.Uuid != "" {
			fmt.Printf("UUID: %s\n", resp.Uuid)
		}
		if resp.ReqId != "" {
			fmt.Printf("Request ID: %s\n", resp.ReqId)
		}
	case "ok":
		fmt.Printf("MetaDeployment deleted successfully\n")
		if resp.Uuid != "" {
			fmt.Printf("UUID: %s\n", resp.Uuid)
		}
	default:
		if resp.Status != "" {
			fmt.Printf("Status: %s\n", resp.Status)
		}
		if resp.Uuid != "" {
			fmt.Printf("UUID: %s\n", resp.Uuid)
		}
		if resp.ReqId != "" {
			fmt.Printf("Request ID: %s\n", resp.ReqId)
		}
	}
}
