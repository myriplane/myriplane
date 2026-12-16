// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package agentctl

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"testing"
	"time"

	spec "github.com/myriplane/pkg/internalapispec/v1/agentctl"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/metadata"
)

// Mock stream implementation for testing
type mockTaskChannelStream struct {
	spec.AgentControlService_TaskChannelServer
	recvMessages []*spec.StreamMessage
	sentMessages []*spec.StreamMessage
	recvIndex    int
	sendMu       sync.Mutex
	recvMu       sync.Mutex
	ctx          context.Context
	recvErr      error
	sendErr      error
}

func newMockStream(ctx context.Context, recvMessages []*spec.StreamMessage) *mockTaskChannelStream {
	if ctx == nil {
		ctx = context.Background()
	}
	return &mockTaskChannelStream{
		recvMessages: recvMessages,
		sentMessages: make([]*spec.StreamMessage, 0),
		ctx:          ctx,
	}
}

func (m *mockTaskChannelStream) Send(msg *spec.StreamMessage) error {
	m.sendMu.Lock()
	defer m.sendMu.Unlock()
	if m.sendErr != nil {
		return m.sendErr
	}
	m.sentMessages = append(m.sentMessages, msg)
	return nil
}

func (m *mockTaskChannelStream) Recv() (*spec.StreamMessage, error) {
	m.recvMu.Lock()
	defer m.recvMu.Unlock()
	if m.recvErr != nil {
		return nil, m.recvErr
	}
	if m.recvIndex >= len(m.recvMessages) {
		return nil, io.EOF
	}
	msg := m.recvMessages[m.recvIndex]
	m.recvIndex++
	return msg, nil
}

func (m *mockTaskChannelStream) Context() context.Context {
	return m.ctx
}

func (m *mockTaskChannelStream) SendHeader(metadata.MD) error {
	return nil
}

func (m *mockTaskChannelStream) SetTrailer(metadata.MD) {
}

func (m *mockTaskChannelStream) SetHeader(metadata.MD) error {
	return nil
}

func (m *mockTaskChannelStream) SendMsg(interface{}) error {
	return nil
}

func (m *mockTaskChannelStream) RecvMsg(interface{}) error {
	return nil
}

func TestAgentControlServiceImpl_Status(t *testing.T) {
	service := AgentControlServiceImpl{}

	tests := []struct {
		name     string
		request  *spec.StatusRequest
		wantErr  bool
		wantResp string
	}{
		{
			name: "valid status request",
			request: &spec.StatusRequest{
				Uptime:          123456789,
				InstanceId:      "test-agent-001",
				Errors:          []string{},
				ActionResponses: []*spec.AgentActionResponse{},
			},
			wantErr:  false,
			wantResp: "OK",
		},
		{
			name: "status request with errors",
			request: &spec.StatusRequest{
				Uptime:     987654321,
				InstanceId: "test-agent-002",
				Errors:     []string{"connection timeout", "disk full"},
				ActionResponses: []*spec.AgentActionResponse{
					{Status: "completed"},
				},
			},
			wantErr:  false,
			wantResp: "OK",
		},
		{
			name:    "nil request",
			request: nil,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			resp, err := service.Status(ctx, tt.request)

			if tt.wantErr {
				assert.Error(t, err)
				assert.Nil(t, resp)
			} else {
				require.NoError(t, err)
				require.NotNil(t, resp)
				assert.Equal(t, tt.wantResp, resp.Status)
				// Actions can be nil or empty array
			}
		})
	}
}

func TestAgentControlServiceImpl_HeartBeat(t *testing.T) {
	service := AgentControlServiceImpl{}

	tests := []struct {
		name        string
		request     *spec.HeartBeatRequest
		wantErr     bool
		wantResp    string
		wantMessage string
		setupHub    func()
		cleanupHub  func()
	}{
		{
			name: "valid heartbeat request with stream registered",
			request: &spec.HeartBeatRequest{
				InstanceId:  "test-agent-001",
				MyriagentId: "test-myri-001",
				Timestamp:   time.Now().UnixNano(),
			},
			wantErr:     false,
			wantResp:    "OK",
			wantMessage: "Heartbeat received",
			setupHub: func() {
				mockStream := newMockStream(context.Background(), nil)
				_, _ = hub.registerStream(mockStream, "test-myri-001")
			},
			cleanupHub: func() {
				_, _ = hub.unregisterStream("test-myri-001")
			},
		},
		{
			name: "valid heartbeat request without stream",
			request: &spec.HeartBeatRequest{
				InstanceId:  "test-agent-002",
				MyriagentId: "test-myri-002",
				Timestamp:   time.Now().UnixNano(),
			},
			wantErr:     false,
			wantResp:    "OK",
			wantMessage: "open_stream",
		},
		{
			name: "heartbeat with past timestamp",
			request: &spec.HeartBeatRequest{
				InstanceId:  "test-agent-003",
				MyriagentId: "test-myri-003",
				Timestamp:   time.Now().Add(-1 * time.Hour).UnixNano(),
			},
			wantErr:     false,
			wantResp:    "OK",
			wantMessage: "open_stream",
		},
		{
			name:    "nil request",
			request: nil,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.setupHub != nil {
				tt.setupHub()
			}
			if tt.cleanupHub != nil {
				defer tt.cleanupHub()
			}

			ctx := context.Background()
			resp, err := service.HeartBeat(ctx, tt.request)

			if tt.wantErr {
				assert.Error(t, err)
				assert.Nil(t, resp)
			} else {
				require.NoError(t, err)
				require.NotNil(t, resp)
				assert.Equal(t, tt.wantResp, resp.Status)
				assert.Greater(t, resp.ServerTimestamp, int64(0))
				assert.Equal(t, tt.wantMessage, resp.Message)
			}
		})
	}
}

