// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package gossip

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	v1 "github.com/myriplane/pkg/apiobjects/v1"
	"github.com/myriplane/pkg/federation/crdt"
)

// MemberProvider provides access to federation members.
type MemberProvider interface {
	GetActiveMembers() []*v1.FederationMember
	GetLocalMemberID() string
	GetCurrentEpoch() uint64
}

// GossipConfig configures the gossip service.
type GossipConfig struct {
	// GossipInterval is how often to run gossip rounds.
	GossipInterval time.Duration

	// AntiEntropyInterval is how often to run full anti-entropy sync.
	AntiEntropyInterval time.Duration

	// MaxPeers is the maximum number of peers to contact per round.
	MaxPeers int

	// MaxDeltasPerSync is the maximum number of deltas to send per sync.
	MaxDeltasPerSync int

	// HTTPClient for outbound requests (should have mTLS configured).
	HTTPClient *http.Client

	// ExpectedMembers for bloom filter sizing.
	ExpectedMembers int

	// BloomFalsePositiveRate for bloom filter sizing.
	BloomFalsePositiveRate float64
}

// DefaultGossipConfig returns a GossipConfig with sensible defaults.
func DefaultGossipConfig() GossipConfig {
	return GossipConfig{
		GossipInterval:         time.Second,
		AntiEntropyInterval:    time.Hour,
		MaxPeers:               3,
		MaxDeltasPerSync:       100,
		HTTPClient:             &http.Client{Timeout: 30 * time.Second},
		ExpectedMembers:        50,
		BloomFalsePositiveRate: 0.01,
	}
}

// GossipService manages gossip-based CRDT synchronization.
type GossipService struct {
	config   GossipConfig
	store    crdt.CRDTStore
	members  MemberProvider
	selector *PeerSelector

	mu         sync.RWMutex
	running    bool
	shutdownCh chan struct{}
	wg         sync.WaitGroup

	// Metrics
	syncRounds    int64
	deltasent     int64
	deltaReceived int64
	syncErrors    int64
}

// NewGossipService creates a new gossip service.
func NewGossipService(config GossipConfig, store crdt.CRDTStore, members MemberProvider) *GossipService {
	if config.HTTPClient == nil {
		config.HTTPClient = &http.Client{Timeout: 30 * time.Second}
	}

	return &GossipService{
		config:     config,
		store:      store,
		members:    members,
		selector:   NewPeerSelector(members.GetLocalMemberID()),
		shutdownCh: make(chan struct{}),
	}
}

// Start begins the gossip service background loops.
func (g *GossipService) Start() error {
	g.mu.Lock()
	if g.running {
		g.mu.Unlock()
		return fmt.Errorf("gossip service already running")
	}
	g.running = true
	g.shutdownCh = make(chan struct{})
	g.mu.Unlock()

	// Start gossip loop
	g.wg.Add(1)
	go g.gossipLoop()

	// Start anti-entropy loop
	g.wg.Add(1)
	go g.antiEntropyLoop()

	// Start outbox processor
	g.wg.Add(1)
	go g.outboxProcessor()

	return nil
}

// Stop gracefully shuts down the gossip service.
func (g *GossipService) Stop() {
	g.mu.Lock()
	if !g.running {
		g.mu.Unlock()
		return
	}
	g.running = false
	close(g.shutdownCh)
	g.mu.Unlock()

	g.wg.Wait()
}

// gossipLoop runs periodic gossip rounds.
func (g *GossipService) gossipLoop() {
	defer g.wg.Done()

	ticker := time.NewTicker(g.config.GossipInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			g.runGossipRound()
		case <-g.shutdownCh:
			return
		}
	}
}

// antiEntropyLoop runs periodic full anti-entropy synchronization.
func (g *GossipService) antiEntropyLoop() {
	defer g.wg.Done()

	ticker := time.NewTicker(g.config.AntiEntropyInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			g.runAntiEntropy()
		case <-g.shutdownCh:
			return
		}
	}
}

// outboxProcessor processes the gossip outbox.
func (g *GossipService) outboxProcessor() {
	defer g.wg.Done()

	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			g.processOutbox()
		case <-g.shutdownCh:
			return
		}
	}
}

