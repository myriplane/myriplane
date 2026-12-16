// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package plugin

import (
	"fmt"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	DefaultHeartbeatInterval    = "5s"
	DefaultMaxMissedHeartbeats  = 3
)

// GlobalPluginConfig represents the configuration for a plugin. This is referenced in the main config file for myriplane.
type GlobalPluginConfig struct {
	// Path to the plugins directory
	Path string `yaml:"path" env:"PLUGIN_PATH" default:"{{this}}/plugins"`

	// HeartbeatInterval is how often the host sends ping to plugins (e.g., "5s", "1m")
	HeartbeatInterval string `yaml:"heartbeat_interval" default:"5s" test:"$(validtimeduration)"`

	// MaxMissedHeartbeats is how many consecutive missed pongs before plugin is considered dead
	MaxMissedHeartbeats int `yaml:"max_missed_heartbeats" default:"3"`

	// Configs holds the dynamic plugin configurations as raw YAML
	// The key is the plugin name, and the value is the raw YAML node
	Configs map[string]yaml.Node `yaml:"configs"`
}

// GetHeartbeatInterval returns the configured heartbeat interval with a sensible default
func (g *GlobalPluginConfig) GetHeartbeatInterval() time.Duration {
	if g.HeartbeatInterval == "" {
		g.HeartbeatInterval = DefaultHeartbeatInterval
	}
	d, err := time.ParseDuration(g.HeartbeatInterval)
	if err != nil {
		return 5 * time.Second
	}
	return d
}

// GetMaxMissedHeartbeats returns the configured max missed heartbeats with a sensible default
func (g *GlobalPluginConfig) GetMaxMissedHeartbeats() int {
	if g.MaxMissedHeartbeats <= 0 {
		return DefaultMaxMissedHeartbeats
	}
	return g.MaxMissedHeartbeats
}

// plugins are loaded from the specified path in the PluginConfig struct.

// the paths underneath the PluginConfig struct
const PLUGIN_ENABLED_PATH = "enabled"   // plugins which are enabled. In this folder are YAML files with configs for any plugins which should be started
const PLUGIN_DISABLED_PATH = "disabled" // plugins which are disabled
const PLUGIN_EXEC_PATH = "exec"         // actual binary executables for plugins

// each plugin must have a config which at a minimum has these fields
type PluginConfig struct {
	// needs to be globally unique
	Name string `yaml:"name"`
	// Not required. By default the plugin is assumed to be in PLUGIN_PATH/exec/[Name of Plugin]/[Name of Plugin]
	Path string `yaml:"path"`
	// any other config data... fields other than the mandatory ones above are up to the implementor
}

// PluginInstance represents a single instance of a plugin
type PluginInstance struct {
	// The full config key (e.g., "exampleplugin_2")
	ConfigKey string
	// The plugin type (e.g., "exampleplugin")
	PluginType string
	// The instance ID (e.g., "2"), empty string for base plugin without suffix
	InstanceID string
}

// ParsePluginInstance parses a plugin config key into its type and instance ID
// Format: {plugin_type}_{instance_id} or just {plugin_type}
// Examples:
//   - "exampleplugin" -> PluginInstance{ConfigKey: "exampleplugin", PluginType: "exampleplugin", InstanceID: ""}
//   - "exampleplugin_2" -> PluginInstance{ConfigKey: "exampleplugin_2", PluginType: "exampleplugin", InstanceID: "2"}
//   - "my_plugin_foo" -> PluginInstance{ConfigKey: "my_plugin_foo", PluginType: "my_plugin", InstanceID: "foo"}
func ParsePluginInstance(configKey string) PluginInstance {
	lastUnderscore := strings.LastIndex(configKey, "_")

	if lastUnderscore == -1 {
		// No underscore, this is a base plugin without instance ID
		return PluginInstance{
			ConfigKey:  configKey,
			PluginType: configKey,
			InstanceID: "",
		}
	}

	// Split at last underscore to get plugin type and instance ID
	pluginType := configKey[:lastUnderscore]
	instanceID := configKey[lastUnderscore+1:]

	return PluginInstance{
		ConfigKey:  configKey,
		PluginType: pluginType,
		InstanceID: instanceID,
	}
}

