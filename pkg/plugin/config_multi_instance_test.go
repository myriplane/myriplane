// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package plugin

import (
	"testing"

	"gopkg.in/yaml.v3"
)

// TestParsePluginInstance tests parsing plugin config keys into type and instance ID
func TestParsePluginInstance(t *testing.T) {
	tests := []struct {
		name             string
		configKey        string
		expectedType     string
		expectedInstance string
		isBase           bool
	}{
		{
			name:             "base plugin without instance",
			configKey:        "exampleplugin",
			expectedType:     "exampleplugin",
			expectedInstance: "",
			isBase:           true,
		},
		{
			name:             "plugin with numeric instance",
			configKey:        "exampleplugin_2",
			expectedType:     "exampleplugin",
			expectedInstance: "2",
			isBase:           false,
		},
		{
			name:             "plugin with string instance",
			configKey:        "exampleplugin_foo",
			expectedType:     "exampleplugin",
			expectedInstance: "foo",
			isBase:           false,
		},
		{
			name:             "plugin with underscore in name",
			configKey:        "my_plugin_bar",
			expectedType:     "my_plugin",
			expectedInstance: "bar",
			isBase:           false,
		},
		{
			name:             "plugin with multiple underscores",
			configKey:        "my_complex_plugin_instance1",
			expectedType:     "my_complex_plugin",
			expectedInstance: "instance1",
			isBase:           false,
		},
		{
			name:             "plugin with uuid instance",
			configKey:        "dbplugin_abc123-def456",
			expectedType:     "dbplugin",
			expectedInstance: "abc123-def456",
			isBase:           false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			instance := ParsePluginInstance(tt.configKey)

			if instance.ConfigKey != tt.configKey {
				t.Errorf("Expected ConfigKey '%s', got '%s'", tt.configKey, instance.ConfigKey)
			}

			if instance.PluginType != tt.expectedType {
				t.Errorf("Expected PluginType '%s', got '%s'", tt.expectedType, instance.PluginType)
			}

			if instance.InstanceID != tt.expectedInstance {
				t.Errorf("Expected InstanceID '%s', got '%s'", tt.expectedInstance, instance.InstanceID)
			}

			if instance.IsBaseInstance() != tt.isBase {
				t.Errorf("Expected IsBaseInstance() to be %v, got %v", tt.isBase, instance.IsBaseInstance())
			}
		})
	}
}

// TestMultiInstanceConfig tests loading multiple instances of the same plugin type
func TestMultiInstanceConfig(t *testing.T) {
	yamlConfig := `
path: "/opt/plugins"
configs:
  exampleplugin:
    example_field: "This is instance 1"
    timeout: 30
  exampleplugin_2:
    example_field: "This is instance 2"
    timeout: 60
  exampleplugin_prod:
    example_field: "This is production"
    timeout: 120
  otherplugin:
    setting: "single instance"
`

	var config GlobalPluginConfig
	if err := yaml.Unmarshal([]byte(yamlConfig), &config); err != nil {
		t.Fatalf("Failed to unmarshal: %v", err)
	}

	// Validate all configs
	if err := config.ValidateConfigs(); err != nil {
		t.Fatalf("Validation failed: %v", err)
	}

	// Test GetPluginNames returns all config keys
	names := config.GetPluginNames()
	if len(names) != 4 {
		t.Errorf("Expected 4 config keys, got %d", len(names))
	}

	// Test GetPluginTypes returns unique types
	types := config.GetPluginTypes()
	if len(types) != 2 {
		t.Errorf("Expected 2 plugin types, got %d", len(types))
	}

	// Test GetInstancesOfType
	exampleInstances := config.GetInstancesOfType("exampleplugin")
	if len(exampleInstances) != 3 {
		t.Errorf("Expected 3 instances of exampleplugin, got %d", len(exampleInstances))
	}

	otherInstances := config.GetInstancesOfType("otherplugin")
	if len(otherInstances) != 1 {
		t.Errorf("Expected 1 instance of otherplugin, got %d", len(otherInstances))
	}

	// Test HasPluginType
	if !config.HasPluginType("exampleplugin") {
		t.Error("Expected exampleplugin type to exist")
	}

	if !config.HasPluginType("otherplugin") {
		t.Error("Expected otherplugin type to exist")
	}

	if config.HasPluginType("nonexistent") {
		t.Error("Expected nonexistent type to not exist")
	}

	// Test GetPluginTypeCount
	if count := config.GetPluginTypeCount("exampleplugin"); count != 3 {
		t.Errorf("Expected 3 instances of exampleplugin, got %d", count)
	}

	if count := config.GetPluginTypeCount("otherplugin"); count != 1 {
		t.Errorf("Expected 1 instance of otherplugin, got %d", count)
	}
}

