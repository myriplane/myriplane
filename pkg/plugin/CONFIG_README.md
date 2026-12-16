# Plugin Configuration System

## Overview

The plugin configuration system allows you to define dynamic, plugin-specific configurations in your Myriplane YAML configuration file. Plugin configurations are validated at runtime but do not need to be known at compile time.

## Configuration Structure

In your main Myriplane configuration file, plugin configurations are defined under the `plugins` section:

```yaml
# Main configuration file
plugins:
  path: "{{this}}/plugins"
  configs:
    exampleplugin:
      example_field: "This is a test"
      timeout: 30
      enabled: true
    anotherplugin:
      host: "localhost"
      port: 8080
      database:
        connection_string: "postgresql://localhost/mydb"
        max_connections: 100
```

### Structure Elements

- **`path`**: The directory where plugin binaries are stored. Supports template substitution like `{{this}}`.
- **`configs`**: A map where each key is a plugin name and the value is the plugin-specific configuration in YAML format.

## Key Features

### 1. Dynamic Configuration

Plugin configurations are stored as raw YAML nodes (`yaml.Node`), allowing each plugin to define its own configuration schema without requiring compile-time knowledge.

### 2. YAML Validation

The system validates that all plugin configurations are legitimate YAML before processing:

```go
if err := globalPluginConfig.ValidateConfigs(); err != nil {
    return fmt.Errorf("invalid plugin configuration: %w", err)
}
```

### 3. Type-Safe Decoding

You can decode plugin configurations into strongly-typed structs:

```go
type MyPluginConfig struct {
    ExampleField string `yaml:"example_field"`
    Timeout      int    `yaml:"timeout"`
    Enabled      bool   `yaml:"enabled"`
}

var config MyPluginConfig
err := globalPluginConfig.GetPluginConfig("exampleplugin", &config)
```

### 4. Generic Map Access

For dynamic inspection or when you don't know the structure:

```go
configMap, err := globalPluginConfig.GetPluginConfigAsMap("exampleplugin")
if err != nil {
    return err
}

// Access values dynamically
if timeout, ok := configMap["timeout"].(int); ok {
    fmt.Printf("Timeout: %d\n", timeout)
}
```

### 5. Iteration

Walk through all plugin configurations:

```go
err := globalPluginConfig.WalkPluginConfigs(func(pluginName string, configNode *yaml.Node) error {
    fmt.Printf("Processing plugin: %s\n", pluginName)
    
    // Process each plugin config
    config, err := globalPluginConfig.GetPluginConfigAsMap(pluginName)
    if err != nil {
        return err
    }
    
    // Your processing logic here
    return nil
})
```

## API Reference

### `GlobalPluginConfig` Struct

```go
type GlobalPluginConfig struct {
    Path    string                   `yaml:"path"`
    Configs map[string]*yaml.Node    `yaml:"configs"`
}
```

### Methods

#### `ValidateConfigs() error`

Validates that all plugin configurations are legitimate YAML and properly structured.

**Returns**: Error if any configuration is invalid, nil otherwise.

**Example**:
```go
if err := config.ValidateConfigs(); err != nil {
    log.Fatalf("Invalid plugin configs: %v", err)
}
```

---

#### `GetPluginNames() []string`

Returns a list of all configured plugin names.

**Returns**: Slice of plugin name strings.

**Example**:
```go
names := config.GetPluginNames()
for _, name := range names {
    fmt.Printf("Found plugin: %s\n", name)
}
```

---

#### `GetPluginConfig(pluginName string, target interface{}) error`

Decodes a plugin's configuration into a provided target struct.

**Parameters**:
- `pluginName`: Name of the plugin
- `target`: Pointer to struct to decode into

**Returns**: Error if plugin not found or decoding fails.

**Example**:
```go
type DatabasePluginConfig struct {
    Host string `yaml:"host"`
    Port int    `yaml:"port"`
}

var dbConfig DatabasePluginConfig
err := config.GetPluginConfig("dbplugin", &dbConfig)
```

---

#### `GetPluginConfigAsMap(pluginName string) (map[string]interface{}, error)`

Retrieves a plugin's configuration as a generic map.

**Parameters**:
- `pluginName`: Name of the plugin

**Returns**: Map of configuration key-value pairs and error if plugin not found.

**Example**:
```go
configMap, err := config.GetPluginConfigAsMap("exampleplugin")
if err != nil {
    return err
}
fmt.Printf("Config: %+v\n", configMap)
```

---

#### `WalkPluginConfigs(fn func(pluginName string, configNode *yaml.Node) error) error`

Iterates through all plugin configurations, calling the provided function for each.

**Parameters**:
- `fn`: Function to call for each plugin. Receives plugin name and config node.

**Returns**: Error if any iteration fails.

**Example**:
```go
err := config.WalkPluginConfigs(func(name string, node *yaml.Node) error {
    log.Printf("Processing: %s", name)
    return nil
})
```

---

#### `GetPluginConfigAsYAML(pluginName string) ([]byte, error)`

Returns the raw YAML bytes for a plugin's configuration.

**Parameters**:
- `pluginName`: Name of the plugin

**Returns**: YAML bytes and error if plugin not found.

**Example**:
```go
yamlBytes, err := config.GetPluginConfigAsYAML("exampleplugin")
if err != nil {
    return err
}
fmt.Printf("YAML:\n%s\n", string(yamlBytes))
```

---

#### `HasPlugin(pluginName string) bool`