// runGossipRound executes a single gossip round.
func (g *GossipService) runGossipRound() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	g.mu.Lock()
	g.syncRounds++
	g.mu.Unlock()

	// Select peers
	members := g.members.GetActiveMembers()
	peers := g.selector.SelectPeers(members, g.config.MaxPeers)

	if len(peers) == 0 {
		return
	}

	// Build bloom filter of known objects
	bloom := g.buildKnownObjectsBloom(ctx)

	// Get pending outbox deltas
	deltas, err := g.store.GetOutboxEntries(ctx, g.config.MaxDeltasPerSync)
	if err != nil {
		fmt.Printf("gossip: failed to get outbox entries: %v\n", err)
	}

	// Convert outbox entries to gossip deltas
	var outboundDeltas []*v1.GossipDelta
	for _, entry := range deltas {
		if entry.Delta != nil {
			outboundDeltas = append(outboundDeltas, entry.Delta)
		}
	}

	// Sync with each peer concurrently
	var wg sync.WaitGroup
	for _, peer := range peers {
		wg.Add(1)
		go func(p *v1.FederationMember) {
			defer wg.Done()
			g.syncWithPeer(ctx, p, bloom, outboundDeltas)
		}(peer)
	}
	wg.Wait()
}

// buildKnownObjectsBloom creates a bloom filter of all known replicated object UUIDs.
func (g *GossipService) buildKnownObjectsBloom(ctx context.Context) *BloomFilter {
	bloom := NewBloomFilter(g.config.ExpectedMembers*100, g.config.BloomFalsePositiveRate)

	// Get all replicated objects and add their UUIDs to the bloom filter
	// This is implementation-specific based on the CRDTStore
	// For now, we use an empty bloom which will cause full sync
	// In production, this would iterate over all replicated keys

	return bloom
}

// syncWithPeer performs a push-pull sync with a single peer.
func (g *GossipService) syncWithPeer(ctx context.Context, peer *v1.FederationMember, bloom *BloomFilter, deltas []*v1.GossipDelta) {
	start := time.Now()

	// Build sync request
	req := &v1.GossipSyncRequest{
		SenderMemberId:    g.members.GetLocalMemberID(),
		SenderEpoch:       g.members.GetCurrentEpoch(),
		KnownObjectsBloom: bloom.Bytes(),
		BloomHashCount:    int32(bloom.HashCount()),
		Deltas:            deltas,
		MaxResponseDeltas: int32(g.config.MaxDeltasPerSync),
		ProtocolVersion:   1,
	}

	// Find peer endpoint
	var endpoint string
	if len(peer.GossipEndpoints) > 0 {
		endpoint = peer.GossipEndpoints[0]
	} else if len(peer.GrpcEndpoints) > 0 {
		endpoint = peer.GrpcEndpoints[0]
	} else {
		g.selector.RecordFailure(peer.Uuid)
		return
	}

	// Send sync request
	resp, err := g.sendSyncRequest(ctx, endpoint, req)
	if err != nil {
		g.selector.RecordFailure(peer.Uuid)
		g.mu.Lock()
		g.syncErrors++
		g.mu.Unlock()
		fmt.Printf("gossip: sync with %s failed: %v\n", peer.Uuid, err)
		return
	}

	g.selector.RecordSuccess(peer.Uuid, time.Since(start))

	// Process received deltas
	for _, delta := range resp.Deltas {
		if err := g.processIncomingDelta(ctx, delta); err != nil {
			fmt.Printf("gossip: failed to process delta %s: %v\n", delta.ObjectUuid, err)
		}
	}

	// Mark ACKed entries in outbox
	for _, uuid := range resp.AckedUuids {
		if err := g.store.AckOutboxEntry(ctx, uuid, peer.Uuid); err != nil {
			fmt.Printf("gossip: failed to ack outbox entry %s: %v\n", uuid, err)
		}
	}

	g.mu.Lock()
	g.deltasent += int64(len(deltas))
	g.deltaReceived += int64(len(resp.Deltas))
	g.mu.Unlock()
}

// sendSyncRequest sends a gossip sync request to a peer.
func (g *GossipService) sendSyncRequest(ctx context.Context, endpoint string, req *v1.GossipSyncRequest) (*v1.GossipSyncResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	url := endpoint + "/federation/v1/gossip/sync"
	httpReq, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := g.config.HTTPClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("sync failed with status %d: %s", resp.StatusCode, string(bodyBytes))
	}

	var syncResp v1.GossipSyncResponse
	if err := json.NewDecoder(resp.Body).Decode(&syncResp); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	return &syncResp, nil
}

