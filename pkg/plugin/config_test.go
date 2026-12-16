// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package plugin

import (
	"testing"

	"gopkg.in/yaml.v3"
)

// TestGlobalPluginConfigValidation tests YAML validation
func TestGlobalPluginConfigValidation(t *testing.T) {
	tests := []struct {
		name      string
		yamlInput string
		wantError bool
	}{
		{
			name: "valid plugin configs",
			yamlInput: `
path: "{{this}}/plugins"
configs:
  exampleplugin:
    example_field: "This is a test"
    timeout: 30
  anotherplugin:
    host: "localhost"
    port: 8080
`,
			wantError: false,
		},
		{
			name: "empty configs",
			yamlInput: `
path: "{{this}}/plugins"
configs: {}
`,
			wantError: false,
		},
		{
			name: "no configs field",
			yamlInput: `
path: "{{this}}/plugins"
`,
			wantError: false,
		},
		{
			name: "nested plugin config",
			yamlInput: `
path: "{{this}}/plugins"
configs:
  complexplugin:
    database:
      host: "localhost"
      port: 5432
    cache:
      enabled: true
      ttl: 3600
`,
			wantError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var config GlobalPluginConfig
			err := yaml.Unmarshal([]byte(tt.yamlInput), &config)
			if err != nil {
				t.Fatalf("Failed to unmarshal YAML: %v", err)
			}

			err = config.ValidateConfigs()
			if (err != nil) != tt.wantError {
				t.Errorf("ValidateConfigs() error = %v, wantError %v", err, tt.wantError)
			}
		})
	}
}

// TestGetPluginNames tests retrieving plugin names
func TestGetPluginNames(t *testing.T) {
	yamlInput := `
path: "{{this}}/plugins"
configs:
  plugin1:
    field: "value1"
  plugin2:
    field: "value2"
  plugin3:
    field: "value3"
`
	var config GlobalPluginConfig
	if err := yaml.Unmarshal([]byte(yamlInput), &config); err != nil {
		t.Fatalf("Failed to unmarshal YAML: %v", err)
	}

	names := config.GetPluginNames()
	if len(names) != 3 {
		t.Errorf("Expected 3 plugin names, got %d", len(names))
	}

	expectedNames := map[string]bool{
		"plugin1": true,
		"plugin2": true,
		"plugin3": true,
	}

	for _, name := range names {
		if !expectedNames[name] {
			t.Errorf("Unexpected plugin name: %s", name)
		}
	}
}

// TestGetPluginConfig tests retrieving and decoding plugin configs
func TestGetPluginConfig(t *testing.T) {
	yamlInput := `
path: "{{this}}/plugins"
configs:
  exampleplugin:
    example_field: "This is a test"
    timeout: 30
    enabled: true
`
	var globalConfig GlobalPluginConfig
	if err := yaml.Unmarshal([]byte(yamlInput), &globalConfig); err != nil {
		t.Fatalf("Failed to unmarshal YAML: %v", err)
	}

	type ExampleConfig struct {
		ExampleField string `yaml:"example_field"`
		Timeout      int    `yaml:"timeout"`
		Enabled      bool   `yaml:"enabled"`
	}

	var pluginConfig ExampleConfig
	err := globalConfig.GetPluginConfig("exampleplugin", &pluginConfig)
	if err != nil {
		t.Fatalf("GetPluginConfig() failed: %v", err)
	}

	if pluginConfig.ExampleField != "This is a test" {
		t.Errorf("Expected example_field = 'This is a test', got '%s'", pluginConfig.ExampleField)
	}
	if pluginConfig.Timeout != 30 {
		t.Errorf("Expected timeout = 30, got %d", pluginConfig.Timeout)
	}
	if !pluginConfig.Enabled {
		t.Errorf("Expected enabled = true, got false")
	}
}

// TestGetPluginConfigAsMap tests retrieving config as a map
func TestGetPluginConfigAsMap(t *testing.T) {
	yamlInput := `
path: "{{this}}/plugins"
configs:
  testplugin:
    key1: "value1"
    key2: 42
    key3: true
`
	var config GlobalPluginConfig
	if err := yaml.Unmarshal([]byte(yamlInput), &config); err != nil {
		t.Fatalf("Failed to unmarshal YAML: %v", err)
	}

	configMap, err := config.GetPluginConfigAsMap("testplugin")
	if err != nil {
		t.Fatalf("GetPluginConfigAsMap() failed: %v", err)
	}

	if configMap["key1"] != "value1" {
		t.Errorf("Expected key1 = 'value1', got '%v'", configMap["key1"])
	}
	if configMap["key2"] != 42 {
		t.Errorf("Expected key2 = 42, got %v", configMap["key2"])
	}
	if configMap["key3"] != true {
		t.Errorf("Expected key3 = true, got %v", configMap["key3"])
	}
}

