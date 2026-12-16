// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package gossip

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	v1 "github.com/myriplane/pkg/apiobjects/v1"
	"github.com/myriplane/pkg/federation/crdt"
)

// Handler provides HTTP handlers for gossip endpoints.
type Handler struct {
	store   crdt.CRDTStore
	members MemberProvider

	// MaxDeltasPerResponse limits the number of deltas in a response.
	MaxDeltasPerResponse int
}

// NewHandler creates a new gossip HTTP handler.
func NewHandler(store crdt.CRDTStore, members MemberProvider) *Handler {
	return &Handler{
		store:                store,
		members:              members,
		MaxDeltasPerResponse: 100,
	}
}

// HandleSync handles POST /federation/v1/gossip/sync
// This is the main push-pull synchronization endpoint.
func (h *Handler) HandleSync(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req v1.GossipSyncRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("failed to decode request: %v", err), http.StatusBadRequest)
		return
	}

	ctx := r.Context()

	// Process incoming deltas
	var ackedUUIDs []string
	for _, delta := range req.Deltas {
		if err := h.processIncomingDelta(ctx, delta); err != nil {
			fmt.Printf("gossip: failed to process delta %s: %v\n", delta.ObjectUuid, err)
			continue
		}
		ackedUUIDs = append(ackedUUIDs, delta.ObjectUuid)
	}

	// Build bloom filter from request
	var bloom *BloomFilter
	if len(req.KnownObjectsBloom) > 0 {
		bloom = NewBloomFilterFromBytes(req.KnownObjectsBloom, int(req.BloomHashCount))
	}

	// Get deltas the peer might not have
	maxDeltas := int(req.MaxResponseDeltas)
	if maxDeltas <= 0 || maxDeltas > h.MaxDeltasPerResponse {
		maxDeltas = h.MaxDeltasPerResponse
	}

	deltas, err := h.getDeltasForPeer(ctx, req.SenderMemberId, bloom, maxDeltas)
	if err != nil {
		fmt.Printf("gossip: failed to get deltas for peer: %v\n", err)
	}

	// Build response
	resp := &v1.GossipSyncResponse{
		ResponderMemberId: h.members.GetLocalMemberID(),
		ResponderEpoch:    h.members.GetCurrentEpoch(),
		Deltas:            deltas,
		AckedUuids:        ackedUUIDs,
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		http.Error(w, fmt.Sprintf("failed to encode response: %v", err), http.StatusInternalServerError)
		return
	}
}

// HandleFullSync handles POST /federation/v1/gossip/full
// This is for anti-entropy full synchronization.
func (h *Handler) HandleFullSync(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req v1.GossipSyncRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("failed to decode request: %v", err), http.StatusBadRequest)
		return
	}

	ctx := r.Context()

	maxDeltas := int(req.MaxResponseDeltas)
	if maxDeltas <= 0 || maxDeltas > 1000 {
		maxDeltas = 1000
	}

	// Get all replicated objects
	deltas, hasMore, continuationToken, err := h.getAllDeltas(ctx, req.ContinuationToken, maxDeltas)
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to get deltas: %v", err), http.StatusInternalServerError)
		return
	}

	resp := &v1.GossipSyncResponse{
		ResponderMemberId: h.members.GetLocalMemberID(),
		ResponderEpoch:    h.members.GetCurrentEpoch(),
		Deltas:            deltas,
		HasMore:           hasMore,
		ContinuationToken: continuationToken,
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		http.Error(w, fmt.Sprintf("failed to encode response: %v", err), http.StatusInternalServerError)
		return
	}
}

// HandleHealth handles GET /federation/v1/gossip/health
func (h *Handler) HandleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	resp := struct {
		Status   string `json:"status"`
		MemberID string `json:"member_id"`
		Epoch    uint64 `json:"epoch"`
	}{
		Status:   "healthy",
		MemberID: h.members.GetLocalMemberID(),
		Epoch:    h.members.GetCurrentEpoch(),
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		http.Error(w, fmt.Sprintf("failed to encode response: %v", err), http.StatusInternalServerError)
		return
	}
}

