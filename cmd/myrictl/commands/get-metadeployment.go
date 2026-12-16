// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/myriplane/config"
	"github.com/myriplane/log"
	v1 "github.com/myriplane/pkg/apiobjects/v1"
	metaspec "github.com/myriplane/pkg/apispec/v1/metadeployment"
	"github.com/myriplane/pkg/utils"
	"github.com/spf13/cobra"
	"google.golang.org/protobuf/encoding/protojson"
)

// clusterScopedResources defines Kubernetes resource types that are cluster-scoped (not namespaced)
var clusterScopedResources = map[string]bool{
	"ClusterRole":                    true,
	"ClusterRoleBinding":             true,
	"PersistentVolume":               true,
	"StorageClass":                   true,
	"Namespace":                      true,
	"Node":                           true,
	"CustomResourceDefinition":       true,
	"PriorityClass":                  true,
	"CSIDriver":                      true,
	"CSINode":                        true,
	"VolumeAttachment":               true,
	"MutatingWebhookConfiguration":   true,
	"ValidatingWebhookConfiguration": true,
	"CertificateSigningRequest":      true,
	"APIService":                     true,
	"IngressClass":                   true,
	"RuntimeClass":                   true,
}

func CmdGetMetaDeployments(cmd *cobra.Command, args []string) error {
	outputFormat, _ := cmd.Flags().GetString("output")
	SetLogLevel()
	// Streamlined validation
	conf := config.GetCtlConfig()
	logcmd := log.GetSubLogger("get-clusters")
	if err := validateConfig(conf, logcmd); err != nil {
		return err
	}

	// Ensure admin privileges are available (auto-detects admin token)
	if _, err := EnsureAdminPrivileges(); err != nil {
		return err
	}
	// Make the request factory
	reqfactory, err := GetReqFactoryForConfig()
	if err != nil {
		err = fmt.Errorf("could not create request: %v", err)
		return err
	}

	filter := v1.MetaDeploymentFilter{}
	// Always request wide data to ensure consistent status calculation across all output formats
	// The K8s resource status is essential for accurate deployment status reporting
	wideoutput := true
	tenantFilter := config.GetCtlRuntimeConfig().Tenant

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(config.GetCtlRuntimeConfig().Timeout)*time.Second)
	defer cancel()

	reqmeta := &metaspec.ListMDRequest{
		Wide:   &wideoutput,
		Filter: &filter,
	}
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
				filter.ByTenantName = append(filter.ByTenantName, strings.TrimPrefix(tenant, "name:"))
			} else if strings.HasPrefix(tenant, "id:") {
				filter.ByTenantUUID = append(filter.ByTenantUUID, strings.TrimPrefix(tenant, "id:"))
			} else { // If no prefix, try as name
				filter.ByTenantName = append(filter.ByTenantName, strings.TrimPrefix(tenant, "name:"))
			}
		}
	} else {
		reqmeta.Filter = nil
	}

	if config.GetCtlRuntimeConfig().GrpcIfPossible {
		return fmt.Errorf("GRPC not supported")
	} else {
		resp, err := reqfactory.Send(ctx, http.MethodPost, config.CtlAPIPath("api", "v1", "meta", "list"), reqmeta)
		if err != nil {
			logcmd.Errorf("Error sending request: %v", err)
			return err
		}

		if resp.StatusCode != http.StatusOK {
			logcmd.Errorf("Error on request. %s\n%v", resp.Status, resp.Body)
		} else {
			var respinfo metaspec.ListMDResponse
			if resp.Body != nil {
				bodyb, err := utils.ReadCloserToBytes(resp.Body)
				if err != nil {
					logcmd.Errorf("Error reading response: %v", err)
					return fmt.Errorf("error reading response: %v", err)
				}
				err = protojson.Unmarshal(bodyb, &respinfo)
				if err != nil {
					if config.GetCtlConfig().Debug {
						details := utils.GetJSONErrorContextPretty(err, bodyb)
						logcmd.Errorf("Error unmarshalling response: %v", err)
						logcmd.Errorf("Error context: %v", details)
						os.Exit(2)
					} else {
						details := utils.GetJSONErrorContext(err, bodyb)
						logcmd.Errorf("Error unmarshalling response: %v", err)
						logcmd.Errorf("Error context: %v", details)
						os.Exit(2)
					}
					return err
				}
				if len(respinfo.MetaDeployments) == 0 {
					fmt.Println("No metadeployments found.")
					return nil
				}
				currentTime := time.Now()

				if respinfo.MetaDeployments != nil {
					// Sort alphabetically
					sort.Slice(respinfo.MetaDeployments, func(i, j int) bool {
						return respinfo.MetaDeployments[i].Name < respinfo.MetaDeployments[j].Name
					})

					w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
					switch outputFormat {
					case "wide":
						printMetadeploymentWide(w, respinfo.MetaDeployments, currentTime, respinfo.Tenants, respinfo.K8SObjects)
					case "json":
						if err := printMetadeploymentJSON(respinfo.MetaDeployments); err != nil {
							return err
						}
					case "tree", "detailed":
						if err := printMetadeploymentTree(respinfo.MetaDeployments, currentTime, respinfo.Tenants, respinfo.K8SObjects); err != nil {
							return err
						}
					// case "yaml":
					// 	if err := printMetadeploymentYAML(respinfo.MetaDeployments); err != nil {
					// 		return err
					// 	}
					default:

						printMetadeployment(w, respinfo.MetaDeployments, currentTime, respinfo.Tenants, respinfo.K8SObjects)

					}
				}
			}
		}
	}

	return nil
}

