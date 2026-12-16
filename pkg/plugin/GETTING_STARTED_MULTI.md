# Getting Started with Multi-Instance Plugins

## Quick Start

### 1. Basic Multi-Instance Configuration

Create multiple instances of a plugin in your config file:

```yaml
plugins:
  path: "{{this}}/plugins"
  configs:
    # Base instance
    myplugin:
      port: 8080
      mode: "default"
    
    # Second instance
    myplugin_2:
      port: 8081
      mode: "secondary"
    
    # Named instance
    myplugin_backup:
      port: 8082
      mode: "backup"
```

### 2. Load the Configuration

```go
import "github.com/myriplane/pkg/plugin"

// Load your config (assume cfg is your main config)
if err := cfg.Plugins.ValidateConfigs(); err != nil {
    log.Fatal(err)
}
```

### 3. Work with Instances

```go
// See all instances of a plugin type
instances := cfg.Plugins.GetInstancesOfType("myplugin")
fmt.Printf("Found %d instances\n", len(instances))

// Iterate through them
for _, instance := range instances {
    fmt.Printf("Instance: %s (ID: %s)\n", 
        instance.ConfigKey, instance.InstanceID)
}
```

### 4. Load and Manage

```go
// Create plugin manager
manager, err := plugin.NewPluginManager(cfg.Plugins)
if err != nil {
    log.Fatal(err)
}

// Load all instances
if err := manager.LoadAllPlugins(); err != nil {
    log.Fatal(err)
}

// Get loaded instances by type
plugins := manager.GetPluginsByType("myplugin")
fmt.Printf("Loaded %d instances of myplugin\n", len(plugins))

// Cleanup when done
defer manager.UnloadAllPlugins()
```

## Common Patterns

### Pattern 1: Primary + Replicas

```yaml
configs:
  db:
    host: "primary.local"
    role: "primary"
    read_only: false
  
  db_replica1:
    host: "replica1.local"
    role: "replica"
    read_only: true
  
  db_replica2:
    host: "replica2.local"
    role: "replica"
    read_only: true
```

```go
type DBConfig struct {
    Host     string `yaml:"host"`
    Role     string `yaml:"role"`
    ReadOnly bool   `yaml:"read_only"`
}

var primary *DBConfig
replicas := make([]*DBConfig, 0)

err := cfg.Plugins.WalkPluginType("db", func(instance plugin.PluginInstance, _ *yaml.Node) error {
    var config DBConfig
    if err := cfg.Plugins.GetPluginConfig(instance.ConfigKey, &config); err != nil {
        return err
    }
    
    if config.Role == "primary" {
        primary = &config
    } else {
        replicas = append(replicas, &config)
    }
    
    return nil
})
```

### Pattern 2: Environment-Based

```yaml
configs:
  app_dev:
    environment: "development"
    debug: true
    log_level: "debug"
  
  app_staging:
    environment: "staging"
    debug: true
    log_level: "info"
  
  app_prod:
    environment: "production"
    debug: false
    log_level: "warn"
```

```go
// Load only production instance
instance := plugin.ParsePluginInstance("app_prod")
var config AppConfig
err := cfg.Plugins.GetPluginConfig(instance.ConfigKey, &config)
```

### Pattern 3: Regional Deployment

```yaml
configs:
  service_us_west:
    region: "us-west-1"
    endpoint: "west.example.com"
    port: 8080
  
  service_us_east:
    region: "us-east-1"
    endpoint: "east.example.com"
    port: 8080
  
  service_eu:
    region: "eu-central-1"
    endpoint: "eu.example.com"
    port: 8080
```

```go
// Group by region
servicesByRegion := make(map[string][]ServiceConfig)

err := cfg.Plugins.WalkPluginType("service", func(instance plugin.PluginInstance, _ *yaml.Node) error {
    var config ServiceConfig
    if err := cfg.Plugins.GetPluginConfig(instance.ConfigKey, &config); err != nil {
        return err
    }
    
    servicesByRegion[config.Region] = append(servicesByRegion[config.Region], config)
    return nil
})
```

