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

	"github.com/myriplane/config"
	"github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	clusterspec "github.com/myriplane/pkg/apispec/v1/cluster"
	apispec "github.com/myriplane/pkg/apispec/v1/metadeployment"
	"github.com/myriplane/pkg/utils"
	"github.com/spf13/cobra"
	"google.golang.org/protobuf/encoding/protojson"
)

func nanosToTime(nanos int64) time.Time {
	return time.Unix(0, nanos)
}

func CmdListClusters(cmd *cobra.Command, args []string) error {

	SetLogLevel()
	conf := config.GetCtlConfig()
	logcmd := log.GetSubLogger("status")
	//	var noconfig bool
	wideoutput := config.GetCtlRuntimeConfig().Wide
	readerr, processerr := config.GetCtlConfigStatus()
	if readerr != nil {
		logcmd.Errorf("Config read error: %v", readerr)
		fmt.Fprintf(os.Stderr, "Is a config setup? Use init.\n")
		os.Exit(2)
		//		log.Warnf("Error reading config file: %v", readerr)
	}
	if processerr != nil {
		log.Errorf("Error processing config file: %v", processerr)
		os.Exit(2)
	}

	if conf.APIUrl == "" {
		fmt.Printf("Need API URL. Have your ran config?\n")
		os.Exit(2)
	}

	if config.GetCtlRuntimeConfig().LoginAdmin {
		fmt.Printf("Logging in as admin\n")
	} else {
		fmt.Printf("Logging in as user\n")
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(config.GetCtlRuntimeConfig().Timeout)*time.Second)
	defer cancel()

	// make a reqfactory
	//	reqfactory, err := request.NewReqFactory(opts...)
	reqfactory, err := GetReqFactoryForConfig()
	if err != nil {
		err = fmt.Errorf("could not create request: %v", err)
		return err
	}
	req := &clusterspec.ListClustersRequest{
		Wide:          wideoutput,
		TenantFilters: make([]*apispec.TenantFilter, 0),
	}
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
				req.TenantFilters = append(req.TenantFilters, &apispec.TenantFilter{
					ByName: strings.TrimPrefix(tenant, "name:"),
				})
			} else if strings.HasPrefix(tenant, "id:") {
				req.TenantFilters = append(req.TenantFilters, &apispec.TenantFilter{
					ById: strings.TrimPrefix(tenant, "id:"),
				})
			} else {
				// If no prefix, try as name
				req.TenantFilters = append(req.TenantFilters, &apispec.TenantFilter{
					ByName: tenant,
				})
			}
		}
	} else {
		req.TenantFilters = nil
	}
	if config.GetCtlRuntimeConfig().GrpcIfPossible {
		grpcaddr := config.CtlBaseURL()
		logcmd.Debugf("Connecting to GRPC @ %s", grpcaddr)
		grpcconn, err := reqfactory.GetGRPCConn(grpcaddr)
		clusterspec.NewClusterServiceClient(grpcconn)
		if err != nil {
			logcmd.Errorf("Error creating grpc connection: %v", err)
			return err
		}
		defer func() { _ = grpcconn.Close() }()

		svc := clusterspec.NewClusterServiceClient(grpcconn)
		res, err := svc.ListClusters(ctx, req)
		if err != nil {
			logcmd.Errorf("Error sending request: %v", err)
			return err
		}
		logcmd.Debugf("response: %+v", res)

		if len(res.Clusters) == 0 {
			fmt.Printf("No clusters found. Use 'myrictl import-cluster cluster-name [kubeconfig-file]' to import a cluster.\n")
			return nil
		}

		if res.Clusters != nil {
			for _, cluster := range res.Clusters {
				sform, err := apiobjects.ClusterUuidToShortForm(cluster.Uuid)
				if err != nil {
					logcmd.Errorf("Error creating short form name for cluster: %v", err)
					sform = cluster.Uuid
				}
				fmt.Printf("Cluster: %s / %s\n", cluster.Uuid, sform)
				fmt.Printf("  Name: %s\n", cluster.Name)
				if len(cluster.Labels) > 0 {
					fmt.Printf("  Labels:\n")
					for k, v := range cluster.Labels {
						fmt.Printf("    %s=%s\n", k, v)
					}
				}
				t := nanosToTime(cluster.Created)
				fmt.Printf("  Created: %s\n", t.Format(time.RFC3339))
				t = nanosToTime(cluster.Updated)
				fmt.Printf("  Updated: %s\n", t.Format(time.RFC3339))
				fmt.Printf("  Servers:\n")
				for _, server := range cluster.Addr {
					fmt.Printf("    %s\n", server.Url)
				}
				fmt.Printf("  Multitenancy status: %s\n", cluster.MultitenancyStatus)
				if cluster.Stats != nil {
					fmt.Printf("  Stats:\n")
					fmt.Printf("    Status now: %s\n", cluster.Stats.CurrentStatus)
					fmt.Printf("    Latency from control plane: %s\n", utils.FormatDuration(time.Duration(cluster.Stats.LatencyFromControlplane)))
					t = nanosToTime(int64(cluster.Stats.LastContact))
					fmt.Printf("    Last contact: %s (%s ago)\n", t.Format(time.RFC3339), utils.FormatDuration(time.Since(t)))
					t = nanosToTime(int64(cluster.Stats.LastFailure))
					fmt.Printf("    Last failure: %s (%s ago)\n", t.Format(time.RFC3339), utils.FormatDuration(time.Since(t)))
					fmt.Printf("    Contact failure count total: %d\n", cluster.Stats.ContactFailureCountTotal)
					fmt.Printf("    Contact failure count last hour: %d\n", cluster.Stats.ContactFailureCountLastHour)
					fmt.Printf("    Contact failure count last day: %d\n", cluster.Stats.ContactFailureCountLastDay)
					fmt.Printf("    Contact failure count last week: %d\n", cluster.Stats.ContactFailureCountLastWeek)
					fmt.Printf("    Contact failure count last month: %d\n", cluster.Stats.ContactFailureCountLastMonth)
					fmt.Printf("    Contact failure events:\n")
					for i := len(cluster.Stats.ContactFailureEvents) - 1; i >= 0; i-- {
						event := cluster.Stats.ContactFailureEvents[i]
						ago := time.Since(nanosToTime(int64(event.Timestamp)))
						fmt.Printf("      [!]  %s ago - %s\n", utils.FormatDuration(ago), event.Type)
					}
					fmt.Printf("    Event history:\n")
					for i := len(cluster.Stats.Events) - 1; i >= 0; i-- {
						event := cluster.Stats.Events[i]
						fmt.Printf("      [i]  %s ago - %s\n", utils.FormatDuration(time.Since(nanosToTime(int64(event.Timestamp)))), event.Type)
					}
					fmt.Printf("    All time contacts: %d\n", cluster.Stats.TotalContactsEternity)
					fmt.Printf("  Virtual clusters:\n")
					for _, vc := range cluster.VcMap {
						fmt.Printf("    %s\n", vc.GetName())
						fmt.Printf("      Last seen: %s ago\n", utils.FormatDuration(time.Since(nanosToTime(int64(vc.LastSeen)))))
						fmt.Printf("      Status: %s\n", vc.Status)
						fmt.Printf("      In cluster namespace: %s\n", vc.Namespace)
					}
					if wideoutput {
						fmt.Printf("  Nodes:\n")
						for _, node := range cluster.NodeWide {
							fmt.Printf("    %s\n", node.Uid)
							fmt.Printf("      Name: %s\n", node.Name)
							//							fmt.Printf("      Status: %s\n", node.)
							fmt.Printf("      Reason: %s\n", node.Reason)
							fmt.Printf("      Internal IP: %s\n", node.InternalIp)
							//fmt.Printf("      External IP: %s\n", node.ExternalIp)
							fmt.Printf("      Kernel version: %s\n", node.KernelVersion)
							fmt.Printf("      OS image: %s\n", node.OsImage)
							fmt.Printf("      Container runtime version: %s\n", node.ContainerRuntimeVersion)
							fmt.Printf("      Kubelet version: %s\n", node.KubeletVersion)
							fmt.Printf("      Architecture: %s\n", node.Architecture)
							fmt.Printf("      Operating system: %s\n", node.OperatingSystem)
							fmt.Printf("      Provider ID: %s\n", node.ProviderId)
						}
					}
					if wideoutput {
						fmt.Printf("   Multitenancy Info:")
						fmt.Printf("    Multitenancy status: %v\n", cluster.MultitenancyStatus)
						if cluster.MultitenancyStatusTranscript != nil {
							adapter := apiobjects.TranscriptAttach(cluster.MultitenancyStatusTranscript)
							fmt.Printf("    Multitenancy status transcript: %v\n", adapter.PrettyStringANSI())
						}
					}
				} else {
					fmt.Printf("  Stats: not available\n")
				}
			}
		}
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
					fmt.Printf("No clusters found. Use 'myrictl import-cluster cluster-name [kubeconfig-file]' to import a cluster.\n")
					return nil
				}
				// if respinfo.Error != nil {
				// 	logcmd.Errorf("Got error back: %s", *respinfo.Error)
				// }
				if respinfo.Clusters != nil {
					for _, cluster := range respinfo.Clusters {
						fmt.Printf("Cluster: %s\n", cluster.Uuid)
						fmt.Printf("  Name: %s\n", cluster.Name)
						if len(cluster.Labels) > 0 {
							fmt.Printf("  Labels:\n")
							for k, v := range cluster.Labels {
								fmt.Printf("    %s=%s\n", k, v)
							}
						}
						t := nanosToTime(cluster.Created)
						fmt.Printf("  Created: %s\n", t.Format(time.RFC3339))
						t = nanosToTime(cluster.Updated)
						fmt.Printf("  Updated: %s\n", t.Format(time.RFC3339))
						fmt.Printf("  Servers:\n")
						for _, server := range cluster.Addr {
							fmt.Printf("    %s\n", server.Url)
						}
						fmt.Printf("  Multitenancy status: %s\n", cluster.MultitenancyStatus)
						if cluster.Stats != nil {
							fmt.Printf("  Stats:\n")
							fmt.Printf("    Status now: %s\n", cluster.Stats.CurrentStatus)
							fmt.Printf("    Latency from control plane: %s\n", utils.FormatDuration(time.Duration(cluster.Stats.LatencyFromControlplane)))
							t = nanosToTime(int64(cluster.Stats.LastContact))
							fmt.Printf("    Last contact: %s (%s ago)\n", t.Format(time.RFC3339), utils.FormatDuration(time.Since(t)))
							t = nanosToTime(int64(cluster.Stats.LastFailure))
							fmt.Printf("    Last failure: %s (%s ago)\n", t.Format(time.RFC3339), utils.FormatDuration(time.Since(t)))
							fmt.Printf("    Contact failure count total: %d\n", cluster.Stats.ContactFailureCountTotal)
							fmt.Printf("    Contact failure count last hour: %d\n", cluster.Stats.ContactFailureCountLastHour)
							fmt.Printf("    Contact failure count last day: %d\n", cluster.Stats.ContactFailureCountLastDay)
							fmt.Printf("    Contact failure count last week: %d\n", cluster.Stats.ContactFailureCountLastWeek)
							fmt.Printf("    Contact failure count last month: %d\n", cluster.Stats.ContactFailureCountLastMonth)
							fmt.Printf("    Contact failure events:\n")
							for i := len(cluster.Stats.ContactFailureEvents) - 1; i >= 0; i-- {
								event := cluster.Stats.ContactFailureEvents[i]
								ago := time.Since(nanosToTime(int64(event.Timestamp)))
								fmt.Printf("      [!]  %s ago - %s\n", utils.FormatDuration(ago), event.Type)
							}
							fmt.Printf("    Event history:\n")
							for i := len(cluster.Stats.Events) - 1; i >= 0; i-- {
								event := cluster.Stats.Events[i]
								fmt.Printf("      [i]  %s ago - %s\n", utils.FormatDuration(time.Since(nanosToTime(int64(event.Timestamp)))), event.Type)
							}
							fmt.Printf("    All time contacts: %d\n", cluster.Stats.TotalContactsEternity)
							fmt.Printf("  Virtual clusters:\n")
							for _, vc := range cluster.VcMap {
								fmt.Printf("    %s\n", vc.GetName())
								fmt.Printf("      Last seen: %s ago\n", utils.FormatDuration(time.Since(nanosToTime(int64(vc.LastSeen)))))
								fmt.Printf("      Status: %s\n", vc.Status)
								fmt.Printf("      In cluster namespace: %s\n", vc.Namespace)
							}
						} else {
							fmt.Printf("  Stats: not available\n")
						}
					}
				}

			}
		}
	}

	// TODO - make REST call to myriplane API to allocate for new cluster, and get a YAML template
	return nil
}
