// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package plugin_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/myriplane/pkg/plugin"
	"gopkg.in/yaml.v3"
)

// getPluginPath returns the absolute path to the plugins directory
func getPluginPath() string {
	wd, _ := os.Getwd()
	// Try to find repo root by looking for plugins directory
	for {
		pluginPath := filepath.Join(wd, "plugins")
		if _, err := os.Stat(pluginPath); err == nil {
			return pluginPath
		}
		parent := filepath.Dir(wd)
		if parent == wd {
			break
		}
		wd = parent
	}
	// Fallback to relative path
	return "plugins"
}

// This file demonstrates a complete integration example showing how to use
// the plugin configuration system in a real-world scenario.

// TestFullIntegration demonstrates the complete workflow from YAML config
// to loaded and running plugins.
func TestFullIntegration(t *testing.T) {
	// Simulate loading a Myriplane config file with plugin configurations
	// Using exampleplugin which requires data_dir and example_field
	pluginPath := getPluginPath()
	examplePluginBinary := filepath.Join(pluginPath, "exec", "exampleplugin", "exampleplugin")
	yamlConfig := fmt.Sprintf(`
plugins:
  path: %q
  configs:
    loggingplugin:
      # Override binary path to use exampleplugin
      path: %q
      # Required fields for exampleplugin
      data_dir: "/tmp/exampleplugin1"
      example_field: "Test instance 1"
      # Original context fields (preserved for documentation/context)
      level: "info"
      output: "/var/log/myriplane/plugin.log"
      rotation:
        max_size_mb: 100
        max_files: 10
    metricsplugin:
      # Override binary path to use exampleplugin
      path: %q
      # Required fields for exampleplugin
      data_dir: "/tmp/exampleplugin2"
      example_field: "Test instance 2"
      # Original context fields
      endpoint: "http://metrics.example.com:9090"
      interval_seconds: 60
      enabled: true
      tags:
        environment: "production"
        region: "us-west-2"
    authplugin:
      # Override binary path to use exampleplugin
      path: %q
      # Required fields for exampleplugin
      data_dir: "/tmp/exampleplugin_prod"
      example_field: "Production instance"
      # Original context fields
      providers:
        - name: "okta"
          domain: "example.okta.com"
          client_id: "abc123"
        - name: "google"
          domain: "example.com"
          client_id: "xyz789"
      session_timeout: 3600
`, pluginPath, examplePluginBinary, examplePluginBinary, examplePluginBinary)

	// Parse the YAML into a config structure
	type Config struct {
		Plugins *plugin.GlobalPluginConfig `yaml:"plugins"`
	}

	var config Config
	if err := yaml.Unmarshal([]byte(yamlConfig), &config); err != nil {
		t.Fatalf("Failed to parse config: %v", err)
	}

	// Validate all plugin configurations
	if err := config.Plugins.ValidateConfigs(); err != nil {
		t.Fatalf("Invalid plugin configuration: %v", err)
	}

	t.Logf("Successfully validated %d plugin(s)", len(config.Plugins.GetPluginNames()))

	// Initialize the plugin manager
	manager, err := plugin.NewPluginManager(config.Plugins)
	if err != nil {
		t.Fatalf("Failed to create plugin manager: %v", err)
	}

	// Load all plugins
	if err := manager.LoadAllPlugins(); err != nil {
		t.Fatalf("Failed to load plugins: %v", err)
	}

	t.Logf("Loaded %d plugin(s)", len(manager.GetLoadedPluginNames()))

	// Verify plugins are loaded
	loadedNames := manager.GetLoadedPluginNames()
	expectedCount := 3
	if len(loadedNames) != expectedCount {
		t.Errorf("Expected %d plugins loaded, got %d", expectedCount, len(loadedNames))
	}

	// Verify original plugin names are preserved
	expectedNames := []string{"loggingplugin", "metricsplugin", "authplugin"}
	for _, expectedName := range expectedNames {
		if !manager.IsPluginLoaded(expectedName) {
			t.Errorf("Expected plugin '%s' to be loaded", expectedName)
		}
	}

	// Clean up
	if err := manager.UnloadAllPlugins(); err != nil {
		t.Logf("Warning: Failed to unload some plugins: %v", err)
	}
}

