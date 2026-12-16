// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"fmt"

	"github.com/myriplane/config"
	"github.com/spf13/cobra"
)

// init will initialize a myrictl to talk to the myriplane API
// this is the first command ran if myrictl was just installed
func CmdVersion(cmd *cobra.Command, version string, build string, args []string) error {
	fmt.Printf("myrictl version: %s\n", version)
	fmt.Printf("  build date: %s\n", build)
	fmt.Printf("myrictl lib version: %s\n", config.Version)
	return nil
}
