// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

// Package shared contains shared data between the host and plugins.
package shared

import (
	"context"

	"google.golang.org/grpc"

	"github.com/hashicorp/go-plugin"
	"github.com/myriplane/pkg/plugin/exampleplugin/proto"
)

// Handshake is a common handshake that is shared by plugin and host.
var Handshake = plugin.HandshakeConfig{
	ProtocolVersion:  1,
	MagicCookieKey:   "EXAMPLE_PLUGIN",
	MagicCookieValue: "example",
}

// PluginMap is the map of plugins we can dispense.
var PluginMap = map[string]plugin.Plugin{
	"counter": &CounterPlugin{},
}

// Counter is the interface that we're exposing as a plugin.
type Counter interface {
	Put(key string, value int64) error
	Get(key string) (int64, error)
}

// CounterWithStream extends Counter with stream capability for the host side
type CounterWithStream interface {
	Counter
	// StartStream establishes bidirectional stream for health checks and notifications
	StartStream(ctx context.Context, handler StreamHandler) (*StreamClient, error)
}

// StreamHandler handles the bidirectional stream from host perspective
type StreamHandler interface {
	// HandleReady is called when plugin sends Ready message
	HandleReady(ready *proto.Ready)
	// HandlePong is called when plugin responds to a Ping
	HandlePong(pong *proto.Pong)
	// HandleNotification is called when plugin sends async notification
	HandleNotification(notification *proto.Notification)
}

// This is the implementation of plugin.Plugin so we can serve/consume this.
// We also implement GRPCPlugin so that this plugin can be served over gRPC.
type CounterPlugin struct {
	plugin.NetRPCUnsupportedPlugin
	// Concrete implementation, written in Go. This is only used for plugins
	// that are written in Go.
	Impl Counter
	// StreamHandler handles stream events on the plugin side
	StreamHandler PluginStreamHandler
}

func (p *CounterPlugin) GRPCServer(broker *plugin.GRPCBroker, s *grpc.Server) error {
	server := &GRPCServer{
		Impl:          p.Impl,
		broker:        broker,
		streamHandler: p.StreamHandler,
	}
	proto.RegisterCounterServer(s, server)
	return nil
}

func (p *CounterPlugin) GRPCClient(ctx context.Context, broker *plugin.GRPCBroker, c *grpc.ClientConn) (interface{}, error) {
	return &GRPCClient{
		client: proto.NewCounterClient(c),
		broker: broker,
		conn:   c,
	}, nil
}

var _ plugin.GRPCPlugin = &CounterPlugin{}
