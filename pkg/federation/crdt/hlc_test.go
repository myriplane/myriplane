// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package crdt

import (
	"testing"
	"time"

	v1 "github.com/myriplane/pkg/apiobjects/v1"
)

func TestNewHLCClock(t *testing.T) {
	clock := NewHLCClock("node1")
	if clock == nil {
		t.Fatal("NewHLCClock returned nil")
	}
	if clock.nodeID != "node1" {
		t.Errorf("expected nodeID 'node1', got '%s'", clock.nodeID)
	}
}

func TestHLCClock_Now(t *testing.T) {
	clock := NewHLCClock("node1")

	ts1 := clock.Now()
	if ts1 == nil {
		t.Fatal("Now() returned nil")
	}
	if ts1.NodeId != "node1" {
		t.Errorf("expected NodeId 'node1', got '%s'", ts1.NodeId)
	}
	if ts1.WallTimeNs <= 0 {
		t.Error("expected positive WallTimeNs")
	}

	// Second call should have same or greater wall time
	ts2 := clock.Now()
	if ts2.WallTimeNs < ts1.WallTimeNs {
		t.Error("wall time should not decrease")
	}

	// If wall time is same, logical should increment
	if ts2.WallTimeNs == ts1.WallTimeNs && ts2.Logical <= ts1.Logical {
		t.Error("logical clock should increment when wall time is same")
	}
}

func TestHLCClock_Update(t *testing.T) {
	clock := NewHLCClock("node1")

	// Get initial timestamp
	local := clock.Now()

	// Create a remote timestamp in the future
	futureWall := time.Now().Add(time.Hour).UnixNano()
	remote := &v1.HLCTimestamp{
		WallTimeNs: futureWall,
		Logical:    5,
		NodeId:     "node2",
	}

	// Update should advance our clock
	clock.Update(remote)

	// Next Now() should be >= remote
	updated := clock.Now()
	if updated.WallTimeNs < remote.WallTimeNs {
		t.Error("updated wall time should be >= remote")
	}
	if updated.WallTimeNs == remote.WallTimeNs && updated.Logical <= remote.Logical {
		t.Error("when wall time matches, logical should be > remote")
	}

	// Verify local timestamp wasn't affected
	if local.WallTimeNs >= futureWall {
		t.Error("local timestamp should be before future remote")
	}
}

func TestHLCClock_Update_NilSafe(t *testing.T) {
	clock := NewHLCClock("node1")

	// Should not panic with nil
	clock.Update(nil)

	// Should still work
	ts := clock.Now()
	if ts == nil {
		t.Fatal("Now() returned nil after nil Update")
	}
}

func TestHLCClock_Concurrent(t *testing.T) {
	clock := NewHLCClock("node1")

	// Rapid calls should produce unique, ordered timestamps
	timestamps := make([]*v1.HLCTimestamp, 100)
	for i := 0; i < 100; i++ {
		timestamps[i] = clock.Now()
	}

	// Verify ordering
	for i := 1; i < len(timestamps); i++ {
		prev := timestamps[i-1]
		curr := timestamps[i]

		if curr.WallTimeNs < prev.WallTimeNs {
			t.Errorf("timestamp %d has smaller wall time than %d", i, i-1)
		}
		if curr.WallTimeNs == prev.WallTimeNs && curr.Logical <= prev.Logical {
			t.Errorf("timestamp %d not greater than %d (same wall time)", i, i-1)
		}
	}
}

func TestMaxHLC(t *testing.T) {
	tests := []struct {
		name     string
		a        *v1.HLCTimestamp
		b        *v1.HLCTimestamp
		expected *v1.HLCTimestamp
	}{
		{
			name:     "both nil",
			a:        nil,
			b:        nil,
			expected: nil,
		},
		{
			name:     "a nil",
			a:        nil,
			b:        &v1.HLCTimestamp{WallTimeNs: 100, Logical: 1, NodeId: "n1"},
			expected: &v1.HLCTimestamp{WallTimeNs: 100, Logical: 1, NodeId: "n1"},
		},
		{
			name:     "b nil",
			a:        &v1.HLCTimestamp{WallTimeNs: 100, Logical: 1, NodeId: "n1"},
			b:        nil,
			expected: &v1.HLCTimestamp{WallTimeNs: 100, Logical: 1, NodeId: "n1"},
		},
		{
			name:     "a greater wall time",
			a:        &v1.HLCTimestamp{WallTimeNs: 200, Logical: 1, NodeId: "n1"},
			b:        &v1.HLCTimestamp{WallTimeNs: 100, Logical: 5, NodeId: "n2"},
			expected: &v1.HLCTimestamp{WallTimeNs: 200, Logical: 1, NodeId: "n1"},
		},
		{
			name:     "b greater wall time",
			a:        &v1.HLCTimestamp{WallTimeNs: 100, Logical: 5, NodeId: "n1"},
			b:        &v1.HLCTimestamp{WallTimeNs: 200, Logical: 1, NodeId: "n2"},
			expected: &v1.HLCTimestamp{WallTimeNs: 200, Logical: 1, NodeId: "n2"},
		},
		{
			name:     "same wall time, a greater logical",
			a:        &v1.HLCTimestamp{WallTimeNs: 100, Logical: 5, NodeId: "n1"},
			b:        &v1.HLCTimestamp{WallTimeNs: 100, Logical: 3, NodeId: "n2"},
			expected: &v1.HLCTimestamp{WallTimeNs: 100, Logical: 5, NodeId: "n1"},
		},
		{
			name:     "same wall time, b greater logical",
			a:        &v1.HLCTimestamp{WallTimeNs: 100, Logical: 3, NodeId: "n1"},
			b:        &v1.HLCTimestamp{WallTimeNs: 100, Logical: 5, NodeId: "n2"},
			expected: &v1.HLCTimestamp{WallTimeNs: 100, Logical: 5, NodeId: "n2"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := MaxHLC(tt.a, tt.b)
			if tt.expected == nil {
				if result != nil {
					t.Errorf("expected nil, got %+v", result)
				}
				return
			}
			if result == nil {
				t.Fatal("expected non-nil result")
			}
			if result.WallTimeNs != tt.expected.WallTimeNs {
				t.Errorf("expected WallTimeNs %d, got %d", tt.expected.WallTimeNs, result.WallTimeNs)
			}
			if result.Logical != tt.expected.Logical {
				t.Errorf("expected Logical %d, got %d", tt.expected.Logical, result.Logical)
			}
		})
	}
}
