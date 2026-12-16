// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package v1

import (
	"sort"
	"testing"

	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	tenantspec "github.com/myriplane/pkg/apispec/v1/tenant"
)

func sortPretendActions(a []PretendAction) {
	sort.Slice(a, func(i, j int) bool {
		if a[i].ClusterName != a[j].ClusterName {
			return a[i].ClusterName < a[j].ClusterName
		}
		if a[i].VCName != a[j].VCName {
			return a[i].VCName < a[j].VCName
		}
		return a[i].Action < a[j].Action
	})
}

func TestComputePretendActions_merge_keepOmitted(t *testing.T) {
	const cluUUID = "cluster-uuid-1"
	globalA := apiobjects.VcGlobalName(cluUUID, "vca")
	globalB := apiobjects.VcGlobalName(cluUUID, "vcb")

	current := &apiobjects.Tenant{
		Name: "tenant-1",
		Uuid: "tenant-uuid-1",
		VirtualClusters: map[string]*apiobjects.VCId{
			globalA: {Name: "vca", ClusterName: "c1", ClusterUuid: cluUUID},
			globalB: {Name: "vcb", ClusterName: "c1", ClusterUuid: cluUUID},
		},
	}
	req := &tenantspec.PatchTenantRequest{
		Options: "merge",
		Tenant:  &apiobjects.Tenant{Name: "tenant-1"},
		VirtualClusters: []*tenantspec.TenantVCPatch{
			{Name: "vca", ClusterName: "c1"},
		},
	}
	allTenants := []*apiobjects.Tenant{current}

	got := computePretendActions(req, current, allTenants)
	sortPretendActions(got)
	want := []PretendAction{
		{TenantName: "tenant-1", ClusterName: "c1", VCName: "vca", Action: "unchanged"},
		{TenantName: "tenant-1", ClusterName: "c1", VCName: "vcb", Action: "keep"},
	}
	sortPretendActions(want)
	if len(got) != len(want) {
		t.Fatalf("len = %d, want %d; got %#v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestComputePretendActions_reconcile_detachOmitted(t *testing.T) {
	const cluUUID = "cluster-uuid-1"
	globalA := apiobjects.VcGlobalName(cluUUID, "vca")
	globalB := apiobjects.VcGlobalName(cluUUID, "vcb")

	current := &apiobjects.Tenant{
		Name: "tenant-1",
		Uuid: "tenant-uuid-1",
		VirtualClusters: map[string]*apiobjects.VCId{
			globalA: {Name: "vca", ClusterName: "c1", ClusterUuid: cluUUID},
			globalB: {Name: "vcb", ClusterName: "c1", ClusterUuid: cluUUID},
		},
	}
	req := &tenantspec.PatchTenantRequest{
		Options: "reconcile",
		Tenant:  &apiobjects.Tenant{Name: "tenant-1"},
		VirtualClusters: []*tenantspec.TenantVCPatch{
			{Name: "vca", ClusterName: "c1"},
		},
	}
	allTenants := []*apiobjects.Tenant{current}

	got := computePretendActions(req, current, allTenants)
	sortPretendActions(got)
	want := []PretendAction{
		{TenantName: "tenant-1", ClusterName: "c1", VCName: "vca", Action: "unchanged"},
		{TenantName: "tenant-1", ClusterName: "c1", VCName: "vcb", Action: "detach"},
	}
	sortPretendActions(want)
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestComputePretendActions_reconcilePrune_deleteSoleOwned(t *testing.T) {
	const cluUUID = "cluster-uuid-1"
	globalA := apiobjects.VcGlobalName(cluUUID, "vca")
	globalB := apiobjects.VcGlobalName(cluUUID, "vcb")

	current := &apiobjects.Tenant{
		Name: "tenant-1",
		Uuid: "tenant-uuid-1",
		VirtualClusters: map[string]*apiobjects.VCId{
			globalA: {Name: "vca", ClusterName: "c1", ClusterUuid: cluUUID},
			globalB: {Name: "vcb", ClusterName: "c1", ClusterUuid: cluUUID},
		},
	}
	req := &tenantspec.PatchTenantRequest{
		Options: "reconcile",
		Prune:   true,
		Tenant:  &apiobjects.Tenant{Name: "tenant-1"},
		VirtualClusters: []*tenantspec.TenantVCPatch{
			{Name: "vca", ClusterName: "c1"},
		},
	}
	allTenants := []*apiobjects.Tenant{current}

	got := computePretendActions(req, current, allTenants)
	sortPretendActions(got)
	want := []PretendAction{
		{TenantName: "tenant-1", ClusterName: "c1", VCName: "vca", Action: "unchanged"},
		{TenantName: "tenant-1", ClusterName: "c1", VCName: "vcb", Action: "delete"},
	}
	sortPretendActions(want)
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestComputePretendActions_reconcilePrune_sharedShowsDetachShared(t *testing.T) {
	const cluUUID = "cluster-uuid-1"
	globalB := apiobjects.VcGlobalName(cluUUID, "vcb")

	tenant1 := &apiobjects.Tenant{
		Name: "tenant-1",
		Uuid: "tenant-uuid-1",
		VirtualClusters: map[string]*apiobjects.VCId{
			globalB: {Name: "vcb", ClusterName: "c1", ClusterUuid: cluUUID},
		},
	}
	tenant2 := &apiobjects.Tenant{
		Name: "tenant-2",
		Uuid: "tenant-uuid-2",
		VirtualClusters: map[string]*apiobjects.VCId{
			globalB: {Name: "vcb", ClusterName: "c1", ClusterUuid: cluUUID},
		},
	}
	req := &tenantspec.PatchTenantRequest{
		Options:         "reconcile",
		Prune:           true,
		Tenant:          &apiobjects.Tenant{Name: "tenant-1"},
		VirtualClusters: []*tenantspec.TenantVCPatch{},
	}
	allTenants := []*apiobjects.Tenant{tenant1, tenant2}

	got := computePretendActions(req, tenant1, allTenants)
	if len(got) != 1 {
		t.Fatalf("got %#v", got)
	}
	if got[0].Action != "detach (shared)" {
		t.Fatalf("Action = %q, want detach (shared)", got[0].Action)
	}
}

func TestComputePretendActions_createNewFromManifest(t *testing.T) {
	req := &tenantspec.PatchTenantRequest{
		Options: "merge",
		Tenant:  &apiobjects.Tenant{Name: "tenant-1"},
		VirtualClusters: []*tenantspec.TenantVCPatch{
			{Name: "newvc", ClusterName: "c1"},
		},
	}
	got := computePretendActions(req, nil, nil)
	if len(got) != 1 || got[0].Action != "create" {
		t.Fatalf("got %#v", got)
	}
}

func TestActionLabel_pastAndPretend(t *testing.T) {
	if actionLabel("detach", true) != "detach (pretend)" {
		t.Fatal(actionLabel("detach", true))
	}
	if actionLabel("detach", false) != "detached" {
		t.Fatal(actionLabel("detach", false))
	}
}
