// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package membership

import (
	"fmt"
	"sync"
	"time"

	"github.com/hashicorp/raft"
	v1 "github.com/myriplane/pkg/apiobjects/v1"
)

// MemberRegistry provides a high-level interface for managing federation membership.
// It wraps the Raft-based membership system with convenient methods.
type MemberRegistry struct {
	mu          sync.RWMutex
	localMember *v1.FederationMember
	raftNode    *RaftNode
	fsm         *MembershipFSM

	// Cached endpoint lookup for transport
	endpointCache map[raft.ServerID]string
	cacheMu       sync.RWMutex
}

// NewMemberRegistry creates a new member registry.
func NewMemberRegistry(localMember *v1.FederationMember, raftNode *RaftNode) *MemberRegistry {
	return &MemberRegistry{
		localMember:   localMember,
		raftNode:      raftNode,
		fsm:           raftNode.GetFSM(),
		endpointCache: make(map[raft.ServerID]string),
	}
}

// GetLocalMember returns the local federation member.
func (r *MemberRegistry) GetLocalMember() *v1.FederationMember {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.localMember
}

// GetLocalMemberID returns the local member's UUID.
func (r *MemberRegistry) GetLocalMemberID() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.localMember == nil {
		return ""
	}
	return r.localMember.Uuid
}

// GetMember returns a specific member by ID.
func (r *MemberRegistry) GetMember(memberID string) (*v1.FederationMember, bool) {
	return r.fsm.GetMember(memberID)
}

// GetAllMembers returns all members in the federation.
func (r *MemberRegistry) GetAllMembers() map[string]*v1.FederationMember {
	return r.fsm.GetMembers()
}

// GetActiveMembers returns all members in ACTIVE state.
func (r *MemberRegistry) GetActiveMembers() []*v1.FederationMember {
	return r.fsm.GetActiveMembers()
}

// GetOtherActiveMembers returns all active members except the local member.
func (r *MemberRegistry) GetOtherActiveMembers() []*v1.FederationMember {
	localID := r.GetLocalMemberID()
	all := r.fsm.GetActiveMembers()

	var others []*v1.FederationMember
	for _, m := range all {
		if m.Uuid != localID {
			others = append(others, m)
		}
	}
	return others
}

// GetCurrentEpoch returns the current membership epoch.
func (r *MemberRegistry) GetCurrentEpoch() uint64 {
	return r.fsm.GetEpoch()
}

// GetConfig returns the current federation configuration.
func (r *MemberRegistry) GetConfig() *v1.FederationConfig {
	return r.fsm.GetConfig()
}

// IsLeader returns true if this node is the Raft leader.
func (r *MemberRegistry) IsLeader() bool {
	return r.raftNode.IsLeader()
}

// GetLeader returns the current Raft leader's address.
func (r *MemberRegistry) GetLeader() (raft.ServerAddress, raft.ServerID) {
	return r.raftNode.GetLeader()
}

// AddMember adds a new member to the federation.
// This must be called on the Raft leader.
func (r *MemberRegistry) AddMember(member *v1.FederationMember) error {
	if !r.raftNode.IsLeader() {
		return fmt.Errorf("not the leader, cannot add member")
	}

	// Validate member
	if member.Uuid == "" {
		return fmt.Errorf("member UUID is required")
	}
	if member.Name == "" {
		return fmt.Errorf("member name is required")
	}
	if len(member.GrpcEndpoints) == 0 && len(member.GossipEndpoints) == 0 {
		return fmt.Errorf("member must have at least one endpoint")
	}

	// Check if already exists
	if _, exists := r.fsm.GetMember(member.Uuid); exists {
		return fmt.Errorf("member %s already exists", member.Uuid)
	}

	// Apply via Raft
	return r.raftNode.ApplyCommand(Command{
		Type:   CmdAddMember,
		Member: member,
	}, 10*time.Second)
}

