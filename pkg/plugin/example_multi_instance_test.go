// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package plugin_test

import (
	"fmt"
	"log"
	"path/filepath"
	"testing"

	"github.com/myriplane/pkg/plugin"
	"gopkg.in/yaml.v3"
)

// This file demonstrates real-world multi-instance plugin scenarios

// Example 1: Multiple Database Connections
func Example_multiDatabasePlugins() {
	yamlConfig := `
plugins:
  path: "/opt/myriplane/plugins"
  configs:
    dbplugin:
      host: "primary.db.local"
      port: 5432
      max_connections: 100
      read_only: false
      role: "primary"
    dbplugin_replica1:
      host: "replica1.db.local"
      port: 5432
      max_connections: 50
      read_only: true
      role: "replica"
    dbplugin_replica2:
      host: "replica2.db.local"
      port: 5432
      max_connections: 50
      read_only: true
      role: "replica"
    dbplugin_analytics:
      host: "analytics.db.local"
      port: 5432
      max_connections: 25
      read_only: true
      role: "analytics"
`

	type DatabaseConfig struct {
		Host           string `yaml:"host"`
		Port           int    `yaml:"port"`
		MaxConnections int    `yaml:"max_connections"`
		ReadOnly       bool   `yaml:"read_only"`
		Role           string `yaml:"role"`
	}

	// Parse config
	type Config struct {
		Plugins *plugin.GlobalPluginConfig `yaml:"plugins"`
	}

	var config Config
	if err := yaml.Unmarshal([]byte(yamlConfig), &config); err != nil {
		log.Fatalf("Failed to parse config: %v", err)
	}

	// Validate
	if err := config.Plugins.ValidateConfigs(); err != nil {
		log.Fatalf("Validation failed: %v", err)
	}

	fmt.Printf("Total plugin instances: %d\n", len(config.Plugins.GetPluginNames()))
	fmt.Printf("Database plugin instances: %d\n", config.Plugins.GetPluginTypeCount("dbplugin"))

	// Process each database instance
	replicaCount := 0

	err := config.Plugins.WalkPluginType("dbplugin", func(instance plugin.PluginInstance, _ *yaml.Node) error {
		var dbConfig DatabaseConfig
		if err := config.Plugins.GetPluginConfig(instance.ConfigKey, &dbConfig); err != nil {
			return err
		}

		if dbConfig.Role == "primary" {
			fmt.Printf("Primary DB: %s:%d (max_conn: %d)\n", dbConfig.Host, dbConfig.Port, dbConfig.MaxConnections)
		} else {
			replicaCount++
			fmt.Printf("Replica (%s): %s:%d (max_conn: %d)\n",
				instance.InstanceID, dbConfig.Host, dbConfig.Port, dbConfig.MaxConnections)
		}

		return nil
	})

	if err != nil {
		log.Fatalf("Failed to process databases: %v", err)
	}

	fmt.Printf("\nConfiguration complete: 1 primary, %d replicas\n", replicaCount)

	// Output is not deterministic due to map iteration order
	// Just verify the function runs without error
}

// Example 2: Load Balancing Across Multiple Instances
func TestLoadBalancerScenario(t *testing.T) {
	yamlConfig := `
path: "/opt/plugins"
configs:
  webserver:
    port: 8080
    workers: 10
    region: "us-west-1"
    weight: 100
  webserver_2:
    port: 8081
    workers: 10
    region: "us-west-1"
    weight: 100
  webserver_3:
    port: 8082
    workers: 5
    region: "us-east-1"
    weight: 50
`

	type WebServerConfig struct {
		Port    int    `yaml:"port"`
		Workers int    `yaml:"workers"`
		Region  string `yaml:"region"`
		Weight  int    `yaml:"weight"`
	}

	var globalConfig plugin.GlobalPluginConfig
	if err := yaml.Unmarshal([]byte(yamlConfig), &globalConfig); err != nil {
		t.Fatalf("Failed to unmarshal: %v", err)
	}

	// Group servers by region
	serversByRegion := make(map[string][]WebServerConfig)

	err := globalConfig.WalkPluginType("webserver", func(instance plugin.PluginInstance, _ *yaml.Node) error {
		var config WebServerConfig
		if err := globalConfig.GetPluginConfig(instance.ConfigKey, &config); err != nil {
			return err
		}

		serversByRegion[config.Region] = append(serversByRegion[config.Region], config)
		return nil
	})

	if err != nil {
		t.Fatalf("Failed to process servers: %v", err)
	}

	// Verify grouping
	if len(serversByRegion["us-west-1"]) != 2 {
		t.Errorf("Expected 2 servers in us-west-1, got %d", len(serversByRegion["us-west-1"]))
	}

	if len(serversByRegion["us-east-1"]) != 1 {
		t.Errorf("Expected 1 server in us-east-1, got %d", len(serversByRegion["us-east-1"]))
	}

	t.Logf("✓ Load balancer configured with %d regions", len(serversByRegion))
}

