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
	tenantspec "github.com/myriplane/pkg/apispec/v1/tenant"
	"github.com/myriplane/pkg/utils"
	"github.com/myriplane/pkg/utils/request"
	"github.com/spf13/cobra"
	"google.golang.org/protobuf/encoding/protojson"
)

func formatTenantOutput(tenants []*apiobjects.Tenant) {
	if len(tenants) == 0 {
		fmt.Printf("No tenants found\n")
		return
	}

	for _, tenant := range tenants {
		fmt.Printf("Tenant: %s\n", tenant.Uuid)
		fmt.Printf("  Name: %s\n", tenant.Name)
		fmt.Printf("  Description: %s\n", tenant.Description)
		fmt.Printf("  Virtual clusters:\n")

		for _, vc := range tenant.VirtualClusters {
			sform, err := apiobjects.ClusterUuidToShortForm(vc.ClusterUuid)
			if err != nil {
				log.GetSubLogger("format").Errorf("Error creating short form name for cluster: %v", err)
				sform = vc.ClusterUuid
			}
			fmt.Printf("    [%s]\n", vc.Name)
			fmt.Printf("      Cluster: %s (%s / %s)\n", vc.ClusterName, vc.ClusterUuid, sform)
			fmt.Printf("      In cluster namespace: %s\n", vc.InClusterNamespace)
		}
	}
}

func listTenantsViaGRPC(ctx context.Context, reqfactory *request.ReqFactory, logcmd *log.Sublogger) (*tenantspec.ListTenantsResponse, error) {
	grpcaddr := config.CtlBaseURL()
	logcmd.Debugf("Connecting to GRPC @ %s", grpcaddr)

	grpcconn, err := reqfactory.GetGRPCConn(grpcaddr)
	if err != nil {
		return nil, fmt.Errorf("error creating grpc connection: %w", err)
	}
	defer func() { _ = grpcconn.Close() }()

	svc := tenantspec.NewTenantServiceClient(grpcconn)
	res, err := svc.ListTenants(ctx, &tenantspec.ListTenantsRequest{})
	if err != nil {
		return nil, fmt.Errorf("error sending gRPC request: %w", err)
	}

	logcmd.Debugf("Response: %+v", res)
	return res, nil
}

func listTenantsViaHTTP(ctx context.Context, reqfactory *request.ReqFactory, logcmd *log.Sublogger) (*tenantspec.ListTenantsResponse, error) {
	if !reqfactory.HaveAuth() {
		return nil, fmt.Errorf("need auth credentials. Have you logged in?")
	}

	logcmd.Debugf("Sending HTTP request to %s", config.CtlAPIPath("api", "v1", "tenant", "list"))
	resp, err := reqfactory.Send(ctx, http.MethodPost, config.CtlAPIPath("api", "v1", "tenant", "list"), &tenantspec.ListTenantsRequest{})
	if err != nil {
		return nil, fmt.Errorf("error sending HTTP request: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("error on request. %s", resp.Status)
	}

	if resp.Body == nil {
		return nil, fmt.Errorf("empty response body")
	}

	bodyb, err := utils.ReadCloserToBytes(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("error reading response: %w", err)
	}

	var respinfo tenantspec.ListTenantsResponse
	if err := protojson.Unmarshal(bodyb, &respinfo); err != nil {
		return nil, fmt.Errorf("error unmarshalling response: %w", err)
	}

	return &respinfo, nil
}

func CmdListTenants(cmd *cobra.Command, args []string) error {
	SetLogLevel()
	logcmd := log.GetSubLogger("status")

	readerr, processerr := config.GetCtlConfigStatus()
	if readerr != nil {
		ExitWithError("Config read error. Is config setup? Use init command.", readerr)
	}
	if processerr != nil {
		ExitWithError("Error processing config file", processerr)
	}

	conf := config.GetCtlConfig()
	if conf.APIUrl == "" {
		ExitWithError("Need API URL. Have you run config?", nil)
	}

	if config.GetCtlRuntimeConfig().LoginAdmin {
		fmt.Printf("Logging in as admin\n")
	} else {
		fmt.Printf("Logging in as user\n")
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(config.GetCtlRuntimeConfig().Timeout)*time.Second)
	defer cancel()

	reqfactory, err := GetReqFactoryForConfig()
	if err != nil {
		return fmt.Errorf("could not create request factory: %w", err)
	}

	var response *tenantspec.ListTenantsResponse

	if config.GetCtlRuntimeConfig().GrpcIfPossible {
		response, err = listTenantsViaGRPC(ctx, reqfactory, logcmd)
		if err != nil {
			logcmd.Errorf("gRPC request failed: %v", err)
			ExitWithError("Error sending gRPC request", err)
		}
	} else {
		response, err = listTenantsViaHTTP(ctx, reqfactory, logcmd)
		if err != nil {
			logcmd.Errorf("HTTP request failed: %v", err)
			ExitWithError("Error sending HTTP request", err)
		}
	}

	// Check response status and format output
	if response.Status != "ok" {
		ExitWithError("Server returned error status: "+response.Status, nil)
	}

	formatTenantOutput(response.Tenants)
	return nil
}
