// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/myriplane/config"
	"github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	tenantspec "github.com/myriplane/pkg/apispec/v1/tenant"
	"github.com/myriplane/pkg/utils"
	"github.com/spf13/cobra"
)

// // directoryExists checks whether the specified path exists and is a directory.
// func directoryExists(path string) bool {
// 	info, err := os.Stat(path)
// 	if err != nil {
// 		// If we get an error, we either don't have permission
// 		// or the path definitely doesn't exist.
// 		return false
// 	}
// 	// Check if the path is a directory.
// 	return info.IsDir()
// }
//
//

// createUniqueTempFile attempts to create a uniquely named file in the system’s
// temporary directory. It will retry a number of times (e.g., 100) if there is
// a collision. If successful, it returns an *os.File (already opened) and nil
// error. If it cannot create a file after multiple attempts, it does an os.Exit
func createUniqueTempFile(prefix string) (*os.File, string) {
	// Seed the random generator to get different random values each run.
	rndstr, err := utils.GenerateBase64RandomStringNoPadding(10)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error generating random string: %v\n", err)
		os.Exit(1)
	}
	tmpDir := os.TempDir()

	for i := 0; i < 5; i++ {
		// Construct a random filename in the system temp dir.
		filename := fmt.Sprintf("%s_%s", prefix, rndstr)
		fullpath := filepath.Join(tmpDir, filename)

		// Use O_CREATE|O_EXCL to ensure it fails if the file already exists.
		f, err := os.OpenFile(fullpath, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			// If the file already exists, try again with a different name.
			if os.IsExist(err) {
				continue
			}
			// Any other error is considered fatal; print & exit.
			fmt.Fprintf(os.Stderr, "creating temp file failed: %v\n", err)
			os.Exit(1)
			return nil, "" // Unreachable, but keeps function signature clean
		}

		// We successfully created a unique file; return it along with the path.
		return f, fullpath
	}

	// Too many collisions or some other repeated issues.
	fmt.Fprintf(os.Stderr, "Too many collisions when creating temp file\n")
	os.Exit(1)
	return nil, "" // Unreachable, but keeps function signature clean
}

// findCurrentShell attempts to find the shell the user is running.
// On Unix-like systems, it's typically in $SHELL.
// If $SHELL is unset, we'll fall back to "/bin/sh".
func findCurrentShell() string {
	if config.GetCtlConfig().SetShell != "" {
		return config.GetCtlConfig().SetShell
	}
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}
	return shell
}

// shellArgsFor tries to choose arguments for an interactive shell.
// Optionally, you can detect if the user is currently in a login shell.
func shellArgsFor(shellPath string, makeLogin bool) []string {
	shellName := filepath.Base(shellPath)

	// Common shells that recognize -i (interactive)
	switch shellName {
	case "bash", "zsh", "ksh", "dash", "sh":
		if makeLogin {
			// e.g. ["-l", "-i"] => login + interactive
			return []string{"-l", "-i"}
		}
		// Just interactive
		return []string{"-i"}

	case "fish":
		// fish uses '-i' for interactive, '-l' for login, etc.
		if makeLogin {
			return []string{"--login", "-i"}
		}
		return []string{"-i"}

	case "csh", "tcsh":
		// csh/tcsh also recognize -l, -i
		if makeLogin {
			return []string{"-l", "-i"}
		}
		return []string{"-i"}
	}

	// Fallback: just assume a POSIX-like shell that supports -i
	return []string{"-i"}
}

