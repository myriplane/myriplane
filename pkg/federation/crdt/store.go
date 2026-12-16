// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package crdt

import (
	"context"
	"errors"
	"fmt"
	"path"
	"time"

	"github.com/google/uuid"
	v1 "github.com/myriplane/pkg/apiobjects/v1"
	"github.com/myriplane/pkg/store/common"
)

// Common errors for CRDT operations.
var (
	ErrNotOwner      = errors.New("object is not owned by this federation member")
	ErrNotFound      = errors.New("object not found")
	ErrTombstoned    = errors.New("object has been deleted (tombstoned)")
	ErrMergeConflict = errors.New("concurrent modification detected, merge required")
)

// etcd key prefixes for federation data.
const (
	PrefixReplicated = "replicated/"
	PrefixOutbox     = "_gossip/outbox/"
	PrefixMembers    = "_federation/members/"
	PrefixConfig     = "_federation/config"
)

// CRDTObject is implemented by all objects that support CRDT replication.
// It extends the standard SerialAdapter with CRDT-specific methods.
// Note: Merge uses interface{} to avoid circular imports between apiobjects and crdt packages.
type CRDTObject interface {
	common.SerialAdapter

	// GetCRDTMetadata returns the CRDT metadata for this object.
	GetCRDTMetadata() *v1.CRDTMetadata

	// SetCRDTMetadata sets the CRDT metadata for this object.
	SetCRDTMetadata(*v1.CRDTMetadata)

	// Merge combines this object with another version of the same object.
	// Used when concurrent updates are detected.
	// The 'other' parameter and return value are expected to be CRDTObject
	// but use interface{} to avoid circular imports.
	Merge(other interface{}) (interface{}, error)

	// GetObjectType returns the type identifier for this object (e.g., "tenant", "user").
	GetObjectType() string

	// GetObjectUUID returns the unique identifier for this object.
	GetObjectUUID() string
}

// CRDTStore wraps the base storage with CRDT semantics for replicated objects.
type CRDTStore interface {
	// Embed base storage for local operations
	common.Storage

	// PutReplicated stores a replicated object with CRDT semantics.
	// Only the owner can write. Updates vector clock and HLC.
	// Queues the change for gossip propagation.
	PutReplicated(ctx context.Context, key string, obj CRDTObject) error

	// GetReplicated retrieves a replicated object.
	// Returns ErrNotFound if the object doesn't exist.
	// Returns ErrTombstoned if the object was deleted.
	GetReplicated(ctx context.Context, key string) (CRDTObject, error)

	// MergeReplicated merges an incoming object with the local version.
	// Used when receiving updates from gossip.
	// Returns the merged object and whether a conflict was detected.
	MergeReplicated(ctx context.Context, key string, incoming CRDTObject) (merged CRDTObject, conflict bool, err error)

	// IsLocallyOwned returns true if this federation member owns the object.
	IsLocallyOwned(ctx context.Context, key string) bool

	// GetOwnerMember returns the federation member ID that owns the object.
	GetOwnerMember(ctx context.Context, key string) string

	// MarkTombstone marks an object as deleted (soft delete).
	// Only the owner can delete.
	MarkTombstone(ctx context.Context, key string) error

	// CleanExpiredTombstones removes tombstones older than the retention period.
	// Returns the number of cleaned tombstones.
	CleanExpiredTombstones(ctx context.Context, retentionHours int64) (int, error)

	// GetChangesSince returns all changes since the given version.
	// Used for anti-entropy synchronization.
	GetChangesSince(ctx context.Context, sinceVersion int64) ([]*v1.GossipDelta, error)

	// GetOutboxEntries returns pending gossip entries that need to be sent.
	GetOutboxEntries(ctx context.Context, limit int) ([]*v1.GossipOutboxEntry, error)

	// AckOutboxEntry marks an outbox entry as acknowledged by a specific member.
	AckOutboxEntry(ctx context.Context, entryUUID, memberID string) error

	// DeleteAckedOutboxEntries removes outbox entries that have been ACKed by all members.
	DeleteAckedOutboxEntries(ctx context.Context, memberIDs []string) (int, error)

	// GetLocalMemberID returns the ID of this federation member.
	GetLocalMemberID() string
}

// etcdCRDTStore implements CRDTStore using etcd as the backend.
type etcdCRDTStore struct {
	common.Storage
	localMemberID string
	hlcClock      *HLCClock
}

