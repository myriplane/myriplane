// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"bufio"
	"fmt"
	"os"

	"github.com/chzyer/readline"
	"github.com/myriplane/config"
	"github.com/myriplane/log"
	"github.com/myriplane/pkg/utils"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

func UpdateRootHashCmd(cmd *cobra.Command, args []string) error {

	runopts, err := config.GetServerRunOpts()
	if err != nil {
		log.Errorf("Error getting run options: %v", err)
		os.Exit(2)
	}

	logrun := log.GetSubLogger("update-root-hash")
	conffiles, err := config.GetConfigFiles()
	if err != nil {
		logrun.Errorf("Error with config files: %v", err)
		os.Exit(2)
	}
	_, err = config.ReadConfig(conffiles.ConfPath, true)
	// config can be accessed with config.GetConfig()
	if err != nil {
		log.Warnf("Error processing config  (%s): %v", config.GetReadConfigPath(), err)
	}
	conf := config.GetConfig()

	if conf.Debug {
		log.SetLevel(log.DebugLevel)
	}

	fi, _ := os.Stdin.Stat()
	var password string
	var ok bool
	password, ok = os.LookupEnv("NEW_PW_MYRIPLANE")
	if !ok {
		if runopts.HashFromStdin {
			if (fi.Mode() & os.ModeCharDevice) == 0 {
				reader := bufio.NewReader(os.Stdin)
				password, _ = reader.ReadString('\n')
			} else {
				fmt.Fprintf(os.Stderr, "Error: stdin is empty.\n")
				os.Exit(1)
			}
		} else {
			l, err := readline.NewEx(&readline.Config{
				//				Prompt:          "\033[31m»\033[0m ",
				//				HistoryFile:     "/tmp/readline.tmp",
				//				AutoComplete:    completer,
				//				InterruptPrompt: "^C",
				//				EOFPrompt:       "exit",

				//				HistorySearchFold:   true,
				//				FuncFilterInputRune: filterInput,
			})
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error with readline: %s\n", err.Error())
				os.Exit(1)
			}

			fmt.Printf("Generate a password hash for the config file.\n")
			var passwordb, passwordb2 []byte
			passwordb, err = l.ReadPassword("Enter secret: ")
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error with readline: %s\n", err.Error())
				os.Exit(1)
			}
			passwordb2, err = l.ReadPassword("Enter secret again: ")
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error with readline: %s\n", err.Error())
				os.Exit(1)
			}
			password = string(passwordb)
			password2 := string(passwordb2)
			if password != password2 {
				fmt.Printf("Passwords do not match.\n")
				os.Exit(1)
			}
		}
	} else {
		fmt.Printf("Got pass from env var.\n")
	}
	var hash, shasum string
	hash, shasum, err = utils.GenerateMyriplaneHashFromPlaintextPass(password)
	if err != nil {
		fmt.Printf("Error generating hash: %s\n", err.Error())
		os.Exit(1)
	}
	//fmt.Printf("Hash: %s\n", hash)
	// verify the hash works
	var match bool
	match, err = utils.Argon2CompareHashAndSecret(shasum, hash)
	if err != nil {
		fmt.Printf("Error verifying hash: %s\n", err.Error())
		os.Exit(1)
	}
	if !match {
		fmt.Printf("ERROR: Hash verification failed.\n")
		os.Exit(1)
	}

	confpaths, err := config.GetConfigFiles()
	if err != nil {
		log.Errorf("Error getting config files: %v", err)
		os.Exit(2)
	}
	if !utils.FileExists(confpaths.ConfPath) {
		log.Errorf("Can't run init - config file does not exist (%s)", confpaths.ConfPath)
		os.Exit(2)
	}

	err = utils.ModifyYamlFile(config.GetReadConfigPath(), []string{"root_user_hash"}, &yaml.Node{
		Kind:  yaml.ScalarNode,
		Value: hash,
	})

	if err != nil {
		fmt.Printf("Error modifying file (%s): %s\n", config.GetReadConfigPath(), err.Error())
		os.Exit(1)
	} else {
		fmt.Printf("Hash updated (%s). You will need to restart myriplane to take effect.\n", config.GetReadConfigPath())
	}

	return nil
}
