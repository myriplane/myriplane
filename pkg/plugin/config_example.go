// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package plugin

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// This file provides examples of how to use the GlobalPluginConfig
// These examples are for documentation purposes and can be referenced
// when implementing plugin configuration handling

// ExamplePluginSpecificConfig demonstrates defining a plugin-specific config struct
type ExamplePluginSpecificConfig struct {
	ExampleField string `yaml:"example_field"`
	Timeout      int    `yaml:"timeout"`
	Enabled      bool   `yaml:"enabled"`
}

// ExampleValidateAndProcessConfigs demonstrates how to validate and process all plugin configs
func ExampleValidateAndProcessConfigs(globalConfig *GlobalPluginConfig) error {
	// First, validate that all configs are legitimate YAML
	if err := globalConfig.ValidateConfigs(); err != nil {
		return fmt.Errorf("invalid plugin configuration: %w", err)
	}

	// Walk through each plugin config and process it
	err := globalConfig.WalkPluginConfigs(func(pluginName string, configNode *yaml.Node) error {
		log.Printf("Processing plugin: %s", pluginName)

		// You can decode into a generic map first to inspect
		configMap, err := globalConfig.GetPluginConfigAsMap(pluginName)
		if err != nil {
			return err
		}

		log.Printf("Plugin %s has %d config keys", pluginName, len(configMap))

		// Process each plugin based on your business logic
		// For example, you might load the plugin binary, pass it the config, etc.

		return nil
	})

	return err
}

// ExampleGetSpecificPluginConfig demonstrates retrieving and decoding a specific plugin's config
func ExampleGetSpecificPluginConfig(globalConfig *GlobalPluginConfig) error {
	// Define your plugin-specific config struct
	var exampleConfig ExamplePluginSpecificConfig

	// Decode the config for "exampleplugin" into the struct
	if err := globalConfig.GetPluginConfig("exampleplugin", &exampleConfig); err != nil {
		return fmt.Errorf("failed to get exampleplugin config: %w", err)
	}

	// Now you can use the strongly-typed config
	log.Printf("Example plugin field value: %s", exampleConfig.ExampleField)

	return nil
}

// ExampleCheckAndLoadPlugin demonstrates checking if a plugin exists before loading
func ExampleCheckAndLoadPlugin(globalConfig *GlobalPluginConfig, pluginName string) error {
	if !globalConfig.HasPlugin(pluginName) {
		return fmt.Errorf("plugin '%s' is not configured", pluginName)
	}

	// Get the config as raw YAML bytes (useful for passing to plugin processes)
	yamlBytes, err := globalConfig.GetPluginConfigAsYAML(pluginName)
	if err != nil {
		return err
	}

	log.Printf("Plugin %s config YAML:\n%s", pluginName, string(yamlBytes))

	// Here you would typically:
	// 1. Load the plugin binary from globalConfig.Path
	// 2. Start the plugin process
	// 3. Pass the config to the plugin via RPC/gRPC
	// 4. Register the plugin for use

	return nil
}

// ExampleIterateAllPlugins demonstrates listing and processing all configured plugins
func ExampleIterateAllPlugins(globalConfig *GlobalPluginConfig) {
	pluginNames := globalConfig.GetPluginNames()

	log.Printf("Found %d configured plugins", len(pluginNames))

	for _, name := range pluginNames {
		log.Printf("- %s", name)

		// Get as generic map for inspection
		config, err := globalConfig.GetPluginConfigAsMap(name)
		if err != nil {
			log.Printf("  Error reading config: %v", err)
			continue
		}

		// Inspect the config
		for key := range config {
			log.Printf("  Config key: %s", key)
		}
	}
}

// ExampleTypeSafePluginLoading demonstrates type-safe plugin configuration
func ExampleTypeSafePluginLoading(globalConfig *GlobalPluginConfig) error {
	// You might have different config types for different plugins
	type DatabasePluginConfig struct {
		ConnectionString string `yaml:"connection_string"`
		MaxConnections   int    `yaml:"max_connections"`
	}

	type CachePluginConfig struct {
		Host string `yaml:"host"`
		Port int    `yaml:"port"`
		TTL  int    `yaml:"ttl"`
	}

	// Load database plugin config
	if globalConfig.HasPlugin("dbplugin") {
		var dbConfig DatabasePluginConfig
		if err := globalConfig.GetPluginConfig("dbplugin", &dbConfig); err != nil {
			return err
		}
		log.Printf("DB Plugin - Connection: %s, Max Conns: %d",
			dbConfig.ConnectionString, dbConfig.MaxConnections)
	}

	// Load cache plugin config
	if globalConfig.HasPlugin("cacheplugin") {
		var cacheConfig CachePluginConfig
		if err := globalConfig.GetPluginConfig("cacheplugin", &cacheConfig); err != nil {
			return err
		}
		log.Printf("Cache Plugin - %s:%d, TTL: %d",
			cacheConfig.Host, cacheConfig.Port, cacheConfig.TTL)
	}

	return nil
}
