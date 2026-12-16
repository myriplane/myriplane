# Multi-Instance Plugin Support

## Overview

The plugin configuration system supports loading multiple instances of the same plugin type with different configurations. This allows you to run multiple copies of a plugin with varying settings.

## Naming Convention

Plugin instances follow this naming pattern:

```
{plugin_type}_{instance_id}
```

- **plugin_type**: The base name of the plugin (e.g., `exampleplugin`)
- **instance_id**: A unique identifier for this instance (e.g., `2`, `prod`, `backup`)
- **separator**: An underscore `_` separates the type from the instance ID

### Examples

| Config Key | Plugin Type | Instance ID | Description |
|------------|-------------|-------------|-------------|
| `exampleplugin` | `exampleplugin` | `` (empty) | Base instance without suffix |
| `exampleplugin_2` | `exampleplugin` | `2` | Second instance with numeric ID |
| `exampleplugin_prod` | `exampleplugin` | `prod` | Production instance |
| `exampleplugin_backup` | `exampleplugin` | `backup` | Backup instance |
| `db_plugin_primary` | `db_plugin` | `primary` | Primary database plugin |
| `db_plugin_replica` | `db_plugin` | `replica` | Replica database plugin |

## Configuration Example

```yaml
plugins:
  path: "{{this}}/plugins"
  configs:
    # Base instance
    exampleplugin:
      example_field: "This is instance 1"
      timeout: 30
      port: 8080
    
    # Second instance with numeric ID
    exampleplugin_2:
      example_field: "This is instance 2"
      timeout: 60
      port: 8081
    
    # Production instance
    exampleplugin_prod:
      example_field: "Production config"
      timeout: 120
      port: 8082
      
    # Different plugin type (single instance)
    otherplugin:
      setting: "value"
```

## Important Notes

### Binary Location

All instances of the same plugin type share the **same binary executable**. The binary path is determined by the plugin type, not the instance ID:

```
{plugin_path}/exec/{plugin_type}/{plugin_type}
```

For example:
- `exampleplugin`, `exampleplugin_2`, and `exampleplugin_prod` all use: 
  - `/opt/plugins/exec/exampleplugin/exampleplugin`

### Instance Identification

When starting a plugin, you should pass the instance information to the plugin so it knows which config to use. The plugin receives:
- **ConfigKey**: Full config key (e.g., `exampleplugin_2`)
- **PluginType**: Base plugin type (e.g., `exampleplugin`)
- **InstanceID**: Unique instance identifier (e.g., `2`)

## Working with Plugin Instances

### Parse Instance Information

```go
instance := plugin.ParsePluginInstance("exampleplugin_2")
// instance.ConfigKey = "exampleplugin_2"
// instance.PluginType = "exampleplugin"
// instance.InstanceID = "2"
// instance.IsBaseInstance() = false

baseInstance := plugin.ParsePluginInstance("exampleplugin")
// baseInstance.ConfigKey = "exampleplugin"
// baseInstance.PluginType = "exampleplugin"
// baseInstance.InstanceID = ""
// baseInstance.IsBaseInstance() = true
```

### Get All Plugin Types

```go
types := globalConfig.GetPluginTypes()
// Returns: ["exampleplugin", "otherplugin"]
```

### Get Instances of a Type

```go
instances := globalConfig.GetInstancesOfType("exampleplugin")
// Returns: []PluginInstance for exampleplugin, exampleplugin_2, exampleplugin_prod
```

### Check Plugin Type Exists

```go
if globalConfig.HasPluginType("exampleplugin") {
    count := globalConfig.GetPluginTypeCount("exampleplugin")
    fmt.Printf("Found %d instances of exampleplugin\n", count)
}
```

### Iterate by Type

```go
err := globalConfig.WalkPluginType("exampleplugin", func(instance plugin.PluginInstance, node *yaml.Node) error {
    fmt.Printf("Processing %s (instance: %s)\n", instance.ConfigKey, instance.InstanceID)
    
    // Get config for this instance
    var config MyPluginConfig
    if err := globalConfig.GetPluginConfig(instance.ConfigKey, &config); err != nil {
        return err
    }
    
    // Process instance...
    return nil
})
```

### Iterate All Instances

```go
err := globalConfig.WalkPluginInstances(func(instance plugin.PluginInstance, node *yaml.Node) error {
    fmt.Printf("Type: %s, Instance: %s\n", instance.PluginType, instance.InstanceID)
    return nil
})
```

## Plugin Manager Operations

### Load All Instances

```go
manager, err := plugin.NewPluginManager(globalConfig)
if err != nil {
    return err
}

// Loads all configured plugin instances
err = manager.LoadAllPlugins()
```

### Get Loaded Instances by Type

```go
// Get all loaded instances of a specific type
instances := manager.GetPluginsByType("exampleplugin")

for _, instance := range instances {
    fmt.Printf("Instance: %s (port: %v)\n", 
        instance.Instance.ConfigKey, 
        instance.Config["port"])
}
```

### Check Plugin Type Status

```go
// Check if any instance of a type is loaded
if manager.IsPluginTypeLoaded("exampleplugin") {
    count := manager.GetPluginTypeCount("exampleplugin")
    fmt.Printf("%d instances loaded\n", count)
}
```

### Unload by Type

```go
// Unload all instances of a specific type
err := manager.UnloadPluginType("exampleplugin")
```

