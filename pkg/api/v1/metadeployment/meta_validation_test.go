// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package metadeployment

import (
	"testing"

	"buf.build/go/protovalidate"
	v1 "github.com/myriplane/pkg/apiobjects/v1"
	spec "github.com/myriplane/pkg/apispec/v1/metadeployment"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPatchMetaDeployment_Validation(t *testing.T) {
	validator, err := protovalidate.New()
	require.NoError(t, err, "failed to create validator")

	tests := []struct {
		name      string
		input     *spec.PatchMDRequest
		wantError bool
		errorMsgs []string
	}{
		{
			name: "normal case with tenantName and tenantId",
			input: &spec.PatchMDRequest{
				TenantName: "test-tenant",
				TenantId:   "test-tenant-id",
				MetaDeployment: &v1.MetaDeployment{
					Name: "123456789012345678901234567890123456789012345678901234567890123",
				},
			},
			wantError: false,
		},
		{
			name: "normal case with tenantName only",
			input: &spec.PatchMDRequest{
				TenantName: "test-tenant",
				MetaDeployment: &v1.MetaDeployment{
					Name: "test-md",
				},
			},
			wantError: false,
		},
		{
			name: "normal case with tenantId only",
			input: &spec.PatchMDRequest{
				TenantId: "test-tenant-id",
				MetaDeployment: &v1.MetaDeployment{
					Name: "test-md",
				},
			},
			wantError: false,
		},
		{
			name: "failure case: tenantName and tenantID is empty",
			input: &spec.PatchMDRequest{
				TenantName: "",
				TenantId:   "",
				MetaDeployment: &v1.MetaDeployment{
					Name: "test-md",
				},
			},
			wantError: true,
			errorMsgs: []string{"tenantName or tenantId must be specified"},
		},
		{
			name: "failure case: metaDeployment is nil",
			input: &spec.PatchMDRequest{
				TenantName:     "test-tenant",
				TenantId:       "test-tenant-id",
				MetaDeployment: nil,
			},
			wantError: true,
			errorMsgs: []string{"metaDeployment Object must be specified"},
		},
		{
			name: "normal case with clusters name and uuid",
			input: &spec.PatchMDRequest{
				TenantName: "test-tenant",
				TenantId:   "test-tenant-id",
				MetaDeployment: &v1.MetaDeployment{
					Name: "test-md",
					Clusters: &v1.ClusterMDSpec{
						DeployOn: "1",
						Clusters: []*v1.ClusterId{
							{
								Name: "test-cluster",
								Uuid: "test-uuid",
							},
						},
					},
				},
			},
			wantError: false,
		},
		{
			name: "normal case with clusters name only",
			input: &spec.PatchMDRequest{
				TenantName: "test-tenant",
				TenantId:   "test-tenant-id",
				MetaDeployment: &v1.MetaDeployment{
					Name: "test-md",
					Clusters: &v1.ClusterMDSpec{
						DeployOn: "1",
						Clusters: []*v1.ClusterId{
							{
								Name: "test-cluster",
							},
						},
					},
				},
			},
			wantError: false,
		},
		{
			name: "normal case with clusters uuid only",
			input: &spec.PatchMDRequest{
				TenantName: "test-tenant",
				TenantId:   "test-tenant-id",
				MetaDeployment: &v1.MetaDeployment{
					Name: "test-md",
					Clusters: &v1.ClusterMDSpec{
						DeployOn: "1",
						Clusters: []*v1.ClusterId{
							{
								Uuid: "test-uuid",
							},
						},
					},
				},
			},
			wantError: false,
		},
		{
			name: "failure case: clusteres name and uuid is empty",
			input: &spec.PatchMDRequest{
				TenantName: "test-tenant",
				TenantId:   "test-tenant-id",
				MetaDeployment: &v1.MetaDeployment{
					Name: "test-md",
					Clusters: &v1.ClusterMDSpec{
						DeployOn: "1",
						Clusters: []*v1.ClusterId{
							{
								Name: "",
								Uuid: "",
							},
						},
					},
				},
			},
			wantError: true,
			errorMsgs: []string{"name or uuid must be specified"},
		},
		{
			name: "normal case with clustersexclude name and uuid",
			input: &spec.PatchMDRequest{
				TenantName: "test-tenant",
				TenantId:   "test-tenant-id",
				MetaDeployment: &v1.MetaDeployment{
					Name: "test-md",
					Clusters: &v1.ClusterMDSpec{
						DeployOn: "1",
						ClustersExclude: []*v1.ClusterId{
							{
								Name: "exclude-cluster",
								Uuid: "exclude-uuid",
							},
						},
					},
				},
			},
			wantError: false,
		},
		{
			name: "normal case with clustersexclude name only",
			input: &spec.PatchMDRequest{
				TenantName: "test-tenant",
				TenantId:   "test-tenant-id",
				MetaDeployment: &v1.MetaDeployment{
					Name: "test-md",
					Clusters: &v1.ClusterMDSpec{
						DeployOn: "1",
						ClustersExclude: []*v1.ClusterId{
							{
								Name: "exclude-cluster",
							},
						},
					},
				},
			},
			wantError: false,
		},
		{
			name: "normal case with clustersexclude uuid only",
			input: &spec.PatchMDRequest{
				TenantName: "test-tenant",
				TenantId:   "test-tenant-id",
				MetaDeployment: &v1.MetaDeployment{
					Name: "test-md",
					Clusters: &v1.ClusterMDSpec{
						DeployOn: "1",
						ClustersExclude: []*v1.ClusterId{
							{
								Uuid: "exclude-uuid",
							},
						},
					},
				},
			},
			wantError: false,
		},
		{
			name: "failure case: clustersexclude name and uuid is empty",
			input: &spec.PatchMDRequest{
				TenantName: "test-tenant",
				TenantId:   "test-tenant-id",
				MetaDeployment: &v1.MetaDeployment{
					Name: "test-md",
					Clusters: &v1.ClusterMDSpec{
						DeployOn: "1",
						ClustersExclude: []*v1.ClusterId{
							{
								Name: "",
								Uuid: "",
							},
						},
					},
				},
			},
			wantError: true,
			errorMsgs: []string{"name or uuid must be specified"},
		},
		{
			name: "normal case with virtualclusters name and uuid",
			input: &spec.PatchMDRequest{
				TenantName: "test-tenant",
				TenantId:   "test-tenant-id",
				MetaDeployment: &v1.MetaDeployment{
					Name: "test-md",
					VirtualClusters: &v1.VCMDSpec{
						PerCluster: "1",
						Vcs: []*v1.ClusterId{
							{
								Name: "test-vc",
								Uuid: "test-vc-uuid",
							},
						},
					},
				},
			},
			wantError: false,
		},
		{
			name: "normal case with virtualclusters name only",
			input: &spec.PatchMDRequest{
				TenantName: "test-tenant",
				TenantId:   "test-tenant-id",
				MetaDeployment: &v1.MetaDeployment{
					Name: "test-md",
					VirtualClusters: &v1.VCMDSpec{
						PerCluster: "1",
						Vcs: []*v1.ClusterId{
							{
								Name: "test-vc",
							},
						},
					},
				},
			},
			wantError: false,
		},
		{
			name: "normal case with virtualclusters uuid only",
			input: &spec.PatchMDRequest{
				TenantName: "test-tenant",
				TenantId:   "test-tenant-id",
				MetaDeployment: &v1.MetaDeployment{
					Name: "test-md",
					VirtualClusters: &v1.VCMDSpec{
						PerCluster: "1",
						Vcs: []*v1.ClusterId{
							{
								Uuid: "test-vc-uuid",
							},
						},
					},
				},
			},
			wantError: false,
		},
		{
			name: "failure case: virtualclusters name and uuid is empty",
			input: &spec.PatchMDRequest{
				TenantName: "test-tenant",
				TenantId:   "test-tenant-id",
				MetaDeployment: &v1.MetaDeployment{
					Name: "test-md",
					VirtualClusters: &v1.VCMDSpec{
						PerCluster: "1",
						Vcs: []*v1.ClusterId{
							{
								Name: "",
								Uuid: "",
							},
						},
					},
				},
			},
			wantError: true,
			errorMsgs: []string{"name or uuid must be specified"},
		},
		{
			name: "normal case with vcsexclude name and uuid",
			input: &spec.PatchMDRequest{
				TenantName: "test-tenant",
				TenantId:   "test-tenant-id",
				MetaDeployment: &v1.MetaDeployment{
					Name: "test-md",
					VirtualClusters: &v1.VCMDSpec{
						PerCluster: "1",
						VcsExclude: []*v1.ClusterId{
							{
								Name: "test-vc",
								Uuid: "test-vc-uuid",
							},
						},
					},
				},
			},
			wantError: false,
		},
		{
			name: "normal case with vscexclude name only",
			input: &spec.PatchMDRequest{
				TenantName: "test-tenant",
				TenantId:   "test-tenant-id",
				MetaDeployment: &v1.MetaDeployment{
					Name: "test-md",
					VirtualClusters: &v1.VCMDSpec{
						PerCluster: "1",
						VcsExclude: []*v1.ClusterId{
							{
								Name: "test-vc",
							},
						},
					},
				},
			},
			wantError: false,
		},
		{
			name: "normal case with vscexclude uuid only",
			input: &spec.PatchMDRequest{
				TenantName: "test-tenant",
				TenantId:   "test-tenant-id",
				MetaDeployment: &v1.MetaDeployment{
					Name: "test-md",
					VirtualClusters: &v1.VCMDSpec{
						PerCluster: "1",
						VcsExclude: []*v1.ClusterId{
							{
								Uuid: "test-vc-uuid",
							},
						},
					},
				},
			},
			wantError: false,
		},
		{
			name: "failure case vscexclude name and uuid is empty",
			input: &spec.PatchMDRequest{
				TenantName: "test-tenant",
				TenantId:   "test-tenant-id",
				MetaDeployment: &v1.MetaDeployment{
					Name: "test-md",
					VirtualClusters: &v1.VCMDSpec{
						PerCluster: "1",
						VcsExclude: []*v1.ClusterId{
							{
								Name: "",
								Uuid: "",
							},
						},
					},
				},
			},
			wantError: true,
			errorMsgs: []string{"name or uuid must be specified"},
		},
		{
			name: "normal case: metadeployment.name is empty",
			input: &spec.PatchMDRequest{
				TenantName: "test-tenant",
				TenantId:   "test-tenant-id",
				MetaDeployment: &v1.MetaDeployment{
					Name: "",
				},
			},
			wantError: false,
		},
		{
			name: "normal case: metadeployment.name is to long",
			input: &spec.PatchMDRequest{
				TenantName: "test-tenant",
				TenantId:   "test-tenant-id",
				MetaDeployment: &v1.MetaDeployment{
					Name: "1234567890123456789012345678901234567890123456789012345678901234",
				},
			},
			wantError: true,
			errorMsgs: []string{"value length must be at most 63 characters"},
		},
		{
			name: "normal case: metadeployment.name ontains uppercase letters",
			input: &spec.PatchMDRequest{
				TenantName: "test-tenant",
				TenantId:   "test-tenant-id",
				MetaDeployment: &v1.MetaDeployment{
					Name: "MetaDeploymentNameWithUppercase",
				},
			},
			wantError: true,
			errorMsgs: []string{"value does not match regex pattern `^([a-z0-9]([-a-z0-9]*[a-z0-9])?)?$`"},
		},
		{
			name: "normal case: metadeployment.name contains a symbol other than a hyphen (-)",
			input: &spec.PatchMDRequest{
				TenantName: "test-tenant",
				TenantId:   "test-tenant-id",
				MetaDeployment: &v1.MetaDeployment{
					Name: "MetaDeployment.Name",
				},
			},
			wantError: true,
			errorMsgs: []string{"value does not match regex pattern `^([a-z0-9]([-a-z0-9]*[a-z0-9])?)?$`"},
		},
		{
			name: "normal case: metadeployment.name begins with a character other than a lowercase letter or a number",
			input: &spec.PatchMDRequest{
				TenantName: "test-tenant",
				TenantId:   "test-tenant-id",
				MetaDeployment: &v1.MetaDeployment{
					Name: "-1",
				},
			},
			wantError: true,
			errorMsgs: []string{"value does not match regex pattern `^([a-z0-9]([-a-z0-9]*[a-z0-9])?)?$`"},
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