func printMetadeploymentWide(w *tabwriter.Writer, metadeployments []*v1.MetaDeployment, currentTime time.Time, tenants map[string]*v1.Tenant, k8sobjs map[string]*v1.TrackedK8SObj) {
	_, _ = fmt.Fprintln(w, "NAME\tTENANT\tCOMPONENT\tSTATUS\tAGE\tTARGET-CLUSTERS\tTARGET-VCS\tNAMESPACE\tKIND\tRES-NAME\tRES-STATUS")

	// Build tenant lookup map
	tenantMap := make(map[string]*v1.Tenant)
	for _, tenant := range tenants {
		if tenant != nil && tenant.Uuid != "" {
			tenantMap[tenant.Uuid] = tenant
		}
	}

	for i, md := range metadeployments {
		// Add separator line between metadeployments (except before the first one)
		if i > 0 {
			_, _ = fmt.Fprintln(w, "\t\t\t\t\t\t\t\t\t\t")
		}

		age := utils.FormatDuration(currentTime.Sub(nanosToTime(md.Created)))

		// Get tenant name with proper lookup
		tenantName := "Unknown"
		if md.TenantUuid != "" {
			if tenant, found := tenantMap[md.TenantUuid]; found && tenant != nil {
				tenantName = tenant.Name
			} else {
				// Fallback to shortened UUID
				tenantName = md.TenantUuid
				if len(tenantName) > 8 {
					tenantName = tenantName[:8] + "..."
				}
			}
		}

		// Sort deployment names for consistent output
		deploymentNames := make([]string, 0, len(md.Deployments))
		for name := range md.Deployments {
			deploymentNames = append(deploymentNames, name)
		}
		sort.Strings(deploymentNames)

		// Track if this is the first line for the metadeployment
		isFirstLine := true

		// Print lines per K8s resource within each component (deployment)
		for _, deploymentName := range deploymentNames {
			deployment := md.Deployments[deploymentName]

			// Calculate component status from K8s resources
			displayStatus := "unknown"

			if deployment.DeploymentTxt != "" {
				resources := parseKubernetesResources(deployment.DeploymentTxt)
				if len(resources) > 0 {
					// Collect status of all K8s resources for this deployment
					//var resourceStatuses []string (unused)
					hasOK := false
					hasFailed := false
					hasPending := false
					hasUnknown := false

					for _, resource := range resources {
						status := findK8sResourceStatus(resource, k8sobjs)
						//resourceStatuses = append(resourceStatuses, status) // collected but not used in current logic

						statusUpper := strings.ToUpper(status)
						if strings.Contains(statusUpper, "OK") {
							hasOK = true
						} else if strings.Contains(statusUpper, "FAILED") {
							hasFailed = true
						} else if strings.Contains(statusUpper, "PENDING") {
							hasPending = true
						} else {
							hasUnknown = true
						}
					}

					// Derive component status based on resource statuses
					if hasFailed {
						displayStatus = "failed"
					} else if hasPending {
						displayStatus = "pending"
					} else if hasOK && !hasUnknown {
						displayStatus = "deployed"
					} else if hasOK {
						displayStatus = "partial"
					} else {
						displayStatus = "unknown"
					}
				}
			}

			componentStatus := displayStatus

			// Build cluster targets for this deployment
			clusterTargets := "none"
			if len(deployment.Clusters) > 0 {
				// Use deployment-specific cluster targets
				clusterNames := make([]string, len(deployment.Clusters))
				for j, cluster := range deployment.Clusters {
					clusterNames[j] = cluster.Name
				}
				clusterTargets = strings.Join(clusterNames, ",")
			} else if len(deployment.VirtualClusters) > 0 {
				// Extract cluster names from VC assignments
				clusterNameSet := make(map[string]bool)
				for _, vc := range deployment.VirtualClusters {
					if vc.ClusterName != "" {
						clusterNameSet[vc.ClusterName] = true
					}
				}
				if len(clusterNameSet) > 0 {
					clusterNames := make([]string, 0, len(clusterNameSet))
					for clusterName := range clusterNameSet {
						clusterNames = append(clusterNames, clusterName)
					}
					sort.Strings(clusterNames) // Sort for consistent output
					clusterTargets = strings.Join(clusterNames, ",")
				}
			} else if md.Clusters != nil {
				// Fall back to metadeployment-level cluster targets
				if md.Clusters.DeployOn == "all" {
					clusterTargets = "all-clusters"
				} else if md.Clusters.DeployOn == "any" {
					clusterTargets = "any-cluster"
				} else if len(md.Clusters.Clusters) > 0 {
					clusterNames := make([]string, len(md.Clusters.Clusters))
					for j, cluster := range md.Clusters.Clusters {
						clusterNames[j] = cluster.Name
					}
					clusterTargets = strings.Join(clusterNames, ",")
				}
			}

			// Build VC targets for this deployment
			vcTargets := "none"
			if len(deployment.VirtualClusters) > 0 {
				// Use deployment-specific VC targets
				vcNames := make([]string, len(deployment.VirtualClusters))
				for j, vc := range deployment.VirtualClusters {
					vcNames[j] = vc.Name
				}
				vcTargets = strings.Join(vcNames, ",")
			} else if md.VirtualClusters != nil {
				// Fall back to metadeployment-level VC targets
				if md.VirtualClusters.PerCluster == "all" {
					vcTargets = "all-vcs"
				} else if len(md.VirtualClusters.Vcs) > 0 {
					vcNames := make([]string, len(md.VirtualClusters.Vcs))
					for j, vc := range md.VirtualClusters.Vcs {
						vcNames[j] = vc.Name
					}
					vcTargets = strings.Join(vcNames, ",")
				}
			}

			// Parse K8s resources and show one line per resource
			if deployment.DeploymentTxt != "" {
				resources := parseKubernetesResources(deployment.DeploymentTxt)
				if len(resources) > 0 {
					// Show one line per K8s resource
					for i, resource := range resources {
						// Show app info only on first line
						appDisplay := ""
						ageDisplay := ""
						tenantDisplay := ""
						componentDisplay := ""
						statusDisplay := ""
						clusterDisplay := ""
						vcDisplay := ""

						if isFirstLine {
							appDisplay = md.Name
							tenantDisplay = tenantName
							ageDisplay = age
						}

						// Show component info only on first resource of this component
						if i == 0 {
							componentDisplay = deploymentName
							statusDisplay = componentStatus
							clusterDisplay = clusterTargets
							vcDisplay = vcTargets
						}

						// Get namespace or "-" for cluster-scoped resources
						namespaceDisplay := resource.Namespace
						if namespaceDisplay == "" {
							namespaceDisplay = "-"
						}

						// Find the status of this K8s resource
						resourceStatus := findK8sResourceStatus(resource, k8sobjs)

						_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
							appDisplay,
							tenantDisplay,
							componentDisplay,
							statusDisplay,
							ageDisplay,
							clusterDisplay,
							vcDisplay,
							namespaceDisplay,
							resource.Kind,
							resource.Name,
							resourceStatus)

						isFirstLine = false
					}
				} else {
					// No resources found, show one line for the component
					appDisplay := ""
					ageDisplay := ""
					tenantDisplay := ""

					if isFirstLine {
						appDisplay = md.Name
						tenantDisplay = tenantName
						ageDisplay = age
					}

					_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
						appDisplay,
						tenantDisplay,
						deploymentName,
						componentStatus,
						ageDisplay,
						clusterTargets,
						vcTargets,
						"-",
						"-",
						"(no resources)",
						"-")

					isFirstLine = false
				}
			} else {
				// No component text, show one line for the component
				appDisplay := ""
				ageDisplay := ""
				tenantDisplay := ""

				if isFirstLine {
					appDisplay = md.Name
					tenantDisplay = tenantName
					ageDisplay = age
				}

				_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
					appDisplay,
					tenantDisplay,
					deploymentName,
					componentStatus,
					ageDisplay,
					clusterTargets,
					vcTargets,
					"-",
					"-",
					"(no content)",
					"-")

				isFirstLine = false
			}
		}

	}
	_ = w.Flush()
}

