// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package gossip

import (
	"testing"
	"time"

	v1 "github.com/myriplane/pkg/apiobjects/v1"
)

func TestNewPeerSelector(t *testing.T) {
	ps := NewPeerSelector("member1")

	if ps == nil {
		t.Fatal("NewPeerSelector returned nil")
	}
	if ps.localMemberID != "member1" {
		t.Errorf("expected localMemberID 'member1', got '%s'", ps.localMemberID)
	}
	if ps.rng == nil {
		t.Error("rng should be initialized")
	}
}

func TestPeerSelector_SelectPeers_ExcludesLocal(t *testing.T) {
	ps := NewPeerSelector("member1")

	members := []*v1.FederationMember{
		{Uuid: "member1", State: v1.MemberState_MEMBER_STATE_ACTIVE},
		{Uuid: "member2", State: v1.MemberState_MEMBER_STATE_ACTIVE},
		{Uuid: "member3", State: v1.MemberState_MEMBER_STATE_ACTIVE},
	}

	selected := ps.SelectPeers(members, 3)

	// Should not include local member
	for _, p := range selected {
		if p.Uuid == "member1" {
			t.Error("should not select local member")
		}
	}

	// Should include the other 2
	if len(selected) != 2 {
		t.Errorf("expected 2 peers, got %d", len(selected))
	}
}

func TestPeerSelector_SelectPeers_ExcludesInactive(t *testing.T) {
	ps := NewPeerSelector("member1")

	members := []*v1.FederationMember{
		{Uuid: "member2", State: v1.MemberState_MEMBER_STATE_ACTIVE},
		{Uuid: "member3", State: v1.MemberState_MEMBER_STATE_FAILED},
		{Uuid: "member4", State: v1.MemberState_MEMBER_STATE_LEAVING},
		{Uuid: "member5", State: v1.MemberState_MEMBER_STATE_ACTIVE},
	}

	selected := ps.SelectPeers(members, 3)

	// Should only include active members
	for _, p := range selected {
		if p.State != v1.MemberState_MEMBER_STATE_ACTIVE {
			t.Errorf("selected inactive member %s with state %v", p.Uuid, p.State)
		}
	}

	// Should have 2 active peers
	if len(selected) != 2 {
		t.Errorf("expected 2 active peers, got %d", len(selected))
	}
}

func TestPeerSelector_SelectPeers_EmptyMembers(t *testing.T) {
	ps := NewPeerSelector("member1")

	selected := ps.SelectPeers(nil, 3)
	if selected != nil {
		t.Error("should return nil for empty members")
	}

	selected = ps.SelectPeers([]*v1.FederationMember{}, 3)
	if selected != nil {
		t.Error("should return nil for empty slice")
	}
}

func TestPeerSelector_SelectPeers_OnlyLocal(t *testing.T) {
	ps := NewPeerSelector("member1")

	members := []*v1.FederationMember{
		{Uuid: "member1", State: v1.MemberState_MEMBER_STATE_ACTIVE},
	}

	selected := ps.SelectPeers(members, 3)
	if selected != nil {
		t.Error("should return nil when only local member exists")
	}
}

func TestPeerSelector_SelectPeers_FewerThanMax(t *testing.T) {
	ps := NewPeerSelector("member1")

	members := []*v1.FederationMember{
		{Uuid: "member2", State: v1.MemberState_MEMBER_STATE_ACTIVE},
		{Uuid: "member3", State: v1.MemberState_MEMBER_STATE_ACTIVE},
	}

	selected := ps.SelectPeers(members, 5) // Request more than available

	if len(selected) != 2 {
		t.Errorf("expected 2 peers, got %d", len(selected))
	}
}

func TestPeerSelector_SelectPeers_MaxPeers(t *testing.T) {
	ps := NewPeerSelector("member1")

	members := make([]*v1.FederationMember, 20)
	for i := 0; i < 20; i++ {
		members[i] = &v1.FederationMember{
			Uuid:  memberID(i + 2), // member2 through member21
			State: v1.MemberState_MEMBER_STATE_ACTIVE,
		}
	}

	selected := ps.SelectPeers(members, 3)

	if len(selected) != 3 {
		t.Errorf("expected 3 peers, got %d", len(selected))
	}
}

func TestPeerSelector_ConsistentHashNeighbor(t *testing.T) {
	ps := NewPeerSelector("member1")

	members := []*v1.FederationMember{
		{Uuid: "member2", State: v1.MemberState_MEMBER_STATE_ACTIVE},
		{Uuid: "member3", State: v1.MemberState_MEMBER_STATE_ACTIVE},
		{Uuid: "member4", State: v1.MemberState_MEMBER_STATE_ACTIVE},
	}

	// Multiple calls should return consistent neighbor
	neighbor1 := ps.consistentHashNeighbor(members)
	neighbor2 := ps.consistentHashNeighbor(members)
	neighbor3 := ps.consistentHashNeighbor(members)

	if neighbor1.Uuid != neighbor2.Uuid || neighbor2.Uuid != neighbor3.Uuid {
		t.Error("consistent hash neighbor should be deterministic")
	}
}

func TestPeerSelector_ConsistentHashNeighbor_Empty(t *testing.T) {
	ps := NewPeerSelector("member1")

	neighbor := ps.consistentHashNeighbor(nil)
	if neighbor != nil {
		t.Error("should return nil for empty members")
	}

	neighbor = ps.consistentHashNeighbor([]*v1.FederationMember{})
	if neighbor != nil {
		t.Error("should return nil for empty slice")
	}
}

