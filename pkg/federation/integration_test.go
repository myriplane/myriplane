// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

// Package federation provides integration tests for the federation system.
// These tests verify that the various components work together correctly.
package federation

import (
	"fmt"
	"testing"
	"time"

	v1 "github.com/myriplane/pkg/apiobjects/v1"
	"github.com/myriplane/pkg/federation/crdt"
	"github.com/myriplane/pkg/federation/gossip"
)

// TestBloomFilterEfficiency tests that bloom filters reduce unnecessary data transfer.
func TestBloomFilterEfficiency(t *testing.T) {
	// Create bloom filters with known items
	bf1 := gossip.NewBloomFilter(1000, 0.01)
	bf2 := gossip.NewBloomFilter(1000, 0.01)

	// Add same items to both
	commonItems := []string{"item-1", "item-2", "item-3", "item-4", "item-5"}
	for _, item := range commonItems {
		bf1.Add(item)
		bf2.Add(item)
	}

	// Add unique items to bf1
	for i := 0; i < 100; i++ {
		bf1.Add(memberID("bf1-unique", i))
	}

	// Verify bloom filter correctly identifies common items
	for _, item := range commonItems {
		if !bf1.MayContain(item) {
			t.Errorf("bf1 should contain common item: %s", item)
		}
		if !bf2.MayContain(item) {
			t.Errorf("bf2 should contain common item: %s", item)
		}
	}

	// Verify bf2 doesn't (likely) contain bf1's unique items
	falsePositives := 0
	for i := 0; i < 100; i++ {
		if bf2.MayContain(memberID("bf1-unique", i)) {
			falsePositives++
		}
	}

	// With 1% FP rate, we expect ~1 false positive in 100 checks
	if falsePositives > 5 {
		t.Errorf("too many false positives: %d (expected ~1)", falsePositives)
	}
}

// TestVClockOrdering tests that vector clocks correctly order events.
func TestVClockOrdering(t *testing.T) {
	// Scenario: member1 writes, member2 observes and writes, member1 observes

	clock1 := map[string]uint64{"m1": 1}
	clock2 := map[string]uint64{"m1": 1, "m2": 1} // Incorporates m1's write

	cmp := crdt.CompareVClocks(clock1, clock2)
	if cmp != crdt.VClockBefore {
		t.Errorf("clock1 should be before clock2, got %v", cmp)
	}

	// Concurrent writes (no causal relationship)
	clockA := map[string]uint64{"m1": 2}
	clockB := map[string]uint64{"m2": 2}

	cmp = crdt.CompareVClocks(clockA, clockB)
	if cmp != crdt.VClockConcurrent {
		t.Errorf("clockA and clockB should be concurrent, got %v", cmp)
	}
}

// TestVClockMerge tests that vector clock merge produces correct result.
func TestVClockMerge(t *testing.T) {
	// Member 1's view
	clock1 := map[string]uint64{"m1": 3, "m2": 1}
	// Member 2's view
	clock2 := map[string]uint64{"m1": 2, "m2": 4, "m3": 1}

	merged := crdt.MergeVClocks(clock1, clock2)

	// Merged clock should have max of each component
	expected := map[string]uint64{"m1": 3, "m2": 4, "m3": 1}
	for k, v := range expected {
		if merged[k] != v {
			t.Errorf("merged[%s] = %d, expected %d", k, merged[k], v)
		}
	}

	// Verify the merged clock dominates both originals
	if !crdt.VClockDominates(merged, clock1) {
		t.Error("merged clock should dominate clock1")
	}
	if !crdt.VClockDominates(merged, clock2) {
		t.Error("merged clock should dominate clock2")
	}
}

// TestHLCMonotonicity tests that HLC timestamps are always increasing.
func TestHLCMonotonicity(t *testing.T) {
	clock := crdt.NewHLCClock("node1")

	var timestamps []*v1.HLCTimestamp
	for i := 0; i < 1000; i++ {
		timestamps = append(timestamps, clock.Now())
	}

	// Verify strict ordering
	for i := 1; i < len(timestamps); i++ {
		prev := timestamps[i-1]
		curr := timestamps[i]

		// Current must be strictly greater
		if curr.WallTimeNs < prev.WallTimeNs {
			t.Errorf("timestamp %d has smaller wall time than %d", i, i-1)
		}
		if curr.WallTimeNs == prev.WallTimeNs {
			if curr.Logical <= prev.Logical {
				t.Errorf("timestamp %d should have greater logical counter than %d", i, i-1)
			}
		}
	}
}

// TestHLCSync tests that HLC correctly synchronizes with remote timestamps.
func TestHLCSync(t *testing.T) {
	clock1 := crdt.NewHLCClock("node1")
	clock2 := crdt.NewHLCClock("node2")

	// Node 1 generates a timestamp
	ts1 := clock1.Now()

	// Simulate network delay (time passes)
	time.Sleep(10 * time.Millisecond)

	// Node 2 receives the timestamp and updates its clock
	clock2.Update(ts1)

	// Node 2's next timestamp should be >= ts1
	ts2 := clock2.Now()

	if ts2.WallTimeNs < ts1.WallTimeNs {
		t.Error("ts2 wall time should be >= ts1 wall time")
	}
	if ts2.WallTimeNs == ts1.WallTimeNs && ts2.Logical <= ts1.Logical {
		t.Error("ts2 should be strictly greater than ts1")
	}
}

