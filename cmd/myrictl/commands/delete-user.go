// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/myriplane/config"
	"github.com/myriplane/log"
	authspec "github.com/myriplane/pkg/apispec/v1/auth"
	"github.com/myriplane/pkg/utils"
	"github.com/spf13/cobra"
	"google.golang.org/protobuf/encoding/protojson"
)

func CmdDeleteUser(cmd *cobra.Command, args []string) error {
	SetLogLevel()
	conf := config.GetCtlConfig()
	runOpts := config.GetCtlRuntimeConfig()
	logcmd := log.GetSubLogger("delete-user")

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

	// Get user details from config flags
	identity := runOpts.UserIdentity
	email := runOpts.UserEmail

	// Check if identity is provided via args
	if identity == "" && len(args) > 0 {
		identity = args[0]
	}

	// Validate that at least one identifier is provided
	if identity == "" && email == "" {
		ExitWithError("Either --identity or --email must be provided", nil)
	}

	provider := "myriplane" // Default provider

	// Create the delete request
	deleteReq := &authspec.DeleteUserRequest{
		Authprovider: provider,
	}

	// Set the appropriate identifier
	if identity != "" {
		deleteReq.Identity = identity
	}
	if email != "" {
		deleteReq.Email = &email
	}

	if config.GetCtlRuntimeConfig().LoginAdmin {
		fmt.Printf("Logging in as admin\n")
	} else {
		fmt.Printf("Logging in as user\n")
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(config.GetCtlRuntimeConfig().Timeout)*time.Second)
	defer cancel()

	reqfactory, err := GetReqFactoryForConfig()
	if err != nil {
		err = fmt.Errorf("could not create request: %v", err)
		return err
	}

	if config.GetCtlRuntimeConfig().GrpcIfPossible {
		grpcaddr := config.CtlBaseURL()
		logcmd.Debugf("Connecting to GRPC @ %s", grpcaddr)
		grpcconn, err := reqfactory.GetGRPCConn(grpcaddr)
		if err != nil {
			logcmd.Errorf("Error creating grpc connection: %v", err)
			return err
		}
		defer func() { _ = grpcconn.Close() }()

		svc := authspec.NewAuthServiceClient(grpcconn)
		res, err := svc.DeleteUser(ctx, deleteReq)

		if err != nil {
			ExitWithError("Error sending request", err)
		}
		logcmd.Debugf("Response: %+v", res)

		displayDeleteUserResponse(res, identity, email)
	} else {
		// send the request
		var resp *http.Response
		if reqfactory.HaveAuth() {
			resp, err = reqfactory.Send(ctx, http.MethodPost, config.CtlAPIPath("api", "v1", "auth", "user", "delete"), deleteReq)
		} else {
			fmt.Fprintf(os.Stderr, "Need auth credentials. Have you logged in?\n")
			os.Exit(2)
		}
		if err != nil {
			logcmd.Errorf("Error sending request: %v", err)
			return err
		}
		if resp.StatusCode != http.StatusOK {
			logcmd.Errorf("Error on request. %s\n%v", resp.Status, resp.Body)
		} else {
			var respinfo authspec.DeleteUserResponse
			if resp.Body != nil {
				bodyb, err := utils.ReadCloserToBytes(resp.Body)
				if err != nil {
					logcmd.Errorf("Error reading response: %v", err)
					return fmt.Errorf("error reading response: %v", err)
				} else {
					err = protojson.Unmarshal(bodyb, &respinfo)
					if err != nil {
						logcmd.Errorf("Error unmarshalling response: %v", err)
						return err
					}

					displayDeleteUserResponse(&respinfo, identity, email)
				}
			}
			return nil
		}
	}
	return nil
}

func displayDeleteUserResponse(resp *authspec.DeleteUserResponse, identity string, email string) {
	if resp.Status == "success" {
		if identity != "" {
			fmt.Printf("User '%s' deleted successfully\n", identity)
		} else if email != "" {
			fmt.Printf("User with email '%s' deleted successfully\n", email)
		} else {
			fmt.Printf("User deleted successfully\n")
		}
	} else {
		var userDesc string
		if identity != "" {
			userDesc = fmt.Sprintf("'%s'", identity)
		} else if email != "" {
			userDesc = fmt.Sprintf("with email '%s'", email)
		} else {
			userDesc = ""
		}

		if resp.Error != nil && *resp.Error != "" {
			fmt.Printf("Failed to delete user %s: %s\n", userDesc, *resp.Error)
		} else {
			fmt.Printf("Failed to delete user %s: %s\n", userDesc, resp.Status)
		}
	}
}
