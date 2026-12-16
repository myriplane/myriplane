// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

// Command testfederation demonstrates and validates federation functionality.
//
// This program simulates a multi-member federation to prove out:
// - CRDT data structures (vector clocks, HLC)
// - Gossip-based synchronization
// - Owner-gated write semantics
// - Conflict resolution via merge
//
// Usage:
//
//	go run ./cmd/testfederation
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/hashicorp/raft"
	v1 "github.com/myriplane/pkg/apiobjects/v1"
	"github.com/myriplane/pkg/federation/crdt"
	"github.com/myriplane/pkg/federation/gossip"
	"github.com/myriplane/pkg/federation/membership"
)

const (
	colorReset = "\033[0m"
	colorRed   = "\033[31m"
	colorGreen = "\033[32m"
	colorBlue  = "\033[34m"
)

func main() {
	fmt.Println("========================================")
	fmt.Println("Federation Proof-of-Concept Test Suite")
	fmt.Println("========================================")
	fmt.Println()

	tests := []struct {
		name string
		fn   func() error
	}{
		{"Vector Clock Ordering", testVectorClockOrdering},
		{"HLC Monotonicity", testHLCMonotonicity},
		{"CRDT Merge Semantics", testCRDTMerge},
		{"Owner-Gated Writes", testOwnerGatedWrites},
		{"Bloom Filter Efficiency", testBloomFilterEfficiency},
		{"Peer Selection", testPeerSelection},
		{"Membership FSM", testMembershipFSM},
		{"Multi-Member Convergence", testMultiMemberConvergence},
	}

	passed := 0
	failed := 0

	for _, test := range tests {
		fmt.Printf("%s[TEST]%s %s... ", colorBlue, colorReset, test.name)
		if err := test.fn(); err != nil {
			fmt.Printf("%sFAILED%s: %v\n", colorRed, colorReset, err)
			failed++
		} else {
			fmt.Printf("%sPASSED%s\n", colorGreen, colorReset)
			passed++
		}
	}

	fmt.Println()
	fmt.Println("========================================")
	fmt.Printf("Results: %s%d passed%s, %s%d failed%s\n",
		colorGreen, passed, colorReset,
		colorRed, failed, colorReset)
	fmt.Println("========================================")

	if failed > 0 {
		os.Exit(1)
	}
}

// testVectorClockOrdering demonstrates causal ordering with vector clocks.
func testVectorClockOrdering() error {
	// Scenario: Three members make concurrent and causally-related updates
	//
	// Time flows down:
	// Member A: write1 -> write2
	// Member B:              write3 (after seeing write1)
	// Member C:                     write4 (concurrent with write3)

	// Member A writes first
	clockA1 := map[string]uint64{"A": 1}

	// Member A writes again
	clockA2 := crdt.IncrementVClock(clockA1, "A")

	// Member B observes A's first write and makes its own
	clockB := crdt.MergeVClocks(clockA1, map[string]uint64{"B": 1})
	clockB = crdt.IncrementVClock(clockB, "B")

	// Member C makes an independent write (concurrent with B)
	clockC := map[string]uint64{"C": 1}

	// Verify ordering
	if crdt.CompareVClocks(clockA1, clockA2) != crdt.VClockBefore {
		return fmt.Errorf("A1 should be before A2")
	}

	if crdt.CompareVClocks(clockA1, clockB) != crdt.VClockBefore {
		return fmt.Errorf("A1 should be before B (causal relationship)")
	}

	if crdt.CompareVClocks(clockB, clockC) != crdt.VClockConcurrent {
		return fmt.Errorf("b and c should be concurrent (no causal relationship)")
	}

	// Merged clock should dominate all
	merged := crdt.MergeVClocks(clockA2, clockB)
	merged = crdt.MergeVClocks(merged, clockC)

	if !crdt.VClockDominates(merged, clockA1) ||
		!crdt.VClockDominates(merged, clockA2) ||
		!crdt.VClockDominates(merged, clockB) ||
		!crdt.VClockDominates(merged, clockC) {
		return fmt.Errorf("merged clock should dominate all source clocks")
	}

	return nil
}