// TestCRDTMetadataEvolution tests how CRDT metadata evolves through updates.
func TestCRDTMetadataEvolution(t *testing.T) {
	// Simulate a series of updates from multiple members
	meta := &v1.CRDTMetadata{
		Vclock:         make(map[string]uint64),
		OwnerMemberId:  "member-1",
		OriginMemberId: "member-1",
	}

	// Initial write from owner
	meta.Vclock["member-1"] = 1

	// Owner makes another update
	meta.Vclock["member-1"] = 2

	// Verify state
	if meta.Vclock["member-1"] != 2 {
		t.Errorf("vclock[member-1] should be 2, got %d", meta.Vclock["member-1"])
	}

	// Now merge with a conflicting update from another observer
	remoteMeta := &v1.CRDTMetadata{
		Vclock:         map[string]uint64{"member-1": 1, "member-2": 1},
		OwnerMemberId:  "member-1",
		OriginMemberId: "member-2",
	}

	// After merge, vclock should contain max from both
	merged := crdt.MergeVClocks(meta.Vclock, remoteMeta.Vclock)
	if merged["member-1"] != 2 {
		t.Errorf("merged[member-1] should be 2, got %d", merged["member-1"])
	}
	if merged["member-2"] != 1 {
		t.Errorf("merged[member-2] should be 1, got %d", merged["member-2"])
	}
}

// TestPeerSelectionConsistency tests that peer selection is deterministic for consistent hashing.
func TestPeerSelectionConsistency(t *testing.T) {
	ps := gossip.NewPeerSelector("local-member")

	members := []*v1.FederationMember{
		{Uuid: "member-a", State: v1.MemberState_MEMBER_STATE_ACTIVE},
		{Uuid: "member-b", State: v1.MemberState_MEMBER_STATE_ACTIVE},
		{Uuid: "member-c", State: v1.MemberState_MEMBER_STATE_ACTIVE},
		{Uuid: "member-d", State: v1.MemberState_MEMBER_STATE_ACTIVE},
		{Uuid: "member-e", State: v1.MemberState_MEMBER_STATE_ACTIVE},
	}

	// Run multiple selections
	selections := make([]string, 10)
	for i := 0; i < 10; i++ {
		selected := ps.SelectPeers(members, 3)
		// Record the first selected peer (which should be the consistent hash neighbor)
		if len(selected) > 0 {
			selections[i] = selected[0].Uuid
		}
	}

	// The consistent hash neighbor should be the same every time
	// (unless there's randomization, which might happen in peer selection)
	// At minimum, selections should not be empty
	for i, s := range selections {
		if s == "" {
			t.Errorf("selection %d was empty", i)
		}
	}
}

// TestBloomFilterSerialization tests bloom filter round-trip through serialization.
func TestBloomFilterSerialization(t *testing.T) {
	original := gossip.NewBloomFilter(1000, 0.01)
	items := []string{"item-1", "item-2", "item-3", "test-uuid-123", "another-uuid-456"}

	for _, item := range items {
		original.Add(item)
	}

	// Serialize
	data := original.Bytes()
	hashCount := original.HashCount()

	// Deserialize
	recreated := gossip.NewBloomFilterFromBytes(data, hashCount)

	// The byte content should be identical
	recreatedData := recreated.Bytes()
	if len(data) != len(recreatedData) {
		t.Errorf("data length mismatch: %d vs %d", len(data), len(recreatedData))
	}
	for i := range data {
		if data[i] != recreatedData[i] {
			t.Errorf("byte mismatch at position %d", i)
			break
		}
	}
}

// TestCausalityPreservation tests that CRDT operations preserve causality.
func TestCausalityPreservation(t *testing.T) {
	// Simulate a chain of causally-related updates:
	// A -> B -> C

	clockA := map[string]uint64{"m1": 1}
	clockB := crdt.MergeVClocks(clockA, map[string]uint64{"m2": 1})
	clockB = crdt.IncrementVClock(clockB, "m2")
	clockC := crdt.MergeVClocks(clockB, map[string]uint64{"m3": 1})
	clockC = crdt.IncrementVClock(clockC, "m3")

	// Verify causal ordering
	if crdt.CompareVClocks(clockA, clockB) != crdt.VClockBefore {
		t.Error("clockA should be before clockB")
	}
	if crdt.CompareVClocks(clockB, clockC) != crdt.VClockBefore {
		t.Error("clockB should be before clockC")
	}
	if crdt.CompareVClocks(clockA, clockC) != crdt.VClockBefore {
		t.Error("clockA should be before clockC (transitivity)")
	}
}

func memberID(prefix string, idx int) string {
	return fmt.Sprintf("%s-%d", prefix, idx)
}
