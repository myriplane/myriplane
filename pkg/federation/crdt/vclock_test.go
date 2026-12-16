// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package crdt

import (
	"testing"
)

func TestCompareVClocks(t *testing.T) {
	tests := []struct {
		name     string
		a        map[string]uint64
		b        map[string]uint64
		expected VClockComparison
	}{
		{
			name:     "both nil",
			a:        nil,
			b:        nil,
			expected: VClockEqual,
		},
		{
			name:     "both empty",
			a:        map[string]uint64{},
			b:        map[string]uint64{},
			expected: VClockEqual,
		},
		{
			name:     "a nil, b empty",
			a:        nil,
			b:        map[string]uint64{},
			expected: VClockEqual,
		},
		{
			name:     "identical",
			a:        map[string]uint64{"n1": 5, "n2": 3},
			b:        map[string]uint64{"n1": 5, "n2": 3},
			expected: VClockEqual,
		},
		{
			name:     "a strictly before b (all less)",
			a:        map[string]uint64{"n1": 3, "n2": 2},
			b:        map[string]uint64{"n1": 5, "n2": 4},
			expected: VClockBefore,
		},
		{
			name:     "a before b (subset)",
			a:        map[string]uint64{"n1": 3},
			b:        map[string]uint64{"n1": 5, "n2": 4},
			expected: VClockBefore,
		},
		{
			name:     "a strictly after b (all greater)",
			a:        map[string]uint64{"n1": 5, "n2": 4},
			b:        map[string]uint64{"n1": 3, "n2": 2},
			expected: VClockAfter,
		},
		{
			name:     "a after b (superset)",
			a:        map[string]uint64{"n1": 5, "n2": 4},
			b:        map[string]uint64{"n1": 3},
			expected: VClockAfter,
		},
		{
			name:     "concurrent (different keys dominate)",
			a:        map[string]uint64{"n1": 5, "n2": 2},
			b:        map[string]uint64{"n1": 3, "n2": 4},
			expected: VClockConcurrent,
		},
		{
			name:     "concurrent (disjoint keys)",
			a:        map[string]uint64{"n1": 5},
			b:        map[string]uint64{"n2": 5},
			expected: VClockConcurrent,
		},
		{
			name:     "a before (one equal, one less)",
			a:        map[string]uint64{"n1": 5, "n2": 2},
			b:        map[string]uint64{"n1": 5, "n2": 4},
			expected: VClockBefore,
		},
		{
			name:     "a after (one equal, one greater)",
			a:        map[string]uint64{"n1": 5, "n2": 6},
			b:        map[string]uint64{"n1": 5, "n2": 4},
			expected: VClockAfter,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := CompareVClocks(tt.a, tt.b)
			if result != tt.expected {
				t.Errorf("expected %v, got %v", tt.expected, result)
			}
		})
	}
}

func TestMergeVClocks(t *testing.T) {
	tests := []struct {
		name     string
		a        map[string]uint64
		b        map[string]uint64
		expected map[string]uint64
	}{
		{
			name:     "both nil",
			a:        nil,
			b:        nil,
			expected: map[string]uint64{},
		},
		{
			name:     "a nil",
			a:        nil,
			b:        map[string]uint64{"n1": 5},
			expected: map[string]uint64{"n1": 5},
		},
		{
			name:     "b nil",
			a:        map[string]uint64{"n1": 5},
			b:        nil,
			expected: map[string]uint64{"n1": 5},
		},
		{
			name:     "disjoint keys",
			a:        map[string]uint64{"n1": 5},
			b:        map[string]uint64{"n2": 3},
			expected: map[string]uint64{"n1": 5, "n2": 3},
		},
		{
			name:     "overlapping keys (take max)",
			a:        map[string]uint64{"n1": 5, "n2": 2},
			b:        map[string]uint64{"n1": 3, "n2": 4},
			expected: map[string]uint64{"n1": 5, "n2": 4},
		},
		{
			name:     "complex merge",
			a:        map[string]uint64{"n1": 5, "n2": 2, "n3": 7},
			b:        map[string]uint64{"n1": 3, "n2": 4, "n4": 1},
			expected: map[string]uint64{"n1": 5, "n2": 4, "n3": 7, "n4": 1},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := MergeVClocks(tt.a, tt.b)

			if len(result) != len(tt.expected) {
				t.Errorf("expected %d entries, got %d", len(tt.expected), len(result))
				return
			}

			for k, v := range tt.expected {
				if result[k] != v {
					t.Errorf("expected %s=%d, got %d", k, v, result[k])
				}
			}
		})
	}
}