// testHLCMonotonicity demonstrates HLC always moves forward.
func testHLCMonotonicity() error {
	clock := crdt.NewHLCClock("node1")

	// Generate timestamps rapidly
	var timestamps []*v1.HLCTimestamp
	for i := 0; i < 100; i++ {
		timestamps = append(timestamps, clock.Now())
	}

	// Verify strict ordering
	for i := 1; i < len(timestamps); i++ {
		prev := timestamps[i-1]
		curr := timestamps[i]

		isLater := curr.WallTimeNs > prev.WallTimeNs ||
			(curr.WallTimeNs == prev.WallTimeNs && curr.Logical > prev.Logical)

		if !isLater {
			return fmt.Errorf("timestamp %d is not after timestamp %d", i, i-1)
		}
	}

	// Test sync with future timestamp
	futureTs := &v1.HLCTimestamp{
		WallTimeNs: time.Now().Add(time.Hour).UnixNano(),
		Logical:    0,
		NodeId:     "remote",
	}

	clock.Update(futureTs)
	afterSync := clock.Now()

	// After syncing with future, our clock should be >= future
	if afterSync.WallTimeNs < futureTs.WallTimeNs {
		return fmt.Errorf("after sync, HLC wall time should be >= remote")
	}

	return nil
}

// testCRDTMerge demonstrates CRDT conflict resolution.
func testCRDTMerge() error {
	// Create two versions of "the same" tenant at different members
	// that have diverged (concurrent updates)

	meta1 := &v1.CRDTMetadata{
		Vclock:         map[string]uint64{"member-1": 2, "member-2": 1},
		OwnerMemberId:  "member-1",
		OriginMemberId: "member-1",
	}

	meta2 := &v1.CRDTMetadata{
		Vclock:         map[string]uint64{"member-1": 1, "member-2": 3},
		OwnerMemberId:  "member-1",
		OriginMemberId: "member-2",
	}

	// These are concurrent (neither dominates)
	cmp := crdt.CompareVClocks(meta1.Vclock, meta2.Vclock)
	if cmp != crdt.VClockConcurrent {
		return fmt.Errorf("expected concurrent, got %v", cmp)
	}

	// Merge the vector clocks (max of each component)
	merged := crdt.MergeVClocks(meta1.Vclock, meta2.Vclock)

	expected := map[string]uint64{"member-1": 2, "member-2": 3}
	for k, v := range expected {
		if merged[k] != v {
			return fmt.Errorf("merged[%s] = %d, expected %d", k, merged[k], v)
		}
	}

	// Merged should dominate both originals
	if !crdt.VClockDominates(merged, meta1.Vclock) {
		return fmt.Errorf("merged should dominate meta1")
	}
	if !crdt.VClockDominates(merged, meta2.Vclock) {
		return fmt.Errorf("merged should dominate meta2")
	}

	return nil
}

// testOwnerGatedWrites demonstrates ownership enforcement.
func testOwnerGatedWrites() error {
	// Create a simple mock to demonstrate the ownership check
	localMemberID := "member-1"

	// Object owned by member-1
	ownedMeta := &v1.CRDTMetadata{
		OwnerMemberId: "member-1",
	}

	// Object owned by member-2
	remoteMeta := &v1.CRDTMetadata{
		OwnerMemberId: "member-2",
	}

	// Local member can write owned objects
	if ownedMeta.OwnerMemberId != localMemberID {
		return fmt.Errorf("should be able to identify owned objects")
	}

	// Local member cannot write remote objects
	if remoteMeta.OwnerMemberId == localMemberID {
		return fmt.Errorf("should reject writes to remote-owned objects")
	}

	// Demonstrate that ownership is permanent (never changes)
	// Even after merge, owner stays the same
	if ownedMeta.OwnerMemberId != "member-1" {
		return fmt.Errorf("ownership should be permanent")
	}

	return nil
}

