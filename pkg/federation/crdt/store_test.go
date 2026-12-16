// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package crdt

import (
	"context"
	"fmt"
	"path"
	"strings"
	"sync"
	"testing"
	"time"

	v1 "github.com/myriplane/pkg/apiobjects/v1"
	"github.com/myriplane/pkg/store/common"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
)

// mockStorage implements common.Storage for testing
type mockStorage struct {
	data map[string][]byte
	mu   sync.RWMutex
}

func newMockStorage() *mockStorage {
	return &mockStorage{
		data: make(map[string][]byte),
	}
}

func (m *mockStorage) Join(parts ...string) string {
	return path.Join(parts...)
}

func (m *mockStorage) Get(key string, opts ...func(*common.StoreOpts)) ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if v, ok := m.data[key]; ok {
		return v, nil
	}
	return nil, fmt.Errorf("key not found: %s", key)
}

func (m *mockStorage) GetAll(prefix string, opts ...func(*common.StoreOpts)) (map[string][]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make(map[string][]byte)
	for k, v := range m.data {
		if strings.HasPrefix(k, prefix) {
			result[k] = v
		}
	}
	return result, nil
}

func (m *mockStorage) Put(key string, value []byte, opts ...func(*common.StoreOpts)) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[key] = value
	return nil
}

func (m *mockStorage) PutAll(prefix string, values map[string][]byte, opts ...func(*common.StoreOpts)) error {
	for k, v := range values {
		if err := m.Put(prefix+k, v); err != nil {
			return err
		}
	}
	return nil
}

func (m *mockStorage) PutObject(key string, obj common.SerialAdapter, opts ...func(*common.StoreOpts)) error {
	if err := obj.Finalize(); err != nil {
		return err
	}
	data, err := obj.GetSerialData()
	if err != nil {
		return err
	}
	return m.Put(key, data)
}

func (m *mockStorage) PutObjects(prefix string, objs map[string]common.SerialAdapter, opts ...func(*common.StoreOpts)) error {
	for k, v := range objs {
		if err := m.PutObject(prefix+k, v); err != nil {
			return err
		}
	}
	return nil
}

func (m *mockStorage) GetObject(key string, opts ...func(*common.StoreOpts)) (interface{}, error) {
	data, err := m.Get(key)
	if err != nil {
		return nil, err
	}
	anyobj := &anypb.Any{}
	if err := proto.Unmarshal(data, anyobj); err != nil {
		return nil, fmt.Errorf("unmarshal error: %w", err)
	}
	msg, err := anyobj.UnmarshalNew()
	if err != nil {
		return nil, fmt.Errorf("unmarshal any error: %w", err)
	}

	// Wrap in appropriate adapter based on type
	switch typed := msg.(type) {
	case *v1.VCLocation:
		return v1.SerWrapVCLocation(typed), nil
	case *v1.GossipOutboxEntry:
		return NewOutboxEntryAdapter(typed), nil
	default:
		return msg, nil
	}
}

func (m *mockStorage) GetObjectBytes(key string, opts ...func(*common.StoreOpts)) ([]byte, error) {
	return m.Get(key)
}

func (m *mockStorage) GetObjectJson(key string, opts ...func(*common.StoreOpts)) ([]byte, error) {
	return nil, fmt.Errorf("not implemented")
}

func (m *mockStorage) GetObjectByCollectionIndex(basecollectionkey string, indexname string, indexkey string, opts ...func(*common.StoreOpts)) (interface{}, error) {
	return nil, fmt.Errorf("not implemented")
}

func (m *mockStorage) GetObjectByOtherIndex(basecollectionkey string, indexname string, indexkey string, opts ...func(*common.StoreOpts)) (interface{}, error) {
	return nil, fmt.Errorf("not implemented")
}

func (m *mockStorage) GetObjects(prefix string, opts ...func(*common.StoreOpts)) (map[string]interface{}, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make(map[string]interface{})
	for k := range m.data {
		if strings.HasPrefix(k, prefix) {
			obj, err := m.GetObject(k)
			if err != nil {
				continue
			}
			result[k] = obj
		}
	}
	return result, nil
}

func (m *mockStorage) GetObjectsByIndex(collectionPrefix string, indexname, indexprefix string, opts ...func(*common.StoreOpts)) (map[string]interface{}, error) {
	return nil, fmt.Errorf("not implemented")
}

func (m *mockStorage) GetObjectsByOtherIndex(indexFullPath string, indexName string, indexprefix string, opts ...func(*common.StoreOpts)) (map[string]interface{}, error) {
	return nil, fmt.Errorf("not implemented")
}