// Example 3: Environment-Specific Plugin Instances
func TestEnvironmentSpecificInstances(t *testing.T) {
	yamlConfig := `
path: "/opt/plugins"
configs:
  monitoring_dev:
    endpoint: "http://dev-metrics.local:9090"
    interval: 10
    enabled: true
    environment: "development"
  monitoring_staging:
    endpoint: "http://staging-metrics.local:9090"
    interval: 30
    enabled: true
    environment: "staging"
  monitoring_prod:
    endpoint: "http://prod-metrics.local:9090"
    interval: 60
    enabled: true
    environment: "production"
`

	type MonitoringConfig struct {
		Endpoint    string `yaml:"endpoint"`
		Interval    int    `yaml:"interval"`
		Enabled     bool   `yaml:"enabled"`
		Environment string `yaml:"environment"`
	}

	var globalConfig plugin.GlobalPluginConfig
	if err := yaml.Unmarshal([]byte(yamlConfig), &globalConfig); err != nil {
		t.Fatalf("Failed to unmarshal: %v", err)
	}

	// Get production monitoring config
	instances := globalConfig.GetInstancesOfType("monitoring")

	var prodConfig *MonitoringConfig
	for _, instance := range instances {
		if instance.InstanceID == "prod" {
			var config MonitoringConfig
			if err := globalConfig.GetPluginConfig(instance.ConfigKey, &config); err != nil {
				t.Fatalf("Failed to get config: %v", err)
			}
			prodConfig = &config
			break
		}
	}

	if prodConfig == nil {
		t.Fatal("Production config not found")
	}

	// Verify production config has appropriate settings
	if prodConfig.Interval < 60 {
		t.Errorf("Production interval should be >= 60, got %d", prodConfig.Interval)
	}

	if prodConfig.Environment != "production" {
		t.Errorf("Expected environment 'production', got '%s'", prodConfig.Environment)
	}

	t.Logf("✓ Environment-specific instances configured correctly")
}