// TestRealWorldScenario demonstrates a realistic plugin loading scenario
func TestRealWorldScenario(t *testing.T) {
	// Define type-safe config structs for exampleplugin
	// Note: We can access both required fields and original context fields
	type ExamplePluginConfig struct {
		// Required fields for exampleplugin
		DataDir      string `yaml:"data_dir"`
		ExampleField string `yaml:"example_field"`
		// Original context fields (preserved for context, not used by plugin)
		Level    string `yaml:"level,omitempty"`
		Output   string `yaml:"output,omitempty"`
		Rotation struct {
			MaxSizeMB int `yaml:"max_size_mb,omitempty"`
			MaxFiles  int `yaml:"max_files,omitempty"`
		} `yaml:"rotation,omitempty"`
		Endpoint        string            `yaml:"endpoint,omitempty"`
		IntervalSeconds int               `yaml:"interval_seconds,omitempty"`
		Enabled         bool              `yaml:"enabled,omitempty"`
		Tags            map[string]string `yaml:"tags,omitempty"`
		Providers       []struct {
			Name     string `yaml:"name"`
			Domain   string `yaml:"domain"`
			ClientID string `yaml:"client_id"`
		} `yaml:"providers,omitempty"`
		SessionTimeout int `yaml:"session_timeout,omitempty"`
	}

	// Create the YAML config using original plugin names
	// Note: We preserve original plugin names and context fields while using exampleplugin binary
	pluginPath := getPluginPath()
	examplePluginBinary := filepath.Join(pluginPath, "exec", "exampleplugin", "exampleplugin")
	yamlConfig := fmt.Sprintf(`
path: %q
configs:
  loggingplugin:
    # Override binary path to use exampleplugin
    path: %q
    # Required fields for exampleplugin
    data_dir: "/tmp/exampleplugin1"
    example_field: "Primary instance"
    # Original context fields (preserved for documentation)
    level: "info"
    output: "/var/log/myriplane/plugin.log"
    rotation:
      max_size_mb: 100
      max_files: 10
  metricsplugin:
    # Override binary path to use exampleplugin
    path: %q
    # Required fields for exampleplugin
    data_dir: "/tmp/exampleplugin_replica"
    example_field: "Replica instance"
    # Original context fields
    endpoint: "http://metrics.example.com:9090"
    interval_seconds: 60
    enabled: true
    tags:
      environment: "production"
      region: "us-west-2"
  authplugin:
    # Override binary path to use exampleplugin
    path: %q
    # Required fields for exampleplugin
    data_dir: "/tmp/exampleplugin_backup"
    example_field: "Backup instance"
    # Original context fields
    providers:
      - name: "okta"
        domain: "example.okta.com"
        client_id: "abc123"
      - name: "google"
        domain: "example.com"
        client_id: "xyz789"
    session_timeout: 3600
`, pluginPath, examplePluginBinary, examplePluginBinary, examplePluginBinary)

	var globalConfig plugin.GlobalPluginConfig
	if err := yaml.Unmarshal([]byte(yamlConfig), &globalConfig); err != nil {
		t.Fatalf("Failed to unmarshal config: %v", err)
	}

	// Validate
	if err := globalConfig.ValidateConfigs(); err != nil {
		t.Fatalf("Validation failed: %v", err)
	}

	// Test loading logging plugin with type safety (using original name)
	var primaryConfig ExamplePluginConfig
	if err := globalConfig.GetPluginConfig("loggingplugin", &primaryConfig); err != nil {
		t.Fatalf("Failed to get logging config: %v", err)
	}

	if primaryConfig.DataDir != "/tmp/exampleplugin1" {
		t.Errorf("Expected data_dir '/tmp/exampleplugin1', got '%s'", primaryConfig.DataDir)
	}

	if primaryConfig.ExampleField != "Primary instance" {
		t.Errorf("Expected example_field 'Primary instance', got '%s'", primaryConfig.ExampleField)
	}

	// Verify original context fields are preserved
	if primaryConfig.Level != "info" {
		t.Errorf("Expected level 'info', got '%s'", primaryConfig.Level)
	}

	if primaryConfig.Rotation.MaxSizeMB != 100 {
		t.Errorf("Expected max_size_mb 100, got %d", primaryConfig.Rotation.MaxSizeMB)
	}

	t.Logf("✓ Logging plugin config validated (with original name and context preserved)")

	// Test loading metrics plugin (using original name)
	var replicaConfig ExamplePluginConfig
	if err := globalConfig.GetPluginConfig("metricsplugin", &replicaConfig); err != nil {
		t.Fatalf("Failed to get metrics config: %v", err)
	}

	if replicaConfig.DataDir != "/tmp/exampleplugin_replica" {
		t.Errorf("Expected data_dir '/tmp/exampleplugin_replica', got '%s'", replicaConfig.DataDir)
	}

	// Verify original context fields are preserved
	if !replicaConfig.Enabled {
		t.Error("Expected enabled to be true")
	}

	if replicaConfig.Tags["environment"] != "production" {
		t.Errorf("Expected environment tag 'production', got '%s'", replicaConfig.Tags["environment"])
	}

	t.Logf("✓ Metrics plugin config validated (with original name and context preserved)")

	// Test loading auth plugin (using original name)
	var backupConfig ExamplePluginConfig
	if err := globalConfig.GetPluginConfig("authplugin", &backupConfig); err != nil {
		t.Fatalf("Failed to get auth config: %v", err)
	}

	if backupConfig.ExampleField != "Backup instance" {
		t.Errorf("Expected example_field 'Backup instance', got '%s'", backupConfig.ExampleField)
	}

	// Verify original context fields are preserved
	if len(backupConfig.Providers) != 2 {
		t.Errorf("Expected 2 providers, got %d", len(backupConfig.Providers))
	}

	if backupConfig.Providers[0].Name != "okta" {
		t.Errorf("Expected first provider 'okta', got '%s'", backupConfig.Providers[0].Name)
	}

	if backupConfig.SessionTimeout != 3600 {
		t.Errorf("Expected session_timeout 3600, got %d", backupConfig.SessionTimeout)
	}

	t.Logf("✓ Auth plugin config validated (with original name and context preserved)")
}

