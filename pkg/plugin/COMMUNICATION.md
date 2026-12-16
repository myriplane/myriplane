# Plugin Communication and Process Flow

This document describes how myriplane loads and communicates with plugins using the HashiCorp go-plugin library with bidirectional gRPC communication.

## Process Startup and Communication Flow

### 1. Startup Sequence

```
┌─────────────────────────────────────────────────────────────────┐
│ myriplane run -d -c test-config.yaml                             │
│   │                                                               │
│   ├─> Load config (config.go)                                    │
│   │     └─> Parse plugins: section → GlobalPluginConfig          │
│   │                                                               │
│   ├─> InitCoordinator() (coordinator.go)                         │
│   │     └─> NewPluginManager(config)                             │
│   │                                                               │
│   └─> LoadPlugins() (run.go:59)                                  │
│         └─> LoadPlugin("exampleplugin")                          │
│               │                                                   │
│               ├─> Extract config: data_dir, example_field        │
│               │                                                   │
│               ├─> Build command: exec.Command(                   │
│               │     "plugins/exec/exampleplugin/exampleplugin",  │
│               │     "/tmp/exampleplugin",                        │
│               │     "i-am-an-example-field")                     │
│               │                                                   │
│               └─> plugin.NewClient() → Spawns subprocess ────┐   │
│                                                                │   │
└────────────────────────────────────────────────────────────────┼───┘
                                                                 │
                                                                 ▼
┌─────────────────────────────────────────────────────────────────┐
│ exampleplugin subprocess (main.go)                               │
│   │                                                               │
│   ├─> Parse args: dataDir, exampleField                          │
│   ├─> Create Counter{DataDir, ExampleField}                      │
│   ├─> StartPeriodicHeartbeat() (background goroutine)            │
│   └─> plugin.Serve() with gRPC server                            │
│         └─> Ready for host connections                           │
└─────────────────────────────────────────────────────────────────┘
```

### 2. Bidirectional Communication

```
HOST (myriplane)                          PLUGIN (exampleplugin)
═════════════════                         ══════════════════════

integration.go:139-149
client.Client() ──────────────────────────> Establishes gRPC
rpcClient.Dispense("counter")               connection
        │                                           │
        └────────── Returns Counter interface ─────┘


integration.go:172-181
Initial notifier registration:

notifier := NewHostAsyncNotifier()
counter.Put("_init", 0, notifier) ──────> Put() receives call
                                             │
                                             ├─> Stores notifier
                                             │   (line 36-39)
                                             │
                                             └─> Calls notifier.Notify()
                                                       │
        ┌─── Returns response ──────────────────────┘
        │
hostnotifier.go:16-18
Notify() logs message
Returns "Notification received"


integration.go:183-195
Periodic heartbeat (every 5 seconds):

┌─> Ticker fires (5s interval)
│
├─> notifier := NewHostAsyncNotifier()
│   counter.Put("heartbeat", count, notifier) ──> Put() called
│                                                    │
│                                                    ├─> Gets counter value
│                                                    ├─> Updates: v + count
│                                                    ├─> Writes to file
│                                                    │   (kv_heartbeat)
│                                                    │
│                                                    └─> Calls notifier.Notify()
│                                                          with message
│                                                                │
│   ┌─── Response ──────────────────────────────────────────────┘
│   │
│   └─> Log: "Plugin 'exampleplugin' notification:
│             Counter 'heartbeat' updated: 189 + 1 = 190..."
│
└─> count++ (191, 192, 193...)
    Loop continues...


pluginmain/main.go:75-100
Plugin's own background heartbeat:
(Produces expected errors - notifier expires after Put())

┌─> Ticker fires (5s interval)
│
├─> Read stored notifier (from last Put() call)
│
└─> notifier.Notify() ──────────────────────X
                                             │
                                    ❌ ERROR: connection closing
                                    (Expected - notifier is stale)
```

### 3. gRPC Lifecycle

