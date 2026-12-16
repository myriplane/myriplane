// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package federation

import (
	"context"
	"fmt"

	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	"github.com/myriplane/pkg/federation/crdt"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// OwnershipChecker provides federation ownership checks for API services.
// When federation is disabled, all operations are allowed.
// When federation is enabled, write operations require local ownership.
type OwnershipChecker struct {
	enabled     bool
	crdtStore   crdt.CRDTStore
	localMember *apiobjects.FederationMember
}

// NewOwnershipChecker creates a new ownership checker.
func NewOwnershipChecker(enabled bool, crdtStore crdt.CRDTStore, localMember *apiobjects.FederationMember) *OwnershipChecker {
	return &OwnershipChecker{
		enabled:     enabled,
		crdtStore:   crdtStore,
		localMember: localMember,
	}
}

// GetOwnershipChecker returns the global ownership checker.
// Returns nil if federation is not initialized.
func GetOwnershipChecker() *OwnershipChecker {
	setup := Setup()
	if setup == nil || !setup.enabled {
		return &OwnershipChecker{enabled: false}
	}
	return &OwnershipChecker{
		enabled:     setup.enabled,
		crdtStore:   setup.crdtStore,
		localMember: setup.localMember,
	}
}

// CheckWritePermission checks if a write operation is allowed for the given key.
// Returns nil if allowed, or an error with the owner member ID if not.
func (oc *OwnershipChecker) CheckWritePermission(ctx context.Context, objectType, objectUUID string) error {
	if !oc.enabled || oc.crdtStore == nil {
		return nil // Federation disabled, all writes allowed
	}

	key := oc.crdtStore.Join("replicated", objectType+"s", objectUUID)

	// Check if this is a new object (no owner yet) or locally owned
	owner := oc.crdtStore.GetOwnerMember(ctx, key)
	if owner == "" {
		// New object, will be owned by local member
		return nil
	}

	localID := oc.crdtStore.GetLocalMemberID()
	if owner == localID {
		return nil // Locally owned, write allowed
	}

	// Not owned by us, return error with routing hint
	return status.Errorf(codes.PermissionDenied,
		"object is owned by federation member %s; update must be sent to that member", owner)
}

// CheckTenantWritePermission checks if writing to a tenant is allowed.
func (oc *OwnershipChecker) CheckTenantWritePermission(ctx context.Context, tenantUUID string) error {
	return oc.CheckWritePermission(ctx, "tenant", tenantUUID)
}

// CheckUserWritePermission checks if writing to a user is allowed.
func (oc *OwnershipChecker) CheckUserWritePermission(ctx context.Context, userUUID string) error {
	return oc.CheckWritePermission(ctx, "user", userUUID)
}

// CheckVCLocationWritePermission checks if writing to a VC location is allowed.
func (oc *OwnershipChecker) CheckVCLocationWritePermission(ctx context.Context, vcUUID string) error {
	return oc.CheckWritePermission(ctx, "vc_location", vcUUID)
}

// CheckClusterSummaryWritePermission checks if writing to a cluster summary is allowed.
func (oc *OwnershipChecker) CheckClusterSummaryWritePermission(ctx context.Context, clusterUUID string) error {
	return oc.CheckWritePermission(ctx, "cluster_summary", clusterUUID)
}

// GetOwner returns the owner member ID for an object.
// Returns empty string if federation is disabled or object doesn't exist.
func (oc *OwnershipChecker) GetOwner(ctx context.Context, objectType, objectUUID string) string {
	if !oc.enabled || oc.crdtStore == nil {
		return ""
	}
	key := oc.crdtStore.Join("replicated", objectType+"s", objectUUID)
	return oc.crdtStore.GetOwnerMember(ctx, key)
}

// GetTenantOwner returns the owner member ID for a tenant.
func (oc *OwnershipChecker) GetTenantOwner(ctx context.Context, tenantUUID string) string {
	return oc.GetOwner(ctx, "tenant", tenantUUID)
}

// IsLocallyOwned returns true if the object is owned by this member.
func (oc *OwnershipChecker) IsLocallyOwned(ctx context.Context, objectType, objectUUID string) bool {
	if !oc.enabled || oc.crdtStore == nil {
		return true // Federation disabled, everything is "local"
	}
	key := oc.crdtStore.Join("replicated", objectType+"s", objectUUID)
	return oc.crdtStore.IsLocallyOwned(ctx, key)
}

// IsTenantLocallyOwned returns true if the tenant is owned by this member.
func (oc *OwnershipChecker) IsTenantLocallyOwned(ctx context.Context, tenantUUID string) bool {
	return oc.IsLocallyOwned(ctx, "tenant", tenantUUID)
}

// OwnershipInfo contains ownership information for API responses.
type OwnershipInfo struct {
	IsLocallyOwned  bool   `json:"is_locally_owned"`
	OwnerMemberID   string `json:"owner_member_id,omitempty"`
	OwnerMemberName string `json:"owner_member_name,omitempty"`
}

// GetOwnershipInfo returns ownership information for an object.
func (oc *OwnershipChecker) GetOwnershipInfo(ctx context.Context, objectType, objectUUID string) *OwnershipInfo {
	if !oc.enabled {
		return &OwnershipInfo{IsLocallyOwned: true}
	}

	ownerID := oc.GetOwner(ctx, objectType, objectUUID)
	if ownerID == "" {
		return &OwnershipInfo{IsLocallyOwned: true}
	}

	localID := oc.crdtStore.GetLocalMemberID()
	isLocal := ownerID == localID

	// Get owner name if available
	var ownerName string
	if setup != nil && setup.registry != nil {
		if member, ok := setup.registry.GetMember(ownerID); ok {
			ownerName = member.Name
		}
	}

	return &OwnershipInfo{
		IsLocallyOwned:  isLocal,
		OwnerMemberID:   ownerID,
		OwnerMemberName: ownerName,
	}
}

// GetTenantOwnershipInfo returns ownership information for a tenant.
func (oc *OwnershipChecker) GetTenantOwnershipInfo(ctx context.Context, tenantUUID string) *OwnershipInfo {
	return oc.GetOwnershipInfo(ctx, "tenant", tenantUUID)
}

// WrapWithOwnershipCheck wraps an error with ownership context if the object is not locally owned.
// This is useful for providing routing hints in error messages.
func (oc *OwnershipChecker) WrapWithOwnershipCheck(ctx context.Context, objectType, objectUUID string, err error) error {
	if err == nil {
		return nil
	}
	if !oc.enabled {
		return err
	}

	ownerID := oc.GetOwner(ctx, objectType, objectUUID)
	if ownerID == "" || ownerID == oc.crdtStore.GetLocalMemberID() {
		return err
	}

	return fmt.Errorf("%w (note: object is owned by federation member %s)", err, ownerID)
}
