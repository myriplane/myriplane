// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package v1

import (
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/myriplane/pkg/store/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockStorageForFilterTests struct {
	common.Storage
	tenantsByUUID              map[string]*Tenant
	metaDeploymentsByKey       map[string]interface{}
	shouldReturnErrorOnGetObjs bool
}

func (mockStorage *mockStorageForFilterTests) Join(parts ...string) string {
	result := ""
	for index, part := range parts {
		if index > 0 {
			result += "/"
		}
		result += part
	}
	return result
}

func (mockStorage *mockStorageForFilterTests) GetObject(key string, opts ...func(*common.StoreOpts)) (interface{}, error) {
	for tenantUUID, tenantObject := range mockStorage.tenantsByUUID {
		if key == "tenants/"+tenantUUID {
			return tenantObject, nil
		}
	}
	return nil, fmt.Errorf("tenant not found for key: %s", key)
}

func (mockStorage *mockStorageForFilterTests) GetObjects(prefix string, opts ...func(*common.StoreOpts)) (map[string]interface{}, error) {
	if mockStorage.shouldReturnErrorOnGetObjs {
		return nil, fmt.Errorf("simulated storage error")
	}
	return mockStorage.metaDeploymentsByKey, nil
}

func setupMockStorageWithTenants(tenantsByUUID map[string]*Tenant) func() {
	previousConfig := uconfig
	uconfig = &Config{
		Storage:             &mockStorageForFilterTests{tenantsByUUID: tenantsByUUID},
		TenantsIndexBaseKey: "tenants",
	}
	teardownFunction := func() {
		uconfig = previousConfig
	}
	return teardownFunction
}

func setupMockStorageForListMD(
	tenantsByUUID map[string]*Tenant,
	metaDeploymentsByKey map[string]interface{},
	shouldReturnError bool,
) func() {
	previousConfig := uconfig
	uconfig = &Config{
		Storage: &mockStorageForFilterTests{
			tenantsByUUID:              tenantsByUUID,
			metaDeploymentsByKey:       metaDeploymentsByKey,
			shouldReturnErrorOnGetObjs: shouldReturnError,
		},
		TenantsIndexBaseKey:    "tenants",
		MetaDeploymentsBaseKey: "metadeployments",
	}
	teardownFunction := func() {
		uconfig = previousConfig
	}
	return teardownFunction
}

func TestMatchByDeploymentName(t *testing.T) {
	testCases := []struct {
		testDescription    string
		allowedNames       []string
		metaDeploymentName string
		expectedMatch      bool
	}{
		{
			testDescription:    "exact name match returns true",
			allowedNames:       []string{"nginx"},
			metaDeploymentName: "nginx",
			expectedMatch:      true,
		},
		{
			testDescription:    "match one of multiple allowed names returns true",
			allowedNames:       []string{"nginx", "redis", "postgres"},
			metaDeploymentName: "redis",
			expectedMatch:      true,
		},
		{
			testDescription:    "name not in allowed list returns false",
			allowedNames:       []string{"nginx", "redis"},
			metaDeploymentName: "postgres",
			expectedMatch:      false,
		},
		{
			testDescription:    "empty deployment name returns false",
			allowedNames:       []string{"nginx"},
			metaDeploymentName: "",
			expectedMatch:      false,
		},
		{
			testDescription:    "case sensitive mismatch returns false",
			allowedNames:       []string{"Nginx"},
			metaDeploymentName: "nginx",
			expectedMatch:      false,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.testDescription, func(t *testing.T) {
			filterPredicate := matchByDeploymentName(testCase.allowedNames)
			testMetaDeployment := &MetaDeployment{Name: testCase.metaDeploymentName}
			actualMatch := filterPredicate(testMetaDeployment)
			assert.Equal(t, testCase.expectedMatch, actualMatch)
		})
	}
}

func TestMatchByDeploymentId(t *testing.T) {
	testCases := []struct {
		testDescription      string
		allowedDeploymentIds []string
		metaDeploymentUUID   string
		expectedMatch        bool
	}{
		{
			testDescription:      "exact UUID match returns true",
			allowedDeploymentIds: []string{"uuid-aaa-111"},
			metaDeploymentUUID:   "uuid-aaa-111",
			expectedMatch:        true,
		},
		{
			testDescription:      "match one of multiple allowed IDs returns true",
			allowedDeploymentIds: []string{"uuid-aaa-111", "uuid-bbb-222"},
			metaDeploymentUUID:   "uuid-bbb-222",
			expectedMatch:        true,
		},
		{
			testDescription:      "UUID not in allowed list returns false",
			allowedDeploymentIds: []string{"uuid-aaa-111"},
			metaDeploymentUUID:   "uuid-ccc-333",
			expectedMatch:        false,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.testDescription, func(t *testing.T) {
			filterPredicate := matchByDeploymentId(testCase.allowedDeploymentIds)
			testMetaDeployment := &MetaDeployment{Uuid: testCase.metaDeploymentUUID}
			actualMatch := filterPredicate(testMetaDeployment)
			assert.Equal(t, testCase.expectedMatch, actualMatch)
		})
	}
}

func TestMatchByTenantUUID(t *testing.T) {
	testCases := []struct {
		testDescription    string
		allowedTenantUUIDs []string
		mdTenantUUID       string
		expectedMatch      bool
	}{
		{
			testDescription:    "exact tenant UUID match returns true",
			allowedTenantUUIDs: []string{"tenant-uuid-111"},
			mdTenantUUID:       "tenant-uuid-111",
			expectedMatch:      true,
		},
		{
			testDescription:    "match one of multiple allowed tenant UUIDs returns true",
			allowedTenantUUIDs: []string{"tenant-uuid-111", "tenant-uuid-222", "tenant-uuid-333"},
			mdTenantUUID:       "tenant-uuid-333",
			expectedMatch:      true,
		},
		{
			testDescription:    "tenant UUID not in allowed list returns false",
			allowedTenantUUIDs: []string{"tenant-uuid-111"},
			mdTenantUUID:       "tenant-uuid-999",
			expectedMatch:      false,
		},
		{
			testDescription:    "empty tenant UUID returns false",
			allowedTenantUUIDs: []string{"tenant-uuid-111"},
			mdTenantUUID:       "",
			expectedMatch:      false,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.testDescription, func(t *testing.T) {
			filterPredicate := matchByTenantUUID(testCase.allowedTenantUUIDs)
			testMetaDeployment := &MetaDeployment{TenantUuid: testCase.mdTenantUUID}
			actualMatch := filterPredicate(testMetaDeployment)
			assert.Equal(t, testCase.expectedMatch, actualMatch)
		})
	}
}

func TestMatchByTenantName(t *testing.T) {
	mockTenantsByUUID := map[string]*Tenant{
		"tenant-uuid-t1": {Uuid: "tenant-uuid-t1", Name: "production"},
		"tenant-uuid-t2": {Uuid: "tenant-uuid-t2", Name: "staging"},
		"tenant-uuid-t3": {Uuid: "tenant-uuid-t3", Name: "development"},
	}
	teardownMockStorage := setupMockStorageWithTenants(mockTenantsByUUID)
	defer teardownMockStorage()

	testCases := []struct {
		testDescription    string
		allowedTenantNames []string
		mdTenantUUID       string
		expectedMatch      bool
	}{
		{
			testDescription:    "tenant name matches via UUID lookup returns true",
			allowedTenantNames: []string{"production"},
			mdTenantUUID:       "tenant-uuid-t1",
			expectedMatch:      true,
		},
		{
			testDescription:    "match one of multiple allowed tenant names returns true",
			allowedTenantNames: []string{"production", "staging"},
			mdTenantUUID:       "tenant-uuid-t2",
			expectedMatch:      true,
		},
		{
			testDescription:    "tenant name not in allowed list returns false",
			allowedTenantNames: []string{"production"},
			mdTenantUUID:       "tenant-uuid-t2",
			expectedMatch:      false,
		},
		{
			testDescription:    "nonexistent tenant UUID returns false",
			allowedTenantNames: []string{"production"},
			mdTenantUUID:       "nonexistent-uuid",
			expectedMatch:      false,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.testDescription, func(t *testing.T) {
			filterPredicate := matchByTenantName(testCase.allowedTenantNames)
			testMetaDeployment := &MetaDeployment{TenantUuid: testCase.mdTenantUUID}
			actualMatch := filterPredicate(testMetaDeployment)
			assert.Equal(t, testCase.expectedMatch, actualMatch)
		})
	}
}

func TestMatchByClusterName(t *testing.T) {
	testCases := []struct {
		testDescription     string
		allowedClusterNames []string
		testMetaDeployment  *MetaDeployment
		expectedMatch       bool
	}{
		{
			testDescription:     "deployOn set to specific cluster name that matches filter returns true",
			allowedClusterNames: []string{"odin"},
			testMetaDeployment: &MetaDeployment{
				Clusters: &ClusterMDSpec{DeployOn: "odin"},
			},
			expectedMatch: true,
		},
		{
			testDescription:     "deployOn set to specific cluster name that does not match filter returns false",
			allowedClusterNames: []string{"thor"},
			testMetaDeployment: &MetaDeployment{
				Clusters: &ClusterMDSpec{DeployOn: "odin"},
			},
			expectedMatch: false,
		},
		{
			testDescription:     "deployOn set to all is skipped and falls through to clusters list",
			allowedClusterNames: []string{"thor"},
			testMetaDeployment: &MetaDeployment{
				Clusters: &ClusterMDSpec{
					DeployOn: CLUSTER_DEPLOY_ON_ALL,
					Clusters: []*ClusterId{{Name: "odin"}},
				},
			},
			expectedMatch: false,
		},
		{
			testDescription:     "deployOn all with matching cluster in clusters list returns true",
			allowedClusterNames: []string{"odin"},
			testMetaDeployment: &MetaDeployment{
				Clusters: &ClusterMDSpec{
					DeployOn: CLUSTER_DEPLOY_ON_ALL,
					Clusters: []*ClusterId{{Name: "odin"}},
				},
			},
			expectedMatch: true,
		},
		{
			testDescription:     "level 1 clusters list match returns true",
			allowedClusterNames: []string{"tokyo"},
			testMetaDeployment: &MetaDeployment{
				Clusters: &ClusterMDSpec{
					Clusters: []*ClusterId{
						{Name: "odin"},
						{Name: "tokyo"},
					},
				},
			},
			expectedMatch: true,
		},
		{
			testDescription:     "level 1 clusters list no match falls through to level 2",
			allowedClusterNames: []string{"saitama"},
			testMetaDeployment: &MetaDeployment{
				Clusters: &ClusterMDSpec{
					Clusters: []*ClusterId{{Name: "odin"}},
				},
			},
			expectedMatch: false,
		},
		{
			testDescription:     "level 2 deployment cluster target matches returns true",
			allowedClusterNames: []string{"tokyo"},
			testMetaDeployment: &MetaDeployment{
				Deployments: map[string]*K8SDeployment{
					"frontend": {
						Clusters: []*ClusterId{{Name: "tokyo"}},
					},
				},
			},
			expectedMatch: true,
		},
		{
			testDescription:     "level 2 deployment vc cluster name matches returns true",
			allowedClusterNames: []string{"thor"},
			testMetaDeployment: &MetaDeployment{
				Deployments: map[string]*K8SDeployment{
					"backend": {
						VirtualClusters: []*VCId{
							{Name: "t1-vc-1", ClusterName: "thor"},
						},
					},
				},
			},
			expectedMatch: true,
		},
		{
			testDescription:     "level 2 deployment vc cluster name does not match returns false",
			allowedClusterNames: []string{"saitama"},
			testMetaDeployment: &MetaDeployment{
				Deployments: map[string]*K8SDeployment{
					"backend": {
						VirtualClusters: []*VCId{
							{Name: "t1-vc-1", ClusterName: "thor"},
						},
					},
				},
			},
			expectedMatch: false,
		},
		{
			testDescription:     "nil clusters and no deployments returns false",
			allowedClusterNames: []string{"odin"},
			testMetaDeployment:  &MetaDeployment{},
			expectedMatch:       false,
		},
		{
			testDescription:     "multiple filter values match any returns true",
			allowedClusterNames: []string{"odin", "tokyo", "saitama"},
			testMetaDeployment: &MetaDeployment{
				Clusters: &ClusterMDSpec{
					Clusters: []*ClusterId{{Name: "tokyo"}},
				},
			},
			expectedMatch: true,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.testDescription, func(t *testing.T) {
			filterPredicate := matchByClusterName(testCase.allowedClusterNames)
			actualMatch := filterPredicate(testCase.testMetaDeployment)
			assert.Equal(t, testCase.expectedMatch, actualMatch)
		})
	}
}

func TestMatchByVCName(t *testing.T) {
	testCases := []struct {
		testDescription    string
		allowedVCNames     []string
		testMetaDeployment *MetaDeployment
		expectedMatch      bool
	}{
		{
			testDescription: "level 1 vc spec name matches returns true",
			allowedVCNames:  []string{"t1-vc-1"},
			testMetaDeployment: &MetaDeployment{
				VirtualClusters: &VCMDSpec{
					Vcs: []*ClusterId{{Name: "t1-vc-1"}},
				},
			},
			expectedMatch: true,
		},
		{
			testDescription: "level 1 vc spec name does not match returns false",
			allowedVCNames:  []string{"t2-vc-1"},
			testMetaDeployment: &MetaDeployment{
				VirtualClusters: &VCMDSpec{
					Vcs: []*ClusterId{{Name: "t1-vc-1"}},
				},
			},
			expectedMatch: false,
		},
		{
			testDescription: "level 2 deployment vc name matches returns true",
			allowedVCNames:  []string{"t3-vc-1"},
			testMetaDeployment: &MetaDeployment{
				Deployments: map[string]*K8SDeployment{
					"frontend": {
						VirtualClusters: []*VCId{
							{Name: "t3-vc-1", ClusterName: "thor"},
						},
					},
				},
			},
			expectedMatch: true,
		},
		{
			testDescription: "level 2 deployment vc name does not match returns false",
			allowedVCNames:  []string{"t3-vc-1"},
			testMetaDeployment: &MetaDeployment{
				Deployments: map[string]*K8SDeployment{
					"frontend": {
						VirtualClusters: []*VCId{
							{Name: "t1-vc-1", ClusterName: "odin"},
						},
					},
				},
			},
			expectedMatch: false,
		},
		{
			testDescription: "match from multiple deployments returns true",
			allowedVCNames:  []string{"t2-vc-2"},
			testMetaDeployment: &MetaDeployment{
				Deployments: map[string]*K8SDeployment{
					"frontend": {
						VirtualClusters: []*VCId{
							{Name: "t1-vc-1", ClusterName: "odin"},
						},
					},
					"backend": {
						VirtualClusters: []*VCId{
							{Name: "t2-vc-2", ClusterName: "tokyo"},
						},
					},
				},
			},
			expectedMatch: true,
		},
		{
			testDescription:    "nil virtual clusters and no deployments returns false",
			allowedVCNames:     []string{"t1-vc-1"},
			testMetaDeployment: &MetaDeployment{},
			expectedMatch:      false,
		},
		{
			testDescription: "multiple filter values match any returns true",
			allowedVCNames:  []string{"t1-vc-1", "t2-vc-1", "t3-vc-1"},
			testMetaDeployment: &MetaDeployment{
				VirtualClusters: &VCMDSpec{
					Vcs: []*ClusterId{{Name: "t3-vc-1"}},
				},
			},
			expectedMatch: true,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.testDescription, func(t *testing.T) {
			filterPredicate := matchByVCName(testCase.allowedVCNames)
			actualMatch := filterPredicate(testCase.testMetaDeployment)
			assert.Equal(t, testCase.expectedMatch, actualMatch)
		})
	}
}

func TestMetaDeploymentMatchesAllPredicates(t *testing.T) {
	testMetaDeployment := &MetaDeployment{
		Name:       "nginx",
		Uuid:       "md-uuid-123",
		TenantUuid: "tenant-uuid-t1",
		Clusters: &ClusterMDSpec{
			Clusters: []*ClusterId{{Name: "odin"}},
		},
	}

	testCases := []struct {
		testDescription string
		predicateList   []MetaDeploymentPredicate
		expectedMatch   bool
	}{
		{
			testDescription: "empty predicate list includes everything returns true",
			predicateList:   []MetaDeploymentPredicate{},
			expectedMatch:   true,
		},
		{
			testDescription: "nil predicate list includes everything returns true",
			predicateList:   nil,
			expectedMatch:   true,
		},
		{
			testDescription: "single passing predicate returns true",
			predicateList: []MetaDeploymentPredicate{
				matchByDeploymentName([]string{"nginx"}),
			},
			expectedMatch: true,
		},
		{
			testDescription: "single failing predicate returns false",
			predicateList: []MetaDeploymentPredicate{
				matchByDeploymentName([]string{"redis"}),
			},
			expectedMatch: false,
		},
		{
			testDescription: "all predicates pass returns true (AND logic)",
			predicateList: []MetaDeploymentPredicate{
				matchByDeploymentName([]string{"nginx"}),
				matchByTenantUUID([]string{"tenant-uuid-t1"}),
				matchByClusterName([]string{"odin"}),
			},
			expectedMatch: true,
		},
		{
			testDescription: "one predicate fails while others pass returns false (AND logic)",
			predicateList: []MetaDeploymentPredicate{
				matchByDeploymentName([]string{"nginx"}),
				matchByTenantUUID([]string{"tenant-uuid-t1"}),
				matchByClusterName([]string{"tokyo"}),
			},
			expectedMatch: false,
		},
		{
			testDescription: "first predicate fails short circuits returns false",
			predicateList: []MetaDeploymentPredicate{
				matchByDeploymentName([]string{"redis"}),
				matchByTenantUUID([]string{"tenant-uuid-t1"}),
			},
			expectedMatch: false,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.testDescription, func(t *testing.T) {
			actualMatch := metaDeploymentMatchesAllPredicates(testMetaDeployment, testCase.predicateList)
			assert.Equal(t, testCase.expectedMatch, actualMatch)
		})
	}
}

func TestBuildMetaDeploymentPredicates(t *testing.T) {
	testCases := []struct {
		testDescription        string
		inputFilter            *MetaDeploymentFilter
		expectedPredicateCount int
	}{
		{
			testDescription:        "empty filter produces zero predicates",
			inputFilter:            &MetaDeploymentFilter{},
			expectedPredicateCount: 0,
		},
		{
			testDescription: "single filter field produces one predicate",
			inputFilter: &MetaDeploymentFilter{
				ByDeploymentName: []string{"nginx"},
			},
			expectedPredicateCount: 1,
		},
		{
			testDescription: "two filter fields produce two predicates",
			inputFilter: &MetaDeploymentFilter{
				ByDeploymentName: []string{"nginx"},
				ByTenantUUID:     []string{"tenant-uuid-111"},
			},
			expectedPredicateCount: 2,
		},
		{
			testDescription: "all six filter fields produce six predicates",
			inputFilter: &MetaDeploymentFilter{
				ByDeploymentName: []string{"nginx"},
				ByDeploymentId:   []string{"uuid-123"},
				ByTenantName:     []string{"production"},
				ByTenantUUID:     []string{"tenant-uuid-111"},
				ByClusterName:    []string{"odin"},
				ByVCName:         []string{"t1-vc-1"},
			},
			expectedPredicateCount: 6,
		},
		{
			testDescription: "empty string slices do not produce predicates",
			inputFilter: &MetaDeploymentFilter{
				ByDeploymentName: []string{},
				ByClusterName:    []string{"odin"},
			},
			expectedPredicateCount: 1,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.testDescription, func(t *testing.T) {
			resultPredicates := buildMetaDeploymentPredicates(testCase.inputFilter)
			require.Len(t, resultPredicates, testCase.expectedPredicateCount)
		})
	}
}

func TestCombinedFiltersIntegration(t *testing.T) {
	allMetaDeployments := []*MetaDeployment{
		{
			Name:       "nginx-app",
			Uuid:       "md-uuid-1",
			TenantUuid: "tenant-uuid-t1",
			Clusters:   &ClusterMDSpec{Clusters: []*ClusterId{{Name: "odin"}}},
			Deployments: map[string]*K8SDeployment{
				"frontend": {VirtualClusters: []*VCId{{Name: "t1-vc-1", ClusterName: "odin"}}},
			},
		},
		{
			Name:       "redis-cache",
			Uuid:       "md-uuid-2",
			TenantUuid: "tenant-uuid-t1",
			Clusters:   &ClusterMDSpec{Clusters: []*ClusterId{{Name: "odin"}}},
			Deployments: map[string]*K8SDeployment{
				"cache": {VirtualClusters: []*VCId{{Name: "t1-vc-1", ClusterName: "odin"}}},
			},
		},
		{
			Name:       "monitoring",
			Uuid:       "md-uuid-3",
			TenantUuid: "tenant-uuid-t2",
			Clusters:   &ClusterMDSpec{Clusters: []*ClusterId{{Name: "thor"}}},
			Deployments: map[string]*K8SDeployment{
				"grafana": {VirtualClusters: []*VCId{{Name: "t2-vc-1", ClusterName: "thor"}}},
			},
		},
	}

	testCases := []struct {
		testDescription         string
		inputFilter             *MetaDeploymentFilter
		expectedMatchingMDNames []string
	}{
		{
			testDescription: "filter by deployment name returns only matching MDs",
			inputFilter: &MetaDeploymentFilter{
				ByDeploymentName: []string{"nginx-app"},
			},
			expectedMatchingMDNames: []string{"nginx-app"},
		},
		{
			testDescription: "filter by multiple deployment names returns all matching MDs (OR within)",
			inputFilter: &MetaDeploymentFilter{
				ByDeploymentName: []string{"nginx-app", "monitoring"},
			},
			expectedMatchingMDNames: []string{"nginx-app", "monitoring"},
		},
		{
			testDescription: "filter by tenant UUID and cluster name returns intersection (AND across)",
			inputFilter: &MetaDeploymentFilter{
				ByTenantUUID:  []string{"tenant-uuid-t1"},
				ByClusterName: []string{"odin"},
			},
			expectedMatchingMDNames: []string{"nginx-app", "redis-cache"},
		},
		{
			testDescription: "filter by tenant UUID t1 and cluster thor returns nothing (AND across)",
			inputFilter: &MetaDeploymentFilter{
				ByTenantUUID:  []string{"tenant-uuid-t1"},
				ByClusterName: []string{"thor"},
			},
			expectedMatchingMDNames: []string{},
		},
		{
			testDescription: "filter by vc name returns matching MDs",
			inputFilter: &MetaDeploymentFilter{
				ByVCName: []string{"t2-vc-1"},
			},
			expectedMatchingMDNames: []string{"monitoring"},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.testDescription, func(t *testing.T) {
			activePredicates := buildMetaDeploymentPredicates(testCase.inputFilter)
			var matchingMDNames []string
			for _, metaDeployment := range allMetaDeployments {
				if metaDeploymentMatchesAllPredicates(metaDeployment, activePredicates) {
					matchingMDNames = append(matchingMDNames, metaDeployment.Name)
				}
			}
			if len(testCase.expectedMatchingMDNames) == 0 {
				assert.Empty(t, matchingMDNames)
			} else {
				assert.ElementsMatch(t, testCase.expectedMatchingMDNames, matchingMDNames)
			}
		})
	}
}

func TestListMetaDeployments(t *testing.T) {
	// Shared test data: 3 MetaDeployments across 2 tenants and 2 clusters
	testTenantsByUUID := map[string]*Tenant{
		"tenant-uuid-t1": {Uuid: "tenant-uuid-t1", Name: "production"},
		"tenant-uuid-t2": {Uuid: "tenant-uuid-t2", Name: "staging"},
	}

	nginxMetaDeployment := &MetaDeployment{
		Name:       "nginx-app",
		Uuid:       "md-uuid-1",
		TenantUuid: "tenant-uuid-t1",
		Clusters:   &ClusterMDSpec{Clusters: []*ClusterId{{Name: "odin"}}},
		Deployments: map[string]*K8SDeployment{
			"frontend": {VirtualClusters: []*VCId{{Name: "t1-vc-1", ClusterName: "odin"}}},
		},
	}

	redisMetaDeployment := &MetaDeployment{
		Name:       "redis-cache",
		Uuid:       "md-uuid-2",
		TenantUuid: "tenant-uuid-t1",
		Clusters:   &ClusterMDSpec{Clusters: []*ClusterId{{Name: "odin"}}},
		Deployments: map[string]*K8SDeployment{
			"cache": {VirtualClusters: []*VCId{{Name: "t1-vc-1", ClusterName: "odin"}}},
		},
	}

	monitoringMetaDeployment := &MetaDeployment{
		Name:       "monitoring",
		Uuid:       "md-uuid-3",
		TenantUuid: "tenant-uuid-t2",
		Clusters:   &ClusterMDSpec{Clusters: []*ClusterId{{Name: "thor"}}},
		Deployments: map[string]*K8SDeployment{
			"grafana": {VirtualClusters: []*VCId{{Name: "t2-vc-1", ClusterName: "thor"}}},
		},
	}

	standardMDsInStorage := map[string]interface{}{
		"md-uuid-1": nginxMetaDeployment,
		"md-uuid-2": redisMetaDeployment,
		"md-uuid-3": monitoringMetaDeployment,
	}

	testCases := []struct {
		testDescription        string
		tenantsByUUID          map[string]*Tenant
		metaDeploymentsInDB    map[string]interface{}
		shouldStorageReturnErr bool
		inputFilter            *MetaDeploymentFilter
		expectedMatchingNames  []string
		expectError            bool
	}{
		{
			testDescription:       "nil filter returns all meta deployments",
			tenantsByUUID:         testTenantsByUUID,
			metaDeploymentsInDB:   standardMDsInStorage,
			inputFilter:           nil,
			expectedMatchingNames: []string{"nginx-app", "redis-cache", "monitoring"},
		},
		{
			testDescription:       "empty filter returns all meta deployments",
			tenantsByUUID:         testTenantsByUUID,
			metaDeploymentsInDB:   standardMDsInStorage,
			inputFilter:           &MetaDeploymentFilter{},
			expectedMatchingNames: []string{"nginx-app", "redis-cache", "monitoring"},
		},
		{
			testDescription:     "filter by deployment name returns matching MDs only",
			tenantsByUUID:       testTenantsByUUID,
			metaDeploymentsInDB: standardMDsInStorage,
			inputFilter: &MetaDeploymentFilter{
				ByDeploymentName: []string{"nginx-app"},
			},
			expectedMatchingNames: []string{"nginx-app"},
		},
		{
			testDescription:     "filter by cluster name returns MDs on that cluster",
			tenantsByUUID:       testTenantsByUUID,
			metaDeploymentsInDB: standardMDsInStorage,
			inputFilter: &MetaDeploymentFilter{
				ByClusterName: []string{"odin"},
			},
			expectedMatchingNames: []string{"nginx-app", "redis-cache"},
		},
		{
			testDescription:     "filter by tenant UUID returns MDs for that tenant",
			tenantsByUUID:       testTenantsByUUID,
			metaDeploymentsInDB: standardMDsInStorage,
			inputFilter: &MetaDeploymentFilter{
				ByTenantUUID: []string{"tenant-uuid-t1"},
			},
			expectedMatchingNames: []string{"nginx-app", "redis-cache"},
		},
		{
			testDescription:     "filter by tenant name looks up UUID via mock storage",
			tenantsByUUID:       testTenantsByUUID,
			metaDeploymentsInDB: standardMDsInStorage,
			inputFilter: &MetaDeploymentFilter{
				ByTenantName: []string{"staging"},
			},
			expectedMatchingNames: []string{"monitoring"},
		},
		{
			testDescription:     "combined filters apply AND logic across predicates",
			tenantsByUUID:       testTenantsByUUID,
			metaDeploymentsInDB: standardMDsInStorage,
			inputFilter: &MetaDeploymentFilter{
				ByTenantUUID:  []string{"tenant-uuid-t1"},
				ByClusterName: []string{"thor"},
			},
			expectedMatchingNames: []string{},
		},
		{
			testDescription:     "no matching filter returns empty result without error",
			tenantsByUUID:       testTenantsByUUID,
			metaDeploymentsInDB: standardMDsInStorage,
			inputFilter: &MetaDeploymentFilter{
				ByDeploymentName: []string{"nonexistent-md"},
			},
			expectedMatchingNames: []string{},
		},
		{
			testDescription:        "storage error propagates as error return",
			tenantsByUUID:          testTenantsByUUID,
			metaDeploymentsInDB:    standardMDsInStorage,
			shouldStorageReturnErr: true,
			inputFilter:            nil,
			expectError:            true,
		},
		{
			testDescription: "non-MetaDeployment object in storage is skipped gracefully",
			tenantsByUUID:   testTenantsByUUID,
			metaDeploymentsInDB: map[string]interface{}{
				"md-uuid-1":     nginxMetaDeployment,
				"corrupted-key": "this-is-not-a-MetaDeployment",
			},
			inputFilter:           nil,
			expectedMatchingNames: []string{"nginx-app"},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.testDescription, func(t *testing.T) {
			teardownMockStorage := setupMockStorageForListMD(
				testCase.tenantsByUUID,
				testCase.metaDeploymentsInDB,
				testCase.shouldStorageReturnErr,
			)
			defer teardownMockStorage()

			resultMDs, err := ListMetaDeployments(testCase.inputFilter)

			if testCase.expectError {
				require.Error(t, err)
				return
			}

			require.NoError(t, err)

			var resultMDNames []string
			for _, resultMD := range resultMDs {
				resultMDNames = append(resultMDNames, resultMD.Name)
			}

			if len(testCase.expectedMatchingNames) == 0 {
				assert.Empty(t, resultMDNames)
			} else {
				assert.ElementsMatch(t, testCase.expectedMatchingNames, resultMDNames)
			}
		})
	}
}

func TestClusterUUIDToShortFormAndBack(t *testing.T) {
	someuuid := "52897ce7-873a-4435-a133-cb56c13c36d6"

	_, err := uuid.Parse(someuuid)
	require.NoError(t, err)

	shortForm, err := ClusterUuidToShortForm(someuuid)
	require.NoError(t, err, "should encode to short form without error")
	require.NotEmpty(t, shortForm, "short form should not be empty")

	roundTrip, err := ShortFormToClusterUuid(shortForm)
	require.NoError(t, err, "should decode short form without error")
	require.Equal(t, someuuid, roundTrip, "decoded UUID should match the original")

	t.Logf("Original UUID: %s", someuuid)
	t.Logf("Short form   : %s", shortForm)
	t.Logf("Round-trip   : %s", roundTrip)
}

func TestIfFromShortForm(t *testing.T) {
	someuuid := "52897ce7-873a-4435-a133-cb56c13c36d6"

	_, err := uuid.Parse(someuuid)
	require.NoError(t, err)

	uuidnew, err := IfFromShortFormClusterUuid(someuuid)
	assert.NoError(t, err, "should decode short form without error")
	require.NoError(t, err, "should encode to short form without error")
	require.Equal(t, someuuid, uuidnew, "should return the same UUID")

	shortForm, err := ClusterUuidToShortForm(someuuid)
	assert.NoError(t, err, "should encode to short form without error")
	uuidnew, err = IfFromShortFormClusterUuid(shortForm)
	assert.NoError(t, err, "should decode short form without error")
	require.NoError(t, err, "should encode to short form without error")
	require.Equal(t, someuuid, uuidnew, "should return the same UUID")
}