// This command creates a subshell using the caller's current environment
// and sets the KUBECONFIG environment variable to a temp file containing
// the kubeconfig for the tenant's VC.
func CmdTenantVCShell(cmd *cobra.Command, args []string) error {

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

	// tenantids := make([]string, 0, len(args))
	// tenantnames := make([]string, 0, len(args))
	var tenantname string
	var vcname string
	nameandvc := strings.SplitN(args[0], ".", 3)
	tenantid := nameandvc[0]
	if len(nameandvc) < 2 {
		ExitWithError("need a tenant id or name and a cluster id.  Usage tenant-shell [[name:NAME]|[uuid:UUID]].[cluster-id]{.[vc-name]}", nil)
	}
	if len(nameandvc) > 2 {
		vcname = nameandvc[2]
	}
	clusterid := nameandvc[1]
	clusterid, err = apiobjects.IfFromShortFormClusterUuid(clusterid)
	if err != nil {
		ExitWithError(fmt.Sprintf("Error parsing cluster id: %v\nUsgae: Usage tenant-shell [[name:NAME]|[uuid:UUID]].[cluster-id]{.[vc-name]}", nameandvc[1]), err)
	}
	parts := strings.SplitN(tenantid, ":", 2)
	if len(parts) != 2 {
		ExitWithError("need a tenant id or name.  Usage tenant-shell [[name:NAME]|[uuid:UUID]].[cluster-id]{.[vc-name]}", nil)
	}
	if len(parts[1]) < 1 {
		ExitWithError("need a tenant id or name.  Usage tenant-shell [[name:NAME]|[uuid:UUID]].[cluster-id]{.[vc-name]}", nil)
	}
	switch parts[0] {
	case "name":
		tenantname = parts[1]
	case "uuid":
		tenantid = parts[1]
	default:
		ExitWithError("need a tenant id or name.  Usage tenant-shell [[name:NAME]|[uuid:UUID]].[cluster-id]{.[vc-name]}", nil)
	}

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

		// export the kubeconfig for each tenant
		res, err = svc.ExportTenantKubeconfigs(ctx, &tenantspec.ExportTenantKubeconfigsRequest{
			TenantUuid: []string{tenantid},
			TenantName: []string{tenantname},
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

		// Find the current shell from the user's environment
		shellPath := findCurrentShell()

		// Decide if we want a login shell or not.
		// For demonstration, let's say we do want a login shell.
		// If you don't want it, just pass 'false' to shellArgsFor.
		shellargs := shellArgsFor(shellPath, true)

		log.Debugf("Detected shell: %s\n", shellPath)
		log.Debugf("Launching shell with args: %v\n", args)
		launched := false
		for _, kubeconfig := range res.Kubeconfigs {

			if vcname != "" {
				if kubeconfig.Name != vcname {
					continue
				}
				if kubeconfig.ClusterUuid != clusterid {
					continue
				}
			}
			// if vcname is empty, we will just pick the first one
			log.Debugf("Tenant: %s\n", kubeconfig.Name)
			log.Debugf("  Kubeconfig: %s\n", kubeconfig.Kubeconfig)
			f, fpath := createUniqueTempFile(kubeconfig.Name)
			if vcname == "" {
				log.Debugf("No VC name specified, using first kubeconfig: %s\n", kubeconfig.Name)
			}
			// Write the string to the file
			if _, err := f.WriteString(kubeconfig.Kubeconfig); err != nil {
				// If a write error occurs, attempt to close the file before returning
				_ = f.Close()
				fmt.Fprintf(os.Stderr, "Error writing kubeconfig to temp file: %v\n", err)
				os.Exit(2)
			}
			_ = f.Close()

			// for PS1
			// var newps1 string
			// ps1, ok := os.LookupEnv("PS1")
			// if ok {
			// 	newps1 = fmt.Sprintf("[%s.%s] %s", kubeconfig.TenantName, kubeconfig.Name, ps1)
			// } else {
			// 	newps1 = fmt.Sprintf("[%s.%s] ", kubeconfig.TenantName, kubeconfig.Name)
			// }
			// ExecWithEnv(shellPath, shellargs, map[string]string{"KUBECONFIG": fpath, "MYRITENANT": kubeconfig.TenantName, "MYRIVCUUID": kubeconfig.Uuid, "PS1": newps1})
			fmt.Printf("Entering subshell for tenant: %s vc %s - type 'exit' when done\n", kubeconfig.TenantName, kubeconfig.Name)
			shortform, err := apiobjects.ClusterUuidToShortForm(kubeconfig.ClusterUuid)
			if err != nil {
				logcmd.Errorf("Error creating short form name for cluster: %v", err)
				shortform = kubeconfig.ClusterUuid
			}
			err = utils.ExecWithEnvCommandStartAndWait(shellPath, shellargs, map[string]string{"KUBECONFIG": fpath,
				"MYRITENANT":    kubeconfig.TenantName,
				"MYRIVCNAME":    kubeconfig.Name,
				"MYRICLUSTERID": shortform,
				"MYRIVCUUID":    kubeconfig.Uuid,
			})
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error running shell: %v\n", err)
				os.Exit(1)
			}
			launched = true
			err = os.Remove(fpath)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error removing temporary kubeconfig file: %v\n", err)
				os.Exit(1)
			}
			log.Debugf("Removed temporary kubeconfig file: %s\n", fpath)
			break
		}
		if !launched {
			fmt.Fprintf(os.Stderr, "No kubeconfig found for VC name: %s\n", vcname)
			os.Exit(1)
		}
	}

	return nil
}