// namespacesMatch checks if a resource namespace matches a tracked object's namespace.
// Handles cluster-scoped resources (empty namespace, "_cluster_") and the case where
// "default" namespace might be stored as empty by some systems.
func namespacesMatch(resourceNS, trackedNS string) bool {
	// Cluster-scoped: resource has no namespace, tracked obj also indicates cluster-scoped
	if resourceNS == "" && (trackedNS == "" || trackedNS == "_cluster_") {
		return true
	}
	// Exact namespace match
	if resourceNS == trackedNS {
		return true
	}
	// Some systems might store default namespace as empty
	if resourceNS == "default" && trackedNS == "" {
		return true
	}
	return false
}

// findMatchingTrackedObj finds the tracked K8s object matching the given resource
// by kind, name, and namespace. Returns nil if no match is found.
func findMatchingTrackedObj(resource KubernetesResource, k8sobjs map[string]*v1.TrackedK8SObj) *v1.TrackedK8SObj {
	for _, trackedObj := range k8sobjs {
		if trackedObj.Kind == resource.Kind && trackedObj.Name == resource.Name && namespacesMatch(resource.Namespace, trackedObj.Namespace) {
			return trackedObj
		}
	}
	return nil
}

// findK8sResourceStatus looks up the runtime status of a K8s resource
func findK8sResourceStatus(resource KubernetesResource, k8sobjs map[string]*v1.TrackedK8SObj) string {
	if k8sobjs == nil {
		return "unknown"
	}

	trackedObj := findMatchingTrackedObj(resource, k8sobjs)
	if trackedObj == nil {
		return "not-found"
	}

	// Return clean status without Unicode icons for better alignment
	statusUpper := strings.ToUpper(trackedObj.DeploymentStatus)
	switch statusUpper {
	case "OK":
		return "OK"
	case "FAILED":
		return "FAILED"
	case "PENDING":
		return "PENDING"
	case "DELETING":
		return "DELETING"
	case "DELETED":
		return "DELETED"
	case "CANCELLED", "CANCELED":
		return "CANCELLED"
	default:
		if trackedObj.DeploymentStatus != "" {
			return trackedObj.DeploymentStatus
		}
		return "unknown"
	}
}

