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
	authspec "github.com/myriplane/pkg/apispec/v1/auth"
	"github.com/myriplane/pkg/utils"
	"github.com/spf13/cobra"
	"google.golang.org/protobuf/encoding/protojson"
)

func CmdCreateUser(cmd *cobra.Command, args []string) error {
	SetLogLevel()
	conf := config.GetCtlConfig()
	runOpts := config.GetCtlRuntimeConfig()
	logcmd := log.GetSubLogger("create-user")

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
	if identity == "" {
		if len(args) > 0 {
			identity = args[0]
		} else {
			ExitWithError("Identity is required. Use --identity flag or provide it as the first argument.", nil)
		}
	}

	provider := "myriplane" // Default provider for create-user

	// Parse roles
	var roleMap map[string]int64
	if runOpts.UserRoles != "" {
		roleMap = make(map[string]int64)
		roles := strings.Split(runOpts.UserRoles, ",")
		for _, role := range roles {
			role = strings.TrimSpace(role)
			if role != "" {
				roleMap[role] = 0 // the initialVersion has to be 0
			}
		}
	}

	// Parse tenant roles
	tenantRoles := make(map[string]*apiobjects.RoleMap)
	if runOpts.UserTenantRoles != "" {
		tenantRolesStr := strings.Split(runOpts.UserTenantRoles, ",")
		for _, tr := range tenantRolesStr {
			parts := strings.SplitN(tr, ":", 2)
			if len(parts) != 2 {
				logcmd.Warnf("Invalid tenant role format: %s, expected format: tenant:role", tr)
				continue
			}
			tenant := strings.TrimSpace(parts[0])
			role := strings.TrimSpace(parts[1])

			if tenantRoles[tenant] == nil {
				tenantRoles[tenant] = &apiobjects.RoleMap{
					Values: make(map[string]int64),
				}
			}
			tenantRoles[tenant].Values[role] = 0 // initial role version has to be 0
		}
	}

	// Create user object
	user := &apiobjects.User{
		Identity:     identity,
		AuthProvider: provider,
		Roles:        roleMap,
		TenantRoles:  tenantRoles,
	}

	// Set display name if provided
	if runOpts.UserDisplayName != "" {
		user.DisplayName = runOpts.UserDisplayName
	}

	// Set email if provided
	if runOpts.UserEmail != "" {
		user.Email = runOpts.UserEmail
	}

	// Handle password hashing if password is provided
	if runOpts.UserPassword != "" {
		hashedPassword, _, err := utils.GenerateMyriplaneHashFromPlaintextPass(runOpts.UserPassword)
		if err != nil {
			ExitWithError("Error hashing password", err)
		}
		user.Hash = &hashedPassword
	} else if runOpts.UserHash != "" {
		// Use provided hash directly
		user.Hash = &runOpts.UserHash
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
		res, err := svc.CreateUser(ctx, &authspec.CreateUserRequest{
			User: user,
		})

		if err != nil {
			ExitWithError("Error sending request", err)
		}
		logcmd.Debugf("Response: %+v", res)

		displayCreateUserResponse(res)
	} else {
		// send the request
		var resp *http.Response
		if reqfactory.HaveAuth() {
			resp, err = reqfactory.Send(ctx, http.MethodPost, config.CtlAPIPath("api", "v1", "auth", "users"), &authspec.CreateUserRequest{
				User: user,
			})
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
			var respinfo authspec.CreateUserResponse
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

					displayCreateUserResponse(&respinfo)
				}
			}
			return nil
		}
	}
	return nil
}

func displayCreateUserResponse(resp *authspec.CreateUserResponse) {
	if resp.Status != "success" {
		if resp.Error != nil {
			fmt.Printf("Failed to create user: %s\n", *resp.Error)
		} else {
			fmt.Printf("Failed to create user: %s\n", resp.Status)
		}
		return
	}

	user := resp.User
	if user == nil {
		fmt.Printf("User created successfully but no user information returned\n")
		return
	}

	fmt.Printf("User created successfully:\n")
	fmt.Printf("  Identity: %s\n", user.Identity)
	fmt.Printf("  UUID: %s\n", user.Uuid)
	fmt.Printf("  Auth Provider: %s\n", user.AuthProvider)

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
}