Checks if a plugin configuration exists.

**Parameters**:
- `pluginName`: Name of the plugin

**Returns**: True if plugin config exists, false otherwise.

**Example**:
```go
if config.HasPlugin("exampleplugin") {
    // Load and configure the plugin
}
```

## Usage Examples

### Example 1: Basic Plugin Loading

```go
func LoadPlugins(globalConfig *plugin.GlobalPluginConfig) error {
    // Validate all configs first
    if err := globalConfig.ValidateConfigs(); err != nil {
        return fmt.Errorf("config validation failed: %w", err)
    }
    
    // Process each plugin
    return globalConfig.WalkPluginConfigs(func(pluginName string, _ *yaml.Node) error {
        log.Printf("Loading plugin: %s", pluginName)
        
        // Get config as map for inspection
        config, err := globalConfig.GetPluginConfigAsMap(pluginName)
        if err != nil {
            return err
        }
        
        // Load and initialize plugin with config
        return loadPluginBinary(pluginName, config)
    })
}
```

### Example 2: Type-Safe Plugin Configuration

```go
type CachePluginConfig struct {
    Host    string `yaml:"host"`
    Port    int    `yaml:"port"`
    TTL     int    `yaml:"ttl"`
    Enabled bool   `yaml:"enabled"`
}

func ConfigureCachePlugin(globalConfig *plugin.GlobalPluginConfig) error {
    if !globalConfig.HasPlugin("cacheplugin") {
        return fmt.Errorf("cache plugin not configured")
    }
    
    var config CachePluginConfig
    if err := globalConfig.GetPluginConfig("cacheplugin", &config); err != nil {
        return err
    }
    
    if !config.Enabled {
        log.Println("Cache plugin is disabled")
        return nil
    }
    
    // Use the strongly-typed config
    return startCachePlugin(config.Host, config.Port, config.TTL)
}
```

### Example 3: Passing Config to Plugin Process

```go
func StartPluginWithConfig(globalConfig *plugin.GlobalPluginConfig, pluginName string) error {
    // Get raw YAML to pass to plugin process
    configYAML, err := globalConfig.GetPluginConfigAsYAML(pluginName)
    if err != nil {
        return err
    }
    
    // Start plugin binary and pass config
    pluginPath := filepath.Join(globalConfig.Path, plugin.PLUGIN_EXEC_PATH, pluginName, pluginName)
    
    // Pass config via stdin, file, or RPC
    return executePlugin(pluginPath, configYAML)
}
```

### Example 4: Complex Nested Configuration

```go
type DatabasePluginConfig struct {
    Primary struct {
        Host string `yaml:"host"`
        Port int    `yaml:"port"`
    } `yaml:"primary"`
    
    Replicas []struct {
        Host string `yaml:"host"`
        Port int    `yaml:"port"`
    } `yaml:"replicas"`
    
    Credentials struct {
        Username string `yaml:"username"`
        Password string `yaml:"password"`
    } `yaml:"credentials"`
}

func LoadDatabasePlugin(globalConfig *plugin.GlobalPluginConfig) error {
    var config DatabasePluginConfig
    if err := globalConfig.GetPluginConfig("dbplugin", &config); err != nil {
        return err
    }
    
    // Access nested configuration
    primaryAddr := fmt.Sprintf("%s:%d", config.Primary.Host, config.Primary.Port)
    
    // Work with arrays
    for _, replica := range config.Replicas {
        replicaAddr := fmt.Sprintf("%s:%d", replica.Host, replica.Port)
        log.Printf("Replica: %s", replicaAddr)
    }
    
    return nil
}
```

## Best Practices

1. **Always Validate**: Call `ValidateConfigs()` after loading the configuration and before processing plugins.

2. **Use Type-Safe Structs**: When you know the structure of a plugin's configuration, define a struct and use `GetPluginConfig()` for type safety.

3. **Handle Missing Plugins**: Use `HasPlugin()` to check for optional plugins before attempting to load their configuration.

4. **Error Handling**: Always check for errors when retrieving plugin configurations. A plugin may be misconfigured or missing.

5. **Document Plugin Schemas**: Each plugin should document its expected configuration schema for users.

## Testing

Run the test suite:

```bash
cd myriplane/pkg/plugin
go test -v
```

Tests cover:
- YAML validation
- Plugin name retrieval
- Type-safe decoding
- Map-based access
- Walking configurations
- Complex nested structures

## Integration with Main Config

In your main Myriplane configuration processing code:

```go
import "github.com/yourusername/myriplane/pkg/plugin"

func ProcessMyriplaneConfig(configPath string) error {
    // Load main config
    cfg, err := config.ReadConfig(configPath)
    if err != nil {
        return err
    }
    
    // Validate plugin configs
    if cfg.Plugins != nil {
        if err := cfg.Plugins.ValidateConfigs(); err != nil {
            return fmt.Errorf("plugin config validation failed: %w", err)
        }
        
        // Load plugins
        if err := LoadAllPlugins(cfg.Plugins); err != nil {
            return fmt.Errorf("failed to load plugins: %w", err)
        }
    }
    
    return nil
}
```

## Plugin Directory Structure

```
plugins/
├── enabled/          # Configs for enabled plugins (generated)
├── disabled/         # Configs for disabled plugins (generated)
└── exec/            # Plugin executables
    ├── exampleplugin/
    │   └── exampleplugin
    └── anotherplugin/
        └── anotherplugin
```

The `Path` field in the configuration determines the base directory for this structure.