// TestPluginManagerLifecycle tests the full plugin manager lifecycle
func TestPluginManagerLifecycle(t *testing.T) {
	pluginPath := getPluginPath()
	yamlConfig := fmt.Sprintf(`
path: %q
configs:
  exampleplugin:
    data_dir: "/tmp/test-exampleplugin1"
    example_field: "Lifecycle test instance 1"
  exampleplugin_2:
    data_dir: "/tmp/test-exampleplugin2"
    example_field: "Lifecycle test instance 2"
`, pluginPath)

	var globalConfig plugin.GlobalPluginConfig
	if err := yaml.Unmarshal([]byte(yamlConfig), &globalConfig); err != nil {
		t.Fatalf("Failed to unmarshal: %v", err)
	}

	// Create manager
	manager, err := plugin.NewPluginManager(&globalConfig)
	if err != nil {
		t.Fatalf("Failed to create manager: %v", err)
	}

	// Check initial state
	if len(manager.GetLoadedPluginNames()) != 0 {
		t.Error("Expected no plugins loaded initially")
	}

	// Load all plugins
	if err := manager.LoadAllPlugins(); err != nil {
		t.Fatalf("Failed to load plugins: %v", err)
	}

	// Verify plugins are loaded
	loadedNames := manager.GetLoadedPluginNames()
	if len(loadedNames) != 2 {
		t.Errorf("Expected 2 plugins loaded, got %d", len(loadedNames))
	}

	// Check specific plugin
	if !manager.IsPluginLoaded("exampleplugin") {
		t.Error("Expected exampleplugin to be loaded")
	}

	// Get plugin config
	config, err := manager.GetPluginConfig("exampleplugin")
	if err != nil {
		t.Fatalf("Failed to get plugin config: %v", err)
	}

	if config["data_dir"] != "/tmp/test-exampleplugin1" {
		t.Errorf("Expected data_dir '/tmp/test-exampleplugin1', got %v", config["data_dir"])
	}

	// Unload single plugin
	if err := manager.UnloadPlugin("exampleplugin"); err != nil {
		t.Fatalf("Failed to unload plugin: %v", err)
	}

	if manager.IsPluginLoaded("exampleplugin") {
		t.Error("Expected exampleplugin to be unloaded")
	}

	// Reload plugin
	if err := manager.ReloadPlugin("exampleplugin"); err != nil {
		t.Fatalf("Failed to reload plugin: %v", err)
	}

	if !manager.IsPluginLoaded("exampleplugin") {
		t.Error("Expected exampleplugin to be loaded after reload")
	}

	// Unload all
	if err := manager.UnloadAllPlugins(); err != nil {
		t.Fatalf("Failed to unload all plugins: %v", err)
	}

	if len(manager.GetLoadedPluginNames()) != 0 {
		t.Error("Expected no plugins loaded after UnloadAll")
	}

	t.Log("✓ Plugin manager lifecycle test passed")
}

