// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"fmt"

	"github.com/myriplane/log"
	"github.com/spf13/cobra"
)

// init will initialize a myrictl to talk to the myriplane API
// this is the first command ran if myrictl was just installed
func CmdShowLogTags(cmd *cobra.Command, args []string) error {
	tagLoggers := log.GetTagLoggers()
	fmt.Printf("Log tags:\n")
	for _, logger := range tagLoggers {
		fmt.Printf(" %s: %s\n", logger.Name, logger.Description)
	}
	return nil
}
