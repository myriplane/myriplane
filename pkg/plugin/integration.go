// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package plugin

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/go-plugin"
	"github.com/myriplane/pkg/plugin/exampleplugin/proto"
	"github.com/myriplane/pkg/plugin/exampleplugin/shared"
	"gopkg.in/yaml.v3"
)

// PluginManager handles loading and managing plugins based on configuration
type PluginManager struct {
	config  *GlobalPluginConfig
	plugins map[string]*LoadedPlugin // Key is the full config key (e.g., "exampleplugin_2")
	mu      sync.RWMutex
}

// PluginHealth represents the health status of a plugin
type PluginHealth struct {
	Ready            bool
	MissedHeartbeats int
	LastPongTime     time.Time
	Dead             bool
}

// LoadedPlugin represents a loaded plugin instance
type LoadedPlugin struct {
	Instance     PluginInstance // The parsed plugin instance info
	Config       map[string]interface{}
	BinaryPath   string
	Client       *plugin.Client        // The go-plugin client managing the subprocess
	RpcClient    plugin.ClientProtocol // The RPC client for communication
	CounterImpl  shared.Counter        // The dispensed plugin interface
	StreamClient *shared.StreamClient  // The bidirectional stream client
	Health       PluginHealth
	healthMu     sync.RWMutex
	cancelStream context.CancelFunc
}

// NewPluginManager creates a new plugin manager from configuration
func NewPluginManager(config *GlobalPluginConfig) (*PluginManager, error) {
	if config == nil {
		return nil, fmt.Errorf("plugin config cannot be nil")
	}

	// Validate all configs before proceeding
	if err := config.ValidateConfigs(); err != nil {
		return nil, fmt.Errorf("plugin configuration validation failed: %w", err)
	}

	return &PluginManager{
		config:  config,
		plugins: make(map[string]*LoadedPlugin),
	}, nil
}

// LoadAllPlugins discovers and loads all configured plugins
func (pm *PluginManager) LoadAllPlugins() error {
	pluginNames := pm.config.GetPluginNames()

	if len(pluginNames) == 0 {
		log.Infof("No plugins configured")
		return nil
	}

	log.Infof("Loading %d plugin(s)...", len(pluginNames))

	// Walk through each plugin config
	return pm.config.WalkPluginInstances(func(instance PluginInstance, _ *yaml.Node) error {
		log.Debugf("Loading plugin: %s (type: %s, instance: %s)", instance.ConfigKey, instance.PluginType, instance.InstanceID)

		if err := pm.LoadPlugin(instance.ConfigKey); err != nil {
			log.Errorf("failed to load plugin '%s': %w", instance.ConfigKey, err)
			return fmt.Errorf("failed to load plugin '%s': %w", instance.ConfigKey, err)
		}

		return nil
	})
}

