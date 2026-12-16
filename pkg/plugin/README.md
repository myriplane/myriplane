# Plugin Configuration System

A flexible, dynamic plugin configuration system for Myriplane that supports runtime validation, type-safe access, and multiple instances of the same plugin type.

## Features

✅ **Dynamic Configuration** - Plugin configs defined in YAML, not compile-time  
✅ **YAML Validation** - Validates all configs are legitimate YAML  
✅ **Type-Safe Access** - Decode configs into structs  
✅ **Dynamic Access** - Access configs as maps when structure is unknown  
✅ **Multi-Instance Support** - Run multiple instances of same plugin type  
✅ **Iteration** - Walk through all configs or filter by type  
✅ **Plugin Manager** - Lifecycle management (load, unload, reload)  
✅ **Fully Tested** - Comprehensive test coverage  

## Quick Start

### 1. Configuration

```yaml
# config.yaml
plugins:
  path: "{{this}}/plugins"
  configs:
    # Single instance
    exampleplugin:
      example_field: "This is a test"
      timeout: 30
    
    # Multiple instances of same type
    dbplugin:
      host: "primary.db.local"
      port: 5432
    
    dbplugin_replica:
      host: "replica.db.local"
      port: 5432
```

### 2. Basic Usage

```go
import "github.com/myriplane/pkg/plugin"

// Load and validate
cfg, _ := config.ReadConfig("config.yaml")
if err := cfg.Plugins.ValidateConfigs(); err != nil {
    log.Fatal(err)
}

// Type-safe access
type MyConfig struct {
    ExampleField string `yaml:"example_field"`
    Timeout      int    `yaml:"timeout"`
}

var config MyConfig
err := cfg.Plugins.GetPluginConfig("exampleplugin", &config)

// Iterate
cfg.Plugins.WalkPluginConfigs(func(name string, node *yaml.Node) error {
    fmt.Printf("Plugin: %s\n", name)
    return nil
})
```

### 3. Plugin Manager

```go
// Create manager
manager, err := plugin.NewPluginManager(cfg.Plugins)
if err != nil {
    log.Fatal(err)
}
defer manager.UnloadAllPlugins()

// Load all plugins
if err := manager.LoadAllPlugins(); err != nil {
    log.Fatal(err)
}

// Get loaded plugins
plugins := manager.GetLoadedPluginNames()
fmt.Printf("Loaded %d plugins\n", len(plugins))
```

## Multi-Instance Support

Run multiple instances of the same plugin type with different configurations.

### Configuration

```yaml
configs:
  # Base instance
  cache:
    host: "cache1.local"
    port: 6379
  
  # Additional instances: {type}_{instance_id}
  cache_2:
    host: "cache2.local"
    port: 6379
  
  cache_backup:
    host: "backup.local"
    port: 6379
```

### Usage

```go
// Get all instances of a type
instances := cfg.Plugins.GetInstancesOfType("cache")
fmt.Printf("Found %d cache instances\n", len(instances))

// Parse instance info
for _, inst := range instances {
    fmt.Printf("Config: %s, Type: %s, ID: %s\n", 
        inst.ConfigKey, inst.PluginType, inst.InstanceID)
}

// Walk specific type
err := cfg.Plugins.WalkPluginType("cache", 
    func(instance plugin.PluginInstance, node *yaml.Node) error {
        var config CacheConfig
        cfg.Plugins.GetPluginConfig(instance.ConfigKey, &config)
        // Process instance...
        return nil
    })

// Manager operations
manager.GetPluginsByType("cache")           // Get all loaded cache instances
manager.GetPluginTypeCount("cache")         // Count loaded instances
manager.UnloadPluginType("cache")           // Unload all cache instances
manager.ReloadPluginType("cache")           // Reload all cache instances
```

## API Overview

### GlobalPluginConfig Methods

**Basic Operations:**
- `ValidateConfigs()` - Validate all configs
- `GetPluginNames()` - List all config keys
- `GetPluginConfig(key, target)` - Decode config into struct
- `GetPluginConfigAsMap(key)` - Get config as map
- `HasPlugin(key)` - Check if config exists
- `WalkPluginConfigs(fn)` - Iterate all configs

**Multi-Instance Operations:**
- `GetPluginTypes()` - List unique plugin types
- `GetPluginInstances()` - Get all instances with parsed info
- `GetInstancesOfType(type)` - Get instances of specific type
- `GetPluginTypeCount(type)` - Count instances of type
- `HasPluginType(type)` - Check if type exists
- `WalkPluginInstances(fn)` - Iterate with instance info
- `WalkPluginType(type, fn)` - Iterate specific type only

### PluginManager Methods

**Lifecycle:**
- `LoadAllPlugins()` - Load all configured plugins
- `LoadPlugin(key)` - Load specific plugin
- `UnloadPlugin(key)` - Unload specific plugin
- `UnloadAllPlugins()` - Unload all plugins
- `ReloadPlugin(key)` - Reload specific plugin

**Multi-Instance:**
- `GetPluginsByType(type)` - Get all loaded plugins of type
- `GetLoadedPluginTypes()` - List loaded plugin types
- `GetPluginTypeCount(type)` - Count loaded instances of type
- `IsPluginTypeLoaded(type)` - Check if type is loaded
- `UnloadPluginType(type)` - Unload all instances of type
- `ReloadPluginType(type)` - Reload all instances of type