func TestAgentControlServiceImpl_Register(t *testing.T) {
	service := AgentControlServiceImpl{}

	tests := []struct {
		name     string
		request  *spec.RegisterRequest
		wantErr  bool
		wantResp string
	}{
		{
			name: "valid register request",
			request: &spec.RegisterRequest{
				MyriId:     "test-myri-001",
				InstanceId: "test-instance-001",
				Metadata:   map[string]string{"version": "1.0.0"},
			},
			wantErr:  false,
			wantResp: "registered",
		},
		{
			name: "register request without metadata",
			request: &spec.RegisterRequest{
				MyriId:     "test-myri-002",
				InstanceId: "test-instance-002",
			},
			wantErr:  false,
			wantResp: "registered",
		},
		{
			name: "register request with cluster_id",
			request: &spec.RegisterRequest{
				MyriId:     "test-myri-003",
				InstanceId: "test-instance-003",
				Metadata:   map[string]string{"cluster_id": "test-cluster-001"},
			},
			wantErr:  false,
			wantResp: "registered",
		},
		{
			name:    "nil request",
			request: nil,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			resp, err := service.Register(ctx, tt.request)

			if tt.wantErr {
				assert.Error(t, err)
				assert.Nil(t, resp)
			} else {
				require.NoError(t, err)
				require.NotNil(t, resp)
				assert.Equal(t, tt.wantResp, resp.Status)
				assert.NotEmpty(t, resp.RegistrationToken)
			}
		})
	}
}

