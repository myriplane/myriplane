# Multi-Instance Plugin Support - Implementation Summary

## Overview

The plugin configuration system has been enhanced to support loading multiple instances of the same plugin type with different configurations. This enables scenarios like:
- Multiple database connections (primary, replicas, analytics)
- Load-balanced web servers across regions
- Environment-specific configurations (dev, staging, prod)
- Multiple cache instances for different purposes

## Naming Convention

Plugin instances use the pattern: `{plugin_type}_{instance_id}`

### Examples

```yaml
plugins:
  path: "{{this}}/plugins"
  configs:
    # Base instance (no suffix)
    exampleplugin:
      example_field: "Base instance"
      timeout: 30
    
    # Numbered instance
    exampleplugin_2:
      example_field: "Second instance"
      timeout: 60
    
    # Named instance
    exampleplugin_prod:
      example_field: "Production instance"
      timeout: 120
```

**Key Points:**
- The last underscore separates plugin type from instance ID
- Base instance (no suffix) is valid and common
- Instance IDs can be numbers, names, or any string
- All instances share the same binary: `/exec/{plugin_type}/{plugin_type}`

## New Types and Structures

### PluginInstance Struct

```go
type PluginInstance struct {
    ConfigKey  string  // Full key: "exampleplugin_2"
    PluginType string  // Plugin type: "exampleplugin"
    InstanceID string  // Instance ID: "2", "" for base
}
```

### Parse Function

```go
instance := ParsePluginInstance("exampleplugin_2")
// Returns: {ConfigKey: "exampleplugin_2", PluginType: "exampleplugin", InstanceID: "2"}

if instance.IsBaseInstance() {
    // This is the base instance (no suffix)
}
```

## New GlobalPluginConfig Methods

### Type Discovery

| Method | Description | Example |
|--------|-------------|---------|
| `GetPluginTypes()` | Returns unique plugin types | `["exampleplugin", "dbplugin"]` |
| `HasPluginType(type)` | Check if type exists | `HasPluginType("exampleplugin")` |
| `GetPluginTypeCount(type)` | Count instances of type | Returns `3` for 3 instances |
| `GetInstancesOfType(type)` | Get all instances of type | Returns `[]PluginInstance` |

### Instance Information

| Method | Description |
|--------|-------------|
| `GetPluginInstances()` | Returns all `[]PluginInstance` with parsed info |
| `WalkPluginInstances(fn)` | Iterate with `PluginInstance` parameter |
| `WalkPluginType(type, fn)` | Iterate only instances of specific type |

### Usage Examples

```go
// Get all plugin types
types := config.GetPluginTypes()
// Returns: ["dbplugin", "cache", "monitor"]

// Get instances of a specific type
instances := config.GetInstancesOfType("dbplugin")
// Returns: []PluginInstance for dbplugin, dbplugin_replica1, dbplugin_replica2

// Check and count
if config.HasPluginType("dbplugin") {
    count := config.GetPluginTypeCount("dbplugin")
    fmt.Printf("Found %d database instances\n", count)
}

// Walk specific type
err := config.WalkPluginType("dbplugin", func(instance PluginInstance, node *yaml.Node) error {
    fmt.Printf("Instance: %s (ID: %s)\n", instance.ConfigKey, instance.InstanceID)
    return nil
})

// Walk all with instance info
err := config.WalkPluginInstances(func(instance PluginInstance, node *yaml.Node) error {
    fmt.Printf("Type: %s, Instance: %s\n", instance.PluginType, instance.InstanceID)
    return nil
})
```

## New PluginManager Methods

### Instance Management

| Method | Description |
|--------|-------------|
| `GetPluginsByType(type)` | Get all loaded plugins of a type |
| `GetLoadedPluginTypes()` | Get unique types currently loaded |
| `GetPluginTypeCount(type)` | Count loaded instances of type |
| `IsPluginTypeLoaded(type)` | Check if any instance of type is loaded |

### Bulk Operations

| Method | Description |
|--------|-------------|
| `UnloadPluginType(type)` | Unload all instances of a type |
| `ReloadPluginType(type)` | Reload all instances of a type |

### Usage Examples

```go
manager, _ := plugin.NewPluginManager(globalConfig)
manager.LoadAllPlugins()

// Get all instances of a type
dbPlugins := manager.GetPluginsByType("dbplugin")
for _, p := range dbPlugins {
    fmt.Printf("%s: %v\n", p.Instance.ConfigKey, p.Config)
}

// Check what's loaded
if manager.IsPluginTypeLoaded("dbplugin") {
    count := manager.GetPluginTypeCount("dbplugin")
    fmt.Printf("%d database instances loaded\n", count)
}

// Unload all instances of a type
manager.UnloadPluginType("dbplugin")

// Reload all instances of a type
manager.ReloadPluginType("dbplugin")

// Get all loaded types
types := manager.GetLoadedPluginTypes()
// Returns: ["dbplugin", "cache", "monitor"]
```