func (m *mockStorage) GetKeys(prefix string, opts ...func(*common.StoreOpts)) ([]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var keys []string
	for k := range m.data {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	return keys, nil
}

func (m *mockStorage) Delete(key string, opts ...func(*common.StoreOpts)) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, key)
	return nil
}

func (m *mockStorage) DeleteAll(prefix string, opts ...func(*common.StoreOpts)) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k := range m.data {
		if strings.HasPrefix(k, prefix) {
			delete(m.data, k)
		}
	}
	return nil
}

func (m *mockStorage) MutateObject(key string, mutator common.MutateKVFunc, opts ...func(*common.StoreOpts)) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	data, exists := m.data[key]
	if !exists {
		return fmt.Errorf("key not found: %s", key)
	}

	// Use the proper Unwrappable pattern
	unwrapped := common.NewUnwrappable(data)
	if err := unwrapped.Unwrap(); err != nil {
		return err
	}

	mutErr, doDelete := mutator(key, unwrapped)
	if mutErr != nil {
		return mutErr
	}

	if doDelete {
		delete(m.data, key)
		return nil
	}

	// Re-serialize and store
	newData, err := unwrapped.GetSerialData()
	if err != nil {
		return err
	}
	m.data[key] = newData
	return nil
}

func (m *mockStorage) MutateObjectFromIndex(basecollection string, indexkey string, indexname string, mutator common.MutateKVFunc, opts ...func(*common.StoreOpts)) error {
	return fmt.Errorf("not implemented")
}

func (m *mockStorage) MutateObjects(opts ...func(*common.StoreOpts)) error {
	return fmt.Errorf("not implemented")
}

func (m *mockStorage) MutateValue(key string, mutator common.MutateKVDataFunc, opts ...func(*common.StoreOpts)) error {
	return fmt.Errorf("not implemented")
}

func (m *mockStorage) MutateCollection(prefix string, mutator common.MutateCollectionFunc, opts ...func(*common.StoreOpts)) error {
	return fmt.Errorf("not implemented")
}

func (m *mockStorage) GetInformerFactory() common.InformerFactory {
	return nil
}

// ============================================================================
// Tests
// ============================================================================

func TestNewCRDTStore(t *testing.T) {
	storage := newMockStorage()
	store := NewCRDTStore(storage, "member1")

	if store == nil {
		t.Fatal("NewCRDTStore returned nil")
	}

	if store.GetLocalMemberID() != "member1" {
		t.Errorf("expected member ID 'member1', got '%s'", store.GetLocalMemberID())
	}
}

func TestCRDTStore_PutReplicated_NewObject(t *testing.T) {
	storage := newMockStorage()
	store := NewCRDTStore(storage, "member1")
	ctx := context.Background()

	// Create a VCLocation without CRDT metadata
	loc := &v1.VCLocation{
		Apiver:          v1.APIOBJECTS_VER,
		VcUuid:          "vc-123",
		VcName:          "test-vc",
		TenantUuid:      "tenant-456",
		HostingMemberId: "member1",
	}
	adapter := v1.SerWrapVCLocation(loc)

	// Put the object
	err := store.PutReplicated(ctx, "vc_locations/vc-123", adapter)
	if err != nil {
		t.Fatalf("PutReplicated failed: %v", err)
	}

	// Verify metadata was set
	meta := adapter.GetCRDTMetadata()
	if meta == nil {
		t.Fatal("CRDT metadata should be set")
	}
	if meta.OwnerMemberId != "member1" {
		t.Errorf("expected owner 'member1', got '%s'", meta.OwnerMemberId)
	}
	if meta.Vclock == nil || meta.Vclock["member1"] == 0 {
		t.Error("vector clock should be incremented")
	}
	if meta.Hlc == nil {
		t.Error("HLC timestamp should be set")
	}
}

func TestCRDTStore_PutReplicated_OwnershipEnforcement(t *testing.T) {
	storage := newMockStorage()
	store := NewCRDTStore(storage, "member1")
	ctx := context.Background()

	// Create an object owned by a different member
	loc := &v1.VCLocation{
		Apiver:          v1.APIOBJECTS_VER,
		VcUuid:          "vc-123",
		VcName:          "test-vc",
		HostingMemberId: "member1",
		Crdt: &v1.CRDTMetadata{
			OwnerMemberId: "member2", // Different owner
		},
	}
	adapter := v1.SerWrapVCLocation(loc)

	// Attempt to put should fail
	err := store.PutReplicated(ctx, "vc_locations/vc-123", adapter)
	if err == nil {
		t.Fatal("expected error for non-owner write")
	}
	if !strings.Contains(err.Error(), "not owned by this federation member") {
		t.Errorf("expected ownership error, got: %v", err)
	}
}