// TestGetInstanceConfigs tests retrieving configs for specific instances
func TestGetInstanceConfigs(t *testing.T) {
	yamlConfig := `
path: "/opt/plugins"
configs:
  exampleplugin:
    example_field: "Base instance"
    timeout: 30
  exampleplugin_2:
    example_field: "Second instance"
    timeout: 60
  exampleplugin_prod:
    example_field: "Production instance"
    timeout: 120
`

	var config GlobalPluginConfig
	if err := yaml.Unmarshal([]byte(yamlConfig), &config); err != nil {
		t.Fatalf("Failed to unmarshal: %v", err)
	}

	type ExampleConfig struct {
		ExampleField string `yaml:"example_field"`
		Timeout      int    `yaml:"timeout"`
	}

	// Test base instance
	var baseConfig ExampleConfig
	if err := config.GetPluginConfig("exampleplugin", &baseConfig); err != nil {
		t.Fatalf("Failed to get base config: %v", err)
	}
	if baseConfig.ExampleField != "Base instance" {
		t.Errorf("Expected 'Base instance', got '%s'", baseConfig.ExampleField)
	}
	if baseConfig.Timeout != 30 {
		t.Errorf("Expected timeout 30, got %d", baseConfig.Timeout)
	}

	// Test second instance
	var secondConfig ExampleConfig
	if err := config.GetPluginConfig("exampleplugin_2", &secondConfig); err != nil {
		t.Fatalf("Failed to get second config: %v", err)
	}
	if secondConfig.ExampleField != "Second instance" {
		t.Errorf("Expected 'Second instance', got '%s'", secondConfig.ExampleField)
	}
	if secondConfig.Timeout != 60 {
		t.Errorf("Expected timeout 60, got %d", secondConfig.Timeout)
	}

	// Test prod instance
	var prodConfig ExampleConfig
	if err := config.GetPluginConfig("exampleplugin_prod", &prodConfig); err != nil {
		t.Fatalf("Failed to get prod config: %v", err)
	}
	if prodConfig.ExampleField != "Production instance" {
		t.Errorf("Expected 'Production instance', got '%s'", prodConfig.ExampleField)
	}
	if prodConfig.Timeout != 120 {
		t.Errorf("Expected timeout 120, got %d", prodConfig.Timeout)
	}
}

// TestWalkPluginInstances tests iterating with instance information
func TestWalkPluginInstances(t *testing.T) {
	yamlConfig := `
path: "/opt/plugins"
configs:
  exampleplugin:
    field: "value1"
  exampleplugin_2:
    field: "value2"
  otherplugin:
    field: "value3"
`

	var config GlobalPluginConfig
	if err := yaml.Unmarshal([]byte(yamlConfig), &config); err != nil {
		t.Fatalf("Failed to unmarshal: %v", err)
	}

	visitedInstances := make(map[string]PluginInstance)
	err := config.WalkPluginInstances(func(instance PluginInstance, _ *yaml.Node) error {
		visitedInstances[instance.ConfigKey] = instance
		return nil
	})

	if err != nil {
		t.Fatalf("WalkPluginInstances failed: %v", err)
	}

	if len(visitedInstances) != 3 {
		t.Errorf("Expected 3 instances visited, got %d", len(visitedInstances))
	}

	// Verify base instance
	if instance, ok := visitedInstances["exampleplugin"]; ok {
		if instance.PluginType != "exampleplugin" {
			t.Errorf("Expected type 'exampleplugin', got '%s'", instance.PluginType)
		}
		if !instance.IsBaseInstance() {
			t.Error("Expected base instance")
		}
	} else {
		t.Error("exampleplugin not visited")
	}

	// Verify instance with ID
	if instance, ok := visitedInstances["exampleplugin_2"]; ok {
		if instance.PluginType != "exampleplugin" {
			t.Errorf("Expected type 'exampleplugin', got '%s'", instance.PluginType)
		}
		if instance.InstanceID != "2" {
			t.Errorf("Expected instance ID '2', got '%s'", instance.InstanceID)
		}
		if instance.IsBaseInstance() {
			t.Error("Expected non-base instance")
		}
	} else {
		t.Error("exampleplugin_2 not visited")
	}
}

