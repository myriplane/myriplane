// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"context"
	"fmt"
	"os"
	"path"
	"strings"
	"time"

	"github.com/myriplane/config"
	"github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	tenantspec "github.com/myriplane/pkg/apispec/v1/tenant"
	"github.com/spf13/cobra"
)

// directoryExists checks whether the specified path exists and is a directory.
func directoryExists(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		// If we get an error, we either don't have permission
		// or the path definitely doesn't exist.
		return false
	}
	// Check if the path is a directory.
	return info.IsDir()
}

func CmdExportTenantKubeconfig(cmd *cobra.Command, args []string) error {

	SetLogLevel()
	conf := config.GetCtlConfig()
	logcmd := log.GetSubLogger("status")

	if len(args) < 1 {
		fmt.Printf("Need at least one tenant name or ID\n")
		os.Exit(1)
	}

	//	var noconfig bool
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

	// make a reqfactory
	//	reqfactory, err := request.NewReqFactory(opts...)
	reqfactory, err := GetReqFactoryForConfig()
	if err != nil {
		err = fmt.Errorf("could not create request: %v", err)
		return err
	}

	var res *tenantspec.ExportTenantKubeconfigsResponse

	if config.GetCtlRuntimeConfig().GrpcIfPossible {
		grpcaddr := config.CtlBaseURL()
		logcmd.Debugf("Connecting to GRPC @ %s", grpcaddr)
		grpcconn, err := reqfactory.GetGRPCConn(grpcaddr)
		tenantspec.NewTenantServiceClient(grpcconn)
		if err != nil {
			logcmd.Errorf("Error creating grpc connection: %v", err)
			return err
		}
		defer func() { _ = grpcconn.Close() }()

		svc := tenantspec.NewTenantServiceClient(grpcconn)
		tenantids := make([]string, 0, len(args))
		tenantnames := make([]string, 0, len(args))

		for _, arg := range args {

			parts := strings.SplitN(arg, ":", 2)
			if len(parts) != 2 {
				ExitWithError("need a tenant id or name.  Usage export-tenant-kubeconfig [name:NAME]|[uuid:UUID] ...", nil)
			}
			if len(parts[1]) < 1 {
				ExitWithError("need a tenant id or name.  Usage export-tenant-kubeconfig [name:NAME]|[uuid:UUID] ...", nil)
			}
			switch parts[0] {
			case "name":
				tenantnames = append(tenantnames, parts[1])
			case "uuid":
				tenantids = append(tenantids, parts[1])
			default:
				ExitWithError("need a tenant id or name.  Usage export-tenant-kubeconfig [name:NAME]|[uuid:UUID] ...", nil)
			}

		}
		// export the kubeconfig for each tenant
		res, err = svc.ExportTenantKubeconfigs(ctx, &tenantspec.ExportTenantKubeconfigsRequest{
			TenantUuid: tenantids,
			TenantName: tenantnames,
		})
		if err != nil {
			ExitWithError("Error sending request", err)
		}

	} else {
		ExitWithError("Only grpc version is currently supported (use -g)", nil)
		// return fmt.Errorf("only grpc version is supported")
	}

	logcmd.Debugf("Response: %+v", res)
	if res.Status == "ok" {
		if config.GetCtlRuntimeConfig().OutputDir == "" {
			for _, kubeconfig := range res.Kubeconfigs {
				fmt.Printf("Tenant: %s\n", kubeconfig.Name)
				fmt.Printf("  Kubeconfig: %s\n", kubeconfig.Kubeconfig)
			}
		}

		if config.GetCtlRuntimeConfig().OutputDir != "" {
			if !directoryExists(config.GetCtlRuntimeConfig().OutputDir) {
				err := os.MkdirAll(config.GetCtlRuntimeConfig().OutputDir, 0700)
				if err != nil {
					logcmd.Errorf("Error creating output directory: %v", err)
					return err
				}
			}
			kubeconfigs := res.Kubeconfigs
			for _, kubeconfig := range kubeconfigs {
				shortform, err := apiobjects.ClusterUuidToShortForm(kubeconfig.ClusterUuid)
				if err != nil {
					logcmd.Errorf("Error creating short form name for cluster: %v", err)
					shortform = kubeconfig.ClusterUuid
				}
				kubeconfigpath := path.Join(config.GetCtlRuntimeConfig().OutputDir, "tenant_"+kubeconfig.TenantName+"_"+shortform+"_"+kubeconfig.Name+".yaml")
				err = os.WriteFile(kubeconfigpath, []byte(kubeconfig.Kubeconfig), 0644)
				if err != nil {
					logcmd.Errorf("Error writing kubeconfig: %v", err)
					return err
				}
				fmt.Printf("Wrote kubeconfig (tenant: %s, cluster: %s (%s), name: %s) to %s\n", kubeconfig.TenantName, kubeconfig.ClusterUuid, shortform, kubeconfig.Name, kubeconfigpath)
			}
		}
	}

	return nil
}
