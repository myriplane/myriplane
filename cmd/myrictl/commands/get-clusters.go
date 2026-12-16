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
	clusterspec "github.com/myriplane/pkg/apispec/v1/cluster"
	apispec "github.com/myriplane/pkg/apispec/v1/metadeployment"
	"github.com/myriplane/pkg/utils"
	"github.com/spf13/cobra"
	"google.golang.org/protobuf/encoding/protojson"
)

func CmdGetClusters(cmd *cobra.Command, args []string) error {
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

	wideoutput := config.GetCtlRuntimeConfig().Wide || outputFormat == "wide"

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(config.GetCtlRuntimeConfig().Timeout)*time.Second)
	defer cancel()

	req := &clusterspec.ListClustersRequest{
		Wide:          wideoutput,
		TenantFilters: make([]*apispec.TenantFilter, 0),
	}

	// Make the request factory
	reqfactory, err := GetReqFactoryForConfig()
	if err != nil {
		err = fmt.Errorf("could not create request: %v", err)
		return err
	}

	if config.GetCtlRuntimeConfig().GrpcIfPossible {
		return fmt.Errorf("GRPC not supported")
	} else {

		resp, err := reqfactory.Send(ctx, http.MethodPost, config.CtlAPIPath("api", "v1", "clusters", "list"), req)

		if err != nil {
			logcmd.Errorf("Error sending request: %v", err)
			return err
		}
		if resp.StatusCode != http.StatusOK {
			logcmd.Errorf("Error on request. %s\n%v", resp.Status, resp.Body)
		} else {
			var respinfo clusterspec.ListClustersResponse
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
				if len(respinfo.Clusters) == 0 {
					fmt.Println("No clusters found.")
					return nil
				}
				currentTime := time.Now()

				if respinfo.Clusters != nil {
					// Sort alphabetically
					sort.Slice(respinfo.Clusters, func(i, j int) bool {
						return respinfo.Clusters[i].Name < respinfo.Clusters[j].Name
					})

					w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
					switch outputFormat {
					case "wide":
						printClusterWide(w, respinfo.Clusters, currentTime)
					case "json":
						if err := printClusterJSON(respinfo.Clusters); err != nil {
							return err
						}
					default:
						printCluster(w, respinfo.Clusters, currentTime)

					}
				}
			}
		}
	}

	return nil
}

func CheckVersionSkew(versions []string) (bool, map[string]int) {
	versionCounts := make(map[string]int)
	if len(versions) <= 1 {
		if len(versions) == 1 {
			versionCounts[versions[0]] = 1
		}
		return false, versionCounts
	}
	for _, v := range versions {
		versionCounts[v]++
	}
	return len(versionCounts) > 1, versionCounts
}

func formatVersionCounts(counts map[string]int) string {
	// Create a slice to hold the formatted "version (count)" strings.
	var parts []string

	// Iterate over the map and format each entry.
	for version, count := range counts {
		// Use Sprintf to create the "vX.Y.Z (N)" format.
		part := fmt.Sprintf("%s (%d)", version, count)
		parts = append(parts, part)
	}

	// Sort the slice alphabetically to ensure a consistent, predictable output order.
	// Without this, the order could change each time the program is run.
	sort.Strings(parts)

	// Join the sorted parts with a comma and a space.
	return strings.Join(parts, ", ")
}

func printClusterWide(w *tabwriter.Writer, clusters []*v1.Cluster, currentTime time.Time) {
	_, _ = fmt.Fprintln(w, "NAME\tSTATUS\tAGE\tSKEW-STATUS\tVERSIONS(NODE COUNT)\tLATENCY\tSERVER")
	for _, cluster := range clusters {

		age := utils.FormatDuration(currentTime.Sub(nanosToTime(cluster.Created)))
		latency := utils.FormatDuration(time.Duration(cluster.Stats.LatencyFromControlplane))

		versionStrings := make([]string, 0, len(cluster.NodeWide))
		for _, node := range cluster.NodeWide {
			versionStrings = append(versionStrings, node.KubeletVersion)
		}

		hasSkew, counts := CheckVersionSkew(versionStrings)
		hasSkewMsg := "Uniform"

		if hasSkew {
			hasSkewMsg = "Skewed"
		}
		versions := formatVersionCounts(counts)

		serverURL := ""
		if len(cluster.Addr) > 0 {
			serverURL = cluster.Addr[0].Url
		}

		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			cluster.Name,
			cluster.MultitenancyStatus,
			age,
			hasSkewMsg,
			versions,
			latency,
			serverURL)
	}
	_ = w.Flush()
}

func printClusterJSON(clusters []*v1.Cluster) error {
	jsonData, err := json.MarshalIndent(clusters, "", "  ")
	if err != nil {
		return fmt.Errorf("error marshalling clusters to JSON: %v", err)
	}
	fmt.Println(string(jsonData))
	return nil
}

func printClusterYAML(clusters []*v1.Cluster) error {
	fmt.Println("yaml output to be implemented")
	return nil
}

func printCluster(w *tabwriter.Writer, clusters []*v1.Cluster, now time.Time) {
	_, _ = fmt.Fprintln(w, "NAME\tSTATUS\tAGE")

	for _, cluster := range clusters {
		age := utils.FormatDuration(now.Sub(nanosToTime(cluster.Created)))

		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\n",
			cluster.Name,
			cluster.MultitenancyStatus,
			age)
	}
	_ = w.Flush()
}

// Helper function to consolidate validation