// TestWalkPluginType tests iterating over instances of a specific type
func TestWalkPluginType(t *testing.T) {
	yamlConfig := `
path: "/opt/plugins"
configs:
  exampleplugin:
    field: "value1"
  exampleplugin_2:
    field: "value2"
  exampleplugin_3:
    field: "value3"
  otherplugin:
    field: "value4"
`

	var config GlobalPluginConfig
	if err := yaml.Unmarshal([]byte(yamlConfig), &config); err != nil {
		t.Fatalf("Failed to unmarshal: %v", err)
	}

	// Walk only exampleplugin instances
	exampleCount := 0
	err := config.WalkPluginType("exampleplugin", func(instance PluginInstance, _ *yaml.Node) error {
		if instance.PluginType != "exampleplugin" {
			t.Errorf("Expected type 'exampleplugin', got '%s'", instance.PluginType)
		}
		exampleCount++
		return nil
	})

	if err != nil {
		t.Fatalf("WalkPluginType failed: %v", err)
	}

	if exampleCount != 3 {
		t.Errorf("Expected 3 exampleplugin instances, got %d", exampleCount)
	}

	// Walk otherplugin instances
	otherCount := 0
	err = config.WalkPluginType("otherplugin", func(instance PluginInstance, _ *yaml.Node) error {
		otherCount++
		return nil
	})

	if err != nil {
		t.Fatalf("WalkPluginType failed: %v", err)
	}

	if otherCount != 1 {
		t.Errorf("Expected 1 otherplugin instance, got %d", otherCount)
	}

	// Try walking non-existent type
	err = config.WalkPluginType("nonexistent", func(instance PluginInstance, _ *yaml.Node) error {
		return nil
	})

	if err == nil {
		t.Error("Expected error when walking non-existent type")
	}
}

// TestGetPluginInstances tests retrieving all instances with parsed info
func TestGetPluginInstances(t *testing.T) {
	yamlConfig := `
path: "/opt/plugins"
configs:
  plugin1:
    field: "value1"
  plugin2_instance1:
    field: "value2"
  plugin2_instance2:
    field: "value3"
`

	var config GlobalPluginConfig
	if err := yaml.Unmarshal([]byte(yamlConfig), &config); err != nil {
		t.Fatalf("Failed to unmarshal: %v", err)
	}

	instances := config.GetPluginInstances()

	if len(instances) != 3 {
		t.Errorf("Expected 3 instances, got %d", len(instances))
	}

	// Count by type
	plugin1Count := 0
	plugin2Count := 0
	for _, instance := range instances {
		switch instance.PluginType {
		case "plugin1":
			plugin1Count++
		case "plugin2":
			plugin2Count++
		}
	}

	if plugin1Count != 1 {
		t.Errorf("Expected 1 plugin1 instance, got %d", plugin1Count)
	}

	if plugin2Count != 2 {
		t.Errorf("Expected 2 plugin2 instances, got %d", plugin2Count)
	}
}