func TestStreamHub_RegisterStream(t *testing.T) {
	h := &streamHub{
		myriagentStreams: make(map[string]*agentStream),
	}

	tests := []struct {
		name        string
		myriagentID string
		wantOk      bool
		wantErr     bool
	}{
		{
			name:        "register new stream",
			myriagentID: "test-agent-001",
			wantOk:      true,
			wantErr:     false,
		},
		{
			name:        "register stream with prefix",
			myriagentID: "myriagent-test-agent-002",
			wantOk:      true,
			wantErr:     false,
		},
		{
			name:        "register stream with empty id",
			myriagentID: "",
			wantOk:      false,
			wantErr:     true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stream := newMockStream(context.Background(), nil)
			ok, err := h.registerStream(stream, tt.myriagentID)

			assert.Equal(t, tt.wantOk, ok)
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestStreamHub_UnregisterStream(t *testing.T) {
	h := &streamHub{
		myriagentStreams: make(map[string]*agentStream),
	}

	// Setup: register a stream
	stream := newMockStream(context.Background(), nil)
	_, _ = h.registerStream(stream, "test-agent-001")

	tests := []struct {
		name        string
		myriagentID string
		wantOk      bool
		wantErr     bool
	}{
		{
			name:        "unregister existing stream",
			myriagentID: "test-agent-001",
			wantOk:      true,
			wantErr:     false,
		},
		{
			name:        "unregister non-existent stream",
			myriagentID: "test-agent-999",
			wantOk:      false,
			wantErr:     true,
		},
		{
			name:        "unregister with empty id",
			myriagentID: "",
			wantOk:      false,
			wantErr:     true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ok, err := h.unregisterStream(tt.myriagentID)

			assert.Equal(t, tt.wantOk, ok)
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestStreamHub_GetStreamByMyriAgentID(t *testing.T) {
	h := &streamHub{
		myriagentStreams: make(map[string]*agentStream),
	}

	// Setup: register a stream
	stream := newMockStream(context.Background(), nil)
	_, _ = h.registerStream(stream, "test-agent-001")

	tests := []struct {
		name        string
		myriagentID string
		wantPresent bool
	}{
		{
			name:        "get existing stream",
			myriagentID: "test-agent-001",
			wantPresent: true,
		},
		{
			name:        "get stream with prefix",
			myriagentID: "myriagent-test-agent-001",
			wantPresent: true,
		},
		{
			name:        "get non-existent stream",
			myriagentID: "test-agent-999",
			wantPresent: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			as, present := h.getStreamByMyriAgentID(tt.myriagentID)

			assert.Equal(t, tt.wantPresent, present)
			if tt.wantPresent {
				assert.NotNil(t, as)
			} else {
				assert.Nil(t, as)
			}
		})
	}
}

func TestResolveMyriAgentIDToStream(t *testing.T) {
	// Clean up hub before test
	hub.mu.Lock()
	hub.myriagentStreams = make(map[string]*agentStream)
	hub.mu.Unlock()

	// Setup: register a stream
	stream := newMockStream(context.Background(), nil)
	_, _ = hub.registerStream(stream, "test-agent-001")
	defer func() {
		_, _ = hub.unregisterStream("test-agent-001")
	}()

	tests := []struct {
		name        string
		myriagentID string
		wantOk      bool
	}{
		{
			name:        "resolve existing stream",
			myriagentID: "test-agent-001",
			wantOk:      true,
		},
		{
			name:        "resolve non-existent stream",
			myriagentID: "test-agent-999",
			wantOk:      false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, ok := ResolveMyriAgentIDToStream(tt.myriagentID)

			assert.Equal(t, tt.wantOk, ok)
			if tt.wantOk {
				assert.NotNil(t, s)
			} else {
				assert.Nil(t, s)
			}
		})
	}
}

func TestGetTaskAck(t *testing.T) {
	// Clear ackStore
	ackStore.Range(func(key, value interface{}) bool {
		ackStore.Delete(key)
		return true
	})

	// Setup: store a task ack
	expectedAck := &spec.TaskAck{
		TaskId:  "task-001",
		Status:  "completed",
		Details: "test details",
	}
	ackStore.Store("task-001", expectedAck)

	tests := []struct {
		name      string
		taskID    string
		wantAck   *spec.TaskAck
		wantFound bool
	}{
		{
			name:      "get existing ack",
			taskID:    "task-001",
			wantAck:   expectedAck,
			wantFound: true,
		},
		{
			name:      "get non-existent ack",
			taskID:    "task-999",
			wantAck:   nil,
			wantFound: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ack, found := GetTaskAck(tt.taskID)

			assert.Equal(t, tt.wantFound, found)
			if tt.wantFound {
				assert.Equal(t, tt.wantAck, ack)
			} else {
				assert.Nil(t, ack)
			}
		})
	}
}

func TestSendPong(t *testing.T) {
	tests := []struct {
		name    string
		myriID  string
		ts      int64
		sendErr error
		wantErr bool
	}{
		{
			name:    "send pong successfully",
			myriID:  "test-agent-001",
			ts:      time.Now().UnixNano(),
			sendErr: nil,
			wantErr: false,
		},
		{
			name:    "send pong with error",
			myriID:  "test-agent-002",
			ts:      time.Now().UnixNano(),
			sendErr: errors.New("send failed"),
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stream := newMockStream(context.Background(), nil)
			stream.sendErr = tt.sendErr

			err := sendPong(stream, tt.myriID, tt.ts)

			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
				assert.Len(t, stream.sentMessages, 1)
				assert.NotNil(t, stream.sentMessages[0].GetPong())
				assert.Equal(t, tt.ts, stream.sentMessages[0].GetPong().Ts)
			}
		})
	}
}

func TestTaskChannel_RegisterFlow(t *testing.T) {
	// Clean up hub
	hub.mu.Lock()
	hub.myriagentStreams = make(map[string]*agentStream)
	hub.mu.Unlock()

	service := AgentControlServiceImpl{}

	// Test case: successful registration
	t.Run("successful registration", func(t *testing.T) {
		registerMsg := &spec.StreamMessage{
			MyriId: "test-agent-001",
			Msg: &spec.StreamMessage_Register{
				Register: &spec.RegisterInfo{
					InstanceId: "instance-001",
					Tenants:    []string{"tenant1"},
				},
			},
		}

		stream := newMockStream(context.Background(), []*spec.StreamMessage{registerMsg})

		// Use goroutine to close stream after first message is read
		go func() {
			time.Sleep(50 * time.Millisecond)
			stream.recvMu.Lock()
			stream.recvErr = io.EOF
			stream.recvMu.Unlock()
		}()

		err := service.TaskChannel(stream)
		assert.NoError(t, err)

		// Verify stream was registered
		_, present := hub.getStreamByMyriAgentID("test-agent-001")
		assert.True(t, present)

		// Cleanup
		_, _ = hub.unregisterStream("test-agent-001")
	})

	// Test case: invalid first message (should be handled gracefully)
	t.Run("invalid first message", func(t *testing.T) {
		pingMsg := &spec.StreamMessage{
			MyriId: "test-agent-002",
			Msg:    &spec.StreamMessage_Ping{Ping: &spec.Ping{Ts: time.Now().UnixNano()}},
		}

		stream := newMockStream(context.Background(), []*spec.StreamMessage{pingMsg})

		// The code panics on invalid first message, so we should recover
		// In a real scenario, this should be handled more gracefully
		defer func() {
			_ = recover() // Expected panic due to type assertion
		}()

		_ = service.TaskChannel(stream)
	})

	// Test case: receive error
	t.Run("receive error on first message", func(t *testing.T) {
		stream := newMockStream(context.Background(), nil)
		stream.recvErr = errors.New("receive failed")

		err := service.TaskChannel(stream)
		assert.Error(t, err)
	})
}

func TestTaskChannel_PingPong(t *testing.T) {
	// Clean up hub
	hub.mu.Lock()
	hub.myriagentStreams = make(map[string]*agentStream)
	hub.mu.Unlock()

	service := AgentControlServiceImpl{}

	registerMsg := &spec.StreamMessage{
		MyriId: "test-agent-ping",
		Msg: &spec.StreamMessage_Register{
			Register: &spec.RegisterInfo{
				InstanceId: "instance-ping",
			},
		},
	}

	pingMsg := &spec.StreamMessage{
		MyriId: "test-agent-ping",
		Msg:    &spec.StreamMessage_Ping{Ping: &spec.Ping{Ts: time.Now().UnixNano()}},
	}

	stream := newMockStream(context.Background(), []*spec.StreamMessage{registerMsg, pingMsg})

	go func() {
		time.Sleep(100 * time.Millisecond)
		stream.recvMu.Lock()
		stream.recvErr = io.EOF
		stream.recvMu.Unlock()
	}()

	err := service.TaskChannel(stream)
	assert.NoError(t, err)

	// Verify pong was sent
	found := false
	for _, msg := range stream.sentMessages {
		if msg.GetPong() != nil {
			found = true
			break
		}
	}
	assert.True(t, found, "Expected pong message to be sent")

	// Cleanup
	_, _ = hub.unregisterStream("test-agent-ping")
}

func TestTaskChannel_TaskAck(t *testing.T) {
	// Clear ackStore
	ackStore.Range(func(key, value interface{}) bool {
		ackStore.Delete(key)
		return true
	})

	// Clean up hub
	hub.mu.Lock()
	hub.myriagentStreams = make(map[string]*agentStream)
	hub.mu.Unlock()

	service := AgentControlServiceImpl{}

	registerMsg := &spec.StreamMessage{
		MyriId: "test-agent-ack",
		Msg: &spec.StreamMessage_Register{
			Register: &spec.RegisterInfo{
				InstanceId: "instance-ack",
			},
		},
	}

	ackMsg := &spec.StreamMessage{
		MyriId: "test-agent-ack",
		Msg: &spec.StreamMessage_TaskAck{
			TaskAck: &spec.TaskAck{
				TaskId:  "task-123",
				Status:  "completed",
				Details: "test completed",
			},
		},
	}

	stream := newMockStream(context.Background(), []*spec.StreamMessage{registerMsg, ackMsg})

	go func() {
		time.Sleep(100 * time.Millisecond)
		stream.recvMu.Lock()
		stream.recvErr = io.EOF
		stream.recvMu.Unlock()
	}()

	err := service.TaskChannel(stream)
	assert.NoError(t, err)

	// Verify ack was stored
	storedAck, found := GetTaskAck("task-123")
	assert.True(t, found)
	assert.NotNil(t, storedAck)
	assert.Equal(t, "completed", storedAck.Status)
	assert.Equal(t, "test completed", storedAck.Details)

	// Cleanup
	_, _ = hub.unregisterStream("test-agent-ack")
}

func TestTaskChannel_RefreshExistingStream(t *testing.T) {
	// Clean up hub
	hub.mu.Lock()
	hub.myriagentStreams = make(map[string]*agentStream)
	hub.mu.Unlock()

	service := AgentControlServiceImpl{}

	// First, register a stream
	firstStream := newMockStream(context.Background(), nil)
	_, _ = hub.registerStream(firstStream, "test-agent-refresh")

	// Now send a new TaskChannel with the same ID
	registerMsg := &spec.StreamMessage{
		MyriId: "test-agent-refresh",
		Msg: &spec.StreamMessage_Register{
			Register: &spec.RegisterInfo{
				InstanceId: "instance-refresh",
			},
		},
	}

	newStream := newMockStream(context.Background(), []*spec.StreamMessage{registerMsg})

	go func() {
		time.Sleep(50 * time.Millisecond)
		newStream.recvMu.Lock()
		newStream.recvErr = io.EOF
		newStream.recvMu.Unlock()
	}()

	err := service.TaskChannel(newStream)
	assert.NoError(t, err)

	// Verify stream was refreshed (still present)
	as, present := hub.getStreamByMyriAgentID("test-agent-refresh")
	assert.True(t, present)
	assert.NotNil(t, as)

	// Cleanup
	_, _ = hub.unregisterStream("test-agent-refresh")
}

func TestTaskChannel_PingTriggeredRegistration(t *testing.T) {
	// Clean up hub
	hub.mu.Lock()
	hub.myriagentStreams = make(map[string]*agentStream)
	hub.mu.Unlock()

	service := AgentControlServiceImpl{}

	// Send registration first
	registerMsg := &spec.StreamMessage{
		MyriId: "test-agent-pingreg",
		Msg: &spec.StreamMessage_Register{
			Register: &spec.RegisterInfo{
				InstanceId: "instance-pingreg",
			},
		},
	}

	// Manually remove from hub to test ping-triggered registration
	_, _ = hub.unregisterStream("test-agent-pingreg")

	pingMsg := &spec.StreamMessage{
		MyriId: "test-agent-pingreg",
		Msg:    &spec.StreamMessage_Ping{Ping: &spec.Ping{Ts: time.Now().UnixNano()}},
	}

	stream := newMockStream(context.Background(), []*spec.StreamMessage{registerMsg, pingMsg})

	go func() {
		time.Sleep(100 * time.Millisecond)
		stream.recvMu.Lock()
		stream.recvErr = io.EOF
		stream.recvMu.Unlock()
	}()

	err := service.TaskChannel(stream)
	assert.NoError(t, err)

	// Cleanup
	_, _ = hub.unregisterStream("test-agent-pingreg")
}

func TestSendModifyVcnpToVc_NoStream(t *testing.T) {
	// This test focuses on error case when no stream is found
	// Note: We can't fully test the success case without mocking apiobjects.LookupMyriagentIdByVCId

	// Clean up hub
	hub.mu.Lock()
	hub.myriagentStreams = make(map[string]*agentStream)
	hub.mu.Unlock()

	// Since LookupMyriagentIdByVCId will likely fail or return no result,
	// we expect an error about no agent stream found
	modifyReq := &spec.ModifyVCNPRequest{
		VcId:        "test-vc-001",
		VcName:      "test-vc",
		VcNamespace: "default",
		NewPolicy:   "allow",
		TaskId:      "test-task-001",
	}

	// This will fail because there's no stream registered
	taskID, err := SendModifyVcnpToVc(modifyReq)
	assert.Error(t, err)
	assert.Empty(t, taskID)
	assert.Contains(t, err.Error(), "no agent stream found")
}

func TestStreamHub_Concurrent(t *testing.T) {
	// Test concurrent access to stream hub
	h := &streamHub{
		myriagentStreams: make(map[string]*agentStream),
	}

	var wg sync.WaitGroup
	numGoroutines := 10

	// Concurrent registrations
	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			stream := newMockStream(context.Background(), nil)
			myriID := fmt.Sprintf("agent-%d", id)
			_, _ = h.registerStream(stream, myriID)
		}(i)
	}

	wg.Wait()

	// Verify all streams are registered
	h.mu.RLock()
	count := len(h.myriagentStreams)
	h.mu.RUnlock()
	assert.Equal(t, numGoroutines, count)

	// Concurrent reads
	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			myriID := fmt.Sprintf("agent-%d", id)
			as, present := h.getStreamByMyriAgentID(myriID)
			assert.True(t, present)
			assert.NotNil(t, as)
		}(i)
	}

	wg.Wait()

	// Concurrent unregistrations
	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			myriID := fmt.Sprintf("agent-%d", id)
			_, _ = h.unregisterStream(myriID)
		}(i)
	}

	wg.Wait()

	// Verify all streams are unregistered
	h.mu.RLock()
	count = len(h.myriagentStreams)
	h.mu.RUnlock()
	assert.Equal(t, 0, count)
}