func TestPeerSelector_RecordSuccess(t *testing.T) {
	ps := NewPeerSelector("member1")

	ps.RecordSuccess("member2", 100*time.Millisecond)
	ps.RecordSuccess("member2", 150*time.Millisecond)

	success, failure, latency := ps.GetPeerStats("member2")

	if success != 2 {
		t.Errorf("expected 2 successes, got %d", success)
	}
	if failure != 0 {
		t.Errorf("expected 0 failures, got %d", failure)
	}
	if latency != 150*time.Millisecond {
		t.Errorf("expected latency 150ms, got %v", latency)
	}
}

func TestPeerSelector_RecordFailure(t *testing.T) {
	ps := NewPeerSelector("member1")

	ps.RecordFailure("member2")
	ps.RecordFailure("member2")
	ps.RecordFailure("member2")

	success, failure, _ := ps.GetPeerStats("member2")

	if success != 0 {
		t.Errorf("expected 0 successes, got %d", success)
	}
	if failure != 3 {
		t.Errorf("expected 3 failures, got %d", failure)
	}
}

func TestPeerSelector_ResetMetrics(t *testing.T) {
	ps := NewPeerSelector("member1")

	ps.RecordSuccess("member2", 100*time.Millisecond)
	ps.RecordFailure("member2")

	ps.ResetMetrics()

	success, failure, latency := ps.GetPeerStats("member2")

	if success != 0 {
		t.Errorf("expected 0 successes after reset, got %d", success)
	}
	if failure != 0 {
		t.Errorf("expected 0 failures after reset, got %d", failure)
	}
	if latency != 0 {
		t.Errorf("expected 0 latency after reset, got %v", latency)
	}
}

func TestPeerSelector_WeightedSelection_PrefersHealthyPeers(t *testing.T) {
	ps := NewPeerSelector("member1")

	// Set up metrics: healthy peers have success, unhealthy have failures
	ps.RecordSuccess("member2", 50*time.Millisecond)
	ps.RecordSuccess("member2", 50*time.Millisecond)
	ps.RecordSuccess("member2", 50*time.Millisecond)
	ps.RecordSuccess("member2", 50*time.Millisecond)
	ps.RecordSuccess("member2", 50*time.Millisecond)

	ps.RecordFailure("member3")
	ps.RecordFailure("member3")
	ps.RecordFailure("member3")
	ps.RecordFailure("member3")

	now := time.Now().UnixNano()
	// Use 4 members so that weighted random selection has more opportunity to work
	// (consistent hash neighbor takes 1 slot, leaving room for weighted selection)
	members := []*v1.FederationMember{
		{Uuid: "member2", State: v1.MemberState_MEMBER_STATE_ACTIVE, LastHeartbeatNs: now},
		{Uuid: "member3", State: v1.MemberState_MEMBER_STATE_ACTIVE, LastHeartbeatNs: now},
		{Uuid: "member4", State: v1.MemberState_MEMBER_STATE_ACTIVE, LastHeartbeatNs: now},
		{Uuid: "member5", State: v1.MemberState_MEMBER_STATE_ACTIVE, LastHeartbeatNs: now},
	}

	// Test that calculateWeight returns higher weight for healthy peer
	weight2 := ps.calculateWeight(members[0]) // member2 - healthy
	weight3 := ps.calculateWeight(members[1]) // member3 - unhealthy

	if weight2 <= weight3 {
		t.Errorf("healthy peer weight (%f) should be > unhealthy peer weight (%f)", weight2, weight3)
	}
}

func TestPeerSelector_CalculateWeight_RecentlyActive(t *testing.T) {
	ps := NewPeerSelector("member1")

	now := time.Now().UnixNano()

	// Recently active member (< 1 minute)
	recentMember := &v1.FederationMember{
		Uuid:            "member2",
		LastHeartbeatNs: now - int64(30*time.Second),
	}

	// Stale member (> 5 minutes)
	staleMember := &v1.FederationMember{
		Uuid:            "member3",
		LastHeartbeatNs: now - int64(10*time.Minute),
	}

	recentWeight := ps.calculateWeight(recentMember)
	staleWeight := ps.calculateWeight(staleMember)

	if recentWeight <= staleWeight {
		t.Errorf("recently active member weight (%f) should be > stale member weight (%f)",
			recentWeight, staleWeight)
	}
}

func TestPeerSelector_CalculateWeight_HighLatency(t *testing.T) {
	ps := NewPeerSelector("member1")

	now := time.Now().UnixNano()

	// Record latency for members
	ps.RecordSuccess("member2", 100*time.Millisecond) // Low latency
	ps.RecordSuccess("member3", 2*time.Second)        // High latency

	member2 := &v1.FederationMember{
		Uuid:            "member2",
		LastHeartbeatNs: now,
	}

	member3 := &v1.FederationMember{
		Uuid:            "member3",
		LastHeartbeatNs: now,
	}

	lowLatencyWeight := ps.calculateWeight(member2)
	highLatencyWeight := ps.calculateWeight(member3)

	if lowLatencyWeight <= highLatencyWeight {
		t.Errorf("low latency member weight (%f) should be > high latency member weight (%f)",
			lowLatencyWeight, highLatencyWeight)
	}
}

func TestHashString(t *testing.T) {
	// Hash should be deterministic
	hash1 := hashString("test")
	hash2 := hashString("test")

	if hash1 != hash2 {
		t.Error("hash should be deterministic")
	}

	// Different strings should have different hashes
	hash3 := hashString("different")
	if hash1 == hash3 {
		t.Error("different strings should have different hashes (with high probability)")
	}
}

// Helper function for generating member IDs
func memberID(n int) string {
	return string(rune('a'+n-2)) + "member" // Generates "amember", "bmember", etc.
}
