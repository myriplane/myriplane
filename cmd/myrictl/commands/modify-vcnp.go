// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/myriplane/pkg/utils"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/myriplane/config"
	vcspec "github.com/myriplane/pkg/apispec/v1/vc"
	"github.com/spf13/cobra"
)

var (
	ModifyVcnpCmd = &cobra.Command{
		Use:   "modify-vcnp",
		Short: "Modify Virtual Cluster Network Policy",
		Args:  cobra.MinimumNArgs(0),
		RunE: func(cmd *cobra.Command, args []string) error {
			return CmdModifyVCNP(cmd, args)
		},
	}
	vcIdFlag              string
	adminFlag             bool
	restrictTenantTraffic bool
	tenantFlag            string
)

func init() {
	ModifyVcnpCmd.Flags().StringVar(&vcIdFlag, "vc-id", "", "Virtual Cluster Global ID (clusterUUID.vcName)")
	ModifyVcnpCmd.Flags().BoolVar(&adminFlag, "admin", false, "Use admin login")
	ModifyVcnpCmd.Flags().BoolVar(&restrictTenantTraffic, "restrict-tenant-traffic", false, "Restrict traffic to only from same VC tenant members")
	ModifyVcnpCmd.Flags().StringVar(&tenantFlag, "tenant", "", "Tenant identifier (name:tenant-name or id:tenant-uuid) to apply policy to all VCs in the tenant")
}