func printMetadeploymentJSON(metadeployments []*v1.MetaDeployment) error {
	jsonData, err := json.MarshalIndent(metadeployments, "", "  ")
	if err != nil {
		return fmt.Errorf("error marshalling metadeployments to JSON: %v", err)
	}
	fmt.Println(string(jsonData))
	return nil
}

// printMetadeploymentTree provides a hierarchical view of metadeployments with their deployment contents
// Format is designed to be both human-readable and script-friendly
func printMetadeploymentTree(metadeployments []*v1.MetaDeployment, now time.Time, tenants map[string]*v1.Tenant, k8sobjs map[string]*v1.TrackedK8SObj) error {
	// Build tenant lookup map
	tenantMap := make(map[string]*v1.Tenant)
	for _, tenant := range tenants {
		if tenant != nil && tenant.Uuid != "" {
			tenantMap[tenant.Uuid] = tenant
		}
	}

	for i, md := range metadeployments {
		if i > 0 {
			fmt.Println() // Separator between metadeployments
		}

		age := utils.FormatDuration(now.Sub(nanosToTime(md.Created)))

		// Get tenant name
		tenantName := "Unknown"
		if md.TenantUuid != "" {
			if tenant, found := tenantMap[md.TenantUuid]; found && tenant != nil {
				tenantName = tenant.Name
			} else {
				tenantName = md.TenantUuid
				if len(tenantName) > 12 {
					tenantName = tenantName[:12] + "..."
				}
			}
		}

		// MetaDeployment header
		fmt.Printf("METADEPLOYMENT: %s\n", md.Name)
		if md.Uuid != "" {
			fmt.Printf("├── UUID: %s\n", md.Uuid)
		}
		fmt.Printf("├── STATUS: %s\n", md.Status)
		fmt.Printf("├── AGE: %s\n", age)
		updatedAgo := utils.FormatDuration(now.Sub(nanosToTime(md.Updated)))
		fmt.Printf("├── UPDATED: %s ago\n", updatedAgo)
		fmt.Printf("├── VERSION: v%d\n", md.Version)
		fmt.Printf("├── TENANT: %s\n", tenantName)
		if md.Description != "" {
			fmt.Printf("├── DESCRIPTION: %s\n", md.Description)
		}
		if md.Failures > 0 {
			fmt.Printf("├── FAILURES: %d\n", md.Failures)
		}

		// Count total tracked resources
		totalTracked := 0
		for _, deployment := range md.Deployments {
			totalTracked += len(deployment.Tracking)
		}
		fmt.Printf("├── TRACKED-RESOURCES: %d\n", totalTracked)

		// Components (deployments) with detailed content including per-component targets
		fmt.Printf("└── COMPONENTS: (%d total)\n", len(md.Deployments))

		// Sort deployment names for consistent output
		deploymentNames := make([]string, 0, len(md.Deployments))
		for name := range md.Deployments {
			deploymentNames = append(deploymentNames, name)
		}
		sort.Strings(deploymentNames)

		for j, deploymentName := range deploymentNames {
			deployment := md.Deployments[deploymentName]
			isLastDeployment := j == len(deploymentNames)-1

			// Component header
			componentPrefix := "├──"
			contentPrefix := "│   "
			if isLastDeployment {
				componentPrefix = "└──"
				contentPrefix = "    "
			}

			// Calculate component status from K8s resources using same logic as wide format
			displayStatus := "unknown"

			if deployment.DeploymentTxt != "" {
				resources := parseKubernetesResources(deployment.DeploymentTxt)
				if len(resources) > 0 {
					// Collect status of all K8s resources for this deployment
					hasOK := false
					hasFailed := false
					hasPending := false
					hasUnknown := false

					for _, resource := range resources {
						status := findK8sResourceStatus(resource, k8sobjs)

						statusUpper := strings.ToUpper(status)
						if strings.Contains(statusUpper, "OK") {
							hasOK = true
						} else if strings.Contains(statusUpper, "FAILED") {
							hasFailed = true
						} else if strings.Contains(statusUpper, "PENDING") {
							hasPending = true
						} else {
							hasUnknown = true
						}
					}

					// Derive component status based on resource statuses (same logic as wide format)
					if hasFailed {
						displayStatus = "failed"
					} else if hasPending {
						displayStatus = "pending"
					} else if hasOK && !hasUnknown {
						displayStatus = "deployed"
					} else if hasOK {
						displayStatus = "partial"
					} else {
						displayStatus = "unknown"
					}
				}
			}

			fmt.Printf("    %s COMPONENT: %s (%s)\n", componentPrefix, deploymentName, displayStatus)
			fmt.Printf("    %s├── VERSION: %d\n", contentPrefix, deployment.Version)
			if deployment.DeployedVersion > 0 {
				fmt.Printf("    %s├── DEPLOYED-VERSION: %d\n", contentPrefix, deployment.DeployedVersion)
			}
			if len(deployment.Tracking) > 0 {
				fmt.Printf("    %s├── TRACKING: %d objects\n", contentPrefix, len(deployment.Tracking))
			}
			if deployment.LastCheck > 0 {
				lastCheckAgo := utils.FormatDuration(time.Since(time.Unix(0, deployment.LastCheck)))
				fmt.Printf("    %s├── LAST-CHECK: %s ago\n", contentPrefix, lastCheckAgo)
			}

			// Show cluster targets for this specific deployment
			if len(deployment.Clusters) > 0 {
				fmt.Printf("    %s├── TARGET-CLUSTERS:\n", contentPrefix)
				for k, cluster := range deployment.Clusters {
					clusterPrefix := "├──"
					if k == len(deployment.Clusters)-1 && len(deployment.VirtualClusters) == 0 {
						clusterPrefix = "└──"
					}
					fmt.Printf("    %s│   %s %s\n", contentPrefix, clusterPrefix, cluster.Name)
				}
			} else if len(deployment.VirtualClusters) > 0 {
				// Extract and show cluster names from VC assignments
				clusterNameSet := make(map[string]bool)
				for _, vc := range deployment.VirtualClusters {
					if vc.ClusterName != "" {
						clusterNameSet[vc.ClusterName] = true
					}
				}
				if len(clusterNameSet) > 0 {
					fmt.Printf("    %s├── TARGET-CLUSTERS:\n", contentPrefix)
					clusterNames := make([]string, 0, len(clusterNameSet))
					for clusterName := range clusterNameSet {
						clusterNames = append(clusterNames, clusterName)
					}
					sort.Strings(clusterNames)
					for k, clusterName := range clusterNames {
						clusterPrefix := "├──"
						if k == len(clusterNames)-1 && len(deployment.VirtualClusters) == 0 {
							clusterPrefix = "└──"
						}
						fmt.Printf("    %s│   %s %s\n", contentPrefix, clusterPrefix, clusterName)
					}
				}
			}

			// Show VC targets for this specific deployment
			if len(deployment.VirtualClusters) > 0 {
				fmt.Printf("    %s├── TARGET-VCS:\n", contentPrefix)
				for k, vc := range deployment.VirtualClusters {
					vcPrefix := "├──"
					if k == len(deployment.VirtualClusters)-1 {
						vcPrefix = "└──"
					}
					fmt.Printf("    %s│   %s %s\n", contentPrefix, vcPrefix, vc.Name)
				}
			}

			// Parse and display Kubernetes resources from deploymentTxt
			if deployment.DeploymentTxt != "" {
				resources := parseKubernetesResources(deployment.DeploymentTxt)
				if len(resources) > 0 {
					fmt.Printf("    %s└── KUBERNETES-RESOURCES: (%d total)\n", contentPrefix, len(resources))
					for k, resource := range resources {
						resourcePrefix := "├──"
						if k == len(resources)-1 {
							resourcePrefix = "└──"
						}

						// Get resource status
						resourceStatus := findK8sResourceStatus(resource, k8sobjs)

						fmt.Printf("    %s    %s %s/%s: %s %s\n", contentPrefix, resourcePrefix, resource.Kind, resource.APIVersion, resource.Name, resourceStatus)
						trackedObj := findMatchingTrackedObj(resource, k8sobjs)
						if trackedObj != nil && len(trackedObj.PodDetail) > 0 {
							for i, podDetail := range trackedObj.PodDetail {
								podPrefix := "│   "
								if k == len(resources)-1 {
									podPrefix = "    "
								}
								podIcon := "├──"
								if i == len(trackedObj.PodDetail)-1 {
									podIcon = "└──"
								}
								podAge := utils.FormatDuration(time.Since(time.Unix(0, podDetail.Seen)))
								fmt.Printf("    %s    %s%s Pod: %s/%s (node:%s, phase:%s, age:%s)\n",
									contentPrefix, podPrefix, podIcon, podDetail.Namespace, podDetail.Name,
									podDetail.NodeName, podDetail.Phase, podAge)
							}
						}
					}
				} else {
					fmt.Printf("    %s└── KUBERNETES-RESOURCES: (parsing failed or empty)\n", contentPrefix)
				}
			} else {
				fmt.Printf("    %s└── KUBERNETES-RESOURCES: (no content)\n", contentPrefix)
			}
		}
	}

	return nil
}

