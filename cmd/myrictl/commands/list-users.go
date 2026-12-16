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

func CmdListUsers(cmd *cobra.Command, args []string) error {
	SetLogLevel()
	conf := config.GetCtlConfig()
	logcmd := log.GetSubLogger("list-users")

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
		res, err := svc.ListUsers(ctx, &authspec.ListUsersRequest{})

		if err != nil {
			ExitWithError("Error sending request", err)
		}
		logcmd.Debugf("Response: %+v", res)

		displayListUsersResponse(res)
	} else {
		// send the request
		var resp *http.Response
		if reqfactory.HaveAuth() {
			resp, err = reqfactory.Send(ctx, http.MethodPost, config.CtlAPIPath("api", "v1", "auth", "users", "list"), &authspec.ListUsersRequest{})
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
			var respinfo authspec.ListUsersResponse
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

					displayListUsersResponse(&respinfo)
				}
			}
			return nil
		}
	}
	return nil
}

func displayListUsersResponse(resp *authspec.ListUsersResponse) {
	if len(resp.Users) == 0 {
		fmt.Printf("No users found\n")
		return
	}

	fmt.Printf("Found %d user(s):\n\n", len(resp.Users))

	for i, user := range resp.Users {
		if i > 0 {
			fmt.Printf("\n")
		}

		fmt.Printf("  Identity: %s\n", user.Identity)

		if user.Uuid != "" {
			fmt.Printf("  UUID: %s\n", user.Uuid)
		}

		fmt.Printf("  Auth Provider: %s\n", user.AuthProvider)

		if user.DisplayName != "" {
			fmt.Printf("  Display Name: %s\n", user.DisplayName)
		}

		if user.Email != "" {
			fmt.Printf("  Email: %s\n", user.Email)
		} else {
			fmt.Printf("  Email: none\n")
		}

		if len(user.Roles) > 0 {
			fmt.Printf("  Roles:\n")
			for role := range user.Roles {
				fmt.Printf("    %s\n", role)
			}
		} else {
			fmt.Printf("  Roles: none\n")
		}

		if len(user.TenantRoles) > 0 {
			fmt.Printf("  Tenant Roles:\n")
			for tenant, roleMap := range user.TenantRoles {
				fmt.Printf("    Tenant: %s\n", tenant)
				for role := range roleMap.Values {
					fmt.Printf("      %s\n", role)
				}
			}
		} else {
			fmt.Printf("  Tenant Roles: none\n")
		}

		if user.Created > 0 {
			created := time.Unix(0, user.Created)
			fmt.Printf("  Created: %s\n", created.Format(time.RFC3339))
		}

		if user.LastLogin > 0 {
			lastLogin := time.Unix(user.LastLogin, 0)
			fmt.Printf("  Last Login: %s\n", lastLogin.Format(time.RFC3339))
		}

		if user.FromIp != "" {
			fmt.Printf("  From IP: %s\n", user.FromIp)
		}
	}
}
