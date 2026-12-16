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
	"github.com/spf13/cobra"
)

func CmdDeleteClusters(cmd *cobra.Command, args []string) error {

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

	if len(args) < 1 {
		return fmt.Errorf("need one or more cluster ids")
	}

	for _, clusterid := range args {
		if clusterid == "" {
			return fmt.Errorf("cluster ID cannot be empty")
		}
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

		for _, clusterid := range args {
			svc := clusterspec.NewClusterServiceClient(grpcconn)
			res, err := svc.DeleteCluster(ctx, &clusterspec.DeleteClusterRequest{
				ClusterId: clusterid,
			})
			if err != nil {
				logcmd.Errorf("Error sending request: %v", err)
				return err
			}
			logcmd.Debugf("response: %+v", res)
			if res.Status != "" {
				fmt.Printf("Status: %s\n", res.Status)
			}
		}

	} else {
		return fmt.Errorf("not implemented")
	}

	// TODO - make REST call to myriplane API to allocate for new cluster, and get a YAML template
	return nil
}
