// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package tenant

import (
	"testing"

	v1 "github.com/myriplane/pkg/apiobjects/v1"
	spec "github.com/myriplane/pkg/apispec/v1/tenant"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestNormalizePatchTenantRequest(t *testing.T) {
	t.Run("empty options becomes merge", func(t *testing.T) {
		req := &spec.PatchTenantRequest{Options: ""}
		if err := normalizePatchTenantRequest(req); err != nil {
			t.Fatal(err)
		}
		if req.Options != "merge" {
			t.Fatalf("Options = %q, want merge", req.Options)
		}
		if req.VirtualClusters == nil {
			t.Fatal("VirtualClusters should be non-nil")
		}
		if len(req.VirtualClusters) != 0 {
			t.Fatalf("len(VirtualClusters) = %d, want 0", len(req.VirtualClusters))
		}
	})

	t.Run("merge with prune is invalid", func(t *testing.T) {
		req := &spec.PatchTenantRequest{Options: "merge", Prune: true}
		err := normalizePatchTenantRequest(req)
		if err == nil {
			t.Fatal("expected error")
		}
		st, ok := status.FromError(err)
		if !ok || st.Code() != codes.InvalidArgument {
			t.Fatalf("got %v, want InvalidArgument", err)
		}
	})

	t.Run("reconcile accepts prune true", func(t *testing.T) {
		req := &spec.PatchTenantRequest{Options: "reconcile", Prune: true}
		if err := normalizePatchTenantRequest(req); err != nil {
			t.Fatal(err)
		}
		if req.Options != "reconcile" || !req.Prune {
			t.Fatalf("req = %+v", req)
		}
	})

	t.Run("invalid options", func(t *testing.T) {
		req := &spec.PatchTenantRequest{Options: "reconcile+prune"}
		err := normalizePatchTenantRequest(req)
		if err == nil {
			t.Fatal("expected error")
		}
		st, ok := status.FromError(err)
		if !ok || st.Code() != codes.InvalidArgument {
			t.Fatalf("got %v", err)
		}
	})

	t.Run("nil virtual clusters normalized", func(t *testing.T) {
		req := &spec.PatchTenantRequest{
			Options: "reconcile",
			Tenant:  &v1.Tenant{Name: "t1"},
		}
		if err := normalizePatchTenantRequest(req); err != nil {
			t.Fatal(err)
		}
		if req.VirtualClusters == nil {
			t.Fatal("VirtualClusters should be non-nil slice")
		}
	})

	t.Run("existing virtual clusters unchanged", func(t *testing.T) {
		orig := []*spec.TenantVCPatch{{Name: "vc1", ClusterName: "c1"}}
		req := &spec.PatchTenantRequest{
			Options:         "reconcile",
			VirtualClusters: orig,
		}
		if err := normalizePatchTenantRequest(req); err != nil {
			t.Fatal(err)
		}
		if len(req.VirtualClusters) != 1 || req.VirtualClusters[0].Name != "vc1" {
			t.Fatalf("VirtualClusters = %+v", req.VirtualClusters)
		}
	})
}
