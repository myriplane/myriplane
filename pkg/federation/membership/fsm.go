// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

// Package membership provides Raft-based membership management for the federation.
package membership

import (
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/hashicorp/raft"
	v1 "github.com/myriplane/pkg/apiobjects/v1"
	"github.com/myriplane/pkg/store/common"
)

// CommandType identifies the type of Raft command.
type CommandType uint8

const (
	// CmdAddMember adds a new member to the federation.
	CmdAddMember CommandType = iota
	// CmdRemoveMember removes a member from the federation.
	CmdRemoveMember
	// CmdUpdateMember updates an existing member's information.
	CmdUpdateMember
	// CmdUpdateConfig updates the federation configuration.
	CmdUpdateConfig
)

// Command represents a Raft log entry command.
type Command struct {
	Type     CommandType          `json:"type"`
	Member   *v1.FederationMember `json:"member,omitempty"`
	MemberID string               `json:"member_id,omitempty"`
	Config   *v1.FederationConfig `json:"config,omitempty"`
}

// MembershipFSM implements raft.FSM for federation membership management.
// It maintains the authoritative list of federation members and configuration.
type MembershipFSM struct {
	mu      sync.RWMutex
	members map[string]*v1.FederationMember // member UUID -> member
	config  *v1.FederationConfig
	store   common.Storage // For persistence to etcd

	// Callbacks for membership changes
	onMemberAdded   func(*v1.FederationMember)
	onMemberRemoved func(string)
	onConfigChanged func(*v1.FederationConfig)
}

// NewMembershipFSM creates a new membership FSM.
func NewMembershipFSM(store common.Storage) *MembershipFSM {
	return &MembershipFSM{
		members: make(map[string]*v1.FederationMember),
		config: &v1.FederationConfig{
			Apiver:                  v1.APIOBJECTS_VER,
			MaxGossipPeers:          3,
			GossipIntervalMs:        1000,
			AntiEntropyIntervalMs:   3600000,
			TombstoneRetentionHours: 168,
			Epoch:                   0,
		},
		store: store,
	}
}

// SetCallbacks sets the callback functions for membership changes.
func (f *MembershipFSM) SetCallbacks(
	onAdded func(*v1.FederationMember),
	onRemoved func(string),
	onConfig func(*v1.FederationConfig),
) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onMemberAdded = onAdded
	f.onMemberRemoved = onRemoved
	f.onConfigChanged = onConfig
}

// Apply applies a Raft log entry to the FSM.
// This is called by Raft when a log entry is committed.
func (f *MembershipFSM) Apply(log *raft.Log) interface{} {
	var cmd Command
	if err := json.Unmarshal(log.Data, &cmd); err != nil {
		return fmt.Errorf("failed to unmarshal command: %w", err)
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	switch cmd.Type {
	case CmdAddMember:
		return f.applyAddMember(cmd.Member)
	case CmdRemoveMember:
		return f.applyRemoveMember(cmd.MemberID)
	case CmdUpdateMember:
		return f.applyUpdateMember(cmd.Member)
	case CmdUpdateConfig:
		return f.applyUpdateConfig(cmd.Config)
	default:
		return fmt.Errorf("unknown command type: %d", cmd.Type)
	}
}

func (f *MembershipFSM) applyAddMember(member *v1.FederationMember) interface{} {
	if member == nil {
		return fmt.Errorf("member is nil")
	}

	now := time.Now().UnixNano()
	member.JoinedAtNs = now
	member.UpdatedAtNs = now
	member.State = v1.MemberState_MEMBER_STATE_ACTIVE

	f.members[member.Uuid] = member
	f.config.Epoch++
	f.config.UpdatedAtNs = now

	// Persist to etcd for crash recovery
	f.persistToStore()

	// Notify callback
	if f.onMemberAdded != nil {
		go f.onMemberAdded(member)
	}

	return nil
}

func (f *MembershipFSM) applyRemoveMember(memberID string) interface{} {
	if memberID == "" {
		return fmt.Errorf("member ID is empty")
	}

	member, exists := f.members[memberID]
	if !exists {
		return fmt.Errorf("member %s not found", memberID)
	}

	member.State = v1.MemberState_MEMBER_STATE_REMOVED
	delete(f.members, memberID)
	f.config.Epoch++
	f.config.UpdatedAtNs = time.Now().UnixNano()

	// Persist to etcd
	f.persistToStore()

	// Notify callback
	if f.onMemberRemoved != nil {
		go f.onMemberRemoved(memberID)
	}

	return nil
}

func (f *MembershipFSM) applyUpdateMember(member *v1.FederationMember) interface{} {
	if member == nil {
		return fmt.Errorf("member is nil")
	}

	existing, exists := f.members[member.Uuid]
	if !exists {
		return fmt.Errorf("member %s not found", member.Uuid)
	}

	// Preserve immutable fields
	member.JoinedAtNs = existing.JoinedAtNs
	member.UpdatedAtNs = time.Now().UnixNano()

	f.members[member.Uuid] = member

	// Persist to etcd
	f.persistToStore()

	return nil
}

func (f *MembershipFSM) applyUpdateConfig(config *v1.FederationConfig) interface{} {
	if config == nil {
		return fmt.Errorf("config is nil")
	}

	// Preserve epoch (managed internally)
	config.Epoch = f.config.Epoch
	config.UpdatedAtNs = time.Now().UnixNano()

	f.config = config

	// Persist to etcd
	f.persistToStore()

	// Notify callback
	if f.onConfigChanged != nil {
		go f.onConfigChanged(config)
	}

	return nil
}

// persistToStore saves the current state to etcd for crash recovery.
func (f *MembershipFSM) persistToStore() {
	if f.store == nil {
		return
	}

	// Snapshot the current state while holding the lock (caller holds f.mu.Lock)
	membersCopy := make(map[string]*v1.FederationMember, len(f.members))
	for k, v := range f.members {
		membersCopy[k] = v
	}
	configCopy := f.config

	// This runs in a goroutine to not block Raft
	go func() {
		// Persist members
		for _, member := range membersCopy {
			key := f.store.Join("_federation", "members", member.Uuid)
			adapter := &memberAdapter{member: member}
			if err := f.store.PutObject(key, adapter); err != nil {
				fmt.Printf("failed to persist member %s: %v\n", member.Uuid, err)
			}
		}

		// Persist config
		key := f.store.Join("_federation", "config")
		adapter := &configAdapter{config: configCopy}
		if err := f.store.PutObject(key, adapter); err != nil {
			fmt.Printf("failed to persist config: %v\n", err)
		}
	}()
}

// Snapshot returns an FSM snapshot for Raft snapshots.
func (f *MembershipFSM) Snapshot() (raft.FSMSnapshot, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()

	// Deep copy members
	members := make(map[string]*v1.FederationMember, len(f.members))
	for k, v := range f.members {
		if v == nil {
			members[k] = nil
			continue
		}

		clone := &v1.FederationMember{}
		data, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("failed to clone member %s for snapshot: %w", k, err)
		}
		if err := json.Unmarshal(data, clone); err != nil {
			return nil, fmt.Errorf("failed to clone member %s for snapshot: %w", k, err)
		}

		members[k] = clone
	}

	// Deep copy config
	var cfgClone *v1.FederationConfig
	if f.config != nil {
		cfgClone = &v1.FederationConfig{}
		data, err := json.Marshal(f.config)
		if err != nil {
			return nil, fmt.Errorf("failed to clone config for snapshot: %w", err)
		}
		if err := json.Unmarshal(data, cfgClone); err != nil {
			return nil, fmt.Errorf("failed to clone config for snapshot: %w", err)
		}
	}

	return &fsmSnapshot{
		members: members,
		config:  cfgClone,
	}, nil
}

