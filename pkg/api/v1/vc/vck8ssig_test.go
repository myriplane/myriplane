// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package vc

import (
	"context"
	"testing"

	spec "github.com/myriplane/pkg/apispec/v1/vc"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/metadata"
)

func TestUpdateVirtualClusterNetworkPolicy_TenantValidation(t *testing.T) {
	svc := VirtualClusterService{}

	// Create request with both tenant_name and tenant_uuid
	req := &spec.UpdateVCNPRequest{
		TenantName:            "test-tenant",
		TenantUuid:            "tenant-uuid",
		NewPolicy:             "policy-yaml",
		RestrictTenantTraffic: false,
	}

	// Create context with auth metadata
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer test-token"))

	// Should return validation error
	resp, err := svc.UpdateVirtualClusterNetworkPolicy(ctx, req)
	require.NoError(t, err)
	assert.Equal(t, "error", resp.GetStatus())
	assert.Contains(t, resp.GetError(), "tenant_name and tenant_uuid cannot both be specified")
}

func TestUpdateVirtualClusterNetworkPolicy_MissingAuth(t *testing.T) {
	svc := VirtualClusterService{}

	req := &spec.UpdateVCNPRequest{
		VcIds:     []string{"test.vc"},
		NewPolicy: "policy-yaml",
	}

	// Create context without auth metadata
	ctx := context.Background()

	resp, err := svc.UpdateVirtualClusterNetworkPolicy(ctx, req)
	require.NoError(t, err)
	assert.Equal(t, "error", resp.GetStatus())
	assert.Contains(t, resp.GetError(), "missing metadata")
}

func TestUpdateVirtualClusterNetworkPolicy_EmptyAuth(t *testing.T) {
	svc := VirtualClusterService{}

	req := &spec.UpdateVCNPRequest{
		VcIds:     []string{"test.vc"},
		NewPolicy: "policy-yaml",
	}

	// Create context with empty auth
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", ""))

	resp, err := svc.UpdateVirtualClusterNetworkPolicy(ctx, req)
	require.NoError(t, err)
	assert.Equal(t, "error", resp.GetStatus())
	assert.Contains(t, resp.GetError(), "unauthenticated")
}

func TestGetVCIdsForTenant_NoTenantProvided(t *testing.T) {
	// Test with neither name nor UUID
	vcIds, err := getVCIdsForTenant("", "")
	assert.Error(t, err)
	assert.Nil(t, vcIds)
	assert.Contains(t, err.Error(), "either tenant name or UUID must be provided")
}

func TestUpdateVirtualClusterNetworkPolicy_InvalidRequest(t *testing.T) {
	svc := VirtualClusterService{}

	// Test with no tenant and no vc_ids
	req := &spec.UpdateVCNPRequest{
		NewPolicy: "policy-yaml",
	}

	// Create context with auth metadata
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer test-token"))

	resp, err := svc.UpdateVirtualClusterNetworkPolicy(ctx, req)
	require.NoError(t, err)
	assert.Equal(t, "error", resp.GetStatus())
	assert.Contains(t, resp.GetError(), "invalid request")
}