// RemoveMember removes a member from the federation.
// This must be called on the Raft leader.
func (r *MemberRegistry) RemoveMember(memberID string) error {
	if !r.raftNode.IsLeader() {
		return fmt.Errorf("not the leader, cannot remove member")
	}

	// Check if exists
	if _, exists := r.fsm.GetMember(memberID); !exists {
		return fmt.Errorf("member %s not found", memberID)
	}

	// Apply via Raft
	return r.raftNode.ApplyCommand(Command{
		Type:     CmdRemoveMember,
		MemberID: memberID,
	}, 10*time.Second)
}

// UpdateMember updates an existing member's information.
// This must be called on the Raft leader.
func (r *MemberRegistry) UpdateMember(member *v1.FederationMember) error {
	if !r.raftNode.IsLeader() {
		return fmt.Errorf("not the leader, cannot update member")
	}

	// Check if exists
	if _, exists := r.fsm.GetMember(member.Uuid); !exists {
		return fmt.Errorf("member %s not found", member.Uuid)
	}

	// Apply via Raft
	return r.raftNode.ApplyCommand(Command{
		Type:   CmdUpdateMember,
		Member: member,
	}, 10*time.Second)
}

// UpdateConfig updates the federation configuration.
// This must be called on the Raft leader.
func (r *MemberRegistry) UpdateConfig(config *v1.FederationConfig) error {
	if !r.raftNode.IsLeader() {
		return fmt.Errorf("not the leader, cannot update config")
	}

	// Apply via Raft
	return r.raftNode.ApplyCommand(Command{
		Type:   CmdUpdateConfig,
		Config: config,
	}, 10*time.Second)
}

// UpdateHeartbeat updates the local member's heartbeat timestamp.
// This is called periodically to indicate the member is alive.
func (r *MemberRegistry) UpdateHeartbeat() error {
	r.mu.Lock()
	r.localMember.LastHeartbeatNs = time.Now().UnixNano()
	member := r.localMember
	r.mu.Unlock()

	// If we're the leader, update directly
	if r.raftNode.IsLeader() {
		return r.UpdateMember(member)
	}

	// Otherwise, the heartbeat is tracked locally and sent via gossip
	return nil
}

// LookupEndpoint returns the HTTPS endpoint for a given member/server ID.
// Used by the HTTP transport for Raft communication.
func (r *MemberRegistry) LookupEndpoint(id raft.ServerID) string {
	memberID := string(id)

	// Check cache first
	r.cacheMu.RLock()
	if endpoint, ok := r.endpointCache[id]; ok {
		r.cacheMu.RUnlock()
		return endpoint
	}
	r.cacheMu.RUnlock()

	// Look up from FSM
	member, exists := r.fsm.GetMember(memberID)
	if !exists {
		return ""
	}

	// Use the first gossip endpoint (same server handles both)
	var endpoint string
	if len(member.GossipEndpoints) > 0 {
		endpoint = member.GossipEndpoints[0]
	} else if len(member.GrpcEndpoints) > 0 {
		endpoint = member.GrpcEndpoints[0]
	}

	// Cache the result
	if endpoint != "" {
		r.cacheMu.Lock()
		r.endpointCache[id] = endpoint
		r.cacheMu.Unlock()
	}

	return endpoint
}

// InvalidateEndpointCache clears the endpoint cache.
// Should be called when membership changes.
func (r *MemberRegistry) InvalidateEndpointCache() {
	r.cacheMu.Lock()
	r.endpointCache = make(map[raft.ServerID]string)
	r.cacheMu.Unlock()
}

// MemberCount returns the total number of members.
func (r *MemberRegistry) MemberCount() int {
	return len(r.fsm.GetMembers())
}

// ActiveMemberCount returns the number of active members.
func (r *MemberRegistry) ActiveMemberCount() int {
	return len(r.fsm.GetActiveMembers())
}

// SetMemberState updates a member's state (for tracking failures, etc.).
func (r *MemberRegistry) SetMemberState(memberID string, state v1.MemberState) error {
	member, exists := r.fsm.GetMember(memberID)
	if !exists {
		return fmt.Errorf("member %s not found", memberID)
	}

	member.State = state
	return r.UpdateMember(member)
}
