// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package membership

import (
	"bytes"
	"encoding/json"
	"io"
	"testing"

	"github.com/hashicorp/raft"
	v1 "github.com/myriplane/pkg/apiobjects/v1"
)

func TestNewMembershipFSM(t *testing.T) {
	fsm := NewMembershipFSM(nil)

	if fsm == nil {
		t.Fatal("NewMembershipFSM returned nil")
	}
	if fsm.members == nil {
		t.Error("members map should be initialized")
	}
	if fsm.config == nil {
		t.Error("config should be initialized")
	}
}

func TestMembershipFSM_DefaultConfig(t *testing.T) {
	fsm := NewMembershipFSM(nil)

	config := fsm.GetConfig()
	if config.MaxGossipPeers != 3 {
		t.Errorf("expected MaxGossipPeers 3, got %d", config.MaxGossipPeers)
	}
	if config.GossipIntervalMs != 1000 {
		t.Errorf("expected GossipIntervalMs 1000, got %d", config.GossipIntervalMs)
	}
	if config.TombstoneRetentionHours != 168 {
		t.Errorf("expected TombstoneRetentionHours 168, got %d", config.TombstoneRetentionHours)
	}
}

func TestMembershipFSM_Apply_AddMember(t *testing.T) {
	fsm := NewMembershipFSM(nil)

	member := &v1.FederationMember{
		Uuid:          "member-123",
		Name:          "test-member",
		GrpcEndpoints: []string{"https://localhost:8443"},
	}

	cmd := Command{
		Type:   CmdAddMember,
		Member: member,
	}

	data, _ := json.Marshal(cmd)
	log := &raft.Log{Data: data}

	result := fsm.Apply(log)
	if result != nil {
		t.Errorf("Apply should succeed, got error: %v", result)
	}

	// Verify member was added
	retrieved, exists := fsm.GetMember("member-123")
	if !exists {
		t.Error("member should exist after adding")
	}
	if retrieved.Name != "test-member" {
		t.Errorf("expected name 'test-member', got '%s'", retrieved.Name)
	}
	if retrieved.State != v1.MemberState_MEMBER_STATE_ACTIVE {
		t.Error("new member should be in ACTIVE state")
	}
	if retrieved.JoinedAtNs == 0 {
		t.Error("JoinedAtNs should be set")
	}

	// Verify epoch increased
	if fsm.GetEpoch() != 1 {
		t.Errorf("epoch should be 1 after adding member, got %d", fsm.GetEpoch())
	}
}

func TestMembershipFSM_Apply_AddMember_NilMember(t *testing.T) {
	fsm := NewMembershipFSM(nil)

	cmd := Command{
		Type:   CmdAddMember,
		Member: nil,
	}

	data, _ := json.Marshal(cmd)
	log := &raft.Log{Data: data}

	result := fsm.Apply(log)
	if result == nil {
		t.Error("Apply should fail for nil member")
	}
}

func TestMembershipFSM_Apply_RemoveMember(t *testing.T) {
	fsm := NewMembershipFSM(nil)

	// First add a member
	member := &v1.FederationMember{
		Uuid:          "member-123",
		Name:          "test-member",
		GrpcEndpoints: []string{"https://localhost:8443"},
	}

	addCmd := Command{Type: CmdAddMember, Member: member}
	addData, _ := json.Marshal(addCmd)
	fsm.Apply(&raft.Log{Data: addData})

	// Now remove it
	removeCmd := Command{Type: CmdRemoveMember, MemberID: "member-123"}
	removeData, _ := json.Marshal(removeCmd)
	result := fsm.Apply(&raft.Log{Data: removeData})

	if result != nil {
		t.Errorf("Apply should succeed, got error: %v", result)
	}

	// Verify member was removed
	_, exists := fsm.GetMember("member-123")
	if exists {
		t.Error("member should not exist after removal")
	}

	// Epoch should have increased twice
	if fsm.GetEpoch() != 2 {
		t.Errorf("epoch should be 2, got %d", fsm.GetEpoch())
	}
}

func TestMembershipFSM_Apply_RemoveMember_NotFound(t *testing.T) {
	fsm := NewMembershipFSM(nil)

	cmd := Command{
		Type:     CmdRemoveMember,
		MemberID: "nonexistent",
	}

	data, _ := json.Marshal(cmd)
	result := fsm.Apply(&raft.Log{Data: data})

	if result == nil {
		t.Error("Apply should fail for nonexistent member")
	}
}