// KubernetesResource represents a parsed K8s resource
type KubernetesResource struct {
	APIVersion string
	Kind       string
	Name       string
	Namespace  string
}

// parseKubernetesResources parses YAML content and extracts basic resource information
func parseKubernetesResources(yamlContent string) []KubernetesResource {
	var resources []KubernetesResource

	// Split by document separator
	documents := strings.Split(yamlContent, "---")

	for _, doc := range documents {
		doc = strings.TrimSpace(doc)
		if doc == "" {
			continue
		}

		resource := KubernetesResource{}
		inMetadata := false
		metadataIndentLevel := -1

		// Simple YAML parsing for basic fields with proper indentation tracking
		lines := strings.Split(doc, "\n")
		for _, line := range lines {
			// Calculate indentation level (count leading spaces)
			indentLevel := 0
		indentLoop:
			for i, ch := range line {
				if i > 100 { // Safety check: prevent excessive indentation processing
					break
				}
				switch ch {
				case ' ':
					indentLevel++
				case '\t':
					indentLevel += 2 // Treat tab as 2 spaces
				default:
					break indentLoop // First non-whitespace character found
				}
			}

			trimmedLine := strings.TrimSpace(line)
			if trimmedLine == "" || strings.HasPrefix(trimmedLine, "#") {
				continue
			}

			// Track when we enter metadata section (must be at top level, indent 0)
			if indentLevel == 0 && trimmedLine == "metadata:" {
				inMetadata = true
				metadataIndentLevel = 0
				continue
			}

			// Exit metadata when we hit another top-level key (indent 0)
			if indentLevel == 0 && inMetadata && trimmedLine != "metadata:" {
				inMetadata = false
				metadataIndentLevel = -1
			}

			// Parse top-level fields (indent level 0) - only capture these once
			if indentLevel == 0 {
				if strings.HasPrefix(trimmedLine, "apiVersion:") && resource.APIVersion == "" {
					resource.APIVersion = strings.TrimSpace(strings.TrimPrefix(trimmedLine, "apiVersion:"))
					resource.APIVersion = strings.Trim(resource.APIVersion, "\"'")
				} else if strings.HasPrefix(trimmedLine, "kind:") && resource.Kind == "" {
					resource.Kind = strings.TrimSpace(strings.TrimPrefix(trimmedLine, "kind:"))
					resource.Kind = strings.Trim(resource.Kind, "\"'")
				}
			}

			// Parse metadata fields (must be inside metadata section and properly indented)
			if inMetadata && indentLevel > metadataIndentLevel {
				if strings.HasPrefix(trimmedLine, "name:") && resource.Name == "" {
					resource.Name = strings.TrimSpace(strings.TrimPrefix(trimmedLine, "name:"))
					resource.Name = strings.Trim(resource.Name, "\"'")
				} else if strings.HasPrefix(trimmedLine, "namespace:") {
					resource.Namespace = strings.TrimSpace(strings.TrimPrefix(trimmedLine, "namespace:"))
					resource.Namespace = strings.Trim(resource.Namespace, "\"'")
				}
			}
		}

		// Only add if we have the basic required fields
		if resource.Kind != "" && resource.Name != "" {
			// For namespaced resources without an explicit namespace, default to "default"
			// Cluster-scoped resources (ClusterRole, ClusterRoleBinding, etc.) should remain empty
			if resource.Namespace == "" && !isClusterScopedResource(resource.Kind) {
				resource.Namespace = "default"
			}
			resources = append(resources, resource)
		}
	}

	return resources
}

