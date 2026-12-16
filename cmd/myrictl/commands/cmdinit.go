// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/myriplane/config"
	"github.com/myriplane/log"
	"github.com/spf13/cobra"
)

const (
	defaultAPIUrl = "https://loginmyriplane"
)

// init will initialize a myrictl to talk to the myriplane API
// this is the first command ran if myrictl was just installed
func InitCmd(cmd *cobra.Command, args []string) error {
	readErr, processErr := config.GetCtlConfigStatus()
	if readErr == nil {
		fmt.Printf("Config file already exists at %s\n", config.GetReadCtlConfigPath())

		confirm, err := promptUserConfirmation("Do you want to overwrite it? (y/N): ")
		if err != nil {
			if err == io.EOF {
				// Treat EOF as "no"
				return nil
			}
			return fmt.Errorf("error reading input: %w", err)
		}
		if !confirm {
			fmt.Println("Operation cancelled.")
			return nil
		}
	}
	if processErr != nil {
		log.Errorf("Error processing config file: %v", processErr)
		return fmt.Errorf("error processing config file: %w", processErr)
	}

	conf := config.GetCtlConfig()
	if conf == nil {
		return fmt.Errorf("error: config not initialized")
	}

	if conf.APIUrl == "" {
		conf.APIUrl = defaultAPIUrl
		_, _ = fmt.Fprintf(os.Stdout, "No API URL provided, using default: %s\n", defaultAPIUrl)
	}

	newconf, err := config.GenerateMyrictlInitConfig()
	if err != nil {
		log.Errorf("Error generating config: %v", err)
		return fmt.Errorf("error generating example config: %w", err)
	}

	confPath := config.GetCtlConfigFiles().ConfPath
	if confPath == "" {
		return fmt.Errorf("error: config path not set")
	}

	dir := filepath.Dir(confPath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("error creating config directory: %w", err)
	}

	if err := os.WriteFile(confPath, []byte(newconf), 0600); err != nil {
		return fmt.Errorf("error writing config file: %w", err)
	}
	fmt.Printf("Config generated. Wrote to %s\n", confPath)
	return nil
}

func promptUserConfirmation(prompt string) (bool, error) {
	fmt.Print(prompt)
	reader := bufio.NewReader(os.Stdin)
	response, err := reader.ReadString('\n')
	if err != nil {
		return false, err
	}
	response = strings.TrimSpace(strings.ToLower(response))
	return response == "y" || response == "yes", nil
}