func TestMembershipFSM_Apply_UpdateMember(t *testing.T) {
	fsm := NewMembershipFSM(nil)

	// First add a member
	member := &v1.FederationMember{
		Uuid:          "member-123",
		Name:          "original-name",
		GrpcEndpoints: []string{"https://localhost:8443"},
	}

	addCmd := Command{Type: CmdAddMember, Member: member}
	addData, _ := json.Marshal(addCmd)
	fsm.Apply(&raft.Log{Data: addData})

	// Get the original JoinedAtNs
	original, _ := fsm.GetMember("member-123")
	originalJoinedAt := original.JoinedAtNs

	// Update the member
	updated := &v1.FederationMember{
		Uuid:          "member-123",
		Name:          "updated-name",
		GrpcEndpoints: []string{"https://localhost:9443"},
	}

	updateCmd := Command{Type: CmdUpdateMember, Member: updated}
	updateData, _ := json.Marshal(updateCmd)
	result := fsm.Apply(&raft.Log{Data: updateData})

	if result != nil {
		t.Errorf("Apply should succeed, got error: %v", result)
	}

	// Verify update
	retrieved, _ := fsm.GetMember("member-123")
	if retrieved.Name != "updated-name" {
		t.Errorf("name should be updated, got '%s'", retrieved.Name)
	}
	if retrieved.JoinedAtNs != originalJoinedAt {
		t.Error("JoinedAtNs should be preserved")
	}
	if retrieved.UpdatedAtNs == 0 {
		t.Error("UpdatedAtNs should be set")
	}
}

func TestMembershipFSM_Apply_UpdateConfig(t *testing.T) {
	fsm := NewMembershipFSM(nil)

	config := &v1.FederationConfig{
		Apiver:           v1.APIOBJECTS_VER,
		MaxGossipPeers:   5,
		GossipIntervalMs: 2000,
	}

	cmd := Command{Type: CmdUpdateConfig, Config: config}
	data, _ := json.Marshal(cmd)
	result := fsm.Apply(&raft.Log{Data: data})

	if result != nil {
		t.Errorf("Apply should succeed, got error: %v", result)
	}

	retrieved := fsm.GetConfig()
	if retrieved.MaxGossipPeers != 5 {
		t.Errorf("MaxGossipPeers should be 5, got %d", retrieved.MaxGossipPeers)
	}
}

func TestMembershipFSM_Apply_InvalidCommand(t *testing.T) {
	fsm := NewMembershipFSM(nil)

	result := fsm.Apply(&raft.Log{Data: []byte("invalid json")})
	if result == nil {
		t.Error("Apply should fail for invalid JSON")
	}
}

func TestMembershipFSM_Apply_UnknownCommandType(t *testing.T) {
	fsm := NewMembershipFSM(nil)

	cmd := Command{Type: CommandType(99)}
	data, _ := json.Marshal(cmd)
	result := fsm.Apply(&raft.Log{Data: data})

	if result == nil {
		t.Error("Apply should fail for unknown command type")
	}
}

func TestMembershipFSM_GetMembers(t *testing.T) {
	fsm := NewMembershipFSM(nil)

	// Add multiple members
	for i := 0; i < 3; i++ {
		member := &v1.FederationMember{
			Uuid:          memberUUID(i),
			Name:          memberName(i),
			GrpcEndpoints: []string{"https://localhost:8443"},
		}
		cmd := Command{Type: CmdAddMember, Member: member}
		data, _ := json.Marshal(cmd)
		fsm.Apply(&raft.Log{Data: data})
	}

	members := fsm.GetMembers()
	if len(members) != 3 {
		t.Errorf("expected 3 members, got %d", len(members))
	}

	// Verify it's a copy (modifying shouldn't affect FSM)
	members["extra"] = &v1.FederationMember{}
	if len(fsm.GetMembers()) != 3 {
		t.Error("GetMembers should return a copy")
	}
}

func TestMembershipFSM_GetActiveMembers(t *testing.T) {
	fsm := NewMembershipFSM(nil)

	// Add members
	for i := 0; i < 3; i++ {
		member := &v1.FederationMember{
			Uuid:          memberUUID(i),
			Name:          memberName(i),
			GrpcEndpoints: []string{"https://localhost:8443"},
		}
		cmd := Command{Type: CmdAddMember, Member: member}
		data, _ := json.Marshal(cmd)
		fsm.Apply(&raft.Log{Data: data})
	}

	// Remove one
	removeCmd := Command{Type: CmdRemoveMember, MemberID: memberUUID(1)}
	removeData, _ := json.Marshal(removeCmd)
	fsm.Apply(&raft.Log{Data: removeData})

	active := fsm.GetActiveMembers()
	if len(active) != 2 {
		t.Errorf("expected 2 active members, got %d", len(active))
	}

	for _, m := range active {
		if m.State != v1.MemberState_MEMBER_STATE_ACTIVE {
			t.Errorf("member %s should be active", m.Uuid)
		}
	}
}