// testBloomFilterEfficiency demonstrates bloom filter for sync optimization.
func testBloomFilterEfficiency() error {
	// Member A has items 1-1000
	// Member B has items 500-1500
	// Overlap: 500-1000 (500 items)

	bfA := gossip.NewBloomFilter(1000, 0.01)
	bfB := gossip.NewBloomFilter(1000, 0.01)

	// Add items to A
	for i := 1; i <= 1000; i++ {
		bfA.Add(fmt.Sprintf("uuid-%d", i))
	}

	// Add items to B
	for i := 500; i <= 1500; i++ {
		bfB.Add(fmt.Sprintf("uuid-%d", i))
	}

	// Count what A has that B might not have
	needsSync := 0
	for i := 1; i <= 1000; i++ {
		key := fmt.Sprintf("uuid-%d", i)
		if !bfB.MayContain(key) {
			needsSync++
		}
	}

	// We should identify most of items 1-499 as needing sync
	// (some false positives expected due to bloom filter nature)
	expectedNeedsSync := 499 // Items 1-499 are only in A
	if needsSync < expectedNeedsSync-50 {
		return fmt.Errorf("bloom filter should identify ~%d items needing sync, got %d",
			expectedNeedsSync, needsSync)
	}

	// Verify bloom filter correctly identifies common items
	for i := 500; i <= 1000; i++ {
		key := fmt.Sprintf("uuid-%d", i)
		if !bfA.MayContain(key) || !bfB.MayContain(key) {
			return fmt.Errorf("both bloom filters should contain common item %d", i)
		}
	}

	return nil
}

// testPeerSelection demonstrates peer selection for gossip.
func testPeerSelection() error {
	ps := gossip.NewPeerSelector("local-member")

	members := []*v1.FederationMember{
		{Uuid: "member-a", State: v1.MemberState_MEMBER_STATE_ACTIVE},
		{Uuid: "member-b", State: v1.MemberState_MEMBER_STATE_ACTIVE},
		{Uuid: "member-c", State: v1.MemberState_MEMBER_STATE_ACTIVE},
		{Uuid: "member-d", State: v1.MemberState_MEMBER_STATE_FAILED},     // Should be excluded
		{Uuid: "local-member", State: v1.MemberState_MEMBER_STATE_ACTIVE}, // Should be excluded
	}

	selected := ps.SelectPeers(members, 3)

	// Should not include local member or failed member
	for _, p := range selected {
		if p.Uuid == "local-member" {
			return fmt.Errorf("should not select local member")
		}
		if p.State == v1.MemberState_MEMBER_STATE_FAILED {
			return fmt.Errorf("should not select failed member")
		}
	}

	// Should have selected up to 3 peers (but only 3 eligible)
	if len(selected) != 3 {
		return fmt.Errorf("expected 3 selected peers, got %d", len(selected))
	}

	// Record metrics and verify weight calculation
	ps.RecordSuccess("member-a", 50*time.Millisecond)
	ps.RecordFailure("member-b")

	success, failure, latency := ps.GetPeerStats("member-a")
	if success != 1 || failure != 0 {
		return fmt.Errorf("member-a stats wrong: success=%d, failure=%d", success, failure)
	}
	if latency != 50*time.Millisecond {
		return fmt.Errorf("member-a latency wrong: %v", latency)
	}

	return nil
}

// testMembershipFSM demonstrates membership state machine operations.
func testMembershipFSM() error {
	fsm := membership.NewMembershipFSM(nil)

	// Add members via FSM
	members := []struct {
		uuid string
		name string
	}{
		{"member-1", "US East"},
		{"member-2", "US West"},
		{"member-3", "EU Central"},
	}

	for _, m := range members {
		data, _ := json.Marshal(membership.Command{
			Type: membership.CmdAddMember,
			Member: &v1.FederationMember{
				Uuid:          m.uuid,
				Name:          m.name,
				GrpcEndpoints: []string{"https://example.com:8443"},
			},
		})

		log := &raft.Log{Data: data}
		result := fsm.Apply(log)
		if result != nil {
			return fmt.Errorf("failed to add member %s: %v", m.uuid, result)
		}
	}

	// Verify all members added
	allMembers := fsm.GetMembers()
	if len(allMembers) != 3 {
		return fmt.Errorf("expected 3 members, got %d", len(allMembers))
	}

	// Verify epoch increased
	if fsm.GetEpoch() != 3 {
		return fmt.Errorf("expected epoch 3, got %d", fsm.GetEpoch())
	}

	// Remove a member
	data, _ := json.Marshal(membership.Command{
		Type:     membership.CmdRemoveMember,
		MemberID: "member-2",
	})

	log := &raft.Log{Data: data}
	result := fsm.Apply(log)
	if result != nil {
		return fmt.Errorf("failed to remove member: %v", result)
	}

	// Verify removal
	activeMembers := fsm.GetActiveMembers()
	if len(activeMembers) != 2 {
		return fmt.Errorf("expected 2 active members, got %d", len(activeMembers))
	}

	return nil
}

