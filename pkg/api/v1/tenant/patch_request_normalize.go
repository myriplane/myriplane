// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package tenant

import (
	"fmt"

	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	spec "github.com/myriplane/pkg/apispec/v1/tenant"
	"google.golang.org/grpc/codes"
)

// normalizePatchTenantRequest normalizes options, validates prune usage, and ensures
// VirtualClusters is a non-nil slice (empty manifest) so reconciliation and workflow
// scheduling behave consistently.
func normalizePatchTenantRequest(req *spec.PatchTenantRequest) error {
	switch req.Options {
	case "", "merge":
		req.Options = "merge"
		if req.GetPrune() {
			return apiobjects.MakeMyriGrpcErrorNoFail(codes.InvalidArgument,
				"prune is only valid with options=reconcile", nil)
		}
	case "reconcile":
		// prune flag controls sole-owned VC deletion after detach
	default:
		return apiobjects.MakeMyriGrpcErrorNoFail(codes.InvalidArgument,
			fmt.Sprintf("invalid options: %q (valid: merge, reconcile)", req.Options), nil)
	}
	if req.VirtualClusters == nil {
		req.VirtualClusters = []*spec.TenantVCPatch{}
	}
	return nil
}
