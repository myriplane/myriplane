// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package gossip

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	v1 "github.com/myriplane/pkg/apiobjects/v1"
	"github.com/myriplane/pkg/federation/crdt"
	"github.com/myriplane/pkg/store/common"
)

// mockMemberProvider implements MemberProvider for testing
type mockMemberProvider struct {
	members       []*v1.FederationMember
	localMemberID string
	epoch         uint64
}

func (m *mockMemberProvider) GetActiveMembers() []*v1.FederationMember {
	return m.members
}

func (m *mockMemberProvider) GetLocalMemberID() string {
	return m.localMemberID
}

func (m *mockMemberProvider) GetCurrentEpoch() uint64 {
	return m.epoch
}

// mockCRDTStore implements crdt.CRDTStore for testing
type mockCRDTStore struct {
	localMemberID string
	outboxEntries []*v1.GossipOutboxEntry
	changes       []*v1.GossipDelta
}

func (m *mockCRDTStore) Join(parts ...string) string {
	result := ""
	for i, p := range parts {
		if i > 0 {
			result += "/"
		}
		result += p
	}
	return result
}

func (m *mockCRDTStore) GetLocalMemberID() string {
	return m.localMemberID
}

func (m *mockCRDTStore) PutReplicated(ctx context.Context, key string, obj crdt.CRDTObject) error {
	return nil
}

func (m *mockCRDTStore) GetReplicated(ctx context.Context, key string) (crdt.CRDTObject, error) {
	return nil, crdt.ErrNotFound
}

func (m *mockCRDTStore) MergeReplicated(ctx context.Context, key string, incoming crdt.CRDTObject) (crdt.CRDTObject, bool, error) {
	return incoming, false, nil
}

func (m *mockCRDTStore) IsLocallyOwned(ctx context.Context, key string) bool {
	return true
}

func (m *mockCRDTStore) GetOwnerMember(ctx context.Context, key string) string {
	return m.localMemberID
}

func (m *mockCRDTStore) MarkTombstone(ctx context.Context, key string) error {
	return nil
}

func (m *mockCRDTStore) CleanExpiredTombstones(ctx context.Context, retentionHours int64) (int, error) {
	return 0, nil
}

func (m *mockCRDTStore) GetChangesSince(ctx context.Context, sinceVersion int64) ([]*v1.GossipDelta, error) {
	return m.changes, nil
}

func (m *mockCRDTStore) GetOutboxEntries(ctx context.Context, limit int) ([]*v1.GossipOutboxEntry, error) {
	return m.outboxEntries, nil
}

func (m *mockCRDTStore) AckOutboxEntry(ctx context.Context, entryUUID, memberID string) error {
	return nil
}

func (m *mockCRDTStore) DeleteAckedOutboxEntries(ctx context.Context, memberIDs []string) (int, error) {
	return 0, nil
}

// Implement remaining Storage interface methods (stub)
func (m *mockCRDTStore) Get(key string, opts ...func(*common.StoreOpts)) ([]byte, error) {
	return nil, nil
}
func (m *mockCRDTStore) GetAll(prefix string, opts ...func(*common.StoreOpts)) (map[string][]byte, error) {
	return nil, nil
}
func (m *mockCRDTStore) Put(key string, value []byte, opts ...func(*common.StoreOpts)) error {
	return nil
}
func (m *mockCRDTStore) PutAll(prefix string, values map[string][]byte, opts ...func(*common.StoreOpts)) error {
	return nil
}
func (m *mockCRDTStore) PutObject(key string, obj common.SerialAdapter, opts ...func(*common.StoreOpts)) error {
	return nil
}
func (m *mockCRDTStore) PutObjects(prefix string, objs map[string]common.SerialAdapter, opts ...func(*common.StoreOpts)) error {
	return nil
}
func (m *mockCRDTStore) GetObject(key string, opts ...func(*common.StoreOpts)) (interface{}, error) {
	return nil, nil
}
func (m *mockCRDTStore) GetObjectBytes(key string, opts ...func(*common.StoreOpts)) ([]byte, error) {
	return nil, nil
}
func (m *mockCRDTStore) GetObjectJson(key string, opts ...func(*common.StoreOpts)) ([]byte, error) {
	return nil, nil
}
func (m *mockCRDTStore) GetObjectByCollectionIndex(basecollectionkey string, indexname string, indexkey string, opts ...func(*common.StoreOpts)) (interface{}, error) {
	return nil, nil
}
func (m *mockCRDTStore) GetObjectByOtherIndex(basecollectionkey string, indexname string, indexkey string, opts ...func(*common.StoreOpts)) (interface{}, error) {
	return nil, nil
}
func (m *mockCRDTStore) GetObjects(prefix string, opts ...func(*common.StoreOpts)) (map[string]interface{}, error) {
	return nil, nil
}
func (m *mockCRDTStore) GetObjectsByIndex(collectionPrefix string, indexname, indexprefix string, opts ...func(*common.StoreOpts)) (map[string]interface{}, error) {
	return nil, nil
}
func (m *mockCRDTStore) GetObjectsByOtherIndex(indexFullPath string, indexName string, indexprefix string, opts ...func(*common.StoreOpts)) (map[string]interface{}, error) {
	return nil, nil
}
func (m *mockCRDTStore) GetKeys(prefix string, opts ...func(*common.StoreOpts)) ([]string, error) {
	return nil, nil
}
func (m *mockCRDTStore) Delete(key string, opts ...func(*common.StoreOpts)) error       { return nil }
func (m *mockCRDTStore) DeleteAll(prefix string, opts ...func(*common.StoreOpts)) error { return nil }
func (m *mockCRDTStore) MutateObject(key string, mutator common.MutateKVFunc, opts ...func(*common.StoreOpts)) error {
	return nil
}
func (m *mockCRDTStore) MutateObjectFromIndex(basecollection string, indexkey string, indexname string, mutator common.MutateKVFunc, opts ...func(*common.StoreOpts)) error {
	return nil
}
func (m *mockCRDTStore) MutateObjects(opts ...func(*common.StoreOpts)) error { return nil }
func (m *mockCRDTStore) MutateValue(key string, mutator common.MutateKVDataFunc, opts ...func(*common.StoreOpts)) error {
	return nil
}
func (m *mockCRDTStore) MutateCollection(prefix string, mutator common.MutateCollectionFunc, opts ...func(*common.StoreOpts)) error {
	return nil
}
func (m *mockCRDTStore) GetInformerFactory() common.InformerFactory { return nil }

