// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	hclog "github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-plugin"
	"github.com/myriplane/pkg/plugin/exampleplugin/shared"
)

const PluginVersion = "1.0.0"

// Counter is the plugin implementation
type Counter struct {
	DataDir      string
	ExampleField string
	logger       hclog.Logger
}

type data struct {
	Value int64
}

func (k *Counter) Put(key string, value int64) error {
	v, _ := k.Get(key)

	// Calculate new value
	r := v + value

	k.logger.Debug("Put", "key", key, "old", v, "delta", value, "new", r)

	buf, err := json.Marshal(&data{r})
	if err != nil {
		return err
	}

	filePath := filepath.Join(k.DataDir, "kv_"+key)
	return os.WriteFile(filePath, buf, 0644)
}

func (k *Counter) Get(key string) (int64, error) {
	filePath := filepath.Join(k.DataDir, "kv_"+key)
	dataRaw, err := os.ReadFile(filePath)
	if err != nil {
		return 0, err
	}

	data := &data{}
	err = json.Unmarshal(dataRaw, data)
	if err != nil {
		return 0, err
	}

	return data.Value, nil
}

// PluginStreamHandler implements the stream handler for the plugin
type PluginStreamHandler struct {
	pluginName   string
	exampleField string
	sender       shared.PluginMessageSender
	logger       hclog.Logger
}

// OnConnected is called when the stream is established
func (h *PluginStreamHandler) OnConnected(sender shared.PluginMessageSender) {
	h.sender = sender
	h.logger.Info("Stream connected, sending Ready message")
	if err := sender.SendReady(h.pluginName, PluginVersion); err != nil {
		h.logger.Error("Failed to send Ready", "error", err)
	}
}

// OnPing is called when host sends a ping
func (h *PluginStreamHandler) OnPing(id string) string {
	h.logger.Debug("Received ping", "id", id)
	return id // Echo back the same ID (pong is sent automatically by grpc layer)
}

// SendNotification sends an async notification to the host
func (h *PluginStreamHandler) SendNotification(key, message string) error {
	if h.sender == nil {
		return fmt.Errorf("stream not connected")
	}
	return h.sender.SendNotification(key, message)
}

// Verify PluginStreamHandler implements the interface
var _ shared.PluginStreamHandler = (*PluginStreamHandler)(nil)

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintf(os.Stderr, "Usage: %s <data_directory> <example_field>\n", os.Args[0])
		os.Exit(1)
	}

	dataDir := filepath.Clean(os.Args[1])
	exampleField := os.Args[2]

	// Ensure data directory exists
	if err := os.MkdirAll(dataDir, 0755); err != nil { // #nosec G703 -- data dir comes from operator-provided plugin configuration
		fmt.Fprintf(os.Stderr, "Failed to create data directory: %v\n", err)
		os.Exit(1)
	}

	// Create hclog logger for go-plugin compatibility
	// go-plugin uses hclog and expects specific stderr format during handshake
	logger := hclog.New(&hclog.LoggerOptions{
		Name:   "exampleplugin",
		Output: os.Stderr,
		Level:  hclog.Debug,
	})

	// Create the counter implementation
	counter := &Counter{
		DataDir:      dataDir,
		ExampleField: exampleField,
		logger:       logger,
	}

	// Create stream handler
	streamHandler := &PluginStreamHandler{
		pluginName:   "exampleplugin",
		exampleField: exampleField,
		logger:       logger,
	}

	// Note: Don't log before plugin.Serve() as it interferes with go-plugin handshake
	// Logging after Serve() is started is safe

	plugin.Serve(&plugin.ServeConfig{
		HandshakeConfig: shared.Handshake,
		Plugins: map[string]plugin.Plugin{
			"counter": &shared.CounterPlugin{
				Impl:          counter,
				StreamHandler: streamHandler,
			},
		},
		GRPCServer: plugin.DefaultGRPCServer,
		Logger:     logger,
	})
}