// isClusterScopedResource returns true if the given Kind is a cluster-scoped resource
// (not namespaced). Uses the package-level clusterScopedResources map.
func isClusterScopedResource(kind string) bool {
	return clusterScopedResources[kind]
}

func printMetadeployment(w *tabwriter.Writer, metadeployments []*v1.MetaDeployment, now time.Time, tenants map[string]*v1.Tenant, k8sobjs map[string]*v1.TrackedK8SObj) {
	_, _ = fmt.Fprintln(w, "NAME\tSTATUS\tAGE\tTENANT\tCOMPONENTS")

	// Build tenant lookup map
	tenantMap := make(map[string]*v1.Tenant)
	for _, tenant := range tenants {
		if tenant != nil && tenant.Uuid != "" {
			tenantMap[tenant.Uuid] = tenant
		}
	}

	for _, md := range metadeployments {
		age := utils.FormatDuration(now.Sub(nanosToTime(md.Created)))

		// Get tenant name
		tenantName := "Unknown"
		if md.TenantUuid != "" {
			if tenant, found := tenantMap[md.TenantUuid]; found && tenant != nil {
				tenantName = tenant.Name
			} else {
				// Fallback to shortened UUID
				tenantName = md.TenantUuid
				if len(tenantName) > 8 {
					tenantName = tenantName[:8] + "..."
				}
			}
		}

		// Calculate overall metadeployment status using K8s resource analysis
		// This ensures consistent status calculation across all output formats
		var overallStatus string
		hasAnyFailed := false
		hasAnyPending := false
		hasAnyDeployed := false
		hasAnyPartial := false
		hasAnyUnknown := false

		// Check status of all deployments within this metadeployment
		for _, deployment := range md.Deployments {
			deploymentStatus := "unknown"

			if deployment.DeploymentTxt != "" {
				resources := parseKubernetesResources(deployment.DeploymentTxt)
				if len(resources) > 0 {
					// Collect status of all K8s resources for this deployment
					hasOK := false
					hasFailed := false
					hasPending := false
					hasUnknown := false

					for _, resource := range resources {
						status := findK8sResourceStatus(resource, k8sobjs)

						statusUpper := strings.ToUpper(status)
						if strings.Contains(statusUpper, "OK") {
							hasOK = true
						} else if strings.Contains(statusUpper, "FAILED") {
							hasFailed = true
						} else if strings.Contains(statusUpper, "PENDING") || strings.Contains(statusUpper, "CHECKING") {
							hasPending = true
						} else {
							hasUnknown = true
						}
					}

					// Derive deployment status based on resource statuses
					if hasFailed {
						deploymentStatus = "failed"
					} else if hasPending {
						deploymentStatus = "pending"
					} else if hasOK && !hasUnknown {
						deploymentStatus = "deployed"
					} else if hasOK {
						deploymentStatus = "partial"
					} else {
						deploymentStatus = "unknown"
					}
				}
			}

			// Track deployment statuses for overall metadeployment status
			switch deploymentStatus {
			case "failed":
				hasAnyFailed = true
			case "pending":
				hasAnyPending = true
			case "deployed":
				hasAnyDeployed = true
			case "partial":
				hasAnyPartial = true
			case "unknown":
				hasAnyUnknown = true
			}
		}

		// Derive overall metadeployment status
		if hasAnyFailed {
			overallStatus = "failed"
		} else if hasAnyPending {
			overallStatus = "pending"
		} else if hasAnyPartial || (hasAnyDeployed && hasAnyUnknown) {
			overallStatus = "partial"
		} else if hasAnyDeployed {
			overallStatus = "deployed"
		} else {
			overallStatus = "unknown"
		}

		// Count and summarize components (deployments)
		componentCount := len(md.Deployments)
		var componentSummary string
		if componentCount == 0 {
			componentSummary = "none"
		} else if componentCount == 1 {
			for name := range md.Deployments {
				componentSummary = name
				break
			}
		} else {
			componentSummary = fmt.Sprintf("%d components", componentCount)
		}

		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n",
			md.Name,
			overallStatus,
			age,
			tenantName,
			componentSummary)
	}
	_ = w.Flush()
}