// LoadPlugin loads a specific plugin by config key
func (pm *PluginManager) LoadPlugin(pluginConfigKey string) error {
	if !pm.config.HasPlugin(pluginConfigKey) {
		return fmt.Errorf("plugin '%s' not found in configuration", pluginConfigKey)
	}

	// Parse the plugin instance information
	instance := ParsePluginInstance(pluginConfigKey)

	// Get plugin config as map for flexible handling
	configMap, err := pm.config.GetPluginConfigAsMap(pluginConfigKey)
	if err != nil {
		return err
	}

	// Determine plugin binary path
	// First check if path is specified in config
	binaryPath := ""
	if pathFromConfig, ok := configMap["path"].(string); ok && pathFromConfig != "" {
		binaryPath = pathFromConfig
	} else {
		// Default path: PLUGIN_PATH/exec/{pluginType}/{pluginType}
		// Note: Use pluginType, not the full config key (multiple instances share same binary)
		binaryPath = filepath.Join(
			pm.config.Path,
			PLUGIN_EXEC_PATH,
			instance.PluginType,
			instance.PluginType,
		)
	}

	// Check if binary exists
	if _, err := os.Stat(binaryPath); os.IsNotExist(err) {
		return fmt.Errorf("plugin binary not found at %s", binaryPath)
	}

	// Extract config arguments for the plugin
	// The exampleplugin expects: <data_dir> <example_field>
	args := make([]string, 0)

	// Add data_dir if present
	if dataDir, ok := configMap["data_dir"].(string); ok {
		args = append(args, dataDir)
	} else {
		log.Warnf("Plugin %s missing 'data_dir' config, using empty string", pluginConfigKey)
		args = append(args, "")
	}

	// Add example_field if present
	if exampleField, ok := configMap["example_field"].(string); ok {
		args = append(args, exampleField)
	} else {
		log.Warnf("Plugin %s missing 'example_field' config, using empty string", pluginConfigKey)
		args = append(args, "")
	}

	log.Debugf("Starting plugin %s with binary: %s, args: %v", pluginConfigKey, binaryPath, args)

	// Create the plugin client
	client := plugin.NewClient(&plugin.ClientConfig{
		HandshakeConfig:  shared.Handshake,
		Plugins:          shared.PluginMap,
		Cmd:              exec.Command(binaryPath, args...),
		AllowedProtocols: []plugin.Protocol{plugin.ProtocolGRPC},
	})

	// Connect to the plugin
	rpcClient, err := client.Client()
	if err != nil {
		client.Kill()
		return fmt.Errorf("failed to connect to plugin %s: %w", pluginConfigKey, err)
	}

	// Dispense the "counter" plugin
	raw, err := rpcClient.Dispense("counter")
	if err != nil {
		client.Kill()
		return fmt.Errorf("failed to dispense plugin %s: %w", pluginConfigKey, err)
	}

	// Cast to Counter interface
	counter, ok := raw.(shared.Counter)
	if !ok {
		client.Kill()
		return fmt.Errorf("dispensed plugin %s is not of type Counter", pluginConfigKey)
	}

	// Create loaded plugin entry with all components
	loadedPlugin := &LoadedPlugin{
		Instance:    instance,
		Config:      configMap,
		BinaryPath:  binaryPath,
		Client:      client,
		RpcClient:   rpcClient,
		CounterImpl: counter,
		Health: PluginHealth{
			Ready:            false,
			MissedHeartbeats: 0,
			Dead:             false,
		},
	}

	pm.mu.Lock()
	pm.plugins[pluginConfigKey] = loadedPlugin
	pm.mu.Unlock()

	log.Infof("Successfully loaded plugin: %s (type: %s) at %s", pluginConfigKey, instance.PluginType, binaryPath)

	// Start the bidirectional stream for health checks and notifications
	if counterWithStream, ok := raw.(shared.CounterWithStream); ok {
		go pm.startPluginStream(pluginConfigKey, loadedPlugin, counterWithStream)
	} else {
		log.Warnf("Plugin %s does not support streaming", pluginConfigKey)
	}

	return nil
}

// PluginStreamHandler handles stream events from a plugin
type PluginStreamHandler struct {
	pm           *PluginManager
	pluginKey    string
	loadedPlugin *LoadedPlugin
}

func (h *PluginStreamHandler) HandleReady(ready *proto.Ready) {
	h.loadedPlugin.healthMu.Lock()
	h.loadedPlugin.Health.Ready = true
	h.loadedPlugin.healthMu.Unlock()
	log.Infof("Plugin %s is ready: %s v%s", h.pluginKey, ready.PluginName, ready.Version)
}

func (h *PluginStreamHandler) HandlePong(pong *proto.Pong) {
	h.loadedPlugin.healthMu.Lock()
	h.loadedPlugin.Health.MissedHeartbeats = 0
	h.loadedPlugin.Health.LastPongTime = time.Now()
	h.loadedPlugin.healthMu.Unlock()
	log.Debugf("Plugin %s pong received: %s", h.pluginKey, pong.Id)
}

func (h *PluginStreamHandler) HandleNotification(notification *proto.Notification) {
	log.Infof("Plugin %s notification: [%s] %s", h.pluginKey, notification.Key, notification.Message)
}

