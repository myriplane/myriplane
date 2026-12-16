# Plugin Configuration Quick Reference

## Basic Setup

```yaml
# config.yaml
plugins:
  path: "{{this}}/plugins"
  configs:
    myplugin:
      field1: "value"
      field2: 123
```

## Common Operations

### Validate All Configs
```go
if err := globalPluginConfig.ValidateConfigs(); err != nil {
    log.Fatal(err)
}
```

### Get Plugin Names
```go
names := globalPluginConfig.GetPluginNames()
// Returns: []string{"myplugin", ...}
```

### Type-Safe Access
```go
type MyConfig struct {
    Field1 string `yaml:"field1"`
    Field2 int    `yaml:"field2"`
}

var config MyConfig
err := globalPluginConfig.GetPluginConfig("myplugin", &config)
```

### Dynamic Access
```go
configMap, err := globalPluginConfig.GetPluginConfigAsMap("myplugin")
if value, ok := configMap["field1"].(string); ok {
    fmt.Println(value)
}
```

### Check If Plugin Exists
```go
if globalPluginConfig.HasPlugin("myplugin") {
    // Load plugin
}
```

### Iterate All Plugins
```go
err := globalPluginConfig.WalkPluginConfigs(
    func(name string, node *yaml.Node) error {
        fmt.Printf("Plugin: %s\n", name)
        return nil
    },
)
```

### Get Raw YAML
```go
yamlBytes, err := globalPluginConfig.GetPluginConfigAsYAML("myplugin")
```

## Multi-Instance Operations

### Parse Instance Info
```go
instance := plugin.ParsePluginInstance("myplugin_2")
// instance.ConfigKey = "myplugin_2"
// instance.PluginType = "myplugin"
// instance.InstanceID = "2"
// instance.IsBaseInstance() = false
```

### Get Plugin Types
```go
types := globalPluginConfig.GetPluginTypes()
// Returns unique plugin types: ["myplugin", "otherplugin"]
```

### Get Instances of Type
```go
instances := globalPluginConfig.GetInstancesOfType("myplugin")
// Returns all instances: myplugin, myplugin_2, myplugin_prod, etc.
```

### Check Plugin Type
```go
if globalPluginConfig.HasPluginType("myplugin") {
    count := globalPluginConfig.GetPluginTypeCount("myplugin")
    fmt.Printf("Found %d instances\n", count)
}
```

### Walk By Type
```go
err := globalPluginConfig.WalkPluginType("myplugin",
    func(instance plugin.PluginInstance, node *yaml.Node) error {
        fmt.Printf("Instance: %s\n", instance.ConfigKey)
        return nil
    },
)
```

### Walk All Instances
```go
err := globalPluginConfig.WalkPluginInstances(
    func(instance plugin.PluginInstance, node *yaml.Node) error {
        fmt.Printf("Type: %s, ID: %s\n", 
            instance.PluginType, instance.InstanceID)
        return nil
    },
)
```

## Plugin Manager

### Initialize
```go
manager, err := plugin.NewPluginManager(globalPluginConfig)
```

### Load All Plugins
```go
err := manager.LoadAllPlugins()
```

### Load Single Plugin
```go
err := manager.LoadPlugin("myplugin")
```

### Check If Loaded
```go
if manager.IsPluginLoaded("myplugin") {
    // Plugin is loaded
}
```

### Get Plugin Config
```go
config, err := manager.GetPluginConfig("myplugin")
```

### Unload Plugin
```go
err := manager.UnloadPlugin("myplugin")
```

### Reload Plugin
```go
err := manager.ReloadPlugin("myplugin")
```

### Unload All
```go
err := manager.UnloadAllPlugins()
```

### Get Plugins By Type
```go
instances := manager.GetPluginsByType("myplugin")
// Returns all loaded instances of myplugin
```

### Check Type Loaded
```go
if manager.IsPluginTypeLoaded("myplugin") {
    count := manager.GetPluginTypeCount("myplugin")
}
```

### Unload Plugin Type
```go
err := manager.UnloadPluginType("myplugin")
// Unloads all instances of myplugin
```

### Reload Plugin Type
```go
err := manager.ReloadPluginType("myplugin")
// Reloads all instances of myplugin
```

### Get Loaded Types
```go
types := manager.GetLoadedPluginTypes()
// Returns unique types that are loaded
```

## Complete Example

```go
package main

import (
    "log"
    "github.com/myriplane/config"
    "github.com/myriplane/pkg/plugin"
)

func main() {
    // Load config
    cfg, err := config.ReadConfig("config.yaml")
    if err != nil {
        log.Fatal(err)
    }
    
    // Validate plugin configs
    if cfg.Plugins != nil {
        if err := cfg.Plugins.ValidateConfigs(); err != nil {
            log.Fatal(err)
        }
        
        // Initialize plugin manager
        manager, err := plugin.NewPluginManager(cfg.Plugins)
        if err != nil {
            log.Fatal(err)
        }
        defer manager.UnloadAllPlugins()
        
        // Load all plugins
        if err := manager.LoadAllPlugins(); err != nil {
            log.Fatal(err)
        }
        
        log.Printf("Loaded %d plugins", len(manager.GetLoadedPluginNames()))
    }
}
```

## Error Handling

```go
// Always check for errors
if !globalPluginConfig.HasPlugin("myplugin") {
    return fmt.Errorf("plugin not configured")
}

var config MyConfig
if err := globalPluginConfig.GetPluginConfig("myplugin", &config); err != nil {
    return fmt.Errorf("failed to load config: %w", err)
}
```

## Multi-Instance Config Example

```yaml
plugins:
  path: "/opt/plugins"
  configs:
    # Base instance
    myplugin:
      setting: "default"
      port: 8080
    
    # Additional instances
    myplugin_2:
      setting: "second"
      port: 8081
    
    myplugin_prod:
      setting: "production"
      port: 8082

## Complex Config Example

```yaml
plugins:
  path: "/opt/plugins"
  configs:
    database:
      primary:
        host: "localhost"
        port: 5432
      replicas:
        - host: "replica1"
          port: 5432
        - host: "replica2"
          port: 5432
      credentials:
        username: "admin"
        password: "secret"
```

```go
type DatabaseConfig struct {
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

var dbConfig DatabaseConfig
err := globalPluginConfig.GetPluginConfig("database", &dbConfig)
```

## Testing

```bash
# Run all plugin tests
go test ./pkg/plugin -v

# Run specific test
go test ./pkg/plugin -v -run TestRealWorldScenario

# Build plugin package
go build ./pkg/plugin
```

## Key Points

✓ Configs are validated at runtime, not compile time
✓ Use type-safe structs when structure is known
✓ Use maps for dynamic/unknown structures  
✓ Always validate before loading plugins
✓ Each plugin config must be valid YAML
✓ Plugin names are the keys under `configs`
✓ Multiple instances supported: `plugintype_instanceid`
✓ All instances share same binary: `/exec/{type}/{type}`

## Files

- `config.go` - Core implementation
- `config_test.go` - Unit tests
- `integration.go` - PluginManager
- `config_example.go` - Usage examples
- `example_integration_test.go` - Integration tests
- `config_multi_instance_test.go` - Multi-instance tests
- `CONFIG_README.md` - Full documentation
- `SUMMARY.md` - Design overview
- `MULTI_INSTANCE.md` - Multi-instance guide
- `QUICK_REFERENCE.md` - This file