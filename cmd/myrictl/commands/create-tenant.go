// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/myriplane/config"
	"github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	tenantspec "github.com/myriplane/pkg/apispec/v1/tenant"
	"github.com/myriplane/pkg/utils"
	requtils "github.com/myriplane/pkg/utils/request"
	"github.com/spf13/cobra"
)

func CmdCreateTenant(cmd *cobra.Command, args []string) error {

	SetLogLevel()
	conf := config.GetCtlConfig()
	logcmd := log.GetSubLogger("status")

	if len(args) < 1 {
		ExitWithError("need a tenant name", nil)
	}
	//	var noconfig bool
	readerr, processerr := config.GetCtlConfigStatus()
	if readerr != nil {
		ExitWithError("Config read error. Is config setup? Use init command.", readerr)
		// logcmd.Errorf("Config read error: %v", readerr)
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

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(config.GetCtlRuntimeConfig().Timeout)*time.Second)
	defer cancel()

	// make a reqfactory
	//	reqfactory, err := request.NewReqFactory(opts...)
	reqfactory, err := GetReqFactoryForConfig()
	if err != nil {
		err = fmt.Errorf("could not create request: %v", err)
		return err
	}

	reqdata := &tenantspec.CreateTenantRequest{
		Tenant: &apiobjects.Tenant{
			Name: args[0],
		},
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
		res, err := svc.CreateTenant(ctx, reqdata)

		if err != nil {
			ExitWithError("Error sending request", err)
		}
		logcmd.Debugf("Response: %+v", res)
		if res.Status == "ok" {
			fmt.Printf("Tenant ID: %s\n", res.Uuid)
		}
	} else {
		// send the request
		var resp *http.Response
		if reqfactory.HaveAuth() {
			resp, err = reqfactory.Send(ctx, http.MethodPost, config.CtlAPIPath("api", "v1", "tenant", "create"), reqdata)
		} else {
			fmt.Fprintf(os.Stderr, "Need auth credentials. Have you logged in?\n")
			os.Exit(2)
		}
		if err != nil {
			//			logcmd.Errorf("Error sending request: %v", err)
			fmt.Fprintf(os.Stderr, "Error sending request: %v\n", err)
			httperror, ok := err.(*requtils.MyriReqHttpError)
			if ok {
				fmt.Fprintf(os.Stderr, "Code: %d, Message: %s\n", httperror.Code, httperror.Message)
			}
			fmt.Fprintf(os.Stderr, "Details: %s\n", httperror.Body)
			os.Exit(2)
		}
		if resp.StatusCode != http.StatusOK {
			logcmd.Errorf("Error on request. %s\n%v", resp.Status, resp.Body)
		} else {
			var respinfo tenantspec.CreateTenantResponse
			if resp.Body != nil {
				bodyb, err := utils.ReadCloserToBytes(resp.Body)
				if err != nil {
					logcmd.Errorf("Error reading response: %v", err)
					return fmt.Errorf("error reading response: %v", err)
				}

				// Check if response body is empty before unmarshaling
				if len(bodyb) > 0 {
					err = json.Unmarshal(bodyb, &respinfo)
					if err != nil {
						logcmd.Errorf("Error unmarshalling response: %v", err)
						return err
					}
				}
				if respinfo.Status != "" {
					fmt.Printf("Status: %s\n", respinfo.Status)
				}
			}
		}

	}
	return nil
}