func TestDefaultGossipConfig(t *testing.T) {
	config := DefaultGossipConfig()

	if config.GossipInterval <= 0 {
		t.Error("GossipInterval should be positive")
	}
	if config.AntiEntropyInterval <= 0 {
		t.Error("AntiEntropyInterval should be positive")
	}
	if config.MaxPeers <= 0 {
		t.Error("MaxPeers should be positive")
	}
	if config.MaxDeltasPerSync <= 0 {
		t.Error("MaxDeltasPerSync should be positive")
	}
	if config.HTTPClient == nil {
		t.Error("HTTPClient should be initialized")
	}
}

func TestNewGossipService(t *testing.T) {
	config := DefaultGossipConfig()
	store := &mockCRDTStore{localMemberID: "member1"}
	members := &mockMemberProvider{localMemberID: "member1"}

	gs := NewGossipService(config, store, members)

	if gs == nil {
		t.Fatal("NewGossipService returned nil")
	}
	if gs.selector == nil {
		t.Error("selector should be initialized")
	}
}

func TestNewGossipService_NilHTTPClient(t *testing.T) {
	config := GossipConfig{
		GossipInterval:      time.Second,
		AntiEntropyInterval: time.Hour,
		MaxPeers:            3,
		HTTPClient:          nil, // Not set
	}
	store := &mockCRDTStore{localMemberID: "member1"}
	members := &mockMemberProvider{localMemberID: "member1"}

	gs := NewGossipService(config, store, members)

	if gs.config.HTTPClient == nil {
		t.Error("should set default HTTP client when nil")
	}
}

func TestGossipService_StartStop(t *testing.T) {
	config := GossipConfig{
		GossipInterval:      100 * time.Millisecond,
		AntiEntropyInterval: time.Hour,
		MaxPeers:            3,
		MaxDeltasPerSync:    100,
		HTTPClient:          &http.Client{},
	}
	store := &mockCRDTStore{localMemberID: "member1"}
	members := &mockMemberProvider{localMemberID: "member1"}

	gs := NewGossipService(config, store, members)

	err := gs.Start()
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	stats := gs.GetStats()
	if !stats.Running {
		t.Error("should be running after Start")
	}

	// Wait a bit for loops to start
	time.Sleep(50 * time.Millisecond)

	gs.Stop()

	stats = gs.GetStats()
	if stats.Running {
		t.Error("should not be running after Stop")
	}
}

func TestGossipService_StartTwice(t *testing.T) {
	config := DefaultGossipConfig()
	config.GossipInterval = time.Hour // Slow to avoid activity
	store := &mockCRDTStore{localMemberID: "member1"}
	members := &mockMemberProvider{localMemberID: "member1"}

	gs := NewGossipService(config, store, members)

	err := gs.Start()
	if err != nil {
		t.Fatalf("First Start failed: %v", err)
	}

	err = gs.Start()
	if err == nil {
		t.Error("Second Start should fail")
	}

	gs.Stop()
}

func TestGossipService_StopTwice(t *testing.T) {
	config := DefaultGossipConfig()
	config.GossipInterval = time.Hour
	store := &mockCRDTStore{localMemberID: "member1"}
	members := &mockMemberProvider{localMemberID: "member1"}

	gs := NewGossipService(config, store, members)

	_ = gs.Start()
	gs.Stop()

	// Second stop should not panic or block
	done := make(chan struct{})
	go func() {
		gs.Stop()
		close(done)
	}()

	select {
	case <-done:
		// Good
	case <-time.After(time.Second):
		t.Error("Second Stop should complete quickly")
	}
}