// TestDynamicPluginDiscovery demonstrates discovering and processing unknown plugins
func TestDynamicPluginDiscovery(t *testing.T) {
	yamlConfig := `
path: "/opt/plugins"
configs:
  unknownplugin1:
    custom_field1: "value1"
    custom_field2: 42
  unknownplugin2:
    different_structure: true
    nested:
      data: "here"
  unknownplugin3:
    array_data:
      - item1
      - item2
      - item3
`

	var globalConfig plugin.GlobalPluginConfig
	if err := yaml.Unmarshal([]byte(yamlConfig), &globalConfig); err != nil {
		t.Fatalf("Failed to unmarshal: %v", err)
	}

	// Validate all configs are valid YAML
	if err := globalConfig.ValidateConfigs(); err != nil {
		t.Fatalf("Validation failed: %v", err)
	}

	// Discover all plugins dynamically
	discoveredPlugins := make(map[string]map[string]interface{})

	err := globalConfig.WalkPluginConfigs(func(name string, _ *yaml.Node) error {
		config, err := globalConfig.GetPluginConfigAsMap(name)
		if err != nil {
			return err
		}

		discoveredPlugins[name] = config
		t.Logf("Discovered plugin: %s with %d config keys", name, len(config))

		return nil
	})

	if err != nil {
		t.Fatalf("Failed to walk configs: %v", err)
	}

	if len(discoveredPlugins) != 3 {
		t.Errorf("Expected 3 plugins discovered, got %d", len(discoveredPlugins))
	}

	// Verify we can access the dynamic configs
	if plugin1, ok := discoveredPlugins["unknownplugin1"]; ok {
		if plugin1["custom_field1"] != "value1" {
			t.Errorf("Unexpected value for custom_field1: %v", plugin1["custom_field1"])
		}
	} else {
		t.Error("unknownplugin1 not discovered")
	}

	t.Log("✓ Dynamic plugin discovery test passed")
}

// TestErrorHandling tests various error scenarios
func TestErrorHandling(t *testing.T) {
	yamlConfig := `
path: "/opt/plugins"
configs:
  validplugin:
    field: "value"
`

	var globalConfig plugin.GlobalPluginConfig
	if err := yaml.Unmarshal([]byte(yamlConfig), &globalConfig); err != nil {
		t.Fatalf("Failed to unmarshal: %v", err)
	}

	// Test getting non-existent plugin
	var config map[string]interface{}
	err := globalConfig.GetPluginConfig("nonexistent", &config)
	if err == nil {
		t.Error("Expected error when getting non-existent plugin")
	}

	// Test HasPlugin
	if globalConfig.HasPlugin("nonexistent") {
		t.Error("HasPlugin should return false for non-existent plugin")
	}

	if !globalConfig.HasPlugin("validplugin") {
		t.Error("HasPlugin should return true for existing plugin")
	}

	// Test getting YAML for non-existent plugin
	_, err = globalConfig.GetPluginConfigAsYAML("nonexistent")
	if err == nil {
		t.Error("Expected error when getting YAML for non-existent plugin")
	}

	t.Log("✓ Error handling test passed")
}