// TestHasPlugin tests checking for plugin existence
func TestHasPlugin(t *testing.T) {
	yamlInput := `
path: "{{this}}/plugins"
configs:
  existingplugin:
    field: "value"
`
	var config GlobalPluginConfig
	if err := yaml.Unmarshal([]byte(yamlInput), &config); err != nil {
		t.Fatalf("Failed to unmarshal YAML: %v", err)
	}

	if !config.HasPlugin("existingplugin") {
		t.Error("Expected existingplugin to exist")
	}

	if config.HasPlugin("nonexistentplugin") {
		t.Error("Expected nonexistentplugin to not exist")
	}
}

// TestWalkPluginConfigs tests iterating through all plugin configs
func TestWalkPluginConfigs(t *testing.T) {
	yamlInput := `
path: "{{this}}/plugins"
configs:
  plugin1:
    field: "value1"
  plugin2:
    field: "value2"
`
	var config GlobalPluginConfig
	if err := yaml.Unmarshal([]byte(yamlInput), &config); err != nil {
		t.Fatalf("Failed to unmarshal YAML: %v", err)
	}

	visitedPlugins := make(map[string]bool)
	err := config.WalkPluginConfigs(func(pluginName string, configNode *yaml.Node) error {
		visitedPlugins[pluginName] = true
		return nil
	})

	if err != nil {
		t.Fatalf("WalkPluginConfigs() failed: %v", err)
	}

	if len(visitedPlugins) != 2 {
		t.Errorf("Expected to visit 2 plugins, visited %d", len(visitedPlugins))
	}

	if !visitedPlugins["plugin1"] || !visitedPlugins["plugin2"] {
		t.Error("Not all plugins were visited")
	}
}

// TestGetPluginConfigAsYAML tests retrieving raw YAML bytes
func TestGetPluginConfigAsYAML(t *testing.T) {
	yamlInput := `
path: "{{this}}/plugins"
configs:
  exampleplugin:
    example_field: "This is a test"
`
	var config GlobalPluginConfig
	if err := yaml.Unmarshal([]byte(yamlInput), &config); err != nil {
		t.Fatalf("Failed to unmarshal YAML: %v", err)
	}

	yamlBytes, err := config.GetPluginConfigAsYAML("exampleplugin")
	if err != nil {
		t.Fatalf("GetPluginConfigAsYAML() failed: %v", err)
	}

	// Verify we can unmarshal it back
	var result map[string]interface{}
	if err := yaml.Unmarshal(yamlBytes, &result); err != nil {
		t.Fatalf("Failed to unmarshal returned YAML: %v", err)
	}

	if result["example_field"] != "This is a test" {
		t.Errorf("Expected example_field = 'This is a test', got '%v'", result["example_field"])
	}
}

// TestComplexNestedConfig tests handling of complex nested configurations
func TestComplexNestedConfig(t *testing.T) {
	yamlInput := `
path: "{{this}}/plugins"
configs:
  complexplugin:
    database:
      host: "localhost"
      port: 5432
      credentials:
        username: "admin"
        password: "secret"
    features:
      - name: "feature1"
        enabled: true
      - name: "feature2"
        enabled: false
`
	var config GlobalPluginConfig
	if err := yaml.Unmarshal([]byte(yamlInput), &config); err != nil {
		t.Fatalf("Failed to unmarshal YAML: %v", err)
	}

	if err := config.ValidateConfigs(); err != nil {
		t.Fatalf("ValidateConfigs() failed: %v", err)
	}

	type Credentials struct {
		Username string `yaml:"username"`
		Password string `yaml:"password"`
	}

	type Database struct {
		Host        string      `yaml:"host"`
		Port        int         `yaml:"port"`
		Credentials Credentials `yaml:"credentials"`
	}

	type Feature struct {
		Name    string `yaml:"name"`
		Enabled bool   `yaml:"enabled"`
	}

	type ComplexConfig struct {
		Database Database  `yaml:"database"`
		Features []Feature `yaml:"features"`
	}

	var pluginConfig ComplexConfig
	err := config.GetPluginConfig("complexplugin", &pluginConfig)
	if err != nil {
		t.Fatalf("GetPluginConfig() failed: %v", err)
	}

	if pluginConfig.Database.Host != "localhost" {
		t.Errorf("Expected host = 'localhost', got '%s'", pluginConfig.Database.Host)
	}
	if pluginConfig.Database.Port != 5432 {
		t.Errorf("Expected port = 5432, got %d", pluginConfig.Database.Port)
	}
	if pluginConfig.Database.Credentials.Username != "admin" {
		t.Errorf("Expected username = 'admin', got '%s'", pluginConfig.Database.Credentials.Username)
	}
	if len(pluginConfig.Features) != 2 {
		t.Errorf("Expected 2 features, got %d", len(pluginConfig.Features))
	}
}
