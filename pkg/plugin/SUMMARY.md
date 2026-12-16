# Plugin Configuration Solution Summary

## Problem Statement

The Myriplane configuration system needed to support dynamic plugin configurations where:
1. Plugin config structure is **not known at compile time**
2. Each plugin under `configs` can have arbitrary YAML structure
3. The YAML must be validated for correctness
4. The system must be able to iterate through all plugin configs
5. Individual plugin configs must be accessible for processing

## Solution Overview

We implemented a flexible plugin configuration system using Go's `yaml.v3` package and the `yaml.Node` type, which preserves the raw YAML structure while allowing validation and type-safe access.

## Key Components

### 1. **GlobalPluginConfig Structure** (`config.go`)

```go
type GlobalPluginConfig struct {
    Path    string                 `yaml:"path"`
    Configs map[string]yaml.Node   `yaml:"configs"`
}
```

- `Path`: Directory containing plugin binaries
- `Configs`: Map of plugin name → raw YAML configuration (as `yaml.Node`)

### 2. **Core Methods**

| Method | Purpose |
|--------|---------|
| `ValidateConfigs()` | Validates all plugin configs are legitimate YAML |
| `GetPluginNames()` | Returns list of configured plugin names |
| `GetPluginConfig(name, target)` | Decodes plugin config into type-safe struct |
| `GetPluginConfigAsMap(name)` | Returns plugin config as `map[string]interface{}` |
| `WalkPluginConfigs(fn)` | Iterates through all plugin configs |
| `GetPluginConfigAsYAML(name)` | Returns raw YAML bytes for a plugin |
| `HasPlugin(name)` | Checks if plugin config exists |

### 3. **Plugin Manager** (`integration.go`)

A higher-level abstraction for managing plugin lifecycle:
- Loading/unloading plugins
- Validating plugin binaries exist
- Managing loaded plugin instances
- Reloading plugins

### 4. **Comprehensive Tests** (`config_test.go`)

Full test coverage including:
- YAML validation
- Plugin name retrieval
- Type-safe decoding
- Map-based access
- Complex nested structures
- Walking configurations

## Example Configuration

```yaml
# myriplane config file
plugins:
  path: "{{this}}/plugins"
  configs:
    exampleplugin:
      example_field: "This is a test"
      timeout: 30
      enabled: true
    
    databaseplugin:
      primary:
        host: "localhost"
        port: 5432
      credentials:
        username: "admin"
        password: "secret"
    
    cacheplugin:
      host: "redis.local"
      port: 6379
      ttl: 3600
```

## Usage Patterns

### Pattern 1: Type-Safe Access

```go
type MyPluginConfig struct {
    ExampleField string `yaml:"example_field"`
    Timeout      int    `yaml:"timeout"`
}

var config MyPluginConfig
err := globalConfig.GetPluginConfig("exampleplugin", &config)
```

### Pattern 2: Dynamic Access

```go
configMap, err := globalConfig.GetPluginConfigAsMap("exampleplugin")
if timeout, ok := configMap["timeout"].(int); ok {
    fmt.Printf("Timeout: %d\n", timeout)
}
```

### Pattern 3: Iteration

```go
err := globalConfig.WalkPluginConfigs(func(name string, node *yaml.Node) error {
    fmt.Printf("Processing plugin: %s\n", name)
    // Process each plugin
    return nil
})
```

### Pattern 4: Full Plugin Lifecycle

```go
// Create manager
manager, err := NewPluginManager(globalPluginConfig)

// Load all plugins
err = manager.LoadAllPlugins()

// Use plugins...

// Cleanup
defer manager.UnloadAllPlugins()
```

## Technical Decisions

### Why `yaml.Node`?

1. **Preserves Structure**: Unlike `interface{}`, `yaml.Node` preserves the exact YAML structure
2. **Validation**: Can validate YAML correctness without knowing the schema
3. **Flexibility**: Can decode into any target type later
4. **No Information Loss**: Preserves comments, anchors, and other YAML features

### Why `map[string]yaml.Node` not `map[string]*yaml.Node`?

After testing, we found that `yaml.Node` (value, not pointer) works better with the YAML unmarshaler. The yaml.v3 package properly initializes the node's Kind and content when unmarshaling into a value.

## File Structure

```
myriplane/pkg/plugin/
├── config.go              # Core GlobalPluginConfig and methods
├── config_test.go         # Comprehensive test suite
├── config_example.go      # Usage examples
├── integration.go         # PluginManager for lifecycle management
├── CONFIG_README.md       # Detailed API documentation
└── SUMMARY.md            # This file
```

## Integration Points

In your main config processing (`config/config.go`):

```go
func ProcessConfig() error {
    cfg := GetConfig()
    
    if cfg.Plugins != nil {
        // Validate plugin configs
        if err := cfg.Plugins.ValidateConfigs(); err != nil {
            return fmt.Errorf("invalid plugin config: %w", err)
        }
        
        // Initialize plugins
        manager, err := plugin.InitializePluginsFromConfig(cfg.Plugins)
        if err != nil {
            return err
        }
        
        // Store manager for later use
        // ...
    }
    
    return nil
}
```

## Testing

Run tests:
```bash
cd myriplane
go test ./pkg/plugin -v
```

All tests pass ✓

## Benefits

1. **Type Safety**: When you know the structure, use structs
2. **Flexibility**: When you don't, use maps or raw YAML
3. **Validation**: All configs validated before use
4. **Easy Iteration**: Walk through all plugins easily
5. **No Compile-Time Coupling**: Plugin schemas don't affect main binary
6. **Extensible**: Easy to add new plugin types without code changes

## Next Steps

1. Implement actual plugin binary loading in `PluginManager.LoadPlugin()`
2. Add plugin communication (gRPC, RPC, etc.)
3. Implement plugin health checks
4. Add plugin config reloading
5. Consider plugin sandboxing/isolation
6. Add metrics and monitoring for plugins

## Questions?

See `CONFIG_README.md` for detailed API documentation and more examples.
See `config_example.go` for additional usage patterns.