// NewCRDTStore creates a new CRDT store wrapping the base storage.
func NewCRDTStore(base common.Storage, localMemberID string) CRDTStore {
	return &etcdCRDTStore{
		Storage:       base,
		localMemberID: localMemberID,
		hlcClock:      NewHLCClock(localMemberID),
	}
}

// GetLocalMemberID returns the local federation member ID.
func (s *etcdCRDTStore) GetLocalMemberID() string {
	return s.localMemberID
}

// PutReplicated stores a replicated object with CRDT semantics.
func (s *etcdCRDTStore) PutReplicated(ctx context.Context, key string, obj CRDTObject) error {
	meta := obj.GetCRDTMetadata()
	if meta == nil {
		meta = &v1.CRDTMetadata{
			Vclock:        make(map[string]uint64),
			OwnerMemberId: s.localMemberID,
		}
	}

	// Enforce ownership - only owner can write
	if meta.OwnerMemberId != "" && meta.OwnerMemberId != s.localMemberID {
		return fmt.Errorf("%w: object owned by %s, local member is %s",
			ErrNotOwner, meta.OwnerMemberId, s.localMemberID)
	}

	// Set owner if not already set
	if meta.OwnerMemberId == "" {
		meta.OwnerMemberId = s.localMemberID
	}

	// Increment vector clock for this member
	if meta.Vclock == nil {
		meta.Vclock = make(map[string]uint64)
	}
	meta.Vclock[s.localMemberID]++

	// Update HLC timestamp
	meta.Hlc = s.hlcClock.Now()
	meta.OriginMemberId = s.localMemberID

	// Clear tombstone if previously set
	meta.Tombstone = false
	meta.TombstoneAtNs = 0

	obj.SetCRDTMetadata(meta)

	// Store the object
	fullKey := path.Join(PrefixReplicated, key)
	if err := s.PutObject(fullKey, obj); err != nil {
		return fmt.Errorf("failed to store replicated object: %w", err)
	}

	// Queue for gossip propagation
	if err := s.addToOutbox(ctx, obj); err != nil {
		// Log but don't fail the write
		// The anti-entropy process will catch up
		fmt.Printf("warning: failed to add to gossip outbox: %v\n", err)
	}

	return nil
}

// GetReplicated retrieves a replicated object.
func (s *etcdCRDTStore) GetReplicated(ctx context.Context, key string) (CRDTObject, error) {
	fullKey := path.Join(PrefixReplicated, key)
	obj, err := s.GetObject(fullKey)
	if err != nil {
		return nil, ErrNotFound
	}

	crdtObj, ok := obj.(CRDTObject)
	if !ok {
		return nil, fmt.Errorf("object at %s does not implement CRDTObject", key)
	}

	// Check if tombstoned
	meta := crdtObj.GetCRDTMetadata()
	if meta != nil && meta.Tombstone {
		return nil, ErrTombstoned
	}

	return crdtObj, nil
}

// MergeReplicated merges an incoming object with the local version.
func (s *etcdCRDTStore) MergeReplicated(ctx context.Context, key string, incoming CRDTObject) (CRDTObject, bool, error) {
	fullKey := path.Join(PrefixReplicated, key)

	// Try to get existing object
	existingRaw, err := s.GetObject(fullKey)
	if err != nil {
		// Key doesn't exist, just store the incoming (as a read-only replica)
		if err := s.storeReplica(ctx, key, incoming); err != nil {
			return nil, false, err
		}
		return incoming, false, nil
	}

	existing, ok := existingRaw.(CRDTObject)
	if !ok {
		return nil, false, fmt.Errorf("existing object is not a CRDTObject")
	}

	existingMeta := existing.GetCRDTMetadata()
	incomingMeta := incoming.GetCRDTMetadata()

	// Compare vector clocks
	comparison := CompareVClocks(existingMeta.Vclock, incomingMeta.Vclock)

	switch comparison {
	case VClockBefore:
		// Incoming is strictly newer, use it
		if err := s.storeReplica(ctx, key, incoming); err != nil {
			return nil, false, err
		}
		return incoming, false, nil

	case VClockAfter:
		// Existing is strictly newer, keep it
		return existing, false, nil

	case VClockEqual:
		// Same version, no change needed
		return existing, false, nil

	case VClockConcurrent:
		// Conflict - need to merge
		mergedRaw, err := existing.Merge(incoming)
		if err != nil {
			return nil, true, fmt.Errorf("merge failed: %w", err)
		}

		merged, ok := mergedRaw.(CRDTObject)
		if !ok {
			return nil, true, fmt.Errorf("merge result is not a CRDTObject")
		}

		// Merge the vector clocks
		mergedMeta := merged.GetCRDTMetadata()
		mergedMeta.Vclock = MergeVClocks(existingMeta.Vclock, incomingMeta.Vclock)
		// Take the max HLC
		mergedMeta.Hlc = MaxHLC(existingMeta.Hlc, incomingMeta.Hlc)
		merged.SetCRDTMetadata(mergedMeta)

		if err := s.storeReplica(ctx, key, merged); err != nil {
			return nil, true, err
		}
		return merged, true, nil

	default:
		return existing, false, nil
	}
}

