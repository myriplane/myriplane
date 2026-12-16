// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package tenant

// ReconcileVCAssociations reports whether omitted manifest VCs should be detached from the tenant.
func (req *PatchTenantRequest) ReconcileVCAssociations() bool {
	if req == nil {
		return false
	}
	return req.Options == "reconcile"
}

// PruneDetachedVCs reports whether sole-owned detached VCs should be deleted (after reconcile).
func (req *PatchTenantRequest) PruneDetachedVCs() bool {
	if req == nil {
		return false
	}
	return req.Options == "reconcile" && req.GetPrune()
}