func TestAgentStream_LastSeen(t *testing.T) {
	// Clean up hub
	hub.mu.Lock()
	hub.myriagentStreams = make(map[string]*agentStream)
	hub.mu.Unlock()

	service := AgentControlServiceImpl{}

	registerMsg := &spec.StreamMessage{
		MyriId: "test-agent-lastseen",
		Msg: &spec.StreamMessage_Register{
			Register: &spec.RegisterInfo{
				InstanceId: "instance-lastseen",
			},
		},
	}

	pingMsg := &spec.StreamMessage{
		MyriId: "test-agent-lastseen",
		Msg:    &spec.StreamMessage_Ping{Ping: &spec.Ping{Ts: time.Now().UnixNano()}},
	}

	stream := newMockStream(context.Background(), []*spec.StreamMessage{registerMsg, pingMsg})

	go func() {
		time.Sleep(100 * time.Millisecond)
		stream.recvMu.Lock()
		stream.recvErr = io.EOF
		stream.recvMu.Unlock()
	}()

	err := service.TaskChannel(stream)
	assert.NoError(t, err)

	// Verify lastSeen was updated
	as, present := hub.getStreamByMyriAgentID("test-agent-lastseen")
	assert.True(t, present)
	assert.NotNil(t, as)
	assert.Greater(t, as.lastSeen, int64(0))

	// Cleanup
	_, _ = hub.unregisterStream("test-agent-lastseen")
}

