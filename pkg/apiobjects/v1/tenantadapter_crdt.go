// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package v1

import (
	"fmt"
	"time"

	"github.com/myriplane/pkg/store/common"
	"google.golang.org/protobuf/proto"
)

// TenantCRDTAdapter wraps a Tenant with CRDT metadata for federation replication.
// This is separate from TenantAdapter to support federation-aware operations
// while maintaining backward compatibility with non-federated deployments.
type TenantCRDTAdapter struct {
	tenant *Tenant
	crdt   *CRDTMetadata
	common.DefaultIndexHandler
	common.DeepCopyHandler
}

// SerWrapTenantCRDT creates a new CRDT adapter for a Tenant.
func SerWrapTenantCRDT(tenant *Tenant, crdt *CRDTMetadata) *TenantCRDTAdapter {
	ret := &TenantCRDTAdapter{
		tenant: tenant,
		crdt:   crdt,
	}
	ret.Self = ret
	return ret
}

// SerWrapTenantCRDTFromTenant creates a CRDT adapter from an existing tenant.
// Initializes CRDT metadata with the given owner member ID.
func SerWrapTenantCRDTFromTenant(tenant *Tenant, ownerMemberID string) *TenantCRDTAdapter {
	crdt := &CRDTMetadata{
		Vclock:        make(map[string]uint64),
		OwnerMemberId: ownerMemberID,
	}
	return SerWrapTenantCRDT(tenant, crdt)
}

// Finalize prepares the Tenant for storage.
func (a *TenantCRDTAdapter) Finalize() error {
	if a.tenant == nil {
		return fmt.Errorf("tenant is nil")
	}
	if a.tenant.Apiver == "" {
		a.tenant.Apiver = APIOBJECTS_VER
	}
	if a.tenant.Uuid == "" {
		return fmt.Errorf("tenant uuid is empty")
	}
	now := time.Now().UnixNano()
	if a.tenant.Created == 0 {
		a.tenant.Created = now
	}
	a.tenant.Updated = now
	return nil
}

// GetSerialData serializes the Tenant with CRDT metadata for storage.
// We store the tenant and CRDT metadata as a combined wrapper message.
func (a *TenantCRDTAdapter) GetSerialData() ([]byte, error) {
	// Create a wrapper that combines tenant and CRDT metadata
	// TenantCRDTWrapper is generated from crdt.proto
	wrapper := &TenantCRDTWrapper{
		Tenant: a.tenant,
		Crdt:   a.crdt,
	}
	anyobj, err := MakeAnyObject(wrapper)
	if err != nil {
		return nil, fmt.Errorf("error creating 'any' for protobuf: %w", err)
	}
	ret, err := proto.Marshal(anyobj)
	if err != nil {
		return nil, fmt.Errorf("error marshalling protobuf: %w", err)
	}
	return ret, nil
}

// GetTenant returns the underlying Tenant.
func (a *TenantCRDTAdapter) GetTenant() *Tenant {
	return a.tenant
}

// GetCRDTMetadata returns the CRDT metadata for this object.
func (a *TenantCRDTAdapter) GetCRDTMetadata() *CRDTMetadata {
	return a.crdt
}

// SetCRDTMetadata sets the CRDT metadata for this object.
func (a *TenantCRDTAdapter) SetCRDTMetadata(meta *CRDTMetadata) {
	a.crdt = meta
}

// GetObjectType returns the type identifier for this object.
func (a *TenantCRDTAdapter) GetObjectType() string {
	return "tenant"
}

// GetObjectUUID returns the unique identifier for this object.
func (a *TenantCRDTAdapter) GetObjectUUID() string {
	if a.tenant == nil {
		return ""
	}
	return a.tenant.Uuid
}

// CRDTMerge is the interface method for CRDT merging.
type CRDTMerger interface {
	Merge(other interface{}) (interface{}, error)
}

