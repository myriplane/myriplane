// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

package shared

import (
	"context"
	"io"
	"sync"

	plugin "github.com/hashicorp/go-plugin"
	"github.com/myriplane/pkg/plugin/exampleplugin/proto"
	"google.golang.org/grpc"

	loglib "github.com/myriplane/log"
)

var log *loglib.TaggedLogger

func init() {
	log = loglib.GetTaggedLogger("PLUGIN-GRPC", "Plugin gRPC layer")
}

// GRPCClient is an implementation of Counter that talks over RPC.
// This is used by the host (myriplane) to call into the plugin.
type GRPCClient struct {
	broker *plugin.GRPCBroker
	client proto.CounterClient
	conn   *grpc.ClientConn
}

func (m *GRPCClient) Put(key string, value int64) error {
	_, err := m.client.Put(context.Background(), &proto.PutRequest{
		Key:   key,
		Value: value,
	})
	return err
}

func (m *GRPCClient) Get(key string) (int64, error) {
	resp, err := m.client.Get(context.Background(), &proto.GetRequest{
		Key: key,
	})
	if err != nil {
		return 0, err
	}
	return resp.Value, nil
}

// StartStream establishes the bidirectional stream with the plugin.
// Returns a StreamClient that can be used to send pings and receive messages.
func (m *GRPCClient) StartStream(ctx context.Context, handler StreamHandler) (*StreamClient, error) {
	stream, err := m.client.Stream(ctx)
	if err != nil {
		return nil, err
	}

	sc := &StreamClient{
		stream:     stream,
		handler:    handler,
		stopCh:     make(chan struct{}),
		sendMu:     sync.Mutex{},
		pendingMu:  sync.Mutex{},
		pendingIds: make(map[string]chan struct{}),
	}

	// Start goroutine to receive messages from plugin
	go sc.receiveLoop()

	return sc, nil
}

// StreamClient manages the bidirectional stream from host side
type StreamClient struct {
	stream     proto.Counter_StreamClient
	handler    StreamHandler
	stopCh     chan struct{}
	sendMu     sync.Mutex
	pendingMu  sync.Mutex
	pendingIds map[string]chan struct{} // Tracks pending ping IDs waiting for pong
}

// SendPing sends a ping to the plugin and returns a channel that will be closed when pong is received
func (sc *StreamClient) SendPing(id string) (chan struct{}, error) {
	sc.sendMu.Lock()
	defer sc.sendMu.Unlock()

	// Register pending ping
	pongCh := make(chan struct{})
	sc.pendingMu.Lock()
	sc.pendingIds[id] = pongCh
	sc.pendingMu.Unlock()

	log.Debugf("Sending ping with id: %s", id)

	err := sc.stream.Send(&proto.HostMessage{
		Payload: &proto.HostMessage_Ping{
			Ping: &proto.Ping{Id: id},
		},
	})
	if err != nil {
		sc.pendingMu.Lock()
		delete(sc.pendingIds, id)
		sc.pendingMu.Unlock()
		return nil, err
	}

	return pongCh, nil
}

// receiveLoop receives messages from the plugin and dispatches to handler
func (sc *StreamClient) receiveLoop() {
	for {
		select {
		case <-sc.stopCh:
			return
		default:
		}

		msg, err := sc.stream.Recv()
		if err == io.EOF {
			log.Infof("Plugin stream closed")
			return
		}
		if err != nil {
			log.Errorf("Error receiving from plugin stream: %v", err)
			return
		}

		switch payload := msg.Payload.(type) {
		case *proto.PluginMessage_Ready:
			log.Infof("Plugin ready: %s v%s", payload.Ready.PluginName, payload.Ready.Version)
			if sc.handler != nil {
				sc.handler.HandleReady(payload.Ready)
			}
		case *proto.PluginMessage_Pong:
			log.Debugf("Received pong for id: %s", payload.Pong.Id)
			sc.pendingMu.Lock()
			if ch, ok := sc.pendingIds[payload.Pong.Id]; ok {
				close(ch)
				delete(sc.pendingIds, payload.Pong.Id)
			}
			sc.pendingMu.Unlock()
			if sc.handler != nil {
				sc.handler.HandlePong(payload.Pong)
			}
		case *proto.PluginMessage_Notification:
			log.Debugf("Received notification: key=%s msg=%s", payload.Notification.Key, payload.Notification.Message)
			if sc.handler != nil {
				sc.handler.HandleNotification(payload.Notification)
			}
		}
	}
}