// processIncomingDelta processes a delta received from a peer.
func (g *GossipService) processIncomingDelta(ctx context.Context, delta *v1.GossipDelta) error {
	if delta.Operation == v1.DeltaOperation_DELTA_DELETE {
		// Handle tombstone
		key := g.store.Join("replicated", delta.ObjectType+"s", delta.ObjectUuid)
		return g.store.MarkTombstone(ctx, key)
	}

	// Merge the incoming object
	key := g.store.Join("replicated", delta.ObjectType+"s", delta.ObjectUuid)

	// Create a CRDT object from the delta
	obj, err := g.createObjectFromDelta(delta)
	if err != nil {
		return fmt.Errorf("failed to create object from delta: %w", err)
	}

	// Merge with existing (if any)
	_, _, err = g.store.MergeReplicated(ctx, key, obj)
	return err
}

// createObjectFromDelta creates a CRDTObject from a GossipDelta.
func (g *GossipService) createObjectFromDelta(delta *v1.GossipDelta) (crdt.CRDTObject, error) {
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

// runAntiEntropy performs a full anti-entropy synchronization.
func (g *GossipService) runAntiEntropy() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	members := g.members.GetActiveMembers()
	if len(members) == 0 {
		return
	}

	// For anti-entropy, we contact all members (or a large subset)
	for _, peer := range members {
		if peer.Uuid == g.members.GetLocalMemberID() {
			continue
		}

		if err := g.fullSyncWithPeer(ctx, peer); err != nil {
			fmt.Printf("gossip: anti-entropy sync with %s failed: %v\n", peer.Uuid, err)
		}
	}
}

// fullSyncWithPeer performs a full synchronization with a peer.
func (g *GossipService) fullSyncWithPeer(ctx context.Context, peer *v1.FederationMember) error {
	var endpoint string
	if len(peer.GossipEndpoints) > 0 {
		endpoint = peer.GossipEndpoints[0]
	} else if len(peer.GrpcEndpoints) > 0 {
		endpoint = peer.GrpcEndpoints[0]
	} else {
		return fmt.Errorf("no endpoint for peer %s", peer.Uuid)
	}

	// Request full sync
	req := &v1.GossipSyncRequest{
		SenderMemberId:    g.members.GetLocalMemberID(),
		SenderEpoch:       g.members.GetCurrentEpoch(),
		MaxResponseDeltas: 1000, // Request more deltas for anti-entropy
		ProtocolVersion:   1,
	}

	var continuationToken string
	for {
		req.ContinuationToken = continuationToken

		resp, err := g.sendFullSyncRequest(ctx, endpoint, req)
		if err != nil {
			return err
		}

		// Process received deltas
		for _, delta := range resp.Deltas {
			if err := g.processIncomingDelta(ctx, delta); err != nil {
				fmt.Printf("gossip: failed to process delta %s: %v\n", delta.ObjectUuid, err)
			}
		}

		if !resp.HasMore || resp.ContinuationToken == "" {
			break
		}
		continuationToken = resp.ContinuationToken
	}

	return nil
}

// sendFullSyncRequest sends a full sync request to a peer.
func (g *GossipService) sendFullSyncRequest(ctx context.Context, endpoint string, req *v1.GossipSyncRequest) (*v1.GossipSyncResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	url := endpoint + "/federation/v1/gossip/full"
	httpReq, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := g.config.HTTPClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("full sync failed with status %d: %s", resp.StatusCode, string(bodyBytes))
	}

	var syncResp v1.GossipSyncResponse
	if err := json.NewDecoder(resp.Body).Decode(&syncResp); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	return &syncResp, nil
}

// processOutbox cleans up fully-acknowledged outbox entries.
func (g *GossipService) processOutbox() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Clean expired tombstones (default: 168 hours = 7 days)
	const tombstoneRetentionHours = 168
	cleaned, err := g.store.CleanExpiredTombstones(ctx, tombstoneRetentionHours)
	if err != nil {
		fmt.Printf("gossip: failed to clean tombstones: %v\n", err)
	} else if cleaned > 0 {
		fmt.Printf("gossip: cleaned %d expired tombstones\n", cleaned)
	}
}

// GetStats returns gossip service statistics.
func (g *GossipService) GetStats() GossipStats {
	g.mu.RLock()
	defer g.mu.RUnlock()

	return GossipStats{
		SyncRounds:     g.syncRounds,
		DeltasSent:     g.deltasent,
		DeltasReceived: g.deltaReceived,
		SyncErrors:     g.syncErrors,
		Running:        g.running,
	}
}

// GossipStats contains gossip service statistics.
type GossipStats struct {
	SyncRounds     int64 `json:"sync_rounds"`
	DeltasSent     int64 `json:"deltas_sent"`
	DeltasReceived int64 `json:"deltas_received"`
	SyncErrors     int64 `json:"sync_errors"`
	Running        bool  `json:"running"`
}
