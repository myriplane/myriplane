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
	vcspec "github.com/myriplane/pkg/apispec/v1/vc"
	"github.com/myriplane/pkg/utils"
	"github.com/spf13/cobra"
	"google.golang.org/protobuf/encoding/protojson"
)

func CmdGetVirtualClusters(cmd *cobra.Command, args []string) error {
	outputFormat, _ := cmd.Flags().GetString("output")
	SetLogLevel()
	// Streamlined validation
	conf := config.GetCtlConfig()
	logcmd := log.GetSubLogger("get-virtualclusters")
	if err := validateConfig(conf, logcmd); err != nil {
		return err
	}

	// Ensure admin privileges are available (auto-detects admin token)
	if _, err := EnsureAdminPrivileges(); err != nil {
		return err
	}

	// Always request basic info for AGE calculation, but only request full wide data for wide/json/yaml output
	wideoutput := config.GetCtlRuntimeConfig().Wide || outputFormat == "wide" || outputFormat == "json" || outputFormat == "yaml"

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(config.GetCtlRuntimeConfig().Timeout)*time.Second)
	defer cancel()

	req := &vcspec.GetVirtualClusterRequest{
		Wide: wideoutput,
	}
	if err := validateConfig(conf, logcmd); err != nil {
		return err
	}
	// Make the request factory
	reqfactory, err := GetReqFactoryForConfig()
	if err != nil {
		return fmt.Errorf("could not create request: %v", err)
	}

	if config.GetCtlRuntimeConfig().GrpcIfPossible {
		return fmt.Errorf("GRPC not supported")
	} else {

		resp, err := reqfactory.Send(ctx, http.MethodPost, config.CtlAPIPath("api", "v1", "virtualclusters", "stats"), req)

		if err != nil {
			logcmd.Errorf("Error sending request: %v", err)
			return err
		}
		if resp.StatusCode != http.StatusOK {
			logcmd.Errorf("Error on request. %s\n%v", resp.Status, resp.Body)
			return fmt.Errorf("request failed with status: %s", resp.Status)
		}
		if resp.Body == nil {
			return fmt.Errorf("empty response body")
		}

		bodyb, err := utils.ReadCloserToBytes(resp.Body)
		if err != nil {
			logcmd.Errorf("Error reading response: %v", err)
			return fmt.Errorf("error reading response: %v", err)
		}
		var respinfo vcspec.GetVirtualClusterResponse
		err = protojson.Unmarshal(bodyb, &respinfo)
		if err != nil {
			var details string
			if config.GetCtlConfig().Debug {
				details = utils.GetJSONErrorContextPretty(err, bodyb)
			} else {
				details = utils.GetJSONErrorContext(err, bodyb)
			}
			logcmd.Errorf("Error unmarshalling response: %v", err)
			logcmd.Errorf("Error context: %v", details)
			return fmt.Errorf("error unmarshalling response: %v", err)
		}

		if len(respinfo.Vc) == 0 {
			fmt.Println("No Virtualclusters found.")
			return nil
		}

		// Sort alphabetically
		sort.Slice(respinfo.Vc, func(i, j int) bool {
			if respinfo.Vc[i].VcName == respinfo.Vc[j].VcName {
				return respinfo.Vc[i].ClusterName < respinfo.Vc[j].ClusterName
			}
			return respinfo.Vc[i].VcName < respinfo.Vc[j].VcName
		})

		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		switch outputFormat {
		case "wide":
			printVirtualClusterWide(w, respinfo.Vc, time.Now())
		case "json":
			if err := printVirtualClusterJSON(respinfo.Vc); err != nil {
				return err
			}
		case "yaml":
			if err := printVirtualClusterYAML(respinfo.Vc); err != nil {
				return err
			}
		default:
			printVirtualCluster(w, respinfo.Vc, time.Now())

		}

	}

	return nil
}

func CheckVCVersionSkew(versions []string) (bool, map[string]int) {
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

func formatVCVersionCounts(counts map[string]int) string {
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

func printVirtualClusterWide(w *tabwriter.Writer, virtualClusters []*vcspec.VCInfo, currentTime time.Time) {
	_, _ = fmt.Fprintln(w, "NAME\tCLUSTER\tSTATUS\tAGE\tVC-NS\tCLUSTER-VERSION")
	for _, vc := range virtualClusters {
		var age string
		if vc.Vc != nil && vc.Vc.Created > 0 {
			age = utils.FormatDuration(currentTime.Sub(nanosToTime(vc.Vc.Created)))
		} else {
			age = "N/A"
		}

		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t\n",
			vc.VcName,
			vc.ClusterName,
			vc.Status,
			age,
			vc.Vc.InClusterNamespace,
			vc.Vc.ClusterVersionName,
		)

	}
	_ = w.Flush()
}

func printVirtualClusterJSON(clusters []*vcspec.VCInfo) error {
	jsonData, err := json.MarshalIndent(clusters, "", "  ")
	if err != nil {
		return fmt.Errorf("error marshalling clusters to JSON: %v", err)
	}
	fmt.Println(string(jsonData))
	return nil
}
func printVirtualClusterYAML(VirtualClusters []*vcspec.VCInfo) error {
	fmt.Println("yaml output to be implemented")
	return nil
}

func printVirtualCluster(w *tabwriter.Writer, virtualClusters []*vcspec.VCInfo, currentTime time.Time) {
	_, _ = fmt.Fprintln(w, "NAME\tCLUSTER-NAME\tSTATUS\tAGE")
	for _, vc := range virtualClusters {
		var age string
		if vc.Vc != nil && vc.Vc.Created > 0 {
			age = utils.FormatDuration(currentTime.Sub(nanosToTime(vc.Vc.Created)))
		} else {
			age = "N/A"
		}

		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\n",
			vc.VcName,
			vc.ClusterName,
			vc.Status,
			age,
		)
	}
	_ = w.Flush()
}