### Pattern 4: Conditional Loading

```yaml
configs:
  feature_auth:
    enabled: true
    provider: "oauth2"
  
  feature_metrics:
    enabled: true
    provider: "prometheus"
  
  feature_debug:
    enabled: false
    provider: "pprof"
```

```go
type FeatureConfig struct {
    Enabled  bool   `yaml:"enabled"`
    Provider string `yaml:"provider"`
}

// Load only enabled features
manager, _ := plugin.NewPluginManager(cfg.Plugins)

err := cfg.Plugins.WalkPluginType("feature", func(instance plugin.PluginInstance, _ *yaml.Node) error {
    var config FeatureConfig
    if err := cfg.Plugins.GetPluginConfig(instance.ConfigKey, &config); err != nil {
        return err
    }
    
    if config.Enabled {
        return manager.LoadPlugin(instance.ConfigKey)
    }
    
    log.Printf("Skipping disabled feature: %s", instance.ConfigKey)
    return nil
})
```

## Key Concepts

### Instance Naming

```
{plugin_type}_{instance_id}
```

- **plugin_type**: Base plugin name (e.g., `db`, `cache`, `monitor`)
- **instance_id**: Unique identifier (e.g., `2`, `replica`, `backup`, `prod`)
- **separator**: Last underscore `_`

### Binary Location

All instances of the same type share one binary:

```
/opt/plugins/exec/{plugin_type}/{plugin_type}
```

Example:
- `db`, `db_replica1`, `db_backup` all use: `/opt/plugins/exec/db/db`

### Parsing Instances

```go
instance := plugin.ParsePluginInstance("myplugin_2")
// instance.ConfigKey  = "myplugin_2"
// instance.PluginType = "myplugin"
// instance.InstanceID = "2"
// instance.IsBaseInstance() = false

base := plugin.ParsePluginInstance("myplugin")
// base.ConfigKey  = "myplugin"
// base.PluginType = "myplugin"
// base.InstanceID = ""
// base.IsBaseInstance() = true
```

## Essential Operations

### Discovery

```go
// Get all plugin types
types := cfg.Plugins.GetPluginTypes()

// Count instances of a type
count := cfg.Plugins.GetPluginTypeCount("myplugin")

// Check if type exists
if cfg.Plugins.HasPluginType("myplugin") {
    // Type exists
}

// Get all instances of a type
instances := cfg.Plugins.GetInstancesOfType("myplugin")
```

### Iteration

```go
// Iterate all instances with parsed info
cfg.Plugins.WalkPluginInstances(func(instance plugin.PluginInstance, node *yaml.Node) error {
    fmt.Printf("Type: %s, ID: %s\n", instance.PluginType, instance.InstanceID)
    return nil
})

// Iterate specific type only
cfg.Plugins.WalkPluginType("myplugin", func(instance plugin.PluginInstance, node *yaml.Node) error {
    // Process only myplugin instances
    return nil
})
```

### Configuration Access

```go
// Type-safe access
var config MyPluginConfig
err := cfg.Plugins.GetPluginConfig("myplugin_2", &config)

// Dynamic access
configMap, err := cfg.Plugins.GetPluginConfigAsMap("myplugin_2")

// Raw YAML
yamlBytes, err := cfg.Plugins.GetPluginConfigAsYAML("myplugin_2")
```

### Manager Operations

```go
manager, _ := plugin.NewPluginManager(cfg.Plugins)

// Load all
manager.LoadAllPlugins()

// Get by type
plugins := manager.GetPluginsByType("myplugin")

// Check status
if manager.IsPluginTypeLoaded("myplugin") {
    count := manager.GetPluginTypeCount("myplugin")
}

// Unload type
manager.UnloadPluginType("myplugin")

// Reload type
manager.ReloadPluginType("myplugin")

// Cleanup
manager.UnloadAllPlugins()
```

## Complete Example