// processIncomingDelta processes a delta received from a peer.
func (h *Handler) processIncomingDelta(ctx context.Context, delta *v1.GossipDelta) error {
	if delta.Operation == v1.DeltaOperation_DELTA_DELETE {
		// Handle tombstone
		key := h.store.Join("replicated", delta.ObjectType+"s", delta.ObjectUuid)
		return h.store.MarkTombstone(ctx, key)
	}

	// Merge the incoming object
	key := h.store.Join("replicated", delta.ObjectType+"s", delta.ObjectUuid)

	// Create a CRDT object from the delta
	obj, err := h.createObjectFromDelta(delta)
	if err != nil {
		return fmt.Errorf("failed to create object from delta: %w", err)
	}

	// Merge with existing (if any)
	_, _, err = h.store.MergeReplicated(ctx, key, obj)
	return err
}

// createObjectFromDelta creates a CRDTObject from a GossipDelta.
func (h *Handler) createObjectFromDelta(delta *v1.GossipDelta) (crdt.CRDTObject, error) {
	switch delta.ObjectType {
	case "tenant":
		var wrapper v1.TenantCRDTWrapper
		if err := json.Unmarshal(delta.ObjectData, &wrapper); err != nil {
			return nil, err
		}
		return v1.NewTenantCRDTAdapterFromWrapper(&wrapper, delta.Crdt), nil

	case "vc_location":
		var loc v1.VCLocation
		if err := json.Unmarshal(delta.ObjectData, &loc); err != nil {
			return nil, err
		}
		return v1.NewVCLocationAdapter(&loc), nil

	case "cluster_summary":
		var summary v1.ClusterSummary
		if err := json.Unmarshal(delta.ObjectData, &summary); err != nil {
			return nil, err
		}
		return v1.NewClusterSummaryAdapter(&summary), nil

	default:
		return nil, fmt.Errorf("unknown object type: %s", delta.ObjectType)
	}
}

// getDeltasForPeer returns deltas that the peer might not have.
func (h *Handler) getDeltasForPeer(ctx context.Context, peerID string, bloom *BloomFilter, limit int) ([]*v1.GossipDelta, error) {
	// Get outbox entries targeted for this peer or not yet ACKed
	entries, err := h.store.GetOutboxEntries(ctx, limit)
	if err != nil {
		return nil, err
	}

	var deltas []*v1.GossipDelta
	for _, entry := range entries {
		if entry.Delta == nil {
			continue
		}

		// If peer has a bloom filter, check if they might already have this object
		if bloom != nil && bloom.MayContain(entry.Delta.ObjectUuid) {
			continue // Peer probably already has this
		}

		deltas = append(deltas, entry.Delta)

		if len(deltas) >= limit {
			break
		}
	}

	return deltas, nil
}

// getAllDeltas returns all replicated objects for full sync.
func (h *Handler) getAllDeltas(ctx context.Context, continuationToken string, limit int) ([]*v1.GossipDelta, bool, string, error) {
	// Get changes since version (0 for full sync)
	var version int64
	if continuationToken != "" {
		// Parse continuation token as version
		_, _ = fmt.Sscanf(continuationToken, "%d", &version)
	}

	changes, err := h.store.GetChangesSince(ctx, version)
	if err != nil {
		return nil, false, "", err
	}

	if len(changes) <= limit {
		return changes, false, "", nil
	}

	// Return limited results with continuation
	nextVersion := version + int64(limit)
	return changes[:limit], true, fmt.Sprintf("%d", nextVersion), nil
}

// RegisterRoutes registers the gossip HTTP routes with a ServeMux.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/federation/v1/gossip/sync", h.HandleSync)
	mux.HandleFunc("/federation/v1/gossip/full", h.HandleFullSync)
	mux.HandleFunc("/federation/v1/gossip/health", h.HandleHealth)
}