func TestCRDTStore_GetReplicated(t *testing.T) {
	storage := newMockStorage()
	store := NewCRDTStore(storage, "member1")
	ctx := context.Background()

	// Store an object
	loc := v1.NewVCLocation("vc-123", "test-vc", "tenant-456", "member1", "cluster-789", "test-cluster", "default")
	adapter := v1.SerWrapVCLocation(loc)

	err := store.PutReplicated(ctx, "vc_locations/vc-123", adapter)
	if err != nil {
		t.Fatalf("PutReplicated failed: %v", err)
	}

	// Retrieve it
	retrieved, err := store.GetReplicated(ctx, "vc_locations/vc-123")
	if err != nil {
		t.Fatalf("GetReplicated failed: %v", err)
	}

	retrievedAdapter, ok := retrieved.(*v1.VCLocationAdapter)
	if !ok {
		t.Fatalf("expected *VCLocationAdapter, got %T", retrieved)
	}

	retrievedLoc := retrievedAdapter.GetVCLocation()
	if retrievedLoc.VcUuid != "vc-123" {
		t.Errorf("expected vc_uuid 'vc-123', got '%s'", retrievedLoc.VcUuid)
	}
}

func TestCRDTStore_GetReplicated_NotFound(t *testing.T) {
	storage := newMockStorage()
	store := NewCRDTStore(storage, "member1")
	ctx := context.Background()

	_, err := store.GetReplicated(ctx, "nonexistent")
	if err != ErrNotFound {
		t.Errorf("expected ErrNotFound, got: %v", err)
	}
}

func TestCRDTStore_MergeReplicated_NewObject(t *testing.T) {
	storage := newMockStorage()
	store := NewCRDTStore(storage, "member1")
	ctx := context.Background()

	// Create a remote object
	loc := v1.NewVCLocation("vc-123", "test-vc", "tenant-456", "member2", "cluster-789", "test-cluster", "default")
	loc.Crdt = &v1.CRDTMetadata{
		Vclock:         map[string]uint64{"member2": 1},
		OwnerMemberId:  "member2",
		OriginMemberId: "member2",
		Hlc: &v1.HLCTimestamp{
			WallTimeNs: time.Now().UnixNano(),
			Logical:    1,
			NodeId:     "member2",
		},
	}
	adapter := v1.SerWrapVCLocation(loc)

	// Merge into empty store
	merged, conflict, err := store.MergeReplicated(ctx, "vc_locations/vc-123", adapter)
	if err != nil {
		t.Fatalf("MergeReplicated failed: %v", err)
	}
	if conflict {
		t.Error("should not be a conflict for new object")
	}
	if merged == nil {
		t.Fatal("merged result should not be nil")
	}
}

func TestCRDTStore_MergeReplicated_NewerIncoming(t *testing.T) {
	storage := newMockStorage()
	store := NewCRDTStore(storage, "member1")
	ctx := context.Background()

	// Store an initial object owned by member2
	loc1 := v1.NewVCLocation("vc-123", "test-vc-v1", "tenant-456", "member2", "cluster-789", "test-cluster", "default")
	loc1.Crdt = &v1.CRDTMetadata{
		Vclock:         map[string]uint64{"member2": 1},
		OwnerMemberId:  "member2",
		OriginMemberId: "member2",
	}

	// Store directly
	if err := storage.PutObject(path.Join(PrefixReplicated, "vc_locations/vc-123"), v1.SerWrapVCLocation(loc1)); err != nil {
		t.Fatalf("failed to store initial object: %v", err)
	}

	// Create a newer version
	loc2 := v1.NewVCLocation("vc-123", "test-vc-v2", "tenant-456", "member2", "cluster-789", "test-cluster", "default")
	loc2.Crdt = &v1.CRDTMetadata{
		Vclock:         map[string]uint64{"member2": 2}, // Higher version
		OwnerMemberId:  "member2",
		OriginMemberId: "member2",
	}
	adapter2 := v1.SerWrapVCLocation(loc2)

	// Merge newer version
	merged, conflict, err := store.MergeReplicated(ctx, "vc_locations/vc-123", adapter2)
	if err != nil {
		t.Fatalf("MergeReplicated failed: %v", err)
	}
	if conflict {
		t.Error("newer version should not cause conflict")
	}

	mergedAdapter := merged.(*v1.VCLocationAdapter)
	if mergedAdapter.GetVCLocation().VcName != "test-vc-v2" {
		t.Errorf("expected newer version 'test-vc-v2', got '%s'", mergedAdapter.GetVCLocation().VcName)
	}
}