```
During Put() call:

   HOST                    BROKER                   PLUGIN
   ════                    ══════                   ══════

   Put(notifier) ────> GRPCBroker.StartStream ────> Receive notifier
                       Creates gRPC server            │
                              │                       │
                              │                       ├─> Store notifier
                              │                       │
                              │                       └─> Use notifier
   Response <──────── s.Stop() called ───────────── Return
                      (grpc.go:41)
```

**Important**: After Put() returns, the gRPC server for that notifier is STOPPED (see shared/grpc.go:41). Any attempts to use the stored notifier will fail with:
```
rpc error: code = Canceled desc = grpc: the client connection is closing
```

### 4. Configuration Flow

```
test-config.yaml                    GlobalPluginConfig               Plugin Process
────────────────                    ──────────────────               ──────────────

plugins:
  configs:                          config.Configs["exampleplugin"]
    exampleplugin:                         │
      data_dir: "/tmp/exampleplugin" ──────┼───> configMap["data_dir"]
      example_field: "i-am-field"    ──────┼───> configMap["example_field"]
                                            │
                                            │
                                            └──> Extract as args:
                                                 []string{
                                                   "/tmp/exampleplugin",
                                                   "i-am-field"
                                                 }
                                                     │
                                                     ▼
                                            exec.Command(binaryPath, args...)
                                                     │
                                                     ▼
                                            main(os.Args[1], os.Args[2])
                                                     │
                                                     ▼
                                            Counter{
                                              DataDir: "/tmp/exampleplugin",
                                              ExampleField: "i-am-field"
                                            }
```

### 5. File Structure on Disk

```
/tmp/exampleplugin/
├── kv__init         (value: 0)
└── kv_heartbeat     (value: 211, 212, 213... incrementing)

plugins/exec/exampleplugin/
└── exampleplugin    (binary built by Makefile)
```

## Key Takeaways

### ✅ Working Communication Path

- Host calls Put() every 5 seconds with a fresh notifier
- Plugin uses that notifier immediately during the Put() call
- Bidirectional communication succeeds
- Counter accumulates correctly
- Configuration values pass through correctly

### ❌ Expected Errors

- Plugin's background goroutine tries to use stale notifier references
- Notifier gRPC server is already stopped after Put() returns
- These errors are **harmless artifacts**, not bugs
- They appear in logs as:
  ```
  [DEBUG] plugin.exampleplugin: asyncNotifier.Notify: client=error
  err="rpc error: code = Canceled desc = grpc: the client connection is closing"
  ```

### 📊 Visible Evidence Plugin is Working

- Counter increments every 5 seconds: 22 → 24 → 27 → ... → 211
- Config values visible in logs: "ExampleField: i-am-an-example-field"
- Notification logs every 5 seconds: "Plugin 'exampleplugin' notification: Counter 'heartbeat' updated..."
- Host response logged: "Notification received by myriplane host"

## Implementation Files

### Core Plugin Management
- **pkg/plugin/integration.go** - Plugin loading, lifecycle management, periodic heartbeat ticker
- **pkg/plugin/coordinator.go** - Global plugin coordinator singleton
- **pkg/plugin/config.go** - Configuration parsing and validation
- **pkg/plugin/hostnotifier.go** - Host-side AsyncNotifier implementation for callbacks

### Example Plugin
- **pkg/plugin/exampleplugin/pluginmain/main.go** - Plugin binary implementation
- **pkg/plugin/exampleplugin/shared/interface.go** - Plugin interface definitions
- **pkg/plugin/exampleplugin/shared/grpc.go** - gRPC client/server implementations

### Integration Points
- **cmd/myriplane/commands/run.go:59** - Triggers plugin loading on server startup
- **Makefile** - build-plugins target for automatic plugin compilation
- **test-config.yaml** - Plugin configuration example

## References

- [HashiCorp go-plugin](https://github.com/hashicorp/go-plugin)
- [go-plugin bidirectional example](https://github.com/hashicorp/go-plugin/tree/main/examples/bidirectional)