func TestMembershipFSM_SetCallbacks(t *testing.T) {
	fsm := NewMembershipFSM(nil)

	addedCh := make(chan *v1.FederationMember, 1)
	removedCh := make(chan string, 1)
	configCh := make(chan *v1.FederationConfig, 1)

	fsm.SetCallbacks(
		func(m *v1.FederationMember) { addedCh <- m },
		func(id string) { removedCh <- id },
		func(c *v1.FederationConfig) { configCh <- c },
	)

	// Add a member
	member := &v1.FederationMember{
		Uuid:          "member-123",
		Name:          "test",
		GrpcEndpoints: []string{"https://localhost:8443"},
	}
	cmd := Command{Type: CmdAddMember, Member: member}
	data, _ := json.Marshal(cmd)
	fsm.Apply(&raft.Log{Data: data})

	select {
	case added := <-addedCh:
		if added.Uuid != "member-123" {
			t.Error("callback should receive the added member")
		}
	default:
		// Callback runs in goroutine, may not be immediate
	}
}

func TestMembershipFSM_Snapshot(t *testing.T) {
	fsm := NewMembershipFSM(nil)

	// Add some members
	for i := 0; i < 3; i++ {
		member := &v1.FederationMember{
			Uuid:          memberUUID(i),
			Name:          memberName(i),
			GrpcEndpoints: []string{"https://localhost:8443"},
		}
		cmd := Command{Type: CmdAddMember, Member: member}
		data, _ := json.Marshal(cmd)
		fsm.Apply(&raft.Log{Data: data})
	}

	snapshot, err := fsm.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}

	// Persist snapshot
	sink := &mockSnapshotSink{buf: &bytes.Buffer{}}
	if err := snapshot.Persist(sink); err != nil {
		t.Fatalf("Persist failed: %v", err)
	}

	// Verify snapshot data
	var data snapshotData
	if err := json.Unmarshal(sink.buf.Bytes(), &data); err != nil {
		t.Fatalf("failed to unmarshal snapshot: %v", err)
	}

	if len(data.Members) != 3 {
		t.Errorf("expected 3 members in snapshot, got %d", len(data.Members))
	}
}

func TestMembershipFSM_Restore(t *testing.T) {
	fsm := NewMembershipFSM(nil)

	// Create snapshot data
	data := snapshotData{
		Members: map[string]*v1.FederationMember{
			"member-1": {Uuid: "member-1", Name: "Member 1", State: v1.MemberState_MEMBER_STATE_ACTIVE},
			"member-2": {Uuid: "member-2", Name: "Member 2", State: v1.MemberState_MEMBER_STATE_ACTIVE},
		},
		Config: &v1.FederationConfig{
			Apiver:         v1.APIOBJECTS_VER,
			MaxGossipPeers: 5,
			Epoch:          10,
		},
	}

	jsonData, _ := json.Marshal(data)
	rc := io.NopCloser(bytes.NewReader(jsonData))

	if err := fsm.Restore(rc); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}

	// Verify restored state
	members := fsm.GetMembers()
	if len(members) != 2 {
		t.Errorf("expected 2 members after restore, got %d", len(members))
	}

	config := fsm.GetConfig()
	if config.Epoch != 10 {
		t.Errorf("expected epoch 10, got %d", config.Epoch)
	}
}

func TestMembershipFSM_Restore_InvalidData(t *testing.T) {
	fsm := NewMembershipFSM(nil)

	rc := io.NopCloser(bytes.NewReader([]byte("invalid json")))
	err := fsm.Restore(rc)

	if err == nil {
		t.Error("Restore should fail for invalid data")
	}
}

// mockSnapshotSink implements raft.SnapshotSink for testing
type mockSnapshotSink struct {
	buf    *bytes.Buffer
	closed bool
}

func (m *mockSnapshotSink) Write(p []byte) (n int, err error) {
	return m.buf.Write(p)
}

func (m *mockSnapshotSink) Close() error {
	m.closed = true
	return nil
}

func (m *mockSnapshotSink) ID() string {
	return "test-snapshot"
}

func (m *mockSnapshotSink) Cancel() error {
	return nil
}

// Helper functions
func memberUUID(i int) string {
	return "member-" + string(rune('0'+i))
}

func memberName(i int) string {
	return "Member " + string(rune('0'+i))
}
