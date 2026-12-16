// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package tenant

import (
	"testing"

	"buf.build/go/protovalidate"
	v1 "github.com/myriplane/pkg/apiobjects/v1"
	spec "github.com/myriplane/pkg/apispec/v1/tenant"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCreateTenant_Validation(t *testing.T) {
	validator, err := protovalidate.New()
	require.NoError(t, err, "failed to create validator")

	tests := []struct {
		name      string
		input     *spec.CreateTenantRequest
		wantError bool
		errorMsgs []string
	}{
		{
			name: "normal case",
			input: &spec.CreateTenantRequest{
				Tenant: &v1.Tenant{
					Name: "t-1",
				},
			},
			wantError: false,
		},
		{
			name: "failure case: tenant.Name is empty",
			input: &spec.CreateTenantRequest{
				Tenant: &v1.Tenant{
					Name: "",
				},
			},
			wantError: true,
			errorMsgs: []string{
				"value length must be at least 1 characters",
				"value does not match regex pattern `^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`",
			},
		},
		{
			name: "failure case: tenant.Name parameter is empty",
			input: &spec.CreateTenantRequest{
				Tenant: &v1.Tenant{},
			},
			wantError: true,
			errorMsgs: []string{
				"value length must be at least 1 characters",
				"value does not match regex pattern `^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`",
			},
		},
		{
			name: "failure case: tenant.Name is too long",
			input: &spec.CreateTenantRequest{
				Tenant: &v1.Tenant{
					Name: "12345678",
				},
			},
			wantError: true,
			errorMsgs: []string{
				"value length must be at most 7 characters",
			},
		},
		{
			name: "normal case: tenant.Name is 7 characters",
			input: &spec.CreateTenantRequest{
				Tenant: &v1.Tenant{
					Name: "1234567",
				},
			},
			wantError: false,
		},
		{
			name: "failure case: tenant.Name contains uppercase letters",
			input: &spec.CreateTenantRequest{
				Tenant: &v1.Tenant{
					Name: "Tenant-1",
				},
			},
			wantError: true,
			errorMsgs: []string{
				"value does not match regex pattern `^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`",
			},
		},
		{
			name: "failure case: tenant.Name contains a symbol other than a hyphen (-)",
			input: &spec.CreateTenantRequest{
				Tenant: &v1.Tenant{
					Name: "tenant.1",
				},
			},
			wantError: true,
			errorMsgs: []string{
				"value does not match regex pattern `^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`",
			},
		},
		{
			name: "failure case: tenant.Name begins with a character other than a lowercase letter or a number",
			input: &spec.CreateTenantRequest{
				Tenant: &v1.Tenant{
					Name: "-1",
				},
			},
			wantError: true,
			errorMsgs: []string{
				"value does not match regex pattern `^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validator.Validate(tt.input)

			if tt.wantError {
				assert.Error(t, err, "Expected error but got none")
			}

			if len(tt.errorMsgs) > 0 {
				vErr, ok := err.(*protovalidate.ValidationError)
				require.True(t, ok, "Failed to cast ValidationError")

				actualMessages := make([]string, 0)
				for _, v := range vErr.Violations {
					actualMessages = append(actualMessages, *v.Proto.Message)
				}

				for _, expectedMsg := range tt.errorMsgs {
					assert.Contains(
						t,
						actualMessages,
						expectedMsg,
						"Expected error message '%s' not found, Actual messages: %v",
						expectedMsg,
						actualMessages)
				}

			} else {
				assert.NoError(t, err, "Unexpected error occured")
			}
		})
	}
}

func TestPatchTenant_Validation(t *testing.T) {
	validator, err := protovalidate.New()
	require.NoError(t, err, "failed to create validator")

	tests := []struct {
		name      string
		input     *spec.PatchTenantRequest
		wantError bool
		errorMsgs []string
	}{
		{
			name: "normal case",
			input: &spec.PatchTenantRequest{
				Tenant: &v1.Tenant{
					Name: "t-1",
				},
			},
			wantError: false,
		},
		{
			name: "normal case",
			input: &spec.PatchTenantRequest{
				Tenant: &v1.Tenant{
					Name: "t-1",
				},
				VirtualClusters: []*spec.TenantVCPatch{
					{
						Name:        "vc-name",
						ClusterName: "cluster-name",
					},
				},
			},
			wantError: false,
		},
		{
			name: "failure case: tenant.Name is empty",
			input: &spec.PatchTenantRequest{
				Tenant: &v1.Tenant{
					Name: "",
				},
			},
			wantError: true,
			errorMsgs: []string{
				"value length must be at least 1 characters",
				"value does not match regex pattern `^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`",
			},
		},
		{
			name: "failure case: tenant.Name parameter is empty",
			input: &spec.PatchTenantRequest{
				Tenant: &v1.Tenant{},
			},
			wantError: true,
			errorMsgs: []string{
				"value length must be at least 1 characters",
				"value does not match regex pattern `^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`",
			},
		},
		{
			name: "failure case: tenant.Name is too long",
			input: &spec.PatchTenantRequest{
				Tenant: &v1.Tenant{
					Name: "12345678",
				},
			},
			wantError: true,
			errorMsgs: []string{
				"value length must be at most 7 characters",
			},
		},
		{
			name: "normal case: tenant.Name is 7 characters",
			input: &spec.PatchTenantRequest{
				Tenant: &v1.Tenant{
					Name: "1234567",
				},
			},
			wantError: false,
		},
		{
			name: "failure case: tenant.Name contains uppercase letters",
			input: &spec.PatchTenantRequest{
				Tenant: &v1.Tenant{
					Name: "Tenant-1",
				},
			},
			wantError: true,
			errorMsgs: []string{
				"value does not match regex pattern `^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`",
			},
		},
		{
			name: "failure case: tenant.Name contains a symbol other than a hyphen (-)",
			input: &spec.PatchTenantRequest{
				Tenant: &v1.Tenant{
					Name: "tenant.1",
				},
			},
			wantError: true,
			errorMsgs: []string{
				"value does not match regex pattern `^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`",
			},
		},
		{
			name: "failure case: tenant.Name begins with a character other than a lowercase letter or a number",
			input: &spec.PatchTenantRequest{
				Tenant: &v1.Tenant{
					Name: "-1",
				},
			},
			wantError: true,
			errorMsgs: []string{
				"value does not match regex pattern `^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`",
			},
		},
		{
			name: "failure case: tenant.Name begins with a character other than a lowercase letter or digit",
			input: &spec.PatchTenantRequest{
				Tenant: &v1.Tenant{
					Name: "-1",
				},
			},
			wantError: true,
			errorMsgs: []string{
				"value does not match regex pattern `^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`",
			},
		},
		{
			name: "failure case: virtualClusters.Name is empty",
			input: &spec.PatchTenantRequest{
				Tenant: &v1.Tenant{
					Name: "tenant-1",
				},
				VirtualClusters: []*spec.TenantVCPatch{
					{
						Name:        "",
						ClusterName: "cluster-name",
					},
				},
			},
			wantError: true,
			errorMsgs: []string{
				"value length must be at least 1 characters",
				"value does not match regex pattern `^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\.[a-z0-9]([\\-a-z0-9]*[a-z0-9])?)*$`",
			},
		},
		{
			name: "failure case: virtualClusters.Name is too long",
			input: &spec.PatchTenantRequest{
				Tenant: &v1.Tenant{
					Name: "t-1",
				},
				VirtualClusters: []*spec.TenantVCPatch{
					{
						Name:        "1234567890",
						ClusterName: "cluster-name",
					},
				},
			},
			wantError: true,
			errorMsgs: []string{
				"value length must be at most 9 characters",
			},
		},
		{
			name: "normal case:",
			input: &spec.PatchTenantRequest{
				Tenant: &v1.Tenant{
					Name: "t-1",
				},
				VirtualClusters: []*spec.TenantVCPatch{
					{
						Name:        "123456789",
						ClusterName: "cluster-name",
					},
				},
			},
			wantError: false,
		},
		{
			name: "failure case: virtualClusters.Name contains uppercase letters",
			input: &spec.PatchTenantRequest{
				Tenant: &v1.Tenant{
					Name: "tenant-1",
				},
				VirtualClusters: []*spec.TenantVCPatch{
					{
						Name:        "VC-1",
						ClusterName: "cluster-name",
					},
				},
			},
			wantError: true,
			errorMsgs: []string{
				"value does not match regex pattern `^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\.[a-z0-9]([\\-a-z0-9]*[a-z0-9])?)*$`",
			},
		},
		{
			name: "failure case: virtualClusters.Name contains a symbol other than hyphens (-) and periods (.)",
			input: &spec.PatchTenantRequest{
				Tenant: &v1.Tenant{
					Name: "tenant-1",
				},
				VirtualClusters: []*spec.TenantVCPatch{
					{
						Name:        "vc_1",
						ClusterName: "cluster-name",
					},
				},
			},
			wantError: true,
			errorMsgs: []string{
				"value does not match regex pattern `^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\.[a-z0-9]([\\-a-z0-9]*[a-z0-9])?)*$`",
			},
		},
		{
			name: "normal case:",
			input: &spec.PatchTenantRequest{
				Tenant: &v1.Tenant{
					Name: "t-1",
				},
				VirtualClusters: []*spec.TenantVCPatch{
					{
						Name:        "vc.1",
						ClusterName: "cluster-name",
					},
				},
			},
			wantError: false,
		},
		{
			name: "failure case: virtualClusters.Name does not end with a character other than lowercase letter or digit",
			input: &spec.PatchTenantRequest{
				Tenant: &v1.Tenant{
					Name: "tenant-1",
				},
				VirtualClusters: []*spec.TenantVCPatch{
					{
						Name:        "vc1.",
						ClusterName: "cluster-name",
					},
				},
			},
			wantError: true,
			errorMsgs: []string{
				"value does not match regex pattern `^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\.[a-z0-9]([\\-a-z0-9]*[a-z0-9])?)*$`",
			},
		},
		{
			name: "failure case: Both tenant.Name and virtualClusters.Name are invalid",
			input: &spec.PatchTenantRequest{
				Tenant: &v1.Tenant{
					Name: "T-1",
				},
				VirtualClusters: []*spec.TenantVCPatch{
					{
						Name:        "VC-1",
						ClusterName: "cluster-name",
					},
				},
			},
			wantError: true,
			errorMsgs: []string{
				"value does not match regex pattern `^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\.[a-z0-9]([\\-a-z0-9]*[a-z0-9])?)*$`",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validator.Validate(tt.input)

			if tt.wantError {
				assert.Error(t, err, "Expected error but got none")
			}

			if len(tt.errorMsgs) > 0 {
				vErr, ok := err.(*protovalidate.ValidationError)
				require.True(t, ok, "Failed to cast ValidationError")

				actualMessages := make([]string, 0)
				for _, v := range vErr.Violations {
					actualMessages = append(actualMessages, *v.Proto.Message)
				}

				for _, expectedMsg := range tt.errorMsgs {
					assert.Contains(
						t,
						actualMessages,
						expectedMsg,
						"Expected error message '%s' not found, Actual messages: %v",
						expectedMsg,
						actualMessages)
				}

			} else {
				assert.NoError(t, err, "Unexpected error occured")
			}
		})
	}
}
