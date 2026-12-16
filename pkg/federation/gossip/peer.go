// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package gossip

import (
	"hash/fnv"
	"math/rand"
	"sort"
	"sync"
	"time"

	v1 "github.com/myriplane/pkg/apiobjects/v1"
)

// PeerSelector implements peer selection strategies for gossip protocol.
// For medium scale (10-50 members), it uses:
// - 2 random peers (epidemic spread)
// - 1 fixed neighbor (consistent hashing for reliability)
type PeerSelector struct {
	mu            sync.RWMutex
	localMemberID string
	rng           *rand.Rand

	// Metrics for adaptive selection
	peerLatency map[string]time.Duration
	peerSuccess map[string]int
	peerFailure map[string]int
}

// NewPeerSelector creates a new peer selector.
func NewPeerSelector(localMemberID string) *PeerSelector {
	return &PeerSelector{
		localMemberID: localMemberID,
		rng:           rand.New(rand.NewSource(time.Now().UnixNano())),
		peerLatency:   make(map[string]time.Duration),
		peerSuccess:   make(map[string]int),
		peerFailure:   make(map[string]int),
	}
}

// SelectPeers selects peers for a gossip round.
// Returns up to maxPeers members, combining random selection with consistent hashing.
func (ps *PeerSelector) SelectPeers(members []*v1.FederationMember, maxPeers int) []*v1.FederationMember {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	// Filter out local member and inactive members
	var candidates []*v1.FederationMember
	for _, m := range members {
		if m.Uuid == ps.localMemberID {
			continue
		}
		if m.State != v1.MemberState_MEMBER_STATE_ACTIVE {
			continue
		}
		candidates = append(candidates, m)
	}

	if len(candidates) == 0 {
		return nil
	}

	if len(candidates) <= maxPeers {
		return candidates
	}

	// For medium scale (10-50 members):
	// - 2 random peers with weighting based on health
	// - 1 consistent hash neighbor

	selected := make(map[string]*v1.FederationMember)

	// Add consistent hash neighbor first (for reliability)
	neighbor := ps.consistentHashNeighbor(candidates)
	if neighbor != nil {
		selected[neighbor.Uuid] = neighbor
	}

	// Add weighted random peers
	randomCount := maxPeers - len(selected)
	randomPeers := ps.weightedRandomSelect(candidates, randomCount, selected)
	for _, p := range randomPeers {
		selected[p.Uuid] = p
	}

	// Convert to slice
	result := make([]*v1.FederationMember, 0, len(selected))
	for _, m := range selected {
		result = append(result, m)
	}

	return result
}

// consistentHashNeighbor returns the next member in a consistent hash ring.
// This ensures each member always talks to at least one consistent peer.
func (ps *PeerSelector) consistentHashNeighbor(members []*v1.FederationMember) *v1.FederationMember {
	if len(members) == 0 {
		return nil
	}

	// Create sorted list by hash
	type hashedMember struct {
		member *v1.FederationMember
		hash   uint64
	}

	hashed := make([]hashedMember, 0, len(members)+1)

	// Hash all members
	for _, m := range members {
		hashed = append(hashed, hashedMember{
			member: m,
			hash:   hashString(m.Uuid),
		})
	}

	// Add local member to find our position
	localHash := hashString(ps.localMemberID)

	// Sort by hash
	sort.Slice(hashed, func(i, j int) bool {
		return hashed[i].hash < hashed[j].hash
	})

	// Find next member after local in the ring
	for _, hm := range hashed {
		if hm.hash > localHash {
			return hm.member
		}
	}

	// Wrap around to first member
	return hashed[0].member
}

// weightedRandomSelect selects n random peers with weighting based on health.
func (ps *PeerSelector) weightedRandomSelect(members []*v1.FederationMember, n int, exclude map[string]*v1.FederationMember) []*v1.FederationMember {
	// Build candidate list with weights
	type weightedMember struct {
		member *v1.FederationMember
		weight float64
	}

	var candidates []weightedMember
	var totalWeight float64

	for _, m := range members {
		if _, excluded := exclude[m.Uuid]; excluded {
			continue
		}

		weight := ps.calculateWeight(m)
		candidates = append(candidates, weightedMember{
			member: m,
			weight: weight,
		})
		totalWeight += weight
	}

	if len(candidates) == 0 {
		return nil
	}

	// Select n weighted random members
	var selected []*v1.FederationMember
	for i := 0; i < n && len(candidates) > 0; i++ {
		// Pick random point in weight space
		point := ps.rng.Float64() * totalWeight

		// Find member at that point
		cumulative := 0.0
		var idx int
		for idx = range candidates {
			cumulative += candidates[idx].weight
			if cumulative >= point {
				break
			}
		}

		// Add to selection
		selected = append(selected, candidates[idx].member)

		// Remove from candidates
		totalWeight -= candidates[idx].weight
		candidates = append(candidates[:idx], candidates[idx+1:]...)
	}

	return selected
}

// calculateWeight returns a weight for a member based on health metrics.
func (ps *PeerSelector) calculateWeight(m *v1.FederationMember) float64 {
	baseWeight := 1.0

	// Boost active/healthy members
	staleness := time.Since(time.Unix(0, m.LastHeartbeatNs))
	if staleness < time.Minute {
		baseWeight = 2.0 // Double weight for recently active
	} else if staleness > 5*time.Minute {
		baseWeight = 0.5 // Half weight for stale
	}

	// Adjust based on historical success rate
	success := ps.peerSuccess[m.Uuid]
	failure := ps.peerFailure[m.Uuid]
	total := success + failure

	if total > 0 {
		successRate := float64(success) / float64(total)
		// Scale between 0.5x and 1.5x based on success rate
		baseWeight *= 0.5 + successRate
	}

	// Penalize high-latency peers slightly
	if latency, ok := ps.peerLatency[m.Uuid]; ok {
		if latency > time.Second {
			baseWeight *= 0.5
		} else if latency > 500*time.Millisecond {
			baseWeight *= 0.8
		}
	}

	return baseWeight
}

// RecordSuccess records a successful gossip exchange with a peer.
func (ps *PeerSelector) RecordSuccess(memberID string, latency time.Duration) {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	ps.peerSuccess[memberID]++
	ps.peerLatency[memberID] = latency
}

// RecordFailure records a failed gossip exchange with a peer.
func (ps *PeerSelector) RecordFailure(memberID string) {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	ps.peerFailure[memberID]++
}

// ResetMetrics clears accumulated metrics for all peers.
func (ps *PeerSelector) ResetMetrics() {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	ps.peerLatency = make(map[string]time.Duration)
	ps.peerSuccess = make(map[string]int)
	ps.peerFailure = make(map[string]int)
}

// GetPeerStats returns statistics for a peer.
func (ps *PeerSelector) GetPeerStats(memberID string) (success, failure int, latency time.Duration) {
	ps.mu.RLock()
	defer ps.mu.RUnlock()

	return ps.peerSuccess[memberID], ps.peerFailure[memberID], ps.peerLatency[memberID]
}

// hashString computes a uint64 hash of a string.
func hashString(s string) uint64 {
	h := fnv.New64a()
	h.Write([]byte(s))
	return h.Sum64()
}
