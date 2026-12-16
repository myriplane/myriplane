// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/manifoldco/promptui"
	"github.com/myriplane/config"
	"github.com/myriplane/log"
	clusterspec "github.com/myriplane/pkg/apispec/v1/cluster"
	tenantspec "github.com/myriplane/pkg/apispec/v1/tenant"
	"github.com/myriplane/pkg/utils"
	"github.com/myriplane/pkg/utils/request"
	"github.com/spf13/cobra"
	"google.golang.org/protobuf/encoding/protojson"
)

type ClusterAccessType string

const (
	VirtualCluster   ClusterAccessType = "virtualcluster"
	DedicatedCluster ClusterAccessType = "dedicated"
)

type KubeconfigOption struct {
	Display     string
	Kubeconfig  *tenantspec.TenantKubeconfig
	ClusterName string
	TenantName  string
	AccessType  ClusterAccessType
}

// detectAccessType determines if this is a virtual cluster or dedicated cluster access
func detectAccessType(kc *tenantspec.TenantKubeconfig) ClusterAccessType {
	// Parse UUID to detect cluster type
	// Virtual clusters: {host-cluster-uuid}-{vc-name} format (>5 parts when split by '-')
	// Dedicated clusters: standard 5-part UUID format
	uuidParts := strings.Split(kc.Uuid, "-")

	if len(uuidParts) > 5 {
		// Extended UUID indicates virtual cluster
		return VirtualCluster
	}

	// Standard 5-part UUID indicates dedicated cluster
	return DedicatedCluster
}

// fetchClusterNames fetches cluster information and returns a map of UUID to human-readable name
func fetchClusterNames(ctx context.Context, reqfactory *request.ReqFactory) (map[string]string, error) {
	clusterMap := make(map[string]string)

	// Always use HTTP for clusters as GRPC is not supported for cluster listing
	req := &clusterspec.ListClustersRequest{
		Wide: false,
	}

	resp, err := reqfactory.Send(ctx, http.MethodPost, config.CtlAPIPath("api", "v1", "clusters", "list"), req)
	if err != nil {
		return clusterMap, fmt.Errorf("error fetching clusters: %v", err)
	}

	if resp.Body != nil {
		bodyb, err := utils.ReadCloserToBytes(resp.Body)
		if err != nil {
			return clusterMap, fmt.Errorf("error reading cluster response: %v", err)
		}

		var respinfo clusterspec.ListClustersResponse
		err = protojson.Unmarshal(bodyb, &respinfo)
		if err != nil {
			return clusterMap, fmt.Errorf("error unmarshalling cluster response: %v", err)
		}

		// Create UUID to name mapping
		for _, cluster := range respinfo.Clusters {
			if cluster.Uuid != "" && cluster.Name != "" {
				clusterMap[cluster.Uuid] = cluster.Name
			}
		}
	}

	return clusterMap, nil
}

