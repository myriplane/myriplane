// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package tenant

import (
	"testing"
)

func TestPatchTenantRequest_ReconcileVCAssociations(t *testing.T) {
	tests := []struct {
		name string
		req  *PatchTenantRequest
		want bool
	}{
		{"nil", nil, false},
		{"empty options", &PatchTenantRequest{}, false},
		{"merge", &PatchTenantRequest{Options: "merge"}, false},
		{"reconcile", &PatchTenantRequest{Options: "reconcile"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.req.ReconcileVCAssociations(); got != tt.want {
				t.Fatalf("ReconcileVCAssociations() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPatchTenantRequest_PruneDetachedVCs(t *testing.T) {
	tests := []struct {
		name string
		req  *PatchTenantRequest
		want bool
	}{
		{"nil", nil, false},
		{"merge no prune", &PatchTenantRequest{Options: "merge", Prune: false}, false},
		{"merge with prune", &PatchTenantRequest{Options: "merge", Prune: true}, false},
		{"reconcile no prune", &PatchTenantRequest{Options: "reconcile", Prune: false}, false},
		{"reconcile with prune", &PatchTenantRequest{Options: "reconcile", Prune: true}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.req.PruneDetachedVCs(); got != tt.want {
				t.Fatalf("PruneDetachedVCs() = %v, want %v", got, tt.want)
			}
		})
	}
}