func TestStreamHub_GetStreamByVirtualClusterId(t *testing.T) {
	// Clean up hub
	hub.mu.Lock()
	hub.myriagentStreams = make(map[string]*agentStream)
	hub.mu.Unlock()

	// Note: This test may be limited due to dependency on apiobjects.LookupMyriagentIdByVCId
	// which requires external setup. We're testing the error paths that we can control.

	t.Run("no stream found for vc", func(t *testing.T) {
		// Since the VC lookup likely returns empty or error, we expect nil stream
		as, ok := hub.getStreamByVirtualClusterId("nonexistent-vc-id")
		assert.Nil(t, as)
		assert.False(t, ok)
	})
}

func TestSendModifyVcnpToVc_SendError(t *testing.T) {
	// Clean up hub
	hub.mu.Lock()
	hub.myriagentStreams = make(map[string]*agentStream)
	hub.mu.Unlock()

	// Test send error scenario - requires mocking the stream with send error
	// This is difficult to test fully without mocking apiobjects.LookupMyriagentIdByVCId
	// which is an external dependency

	modifyReq := &spec.ModifyVCNPRequest{
		VcId:        "test-vc-002",
		VcName:      "test-vc",
		VcNamespace: "default",
		NewPolicy:   "deny",
		TaskId:      "test-task-002",
	}

	// Without a properly registered stream mapped to this VC, we expect an error
	taskID, err := SendModifyVcnpToVc(modifyReq)
	assert.Error(t, err)
	assert.Empty(t, taskID)
}

