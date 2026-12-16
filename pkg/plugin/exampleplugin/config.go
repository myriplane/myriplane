// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package exampleplugin

import "github.com/myriplane/pkg/plugin"

type Config struct {
	plugin.PluginConfig
	DataDir      string `yaml:"data_dir"`
	ExampleField string `yaml:"example_field"`
}