```go
package main

import (
    "fmt"
    "log"
    "github.com/myriplane/config"
    "github.com/myriplane/pkg/plugin"
)

type CacheConfig struct {
    Host    string `yaml:"host"`
    Port    int    `yaml:"port"`
    TTL     int    `yaml:"ttl"`
    Purpose string `yaml:"purpose"`
}

func main() {
    // Load config
    cfg, err := config.ReadConfig("config.yaml")
    if err != nil {
        log.Fatal(err)
    }
    
    // Validate plugin configs
    if err := cfg.Plugins.ValidateConfigs(); err != nil {
        log.Fatalf("Invalid plugin config: %v", err)
    }
    
    // Check for cache plugins
    if !cfg.Plugins.HasPluginType("cache") {
        log.Println("No cache plugins configured")
        return
    }
    
    count := cfg.Plugins.GetPluginTypeCount("cache")
    fmt.Printf("Found %d cache instance(s)\n", count)
    
    // Process each cache instance
    err = cfg.Plugins.WalkPluginType("cache", func(instance plugin.PluginInstance, _ *yaml.Node) error {
        var cacheConfig CacheConfig
        if err := cfg.Plugins.GetPluginConfig(instance.ConfigKey, &cacheConfig); err != nil {
            return err
        }
        
        fmt.Printf("Cache: %s\n", instance.ConfigKey)
        fmt.Printf("  Host: %s:%d\n", cacheConfig.Host, cacheConfig.Port)
        fmt.Printf("  Purpose: %s\n", cacheConfig.Purpose)
        fmt.Printf("  TTL: %d seconds\n", cacheConfig.TTL)
        
        return nil
    })
    
    if err != nil {
        log.Fatal(err)
    }
    
    // Create plugin manager
    manager, err := plugin.NewPluginManager(cfg.Plugins)
    if err != nil {
        log.Fatal(err)
    }
    defer manager.UnloadAllPlugins()
    
    // Load all cache plugins
    instances := cfg.Plugins.GetInstancesOfType("cache")
    for _, instance := range instances {
        if err := manager.LoadPlugin(instance.ConfigKey); err != nil {
            log.Printf("Failed to load %s: %v", instance.ConfigKey, err)
            continue
        }
        fmt.Printf("Loaded: %s\n", instance.ConfigKey)
    }
    
    // Work with loaded plugins...
    loadedCaches := manager.GetPluginsByType("cache")
    fmt.Printf("\nRunning with %d cache instance(s)\n", len(loadedCaches))
}
```

## Troubleshooting

### Issue: Instances not detected

**Problem:** `GetPluginTypeCount()` returns 0

**Solution:** Check naming convention uses underscore `_`
```yaml
# Wrong - not detected as instances
configs:
  myplugin-2:  # Uses dash, not underscore
    ...

# Correct
configs:
  myplugin_2:  # Uses underscore
    ...
```

### Issue: Binary not found

**Problem:** Plugin binary path incorrect

**Solution:** Binary uses plugin type, not instance name
```
Instances: db, db_replica1, db_replica2
Binary path: /opt/plugins/exec/db/db  (NOT db_replica1)
```

### Issue: Config not loaded

**Problem:** `GetPluginConfig()` returns error

**Solution:** Use full config key, not just type
```go
// Wrong
cfg.Plugins.GetPluginConfig("myplugin", &config)  // When you want instance 2

// Correct
cfg.Plugins.GetPluginConfig("myplugin_2", &config)
```

## Next Steps

- Read [MULTI_INSTANCE.md](MULTI_INSTANCE.md) for comprehensive guide
- See [example_multi_instance_test.go](example_multi_instance_test.go) for real-world examples
- Check [QUICK_REFERENCE.md](QUICK_REFERENCE.md) for API reference

## Tips

✓ Use descriptive instance IDs (`_primary`, `_backup`) not just numbers (`_1`, `_2`)
✓ Base instance (no suffix) is valid - often used as default/primary
✓ All instances share same binary - ensure plugin supports multiple instances
✓ Pass instance info to plugin so it knows which config to use
✓ Validate all instances before loading with `WalkPluginType()`
✓ Use `GetPluginsByType()` to access all loaded instances of a type