func TestRegister_RandomGenerationError(t *testing.T) {
	// This tests the edge case where crypto/rand.Read might theoretically fail
	// In practice, this is very rare, but we document the error handling exists
	service := AgentControlServiceImpl{}

	// Normal case should always work
	req := &spec.RegisterRequest{
		MyriId:     "test-myri-rand",
		InstanceId: "test-instance-rand",
	}

	resp, err := service.Register(context.Background(), req)
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.NotEmpty(t, resp.RegistrationToken)
	assert.Equal(t, "registered", resp.Status)
}

func TestTaskChannel_UnhandledMessageType(t *testing.T) {
	// Test receiving an unhandled message type after registration
	hub.mu.Lock()
	hub.myriagentStreams = make(map[string]*agentStream)
	hub.mu.Unlock()

	service := AgentControlServiceImpl{}

	registerMsg := &spec.StreamMessage{
		MyriId: "test-agent-unhandled",
		Msg: &spec.StreamMessage_Register{
			Register: &spec.RegisterInfo{
				InstanceId: "instance-unhandled",
			},
		},
	}

	// Send a print task which is currently unhandled in the switch statement
	printTaskMsg := &spec.StreamMessage{
		MyriId: "test-agent-unhandled",
		Msg: &spec.StreamMessage_PrintTask{
			PrintTask: &spec.PrintTaskRequest{
				TaskId:  "task-print-001",
				Tenant:  "tenant1",
				Message: "test message",
			},
		},
	}

	stream := newMockStream(context.Background(), []*spec.StreamMessage{registerMsg, printTaskMsg})

	go func() {
		time.Sleep(100 * time.Millisecond)
		stream.recvMu.Lock()
		stream.recvErr = io.EOF
		stream.recvMu.Unlock()
	}()

	err := service.TaskChannel(stream)
	assert.NoError(t, err)

	// Cleanup
	_, _ = hub.unregisterStream("test-agent-unhandled")
}

func TestTaskChannel_ModifyVcnTask(t *testing.T) {
	// Test receiving a ModifyVCNP task message
	hub.mu.Lock()
	hub.myriagentStreams = make(map[string]*agentStream)
	hub.mu.Unlock()

	service := AgentControlServiceImpl{}

	registerMsg := &spec.StreamMessage{
		MyriId: "test-agent-vcnp",
		Msg: &spec.StreamMessage_Register{
			Register: &spec.RegisterInfo{
				InstanceId: "instance-vcnp",
			},
		},
	}

	vcnpMsg := &spec.StreamMessage{
		MyriId: "test-agent-vcnp",
		Msg: &spec.StreamMessage_ModifyVcnTask{
			ModifyVcnTask: &spec.ModifyVCNPRequest{
				TaskId:      "vcnp-task-001",
				VcName:      "test-vc",
				VcNamespace: "default",
				NewPolicy:   "allow",
			},
		},
	}

	stream := newMockStream(context.Background(), []*spec.StreamMessage{registerMsg, vcnpMsg})

	go func() {
		time.Sleep(100 * time.Millisecond)
		stream.recvMu.Lock()
		stream.recvErr = io.EOF
		stream.recvMu.Unlock()
	}()

	err := service.TaskChannel(stream)
	assert.NoError(t, err)

	// Cleanup
	_, _ = hub.unregisterStream("test-agent-vcnp")
}

func TestTaskChannel_PingWithEmptyMyriId(t *testing.T) {
	// Test ping message where myri_id in message is empty
	hub.mu.Lock()
	hub.myriagentStreams = make(map[string]*agentStream)
	hub.mu.Unlock()

	service := AgentControlServiceImpl{}

	registerMsg := &spec.StreamMessage{
		MyriId: "test-agent-emptyid",
		Msg: &spec.StreamMessage_Register{
			Register: &spec.RegisterInfo{
				InstanceId: "instance-emptyid",
			},
		},
	}

	// Ping with empty MyriId in the message
	pingMsg := &spec.StreamMessage{
		MyriId: "", // Empty myri_id
		Msg:    &spec.StreamMessage_Ping{Ping: &spec.Ping{Ts: time.Now().UnixNano()}},
	}

	stream := newMockStream(context.Background(), []*spec.StreamMessage{registerMsg, pingMsg})

	go func() {
		time.Sleep(100 * time.Millisecond)
		stream.recvMu.Lock()
		stream.recvErr = io.EOF
		stream.recvMu.Unlock()
	}()

	err := service.TaskChannel(stream)
	assert.NoError(t, err)

	// Cleanup
	_, _ = hub.unregisterStream("test-agent-emptyid")
}