// TestPluginManagerMultiInstance tests PluginManager with multiple instances
func TestPluginManagerMultiInstance(t *testing.T) {
	t.Skip("Skipping test that requires actual plugin binaries to be built")
	yamlConfig := `
path: "/tmp/plugins"
configs:
  testplugin:
    enabled: true
    port: 8080
  testplugin_2:
    enabled: true
    port: 8081
  testplugin_backup:
    enabled: false
    port: 8082
  otherplugin:
    setting: "value"
`

	var config GlobalPluginConfig
	if err := yaml.Unmarshal([]byte(yamlConfig), &config); err != nil {
		t.Fatalf("Failed to unmarshal: %v", err)
	}

	manager, err := NewPluginManager(&config)
	if err != nil {
		t.Fatalf("Failed to create manager: %v", err)
	}

	// Load all plugins
	if err := manager.LoadAllPlugins(); err != nil {
		t.Fatalf("Failed to load plugins: %v", err)
	}

	// Test GetLoadedPluginNames
	loadedNames := manager.GetLoadedPluginNames()
	if len(loadedNames) != 4 {
		t.Errorf("Expected 4 plugins loaded, got %d", len(loadedNames))
	}

	// Test GetLoadedPluginTypes
	loadedTypes := manager.GetLoadedPluginTypes()
	if len(loadedTypes) != 2 {
		t.Errorf("Expected 2 plugin types loaded, got %d", len(loadedTypes))
	}

	// Test GetPluginTypeCount
	testPluginCount := manager.GetPluginTypeCount("testplugin")
	if testPluginCount != 3 {
		t.Errorf("Expected 3 testplugin instances, got %d", testPluginCount)
	}

	// Test IsPluginTypeLoaded
	if !manager.IsPluginTypeLoaded("testplugin") {
		t.Error("Expected testplugin type to be loaded")
	}

	if !manager.IsPluginTypeLoaded("otherplugin") {
		t.Error("Expected otherplugin type to be loaded")
	}

	// Test GetPluginsByType
	testPlugins := manager.GetPluginsByType("testplugin")
	if len(testPlugins) != 3 {
		t.Errorf("Expected 3 testplugin instances, got %d", len(testPlugins))
	}

	// Verify each instance has correct info
	for _, plugin := range testPlugins {
		if plugin.Instance.PluginType != "testplugin" {
			t.Errorf("Expected plugin type 'testplugin', got '%s'", plugin.Instance.PluginType)
		}

		// Binary path should use plugin type, not config key
		expectedBinaryName := "testplugin" // Not testplugin_2, testplugin_backup, etc.
		if !contains(plugin.BinaryPath, expectedBinaryName) {
			t.Errorf("Expected binary path to contain '%s', got '%s'", expectedBinaryName, plugin.BinaryPath)
		}
	}

	// Test unloading single instance
	if err := manager.UnloadPlugin("testplugin_2"); err != nil {
		t.Fatalf("Failed to unload plugin: %v", err)
	}

	if manager.IsPluginLoaded("testplugin_2") {
		t.Error("Expected testplugin_2 to be unloaded")
	}

	// Other instances should still be loaded
	if !manager.IsPluginLoaded("testplugin") {
		t.Error("Expected testplugin to still be loaded")
	}

	if manager.GetPluginTypeCount("testplugin") != 2 {
		t.Errorf("Expected 2 testplugin instances after unload, got %d", manager.GetPluginTypeCount("testplugin"))
	}

	// Test UnloadPluginType
	if err := manager.UnloadPluginType("testplugin"); err != nil {
		t.Fatalf("Failed to unload plugin type: %v", err)
	}

	if manager.IsPluginTypeLoaded("testplugin") {
		t.Error("Expected testplugin type to be unloaded")
	}

	if manager.GetPluginTypeCount("testplugin") != 0 {
		t.Errorf("Expected 0 testplugin instances, got %d", manager.GetPluginTypeCount("testplugin"))
	}

	// otherplugin should still be loaded
	if !manager.IsPluginTypeLoaded("otherplugin") {
		t.Error("Expected otherplugin to still be loaded")
	}

	// Test ReloadPluginType
	if err := manager.ReloadPluginType("otherplugin"); err != nil {
		t.Fatalf("Failed to reload plugin type: %v", err)
	}

	if !manager.IsPluginTypeLoaded("otherplugin") {
		t.Error("Expected otherplugin to be loaded after reload")
	}
}

// Helper function
func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > len(substr) && (s[:len(substr)] == substr || s[len(s)-len(substr):] == substr || containsMiddle(s, substr)))
}

func containsMiddle(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
