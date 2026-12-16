// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package tenant

import (
	"testing"

	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	tenantSpec "github.com/myriplane/pkg/apispec/v1/tenant"
	hookctl "github.com/myriplane/pkg/controller/hooks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// setupAddons resets the hooks singleton and populates addon metadata directly
// (bypassing storage, which is not initialised in this test binary).
// Returns nothing; cleanup is registered via t.Cleanup.
func setupAddons(t *testing.T, addons map[string]string) {
	t.Helper()
	hookctl.ResetMgrForTesting()
	t.Cleanup(hookctl.ResetMgrForTesting)

	md := make(map[string]*hookctl.AddonMeta, len(addons))
	for addonName, label := range addons {
		md[addonName] = &hookctl.AddonMeta{ClusterLabelRequired: label}
	}
	hookctl.SetAddonMetadataForTesting(md)
}

func TestValidateAddonNames(t *testing.T) {
	testCases := []struct {
		name        string
		addons      map[string]string // addonName → clusterLabel (empty = no label)
		vcAddons    []string
		expectedErr bool
		errContains string
	}{
		{
			name:        "all requested addons exist passes",
			addons:      map[string]string{"tsn": "", "gpu": ""},
			vcAddons:    []string{"tsn", "gpu"},
			expectedErr: false,
		},
		{
			name:        "unknown addon fails with error message",
			addons:      map[string]string{"tsn": ""},
			vcAddons:    []string{"tsn", "unknown"},
			expectedErr: true,
			errContains: "unknown addon 'unknown'",
		},
		{
			name:        "empty addon list passes",
			addons:      map[string]string{"tsn": ""},
			vcAddons:    []string{},
			expectedErr: false,
		},
		{
			name:        "nil addon list passes",
			addons:      map[string]string{"tsn": ""},
			vcAddons:    nil,
			expectedErr: false,
		},
		{
			name:        "addon with empty name fails",
			addons:      map[string]string{"tsn": ""},
			vcAddons:    []string{""},
			expectedErr: true,
			errContains: "unknown addon ''",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			setupAddons(t, tc.addons)

			pwf := &TenantPatchWorkflow{
				OrigReq: &tenantSpec.PatchTenantRequest{
					VirtualClusters: []*tenantSpec.TenantVCPatch{
						{
							Name:        "test-vc",
							ClusterName: "test-cluster",
							VcAddons:    tc.vcAddons,
						},
					},
				},
			}

			err := pwf.validateAddonNames()
			if tc.expectedErr {
				require.Error(t, err)
				if tc.errContains != "" {
					assert.Contains(t, err.Error(), tc.errContains)
				}
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestValidateAddonClusterLabelsForVC(t *testing.T) {
	testCases := []struct {
		name          string
		addons        map[string]string // addonName → clusterLabel (empty = no label)
		vcAddons      []string
		clusterLabels map[string]string
		expectedErr   bool
		errContains   string
	}{
		{
			name:          "addon with matching label passes",
			addons:        map[string]string{"tsn": "myriplane/capability-tsn"},
			vcAddons:      []string{"tsn"},
			clusterLabels: map[string]string{"myriplane/capability-tsn": "true"},
			expectedErr:   false,
		},
		{
			name:          "addon with missing label fails",
			addons:        map[string]string{"tsn": "myriplane/capability-tsn"},
			vcAddons:      []string{"tsn"},
			clusterLabels: map[string]string{},
			expectedErr:   true,
			errContains:   "addon 'tsn' requires cluster label 'myriplane/capability-tsn=true' on cluster 'test-cluster'",
		},
		{
			name:          "addon with wrong label value fails",
			addons:        map[string]string{"tsn": "myriplane/capability-tsn"},
			vcAddons:      []string{"tsn"},
			clusterLabels: map[string]string{"myriplane/capability-tsn": "false"},
			expectedErr:   true,
			errContains:   "addon 'tsn' requires cluster label 'myriplane/capability-tsn=true' on cluster 'test-cluster'",
		},
		{
			name:          "addon with empty label value fails",
			addons:        map[string]string{"tsn": "myriplane/capability-tsn"},
			vcAddons:      []string{"tsn"},
			clusterLabels: map[string]string{"myriplane/capability-tsn": ""},
			expectedErr:   true,
			errContains:   "addon 'tsn' requires cluster label 'myriplane/capability-tsn=true' on cluster 'test-cluster'",
		},
		{
			name:          "addon with no label requirement passes without check",
			addons:        map[string]string{"simple": ""},
			vcAddons:      []string{"simple"},
			clusterLabels: map[string]string{},
			expectedErr:   false,
		},
		{
			name: "multiple addons all with matching labels pass",
			addons: map[string]string{
				"tsn": "myriplane/capability-tsn",
				"gpu": "myriplane/capability-gpu",
				"obs": "myriplane/capability-obs",
			},
			vcAddons: []string{"tsn", "gpu", "obs"},
			clusterLabels: map[string]string{
				"myriplane/capability-tsn": "true",
				"myriplane/capability-gpu": "true",
				"myriplane/capability-obs": "true",
			},
			expectedErr: false,
		},
		{
			name: "multiple addons one missing label fails on that addon",
			addons: map[string]string{
				"tsn": "myriplane/capability-tsn",
				"gpu": "myriplane/capability-gpu",
			},
			vcAddons: []string{"tsn", "gpu"},
			clusterLabels: map[string]string{
				"myriplane/capability-tsn": "true",
			},
			expectedErr: true,
			errContains: "addon 'gpu' requires cluster label 'myriplane/capability-gpu=true' on cluster 'test-cluster'",
		},
		{
			name:          "requested addon not in metadata (no label check) passes",
			addons:        map[string]string{"tsn": "myriplane/capability-tsn"},
			vcAddons:      []string{"unknown"},
			clusterLabels: map[string]string{},
			expectedErr:   false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			setupAddons(t, tc.addons)

			pwf := &TenantPatchWorkflow{
				OrigReq: &tenantSpec.PatchTenantRequest{
					VirtualClusters: []*tenantSpec.TenantVCPatch{
						{
							Name:        "test-vc",
							ClusterName: "test-cluster",
							VcAddons:    tc.vcAddons,
						},
					},
				},
			}

			vcPatch := pwf.OrigReq.VirtualClusters[0]
			cluster := &apiobjects.Cluster{
				Name:   "test-cluster",
				Labels: tc.clusterLabels,
			}

			err := pwf.validateAddonClusterLabelsForVC(vcPatch, cluster)
			if tc.expectedErr {
				require.Error(t, err)
				if tc.errContains != "" {
					assert.Contains(t, err.Error(), tc.errContains)
				}
			} else {
				require.NoError(t, err)
			}
		})
	}
}