// Merge combines this Tenant with another version using CRDT semantics.
// Uses LWW (Last-Writer-Wins) for scalar fields based on Updated timestamp.
// Uses Add-Wins Set semantics for the VirtualClusters map.
// This method satisfies the crdt.CRDTObject interface.
func (a *TenantCRDTAdapter) Merge(other interface{}) (interface{}, error) {
	otherAdapter, ok := other.(*TenantCRDTAdapter)
	if !ok {
		return nil, fmt.Errorf("cannot merge with non-TenantCRDTAdapter object")
	}

	local := a.tenant
	remote := otherAdapter.tenant

	// Create merged tenant
	merged := &Tenant{
		Apiver: APIOBJECTS_VER,
		Uuid:   local.Uuid,
	}

	// LWW for scalar fields based on Updated timestamp
	if local.Updated >= remote.Updated {
		merged.Name = local.Name
		merged.Description = local.Description
		merged.Created = local.Created
		merged.Updated = local.Updated
	} else {
		merged.Name = remote.Name
		merged.Description = remote.Description
		merged.Created = remote.Created
		merged.Updated = remote.Updated
	}

	// Add-Wins Set merge for VirtualClusters map
	// All entries from both sides are included
	merged.VirtualClusters = make(map[string]*VCId)
	for k, v := range local.VirtualClusters {
		merged.VirtualClusters[k] = v
	}
	for k, v := range remote.VirtualClusters {
		// If same key exists in both, use deterministic tie-breaking
		if existing, exists := merged.VirtualClusters[k]; exists {
			// Use ClusterUuid for deterministic ordering
			if v.ClusterUuid > existing.ClusterUuid {
				merged.VirtualClusters[k] = v
			}
		} else {
			merged.VirtualClusters[k] = v
		}
	}

	// Merge CRDT metadata
	mergedCRDT := &CRDTMetadata{
		Vclock:        mergeVClocks(a.crdt.Vclock, otherAdapter.crdt.Vclock),
		Hlc:           maxHLC(a.crdt.Hlc, otherAdapter.crdt.Hlc),
		OwnerMemberId: a.crdt.OwnerMemberId, // Owner doesn't change
	}

	var result interface{} = SerWrapTenantCRDT(merged, mergedCRDT)
	return result, nil
}

// mergeVClocks merges two vector clocks by taking the max of each entry.
func mergeVClocks(a, b map[string]uint64) map[string]uint64 {
	merged := make(map[string]uint64)
	for k, v := range a {
		merged[k] = v
	}
	for k, v := range b {
		if existing, ok := merged[k]; !ok || v > existing {
			merged[k] = v
		}
	}
	return merged
}

// maxHLC returns the maximum of two HLC timestamps.
func maxHLC(a, b *HLCTimestamp) *HLCTimestamp {
	if compareHLCTimestamps(a, b) >= 0 {
		return a
	}
	return b
}

// SetupIndexes configures the standard indexes for tenant lookup.
func (a *TenantCRDTAdapter) SetupIndexes() {
	if a.tenant == nil {
		return
	}
	a.Indexes(
		common.UpdateIndex(TENANT_BY_NAME_INDEX, MakeIndexFriendlyName(a.tenant.Name)).Pointer(a.tenant.Uuid),
		common.UpdateIndex(TENANT_BY_UUID_INDEX, a.tenant.Uuid).Pointer(a.tenant.Uuid),
	)
}

// NewTenantCRDTAdapterFromWrapper creates a TenantCRDTAdapter from a deserialized wrapper.
func NewTenantCRDTAdapterFromWrapper(wrapper *TenantCRDTWrapper, crdt *CRDTMetadata) *TenantCRDTAdapter {
	if wrapper == nil {
		return nil
	}
	meta := crdt
	if meta == nil {
		meta = wrapper.Crdt
	}
	return SerWrapTenantCRDT(wrapper.Tenant, meta)
}

// Note: TenantCRDTWrapper is generated from crdt.proto