func TestCRDTStore_MergeReplicated_OlderIncoming(t *testing.T) {
	storage := newMockStorage()
	store := NewCRDTStore(storage, "member1")
	ctx := context.Background()

	// Store a newer object first
	loc1 := v1.NewVCLocation("vc-123", "test-vc-v2", "tenant-456", "member2", "cluster-789", "test-cluster", "default")
	loc1.Crdt = &v1.CRDTMetadata{
		Vclock:         map[string]uint64{"member2": 2}, // Higher version
		OwnerMemberId:  "member2",
		OriginMemberId: "member2",
	}

	if err := storage.PutObject(path.Join(PrefixReplicated, "vc_locations/vc-123"), v1.SerWrapVCLocation(loc1)); err != nil {
		t.Fatalf("failed to store initial object: %v", err)
	}

	// Try to merge an older version
	loc2 := v1.NewVCLocation("vc-123", "test-vc-v1", "tenant-456", "member2", "cluster-789", "test-cluster", "default")
	loc2.Crdt = &v1.CRDTMetadata{
		Vclock:         map[string]uint64{"member2": 1}, // Lower version
		OwnerMemberId:  "member2",
		OriginMemberId: "member2",
	}
	adapter2 := v1.SerWrapVCLocation(loc2)

	// Merge older version
	merged, conflict, err := store.MergeReplicated(ctx, "vc_locations/vc-123", adapter2)
	if err != nil {
		t.Fatalf("MergeReplicated failed: %v", err)
	}
	if conflict {
		t.Error("older version should not cause conflict")
	}

	// Should keep the existing newer version
	mergedAdapter := merged.(*v1.VCLocationAdapter)
	if mergedAdapter.GetVCLocation().VcName != "test-vc-v2" {
		t.Errorf("expected to keep newer version 'test-vc-v2', got '%s'", mergedAdapter.GetVCLocation().VcName)
	}
}

func TestCRDTStore_MergeReplicated_Concurrent(t *testing.T) {
	storage := newMockStorage()
	store := NewCRDTStore(storage, "member1")
	ctx := context.Background()

	// Store an object with version from member2
	loc1 := v1.NewVCLocation("vc-123", "test-vc-m2", "tenant-456", "member2", "cluster-789", "test-cluster", "default")
	loc1.Crdt = &v1.CRDTMetadata{
		Vclock:         map[string]uint64{"member2": 1}, // Only member2's clock
		OwnerMemberId:  "member2",
		OriginMemberId: "member2",
		Hlc: &v1.HLCTimestamp{
			WallTimeNs: time.Now().UnixNano(),
			Logical:    1,
			NodeId:     "member2",
		},
	}

	if err := storage.PutObject(path.Join(PrefixReplicated, "vc_locations/vc-123"), v1.SerWrapVCLocation(loc1)); err != nil {
		t.Fatalf("failed to store initial object: %v", err)
	}

	// Create a concurrent update from member3
	loc2 := v1.NewVCLocation("vc-123", "test-vc-m3", "tenant-456", "member2", "cluster-789", "test-cluster", "default")
	loc2.Crdt = &v1.CRDTMetadata{
		Vclock:         map[string]uint64{"member3": 1}, // Only member3's clock - concurrent!
		OwnerMemberId:  "member2",
		OriginMemberId: "member3",
		Hlc: &v1.HLCTimestamp{
			WallTimeNs: time.Now().UnixNano() + 1000, // Slightly later
			Logical:    1,
			NodeId:     "member3",
		},
	}
	adapter2 := v1.SerWrapVCLocation(loc2)

	// Merge concurrent version - should cause conflict and merge
	merged, conflict, err := store.MergeReplicated(ctx, "vc_locations/vc-123", adapter2)
	if err != nil {
		t.Fatalf("MergeReplicated failed: %v", err)
	}
	if !conflict {
		t.Error("concurrent versions should cause conflict")
	}

	// The merged result should have combined vector clocks
	mergedAdapter := merged.(*v1.VCLocationAdapter)
	mergedMeta := mergedAdapter.GetCRDTMetadata()
	if mergedMeta.Vclock["member2"] == 0 || mergedMeta.Vclock["member3"] == 0 {
		t.Error("merged vector clock should contain both members")
	}
}