// IsBaseInstance returns true if this is the base plugin instance (no instance ID suffix)
func (p PluginInstance) IsBaseInstance() bool {
	return p.InstanceID == ""
}

// ValidateConfigs validates that all plugin configs are valid YAML
func (g *GlobalPluginConfig) ValidateConfigs() error {
	if g.Configs == nil {
		return nil
	}

	for pluginName, node := range g.Configs {
		// Verify the node is a mapping (object/dictionary)
		if node.Kind != yaml.MappingNode {
			return fmt.Errorf("plugin config for '%s' must be a YAML mapping/object, got %v", pluginName, node.Kind)
		}

		// Additional validation: try to decode into a map to ensure it's valid YAML
		var testMap map[string]interface{}
		if err := (&node).Decode(&testMap); err != nil {
			return fmt.Errorf("plugin config for '%s' contains invalid YAML: %w", pluginName, err)
		}
	}

	return nil
}

// GetPluginNames returns a list of all plugin config keys defined in configs
// Note: This returns config keys like "exampleplugin", "exampleplugin_2", etc.
func (g *GlobalPluginConfig) GetPluginNames() []string {
	if g.Configs == nil {
		return []string{}
	}

	names := make([]string, 0, len(g.Configs))
	for name := range g.Configs {
		names = append(names, name)
	}
	return names
}

// GetPluginInstances returns a list of all plugin instances with parsed type and ID
func (g *GlobalPluginConfig) GetPluginInstances() []PluginInstance {
	if g.Configs == nil {
		return []PluginInstance{}
	}

	instances := make([]PluginInstance, 0, len(g.Configs))
	for configKey := range g.Configs {
		instances = append(instances, ParsePluginInstance(configKey))
	}
	return instances
}

// GetPluginTypes returns a list of unique plugin types (without instance IDs)
func (g *GlobalPluginConfig) GetPluginTypes() []string {
	if g.Configs == nil {
		return []string{}
	}

	typeMap := make(map[string]bool)
	for configKey := range g.Configs {
		instance := ParsePluginInstance(configKey)
		typeMap[instance.PluginType] = true
	}

	types := make([]string, 0, len(typeMap))
	for pluginType := range typeMap {
		types = append(types, pluginType)
	}
	return types
}

// GetInstancesOfType returns all plugin instances for a given plugin type
// Example: GetInstancesOfType("exampleplugin") returns instances for "exampleplugin", "exampleplugin_2", etc.
func (g *GlobalPluginConfig) GetInstancesOfType(pluginType string) []PluginInstance {
	if g.Configs == nil {
		return []PluginInstance{}
	}

	instances := make([]PluginInstance, 0)
	for configKey := range g.Configs {
		instance := ParsePluginInstance(configKey)
		if instance.PluginType == pluginType {
			instances = append(instances, instance)
		}
	}
	return instances
}

// HasPluginType checks if any instance of a plugin type exists
func (g *GlobalPluginConfig) HasPluginType(pluginType string) bool {
	if g.Configs == nil {
		return false
	}

	for configKey := range g.Configs {
		instance := ParsePluginInstance(configKey)
		if instance.PluginType == pluginType {
			return true
		}
	}
	return false
}

// GetPluginTypeCount returns the number of instances for a given plugin type
func (g *GlobalPluginConfig) GetPluginTypeCount(pluginType string) int {
	return len(g.GetInstancesOfType(pluginType))
}

