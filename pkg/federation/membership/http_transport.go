// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package membership

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/hashicorp/raft"
)

// HTTPTransport implements raft.Transport over HTTP/HTTPS.
// This allows Raft communication to go through the unified HTTPS server
// without requiring additional ports.
type HTTPTransport struct {
	localAddr     raft.ServerAddress
	localID       raft.ServerID
	httpClient    *http.Client
	consumeCh     chan raft.RPC
	heartbeatFn   func(raft.RPC)
	heartbeatFnMu sync.Mutex

	// memberLookup maps ServerID to HTTPS endpoint URL
	memberLookup func(raft.ServerID) string

	// shutdown
	shutdownCh chan struct{}
	shutdown   bool
	shutdownMu sync.Mutex
}

// HTTPTransportConfig configures the HTTP transport.
type HTTPTransportConfig struct {
	LocalAddr    raft.ServerAddress
	LocalID      raft.ServerID
	HTTPClient   *http.Client
	MemberLookup func(raft.ServerID) string
}

// NewHTTPTransport creates a new HTTP-based Raft transport.
func NewHTTPTransport(config HTTPTransportConfig) *HTTPTransport {
	client := config.HTTPClient
	if client == nil {
		client = &http.Client{
			Timeout: 30 * time.Second,
		}
	}

	return &HTTPTransport{
		localAddr:    config.LocalAddr,
		localID:      config.LocalID,
		httpClient:   client,
		consumeCh:    make(chan raft.RPC),
		memberLookup: config.MemberLookup,
		shutdownCh:   make(chan struct{}),
	}
}

// Consumer returns a channel for consuming RPC requests.
func (t *HTTPTransport) Consumer() <-chan raft.RPC {
	return t.consumeCh
}

// LocalAddr returns the local address.
func (t *HTTPTransport) LocalAddr() raft.ServerAddress {
	return t.localAddr
}

// AppendEntriesPipeline returns an interface for pipelining AppendEntries.
// We don't support pipelining over HTTP, so we return an error.
func (t *HTTPTransport) AppendEntriesPipeline(id raft.ServerID, target raft.ServerAddress) (raft.AppendPipeline, error) {
	return nil, raft.ErrPipelineReplicationNotSupported
}

// AppendEntries sends an AppendEntries RPC to the target server.
func (t *HTTPTransport) AppendEntries(id raft.ServerID, target raft.ServerAddress, args *raft.AppendEntriesRequest, resp *raft.AppendEntriesResponse) error {
	return t.sendRPC(id, "AppendEntries", args, resp)
}

// RequestVote sends a RequestVote RPC to the target server.
func (t *HTTPTransport) RequestVote(id raft.ServerID, target raft.ServerAddress, args *raft.RequestVoteRequest, resp *raft.RequestVoteResponse) error {
	return t.sendRPC(id, "RequestVote", args, resp)
}

// InstallSnapshot sends an InstallSnapshot RPC to the target server.
func (t *HTTPTransport) InstallSnapshot(id raft.ServerID, target raft.ServerAddress, args *raft.InstallSnapshotRequest, resp *raft.InstallSnapshotResponse, data io.Reader) error {
	// Read all snapshot data
	snapshotData, err := io.ReadAll(data)
	if err != nil {
		return fmt.Errorf("failed to read snapshot data: %w", err)
	}

	// Create a wrapper that includes the snapshot data
	wrapper := &installSnapshotWrapper{
		Request: args,
		Data:    snapshotData,
	}

	return t.sendRPC(id, "InstallSnapshot", wrapper, resp)
}

// TimeoutNow sends a TimeoutNow RPC to the target server.
func (t *HTTPTransport) TimeoutNow(id raft.ServerID, target raft.ServerAddress, args *raft.TimeoutNowRequest, resp *raft.TimeoutNowResponse) error {
	return t.sendRPC(id, "TimeoutNow", args, resp)
}

// EncodePeer encodes a peer address for storage.
func (t *HTTPTransport) EncodePeer(id raft.ServerID, addr raft.ServerAddress) []byte {
	return []byte(addr)
}

// DecodePeer decodes a peer address from storage.
func (t *HTTPTransport) DecodePeer(p []byte) raft.ServerAddress {
	return raft.ServerAddress(p)
}

// SetHeartbeatHandler sets a callback for heartbeat RPCs.
func (t *HTTPTransport) SetHeartbeatHandler(cb func(rpc raft.RPC)) {
	t.heartbeatFnMu.Lock()
	defer t.heartbeatFnMu.Unlock()
	t.heartbeatFn = cb
}

// Close shuts down the transport.
func (t *HTTPTransport) Close() error {
	t.shutdownMu.Lock()
	defer t.shutdownMu.Unlock()

	if t.shutdown {
		return nil
	}

	t.shutdown = true
	close(t.shutdownCh)
	return nil
}

// rpcRequest wraps an RPC for HTTP transport.
type rpcRequest struct {
	Method string          `json:"method"`
	Data   json.RawMessage `json:"data"`
}

// rpcResponse wraps an RPC response.
type rpcResponse struct {
	Data  json.RawMessage `json:"data,omitempty"`
	Error string          `json:"error,omitempty"`
}

