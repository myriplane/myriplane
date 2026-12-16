// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package membership

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/hashicorp/raft"
	raftboltdb "github.com/hashicorp/raft-boltdb/v2"
	v1 "github.com/myriplane/pkg/apiobjects/v1"
	"github.com/myriplane/pkg/store/common"
)

// RaftConfig configures the Raft node.
type RaftConfig struct {
	// LocalID is the unique identifier for this node (typically the member UUID).
	LocalID string

	// LocalAddr is the address for this node (used in Raft configuration).
	LocalAddr string

	// DataDir is the directory for Raft data (logs, snapshots).
	DataDir string

	// Bootstrap indicates if this is the first node in the cluster.
	Bootstrap bool

	// HTTPClient is used for the HTTP transport (should have mTLS configured).
	HTTPClient *http.Client

	// MemberLookup resolves member IDs to HTTPS endpoints.
	MemberLookup func(raft.ServerID) string

	// Store is the underlying storage for persistence.
	Store common.Storage

	// HeartbeatTimeout is the Raft heartbeat timeout.
	HeartbeatTimeout time.Duration

	// ElectionTimeout is the Raft election timeout.
	ElectionTimeout time.Duration

	// SnapshotInterval is how often to take snapshots.
	SnapshotInterval time.Duration

	// SnapshotThreshold is the number of logs before triggering a snapshot.
	SnapshotThreshold uint64
}

// DefaultRaftConfig returns a RaftConfig with sensible defaults.
func DefaultRaftConfig() RaftConfig {
	return RaftConfig{
		HeartbeatTimeout:  1000 * time.Millisecond,
		ElectionTimeout:   1000 * time.Millisecond,
		SnapshotInterval:  120 * time.Second,
		SnapshotThreshold: 8192,
	}
}

// RaftNode wraps the HashiCorp Raft implementation.
type RaftNode struct {
	raft      *raft.Raft
	fsm       *MembershipFSM
	transport *HTTPTransport
	config    RaftConfig

	logStore      raft.LogStore
	stableStore   raft.StableStore
	snapshotStore raft.SnapshotStore
}

// NewRaftNode creates and starts a new Raft node.
func NewRaftNode(config RaftConfig) (*RaftNode, error) {
	// Validate config
	if config.LocalID == "" {
		return nil, fmt.Errorf("LocalID is required")
	}
	if config.DataDir == "" {
		return nil, fmt.Errorf("DataDir is required")
	}
	if config.LocalAddr == "" {
		return nil, fmt.Errorf("LocalAddr is required")
	}
	if config.MemberLookup == nil {
		return nil, fmt.Errorf("MemberLookup is required")
	}

	// Create data directory
	if err := os.MkdirAll(config.DataDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create data directory: %w", err)
	}

	// Create FSM
	fsm := NewMembershipFSM(config.Store)

	// Create HTTP transport
	transport := NewHTTPTransport(HTTPTransportConfig{
		LocalAddr:    raft.ServerAddress(config.LocalAddr),
		LocalID:      raft.ServerID(config.LocalID),
		HTTPClient:   config.HTTPClient,
		MemberLookup: config.MemberLookup,
	})

	// Create log store (BoltDB)
	logStorePath := filepath.Join(config.DataDir, "raft-log.db")
	logStore, err := raftboltdb.NewBoltStore(logStorePath)
	if err != nil {
		return nil, fmt.Errorf("failed to create log store: %w", err)
	}

	// Use the same BoltDB for stable store
	stableStore := logStore

	// Create snapshot store
	snapshotStorePath := filepath.Join(config.DataDir, "snapshots")
	snapshotStore, err := raft.NewFileSnapshotStore(snapshotStorePath, 3, os.Stderr)
	if err != nil {
		return nil, fmt.Errorf("failed to create snapshot store: %w", err)
	}

	// Create Raft configuration
	raftConfig := raft.DefaultConfig()
	raftConfig.LocalID = raft.ServerID(config.LocalID)
	if config.HeartbeatTimeout > 0 {
		raftConfig.HeartbeatTimeout = config.HeartbeatTimeout
	}
	if config.ElectionTimeout > 0 {
		raftConfig.ElectionTimeout = config.ElectionTimeout
	}
	if config.SnapshotInterval > 0 {
		raftConfig.SnapshotInterval = config.SnapshotInterval
	}
	if config.SnapshotThreshold > 0 {
		raftConfig.SnapshotThreshold = config.SnapshotThreshold
	}

	// Create Raft instance
	r, err := raft.NewRaft(raftConfig, fsm, logStore, stableStore, snapshotStore, transport)
	if err != nil {
		return nil, fmt.Errorf("failed to create raft: %w", err)
	}

	node := &RaftNode{
		raft:          r,
		fsm:           fsm,
		transport:     transport,
		config:        config,
		logStore:      logStore,
		stableStore:   stableStore,
		snapshotStore: snapshotStore,
	}

	// Bootstrap if this is the first node
	if config.Bootstrap {
		configuration := raft.Configuration{
			Servers: []raft.Server{
				{
					ID:      raft.ServerID(config.LocalID),
					Address: raft.ServerAddress(config.LocalAddr),
				},
			},
		}
		f := r.BootstrapCluster(configuration)
		if err := f.Error(); err != nil && err != raft.ErrCantBootstrap {
			return nil, fmt.Errorf("failed to bootstrap cluster: %w", err)
		}
	}

	return node, nil
}

// GetFSM returns the membership FSM.
func (n *RaftNode) GetFSM() *MembershipFSM {
	return n.fsm
}