// Stop closes the stream
func (sc *StreamClient) Stop() {
	close(sc.stopCh)
	if err := sc.stream.CloseSend(); err != nil {
		log.Warnf("Error closing stream: %v", err)
	}
}

// GRPCServer is the gRPC server that the plugin hosts.
// It implements the Counter service and handles calls from the host.
type GRPCServer struct {
	proto.UnimplementedCounterServer
	Impl          Counter
	broker        *plugin.GRPCBroker
	streamHandler PluginStreamHandler
}

// SetStreamHandler sets the handler for stream events
func (m *GRPCServer) SetStreamHandler(handler PluginStreamHandler) {
	m.streamHandler = handler
}

func (m *GRPCServer) Put(ctx context.Context, req *proto.PutRequest) (*proto.Empty, error) {
	return &proto.Empty{}, m.Impl.Put(req.Key, req.Value)
}

func (m *GRPCServer) Get(ctx context.Context, req *proto.GetRequest) (*proto.GetResponse, error) {
	v, err := m.Impl.Get(req.Key)
	return &proto.GetResponse{Value: v}, err
}

// PluginStreamHandler is implemented by the plugin to handle stream events
type PluginStreamHandler interface {
	// OnPing is called when host sends a ping, must return the same ID
	OnPing(id string) string
	// OnConnected is called when stream is established, plugin should send Ready
	OnConnected(sender PluginMessageSender)
}

// PluginMessageSender allows plugin to send messages to host
type PluginMessageSender interface {
	SendReady(pluginName, version string) error
	SendNotification(key, message string) error
}

// streamSender implements PluginMessageSender
type streamSender struct {
	stream proto.Counter_StreamServer
	mu     sync.Mutex
}

func (s *streamSender) SendReady(pluginName, version string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stream.Send(&proto.PluginMessage{
		Payload: &proto.PluginMessage_Ready{
			Ready: &proto.Ready{
				PluginName: pluginName,
				Version:    version,
			},
		},
	})
}

func (s *streamSender) SendNotification(key, message string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stream.Send(&proto.PluginMessage{
		Payload: &proto.PluginMessage_Notification{
			Notification: &proto.Notification{
				Key:     key,
				Message: message,
			},
		},
	})
}

func (s *streamSender) sendPong(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stream.Send(&proto.PluginMessage{
		Payload: &proto.PluginMessage_Pong{
			Pong: &proto.Pong{Id: id},
		},
	})
}

// Stream implements the bidirectional streaming RPC
func (m *GRPCServer) Stream(stream proto.Counter_StreamServer) error {
	log.Infof("Stream connected from host")

	sender := &streamSender{stream: stream}

	// Notify handler that we're connected (so it can send Ready)
	if m.streamHandler != nil {
		m.streamHandler.OnConnected(sender)
	}

	// Listen for messages from host
	for {
		msg, err := stream.Recv()
		if err == io.EOF {
			log.Infof("Host closed stream")
			return nil
		}
		if err != nil {
			log.Errorf("Error receiving from host: %v", err)
			return err
		}

		switch payload := msg.Payload.(type) {
		case *proto.HostMessage_Ping:
			log.Debugf("Received ping with id: %s", payload.Ping.Id)
			// Respond with pong
			if err := sender.sendPong(payload.Ping.Id); err != nil {
				log.Errorf("Failed to send pong: %v", err)
				return err
			}
			// Also notify handler
			if m.streamHandler != nil {
				m.streamHandler.OnPing(payload.Ping.Id)
			}
		}
	}
}
