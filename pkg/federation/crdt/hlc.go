// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

// Package crdt provides CRDT (Conflict-free Replicated Data Type) primitives
// for the myriplane federation system.
package crdt

import (
	"sync"
	"time"

	v1 "github.com/myriplane/pkg/apiobjects/v1"
)

// HLCClock implements a Hybrid Logical Clock as described in
// "Logical Physical Clocks and Consistent Snapshots in Globally Distributed Databases"
// by Kulkarni et al.
//
// The HLC combines a physical wall clock with a logical counter to provide:
// - Causal ordering: if event A happens-before event B, then HLC(A) < HLC(B)
// - Close to physical time: HLC timestamp is always close to wall clock
// - Unique timestamps: the (wall_time, logical, node_id) triple is unique
type HLCClock struct {
	mu       sync.Mutex
	lastTime int64  // Last wall time seen (nanoseconds)
	logical  uint32 // Logical counter for same wall_time
	nodeID   string // Node identifier for tie-breaking
}

// NewHLCClock creates a new HLC instance for the given node.
func NewHLCClock(nodeID string) *HLCClock {
	return &HLCClock{
		nodeID:   nodeID,
		lastTime: time.Now().UnixNano(),
	}
}

// Now generates a new HLC timestamp for a local event.
// This should be called when creating or modifying a local object.
func (h *HLCClock) Now() *v1.HLCTimestamp {
	h.mu.Lock()
	defer h.mu.Unlock()

	now := time.Now().UnixNano()

	if now > h.lastTime {
		// Wall clock has advanced, reset logical counter
		h.lastTime = now
		h.logical = 0
	} else {
		// Wall clock hasn't advanced (or went backwards), increment logical
		h.logical++
	}

	return &v1.HLCTimestamp{
		WallTimeNs: h.lastTime,
		Logical:    h.logical,
		NodeId:     h.nodeID,
	}
}

// Update updates the local HLC based on a received timestamp.
// This should be called when receiving a message from another node.
// It ensures the local clock is at least as advanced as the received timestamp.
// Returns a new timestamp for use in any response.
func (h *HLCClock) Update(received *v1.HLCTimestamp) *v1.HLCTimestamp {
	if received == nil {
		return h.Now()
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	now := time.Now().UnixNano()

	// Case 1: wall clock is ahead of both last and received
	if now > h.lastTime && now > received.WallTimeNs {
		h.lastTime = now
		h.logical = 0
	} else if h.lastTime > received.WallTimeNs {
		// Case 2: local last time is ahead of received
		h.logical++
	} else if received.WallTimeNs > h.lastTime {
		// Case 3: received is ahead of local
		h.lastTime = received.WallTimeNs
		h.logical = received.Logical + 1
	} else {
		// Case 4: same wall time, take max logical + 1
		if h.logical > received.Logical {
			h.logical++
		} else {
			h.logical = received.Logical + 1
		}
	}

	return &v1.HLCTimestamp{
		WallTimeNs: h.lastTime,
		Logical:    h.logical,
		NodeId:     h.nodeID,
	}
}

// CompareHLC compares two HLC timestamps.
// Returns:
//
//	-1 if a < b
//	 0 if a == b
//	+1 if a > b
func CompareHLC(a, b *v1.HLCTimestamp) int {
	if a == nil && b == nil {
		return 0
	}
	if a == nil {
		return -1
	}
	if b == nil {
		return 1
	}

	// Compare wall time first
	if a.WallTimeNs < b.WallTimeNs {
		return -1
	}
	if a.WallTimeNs > b.WallTimeNs {
		return 1
	}

	// Same wall time, compare logical counter
	if a.Logical < b.Logical {
		return -1
	}
	if a.Logical > b.Logical {
		return 1
	}

	// Same wall time and logical, compare node ID for total ordering
	if a.NodeId < b.NodeId {
		return -1
	}
	if a.NodeId > b.NodeId {
		return 1
	}

	return 0
}

// MaxHLC returns the maximum of two HLC timestamps.
func MaxHLC(a, b *v1.HLCTimestamp) *v1.HLCTimestamp {
	if CompareHLC(a, b) >= 0 {
		return a
	}
	return b
}

// HLCToTime converts an HLC timestamp to a Go time.Time (loses logical component).
func HLCToTime(hlc *v1.HLCTimestamp) time.Time {
	if hlc == nil {
		return time.Time{}
	}
	return time.Unix(0, hlc.WallTimeNs)
}