// installSnapshotWrapper includes snapshot data with the request.
type installSnapshotWrapper struct {
	Request *raft.InstallSnapshotRequest `json:"request"`
	Data    []byte                       `json:"data"`
}

// sendRPC sends an RPC to the target server via HTTP POST.
func (t *HTTPTransport) sendRPC(id raft.ServerID, method string, args interface{}, resp interface{}) error {
	endpoint := t.memberLookup(id)
	if endpoint == "" {
		return fmt.Errorf("no endpoint found for member %s", id)
	}

	// Serialize the request
	argsData, err := json.Marshal(args)
	if err != nil {
		return fmt.Errorf("failed to marshal args: %w", err)
	}

	req := rpcRequest{
		Method: method,
		Data:   argsData,
	}

	reqBody, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("failed to marshal request: %w", err)
	}

	// Send HTTP POST
	url := endpoint + "/federation/v1/raft/rpc"
	httpReq, err := http.NewRequestWithContext(context.Background(), "POST", url, bytes.NewReader(reqBody))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("X-Raft-Method", method)

	httpResp, err := t.httpClient.Do(httpReq)
	if err != nil {
		return fmt.Errorf("HTTP request failed: %w", err)
	}
	defer func() { _ = httpResp.Body.Close() }()

	if httpResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(httpResp.Body)
		return fmt.Errorf("HTTP error %d: %s", httpResp.StatusCode, string(body))
	}

	// Decode response
	var rpcResp rpcResponse
	if err := json.NewDecoder(httpResp.Body).Decode(&rpcResp); err != nil {
		return fmt.Errorf("failed to decode response: %w", err)
	}

	if rpcResp.Error != "" {
		return fmt.Errorf("RPC error: %s", rpcResp.Error)
	}

	// Unmarshal the response data
	if err := json.Unmarshal(rpcResp.Data, resp); err != nil {
		return fmt.Errorf("failed to unmarshal response: %w", err)
	}

	return nil
}

// HandleRPC handles incoming Raft RPCs from HTTP requests.
// This should be called by the HTTP server when receiving requests at /federation/v1/raft/rpc
func (t *HTTPTransport) HandleRPC(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req rpcRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("failed to decode request: %v", err), http.StatusBadRequest)
		return
	}

	// Create a response channel
	respCh := make(chan raft.RPCResponse, 1)

	// Dispatch based on method
	var rpc raft.RPC
	switch req.Method {
	case "AppendEntries":
		var args raft.AppendEntriesRequest
		if err := json.Unmarshal(req.Data, &args); err != nil {
			http.Error(w, fmt.Sprintf("failed to unmarshal args: %v", err), http.StatusBadRequest)
			return
		}
		rpc = raft.RPC{
			Command:  &args,
			RespChan: respCh,
		}

		// Check if this is a heartbeat (empty entries)
		t.heartbeatFnMu.Lock()
		fn := t.heartbeatFn
		t.heartbeatFnMu.Unlock()

		if fn != nil && len(args.Entries) == 0 {
			fn(rpc)
		} else {
			t.consumeCh <- rpc
		}

	case "RequestVote":
		var args raft.RequestVoteRequest
		if err := json.Unmarshal(req.Data, &args); err != nil {
			http.Error(w, fmt.Sprintf("failed to unmarshal args: %v", err), http.StatusBadRequest)
			return
		}
		rpc = raft.RPC{
			Command:  &args,
			RespChan: respCh,
		}
		t.consumeCh <- rpc

	case "InstallSnapshot":
		var wrapper installSnapshotWrapper
		if err := json.Unmarshal(req.Data, &wrapper); err != nil {
			http.Error(w, fmt.Sprintf("failed to unmarshal args: %v", err), http.StatusBadRequest)
			return
		}
		rpc = raft.RPC{
			Command:  wrapper.Request,
			Reader:   bytes.NewReader(wrapper.Data),
			RespChan: respCh,
		}
		t.consumeCh <- rpc

	case "TimeoutNow":
		var args raft.TimeoutNowRequest
		if err := json.Unmarshal(req.Data, &args); err != nil {
			http.Error(w, fmt.Sprintf("failed to unmarshal args: %v", err), http.StatusBadRequest)
			return
		}
		rpc = raft.RPC{
			Command:  &args,
			RespChan: respCh,
		}
		t.consumeCh <- rpc

	default:
		http.Error(w, fmt.Sprintf("unknown method: %s", req.Method), http.StatusBadRequest)
		return
	}

	// Wait for response
	select {
	case resp := <-respCh:
		var rpcResp rpcResponse
		if resp.Error != nil {
			rpcResp.Error = resp.Error.Error()
		} else {
			data, err := json.Marshal(resp.Response)
			if err != nil {
				http.Error(w, fmt.Sprintf("failed to marshal response: %v", err), http.StatusInternalServerError)
				return
			}
			rpcResp.Data = data
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(rpcResp); err != nil {
			http.Error(w, fmt.Sprintf("failed to encode response: %v", err), http.StatusInternalServerError)
			return
		}

	case <-time.After(30 * time.Second):
		http.Error(w, "RPC timeout", http.StatusGatewayTimeout)

	case <-t.shutdownCh:
		http.Error(w, "transport shutting down", http.StatusServiceUnavailable)
	}
}
