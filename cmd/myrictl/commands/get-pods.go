// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/davecgh/go-spew/spew"
	"github.com/myriplane/config"
	"github.com/myriplane/log"
	apispec "github.com/myriplane/pkg/apispec/v1/metadeployment"
	statusapi "github.com/myriplane/pkg/apispec/v1/status"
	"github.com/myriplane/pkg/queue/apireq"
	"github.com/myriplane/pkg/utils"
	"github.com/myriplane/pkg/utils/request"
	"github.com/spf13/cobra"
	"google.golang.org/protobuf/encoding/protojson"
)

func CmdGetPods(cmd *cobra.Command, args []string) error {
	SetLogLevel()
	conf := config.GetCtlConfig()
	logcmd := log.GetSubLogger("get-pods")

	readerr, processerr := config.GetCtlConfigStatus()
	if readerr != nil {
		ExitWithError("Config read error. Is config setup? Use init command.", readerr)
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

	// Create request with filters
	req := &apispec.GetPodsRequest{
		TenantFilter:         make([]*apispec.TenantFilter, 0),
		MetaDeploymentFilter: make([]*apispec.MetaDeploymentFilter, 0),
	}

	// Parse tenant filter from --tenant flag
	tenantFilter := config.GetCtlRuntimeConfig().Tenant
	if tenantFilter != "" {
		// Split by comma in case multiple tenants are specified
		tenants := strings.Split(tenantFilter, ",")
		for _, tenant := range tenants {
			tenant = strings.TrimSpace(tenant)
			if tenant == "" {
				continue
			}

			// Try to determine if it's a name or ID
			if strings.HasPrefix(tenant, "name:") {
				req.TenantFilter = append(req.TenantFilter, &apispec.TenantFilter{
					ByName: strings.TrimPrefix(tenant, "name:"),
				})
			} else if strings.HasPrefix(tenant, "id:") {
				req.TenantFilter = append(req.TenantFilter, &apispec.TenantFilter{
					ById: strings.TrimPrefix(tenant, "id:"),
				})
			} else {
				// If no prefix, try as name
				req.TenantFilter = append(req.TenantFilter, &apispec.TenantFilter{
					ByName: tenant,
				})
			}
		}
	}

	// Parse metadata and virtual cluster filters from --filter flag
	filterStr := config.GetCtlRuntimeConfig().Filter
	if filterStr != "" {
		filters := strings.Split(filterStr, ",")
		for _, filter := range filters {
			filter = strings.TrimSpace(filter)
			if filter == "" {
				continue
			}

			parts := strings.SplitN(filter, "=", 2)
			if len(parts) != 2 {
				continue
			}

			key := strings.TrimSpace(parts[0])
			value := strings.TrimSpace(parts[1])

			switch key {
			case "md", "metadeployment":
				req.MetaDeploymentFilter = append(req.MetaDeploymentFilter, &apispec.MetaDeploymentFilter{
					ByName: value,
				})
			case "vc", "virtualcluster":
				// Virtual cluster filter uses the cluster name field
				req.MetaDeploymentFilter = append(req.MetaDeploymentFilter, &apispec.MetaDeploymentFilter{
					ByClusterName: value,
				})
			}
		}
	}

	// Make the request factory
	reqfactory, err := GetReqFactoryForConfig()
	if err != nil {
		err = fmt.Errorf("could not create request: %v", err)
		return err
	}

	var resp *apispec.GetPodsResponse

	// Try gRPC first if enabled
	if config.GetCtlRuntimeConfig().GrpcIfPossible {
		grpcaddr := config.CtlBaseURL()
		logcmd.Debugf("Connecting to GRPC @ %s", grpcaddr)
		grpcconn, err := reqfactory.GetGRPCConn(grpcaddr)
		if err != nil {
			logcmd.Errorf("Error creating grpc connection: %v", err)
			return err
		}
		defer func() { _ = grpcconn.Close() }()

		svc := apispec.NewMetaDeploymentServiceClient(grpcconn)
		resp, err = svc.GetPods(ctx, req)

		if err != nil {
			ExitWithError("Error sending request", err)
		}
		logcmd.Debugf("Response: %+v", resp)
	} else {
		// Fall back to REST
		var httpResp *http.Response
		if reqfactory.HaveAuth() {
			httpResp, err = reqfactory.Send(ctx, http.MethodPost, config.CtlAPIPath("api", "v1", "meta", "pods"), req)
		} else {
			fmt.Fprintf(os.Stderr, "Need auth credentials. Have you logged in?\n")
			os.Exit(2)
		}
		if err != nil {
			logcmd.Errorf("Error sending request: %v", err)
			return err
		}

		defer func() { _ = httpResp.Body.Close() }()

		if httpResp.StatusCode != http.StatusOK {
			logcmd.Errorf("Error on request. %s\n%v", httpResp.Status, httpResp.Body)
			return fmt.Errorf("error on request: %s", httpResp.Status)
		} else {
			var respData apispec.GetPodsResponse
			if httpResp.Body != nil {
				bodyb, err := utils.ReadCloserToBytes(httpResp.Body)
				if err != nil {
					logcmd.Errorf("Error reading response: %v", err)
					return fmt.Errorf("error reading response: %v", err)
				} else {
					err = protojson.Unmarshal(bodyb, &respData)
					if err != nil {
						logcmd.Errorf("Error unmarshalling response: %v", err)
						return err
					}
					resp = &respData
				}
			}
		}
	}

	// Process and display the results
	if resp != nil {
		if resp.Error != "" {
			fmt.Println("Error: ", resp.Error)
			return nil
		}
		if resp.ReqId == "" {
			fmt.Println("Request did not return a request ID")
			return nil
		}

		// Get the response data using the request ID
		podsData, err := getPodResponseData(ctx, reqfactory, resp.ReqId)
		if err != nil {
			ExitWithError("Error getting pods data", err)
		}

		// Display the pods
		if podsData != nil && len(podsData.Pods) > 0 {
			// Create a tabwriter for aligned output
			w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)

			// Print table header
			_, _ = fmt.Fprintln(w, "CLUSTER\tVC\tTENANT\tMD\tDEPLOY\tNAMESPACE\tNAME\tREADY\tSTATUS\tRESTARTS\tAGE")

			for _, pod := range podsData.Pods {
				// Calculate READY column (ready containers / total containers)
				readyCount := 0
				totalContainers := len(pod.Containers)

				// Since we don't have direct container readiness info,
				// use pod status/phase to determine readiness
				// If pod is "Running" and status is "Ready", assume all containers are ready
				if pod.Phase == "Running" && pod.Status == "Ready" {
					readyCount = totalContainers
				} else {
					// Check if there's a Ready condition in pod conditions
					for _, condition := range pod.Conditions {
						if condition.Type == "Ready" && condition.Status == "True" {
							readyCount = totalContainers
							break
						}
					}
				}

				readyStr := fmt.Sprintf("%d/%d", readyCount, totalContainers)

				// Get STATUS from pod.Phase or pod.Status, preferring Phase if available
				status := pod.Status
				if pod.Phase != "" {
					status = pod.Phase
				}

				// Get RESTARTS - if we have this information
				// Look for a restarts count in annotations, otherwise default to 0
				restarts := "0"
				if pod.Annotations != nil {
					if restartVal, ok := pod.Annotations["myriplane.io/restarts"]; ok {
						restarts = restartVal
					}
				}

				// Calculate AGE - using Created field if available
				age := "Unknown"
				if pod.Created > 0 {
					// Convert from nanoseconds to time
					createdTime := time.Unix(0, pod.Created)
					age = formatAge(time.Since(createdTime))
				}

				// Get values for the new columns, using "-" if not available
				cluster := pod.ClusterName
				if cluster == "" {
					cluster = "-"
				}

				vc := pod.VcName
				if vc == "" {
					vc = "-"
				}

				tenant := pod.TenantName
				if tenant == "" {
					tenant = "-"
				}

				md := pod.MdName
				if md == "" {
					md = "-"
				}

				// Get the DeployId value
				deployId := pod.DeployId
				if deployId == "" {
					deployId = "-"
				}

				// Print the pod row
				_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
					cluster,
					vc,
					tenant,
					md,
					deployId,
					pod.Namespace,
					pod.Name,
					readyStr,
					status,
					restarts,
					age,
				)
			}

			// Flush the tabwriter to print everything
			_ = w.Flush()
		} else {
			fmt.Println("No pods found")
		}

		return nil
	}

	return nil
}