// GetTransport returns the HTTP transport for handling incoming RPCs.
func (n *RaftNode) GetTransport() *HTTPTransport {
	return n.transport
}

// IsLeader returns true if this node is the current Raft leader.
func (n *RaftNode) IsLeader() bool {
	return n.raft.State() == raft.Leader
}

// GetLeader returns the current leader's address and ID.
func (n *RaftNode) GetLeader() (raft.ServerAddress, raft.ServerID) {
	return n.raft.LeaderWithID()
}

// GetState returns the current Raft state.
func (n *RaftNode) GetState() raft.RaftState {
	return n.raft.State()
}

// ApplyCommand applies a command to the Raft log.
func (n *RaftNode) ApplyCommand(cmd Command, timeout time.Duration) error {
	data, err := json.Marshal(cmd)
	if err != nil {
		return fmt.Errorf("failed to marshal command: %w", err)
	}

	f := n.raft.Apply(data, timeout)
	if err := f.Error(); err != nil {
		return fmt.Errorf("failed to apply command: %w", err)
	}

	// Check if the FSM returned an error
	if resp := f.Response(); resp != nil {
		if err, ok := resp.(error); ok {
			return err
		}
	}

	return nil
}

// AddVoter adds a new voting member to the Raft cluster.
func (n *RaftNode) AddVoter(id, addr string, timeout time.Duration) error {
	f := n.raft.AddVoter(raft.ServerID(id), raft.ServerAddress(addr), 0, timeout)
	return f.Error()
}

// AddNonvoter adds a new non-voting member (learner) to the Raft cluster.
func (n *RaftNode) AddNonvoter(id, addr string, timeout time.Duration) error {
	f := n.raft.AddNonvoter(raft.ServerID(id), raft.ServerAddress(addr), 0, timeout)
	return f.Error()
}

// RemoveServer removes a server from the Raft cluster.
func (n *RaftNode) RemoveServer(id string, timeout time.Duration) error {
	f := n.raft.RemoveServer(raft.ServerID(id), 0, timeout)
	return f.Error()
}

// DemoteVoter demotes a voter to a non-voter.
func (n *RaftNode) DemoteVoter(id string, timeout time.Duration) error {
	f := n.raft.DemoteVoter(raft.ServerID(id), 0, timeout)
	return f.Error()
}

// GetConfiguration returns the current Raft configuration.
func (n *RaftNode) GetConfiguration() raft.Configuration {
	f := n.raft.GetConfiguration()
	if err := f.Error(); err != nil {
		return raft.Configuration{}
	}
	return f.Configuration()
}

// VoterCount returns the number of voters in the cluster.
func (n *RaftNode) VoterCount() int {
	config := n.GetConfiguration()
	count := 0
	for _, server := range config.Servers {
		if server.Suffrage == raft.Voter {
			count++
		}
	}
	return count
}

// Shutdown gracefully shuts down the Raft node.
func (n *RaftNode) Shutdown() error {
	f := n.raft.Shutdown()
	if err := f.Error(); err != nil {
		return fmt.Errorf("failed to shutdown raft: %w", err)
	}

	if err := n.transport.Close(); err != nil {
		return fmt.Errorf("failed to close transport: %w", err)
	}

	// Close BoltDB stores
	if closer, ok := n.logStore.(interface{ Close() error }); ok {
		if err := closer.Close(); err != nil {
			return fmt.Errorf("failed to close log store: %w", err)
		}
	}

	return nil
}

// Snapshot triggers a Raft snapshot.
func (n *RaftNode) Snapshot() error {
	f := n.raft.Snapshot()
	return f.Error()
}

// LastIndex returns the last log index.
func (n *RaftNode) LastIndex() uint64 {
	return n.raft.LastIndex()
}

// Stats returns Raft statistics.
func (n *RaftNode) Stats() map[string]string {
	return n.raft.Stats()
}

// JoinCluster joins an existing Raft cluster.
// This contacts the leader to add this node.
func (n *RaftNode) JoinCluster(leaderAddr string, member *v1.FederationMember) error {
	// This would typically be done via an HTTP API call to the leader
	// The leader would then call AddVoter/AddNonvoter and also run the
	// AddMember command through the FSM.
	//
	// For now, this is a placeholder - the actual join logic will be
	// implemented in the federation service layer.
	return fmt.Errorf("join via JoinCluster not implemented - use federation API")
}

// LeaveCluster gracefully leaves the Raft cluster.
func (n *RaftNode) LeaveCluster() error {
	// If we're the leader, we need to transfer leadership first
	if n.IsLeader() {
		if err := n.raft.LeadershipTransfer().Error(); err != nil {
			// Not fatal, continue with leave
			fmt.Printf("warning: leadership transfer failed: %v\n", err)
		}
	}

	// The actual removal needs to happen via the leader
	// This is a placeholder - actual leave logic in federation service
	return nil
}

// WaitForLeader waits for a leader to be elected.
func (n *RaftNode) WaitForLeader(timeout time.Duration) error {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	for {
		select {
		case <-ticker.C:
			addr, _ := n.GetLeader()
			if addr != "" {
				return nil
			}
		case <-timer.C:
			return fmt.Errorf("timeout waiting for leader")
		}
	}
}

// ShouldPromoteToVoter determines if a non-voter should be promoted to voter.
// Based on the plan: first 5 members are voters, rest are learners.
func (n *RaftNode) ShouldPromoteToVoter() bool {
	return n.VoterCount() < 5
}
