// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/myriplane/config"
	"github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	tenantspec "github.com/myriplane/pkg/apispec/v1/tenant"
	"github.com/myriplane/pkg/utils"
	"github.com/myriplane/pkg/utils/request"
	"github.com/spf13/cobra"
)

// TenantIdentifier represents how to identify a tenant for deletion
type TenantIdentifier struct {
	Name string
	UUID string
}

func deleteTenantViaGRPC(ctx context.Context, reqfactory *request.ReqFactory, req *tenantspec.PatchTenantRequest, logcmd *log.Sublogger) (*tenantspec.PatchTenantResponse, error) {
	grpcaddr := config.CtlBaseURL()
	logcmd.Debugf("Connecting to GRPC @ %s", grpcaddr)

	grpcconn, err := reqfactory.GetGRPCConn(grpcaddr)
	if err != nil {
		return nil, fmt.Errorf("error creating grpc connection: %w", err)
	}
	defer func() { _ = grpcconn.Close() }()

	svc := tenantspec.NewTenantServiceClient(grpcconn)
	res, err := svc.DeleteTenant(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("error sending gRPC request: %w", err)
	}

	logcmd.Debugf("Response: %+v", res)
	return res, nil
}

func deleteTenantViaHTTP(ctx context.Context, reqfactory *request.ReqFactory, req *tenantspec.PatchTenantRequest, logcmd *log.Sublogger) (*tenantspec.PatchTenantResponse, error) {
	if !reqfactory.HaveAuth() {
		return nil, fmt.Errorf("need auth credentials. Have you logged in?")
	}

	logcmd.Debugf("Sending HTTP request to %s", config.CtlAPIPath("api", "v1", "tenant", "delete"))
	resp, err := reqfactory.Send(ctx, http.MethodPost, config.CtlAPIPath("api", "v1", "tenant", "delete"), req)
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

	var respinfo tenantspec.PatchTenantResponse
	err = json.Unmarshal(bodyb, &respinfo)
	if err != nil {
		return nil, fmt.Errorf("error unmarshalling response: %w", err)
	}

	logcmd.Debugf("Response: %+v", &respinfo)
	return &respinfo, nil
}

func CmdDeleteTenant(cmd *cobra.Command, args []string) error {
	SetLogLevel()
	conf := config.GetCtlConfig()
	logcmd := log.GetSubLogger("status")

	// Parse and validate arguments
	tenantID, err := parseTenantIdentifier(args)
	if err != nil {
		ExitWithError(err.Error(), nil)
	}

	// Validate configuration
	err = validateConfigForTenantDeletion(conf)
	if err != nil {
		ExitWithError(err.Error(), err)
	}

	// Print login mode
	if config.GetCtlRuntimeConfig().LoginAdmin {
		fmt.Printf("Logging in as admin\n")
	} else {
		fmt.Printf("Logging in as user\n")
	}

	// Create context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(config.GetCtlRuntimeConfig().Timeout)*time.Second)
	defer cancel()

	// Create request factory
	reqfactory, err := GetReqFactoryForConfig()
	if err != nil {
		return fmt.Errorf("could not create request factory: %w", err)
	}

	// Create request
	req := createDeleteTenantRequest(*tenantID, config.GetCtlRuntimeConfig().OrphanVc)

	var response *tenantspec.PatchTenantResponse

	if config.GetCtlRuntimeConfig().GrpcIfPossible {
		response, err = deleteTenantViaGRPC(ctx, reqfactory, req, logcmd)
		if err != nil {
			logcmd.Errorf("gRPC request failed: %v", err)
			ExitWithError("Error sending gRPC request", err)
		}
	} else {
		response, err = deleteTenantViaHTTP(ctx, reqfactory, req, logcmd)
		if err != nil {
			logcmd.Errorf("HTTP request failed: %v", err)
			ExitWithError("Error sending HTTP request", err)
		}
	}

	formatDeleteTenantResponse(response.Status, response.TenantName, response.TenantUuid, response.ReqId)
	return nil
}

func parseTenantIdentifier(args []string) (*TenantIdentifier, error) {
	if len(args) < 1 {
		return nil, fmt.Errorf("need a tenant id or name. Usage delete-tenant [name:NAME]|[uuid:UUID]")
	}

	parts := strings.SplitN(args[0], ":", 2)
	if len(parts) != 2 {
		return nil, fmt.Errorf("need a tenant id or name. Usage delete-tenant [name:NAME]|[uuid:UUID]")
	}
	if len(parts[1]) < 1 {
		return nil, fmt.Errorf("need a tenant id or name. Usage delete-tenant [name:NAME]|[uuid:UUID]")
	}

	tenantID := &TenantIdentifier{}
	switch parts[0] {
	case "name":
		tenantID.Name = parts[1]
	case "uuid":
		tenantID.UUID = parts[1]
	default:
		return nil, fmt.Errorf("need a tenant id or name. Usage delete-tenant [name:NAME]|[uuid:UUID]")
	}

	return tenantID, nil
}

func validateConfigForTenantDeletion(conf *config.CtlConfig) error {
	readerr, processerr := config.GetCtlConfigStatus()
	if readerr != nil {
		return fmt.Errorf("config read error. Is config setup? Use init command: %v", readerr)
	}
	if processerr != nil {
		return fmt.Errorf("error processing config file: %v", processerr)
	}

	if conf.APIUrl == "" {
		return fmt.Errorf("need API URL. Have you ran config?")
	}

	return nil
}

func createDeleteTenantRequest(tenantID TenantIdentifier, orphanVcs bool) *tenantspec.PatchTenantRequest {
	req := &tenantspec.PatchTenantRequest{
		Tenant:    &apiobjects.Tenant{},
		OrphanVcs: orphanVcs,
	}

	if tenantID.Name != "" {
		req.Tenant.Name = tenantID.Name
	} else if tenantID.UUID != "" {
		req.Tenant.Uuid = tenantID.UUID
	}

	return req
}

func formatDeleteTenantResponse(status, tenantName, tenantUUID, reqID string) {
	switch status {
	case "ok":
		fmt.Printf("Tenant ID: %s\n", tenantUUID)
	case "running":
		if tenantName != "" && tenantUUID != "" {
			fmt.Printf("Successfully initiated deletion of tenant '%s' (%s)\n", tenantName, tenantUUID)
		} else if tenantUUID != "" {
			fmt.Printf("Successfully initiated deletion of tenant %s\n", tenantUUID)
		} else {
			fmt.Printf("Tenant deletion initiated successfully\n")
		}
		if reqID != "" {
			fmt.Printf("Request ID: %s\n", reqID)
		}
	default:
		if status != "" {
			fmt.Printf("Status: %s\n", status)
		}
		if tenantName != "" && tenantUUID != "" {
			fmt.Printf("Tenant: %s (%s)\n", tenantName, tenantUUID)
		} else if tenantUUID != "" {
			fmt.Printf("Tenant ID: %s\n", tenantUUID)
		}
		if reqID != "" {
			fmt.Printf("Request ID: %s\n", reqID)
		}
	}
}