// storeReplica stores a replica without ownership checks (for incoming gossip).
func (s *etcdCRDTStore) storeReplica(ctx context.Context, key string, obj CRDTObject) error {
	fullKey := path.Join(PrefixReplicated, key)

	// Update our HLC based on received timestamp
	meta := obj.GetCRDTMetadata()
	if meta != nil && meta.Hlc != nil {
		s.hlcClock.Update(meta.Hlc)
	}

	return s.PutObject(fullKey, obj)
}

// IsLocallyOwned returns true if this member owns the object.
func (s *etcdCRDTStore) IsLocallyOwned(ctx context.Context, key string) bool {
	return s.GetOwnerMember(ctx, key) == s.localMemberID
}

// GetOwnerMember returns the federation member that owns the object.
func (s *etcdCRDTStore) GetOwnerMember(ctx context.Context, key string) string {
	fullKey := path.Join(PrefixReplicated, key)
	obj, err := s.GetObject(fullKey)
	if err != nil {
		return ""
	}

	crdtObj, ok := obj.(CRDTObject)
	if !ok {
		return ""
	}

	meta := crdtObj.GetCRDTMetadata()
	if meta == nil {
		return ""
	}

	return meta.OwnerMemberId
}

// MarkTombstone marks an object as deleted.
func (s *etcdCRDTStore) MarkTombstone(ctx context.Context, key string) error {
	fullKey := path.Join(PrefixReplicated, key)

	return s.MutateObject(fullKey, func(k string, obj *common.Unwrappable) (error, bool) {
		crdtObj, ok := obj.Obj().(CRDTObject)
		if !ok {
			return fmt.Errorf("object is not a CRDTObject"), false
		}

		meta := crdtObj.GetCRDTMetadata()
		if meta == nil {
			return fmt.Errorf("object has no CRDT metadata"), false
		}

		// Check ownership
		if meta.OwnerMemberId != s.localMemberID {
			return ErrNotOwner, false
		}

		// Set tombstone
		meta.Tombstone = true
		meta.TombstoneAtNs = time.Now().UnixNano()
		if meta.Vclock == nil {
			meta.Vclock = make(map[string]uint64)
		}
		meta.Vclock[s.localMemberID]++
		meta.Hlc = s.hlcClock.Now()
		meta.OriginMemberId = s.localMemberID

		crdtObj.SetCRDTMetadata(meta)

		// Queue tombstone for gossip
		_ = s.addToOutbox(ctx, crdtObj)

		return nil, false
	})
}

// CleanExpiredTombstones removes old tombstones.
func (s *etcdCRDTStore) CleanExpiredTombstones(ctx context.Context, retentionHours int64) (int, error) {
	cutoff := time.Now().Add(-time.Duration(retentionHours) * time.Hour).UnixNano()
	cleaned := 0

	// Get all replicated objects
	objs, err := s.GetObjects(PrefixReplicated)
	if err != nil {
		return 0, err
	}

	for key, obj := range objs {
		crdtObj, ok := obj.(CRDTObject)
		if !ok {
			continue
		}

		meta := crdtObj.GetCRDTMetadata()
		if meta != nil && meta.Tombstone && meta.TombstoneAtNs < cutoff {
			if err := s.Delete(key); err == nil {
				cleaned++
			}
		}
	}

	return cleaned, nil
}

