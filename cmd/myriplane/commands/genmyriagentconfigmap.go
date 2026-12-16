// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"fmt"

	"github.com/myriplane/config"
	"github.com/myriplane/log"
	"github.com/spf13/cobra"
)

func GenMyriagentConfigMapCmd(cmd *cobra.Command, args []string) error {
	logcmd := log.GetSubLogger("gen-myriagent-configmap")
	logcmd.Debugf("Gen myriagent configmap command called")

	if len(args) != 1 {
		return fmt.Errorf("exactly one argument (ID) is required")
	}

	id := args[0]
	if id == "" {
		return fmt.Errorf("ID cannot be empty")
	}

	// Load config to ensure we have access to the internal CA
	conffiles, err := config.GetConfigFiles()
	if err != nil {
		logcmd.Errorf("Error getting config files: %v", err)
		return err
	}

	_, err = config.ReadConfig(conffiles.ConfPath, true)
	if err != nil {
		logcmd.Errorf("Error reading config: %v", err)
		return err
	}

	// Generate the ConfigMap
	configMapYAML, err := config.GetConfigMapForMyriagent(id)
	if err != nil {
		logcmd.Errorf("Error generating ConfigMap: %v", err)
		return err
	}

	// Output to stdout
	fmt.Print(configMapYAML)

	return nil
}