// GetPluginConfig retrieves the configuration for a specific plugin config key and decodes it into the provided target
// The target should be a pointer to a struct that matches the expected plugin configuration structure
// pluginConfigKey can be either "exampleplugin" or "exampleplugin_2"
func (g *GlobalPluginConfig) GetPluginConfig(pluginConfigKey string, target interface{}) error {
	if g.Configs == nil {
		return fmt.Errorf("no plugin configs defined")
	}

	node, exists := g.Configs[pluginConfigKey]
	if !exists {
		return fmt.Errorf("plugin config for '%s' not found", pluginConfigKey)
	}

	if err := (&node).Decode(target); err != nil {
		return fmt.Errorf("failed to decode config for plugin '%s': %w", pluginConfigKey, err)
	}

	return nil
}

// GetPluginConfigAsMap retrieves the configuration for a specific plugin config key as a map[string]interface{}
func (g *GlobalPluginConfig) GetPluginConfigAsMap(pluginConfigKey string) (map[string]interface{}, error) {
	result := make(map[string]interface{})
	if err := g.GetPluginConfig(pluginConfigKey, &result); err != nil {
		return nil, err
	}
	return result, nil
}

// WalkPluginConfigs iterates through all plugin configs and calls the provided function for each
// The function receives the plugin config key and its raw YAML node
// If the function returns an error, iteration stops and the error is returned
func (g *GlobalPluginConfig) WalkPluginConfigs(fn func(pluginConfigKey string, configNode *yaml.Node) error) error {
	if g.Configs == nil {
		return nil
	}

	for pluginConfigKey, node := range g.Configs {
		nodeCopy := node
		if err := fn(pluginConfigKey, &nodeCopy); err != nil {
			return fmt.Errorf("error processing plugin '%s': %w", pluginConfigKey, err)
		}
	}

	return nil
}

// WalkPluginInstances iterates through all plugin configs with parsed instance information
// The function receives the PluginInstance and its raw YAML node
// If the function returns an error, iteration stops and the error is returned
func (g *GlobalPluginConfig) WalkPluginInstances(fn func(instance PluginInstance, configNode *yaml.Node) error) error {
	if g.Configs == nil {
		return nil
	}

	for pluginConfigKey, node := range g.Configs {
		instance := ParsePluginInstance(pluginConfigKey)
		nodeCopy := node
		if err := fn(instance, &nodeCopy); err != nil {
			return fmt.Errorf("error processing plugin instance '%s': %w", pluginConfigKey, err)
		}
	}

	return nil
}

// WalkPluginType iterates through all instances of a specific plugin type
// The function receives the PluginInstance and its raw YAML node for each instance
// If the function returns an error, iteration stops and the error is returned
func (g *GlobalPluginConfig) WalkPluginType(pluginType string, fn func(instance PluginInstance, configNode *yaml.Node) error) error {
	if g.Configs == nil {
		return nil
	}

	found := false
	for pluginConfigKey, node := range g.Configs {
		instance := ParsePluginInstance(pluginConfigKey)
		if instance.PluginType == pluginType {
			found = true
			nodeCopy := node
			if err := fn(instance, &nodeCopy); err != nil {
				return fmt.Errorf("error processing plugin instance '%s': %w", pluginConfigKey, err)
			}
		}
	}

	if !found {
		return fmt.Errorf("no instances found for plugin type '%s'", pluginType)
	}

	return nil
}

// GetPluginConfigAsYAML returns the raw YAML bytes for a specific plugin config key
func (g *GlobalPluginConfig) GetPluginConfigAsYAML(pluginConfigKey string) ([]byte, error) {
	if g.Configs == nil {
		return nil, fmt.Errorf("no plugin configs defined")
	}

	node, exists := g.Configs[pluginConfigKey]
	if !exists {
		return nil, fmt.Errorf("plugin config for '%s' not found", pluginConfigKey)
	}

	return yaml.Marshal(&node)
}

// HasPlugin checks if a plugin config key exists
func (g *GlobalPluginConfig) HasPlugin(pluginConfigKey string) bool {
	if g.Configs == nil {
		return false
	}
	_, exists := g.Configs[pluginConfigKey]
	return exists
}