// startPluginStream starts the bidirectional stream and health check loop
func (pm *PluginManager) startPluginStream(pluginKey string, loadedPlugin *LoadedPlugin, counter shared.CounterWithStream) {
	ctx, cancel := context.WithCancel(context.Background())
	loadedPlugin.cancelStream = cancel

	handler := &PluginStreamHandler{
		pm:           pm,
		pluginKey:    pluginKey,
		loadedPlugin: loadedPlugin,
	}

	streamClient, err := counter.StartStream(ctx, handler)
	if err != nil {
		log.Errorf("Failed to start stream for plugin %s: %v", pluginKey, err)
		return
	}

	loadedPlugin.StreamClient = streamClient
	log.Infof("Stream started for plugin %s", pluginKey)

	// Start health check loop
	go pm.healthCheckLoop(pluginKey, loadedPlugin, streamClient)
}

// healthCheckLoop sends periodic pings and checks for missed heartbeats
func (pm *PluginManager) healthCheckLoop(pluginKey string, loadedPlugin *LoadedPlugin, streamClient *shared.StreamClient) {
	interval := pm.config.GetHeartbeatInterval()
	maxMissed := pm.config.GetMaxMissedHeartbeats()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for range ticker.C {
		// Check if plugin is already dead
		loadedPlugin.healthMu.RLock()
		dead := loadedPlugin.Health.Dead
		loadedPlugin.healthMu.RUnlock()
		if dead {
			return
		}

		// Send ping with random ID
		pingID := uuid.New().String()
		pongCh, err := streamClient.SendPing(pingID)
		if err != nil {
			log.Errorf("Failed to send ping to plugin %s: %v", pluginKey, err)
			pm.incrementMissedHeartbeats(pluginKey, loadedPlugin, maxMissed)
			continue
		}

		// Wait for pong with timeout
		select {
		case <-pongCh:
			// Pong received, health is updated in HandlePong
			log.Debugf("Plugin %s health check passed", pluginKey)
		case <-time.After(interval / 2):
			// Timeout waiting for pong
			log.Warnf("Plugin %s missed heartbeat (no pong for ping %s)", pluginKey, pingID)
			pm.incrementMissedHeartbeats(pluginKey, loadedPlugin, maxMissed)
		}
	}
}

// incrementMissedHeartbeats increments the missed heartbeat count and marks plugin as dead if threshold is reached
func (pm *PluginManager) incrementMissedHeartbeats(pluginKey string, loadedPlugin *LoadedPlugin, maxMissed int) {
	loadedPlugin.healthMu.Lock()
	defer loadedPlugin.healthMu.Unlock()

	loadedPlugin.Health.MissedHeartbeats++
	if loadedPlugin.Health.MissedHeartbeats >= maxMissed {
		loadedPlugin.Health.Dead = true
		log.Errorf("Plugin %s is dead after %d missed heartbeats", pluginKey, maxMissed)
		// Optionally: trigger plugin restart or cleanup here
	}
}

// GetPlugin retrieves a loaded plugin by config key
func (pm *PluginManager) GetPlugin(pluginConfigKey string) (*LoadedPlugin, error) {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	plugin, exists := pm.plugins[pluginConfigKey]
	if !exists {
		return nil, fmt.Errorf("plugin '%s' is not loaded", pluginConfigKey)
	}
	return plugin, nil
}

// GetPluginsByType retrieves all loaded plugins of a specific type
func (pm *PluginManager) GetPluginsByType(pluginType string) []*LoadedPlugin {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	plugins := make([]*LoadedPlugin, 0)
	for _, plugin := range pm.plugins {
		if plugin.Instance.PluginType == pluginType {
			plugins = append(plugins, plugin)
		}
	}
	return plugins
}

// GetLoadedPluginTypes returns a list of unique plugin types that are currently loaded
func (pm *PluginManager) GetLoadedPluginTypes() []string {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	typeMap := make(map[string]bool)
	for _, plugin := range pm.plugins {
		typeMap[plugin.Instance.PluginType] = true
	}

	types := make([]string, 0, len(typeMap))
	for pluginType := range typeMap {
		types = append(types, pluginType)
	}
	return types
}

// GetPluginTypeCount returns the number of loaded instances for a given plugin type
func (pm *PluginManager) GetPluginTypeCount(pluginType string) int {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	count := 0
	for _, plugin := range pm.plugins {
		if plugin.Instance.PluginType == pluginType {
			count++
		}
	}
	return count
}