// Restore restores the FSM from a snapshot.
func (f *MembershipFSM) Restore(rc io.ReadCloser) error {
	defer func() { _ = rc.Close() }()

	var snapshot snapshotData
	if err := json.NewDecoder(rc).Decode(&snapshot); err != nil {
		return fmt.Errorf("failed to decode snapshot: %w", err)
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	f.members = snapshot.Members
	f.config = snapshot.Config

	return nil
}

// GetMembers returns a copy of all active members.
func (f *MembershipFSM) GetMembers() map[string]*v1.FederationMember {
	f.mu.RLock()
	defer f.mu.RUnlock()

	members := make(map[string]*v1.FederationMember, len(f.members))
	for k, v := range f.members {
		members[k] = v
	}
	return members
}

// GetMember returns a specific member by ID.
func (f *MembershipFSM) GetMember(memberID string) (*v1.FederationMember, bool) {
	f.mu.RLock()
	defer f.mu.RUnlock()

	member, exists := f.members[memberID]
	return member, exists
}

// GetConfig returns the current federation configuration.
func (f *MembershipFSM) GetConfig() *v1.FederationConfig {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.config
}

// GetEpoch returns the current membership epoch.
func (f *MembershipFSM) GetEpoch() uint64 {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.config.Epoch
}

// GetActiveMembers returns only members in ACTIVE state.
func (f *MembershipFSM) GetActiveMembers() []*v1.FederationMember {
	f.mu.RLock()
	defer f.mu.RUnlock()

	var active []*v1.FederationMember
	for _, m := range f.members {
		if m.State == v1.MemberState_MEMBER_STATE_ACTIVE {
			active = append(active, m)
		}
	}
	return active
}

// fsmSnapshot implements raft.FSMSnapshot.
type fsmSnapshot struct {
	members map[string]*v1.FederationMember
	config  *v1.FederationConfig
}

type snapshotData struct {
	Members map[string]*v1.FederationMember `json:"members"`
	Config  *v1.FederationConfig            `json:"config"`
}

// Persist writes the snapshot to the given sink.
func (s *fsmSnapshot) Persist(sink raft.SnapshotSink) error {
	data := snapshotData{
		Members: s.members,
		Config:  s.config,
	}

	b, err := json.Marshal(data)
	if err != nil {
		_ = sink.Cancel()
		return fmt.Errorf("failed to marshal snapshot: %w", err)
	}

	if _, err := sink.Write(b); err != nil {
		_ = sink.Cancel()
		return fmt.Errorf("failed to write snapshot: %w", err)
	}

	return sink.Close()
}

// Release is called when the snapshot is no longer needed.
func (s *fsmSnapshot) Release() {}

// memberAdapter wraps FederationMember for storage.
type memberAdapter struct {
	member *v1.FederationMember
	common.DefaultIndexHandler
	common.DeepCopyHandler
}

func (a *memberAdapter) Finalize() error {
	return nil
}

func (a *memberAdapter) GetSerialData() ([]byte, error) {
	return json.Marshal(a.member)
}

// configAdapter wraps FederationConfig for storage.
type configAdapter struct {
	config *v1.FederationConfig
	common.DefaultIndexHandler
	common.DeepCopyHandler
}

func (a *configAdapter) Finalize() error {
	return nil
}

func (a *configAdapter) GetSerialData() ([]byte, error) {
	return json.Marshal(a.config)
}