func CmdContextShell(cmd *cobra.Command, args []string) error {
	SetLogLevel()
	conf := config.GetCtlConfig()
	logcmd := log.GetSubLogger("context")

	// Get tenant flag to determine if admin privileges are needed
	tenantFlag, _ := cmd.Flags().GetString("tenant")
	var requestedContextName string
	if len(args) > 0 {
		requestedContextName = args[0]
	}
	requestedClusterName, _ := cmd.Flags().GetString("cluster") // Add --cluster flag to your command

	// Validate config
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

	// Only require admin privileges when --tenant flag is explicitly provided
	// This allows regular users to use the tool without --tenant (auto-detect their tenant)
	// While requiring admin privileges for cross-tenant access
	if tenantFlag != "" {
		// Admin privileges required for explicit tenant specification
		if _, err := EnsureAdminPrivileges(); err != nil {
			return fmt.Errorf("admin privileges required when using --tenant flag: %v", err)
		}
		logcmd.Debugf("Admin privileges confirmed for tenant access: %s", tenantFlag)
	} else {
		// Regular user mode - no admin privileges required
		// TODO: Implement tenant auto-detection from user token
		// For now, require the tenant flag until we implement token-based detection
		return fmt.Errorf("--tenant flag is required (tenant auto-detection not yet implemented)")
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(config.GetCtlRuntimeConfig().Timeout)*time.Second)
	defer cancel()

	reqfactory, err := GetReqFactoryForConfig()
	if err != nil {
		return fmt.Errorf("could not create request: %v", err)
	}

	// Parse tenant (support both name:tenant and uuid:tenant formats)
	var tenantName, tenantUuid string
	if strings.HasPrefix(tenantFlag, "name:") {
		tenantName = strings.TrimPrefix(tenantFlag, "name:")
	} else if strings.HasPrefix(tenantFlag, "uuid:") {
		tenantUuid = strings.TrimPrefix(tenantFlag, "uuid:")
	} else {
		// Default to name if no prefix
		tenantName = tenantFlag
	}

	// Fetch kubeconfigs
	kubeconfigs, err := fetchKubeconfigs(ctx, reqfactory, tenantUuid, tenantName)
	if err != nil {
		return err
	}

	if len(kubeconfigs) == 0 {
		fmt.Printf("No kubeconfigs found for tenant: %s\n", tenantFlag)
		return nil
	}

	// Fetch cluster names for mapping UUIDs to human-readable names
	clusterMap, err := fetchClusterNames(ctx, reqfactory)
	if err != nil {
		logcmd.Warnf("Could not fetch cluster names, using IDs: %v", err)
	}

	// Create menu options with proper cluster name extraction
	options := make([]KubeconfigOption, 0, len(kubeconfigs))
	fmt.Printf("Found %d kubeconfigs for tenant %s\n", len(kubeconfigs), tenantFlag)

	// 🧪 TEST: Add a simulated dedicated cluster (4th entry)
	// fmt.Printf("🧪 TEST: Adding simulated dedicated cluster as 4th option\n")
	// testKubeconfig := &tenantspec.TenantKubeconfig{
	//     Name: "prod-cluster",
	//     Uuid: "87a5b4a8-3104-4610-a479-ae5c560a8923", // Standard 5-part UUID (no VC suffix)
	//     Kubeconfig: "apiVersion: v1\nclusters:\n- cluster:\n    insecure-skip-tls-verify: true\n    server: https://prod-cluster.example.com:6443\n  name: prod-cluster\ncontexts:\n- context:\n    cluster: prod-cluster\n    user: admin\n  name: default\ncurrent-context: default\nusers:\n- name: admin\n  user:\n    token: fake-dedicated-token",
	// }

	// Add the test kubeconfig to the list (don't modify existing ones)
	// kubeconfigs = append(kubeconfigs, testKubeconfig)

	for _, kc := range kubeconfigs {
		accessType := detectAccessType(kc)
		var display string
		var clusterName string

		switch accessType {
		case VirtualCluster:
			// Existing VC logic
			var clusterUuid string
			if strings.Contains(kc.Uuid, "-") {
				parts := strings.Split(kc.Uuid, "-")
				if len(parts) >= 5 { // UUID format: xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx-vcname
					clusterUuid = strings.Join(parts[:5], "-") // Take first 5 parts = full UUID
				}
			}

			// Get cluster name from mapping
			physicalCluster := "local-cluster"
			if clusterUuid != "" {
				if mappedName, exists := clusterMap[clusterUuid]; exists && mappedName != "" {
					physicalCluster = mappedName
				} else {
					// Fallback to abbreviated UUID
					if len(clusterUuid) >= 8 {
						physicalCluster = clusterUuid[:8] + "..."
					} else {
						physicalCluster = clusterUuid
					}
				}
			}

			clusterName = physicalCluster
			display = fmt.Sprintf("%-20s %-15s (%s)", kc.Name, "virtualcluster", physicalCluster)

		case DedicatedCluster:
			// For dedicated clusters, the kubeconfig name IS the cluster name
			clusterName = kc.Name
			display = fmt.Sprintf("%-20s %-15s", kc.Name, "dedicated")
		}

		options = append(options, KubeconfigOption{
			Display:     display,
			Kubeconfig:  kc,
			ClusterName: clusterName,
			TenantName:  tenantFlag,
			AccessType:  accessType,
		})
	}

	if len(options) == 0 {
		return fmt.Errorf("no kubeconfigs found for tenant %s", tenantFlag)
	}

	if requestedContextName != "" {
		var matches []KubeconfigOption
		for _, opt := range options {
			if opt.Kubeconfig.Name == requestedContextName {
				// If cluster flag is set, match host cluster too
				if requestedClusterName == "" || opt.ClusterName == requestedClusterName {
					matches = append(matches, opt)

				}
			}
		}
		if len(matches) == 1 {
			// Unique match, launch directly
			selected := matches[0]
			return launchShellWithKubeconfig(selected.Kubeconfig, selected.ClusterName, tenantFlag, selected.AccessType)

		} else if len(matches) > 1 {
			// Ambiguous, print options and require --cluster
			fmt.Printf("Multiple contexts named '%s' found:\n", requestedContextName)
			for _, m := range matches {
				fmt.Printf("  %s (%s)\n", m.Kubeconfig.Name, m.ClusterName)
			}
			fmt.Println("Please specify --cluster <name> to disambiguate.")
			return nil
		} else {
			fmt.Printf("No context named '%s' found for tenant %s\n", requestedContextName, tenantFlag)
			return nil
		}
	}

	fmt.Println("Select a context")

	// Interactive menu with enhanced templates
	templates := &promptui.SelectTemplates{
		Label:    "{{ . }}",
		Active:   "{{ .Display | cyan }}",
		Inactive: "{{ .Display | white }}",
		Selected: "{{ .Display | green }}",
		Details: `
--------- Selected Context ---------
{{- if eq .AccessType "virtualcluster" }}
{{ "Virtual Cluster:" | faint }}	{{ .Kubeconfig.Name | bold }}
{{ "Host Cluster:" | faint }}	{{ .ClusterName | bold }}
{{- else }}
{{ "Dedicated Cluster:" | faint }}	{{ .Kubeconfig.Name | bold }}
{{ "Access Type:" | faint }}	{{ "Direct" | bold }}
{{- end }}
{{ "Tenant:" | faint }}	{{ .TenantName | bold }}`,
	}

	searcher := func(input string, index int) bool {
		option := options[index]
		name := strings.ReplaceAll(strings.ToLower(option.Display), " ", "")
		input = strings.ReplaceAll(strings.ToLower(input), " ", "")
		return strings.Contains(name, input)
	}

	prompt := promptui.Select{
		Label:     "Cluster             Type",
		Items:     options,
		Templates: templates,
		Size:      10,
		Searcher:  searcher,
		HideHelp:  true,
	}

	i, _, err := prompt.Run()
	if err != nil {
		fmt.Printf("Selection cancelled\n")
		return nil
	}

	selected := options[i]

	// Launch shell with selected kubeconfig
	return launchShellWithKubeconfig(selected.Kubeconfig, selected.ClusterName, tenantFlag, selected.AccessType)
}