func TestGossipService_GetStats(t *testing.T) {
	config := DefaultGossipConfig()
	config.GossipInterval = time.Hour
	store := &mockCRDTStore{localMemberID: "member1"}
	members := &mockMemberProvider{localMemberID: "member1"}

	gs := NewGossipService(config, store, members)

	stats := gs.GetStats()

	if stats.Running {
		t.Error("should not be running before Start")
	}
	if stats.SyncRounds != 0 {
		t.Error("SyncRounds should start at 0")
	}
}

func TestGossipService_GossipRound_NoMembers(t *testing.T) {
	config := DefaultGossipConfig()
	config.GossipInterval = 50 * time.Millisecond
	store := &mockCRDTStore{localMemberID: "member1"}
	members := &mockMemberProvider{
		localMemberID: "member1",
		members:       nil, // No members
	}

	gs := NewGossipService(config, store, members)
	_ = gs.Start()
	defer gs.Stop()

	time.Sleep(100 * time.Millisecond)

	stats := gs.GetStats()
	// Should have run at least one round without errors
	if stats.SyncErrors > 0 {
		t.Error("should not have errors with no members")
	}
}

func TestGossipService_SyncWithPeer(t *testing.T) {
	var requestCount int32

	// Create test server
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&requestCount, 1)

		if r.URL.Path != "/federation/v1/gossip/sync" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}

		// Return valid response
		resp := &v1.GossipSyncResponse{
			ResponderMemberId: "member2",
			ResponderEpoch:    1,
			Deltas:            nil,
			AckedUuids:        []string{},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	config := DefaultGossipConfig()
	config.GossipInterval = 50 * time.Millisecond
	config.HTTPClient = server.Client()

	store := &mockCRDTStore{localMemberID: "member1"}
	members := &mockMemberProvider{
		localMemberID: "member1",
		epoch:         1,
		members: []*v1.FederationMember{
			{
				Uuid:            "member2",
				State:           v1.MemberState_MEMBER_STATE_ACTIVE,
				GossipEndpoints: []string{server.URL},
			},
		},
	}

	gs := NewGossipService(config, store, members)
	_ = gs.Start()

	// Wait for at least one gossip round
	time.Sleep(150 * time.Millisecond)

	gs.Stop()

	if atomic.LoadInt32(&requestCount) == 0 {
		t.Error("should have made at least one sync request")
	}

	stats := gs.GetStats()
	if stats.SyncRounds == 0 {
		t.Error("should have completed at least one sync round")
	}
}

func TestGossipService_SyncError(t *testing.T) {
	// Create test server that always fails
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "server error", http.StatusInternalServerError)
	}))
	defer server.Close()

	config := DefaultGossipConfig()
	config.GossipInterval = 50 * time.Millisecond
	config.HTTPClient = server.Client()

	store := &mockCRDTStore{localMemberID: "member1"}
	members := &mockMemberProvider{
		localMemberID: "member1",
		epoch:         1,
		members: []*v1.FederationMember{
			{
				Uuid:            "member2",
				State:           v1.MemberState_MEMBER_STATE_ACTIVE,
				GossipEndpoints: []string{server.URL},
			},
		},
	}

	gs := NewGossipService(config, store, members)
	_ = gs.Start()

	time.Sleep(150 * time.Millisecond)

	gs.Stop()

	stats := gs.GetStats()
	if stats.SyncErrors == 0 {
		t.Error("should have recorded sync errors")
	}
}

func TestGossipService_BuildKnownObjectsBloom(t *testing.T) {
	config := DefaultGossipConfig()
	store := &mockCRDTStore{localMemberID: "member1"}
	members := &mockMemberProvider{localMemberID: "member1"}

	gs := NewGossipService(config, store, members)

	ctx := context.Background()
	bloom := gs.buildKnownObjectsBloom(ctx)

	if bloom == nil {
		t.Fatal("buildKnownObjectsBloom returned nil")
	}

	// Bloom should be properly sized
	if bloom.Size() == 0 {
		t.Error("bloom filter size should be > 0")
	}
}

func TestGossipStats_JSON(t *testing.T) {
	stats := GossipStats{
		SyncRounds:     10,
		DeltasSent:     100,
		DeltasReceived: 50,
		SyncErrors:     2,
		Running:        true,
	}

	data, err := json.Marshal(stats)
	if err != nil {
		t.Fatalf("failed to marshal stats: %v", err)
	}

	var unmarshaled GossipStats
	if err := json.Unmarshal(data, &unmarshaled); err != nil {
		t.Fatalf("failed to unmarshal stats: %v", err)
	}

	if unmarshaled.SyncRounds != stats.SyncRounds {
		t.Error("SyncRounds mismatch")
	}
	if unmarshaled.Running != stats.Running {
		t.Error("Running mismatch")
	}
}