// UnloadPlugin unloads a specific plugin by config key
func (pm *PluginManager) UnloadPlugin(pluginConfigKey string) error {
	pm.mu.Lock()
	loadedPlugin, exists := pm.plugins[pluginConfigKey]
	if !exists {
		pm.mu.Unlock()
		return fmt.Errorf("plugin '%s' is not loaded", pluginConfigKey)
	}
	delete(pm.plugins, pluginConfigKey)
	pm.mu.Unlock()

	log.Debugf("Unloading plugin: %s", pluginConfigKey)

	// Cancel stream context
	if loadedPlugin.cancelStream != nil {
		loadedPlugin.cancelStream()
	}

	// Stop stream client
	if loadedPlugin.StreamClient != nil {
		loadedPlugin.StreamClient.Stop()
	}

	// Kill the plugin process and cleanup resources
	if loadedPlugin.Client != nil {
		log.Debugf("Killing plugin process for: %s", pluginConfigKey)
		loadedPlugin.Client.Kill()
	}

	log.Infof("Successfully unloaded plugin: %s", pluginConfigKey)
	return nil
}

// UnloadPluginType unloads all instances of a specific plugin type
func (pm *PluginManager) UnloadPluginType(pluginType string) error {
	pm.mu.RLock()
	var configKeys []string
	for configKey, plugin := range pm.plugins {
		if plugin.Instance.PluginType == pluginType {
			configKeys = append(configKeys, configKey)
		}
	}
	pm.mu.RUnlock()

	var errors []error
	for _, configKey := range configKeys {
		if err := pm.UnloadPlugin(configKey); err != nil {
			errors = append(errors, err)
		}
	}

	if len(errors) > 0 {
		return fmt.Errorf("failed to unload some instances of plugin type '%s': %v", pluginType, errors)
	}

	return nil
}

// UnloadAllPlugins unloads all loaded plugins
func (pm *PluginManager) UnloadAllPlugins() error {
	pm.mu.RLock()
	pluginNames := make([]string, 0, len(pm.plugins))
	for name := range pm.plugins {
		pluginNames = append(pluginNames, name)
	}
	pm.mu.RUnlock()

	var errors []error
	for _, pluginName := range pluginNames {
		if err := pm.UnloadPlugin(pluginName); err != nil {
			errors = append(errors, err)
		}
	}

	if len(errors) > 0 {
		return fmt.Errorf("failed to unload some plugins: %v", errors)
	}

	return nil
}

// ReloadPlugin reloads a specific plugin by config key (unload then load)
func (pm *PluginManager) ReloadPlugin(pluginConfigKey string) error {
	log.Infof("Reloading plugin: %s", pluginConfigKey)

	if pm.IsPluginLoaded(pluginConfigKey) {
		if err := pm.UnloadPlugin(pluginConfigKey); err != nil {
			return fmt.Errorf("failed to unload plugin during reload: %w", err)
		}
	}

	return pm.LoadPlugin(pluginConfigKey)
}

// ReloadPluginType reloads all instances of a specific plugin type
func (pm *PluginManager) ReloadPluginType(pluginType string) error {
	log.Infof("Reloading all instances of plugin type: %s", pluginType)

	// Get all config keys for this type before unloading
	pm.mu.RLock()
	configKeys := make([]string, 0)
	for configKey, plugin := range pm.plugins {
		if plugin.Instance.PluginType == pluginType {
			configKeys = append(configKeys, configKey)
		}
	}
	pm.mu.RUnlock()

	// Unload all instances
	if err := pm.UnloadPluginType(pluginType); err != nil {
		return err
	}

	// Reload all instances
	var errors []error
	for _, configKey := range configKeys {
		if err := pm.LoadPlugin(configKey); err != nil {
			errors = append(errors, err)
		}
	}

	if len(errors) > 0 {
		return fmt.Errorf("failed to reload some instances: %v", errors)
	}

	return nil
}

// GetLoadedPluginNames returns names of all currently loaded plugins
func (pm *PluginManager) GetLoadedPluginNames() []string {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	names := make([]string, 0, len(pm.plugins))
	for name := range pm.plugins {
		names = append(names, name)
	}
	return names
}

// IsPluginLoaded checks if a plugin is currently loaded by config key
func (pm *PluginManager) IsPluginLoaded(pluginConfigKey string) bool {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	_, exists := pm.plugins[pluginConfigKey]
	return exists
}