// Example 4: Dynamic Plugin Instance Management
func TestDynamicInstanceManagement(t *testing.T) {
	pluginPath := getPluginPath()
	examplePluginBinary := filepath.Join(pluginPath, "exec", "exampleplugin", "exampleplugin")
	yamlConfig := fmt.Sprintf(`
path: %q
configs:
  cache_session:
    # Override binary path to use exampleplugin
    path: %q
    # Required fields for exampleplugin
    data_dir: "/tmp/cache_session"
    example_field: "Session cache instance"
    # Original context fields (preserved for documentation)
    type: "redis"
    host: "session-cache.local"
    port: 6379
    ttl: 1800
    purpose: "session"
  cache_data:
    # Override binary path to use exampleplugin
    path: %q
    # Required fields for exampleplugin
    data_dir: "/tmp/cache_data"
    example_field: "Data cache instance"
    # Original context fields
    type: "redis"
    host: "data-cache.local"
    port: 6379
    ttl: 3600
    purpose: "data"
  cache_temp:
    # Override binary path to use exampleplugin
    path: %q
    # Required fields for exampleplugin
    data_dir: "/tmp/cache_temp"
    example_field: "Temporary cache instance"
    # Original context fields
    type: "redis"
    host: "temp-cache.local"
    port: 6379
    ttl: 300
    purpose: "temporary"
`, pluginPath, examplePluginBinary, examplePluginBinary, examplePluginBinary)

	// type CacheConfig struct {
	// 	Type    string `yaml:"type"`
	// 	Host    string `yaml:"host"`
	// 	Port    int    `yaml:"port"`
	// 	TTL     int    `yaml:"ttl"`
	// 	Purpose string `yaml:"purpose"`
	// }

	var globalConfig plugin.GlobalPluginConfig
	if err := yaml.Unmarshal([]byte(yamlConfig), &globalConfig); err != nil {
		t.Fatalf("Failed to unmarshal: %v", err)
	}

	manager, err := plugin.NewPluginManager(&globalConfig)
	if err != nil {
		t.Fatalf("Failed to create manager: %v", err)
	}

	// Load all cache instances
	if err := manager.LoadAllPlugins(); err != nil {
		t.Fatalf("Failed to load plugins: %v", err)
	}

	// Get all cache instances
	cacheInstances := manager.GetPluginsByType("cache")
	if len(cacheInstances) != 3 {
		t.Errorf("Expected 3 cache instances, got %d", len(cacheInstances))
	}

	// Find and verify each cache by purpose
	purposes := make(map[string]bool)
	for _, instance := range cacheInstances {
		if purpose, ok := instance.Config["purpose"].(string); ok {
			purposes[purpose] = true
		}
	}

	expectedPurposes := []string{"session", "data", "temporary"}
	for _, purpose := range expectedPurposes {
		if !purposes[purpose] {
			t.Errorf("Cache with purpose '%s' not found", purpose)
		}
	}

	// Test selective unloading (remove temporary cache)
	if err := manager.UnloadPlugin("cache_temp"); err != nil {
		t.Fatalf("Failed to unload cache_temp: %v", err)
	}

	// Verify others still loaded
	if !manager.IsPluginLoaded("cache_session") {
		t.Error("cache_session should still be loaded")
	}

	if !manager.IsPluginLoaded("cache_data") {
		t.Error("cache_data should still be loaded")
	}

	if manager.GetPluginTypeCount("cache") != 2 {
		t.Errorf("Expected 2 cache instances after unload, got %d", manager.GetPluginTypeCount("cache"))
	}

	// Cleanup
	if err := manager.UnloadAllPlugins(); err != nil {
		t.Fatalf("failed to unload plugins: %v", err)
	}

	t.Log("✓ Dynamic instance management test passed")
}

// Example 5: Plugin Instance Discovery and Inventory
func TestPluginInventory(t *testing.T) {
	yamlConfig := `
path: "/opt/plugins"
configs:
  dbplugin_primary:
    host: "db1.local"
  dbplugin_replica:
    host: "db2.local"
  cache_redis:
    host: "redis.local"
  cache_memcached:
    host: "memcached.local"
  monitor:
    endpoint: "metrics.local"
  logger_app:
    path: "/var/log/app.log"
  logger_access:
    path: "/var/log/access.log"
`

	var globalConfig plugin.GlobalPluginConfig
	if err := yaml.Unmarshal([]byte(yamlConfig), &globalConfig); err != nil {
		t.Fatalf("Failed to unmarshal: %v", err)
	}

	// Build inventory
	inventory := make(map[string][]string)

	instances := globalConfig.GetPluginInstances()
	for _, instance := range instances {
		inventory[instance.PluginType] = append(inventory[instance.PluginType], instance.ConfigKey)
	}

	// Verify inventory
	expectedInventory := map[string]int{
		"dbplugin": 2,
		"cache":    2,
		"monitor":  1,
		"logger":   2,
	}

	for pluginType, expectedCount := range expectedInventory {
		actualCount := len(inventory[pluginType])
		if actualCount != expectedCount {
			t.Errorf("Plugin type '%s': expected %d instances, got %d",
				pluginType, expectedCount, actualCount)
		}
	}

	// Generate report
	t.Log("Plugin Inventory:")
	for pluginType, instances := range inventory {
		t.Logf("  %s: %d instance(s)", pluginType, len(instances))
		for _, instance := range instances {
			t.Logf("    - %s", instance)
		}
	}

	t.Log("✓ Plugin inventory test passed")
}