func TestIncrementVClock(t *testing.T) {
	tests := []struct {
		name     string
		vclock   map[string]uint64
		nodeID   string
		expected map[string]uint64
	}{
		{
			name:     "nil vclock",
			vclock:   nil,
			nodeID:   "n1",
			expected: map[string]uint64{"n1": 1},
		},
		{
			name:     "empty vclock",
			vclock:   map[string]uint64{},
			nodeID:   "n1",
			expected: map[string]uint64{"n1": 1},
		},
		{
			name:     "new node",
			vclock:   map[string]uint64{"n1": 5},
			nodeID:   "n2",
			expected: map[string]uint64{"n1": 5, "n2": 1},
		},
		{
			name:     "existing node",
			vclock:   map[string]uint64{"n1": 5, "n2": 3},
			nodeID:   "n1",
			expected: map[string]uint64{"n1": 6, "n2": 3},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := IncrementVClock(tt.vclock, tt.nodeID)

			if len(result) != len(tt.expected) {
				t.Errorf("expected %d entries, got %d", len(tt.expected), len(result))
				return
			}

			for k, v := range tt.expected {
				if result[k] != v {
					t.Errorf("expected %s=%d, got %d", k, v, result[k])
				}
			}
		})
	}
}

func TestVClockComparison_String(t *testing.T) {
	tests := []struct {
		cmp      VClockComparison
		expected string
	}{
		{VClockBefore, "before"},
		{VClockAfter, "after"},
		{VClockEqual, "equal"},
		{VClockConcurrent, "concurrent"},
		{VClockComparison(99), "unknown"},
	}

	for _, tt := range tests {
		t.Run(tt.expected, func(t *testing.T) {
			if tt.cmp.String() != tt.expected {
				t.Errorf("expected %s, got %s", tt.expected, tt.cmp.String())
			}
		})
	}
}

func TestVClockDominates(t *testing.T) {
	tests := []struct {
		name     string
		a        map[string]uint64
		b        map[string]uint64
		expected bool
	}{
		{
			name:     "a dominates (all greater)",
			a:        map[string]uint64{"n1": 5, "n2": 4},
			b:        map[string]uint64{"n1": 3, "n2": 2},
			expected: true,
		},
		{
			name:     "a dominates (equal and greater)",
			a:        map[string]uint64{"n1": 5, "n2": 4},
			b:        map[string]uint64{"n1": 5, "n2": 2},
			expected: true,
		},
		{
			name:     "a does not dominate (one less)",
			a:        map[string]uint64{"n1": 5, "n2": 1},
			b:        map[string]uint64{"n1": 3, "n2": 2},
			expected: false,
		},
		{
			name:     "equal clocks",
			a:        map[string]uint64{"n1": 5, "n2": 4},
			b:        map[string]uint64{"n1": 5, "n2": 4},
			expected: false, // dominates requires at least one strictly greater
		},
		{
			name:     "a dominates (superset)",
			a:        map[string]uint64{"n1": 5, "n2": 4},
			b:        map[string]uint64{"n1": 3},
			expected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := VClockDominates(tt.a, tt.b)
			if result != tt.expected {
				t.Errorf("expected %v, got %v", tt.expected, result)
			}
		})
	}
}
