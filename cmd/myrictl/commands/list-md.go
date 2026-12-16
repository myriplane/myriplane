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
	metaspec "github.com/myriplane/pkg/apispec/v1/metadeployment"
	utils "github.com/myriplane/pkg/utils"
	"github.com/spf13/cobra"
	"google.golang.org/protobuf/encoding/protojson"
)

// printMetaDeployments handles the common printing logic for both GRPC and HTTP responses
func printMetaDeployments(metaDeployments []*apiobjects.MetaDeployment, tenants map[string]*apiobjects.Tenant, k8sObjects map[string]*apiobjects.TrackedK8SObj, wide bool, logcmd *log.Sublogger) error {
	if wide {
		width, err := utils.GetTerminalWidth()
		if err != nil {
			logcmd.Errorf("Error getting terminal width: %v", err)
			width = 80
		}
		if width < 80 {
			width = 80
		}

		tp := utils.NewTablePrinter(utils.WithTruncation(utils.EllipsisTruncate), utils.WithoutDividers(), utils.SetMaximizeWidthToTerminal(width))
		tp.SetColumnOrder([]string{"MetaDeployment", "MDStatus", "Updated", "Deployments", "Name", "Created", "TenantName", "Status", "LastCheck", "Tracking", "Kind", "Group", "Namespace", "NodeName", "Seen", "Cluster", "VirtualCluster"})

		for _, md := range metaDeployments {
			row := tp.NewRow()
			row.AddColumn("MetaDeployment", md.Uuid)
			row.AddColumn("Name", md.Name)
			// Display the overall MetaDeployment status
			row.AddColumn("MDStatus", md.Status)
			// convert the timestamps to a string
			t := time.Unix(0, md.Created)
			row.AddColumn("Created", t.Format(time.RFC3339))
			updatedago := time.Since(time.Unix(0, md.Updated))
			row.AddColumn("Updated", updatedago.String())
			row.AddColumn("Clusters", fmt.Sprintf("%d", len(md.Clusters.Clusters)))
			row.AddColumn("VirtualClusters", fmt.Sprintf("%d", len(md.VirtualClusters.Vcs)))
			tenantName := ""
			if tenants != nil {
				if t, ok := tenants[md.TenantUuid]; ok && t != nil {
					tenantName = t.Name
				}
			}
			row.AddColumn("TenantName", tenantName)

			row.AddColumn("Deployments", fmt.Sprintf("%d", len(md.Deployments)))

			for _, clstr := range md.Clusters.Clusters {
				row.AddColumn("ClusterName", clstr.Name)
			}

			for _, vclstr := range md.VirtualClusters.Vcs {
				row.AddColumn("VirtualClusterName", vclstr.Name)
			}

			row.Close()
			for _, depl := range md.Deployments {
				innerrow := tp.NewRow()
				innerrow.AddColumn("Name", depl.Name)
				innerrow.AddColumn("Status", depl.Status)
				var lastcheckago time.Duration
				if depl.LastCheck > 0 {
					lastcheckago = time.Since(time.Unix(0, depl.LastCheck))
				}
				innerrow.AddColumn("LastCheck", lastcheckago.String())
				innerrow.AddColumn("Tracking", fmt.Sprintf("%d objects", len(depl.Tracking)))
				innerrow.Close()
				for gid := range depl.Tracking {
					if k8sObjects != nil {
						obj, ok := k8sObjects[gid]
						if ok {
							innerrow := tp.NewRow()
							innerrow.AddColumn("Name", obj.Name)
							innerrow.AddColumn("Kind", obj.Kind)
							innerrow.AddColumn("Group", obj.Group)
							innerrow.AddColumn("Namespace", obj.Namespace)
							innerrow.AddColumn("Status", obj.DeploymentStatus)
							innerrow.Close()
							if obj.PodDetail != nil {
								for _, pd := range obj.PodDetail {
									innerrow := tp.NewRow()
									innerrow.AddColumn("Name", fmt.Sprintf("%s/%s", pd.Namespace, pd.Name))
									innerrow.AddColumn("Status", pd.Status)
									innerrow.AddColumn("NodeName", pd.NodeName)
									seenago := time.Since(time.Unix(0, pd.Seen))
									innerrow.AddColumn("Seen", seenago.String())
									innerrow.Close()
								}
							}
						}
					}
				}
			}
			clusterRow := tp.NewRow()
			clusterRow.Close()
		}
		err = tp.Flush()
		if err != nil {
			logcmd.Errorf("Error flushing table: %v", err)
			return err
		}
	} else {
		for _, md := range metaDeployments {
			fmt.Printf("MetaDeployment: %s\n", md.Uuid)
			fmt.Printf("  Name: %s\n", md.Name)
			fmt.Printf("  Status: %s\n", md.Status)
			fmt.Printf("  Description: %s\n", md.Description)
			// convert the timestamps to a string
			t := time.Unix(0, md.Created)
			fmt.Printf("  Created: %s\n", t.Format(time.RFC3339))
			t = time.Unix(0, md.Updated)
			fmt.Printf("  Updated: %s\n", t.Format(time.RFC3339))
			tenantName := ""
			if tenants != nil {
				if t, ok := tenants[md.TenantUuid]; ok && t != nil {
					tenantName = t.Name
				}
			}
			fmt.Printf("  TenantName: %s\n", tenantName)
			fmt.Printf("  Clusters:\n")
			for _, clstr := range md.Clusters.Clusters {
				fmt.Printf("   %s\n", clstr.Name)
			}
			fmt.Printf("  VirtualClusters:\n")
			for _, vclstr := range md.VirtualClusters.Vcs {
				fmt.Printf("   %s\n", vclstr.Name)
			}
			fmt.Printf("  Deployments:\n")
			for _, depl := range md.Deployments {
				fmt.Printf("   %s (%s)\n", depl.Name, depl.Status)
			}
		}
	}
	return nil
}

// List meta deployments
func CmdListMD(cmd *cobra.Command, args []string) error {
	SetLogLevel()
	conf := config.GetCtlConfig()
	logcmd := log.GetSubLogger("status")
	//	var noconfig bool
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

	wide := config.GetCtlRuntimeConfig().Wide
	filter := apiobjects.MetaDeploymentFilter{}
	tenantFilter := config.GetCtlRuntimeConfig().Tenant

	reqmeta := &metaspec.ListMDRequest{
		Wide:   &wide,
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
		grpcaddr := config.CtlBaseURL()
		logcmd.Debugf("Connecting to GRPC @ %s", grpcaddr)
		grpcconn, err := reqfactory.GetGRPCConn(grpcaddr)
		clusterspec.NewClusterServiceClient(grpcconn)
		if err != nil {
			logcmd.Errorf("Error creating grpc connection: %v", err)
			return err
		}
		defer func() { _ = grpcconn.Close() }()

		svc := metaspec.NewMetaDeploymentServiceClient(grpcconn)

		res, err := svc.ListMetaDeployments(ctx, reqmeta)
		if err != nil {
			logcmd.Errorf("Error sending request: %v", err)
			return err
		}
		logcmd.Debugf("response: %+v", res)

		// Use the common printing function
		return printMetaDeployments(res.MetaDeployments, res.Tenants, res.K8SObjects, wide, logcmd)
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
				if respinfo.MetaDeployments != nil {
					// Use the common printing function
					return printMetaDeployments(respinfo.MetaDeployments, respinfo.Tenants, respinfo.K8SObjects, wide, logcmd)
				}
			}
		}
	}

	// TODO - make REST call to myriplane API to allocate for new cluster, and get a YAML template
	return nil
}
