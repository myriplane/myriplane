// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"errors"
	"fmt"

	"github.com/myriplane/config"
	"github.com/spf13/cobra"
)

func NewClusterTemplate(cmd *cobra.Command, args []string) error {
	// logrun := log.GetSubLogger("run")

	config := config.GetCtlConfig()

	if len(args) != 0 {
		return errors.New("surplus arguments provided")
	}

	fmt.Printf("Config is: %+v\n", config)

	// TODO - make REST call to myriplane API to allocate for new cluster, and get a YAML template
	return nil
}