// IsPluginTypeLoaded checks if any instance of a plugin type is loaded
func (pm *PluginManager) IsPluginTypeLoaded(pluginType string) bool {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	for _, plugin := range pm.plugins {
		if plugin.Instance.PluginType == pluginType {
			return true
		}
	}
	return false
}

// IsPluginHealthy checks if a plugin is healthy (ready and not dead)
func (pm *PluginManager) IsPluginHealthy(pluginConfigKey string) bool {
	pm.mu.RLock()
	plugin, exists := pm.plugins[pluginConfigKey]
	pm.mu.RUnlock()

	if !exists {
		return false
	}

	plugin.healthMu.RLock()
	defer plugin.healthMu.RUnlock()

	return plugin.Health.Ready && !plugin.Health.Dead
}

// GetPluginHealth returns the health status of a plugin
func (pm *PluginManager) GetPluginHealth(pluginConfigKey string) (*PluginHealth, error) {
	pm.mu.RLock()
	plugin, exists := pm.plugins[pluginConfigKey]
	pm.mu.RUnlock()

	if !exists {
		return nil, fmt.Errorf("plugin '%s' is not loaded", pluginConfigKey)
	}

	plugin.healthMu.RLock()
	defer plugin.healthMu.RUnlock()

	// Return a copy
	return &PluginHealth{
		Ready:            plugin.Health.Ready,
		MissedHeartbeats: plugin.Health.MissedHeartbeats,
		LastPongTime:     plugin.Health.LastPongTime,
		Dead:             plugin.Health.Dead,
	}, nil
}

// GetPluginConfig returns the configuration for a loaded plugin by config key
func (pm *PluginManager) GetPluginConfig(pluginConfigKey string) (map[string]interface{}, error) {
	plugin, err := pm.GetPlugin(pluginConfigKey)
	if err != nil {
		return nil, err
	}
	return plugin.Config, nil
}

// ValidatePluginExists checks if a plugin binary exists at the expected path
func (pm *PluginManager) ValidatePluginExists(pluginConfigKey string) error {
	if !pm.config.HasPlugin(pluginConfigKey) {
		return fmt.Errorf("plugin '%s' not found in configuration", pluginConfigKey)
	}

	instance := ParsePluginInstance(pluginConfigKey)

	// Get config to check for custom path
	configMap, err := pm.config.GetPluginConfigAsMap(pluginConfigKey)
	if err != nil {
		return err
	}

	binaryPath := ""
	if pathFromConfig, ok := configMap["path"].(string); ok && pathFromConfig != "" {
		binaryPath = pathFromConfig
	} else {
		// Use plugin type, not config key, for binary path
		binaryPath = filepath.Join(
			pm.config.Path,
			PLUGIN_EXEC_PATH,
			instance.PluginType,
			instance.PluginType,
		)
	}

	log.Debugf("Plugin '%s' (type: %s) should be at: %s", pluginConfigKey, instance.PluginType, binaryPath)

	return nil
}

// InitializePluginsFromConfig initializes and loads all plugins from config
func InitializePluginsFromConfig(globalPluginConfig *GlobalPluginConfig) (*PluginManager, error) {
	if globalPluginConfig == nil {
		log.Warnf("No plugin configuration provided, skipping plugin initialization")
		return nil, nil
	}

	// Create plugin manager
	manager, err := NewPluginManager(globalPluginConfig)
	if err != nil {
		return nil, fmt.Errorf("failed to create plugin manager: %w", err)
	}

	// Load all configured plugins
	if err := manager.LoadAllPlugins(); err != nil {
		return nil, fmt.Errorf("failed to load plugins: %w", err)
	}

	log.Infof("Successfully initialized %d plugin(s)", len(manager.GetLoadedPluginNames()))

	return manager, nil
}

// LoadTypedPlugin loads a plugin with a known configuration schema
func LoadTypedPlugin[T any](pm *PluginManager, pluginName string) (*T, error) {
	var config T

	if err := pm.config.GetPluginConfig(pluginName, &config); err != nil {
		return nil, fmt.Errorf("failed to get typed config for plugin '%s': %w", pluginName, err)
	}

	return &config, nil
}
