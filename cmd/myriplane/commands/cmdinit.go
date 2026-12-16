// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/chzyer/readline"
	"github.com/myriplane/config"
	"github.com/myriplane/log"
	"github.com/myriplane/pkg/utils"
	"github.com/spf13/cobra"
)

func InitCmd(cmd *cobra.Command, args []string) error {

	runopts, err := config.GetServerRunOpts()
	if err != nil {
		log.Errorf("Error getting run options: %v", err)
		os.Exit(2)
	}

	err = config.ProcessConfig()
	if err != nil {
		if !strings.Contains(err.Error(), "RootUserHash") {
			log.Errorf("Error processing config: %v", err)
			os.Exit(2)
		}
	}
	if config.GetConfig().Debug {
		log.SetLevel(log.DebugLevel)
	}

	fi, _ := os.Stdin.Stat()
	var password string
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
	if match {
		fmt.Printf("Hash verified.\n")
	} else {
		fmt.Printf("ERROR: Hash verification failed.\n")
	}

	// if config file exists, exit
	confpaths, err := config.GetConfigFiles()
	if err != nil {
		log.Errorf("Error getting config files: %v", err)
		os.Exit(2)
	}
	if utils.FileExists(confpaths.ConfPath) && !runopts.Overwrite {
		log.Errorf("Can't run init - config file exists (%s)", confpaths.ConfPath)
		os.Exit(2)
	}

	confout, err := config.GenerateMyriplaneInitConfig(hash, confpaths.ConfPath, runopts.Overwrite)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error generating example config: %v\n", err)
		os.Exit(2)
	}

	err = os.WriteFile(confpaths.ConfPath, []byte(confout), 0600)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error writing example config: %v\n", err)
		return err
	}
	fmt.Printf("Config generated. Wrote to %s\n", confpaths.ConfPath)

	return nil
}