func fetchKubeconfigs(ctx context.Context, reqfactory *request.ReqFactory, tenantUuid, tenantName string) ([]*tenantspec.TenantKubeconfig, error) {
	var tenantUuids, tenantNames []string
	if tenantUuid != "" {
		tenantUuids = []string{tenantUuid}
	}
	if tenantName != "" {
		tenantNames = []string{tenantName}
	}

	req := &tenantspec.ExportTenantKubeconfigsRequest{
		TenantUuid: tenantUuids,
		TenantName: tenantNames,
	}

	logcmd := log.GetSubLogger("fetchKubeconfigs")

	// Try HTTP first (preferred for client tools like kubectl)
	logcmd.Debugf("Attempting HTTP connection (client-tool preferred)")

	// Try the OpenAPI documented endpoint first: POST /api/v1/export_tenant_kubeconfigs
	postUrl := config.CtlAPIPath("api", "v1", "export_tenant_kubeconfigs")
	logcmd.Debugf("Trying POST %s", postUrl)
	resp, httpErr := reqfactory.Send(ctx, http.MethodPost, postUrl, req)
	if httpErr == nil && resp.Body != nil {
		bodyb, readErr := utils.ReadCloserToBytes(resp.Body)
		if readErr == nil {
			logcmd.Debugf("HTTP POST response body: %s", string(bodyb))
			var httpRes tenantspec.ExportTenantKubeconfigsResponse
			if jsonErr := json.Unmarshal(bodyb, &httpRes); jsonErr == nil && httpRes.Status == "ok" {
				// Convert map to slice
				kubeconfigs := make([]*tenantspec.TenantKubeconfig, 0, len(httpRes.Kubeconfigs))
				for _, kc := range httpRes.Kubeconfigs {
					kubeconfigs = append(kubeconfigs, kc)
				}
				logcmd.Infof("🌐 Protocol: HTTP POST - Successfully fetched %d kubeconfigs", len(kubeconfigs))
				return kubeconfigs, nil
			} else {
				logcmd.Debugf("POST endpoint failed to parse response or bad status: %v (status: %s)", jsonErr, httpRes.Status)
			}
		} else {
			logcmd.Debugf("POST endpoint failed to read response: %v", readErr)
		}
	}

	// If POST fails, try the protobuf defined endpoint: GET /api/v1/kubeconfigs
	getUrl := config.CtlAPIPath("api", "v1", "kubeconfigs")
	// For GET, we need to pass tenant params in query string
	if len(tenantUuids) > 0 || len(tenantNames) > 0 {
		queryParams := url.Values{}
		for _, uuid := range tenantUuids {
			queryParams.Add("tenant_uuid", uuid)
		}
		for _, name := range tenantNames {
			queryParams.Add("tenant_name", name)
		}
		if len(queryParams) > 0 {
			getUrl += "?" + queryParams.Encode()
		}
	}
	logcmd.Debugf("POST failed (%v), trying GET %s", httpErr, getUrl)
	resp, httpErr = reqfactory.Send(ctx, http.MethodGet, getUrl, nil)
	if httpErr == nil && resp.Body != nil {
		bodyb, readErr := utils.ReadCloserToBytes(resp.Body)
		if readErr == nil {
			var httpRes tenantspec.ExportTenantKubeconfigsResponse
			if jsonErr := json.Unmarshal(bodyb, &httpRes); jsonErr == nil && httpRes.Status == "ok" {
				// Convert map to slice
				kubeconfigs := make([]*tenantspec.TenantKubeconfig, 0, len(httpRes.Kubeconfigs))
				for _, kc := range httpRes.Kubeconfigs {
					kubeconfigs = append(kubeconfigs, kc)
				}
				logcmd.Debugf("🌐 Protocol: HTTP GET - Successfully fetched %d kubeconfigs", len(kubeconfigs))
				return kubeconfigs, nil
			} else {
				logcmd.Debugf("GET endpoint failed to parse response or bad status: %v (status: %s)", jsonErr, httpRes.Status)
			}
		} else {
			logcmd.Debugf("GET endpoint failed to read response: %v", readErr)
		}
	}

	// Fallback to GRPC if HTTP endpoints are not available
	logcmd.Debugf("HTTP failed (%v), falling back to gRPC", httpErr)
	grpcaddr := config.CtlBaseURL()
	logcmd.Debugf("Attempting GRPC connection to: %s", grpcaddr)
	grpcconn, err := reqfactory.GetGRPCConn(grpcaddr)
	if err == nil {
		// GRPC is available, use it as fallback
		defer func() { _ = grpcconn.Close() }()
		svc := tenantspec.NewTenantServiceClient(grpcconn)
		res, err := svc.ExportTenantKubeconfigs(ctx, req)
		if err != nil {
			return nil, fmt.Errorf("error fetching kubeconfigs via gRPC fallback: %v", err)
		}

		if res.Status != "ok" {
			return nil, fmt.Errorf("failed to fetch kubeconfigs: %s", res.Status)
		}

		// Convert map to slice
		kubeconfigs := make([]*tenantspec.TenantKubeconfig, 0, len(res.Kubeconfigs))
		for _, kc := range res.Kubeconfigs {
			kubeconfigs = append(kubeconfigs, kc)
		}
		logcmd.Infof("⚡ Protocol: gRPC - Successfully fetched %d kubeconfigs", len(kubeconfigs))
		return kubeconfigs, nil
	}

	// All methods failed
	return nil, fmt.Errorf("failed to fetch kubeconfigs: HTTP failed (%v), gRPC failed (%v)", httpErr, err)
}

