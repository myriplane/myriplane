// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"github.com/myriplane/config"
	"github.com/myriplane/log"
)

func SetLogLevel() {
	conf := config.GetAgentConfig()
	if conf.Debug {
		_ = log.SetLevelByString("debug")
	} else {
		_ = log.SetLevelByString(conf.LogLevel)
	}
}