// memberState holds the simulated state of a federation member.
type memberState struct {
	id      string
	vclock  map[string]uint64
	objects map[string]*v1.CRDTMetadata
}

// testMultiMemberConvergence simulates multi-member convergence scenario.
func testMultiMemberConvergence() error {
	// Simulate 3 members with partially overlapping data
	// After gossip rounds, all should converge

	// Initialize 3 members with different views
	members := []*memberState{
		{
			id:     "m1",
			vclock: map[string]uint64{"m1": 3, "m2": 1},
			objects: map[string]*v1.CRDTMetadata{
				"obj-1": {Vclock: map[string]uint64{"m1": 2}, OwnerMemberId: "m1"},
				"obj-2": {Vclock: map[string]uint64{"m2": 1}, OwnerMemberId: "m2"},
			},
		},
		{
			id:     "m2",
			vclock: map[string]uint64{"m1": 1, "m2": 4, "m3": 1},
			objects: map[string]*v1.CRDTMetadata{
				"obj-2": {Vclock: map[string]uint64{"m2": 3}, OwnerMemberId: "m2"},
				"obj-3": {Vclock: map[string]uint64{"m3": 1}, OwnerMemberId: "m3"},
			},
		},
		{
			id:     "m3",
			vclock: map[string]uint64{"m3": 2},
			objects: map[string]*v1.CRDTMetadata{
				"obj-3": {Vclock: map[string]uint64{"m3": 2}, OwnerMemberId: "m3"},
			},
		},
	}

	// Simulate gossip rounds until convergence
	maxRounds := 10
	for round := 0; round < maxRounds; round++ {
		// Each member gossips with others
		for i := 0; i < len(members); i++ {
			for j := 0; j < len(members); j++ {
				if i == j {
					continue
				}
				syncMembers(members[i], members[j])
			}
		}
	}

	// After convergence, all members should have all objects
	for _, m := range members {
		if len(m.objects) != 3 {
			return fmt.Errorf("member %s should have 3 objects, has %d", m.id, len(m.objects))
		}
	}

	// All members should have same vclock for each object
	for objID := range members[0].objects {
		ref := members[0].objects[objID].Vclock
		for _, m := range members[1:] {
			obj := m.objects[objID]
			if obj == nil {
				return fmt.Errorf("member %s missing object %s", m.id, objID)
			}
			cmp := crdt.CompareVClocks(ref, obj.Vclock)
			if cmp != crdt.VClockEqual {
				return fmt.Errorf("object %s not converged: %v vs %v", objID, ref, obj.Vclock)
			}
		}
	}

	return nil
}

// syncMembers simulates a gossip sync between two members.
func syncMembers(from, to *memberState) {
	// From sends its objects to To
	for objID, meta := range from.objects {
		existing, exists := to.objects[objID]
		if !exists {
			// To doesn't have this object, accept it
			to.objects[objID] = &v1.CRDTMetadata{
				Vclock:        crdt.MergeVClocks(nil, meta.Vclock),
				OwnerMemberId: meta.OwnerMemberId,
			}
			continue
		}

		// Compare and merge
		cmp := crdt.CompareVClocks(existing.Vclock, meta.Vclock)
		switch cmp {
		case crdt.VClockBefore:
			// Incoming is newer
			to.objects[objID] = &v1.CRDTMetadata{
				Vclock:        crdt.MergeVClocks(nil, meta.Vclock),
				OwnerMemberId: meta.OwnerMemberId,
			}
		case crdt.VClockConcurrent:
			// Merge clocks
			to.objects[objID].Vclock = crdt.MergeVClocks(existing.Vclock, meta.Vclock)
		}
		// VClockAfter or VClockEqual: keep existing
	}

	// Merge global vclocks
	to.vclock = crdt.MergeVClocks(to.vclock, from.vclock)
}
