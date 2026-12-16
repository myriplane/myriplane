// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"fmt"

	"github.com/myriplane/config"
	"github.com/spf13/cobra"
)

func CmdGetEnv(cmd *cobra.Command, args []string) error {

	SetLogLevel()
	conf := config.GetCtlConfig()

	fmt.Printf("MYRI_API_URL=\"%s\"\n", conf.APIUrl)

	if config.GetCtlRuntimeConfig().LoginAdmin {
		fmt.Printf("MYRI_API_TOKEN=\"%s\"\n", conf.TokenAdmin)
	} else {
		fmt.Printf("MYRI_API_TOKEN=\"%s\"\n", conf.Token)
	}

	return nil
}
