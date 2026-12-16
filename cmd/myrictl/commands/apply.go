// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/myriplane/config"
	"github.com/myriplane/log"
	clusterspec "github.com/myriplane/pkg/apispec/v1/cluster"
	schemav1 "github.com/myriplane/pkg/schema/v1"
	"github.com/spf13/cobra"
	"google.golang.org/grpc"
)

func CmdApply(cmd *cobra.Command, args []string) error {

	SetLogLevel()
	conf := config.GetCtlConfig()
	logcmd := log.GetSubLogger("status")

	// if len(args) < 1 {
	// 	ExitWithError("need a file to apply", nil)
	// }
	//	var noconfig bool
	readerr, processerr := config.GetCtlConfigStatus()
	if readerr != nil {
		ExitWithError("Config read error. Is config setup? Use init command.", readerr)
		// logcmd.Errorf("Config read error: %v\n", readerr)
		// fmt.Fprintf(os.Stderr, "Is a config setup? Use init.\n")
		// os.Exit(2)
		//		log.Warnf("Error reading config file: %v", readerr)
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

	// let's determine the type of patch

	var yamldata []byte
	var err error
	// first arg is the YAML file

	if len(args) > 0 && len(args[0]) > 0 {
		yamldata, err = os.ReadFile(args[0])
		if err != nil {
			ExitWithError("Error reading file", err)
		}
	} else {
		// try stdin
		fmt.Printf("Reading from stdin...\n")
		yamldata, err = os.ReadFile("/dev/stdin")
		if err != nil {
			ExitWithError("Usage: apply [file(s)...] | [ stdin ]\nError reading stdin", err)
		}
	}

	// ok - let's call the correct API

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(config.GetCtlRuntimeConfig().Timeout)*time.Second)
	defer cancel()

	determine := &schemav1.Determiner{
		Ctx: ctx,
	}

	patchInfo, err := schemav1.DeterminePatchType(yamldata, determine, config.GetCtlConfig().DebugLevel)

	if err != nil {
		log.Debugf("Patch info: %+v", patchInfo)
		ExitWithError("Error determining patch type", err)
	}

	switch patchInfo.Type {
	case schemav1.PATCH_TYPE_TENANT:
		// fmt.Printf("Patching tenant %s\n", patchInfo.TenantReq.Tenant.Name)
		log.Debugf("Patch type: tenant %+v", patchInfo.TenantReq)
	case schemav1.PATCH_TYPE_METADEPLOY:
		// fmt.Printf("Patching metadeployment %s\n", patchInfo.MetaReq.MetaDeployment.Name)
		log.Debugf("Patch type: metadeploy %+v", patchInfo.MetaReq)
	}

	patchInfo.Force = config.GetCtlRuntimeConfig().Force
	if patchInfo.Force {
		fmt.Printf("Forcing patch.\n")
	}

	if config.GetCtlRuntimeConfig().Prune && !config.GetCtlRuntimeConfig().Reconcile {
		ExitWithError("--prune is only valid with --reconcile", nil)
	}

	if (config.GetCtlRuntimeConfig().Reconcile || config.GetCtlRuntimeConfig().Prune) && patchInfo.Type != schemav1.PATCH_TYPE_TENANT {
		ExitWithError("--reconcile and --prune are only valid for Tenant resources", nil)
	}

	if config.GetCtlRuntimeConfig().Reconcile {
		fmt.Printf("Mode: reconcile (will detach VCs omitted from manifest)\n")
		if config.GetCtlRuntimeConfig().Prune {
			fmt.Printf("Prune: enabled (will delete sole-owned detached VCs)\n")
		}
	}

	reqfactory, err := GetReqFactoryForConfig()
	if err != nil {
		err = fmt.Errorf("could not create request: %v", err)
		return err
	}

	if config.GetCtlRuntimeConfig().GrpcIfPossible {
		grpcaddr := config.CtlBaseURL()
		logcmd.Debugf("Connecting to GRPC @ %s", grpcaddr)
		var grpcconn *grpc.ClientConn
		grpcconn, err = reqfactory.GetGRPCConn(grpcaddr)

		if err != nil {
			logcmd.Errorf("Error creating grpc connection: %v", err)
			os.Exit(2)
		}

		clusterspec.NewClusterServiceClient(grpcconn)
		err = determine.DoPatch(patchInfo, grpcconn)
	} else {
		err = determine.DoPatchREST(patchInfo, reqfactory)
	}

	if err != nil {
		logcmd.Errorf("Error patching: %v", err)
		os.Exit(2)
	}

	return nil
}