## Updated LoadedPlugin Structure

```go
type LoadedPlugin struct {
    Instance   PluginInstance             // Parsed instance info
    Config     map[string]interface{}     // Plugin config
    BinaryPath string                      // Path to binary (uses PluginType)
}
```

## Real-World Example: Multiple Databases

```yaml
plugins:
  path: "/opt/plugins"
  configs:
    dbplugin:
      host: "primary.db.local"
      port: 5432
      max_connections: 100
      read_only: false
    
    dbplugin_replica1:
      host: "replica1.db.local"
      port: 5432
      max_connections: 50
      read_only: true
    
    dbplugin_replica2:
      host: "replica2.db.local"
      port: 5432
      max_connections: 50
      read_only: true
```

```go
// Load and categorize
var primary *DatabaseConfig
replicas := make([]*DatabaseConfig, 0)

err := config.WalkPluginType("dbplugin", func(instance PluginInstance, _ *yaml.Node) error {
    var dbConfig DatabaseConfig
    if err := config.GetPluginConfig(instance.ConfigKey, &dbConfig); err != nil {
        return err
    }
    
    if instance.IsBaseInstance() {
        primary = &dbConfig
    } else {
        replicas = append(replicas, &dbConfig)
    }
    
    return nil
})
```

## Backward Compatibility

✅ **Fully Backward Compatible**

Existing single-instance configurations work without changes:

```yaml
# Existing config - still works
configs:
  myplugin:
    setting: "value"
```

All original methods still work:
- `GetPluginNames()` - Returns all config keys
- `GetPluginConfig(key, target)` - Works with any config key
- `WalkPluginConfigs(fn)` - Iterates all configs
- `HasPlugin(key)` - Checks if config key exists

## Binary Path Behavior

**Important:** All instances of the same plugin type share the same binary.

```
Plugin Type: dbplugin
Instances: dbplugin, dbplugin_replica1, dbplugin_replica2

Binary Path (all instances): /opt/plugins/exec/dbplugin/dbplugin
```

The binary must support multiple instances through:
1. Configuration parameters
2. Instance identification
3. Separate resource allocation (ports, files, etc.)

## Testing

All functionality is fully tested:

```bash
# Run all tests
go test ./pkg/plugin -v

# Run multi-instance specific tests
go test ./pkg/plugin -v -run TestMultiInstance
go test ./pkg/plugin -v -run TestParsePluginInstance
go test ./pkg/plugin -v -run TestPluginManager
```

**Test Coverage:**
- ✅ Parsing plugin instance names
- ✅ Multiple instances of same type
- ✅ Type-based operations
- ✅ Plugin manager with multi-instance
- ✅ Selective loading/unloading
- ✅ Real-world scenarios (databases, load balancing, environments)

## Documentation Files

| File | Description |
|------|-------------|
| `config.go` | Core implementation with multi-instance support |
| `integration.go` | PluginManager with type-based operations |
| `MULTI_INSTANCE.md` | Comprehensive multi-instance guide |
| `MULTI_INSTANCE_SUMMARY.md` | This file - quick implementation summary |
| `QUICK_REFERENCE.md` | Updated with multi-instance operations |
| `config_multi_instance_test.go` | Multi-instance unit tests |
| `example_multi_instance_test.go` | Real-world examples |

## Migration Guide

### From Single to Multi-Instance

**Step 1:** Keep existing config as base instance
```yaml
configs:
  myplugin:
    setting: "original"
```

**Step 2:** Add additional instances
```yaml
configs:
  myplugin:
    setting: "original"
  myplugin_2:
    setting: "additional"
```

**Step 3:** Update code to handle multiple instances
```go
// Old code - still works
var config MyConfig
err := globalConfig.GetPluginConfig("myplugin", &config)

// New code - iterate all instances
err := globalConfig.WalkPluginType("myplugin", func(instance PluginInstance, _ *yaml.Node) error {
    var config MyConfig
    err := globalConfig.GetPluginConfig(instance.ConfigKey, &config)
    // Process each instance
    return nil
})
```

## Best Practices

1. **Use descriptive instance IDs**: `dbplugin_primary` not `dbplugin_1`
2. **Handle base instance**: Check `IsBaseInstance()` when needed
3. **Pass instance info to plugins**: Include ConfigKey, PluginType, InstanceID
4. **Validate all instances**: Use `WalkPluginType()` for type-specific validation
5. **Allocate separate resources**: Each instance needs unique ports, files, etc.

## Summary

The multi-instance enhancement provides:
- ✅ Multiple instances of same plugin type
- ✅ Type-based discovery and operations
- ✅ Instance identification and parsing
- ✅ Bulk operations (unload/reload by type)
- ✅ Full backward compatibility
- ✅ Comprehensive testing
- ✅ Real-world usage examples

All while maintaining the existing API and adding powerful new capabilities for managing plugin instances.