// Example 6: Conditional Loading Based on Instance Configuration
func TestConditionalLoading(t *testing.T) {
	pluginPath := getPluginPath()
	examplePluginBinary := filepath.Join(pluginPath, "exec", "exampleplugin", "exampleplugin")
	yamlConfig := fmt.Sprintf(`
path: %q
configs:
  feature_auth:
    # Override binary path to use exampleplugin
    path: %q
    # Required fields for exampleplugin
    data_dir: "/tmp/feature_auth"
    example_field: "Auth feature instance"
    # Original context fields (preserved for documentation)
    enabled: true
    mode: "oauth2"
  feature_analytics:
    # Override binary path to use exampleplugin
    path: %q
    # Required fields for exampleplugin
    data_dir: "/tmp/feature_analytics"
    example_field: "Analytics feature instance"
    # Original context fields
    enabled: true
    mode: "realtime"
  feature_backup:
    # Override binary path to use exampleplugin
    path: %q
    # Required fields for exampleplugin
    data_dir: "/tmp/feature_backup"
    example_field: "Backup feature instance"
    # Original context fields
    enabled: false
    mode: "scheduled"
  feature_debug:
    # Override binary path to use exampleplugin
    path: %q
    # Required fields for exampleplugin
    data_dir: "/tmp/feature_debug"
    example_field: "Debug feature instance"
    # Original context fields
    enabled: true
    mode: "verbose"
`, pluginPath, examplePluginBinary, examplePluginBinary, examplePluginBinary, examplePluginBinary)

	type FeatureConfig struct {
		Enabled bool   `yaml:"enabled"`
		Mode    string `yaml:"mode"`
	}

	var globalConfig plugin.GlobalPluginConfig
	if err := yaml.Unmarshal([]byte(yamlConfig), &globalConfig); err != nil {
		t.Fatalf("Failed to unmarshal: %v", err)
	}

	manager, err := plugin.NewPluginManager(&globalConfig)
	if err != nil {
		t.Fatalf("Failed to create manager: %v", err)
	}

	// Selectively load only enabled features
	enabledCount := 0
	err = globalConfig.WalkPluginType("feature", func(instance plugin.PluginInstance, _ *yaml.Node) error {
		var config FeatureConfig
		if err := globalConfig.GetPluginConfig(instance.ConfigKey, &config); err != nil {
			return err
		}

		if config.Enabled {
			if err := manager.LoadPlugin(instance.ConfigKey); err != nil {
				return err
			}
			enabledCount++
			t.Logf("Loaded enabled feature: %s (mode: %s)", instance.ConfigKey, config.Mode)
		} else {
			t.Logf("Skipped disabled feature: %s", instance.ConfigKey)
		}

		return nil
	})

	if err != nil {
		t.Fatalf("Failed to conditionally load features: %v", err)
	}

	// Verify only enabled features are loaded
	if enabledCount != 3 {
		t.Errorf("Expected 3 enabled features, got %d", enabledCount)
	}

	if manager.GetPluginTypeCount("feature") != 3 {
		t.Errorf("Expected 3 loaded feature instances, got %d", manager.GetPluginTypeCount("feature"))
	}

	// Verify specific features
	if !manager.IsPluginLoaded("feature_auth") {
		t.Error("feature_auth should be loaded")
	}

	if manager.IsPluginLoaded("feature_backup") {
		t.Error("feature_backup should NOT be loaded (disabled)")
	}

	// Cleanup
	if err := manager.UnloadAllPlugins(); err != nil {
		t.Fatalf("failed to unload plugins: %v", err)
	}

	t.Log("✓ Conditional loading test passed")
}
