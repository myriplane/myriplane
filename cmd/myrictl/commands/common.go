// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"fmt"
	"os"
	"time"

	"github.com/myriplane/config"
	"github.com/myriplane/log"
	"github.com/myriplane/pkg/utils/request"
)

// EnsureAdminPrivileges automatically detects and enables admin token usage if available
// Returns true if admin privileges are available, false otherwise
func EnsureAdminPrivileges() (bool, error) {
	adminToken := config.GetCtlConfig().TokenAdmin
	hasAdminToken := len(adminToken) > 0
	usingAdmin := config.GetCtlRuntimeConfig().LoginAdmin

	// Auto-use admin token if available and no explicit user context specified
	if !usingAdmin && hasAdminToken && config.GetCtlRuntimeConfig().AsUser == "" {
		log.Debugf("Admin token available, automatically using admin privileges")
		// Temporarily set LoginAdmin to use admin token for this request
		config.GetCtlRuntimeConfig().LoginAdmin = true
		usingAdmin = true

		// Optional: Add info-level logging for transparency
		if config.GetCtlConfig().Debug {
			fmt.Fprintf(os.Stderr, "ℹ️  Using admin token automatically (use --user flag to override)\n")
		}
	}

	// If we still don't have admin privileges but the command requires it
	if !usingAdmin {
		if hasAdminToken {
			return false, fmt.Errorf("this command requires admin privileges. You have an admin token available - please run with --admin flag")
		} else {
			return false, fmt.Errorf("this command requires admin privileges. Please login as admin using 'myrictl login admin'")
		}
	}

	return true, nil
}

func SetLogLevel() {
	conf := config.GetCtlConfig()
	if conf.Debug {
		_ = log.SetLevelByString("debug")
	} else {
		_ = log.SetLevelByString(conf.LogLevel)
	}

}

func ExitWithError(desc string, err error) {
	if err == nil {
		fmt.Fprintf(os.Stderr, "Error: %s\n", desc)
	} else {
		fmt.Fprintf(os.Stderr, "Error: %s\nDetails: %v\n", desc, err)
	}
	os.Exit(2)
}

func GetReqFactoryForConfig() (reqfactory *request.ReqFactory, err error) {
	var opts []request.MyriReqOpts
	if config.GetCtlConfig().ServerCertPath != "" {
		log.Debugf("Using server cert: %s", config.GetCtlConfig().ServerCertPath)
		opts = append(opts, request.OptionServerCertPath(config.GetCtlConfig().ServerCertPath))
	}
	if config.GetCtlConfig().InsecureSkipVerify {
		log.Warnf("Skipping SSL verification")
		opts = append(opts, request.OptionInsecureSkipVerify())
	}
	if config.GetCtlConfig().Debug {
		opts = append(opts, request.OptionDebuglevel(2))
	}
	if config.GetCtlRuntimeConfig().Timeout != 0 {
		if config.GetCtlConfig().Debug {
			log.Debugf("Setting timeout to %d seconds", config.GetCtlRuntimeConfig().Timeout)
		}
		opts = append(opts, request.OptionTimeout(time.Duration(config.GetCtlRuntimeConfig().Timeout)*time.Second))
	}
	if !config.GetCtlRuntimeConfig().EnableGrpcServiceConfig {
		opts = append(opts, request.OptionDisableServiceConfig())
	}
	if config.GetCtlRuntimeConfig().Pretend {
		opts = append(opts, request.OptionDontSend())
	}
	if config.GetCtlRuntimeConfig().LoginAdmin {
		// see if we have an admin token
		tok := config.GetCtlConfig().TokenAdmin
		if len(tok) < 1 {
			err = fmt.Errorf("no JWT admin token set")
			return
		}
		if config.GetCtlConfig().Debug {
			log.Debugf("   ...using admin auth token")
		}
		opts = append(opts, request.OptionAuth(tok))
	} else {
		// see if we have a regular token
		found := false
		if config.GetCtlRuntimeConfig().AsUser != "" {
			for _, authinfo := range config.GetCtlConfig().Auths {
				if authinfo.UserName == config.GetCtlRuntimeConfig().AsUser ||
					authinfo.Alias == config.GetCtlRuntimeConfig().AsUser {
					if config.GetCtlConfig().Debug {
						log.Debugf("   ...using auth token for user %s / provider %s", config.GetCtlRuntimeConfig().AsUser, authinfo.Provider)
					}
					opts = append(opts, request.OptionAuth(authinfo.Token))
					found = true
					break
				}
			}
			if !found {
				err = fmt.Errorf("no auth token found for user %s", config.GetCtlRuntimeConfig().AsUser)
				return
			}
		} else {
			// use the first auth provider
			if len(config.GetCtlConfig().Auths) > 0 {
				opts = append(opts, request.OptionAuth(config.GetCtlConfig().Auths[0].Token))
			} else {
				log.Warnf("No auth token found")
				// err = fmt.Errorf("No auth token found")
				// os.Exit(2)
			}
		}
		// tok := config.GetCtlConfig().Token
		// if len(tok) > 0 {
		// 	if config.GetCtlConfig().Debug {
		// 		log.Debugf("   ...using auth token")
		// 	}
		// 	opts = append(opts, request.OptionAuth(tok))
		// }
	}

	// make a reqfactory
	reqfactory, err = request.NewReqFactory(opts...)
	return
}
