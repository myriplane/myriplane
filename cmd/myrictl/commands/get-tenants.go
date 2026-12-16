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
	tenantspec "github.com/myriplane/pkg/apispec/v1/tenant"
	"github.com/myriplane/pkg/utils"
	"github.com/spf13/cobra"
	"google.golang.org/protobuf/encoding/protojson"
)

func CmdGetTenants(cmd *cobra.Command, args []string) error {
	outputFormat, _ := cmd.Flags().GetString("output")
	SetLogLevel()
	// Streamlined validation
	conf := config.GetCtlConfig()
	logcmd := log.GetSubLogger("get-tenants")
	if err := validateConfig(conf, logcmd); err != nil {
		return err
	}

	// Ensure admin privileges are available (auto-detects admin token)
	if _, err := EnsureAdminPrivileges(); err != nil {
		return err
	}

	// wideoutput := config.GetCtlRuntimeConfig().Wide || outputFormat == "wide"
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(config.GetCtlRuntimeConfig().Timeout)*time.Second)
	defer cancel()
	req := &tenantspec.ListTenantsRequest{
		// Wide: wideoutput,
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

		resp, err := reqfactory.Send(ctx, http.MethodPost, config.CtlAPIPath("api", "v1", "tenant", "list"), req)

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
		var respinfo tenantspec.ListTenantsResponse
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

		if len(respinfo.Tenants) == 0 {
			fmt.Println("No tenants found.")
			return nil
		}

		// Sort alphabetically
		sort.Slice(respinfo.Tenants, func(i, j int) bool {
			return respinfo.Tenants[i].Name < respinfo.Tenants[j].Name
		})

		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		switch outputFormat {
		case "wide":
			printTenantsWide(w, respinfo.Tenants, time.Now())
		case "json":
			if err := printTenantsJSON(respinfo.Tenants); err != nil {
				return err
			}
		default:
			printTenants(w, respinfo.Tenants)
		}
	}
	return nil
}

func printTenantsWide(w *tabwriter.Writer, tenants []*v1.Tenant, now time.Time) {
	_, _ = fmt.Fprintln(w, "TENANT\tCLUSTER\tVC-NAME\tVC-NAMESPACE\tAGE")

	type tenantRow struct {
		tenant    string
		cluster   string
		vcName    string
		namespace string
		age       string
	}
	var rows []tenantRow
	for _, tenant := range tenants {

		age := utils.FormatDuration(now.Sub(nanosToTime(tenant.Created)))
		if len(tenant.VirtualClusters) == 0 {
			_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n",
				tenant.Name,
				"N/A",
				"N/A",
				"N/A",
				age,
			)
			continue
		}
		for _, vc := range tenant.VirtualClusters {

			if vc != nil && vc.Name != "" && vc.ClusterName != "" {
				namespace := vc.InClusterNamespace
				if namespace == "" {
					namespace = ""
				}

				rows = append(rows, tenantRow{
					tenant:    tenant.Name,
					cluster:   vc.ClusterName,
					vcName:    vc.Name,
					namespace: namespace,
					age:       age,
				})
			}

		}
	}
	// Sort by tenant, then cluster, then VC name
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].tenant != rows[j].tenant {
			return rows[i].tenant < rows[j].tenant
		}
		if rows[i].cluster != rows[j].cluster {
			return rows[i].cluster < rows[j].cluster
		}
		return rows[i].vcName < rows[j].vcName
	})

	// Print sorted rows
	for _, row := range rows {
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n",
			row.tenant,
			row.cluster,
			row.vcName,
			row.namespace,
			row.age)
	}
	_ = w.Flush()
}

func printTenantsJSON(clusters []*v1.Tenant) error {
	jsonData, err := json.MarshalIndent(clusters, "", "  ")
	if err != nil {
		return fmt.Errorf("error marshalling clusters to JSON: %v", err)
	}
	fmt.Println(string(jsonData))
	return nil
}

// func printTenantsYAML(Tenants []*v1.Tenant) error {
// 	fmt.Println("yaml output to be implemented")
// 	return nil
// }

func printTenants(w *tabwriter.Writer, tenants []*v1.Tenant) {
	_, _ = fmt.Fprintln(w, "TENANT\tVC-NAME\tCLUSTERS\tCLUSTER-NAMES")

	for _, tenant := range tenants {
		vcGroups := groupVCsByName(tenant.VirtualClusters)
		if len(vcGroups) == 0 {
			_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\n",
				tenant.Name,
				"N/A",
				"N/A",
				"N/A")
			continue
		}
		var vcNames []string
		for vcName := range vcGroups {
			vcNames = append(vcNames, vcName)
		}
		// if vcNames == nil {
		// 	fmt.Fprintf(w, "%s\t%s\t%s\t%s\n",
		// 		tenant.Name,
		// 		"N/A",
		// 		"N/A",
		// 		"N/A")
		// } else {
		sort.Strings(vcNames)

		first := true

		for _, vcName := range vcNames {
			clusters := vcGroups[vcName]
			sort.Strings(clusters)

			tenantCol := ""
			if first {
				tenantCol = tenant.Name
				first = false
			}
			_, _ = fmt.Fprintf(w, "%s\t%s\t%d\t%s\n",
				tenantCol,
				vcName,
				len(clusters),
				strings.Join(clusters, ", "))
		}

	}
	_ = w.Flush()
}

func groupVCsByName(vcs map[string]*v1.VCId) map[string][]string {
	groups := make(map[string][]string)

	for _, vcId := range vcs {
		if vcId != nil && vcId.Name != "" && vcId.ClusterName != "" {
			groups[vcId.Name] = append(groups[vcId.Name], vcId.ClusterName)
		}
	}

	return groups
}
