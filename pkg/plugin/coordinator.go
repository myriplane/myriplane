// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package plugin

import (
	"fmt"

	loglib "github.com/myriplane/log"
	"gopkg.in/yaml.v3"
)

// myriplane plugins use https://github.com/hashicorp/go-plugin along with some well defined
// behaviors to ensure compatibility and security.
//
//

var log *loglib.TaggedLogger

func init() {
	log = loglib.GetTaggedLogger("PLUGIN", "Plugin coordinator")
}

type Coordinator struct {
	config  *GlobalPluginConfig
	manager *PluginManager
}

// Coordinator is a singleton
//

var coordinator *Coordinator

func InitCoordinator(config *GlobalPluginConfig) {
	if config == nil {
		config = &GlobalPluginConfig{}
	}

	// Create the plugin manager
	manager, err := NewPluginManager(config)
	if err != nil {
		log.Errorf("Failed to create plugin manager: %v", err)
		// Create coordinator without manager - plugins won't load
		coordinator = &Coordinator{
			config:  config,
			manager: nil,
		}
		return
	}

	coordinator = &Coordinator{
		config:  config,
		manager: manager,
	}
}

func GetCoordinator() *Coordinator {
	if coordinator == nil {
		InitCoordinator(nil)
	}
	return coordinator
}

func (c *Coordinator) GetConfig() *GlobalPluginConfig {
	return c.config
}

func (c *Coordinator) LoadPlugins() error {
	if c.manager == nil {
		log.Warnf("Plugin manager not initialized, cannot load plugins")
		return fmt.Errorf("plugin manager not initialized")
	}

	if c.config == nil || c.config.Configs == nil || len(c.config.Configs) == 0 {
		log.Infof("No plugins configured")
		return nil
	}

	log.Infof("Loading %d plugin configuration(s)...", len(c.config.Configs))

	// Track successes and failures
	successCount := 0
	failCount := 0
	var loadErrors []error

	// Walk through all plugin instances and load them
	err := c.config.WalkPluginInstances(func(instance PluginInstance, node *yaml.Node) error {
		log.Debugf("Loading plugin: %s (type: %s, instance: %s)",
			instance.ConfigKey, instance.PluginType, instance.InstanceID)

		// Attempt to load the plugin
		if err := c.manager.LoadPlugin(instance.ConfigKey); err != nil {
			// Log error but continue loading other plugins (warn and continue pattern)
			log.Errorf("Failed to load plugin '%s': %v", instance.ConfigKey, err)
			failCount++
			loadErrors = append(loadErrors, fmt.Errorf("plugin '%s': %w", instance.ConfigKey, err))
			return nil // Return nil to continue walking other plugins
		}

		successCount++
		return nil
	})

	if err != nil {
		return fmt.Errorf("error walking plugin configurations: %w", err)
	}

	// Log summary
	log.Infof("Plugin loading complete: %d successful, %d failed", successCount, failCount)
	if failCount > 0 {
		log.Warnf("Some plugins failed to load. Errors:")
		for _, e := range loadErrors {
			log.Warnf("  - %v", e)
		}
	}

	return nil
}

// GetPluginManager returns the plugin manager (for direct access if needed)
func (c *Coordinator) GetPluginManager() *PluginManager {
	return c.manager
}

// UnloadAllPlugins unloads all loaded plugins
func (c *Coordinator) UnloadAllPlugins() error {
	if c.manager == nil {
		return nil
	}
	return c.manager.UnloadAllPlugins()
}