### Reload by Type

```go
// Reload all instances of a specific type
err := manager.ReloadPluginType("exampleplugin")
```

### Unload Single Instance

```go
// Unload a specific instance
err := manager.UnloadPlugin("exampleplugin_2")

// Other instances remain loaded
if manager.IsPluginLoaded("exampleplugin") {
    fmt.Println("Base instance still loaded")
}
```

## Complete Example

```go
package main

import (
    "fmt"
    "log"
    "github.com/myriplane/pkg/plugin"
)

type DatabasePluginConfig struct {
    Host         string `yaml:"host"`
    Port         int    `yaml:"port"`
    MaxConns     int    `yaml:"max_connections"`
    ReadOnly     bool   `yaml:"read_only"`
}

func main() {
    // Assume config loaded from YAML:
    // configs:
    //   dbplugin:
    //     host: "primary.db.local"
    //     port: 5432
    //     max_connections: 100
    //     read_only: false
    //   dbplugin_replica1:
    //     host: "replica1.db.local"
    //     port: 5432
    //     max_connections: 50
    //     read_only: true
    //   dbplugin_replica2:
    //     host: "replica2.db.local"
    //     port: 5432
    //     max_connections: 50
    //     read_only: true
    
    var globalConfig *plugin.GlobalPluginConfig
    // ... load config ...
    
    // Check how many database instances are configured
    dbCount := globalConfig.GetPluginTypeCount("dbplugin")
    fmt.Printf("Found %d database plugin instances\n", dbCount)
    
    // Load each database plugin instance
    err := globalConfig.WalkPluginType("dbplugin", func(instance plugin.PluginInstance, _ *yaml.Node) error {
        var config DatabasePluginConfig
        if err := globalConfig.GetPluginConfig(instance.ConfigKey, &config); err != nil {
            return err
        }
        
        if instance.IsBaseInstance() {
            fmt.Printf("Primary DB: %s:%d\n", config.Host, config.Port)
        } else {
            fmt.Printf("Replica (%s): %s:%d\n", instance.InstanceID, config.Host, config.Port)
        }
        
        return nil
    })
    
    if err != nil {
        log.Fatal(err)
    }
    
    // Create plugin manager
    manager, err := plugin.NewPluginManager(globalConfig)
    if err != nil {
        log.Fatal(err)
    }
    
    // Load all instances
    if err := manager.LoadAllPlugins(); err != nil {
        log.Fatal(err)
    }
    
    // Get all database plugin instances
    dbInstances := manager.GetPluginsByType("dbplugin")
    fmt.Printf("Loaded %d database instances\n", len(dbInstances))
    
    // Work with loaded instances...
    
    // Cleanup
    defer manager.UnloadAllPlugins()
}
```

## Best Practices

### 1. Use Descriptive Instance IDs

```yaml
# Good
configs:
  dbplugin_primary:
    ...
  dbplugin_replica1:
    ...
  dbplugin_backup:
    ...

# Less clear
configs:
  dbplugin_1:
    ...
  dbplugin_2:
    ...
  dbplugin_3:
    ...
```

### 2. Handle Base Instance

The base instance (without `_` suffix) is valid and commonly used:

```yaml
configs:
  # Base instance - often the "default" or primary
  myplugin:
    setting: "default"
  
  # Additional instances
  myplugin_special:
    setting: "special"
```

### 3. Pass Instance Info to Plugin

When starting a plugin, pass the instance information so it can identify itself:

```go
func startPlugin(instance plugin.PluginInstance, config map[string]interface{}) error {
    // Include instance info in plugin startup
    args := []string{
        "--config-key", instance.ConfigKey,
        "--instance-id", instance.InstanceID,
        "--type", instance.PluginType,
    }
    
    // Start plugin with args...
}
```

### 4. Validate Instance Configurations

```go
// Ensure all instances of a type have required fields
err := globalConfig.WalkPluginType("dbplugin", func(instance plugin.PluginInstance, _ *yaml.Node) error {
    var config DatabasePluginConfig
    if err := globalConfig.GetPluginConfig(instance.ConfigKey, &config); err != nil {
        return err
    }
    
    if config.Host == "" {
        return fmt.Errorf("instance %s missing required 'host' field", instance.ConfigKey)
    }
    
    return nil
})
```

### 5. Handle Instance-Specific Resources

Each instance may need separate resources (ports, files, etc.):

```yaml
configs:
  webserver:
    port: 8080
    log_file: "/var/log/web1.log"
  webserver_2:
    port: 8081
    log_file: "/var/log/web2.log"
  webserver_3:
    port: 8082
    log_file: "/var/log/web3.log"
```

## Limitations

1. **Shared Binary**: All instances use the same binary. The binary must support multiple instances.
2. **Underscore Separator**: The last underscore in the config key is the separator. Plugin types with underscores in the name work, but the last underscore is always treated as the separator.
3. **Unique Config Keys**: Each config key must be unique across all plugins, not just within a type.

## Migration from Single Instance

If you have an existing single-instance plugin:

```yaml
# Before
configs:
  myplugin:
    setting: "value"
```

You can keep it as-is (it becomes the base instance) and add more:

```yaml
# After
configs:
  myplugin:        # Base instance (unchanged)
    setting: "value"
  myplugin_test:   # New test instance
    setting: "test_value"
```

All existing code continues to work.