func TestCRDTStore_IsLocallyOwned(t *testing.T) {
	storage := newMockStorage()
	store := NewCRDTStore(storage, "member1")
	ctx := context.Background()

	// Store a locally owned object
	loc1 := v1.NewVCLocation("vc-local", "local-vc", "tenant-456", "member1", "cluster-789", "test-cluster", "default")
	adapter1 := v1.SerWrapVCLocation(loc1)
	if err := store.PutReplicated(ctx, "vc_locations/vc-local", adapter1); err != nil {
		t.Fatalf("failed to store locally owned object: %v", err)
	}

	// Store a remotely owned object
	loc2 := v1.NewVCLocation("vc-remote", "remote-vc", "tenant-456", "member2", "cluster-789", "test-cluster", "default")
	loc2.Crdt = &v1.CRDTMetadata{
		Vclock:         map[string]uint64{"member2": 1},
		OwnerMemberId:  "member2",
		OriginMemberId: "member2",
	}
	if err := storage.PutObject(path.Join(PrefixReplicated, "vc_locations/vc-remote"), v1.SerWrapVCLocation(loc2)); err != nil {
		t.Fatalf("failed to store remotely owned object: %v", err)
	}

	// Check ownership
	if !store.IsLocallyOwned(ctx, "vc_locations/vc-local") {
		t.Error("vc-local should be locally owned")
	}
	if store.IsLocallyOwned(ctx, "vc_locations/vc-remote") {
		t.Error("vc-remote should not be locally owned")
	}
	if store.IsLocallyOwned(ctx, "nonexistent") {
		t.Error("nonexistent key should not be locally owned")
	}
}

func TestCRDTStore_GetOwnerMember(t *testing.T) {
	storage := newMockStorage()
	store := NewCRDTStore(storage, "member1")
	ctx := context.Background()

	// Store an object
	loc := v1.NewVCLocation("vc-123", "test-vc", "tenant-456", "member2", "cluster-789", "test-cluster", "default")
	loc.Crdt = &v1.CRDTMetadata{
		Vclock:         map[string]uint64{"member2": 1},
		OwnerMemberId:  "member2",
		OriginMemberId: "member2",
	}
	if err := storage.PutObject(path.Join(PrefixReplicated, "vc_locations/vc-123"), v1.SerWrapVCLocation(loc)); err != nil {
		t.Fatalf("failed to store object: %v", err)
	}

	// Get owner
	owner := store.GetOwnerMember(ctx, "vc_locations/vc-123")
	if owner != "member2" {
		t.Errorf("expected owner 'member2', got '%s'", owner)
	}

	// Nonexistent key should return empty
	owner = store.GetOwnerMember(ctx, "nonexistent")
	if owner != "" {
		t.Errorf("expected empty owner for nonexistent key, got '%s'", owner)
	}
}

func TestCRDTStore_Join(t *testing.T) {
	storage := newMockStorage()
	store := NewCRDTStore(storage, "member1")

	result := store.Join("a", "b", "c")
	if result != "a/b/c" {
		t.Errorf("expected 'a/b/c', got '%s'", result)
	}

	result = store.Join("replicated", "tenants", "uuid-123")
	if result != "replicated/tenants/uuid-123" {
		t.Errorf("expected 'replicated/tenants/uuid-123', got '%s'", result)
	}
}

func TestCRDTStore_GetChangesSince(t *testing.T) {
	storage := newMockStorage()
	store := NewCRDTStore(storage, "member1")
	ctx := context.Background()

	// Store some objects
	for i := 0; i < 3; i++ {
		loc := v1.NewVCLocation(fmt.Sprintf("vc-%d", i), fmt.Sprintf("test-vc-%d", i), "tenant-456", "member1", "cluster-789", "test-cluster", "default")
		adapter := v1.SerWrapVCLocation(loc)
		if err := store.PutReplicated(ctx, fmt.Sprintf("vc_locations/vc-%d", i), adapter); err != nil {
			t.Fatalf("failed to store object: %v", err)
		}
	}

	// Get all changes
	deltas, err := store.GetChangesSince(ctx, 0)
	if err != nil {
		t.Fatalf("GetChangesSince failed: %v", err)
	}

	if len(deltas) != 3 {
		t.Errorf("expected 3 deltas, got %d", len(deltas))
	}

	// Check delta properties
	for _, delta := range deltas {
		if delta.ObjectType != "vc_location" {
			t.Errorf("expected object type 'vc_location', got '%s'", delta.ObjectType)
		}
		if delta.Operation != v1.DeltaOperation_DELTA_PUT {
			t.Errorf("expected DELTA_PUT operation")
		}
	}
}