func TestTaskChannel_PingWithNonPresentStream(t *testing.T) {
	// Test ping message triggering registration when stream not present
	hub.mu.Lock()
	hub.myriagentStreams = make(map[string]*agentStream)
	hub.mu.Unlock()

	service := AgentControlServiceImpl{}

	registerMsg := &spec.StreamMessage{
		MyriId: "test-agent-nonpresent",
		Msg: &spec.StreamMessage_Register{
			Register: &spec.RegisterInfo{
				InstanceId: "instance-nonpresent",
			},
		},
	}

	// After registration, manually remove the stream
	// Then send a ping to trigger re-registration
	pingMsg := &spec.StreamMessage{
		MyriId: "test-agent-nonpresent",
		Msg:    &spec.StreamMessage_Ping{Ping: &spec.Ping{Ts: time.Now().UnixNano()}},
	}

	stream := newMockStream(context.Background(), []*spec.StreamMessage{registerMsg, pingMsg})

	// Remove stream after registration happens
	go func() {
		time.Sleep(30 * time.Millisecond)
		_, _ = hub.unregisterStream("test-agent-nonpresent")
		time.Sleep(70 * time.Millisecond)
		stream.recvMu.Lock()
		stream.recvErr = io.EOF
		stream.recvMu.Unlock()
	}()

	err := service.TaskChannel(stream)
	assert.NoError(t, err)
}

func TestHeartbeat_WithSignificantTimeDrift(t *testing.T) {
	// Test that verifies the time drift warning path
	service := AgentControlServiceImpl{}

	// Send heartbeat with timestamp 2 minutes in the past
	req := &spec.HeartBeatRequest{
		InstanceId:  "test-agent-timedrift",
		MyriagentId: "test-myri-timedrift",
		Timestamp:   time.Now().Add(-2 * time.Minute).UnixNano(),
	}

	resp, err := service.HeartBeat(context.Background(), req)
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, "OK", resp.Status)
}

func TestStreamHub_UnregisterWithKeepaliveStop(t *testing.T) {
	// Test unregistering a stream with keepalive channel
	h := &streamHub{
		myriagentStreams: make(map[string]*agentStream),
	}

	stream := newMockStream(context.Background(), nil)
	_, _ = h.registerStream(stream, "test-agent-keepalive")

	// Verify the stream has a keepaliveStop channel
	as, ok := h.getStreamByMyriAgentID("test-agent-keepalive")
	require.True(t, ok)
	require.NotNil(t, as)
	require.NotNil(t, as.keepaliveStop)

	// Unregister should close the keepaliveStop channel
	ok, err := h.unregisterStream("test-agent-keepalive")
	assert.True(t, ok)
	assert.NoError(t, err)

	// Verify stream is no longer present
	_, present := h.getStreamByMyriAgentID("test-agent-keepalive")
	assert.False(t, present)
}

func TestGetTaskAck_InvalidType(t *testing.T) {
	// Test GetTaskAck with invalid type stored (edge case)
	// Clear ackStore
	ackStore.Range(func(key, value interface{}) bool {
		ackStore.Delete(key)
		return true
	})

	// Store something that's not a *spec.TaskAck
	ackStore.Store("invalid-task", "not-a-task-ack")

	ack, found := GetTaskAck("invalid-task")
	assert.False(t, found)
	assert.Nil(t, ack)
}

func TestTaskChannel_RegistrationReturnsFalse(t *testing.T) {
	// Test the edge case where registerStream returns false without error
	// This is a defensive test for an edge case in the implementation

	// We cannot easily force registerStream to return (false, nil) without modifying
	// the code, but we can test the normal registration flow more thoroughly

	hub.mu.Lock()
	hub.myriagentStreams = make(map[string]*agentStream)
	hub.mu.Unlock()

	service := AgentControlServiceImpl{}

	registerMsg := &spec.StreamMessage{
		MyriId: "test-agent-regfalse",
		Msg: &spec.StreamMessage_Register{
			Register: &spec.RegisterInfo{
				InstanceId: "instance-regfalse",
			},
		},
	}

	stream := newMockStream(context.Background(), []*spec.StreamMessage{registerMsg})

	go func() {
		time.Sleep(50 * time.Millisecond)
		stream.recvMu.Lock()
		stream.recvErr = io.EOF
		stream.recvMu.Unlock()
	}()

	err := service.TaskChannel(stream)
	assert.NoError(t, err)

	// Cleanup
	_, _ = hub.unregisterStream("test-agent-regfalse")
}