// addToOutbox queues an object change for gossip propagation.
func (s *etcdCRDTStore) addToOutbox(ctx context.Context, obj CRDTObject) error {
	meta := obj.GetCRDTMetadata()

	// Serialize the object
	data, err := obj.GetSerialData()
	if err != nil {
		return fmt.Errorf("failed to serialize object: %w", err)
	}

	entry := &v1.GossipOutboxEntry{
		Uuid: generateUUID(),
		Delta: &v1.GossipDelta{
			ObjectType: obj.GetObjectType(),
			ObjectUuid: obj.GetObjectUUID(),
			ObjectData: data,
			Crdt:       meta,
			Operation:  v1.DeltaOperation_DELTA_PUT,
		},
		AckedBy:     make(map[string]bool),
		CreatedAtNs: time.Now().UnixNano(),
	}

	if meta.Tombstone {
		entry.Delta.Operation = v1.DeltaOperation_DELTA_DELETE
	}

	outboxKey := path.Join(PrefixOutbox, entry.Uuid)
	return s.PutObject(outboxKey, &OutboxEntryAdapter{entry: entry})
}

// GetChangesSince returns changes since the given version.
func (s *etcdCRDTStore) GetChangesSince(ctx context.Context, sinceVersion int64) ([]*v1.GossipDelta, error) {
	// For now, return all objects with version > sinceVersion
	// A more sophisticated implementation would track versions
	objs, err := s.GetObjects(PrefixReplicated)
	if err != nil {
		return nil, err
	}

	var deltas []*v1.GossipDelta
	for _, obj := range objs {
		crdtObj, ok := obj.(CRDTObject)
		if !ok {
			continue
		}

		data, err := crdtObj.GetSerialData()
		if err != nil {
			continue
		}

		meta := crdtObj.GetCRDTMetadata()
		operation := v1.DeltaOperation_DELTA_PUT
		if meta != nil && meta.Tombstone {
			operation = v1.DeltaOperation_DELTA_DELETE
		}

		deltas = append(deltas, &v1.GossipDelta{
			ObjectType: crdtObj.GetObjectType(),
			ObjectUuid: crdtObj.GetObjectUUID(),
			ObjectData: data,
			Crdt:       meta,
			Operation:  operation,
		})
	}

	return deltas, nil
}

// GetOutboxEntries returns pending gossip entries.
func (s *etcdCRDTStore) GetOutboxEntries(ctx context.Context, limit int) ([]*v1.GossipOutboxEntry, error) {
	objs, err := s.GetObjects(PrefixOutbox)
	if err != nil {
		return nil, err
	}

	var entries []*v1.GossipOutboxEntry
	for _, obj := range objs {
		adapter, ok := obj.(*OutboxEntryAdapter)
		if !ok {
			continue
		}
		entries = append(entries, adapter.entry)
		if limit > 0 && len(entries) >= limit {
			break
		}
	}

	return entries, nil
}

// AckOutboxEntry marks an entry as acknowledged by a member.
func (s *etcdCRDTStore) AckOutboxEntry(ctx context.Context, entryUUID, memberID string) error {
	outboxKey := path.Join(PrefixOutbox, entryUUID)

	return s.MutateObject(outboxKey, func(k string, obj *common.Unwrappable) (error, bool) {
		adapter, ok := obj.Obj().(*OutboxEntryAdapter)
		if !ok {
			return fmt.Errorf("object is not an OutboxEntryAdapter"), false
		}

		if adapter.entry.AckedBy == nil {
			adapter.entry.AckedBy = make(map[string]bool)
		}
		adapter.entry.AckedBy[memberID] = true

		return nil, false
	})
}

// DeleteAckedOutboxEntries removes entries ACKed by all members.
func (s *etcdCRDTStore) DeleteAckedOutboxEntries(ctx context.Context, memberIDs []string) (int, error) {
	objs, err := s.GetObjects(PrefixOutbox)
	if err != nil {
		return 0, err
	}

	deleted := 0
	for key, obj := range objs {
		adapter, ok := obj.(*OutboxEntryAdapter)
		if !ok {
			continue
		}

		// Check if all members have ACKed
		allAcked := true
		for _, memberID := range memberIDs {
			if memberID == s.localMemberID {
				continue // Skip self
			}
			if !adapter.entry.AckedBy[memberID] {
				allAcked = false
				break
			}
		}

		if allAcked {
			if err := s.Delete(key); err == nil {
				deleted++
			}
		}
	}

	return deleted, nil
}

// generateUUID generates a unique identifier.
func generateUUID() string {
	return uuid.New().String()
}