func CmdModifyVCNP(cmd *cobra.Command, args []string) error {
	SetLogLevel()

	// Validate inputs and load policy
	if tenantFlag == "" && vcIdFlag == "" {
		ExitWithError("--vc-id or --tenant is required", nil)
	}
	if tenantFlag != "" && vcIdFlag != "" {
		ExitWithError("--vc-id cannot be used together with --tenant", nil)
	}

	data, err := readPolicyData(args, restrictTenantTraffic)
	if err != nil {
		ExitWithError(err.Error(), nil)
	}

	conf := config.GetCtlConfig()
	if conf.APIUrl == "" {
		ExitWithError("Need API URL. Have you ran config?", nil)
	}
	if adminFlag {
		config.GetCtlRuntimeConfig().LoginAdmin = true
	}

	reqfactory, err := GetReqFactoryForConfig()
	if err != nil {
		return fmt.Errorf("could not create request: %v", err)
	}
	grpcaddr := config.CtlBaseURL()

	grpcconn, err := reqfactory.GetGRPCConn(grpcaddr)
	if err != nil {
		return fmt.Errorf("grpc connect failed: %w", err)
	}
	defer func() { _ = grpcconn.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(config.GetCtlRuntimeConfig().Timeout)*time.Second)
	defer cancel()

	// Build request based on input
	req := &vcspec.UpdateVCNPRequest{
		NewPolicy:             string(data),
		RestrictTenantTraffic: restrictTenantTraffic,
	}

	if tenantFlag != "" {
		// Parse tenant flag: name:tenant-name or id:tenant-uuid
		parts := strings.SplitN(tenantFlag, ":", 2)
		if len(parts) != 2 {
			return fmt.Errorf("invalid tenant format. Use 'name:tenant-name' or 'id:tenant-uuid'")
		}

		tenantType := parts[0]
		tenantValue := parts[1]

		switch tenantType {
		case "name":
			req.TenantName = tenantValue
		case "id":
			req.TenantUuid = tenantValue
		default:
			return fmt.Errorf("invalid tenant type '%s'. Use 'name' or 'id'", tenantType)
		}
	} else {
		// VC mode - support comma-separated VC IDs
		vcIds := strings.Split(vcIdFlag, ",")
		// Trim whitespace and filter out empty strings
		req.VcIds = make([]string, 0, len(vcIds))
		for _, vcId := range vcIds {
			trimmed := strings.TrimSpace(vcId)
			if trimmed != "" {
				req.VcIds = append(req.VcIds, trimmed)
			}
		}
		if len(req.VcIds) == 0 {
			return fmt.Errorf("no valid VC IDs provided in --vc-id")
		}
	}
	var resp *vcspec.UpdateVCNPResponse
	// If g is used, use the grpc client to send the request
	if config.GetCtlRuntimeConfig().GrpcIfPossible {
		vcClient := vcspec.NewVirtualClusterServiceClient(grpcconn)
		resp, err = vcClient.UpdateVirtualClusterNetworkPolicy(ctx, req)
		if err != nil {
			return fmt.Errorf("request failed: %w", err)
		}

	} else {
		if !reqfactory.HaveAuth() {
			fmt.Fprintf(os.Stderr, "Need auth credentials. Have you logged in?\n")
			os.Exit(2)
		}

		httpResp, err := reqfactory.Send(ctx, http.MethodPost, config.CtlAPIPath("api", "v1", "virtualclusters", "modify-vcnp"), req)
		if err != nil {
			return fmt.Errorf("request failed: %w", err)
		}
		defer func() { _ = httpResp.Body.Close() }()

		if httpResp.StatusCode != http.StatusOK {
			bodyb, _ := utils.ReadCloserToBytes(httpResp.Body)
			return fmt.Errorf("error on request: %s - %s", httpResp.Status, string(bodyb))
		}

		bodyb, err := utils.ReadCloserToBytes(httpResp.Body)
		if err != nil {
			return fmt.Errorf("error reading response: %w", err)
		}

		// Initialize respData as a value, unmarshal into it, then assign its address to resp
		respData := vcspec.UpdateVCNPResponse{}
		if err := protojson.Unmarshal(bodyb, &respData); err != nil {
			return fmt.Errorf("error unmarshaling response: %w", err)
		}
		resp = &respData
	}

	// Check for error in response
	if resp.GetStatus() == "error" {
		return fmt.Errorf("server error: %s", resp.GetError())
	}

	// Handle response based on whether it's single VC, multiple VCs, or tenant-based
	results := resp.GetResults()
	if len(results) > 0 {
		// Batch response (multiple VCs from comma-separated input or tenant mode)
		success := 0
		vcIds := req.GetVcIds()
		for i, st := range results {
			msg := st.GetStatus()
			vcId := vcIdFlag
			if i < len(vcIds) {
				vcId = vcIds[i]
			}
			if st.GetReqId() != "" {
				fmt.Printf("VC %s: Request ID: %s (%s)\n", vcId, st.GetReqId(), msg)
			} else {
				fmt.Printf("VC %s: %s\n", vcId, msg)
			}
			if msg == "submitted" {
				success++
			}
		}
		if tenantFlag != "" {
			tenantDesc := tenantFlag
			if tenantDesc == "" {
				tenantDesc = "(unknown)"
			}
			fmt.Printf("Queued modify-vcnp for tenant (%s). %d/%d submissions succeeded.\n", tenantDesc, success, len(results))
		} else {
			fmt.Printf("Queued modify-vcnp for %d VC(s). %d/%d submissions succeeded.\n", len(vcIds), success, len(results))
		}
		if success == 0 && len(results) > 0 {
			return fmt.Errorf("no submissions succeeded")
		}
	} else if tenantFlag != "" {
		// Empty results for tenant mode - tenant has no VCs
		fmt.Printf("Queued modify-vcnp for tenant (%s). 0/0 submissions succeeded.\n", tenantFlag)
	}
	return nil
}

func readPolicyData(args []string, restrict bool) ([]byte, error) {
	var data []byte
	var err error
	if restrict {
		if len(args) >= 2 && args[0] == "vcnp-policy" {
			yamlPath := args[1]
			data, err = os.ReadFile(yamlPath)
			if err != nil {
				return nil, fmt.Errorf("failed to read YAML file: %w", err)
			}
		}
		return data, nil
	}
	if len(args) < 2 || args[0] != "vcnp-policy" {
		return nil, fmt.Errorf("usage: modify-vcnp --vc-id <vcId> vcnp-policy <modified.yaml> [--admin] OR modify-vcnp --tenant name:<name>|id:<uuid> vcnp-policy <modified.yaml>")
	}
	yamlPath := args[1]
	data, err = os.ReadFile(yamlPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read YAML file: %w", err)
	}
	return data, nil
}
