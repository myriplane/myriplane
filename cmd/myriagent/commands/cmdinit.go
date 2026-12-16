// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/myriplane/config"
	"github.com/myriplane/log"
	"github.com/myriplane/pkg/utils"
	"github.com/spf13/cobra"
)

func InitCmd(cmd *cobra.Command, args []string) error {
	logconfig := log.GetSubLogger("init")
	logconfig.Debugf("Myriagent init command called")

	if len(args) != 0 {
		return fmt.Errorf("surplus arguments provided")
	}

	// Get the configmap flag value
	configMapFlag, err := cmd.Flags().GetBool("configmap")
	if err != nil {
		return fmt.Errorf("error getting configmap flag: %v", err)
	}

	if configMapFlag {
		// dump to stdout as yaml
		yaml, err := config.GenerateMyriagentInitConfigMap()
		if err != nil {
			return fmt.Errorf("error generating ConfigMap YAML: %v", err)
		}
		fmt.Println(yaml)
		return nil
	}

	// Get the config file path from the flags
	conffiles, err := config.GetAgentConfigFiles()
	if err != nil {
		log.Errorf("Error getting config files: %v", err)
		return err
	}
	confPath := conffiles.ConfPath

	// Check if the config file already exists
	if utils.FileExists(confPath) {
		return fmt.Errorf("can't run init - config file exists (%s)", confPath)
	}

	// Ensure the directory exists
	configDir := filepath.Dir(confPath)
	if configDir != "." && configDir != "" {
		err := os.MkdirAll(configDir, 0755)
		if err != nil {
			return fmt.Errorf("error creating config directory %s: %v", configDir, err)
		}
	}

	// Generate the config content
	configContent, err := config.GenerateMyriagentInitConfig(confPath)
	if err != nil {
		return fmt.Errorf("error generating config: %v", err)
	}

	// Write the config file
	err = os.WriteFile(confPath, []byte(configContent), 0600)
	if err != nil {
		return fmt.Errorf("error writing config file %s: %v", confPath, err)
	}

	fmt.Printf("Myriagent config generated. Wrote to %s\n", confPath)
	fmt.Printf("\nNOTE: You will need to:\n")
	fmt.Printf("1. Replace the certificate placeholders with your actual PEM encoded certificates\n")
	fmt.Printf("2. Update the myriplane_endpoint if different from the default\n")
	fmt.Printf("3. Ensure the myri_id in the config matches the CN in your client certificate\n")
	fmt.Printf("4. Run myriagent with: ./myriagent run --conf %s\n", confPath)

	return nil
}