func launchShellWithKubeconfig(kubeconfig *tenantspec.TenantKubeconfig, clusterName string, tenantName string, accessType ClusterAccessType) error {
	// Create temp file
	f, fpath := createUniqueTempFile(kubeconfig.Name)
	defer func() {
		if err := os.Remove(fpath); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "Error removing temporary kubeconfig file: %v\n", err)
		}
	}()

	// Write kubeconfig
	if _, err := f.WriteString(kubeconfig.Kubeconfig); err != nil {
		_ = f.Close()
		return fmt.Errorf("error writing kubeconfig to temp file: %v", err)
	}
	_ = f.Close()

	// Find shell and args - use non-login interactive shell so .bashrc gets sourced
	shellPath := findCurrentShell()
	shellArgs := shellArgsFor(shellPath, false)

	fmt.Printf("Launching kubectl context subshell for:\n")
	if accessType == VirtualCluster {
		fmt.Printf("   Virtual Cluster: %s\n", kubeconfig.Name)
		fmt.Printf("   Host Cluster: %s\n", clusterName)
	} else {
		fmt.Printf("   Dedicated Cluster: %s\n", kubeconfig.Name)
		fmt.Printf("   Access Type: Direct\n")
	}
	fmt.Printf("   Tenant: %s\n", tenantName)
	fmt.Printf("\nYou are now in a SUBSHELL with kubectl configured for this context.\n")
	fmt.Printf("Type 'exit' to return to your parent shell and normal kubectl context 🏠\n\n")

	// Create environment variables for the subshell
	envVars := map[string]string{
		"KUBECONFIG":      fpath,
		"MYRITENANT":      tenantName,
		"MYRIVCNAME":      kubeconfig.Name,
		"MYRICLUSTERNAME": clusterName,
		"MYRIVCUUID":      kubeconfig.Uuid,
	}

	// Add shell prompt customization to indicate we're in a kubectl context
	shellName := filepath.Base(shellPath)
	contextIndicator := fmt.Sprintf("[myri:%s]", kubeconfig.Name)

	switch shellName {
	case "bash":
		// Customize bash prompt to show kubectl context
		if currentPS1 := os.Getenv("PS1"); currentPS1 != "" {
			envVars["PS1"] = contextIndicator + " " + currentPS1
		} else {
			envVars["PS1"] = contextIndicator + " \\u@\\h:\\w$ "
		}
		// Also set a marker that can be used in prompt functions
		envVars["MYRI_KUBECTL_CONTEXT"] = kubeconfig.Name
	case "zsh":
		// Customize zsh prompt to show kubectl context
		if currentPS1 := os.Getenv("PS1"); currentPS1 != "" {
			envVars["PS1"] = contextIndicator + " " + currentPS1
		} else {
			envVars["PS1"] = contextIndicator + " %n@%m:%~$ "
		}
		// Also set PROMPT for zsh compatibility
		envVars["PROMPT"] = envVars["PS1"]
		envVars["MYRI_KUBECTL_CONTEXT"] = kubeconfig.Name
	case "fish":
		// For fish shell, we'll set a custom variable that can be used in fish_prompt
		envVars["MYRI_KUBECTL_CONTEXT"] = kubeconfig.Name
	default:
		// For other shells, try to set PS1 and the context variable
		if currentPS1 := os.Getenv("PS1"); currentPS1 != "" {
			envVars["PS1"] = contextIndicator + " " + currentPS1
		} else {
			envVars["PS1"] = contextIndicator + " $ "
		}
		envVars["MYRI_KUBECTL_CONTEXT"] = kubeconfig.Name
	}

	// Launch shell with environment - this creates a proper subshell
	return utils.ExecWithEnvCommandStartAndWait(shellPath, shellArgs, envVars)
}