// Helper function to get pods response data using the request ID
func getPodResponseData(ctx context.Context, reqfactory *request.ReqFactory, reqID string) (*apispec.GetPodsResponseData, error) {
	debug := config.GetCtlConfig().Debug
	logcmd := log.GetSubLogger("get-pods")

	// Create the status request
	statusReq := &statusapi.GetAPIReqStatusRequest{
		Uuids: []string{reqID},
	}

	var responseData *apispec.GetPodsResponseData

	// Try gRPC first if enabled
	if config.GetCtlRuntimeConfig().GrpcIfPossible {
		grpcaddr := config.CtlBaseURL()
		logcmd.Debugf("Connecting to GRPC @ %s for status check", grpcaddr)
		grpcconn, err := reqfactory.GetGRPCConn(grpcaddr)
		if err != nil {
			return nil, fmt.Errorf("error creating grpc connection: %v", err)
		}
		defer func() { _ = grpcconn.Close() }()

		// Create the status service client
		statusSvc := statusapi.NewStatusServiceClient(grpcconn)

		// Poll until we get a response or timeout
		for {
			statusResp, err := statusSvc.GetAPIReqStatus(ctx, statusReq)
			if err != nil {
				return nil, fmt.Errorf("error checking request status: %v", err)
			}

			if len(statusResp.Status) == 0 {
				return nil, fmt.Errorf("no status found for request ID: %s", reqID)
			}

			status := statusResp.Status[0]
			if status == nil {
				log.Errorf("no status found for request ID: %s", reqID)
			} else if status.Status.IsAnySuccess() {
				if debug {
					logcmd.Debugf("Request %s completed successfully", reqID)
					spew.Dump(status)
				}
				// Request is complete, unmarshal the result data
				if status.Status != nil {
					responseData, err := status.Status.GetDataObject()
					if err != nil {
						return nil, fmt.Errorf("error getting data object: %v", err)
					}
					if responseData != nil {
						var ok bool
						pods, ok := responseData.(*apispec.GetPodsResponseData)
						if !ok {
							return nil, fmt.Errorf("data object is not a GetPodsResponseData")
						}
						return pods, nil
					}
				}
			} else if status.Status.Status == apireq.FAILED { // Assuming 3 = error
				if debug {
					logcmd.Debugf("Request %s failed", reqID)
				}
				if len(status.Status.ErrorInfo) > 0 {
					return nil, fmt.Errorf("request failed: %s", status.Status.ErrorInfo[0])
				}
				return nil, fmt.Errorf("request failed with unknown error")
			} else {
				// Still processing, wait and try again
				fmt.Printf("Request in progress, status: %d\n", status.Status.Status)
				time.Sleep(1 * time.Second)
			}
		}
	} else {
		// Fall back to REST for status checking
		statusPath := config.CtlAPIPath("api", "v1", "status", "apireq")

		// Poll until we get a response or timeout
		for {
			httpResp, err := reqfactory.Send(ctx, http.MethodPost, statusPath, statusReq)
			if err != nil {
				return nil, fmt.Errorf("error checking request status: %v", err)
			}

			defer func() { _ = httpResp.Body.Close() }()

			if httpResp.StatusCode != http.StatusOK {
				return nil, fmt.Errorf("error checking status: %s", httpResp.Status)
			}

			bodyBytes, err := utils.ReadCloserToBytes(httpResp.Body)
			if err != nil {
				return nil, fmt.Errorf("error reading response body: %v", err)
			}

			statusResp := &statusapi.GetAPIReqStatusResponse{}
			if err := protojson.Unmarshal(bodyBytes, statusResp); err != nil {
				return nil, fmt.Errorf("error unmarshaling status response: %v", err)
			}

			if len(statusResp.Status) == 0 {
				return nil, fmt.Errorf("no status found for request ID: %s", reqID)
			}

			status := statusResp.Status[0]
			if status.Status.IsCompleted() { // Assuming 2 = completed
				if debug {
					logcmd.Debugf("Request %s completed successfully", reqID)
					spew.Dump(status)
				}
				// Request is complete, unmarshal the result data
				if status.Status.Data != "" {
					responseData = &apispec.GetPodsResponseData{}
					dataBytes := []byte(status.Status.Data)
					if err := protojson.Unmarshal(dataBytes, responseData); err != nil {
						return nil, fmt.Errorf("error unmarshaling response data: %v", err)
					}
					break
				}
			} else if status.Status.IsFailed() { // Assuming 3 = error
				if debug {
					logcmd.Debugf("Request %s failed", reqID)
				}
				if len(status.Status.ErrorInfo) > 0 {
					return nil, fmt.Errorf("request failed: %s", status.Status.ErrorInfo[0])
				}
				return nil, fmt.Errorf("request failed with unknown error")
			} else {
				// Still processing, wait and try again
				fmt.Printf("Request in progress, status: %d\n", status.Status.Status)
				time.Sleep(1 * time.Second)
			}
		}
	}

	return responseData, nil
}

// Helper function to format age similar to kubectl
func formatAge(d time.Duration) string {
	d = d.Round(time.Second)

	if d.Hours() >= 24*365 {
		years := int(d.Hours() / (24 * 365))
		return fmt.Sprintf("%dy", years)
	} else if d.Hours() >= 24*30 {
		months := int(d.Hours() / (24 * 30))
		return fmt.Sprintf("%dM", months)
	} else if d.Hours() >= 24 {
		days := int(d.Hours() / 24)
		hours := int(d.Hours()) % 24

		if hours > 0 {
			return fmt.Sprintf("%dd%dh", days, hours)
		}
		return fmt.Sprintf("%dd", days)
	} else if d.Hours() >= 1 {
		hours := int(d.Hours())
		minutes := int(d.Minutes()) % 60

		if minutes > 0 {
			return fmt.Sprintf("%dh%dm", hours, minutes)
		}
		return fmt.Sprintf("%dh", hours)
	} else if d.Minutes() >= 1 {
		minutes := int(d.Minutes())
		seconds := int(d.Seconds()) % 60

		if seconds > 0 {
			return fmt.Sprintf("%dm%ds", minutes, seconds)
		}
		return fmt.Sprintf("%dm", minutes)
	} else {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
}
