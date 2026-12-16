// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package main

import (
	"fmt"
	"os"

	"github.com/myriplane/cmd/myriagent/commands"
	"github.com/myriplane/config"
	"github.com/myriplane/log"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"go.izuma.io/conftagz"
)

var Version string
var BuildTime string

func main() {
	logmain := log.GetSubLogger("main")
	var getVersion bool

	rootCmd := &cobra.Command{
		Use:   "app",
		Short: "myriplane agent",
		RunE: func(cmd *cobra.Command, args []string) error {
			if getVersion {
				fmt.Printf("Version: %s\n", Version)
				fmt.Printf("Build time: %s\n", BuildTime)
				fmt.Printf("myriplane lib: %s\n", config.Version)
			}

			return nil
		},
	}
	rootCmd.PersistentFlags().BoolVar(&getVersion, "version", false, "Get version of binary.")

	runCmd := &cobra.Command{
		Use:   "run",
		Short: "run myriplane agent",
		RunE:  commands.CmdRun,
	}

	initCmd := &cobra.Command{
		Use:   "init",
		Short: "initialize myriagent config",
		RunE:  commands.InitCmd,
	}
	initCmd.PersistentFlags().Bool("configmap", false, "Write the config as a Kubernetes ConfigMap YAML")

	conftagz.RegisterCobraCmd("root", rootCmd)
	conftagz.RegisterCobraCmd("run", runCmd)
	conftagz.RegisterCobraCmd("init", initCmd)

	rootCmd.AddCommand(runCmd)
	rootCmd.AddCommand(initCmd)

	err := config.PreProcessAgentConfig()
	if err != nil {
		log.Fatalf("Unexpected error on config.PreProcess(): %v", err)
		os.Exit(2)
	}
	err = config.PreProcessAgentConfigFiles()
	if err != nil {
		if pflag.ErrHelp == err {
			if err := rootCmd.Help(); err != nil {
				log.Fatalf("Failed to show help: %v", err)
			}
			os.Exit(0)
		}
		log.Fatalf("Unexpected error on config.PreProcessAgentConfigFiles(): %v", err)
		os.Exit(2)
	}
	_ = rootCmd.ParseFlags(os.Args)
	// Ignore errors from rootCmd.ParseFlags as it doesn't know about command-specific flags
	if err := runCmd.ParseFlags(os.Args); err != nil {
		if pflag.ErrHelp != err {
			log.Fatalf("Failed to parse run command flags: %v", err)
		}
	}
	if err := initCmd.ParseFlags(os.Args); err != nil {
		if pflag.ErrHelp != err {
			log.Fatalf("Failed to parse init command flags: %v", err)
		}
	}

	err = rootCmd.Execute()
	if err != nil {
		logmain.Errorf("Error with c.Execute(): %v", err)
	}
}