**Query:**
- `GetLoadedPluginNames()` - List loaded plugin keys
- `IsPluginLoaded(key)` - Check if plugin is loaded
- `GetPlugin(key)` - Get loaded plugin info
- `GetPluginConfig(key)` - Get config for loaded plugin

## Real-World Examples

### Multiple Databases

```yaml
configs:
  db_primary:
    host: "primary.db.local"
    max_connections: 100
    read_only: false
  
  db_replica1:
    host: "replica1.db.local"
    max_connections: 50
    read_only: true
  
  db_replica2:
    host: "replica2.db.local"
    max_connections: 50
    read_only: true
```

```go
err := cfg.Plugins.WalkPluginType("db", 
    func(instance plugin.PluginInstance, _ *yaml.Node) error {
        var dbConfig DatabaseConfig
        cfg.Plugins.GetPluginConfig(instance.ConfigKey, &dbConfig)
        
        if instance.IsBaseInstance() || strings.Contains(instance.InstanceID, "primary") {
            // Setup primary database
        } else {
            // Setup replica database
        }
        return nil
    })
```

### Environment-Specific

```yaml
configs:
  app_dev:
    environment: "development"
    debug: true
  
  app_staging:
    environment: "staging"
    debug: true
  
  app_prod:
    environment: "production"
    debug: false
```

### Conditional Loading

```yaml
configs:
  feature_auth:
    enabled: true
  
  feature_analytics:
    enabled: true
  
  feature_debug:
    enabled: false
```

```go
err := cfg.Plugins.WalkPluginType("feature", 
    func(instance plugin.PluginInstance, _ *yaml.Node) error {
        var config FeatureConfig
        cfg.Plugins.GetPluginConfig(instance.ConfigKey, &config)
        
        if config.Enabled {
            return manager.LoadPlugin(instance.ConfigKey)
        }
        return nil
    })
```

## Documentation

- **[GETTING_STARTED_MULTI.md](GETTING_STARTED_MULTI.md)** - Quick start for multi-instance plugins
- **[MULTI_INSTANCE.md](MULTI_INSTANCE.md)** - Comprehensive multi-instance guide
- **[MULTI_INSTANCE_SUMMARY.md](MULTI_INSTANCE_SUMMARY.md)** - Implementation summary
- **[CONFIG_README.md](CONFIG_README.md)** - Detailed API documentation
- **[QUICK_REFERENCE.md](QUICK_REFERENCE.md)** - Quick reference card
- **[SUMMARY.md](SUMMARY.md)** - Design overview and decisions

## Testing

```bash
# Run all tests
go test ./pkg/plugin -v

# Run specific test suites
go test ./pkg/plugin -v -run TestMultiInstance
go test ./pkg/plugin -v -run TestPluginManager
go test ./pkg/plugin -v -run TestRealWorld
```

## Key Concepts

### Plugin Instance Naming

Format: `{plugin_type}_{instance_id}`

- **plugin_type**: Base name (e.g., `cache`, `db`, `monitor`)
- **instance_id**: Unique identifier (e.g., `2`, `replica`, `backup`)
- **separator**: Last underscore `_`

Examples:
- `cache` - Base instance (no suffix)
- `cache_2` - Numbered instance
- `cache_backup` - Named instance
- `db_plugin_primary` - Plugin type with underscore

### Binary Location

All instances of the same type share one binary:

```
{plugin_path}/exec/{plugin_type}/{plugin_type}
```

Example: `cache`, `cache_2`, `cache_backup` all use:
- `/opt/plugins/exec/cache/cache`

### Backward Compatibility

✅ **Fully backward compatible** - Existing single-instance configs work unchanged.

## Best Practices

1. **Use descriptive instance IDs**: `db_primary` not `db_1`
2. **Validate before loading**: Always call `ValidateConfigs()`
3. **Type-safe when possible**: Use structs for known structures
4. **Handle base instance**: Check `IsBaseInstance()` when needed
5. **Pass instance info**: Plugins should know their instance ID
6. **Separate resources**: Each instance needs unique ports, files, etc.

## Architecture

```
GlobalPluginConfig
├── Path: string                    # Plugin binary directory
└── Configs: map[string]yaml.Node   # Dynamic plugin configs

PluginInstance
├── ConfigKey: string               # Full key (e.g., "cache_2")
├── PluginType: string              # Type (e.g., "cache")
└── InstanceID: string              # ID (e.g., "2")

PluginManager
├── LoadedPlugin[]                  # Active plugin instances
├── LoadAllPlugins()                # Load all configs
├── GetPluginsByType(type)          # Query by type
└── UnloadPluginType(type)          # Bulk operations
```

## Contributing

The plugin system is designed to be:
- **Extensible** - Easy to add new functionality
- **Type-safe** - Uses Go's type system when possible
- **Flexible** - Supports unknown structures via maps
- **Well-tested** - Comprehensive test coverage

## License

Part of the Myriplane project.

## Support

For questions and issues:
1. Check documentation files in this directory
2. Review test files for examples
3. See `example_*.go` files for usage patterns