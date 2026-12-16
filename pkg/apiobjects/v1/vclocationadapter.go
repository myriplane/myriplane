// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package v1

import (
	"fmt"
	"time"

	"github.com/myriplane/pkg/store/common"
	"google.golang.org/protobuf/proto"
)

// VCLocationAdapter wraps a VCLocation for storage with CRDT support.
type VCLocationAdapter struct {
	loc *VCLocation
	common.DefaultIndexHandler
	common.DeepCopyHandler
}

// SerWrapVCLocation creates a new adapter for a VCLocation.
func SerWrapVCLocation(loc *VCLocation) *VCLocationAdapter {
	ret := &VCLocationAdapter{loc: loc}
	ret.Self = ret
	return ret
}

// Finalize prepares the VCLocation for storage.
func (a *VCLocationAdapter) Finalize() error {
	if a.loc == nil {
		return fmt.Errorf("vc location is nil")
	}
	if a.loc.Apiver == "" {
		a.loc.Apiver = APIOBJECTS_VER
	}
	if a.loc.VcUuid == "" {
		return fmt.Errorf("vc location vc_uuid is empty")
	}
	return nil
}

// GetSerialData serializes the VCLocation for storage.
func (a *VCLocationAdapter) GetSerialData() ([]byte, error) {
	anyobj, err := MakeAnyObject(a.loc)
	if err != nil {
		return nil, fmt.Errorf("error creating 'any' for protobuf: %w", err)
	}
	ret, err := proto.Marshal(anyobj)
	if err != nil {
		return nil, fmt.Errorf("error marshalling protobuf: %w", err)
	}
	return ret, nil
}

// GetVCLocation returns the underlying VCLocation.
func (a *VCLocationAdapter) GetVCLocation() *VCLocation {
	return a.loc
}

// GetCRDTMetadata returns the CRDT metadata for this object.
func (a *VCLocationAdapter) GetCRDTMetadata() *CRDTMetadata {
	if a.loc == nil {
		return nil
	}
	return a.loc.Crdt
}

// SetCRDTMetadata sets the CRDT metadata for this object.
func (a *VCLocationAdapter) SetCRDTMetadata(meta *CRDTMetadata) {
	if a.loc != nil {
		a.loc.Crdt = meta
	}
}

// GetObjectType returns the type identifier for this object.
func (a *VCLocationAdapter) GetObjectType() string {
	return "vc_location"
}

// GetObjectUUID returns the unique identifier for this object.
func (a *VCLocationAdapter) GetObjectUUID() string {
	if a.loc == nil {
		return ""
	}
	return a.loc.VcUuid
}

// Merge combines this VCLocation with another version.
// VCLocation uses Last-Writer-Wins semantics based on HLC timestamp.
// This method satisfies the crdt.CRDTObject interface.
func (a *VCLocationAdapter) Merge(other interface{}) (interface{}, error) {
	otherAdapter, ok := other.(*VCLocationAdapter)
	if !ok {
		return nil, fmt.Errorf("cannot merge with non-VCLocationAdapter object")
	}

	local := a.loc
	remote := otherAdapter.loc

	// Use HLC for conflict resolution (Last-Writer-Wins)
	localHLC := local.Crdt.GetHlc()
	remoteHLC := remote.Crdt.GetHlc()

	var winner *VCLocation
	if compareHLCTimestamps(localHLC, remoteHLC) >= 0 {
		winner = proto.Clone(local).(*VCLocation)
	} else {
		winner = proto.Clone(remote).(*VCLocation)
	}

	var result interface{} = SerWrapVCLocation(winner)
	return result, nil
}

// compareHLCTimestamps compares two HLC timestamps.
// Returns -1 if a < b, 0 if equal, 1 if a > b.
func compareHLCTimestamps(a, b *HLCTimestamp) int {
	if a == nil && b == nil {
		return 0
	}
	if a == nil {
		return -1
	}
	if b == nil {
		return 1
	}

	if a.WallTimeNs < b.WallTimeNs {
		return -1
	}
	if a.WallTimeNs > b.WallTimeNs {
		return 1
	}

	if a.Logical < b.Logical {
		return -1
	}
	if a.Logical > b.Logical {
		return 1
	}

	if a.NodeId < b.NodeId {
		return -1
	}
	if a.NodeId > b.NodeId {
		return 1
	}

	return 0
}

// NewVCLocation creates a new VCLocation with initialized fields.
func NewVCLocation(vcUUID, vcName, tenantUUID, hostingMemberID, clusterUUID, clusterName, namespace string) *VCLocation {
	now := time.Now().UnixNano()
	return &VCLocation{
		Apiver:             APIOBJECTS_VER,
		VcUuid:             vcUUID,
		VcName:             vcName,
		TenantUuid:         tenantUUID,
		HostingMemberId:    hostingMemberID,
		ClusterUuid:        clusterUUID,
		ClusterName:        clusterName,
		InClusterNamespace: namespace,
		Status:             STATUS_NEW,
		LastStatusChangeNs: now,
		Crdt: &CRDTMetadata{
			Vclock:        make(map[string]uint64),
			OwnerMemberId: hostingMemberID,
		},
	}
}

// VCLocationFromVC creates a VCLocation from a VC and its hosting information.
func VCLocationFromVC(vc *VC, hostingMemberID, clusterUUID, clusterName string) *VCLocation {
	return NewVCLocation(
		vc.Uuid,
		vc.Name,
		"", // tenant UUID would need to be looked up separately
		hostingMemberID,
		clusterUUID,
		clusterName,
		vc.InClusterNamespace,
	)
}

// NewVCLocationAdapter creates a new VCLocationAdapter from a VCLocation.
// This is an alias for SerWrapVCLocation for consistency with other adapters.
func NewVCLocationAdapter(loc *VCLocation) *VCLocationAdapter {
	return SerWrapVCLocation(loc)
}