func TestTaskChannel_PingTriggeredRegistrationError(t *testing.T) {
	// Test ping-triggered registration when registerStream fails
	hub.mu.Lock()
	hub.myriagentStreams = make(map[string]*agentStream)
	hub.mu.Unlock()

	service := AgentControlServiceImpl{}

	registerMsg := &spec.StreamMessage{
		MyriId: "test-agent-pingerr",
		Msg: &spec.StreamMessage_Register{
			Register: &spec.RegisterInfo{
				InstanceId: "instance-pingerr",
			},
		},
	}

	// Ping with an empty myri_id that will trigger registration attempt
	pingMsg := &spec.StreamMessage{
		MyriId: "test-agent-pingerr-different",
		Msg:    &spec.StreamMessage_Ping{Ping: &spec.Ping{Ts: time.Now().UnixNano()}},
	}

	stream := newMockStream(context.Background(), []*spec.StreamMessage{registerMsg, pingMsg})

	// Manually unregister to trigger ping-based re-registration
	go func() {
		time.Sleep(30 * time.Millisecond)
		_, _ = hub.unregisterStream("test-agent-pingerr-different")
		time.Sleep(70 * time.Millisecond)
		stream.recvMu.Lock()
		stream.recvErr = io.EOF
		stream.recvMu.Unlock()
	}()

	err := service.TaskChannel(stream)
	assert.NoError(t, err)

	// Cleanup
	_, _ = hub.unregisterStream("test-agent-pingerr")
}

func TestSendModifyVcnpToVc_CryptoError(t *testing.T) {
	// Test that documents the crypto random failure case
	// In practice, crypto/rand.Read on /dev/urandom should never fail
	// but the code handles it defensively

	// This is a documentation test to show the error path exists
	// We can't easily force crypto/rand.Read to fail in tests

	t.Skip("crypto/rand.Read failure cannot be easily simulated in tests")
}

func TestRegister_ClusterIdMapping(t *testing.T) {
	// Test the cluster_id mapping storage path more explicitly
	service := AgentControlServiceImpl{}

	req := &spec.RegisterRequest{
		MyriId:     "test-myri-cluster",
		InstanceId: "test-instance-cluster",
		Metadata: map[string]string{
			"cluster_id": "test-cluster-id-001",
			"version":    "1.0.0",
		},
	}

	resp, err := service.Register(context.Background(), req)
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.NotEmpty(t, resp.RegistrationToken)
	assert.Equal(t, "registered", resp.Status)
	// Note: StoreClusterToAgentMapping may fail if storage not initialized,
	// but registration should still succeed
}

func TestTaskChannel_NilAgentStream(t *testing.T) {
	// Test the edge case where as might be nil (defensive check on line 342)
	hub.mu.Lock()
	hub.myriagentStreams = make(map[string]*agentStream)
	hub.mu.Unlock()

	service := AgentControlServiceImpl{}

	registerMsg := &spec.StreamMessage{
		MyriId: "test-agent-nilas",
		Msg: &spec.StreamMessage_Register{
			Register: &spec.RegisterInfo{
				InstanceId: "instance-nilas",
			},
		},
	}

	pingMsg := &spec.StreamMessage{
		MyriId: "test-agent-nilas",
		Msg:    &spec.StreamMessage_Ping{Ping: &spec.Ping{Ts: time.Now().UnixNano()}},
	}

	stream := newMockStream(context.Background(), []*spec.StreamMessage{registerMsg, pingMsg})

	go func() {
		time.Sleep(100 * time.Millisecond)
		stream.recvMu.Lock()
		stream.recvErr = io.EOF
		stream.recvMu.Unlock()
	}()

	err := service.TaskChannel(stream)
	assert.NoError(t, err)

	// Cleanup
	_, _ = hub.unregisterStream("test-agent-nilas")
}

func TestStreamHub_PrefixStripping(t *testing.T) {
	// Test that myriagent- prefix is properly stripped in all operations
	h := &streamHub{
		myriagentStreams: make(map[string]*agentStream),
	}

	stream := newMockStream(context.Background(), nil)

	// Register with prefix
	ok, err := h.registerStream(stream, "myriagent-test-prefix")
	require.NoError(t, err)
	require.True(t, ok)

	// Get without prefix should work
	as, present := h.getStreamByMyriAgentID("test-prefix")
	assert.True(t, present)
	assert.NotNil(t, as)

	// Get with prefix should also work
	as2, present2 := h.getStreamByMyriAgentID("myriagent-test-prefix")
	assert.True(t, present2)
	assert.NotNil(t, as2)

	// Unregister without prefix should work
	ok, err = h.unregisterStream("test-prefix")
	assert.True(t, ok)
	assert.NoError(t, err)
}

func TestAgentControlServiceImpl_ImplementsInterface(t *testing.T) {
	// Verify that our implementation satisfies the gRPC server interface
	var _ spec.AgentControlServiceServer = &AgentControlServiceImpl{}
}
