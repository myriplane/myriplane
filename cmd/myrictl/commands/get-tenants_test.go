// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"text/tabwriter"
	"time"

	v1 "github.com/myriplane/pkg/apiobjects/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGroupVCsByName(t *testing.T) {
	printTestHeader("GroupVCsByName")
	defer printTestFooter()

	tests := []struct {
		name     string
		vcs      map[string]*v1.VCId
		expected map[string][]string
	}{
		{
			name:     "Empty map",
			vcs:      map[string]*v1.VCId{},
			expected: map[string][]string{},
		},
		{
			name: "Single VC",
			vcs: map[string]*v1.VCId{
				"vc1": {
					Name:        "web-vc",
					ClusterName: "prod-cluster",
				},
			},
			expected: map[string][]string{
				"web-vc": {"prod-cluster"},
			},
		},
		{
			name: "Multiple VCs with different names",
			vcs: map[string]*v1.VCId{
				"vc1": {
					Name:        "web-vc",
					ClusterName: "prod-cluster",
				},
				"vc2": {
					Name:        "db-vc",
					ClusterName: "staging-cluster",
				},
			},
			expected: map[string][]string{
				"web-vc": {"prod-cluster"},
				"db-vc":  {"staging-cluster"},
			},
		},
		{
			name: "Multiple VCs with same name on different clusters",
			vcs: map[string]*v1.VCId{
				"vc1": {
					Name:        "shared-vc",
					ClusterName: "prod-cluster",
				},
				"vc2": {
					Name:        "shared-vc",
					ClusterName: "staging-cluster",
				},
			},
			expected: map[string][]string{
				"shared-vc": {"prod-cluster", "staging-cluster"},
			},
		},
		{
			name: "VCs with nil values",
			vcs: map[string]*v1.VCId{
				"vc1": nil,
				"vc2": {
					Name:        "valid-vc",
					ClusterName: "prod-cluster",
				},
			},
			expected: map[string][]string{
				"valid-vc": {"prod-cluster"},
			},
		},
		{
			name: "VCs with empty names",
			vcs: map[string]*v1.VCId{
				"vc1": {
					Name:        "",
					ClusterName: "prod-cluster",
				},
				"vc2": {
					Name:        "valid-vc",
					ClusterName: "",
				},
				"vc3": {
					Name:        "good-vc",
					ClusterName: "good-cluster",
				},
			},
			expected: map[string][]string{
				"good-vc": {"good-cluster"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := groupVCsByName(tt.vcs)
			// Compare keys first
			assert.Equal(t, len(tt.expected), len(result), "Grouped VCs size mismatch")
			for name, expClusters := range tt.expected {
				gotClusters, ok := result[name]
				require.True(t, ok, "missing key %s", name)
				// Order of clusters per VC name is not guaranteed; compare as sets
				assert.ElementsMatch(t, expClusters, gotClusters, "Grouped VCs mismatch for %s", name)
			}
		})
	}
}

func TestPrintTenantsJSON(t *testing.T) {
	printTestHeader("PrintTenantsJSON")
	defer printTestFooter()

	// Capture stdout
	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	// Create test data
	testTenants := []*v1.Tenant{
		{
			Uuid:        "tenant-uuid-1",
			Name:        "production-team",
			Description: "Production environment tenant",
			Created:     time.Now().Add(-72 * time.Hour).UnixNano(), // 3 days ago
			Updated:     time.Now().Add(-24 * time.Hour).UnixNano(), // 1 day ago
			VirtualClusters: map[string]*v1.VCId{
				"vc1": {
					Name:               "web-vc",
					ClusterName:        "prod-cluster",
					ClusterUuid:        "cluster-uuid-1",
					InClusterNamespace: "web-namespace",
				},
			},
		},
		{
			Uuid:        "tenant-uuid-2",
			Name:        "development-team",
			Description: "Development environment tenant",
			Created:     time.Now().Add(-168 * time.Hour).UnixNano(), // 1 week ago
			Updated:     time.Now().Add(-48 * time.Hour).UnixNano(),  // 2 days ago
			VirtualClusters: map[string]*v1.VCId{
				"vc1": {
					Name:               "dev-vc",
					ClusterName:        "dev-cluster",
					ClusterUuid:        "cluster-uuid-2",
					InClusterNamespace: "dev-namespace",
				},
			},
		},
	}

	// Call the function
	err := printTenantsJSON(testTenants)
	require.NoError(t, err, "printTenantsJSON should not return an error")

	// Restore stdout and capture output
	_ = w.Close()
	os.Stdout = oldStdout
	output, _ := io.ReadAll(r)

	// Verify JSON output
	var outputTenants []*v1.Tenant
	err = json.Unmarshal(output, &outputTenants)
	require.NoError(t, err, "Output should be valid JSON")
	assert.Len(t, outputTenants, 2, "Should output 2 tenants")
	assert.Equal(t, "production-team", outputTenants[0].Name)
	assert.Equal(t, "development-team", outputTenants[1].Name)
}

func TestPrintTenants(t *testing.T) {
	printTestHeader("PrintTenants")
	defer printTestFooter()

	// Create test data
	now := time.Now()
	testTenants := []*v1.Tenant{
		{
			Uuid:        "tenant-uuid-1",
			Name:        "production-team",
			Description: "Production environment tenant",
			Created:     now.Add(-72 * time.Hour).UnixNano(),
			VirtualClusters: map[string]*v1.VCId{
				"vc1": {
					Name:        "web-vc",
					ClusterName: "prod-cluster-1",
				},
				"vc2": {
					Name:        "web-vc",
					ClusterName: "prod-cluster-2",
				},
				"vc3": {
					Name:        "db-vc",
					ClusterName: "prod-cluster-1",
				},
			},
		},
		{
			Uuid:            "tenant-uuid-2",
			Name:            "empty-tenant",
			Description:     "Tenant with no VCs",
			Created:         now.Add(-24 * time.Hour).UnixNano(),
			VirtualClusters: map[string]*v1.VCId{},
		},
	}

	// Call the function using a string builder to capture tabwriter output
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("printTenants panicked: %v", r)
		}
	}()

	var buf strings.Builder
	w := tabwriter.NewWriter(&buf, 0, 0, 2, ' ', 0)
	printTenants(w, testTenants)

	// Display the actual output in the terminal
	output := buf.String()
	fmt.Printf("\n📋 Actual tabwriter output:\n%s\n", output)

	// Basic checks - verify the tabwriter output was generated
	assert.Contains(t, output, "TENANT", "Should contain TENANT header")
	assert.Contains(t, output, "VC-NAME", "Should contain VC-NAME header")
	assert.Contains(t, output, "CLUSTERS", "Should contain CLUSTERS header")
	assert.Contains(t, output, "CLUSTER-NAMES", "Should contain CLUSTER-NAMES header")
	assert.Contains(t, output, "production-team", "Should contain first tenant name")
	assert.Contains(t, output, "empty-tenant", "Should contain second tenant name")
	assert.Contains(t, output, "web-vc", "Should contain VC name")
	assert.Contains(t, output, "db-vc", "Should contain another VC name")
	assert.Contains(t, output, "N/A", "Should contain N/A for empty tenant")
}

func TestPrintTenantsWide(t *testing.T) {
	printTestHeader("PrintTenantsWide")
	defer printTestFooter()

	// Create test data with realistic structure
	now := time.Now()
	testTenants := []*v1.Tenant{
		{
			Uuid:        "tenant-uuid-1",
			Name:        "production-team",
			Description: "Production environment tenant",
			Created:     now.Add(-72 * time.Hour).UnixNano(), // 3 days ago
			VirtualClusters: map[string]*v1.VCId{
				"vc1": {
					Name:               "web-vc",
					ClusterName:        "prod-cluster-1",
					ClusterUuid:        "cluster-uuid-1",
					InClusterNamespace: "web-namespace",
				},
				"vc2": {
					Name:               "db-vc",
					ClusterName:        "prod-cluster-2",
					ClusterUuid:        "cluster-uuid-2",
					InClusterNamespace: "db-namespace",
				},
			},
		},
		{
			Uuid:        "tenant-uuid-2",
			Name:        "dev-team",
			Description: "Development tenant",
			Created:     now.Add(-168 * time.Hour).UnixNano(), // 1 week ago
			VirtualClusters: map[string]*v1.VCId{
				"vc1": {
					Name:               "dev-vc",
					ClusterName:        "dev-cluster",
					ClusterUuid:        "cluster-uuid-3",
					InClusterNamespace: "dev-namespace",
				},
			},
		},
		{
			Uuid:            "tenant-uuid-3",
			Name:            "empty-tenant",
			Description:     "Tenant with no VCs",
			Created:         now.Add(-24 * time.Hour).UnixNano(), // 1 day ago
			VirtualClusters: map[string]*v1.VCId{},
		},
	}

	// Call the function using a string builder to capture tabwriter output
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("printTenantsWide panicked: %v", r)
		}
	}()

	var buf strings.Builder
	w := tabwriter.NewWriter(&buf, 0, 0, 2, ' ', 0)
	printTenantsWide(w, testTenants, now)

	// Display the actual output in the terminal
	output := buf.String()
	fmt.Printf("\n📋 Actual wide format output:\n%s\n", output)

	// Basic checks
	assert.Contains(t, output, "TENANT", "Should contain TENANT header")
	assert.Contains(t, output, "CLUSTER", "Should contain CLUSTER header")
	assert.Contains(t, output, "VC-NAME", "Should contain VC-NAME header")
	assert.Contains(t, output, "VC-NAMESPACE", "Should contain VC-NAMESPACE header")
	assert.Contains(t, output, "AGE", "Should contain AGE header")
	assert.Contains(t, output, "production-team", "Should contain first tenant name")
	assert.Contains(t, output, "dev-team", "Should contain second tenant name")
	assert.Contains(t, output, "empty-tenant", "Should contain third tenant name")
	assert.Contains(t, output, "web-vc", "Should contain VC name")
	assert.Contains(t, output, "prod-cluster-1", "Should contain cluster name")
	assert.Contains(t, output, "web-namespace", "Should contain namespace")
}

// TestTenantsOutputDemo demonstrates the actual output format
func TestTenantsOutputDemo(t *testing.T) {
	printTestHeader("TenantsOutputDemo - Shows actual tenant output formats")
	defer printTestFooter()

	// Create realistic test data
	now := time.Now()
	testTenants := []*v1.Tenant{
		{
			Apiver:      "v1",
			Uuid:        "f47ac10b-58cc-4372-a567-0e02b2c3d479",
			Name:        "production-team",
			Description: "Main production environment tenant with web and database services",
			Created:     now.Add(-72 * time.Hour).UnixNano(), // 3 days ago
			Updated:     now.Add(-24 * time.Hour).UnixNano(), // 1 day ago
			VirtualClusters: map[string]*v1.VCId{
				"web-vc-global": {
					Name:               "web-vc",
					ClusterName:        "prod-cluster-east",
					ClusterUuid:        "cluster-uuid-prod-east",
					InClusterNamespace: "web-production",
				},
				"web-vc-west": {
					Name:               "web-vc",
					ClusterName:        "prod-cluster-west",
					ClusterUuid:        "cluster-uuid-prod-west",
					InClusterNamespace: "web-production",
				},
				"db-vc-global": {
					Name:               "database-vc",
					ClusterName:        "prod-cluster-east",
					ClusterUuid:        "cluster-uuid-prod-east",
					InClusterNamespace: "database-production",
				},
			},
		},
		{
			Apiver:      "v1",
			Uuid:        "a1b2c3d4-e5f6-7890-abcd-ef1234567890",
			Name:        "staging-team",
			Description: "Staging environment for testing and validation",
			Created:     now.Add(-168 * time.Hour).UnixNano(), // 1 week ago
			Updated:     now.Add(-48 * time.Hour).UnixNano(),  // 2 days ago
			VirtualClusters: map[string]*v1.VCId{
				"staging-vc": {
					Name:               "staging-vc",
					ClusterName:        "staging-cluster",
					ClusterUuid:        "cluster-uuid-staging",
					InClusterNamespace: "staging-env",
				},
				"test-vc": {
					Name:               "testing-vc",
					ClusterName:        "staging-cluster",
					ClusterUuid:        "cluster-uuid-staging",
					InClusterNamespace: "testing-env",
				},
			},
		},
		{
			Apiver:      "v1",
			Uuid:        "12345678-90ab-cdef-1234-567890abcdef",
			Name:        "development-team",
			Description: "Development environment for active development",
			Created:     now.Add(-336 * time.Hour).UnixNano(), // 2 weeks ago
			Updated:     now.Add(-2 * time.Hour).UnixNano(),   // 2 hours ago
			VirtualClusters: map[string]*v1.VCId{
				"dev-vc": {
					Name:               "dev-vc",
					ClusterName:        "dev-cluster",
					ClusterUuid:        "cluster-uuid-dev",
					InClusterNamespace: "development",
				},
			},
		},
		{
			Apiver:          "v1",
			Uuid:            "empty-tenant-uuid-1234",
			Name:            "empty-tenant",
			Description:     "Tenant without any virtual clusters yet",
			Created:         now.Add(-24 * time.Hour).UnixNano(), // 1 day ago
			Updated:         now.Add(-12 * time.Hour).UnixNano(), // 12 hours ago
			VirtualClusters: map[string]*v1.VCId{},
		},
	}

	fmt.Println("\n" + strings.Repeat("=", 80))
	fmt.Println("🖥️  STANDARD FORMAT OUTPUT:")
	fmt.Println(strings.Repeat("=", 80))

	var standardBuf strings.Builder
	standardWriter := tabwriter.NewWriter(&standardBuf, 0, 0, 2, ' ', 0)
	printTenants(standardWriter, testTenants)
	fmt.Print(standardBuf.String())

	fmt.Println("\n" + strings.Repeat("=", 80))
	fmt.Println("🔍 WIDE FORMAT OUTPUT:")
	fmt.Println(strings.Repeat("=", 80))

	var wideBuf strings.Builder
	wideWriter := tabwriter.NewWriter(&wideBuf, 0, 0, 2, ' ', 0)
	printTenantsWide(wideWriter, testTenants, now)
	fmt.Print(wideBuf.String())

	fmt.Println("\n" + strings.Repeat("=", 80))
	fmt.Println("📋 JSON FORMAT OUTPUT:")
	fmt.Println(strings.Repeat("=", 80))

	_ = printTenantsJSON(testTenants)

	fmt.Println("\n" + strings.Repeat("=", 80))

	// This test always passes - it's just for demonstration
	assert.True(t, true, "Demo test always passes")
}

// TestTenantsDataStructure tests the actual data structure consistency
func TestTenantsDataStructure(t *testing.T) {
	printTestHeader("TenantsDataStructure")
	defer printTestFooter()

	// Test data structure creation and validation
	now := time.Now()

	tenant := &v1.Tenant{
		Apiver:      "v1",
		Uuid:        "test-uuid-123",
		Name:        "test-tenant",
		Description: "Test tenant description",
		Created:     now.UnixNano(),
		Updated:     now.UnixNano(),
		VirtualClusters: map[string]*v1.VCId{
			"vc-key-1": {
				Name:               "test-vc",
				ClusterName:        "test-cluster",
				ClusterUuid:        "cluster-uuid-123",
				InClusterNamespace: "test-namespace",
			},
		},
	}

	// Validate structure
	assert.NotEmpty(t, tenant.Uuid, "Tenant UUID should not be empty")
	assert.NotEmpty(t, tenant.Name, "Tenant name should not be empty")
	assert.NotZero(t, tenant.Created, "Created timestamp should not be zero")
	assert.NotZero(t, tenant.Updated, "Updated timestamp should not be zero")
	assert.Len(t, tenant.VirtualClusters, 1, "Should have one virtual cluster")

	// Validate VC structure
	vc := tenant.VirtualClusters["vc-key-1"]
	assert.NotNil(t, vc, "Virtual cluster should not be nil")
	assert.Equal(t, "test-vc", vc.Name, "VC name should match")
	assert.Equal(t, "test-cluster", vc.ClusterName, "Cluster name should match")
	assert.Equal(t, "cluster-uuid-123", vc.ClusterUuid, "Cluster UUID should match")
	assert.Equal(t, "test-namespace", vc.InClusterNamespace, "Namespace should match")

	fmt.Printf("✅ Tenant structure validation completed successfully\n")
	fmt.Printf("   - Tenant: %s (%s)\n", tenant.Name, tenant.Uuid)
	fmt.Printf("   - Virtual Clusters: %d\n", len(tenant.VirtualClusters))
	fmt.Printf("   - Created: %s\n", time.Unix(0, tenant.Created).Format(time.RFC3339))
}

// TestTenantsEdgeCases tests edge cases and error conditions
func TestTenantsEdgeCases(t *testing.T) {
	printTestHeader("TenantsEdgeCases")
	defer printTestFooter()

	tests := []struct {
		name     string
		tenants  []*v1.Tenant
		expected string // What we expect to see in output
	}{
		{
			name:     "Empty tenant list",
			tenants:  []*v1.Tenant{},
			expected: "TENANT",
		},
		{
			name: "Tenant with nil VCs",
			tenants: []*v1.Tenant{
				{
					Name:            "test-tenant",
					Uuid:            "test-uuid",
					VirtualClusters: map[string]*v1.VCId{"vc1": nil},
				},
			},
			expected: "test-tenant",
		},
		{
			name: "Tenant with empty VC names",
			tenants: []*v1.Tenant{
				{
					Name: "test-tenant",
					Uuid: "test-uuid",
					VirtualClusters: map[string]*v1.VCId{
						"vc1": {Name: "", ClusterName: "test-cluster"},
					},
				},
			},
			expected: "N/A",
		},
		{
			name: "Tenant with VCs having empty cluster names",
			tenants: []*v1.Tenant{
				{
					Name: "test-tenant",
					Uuid: "test-uuid",
					VirtualClusters: map[string]*v1.VCId{
						"vc1": {Name: "test-vc", ClusterName: ""},
					},
				},
			},
			expected: "N/A",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf strings.Builder
			w := tabwriter.NewWriter(&buf, 0, 0, 2, ' ', 0)
			printTenants(w, tt.tenants)
			output := buf.String()

			assert.Contains(t, output, tt.expected, "Output should contain expected content")
			fmt.Printf("📋 Test '%s' output:\n%s\n", tt.name, output)
		})
	}
}

// BenchmarkGroupVCsByName benchmarks the VC grouping function
func BenchmarkGroupVCsByName(b *testing.B) {
	vcs := map[string]*v1.VCId{
		"vc1": {Name: "web-vc", ClusterName: "cluster1"},
		"vc2": {Name: "web-vc", ClusterName: "cluster2"},
		"vc3": {Name: "db-vc", ClusterName: "cluster1"},
		"vc4": {Name: "db-vc", ClusterName: "cluster2"},
		"vc5": {Name: "cache-vc", ClusterName: "cluster1"},
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = groupVCsByName(vcs)
	}
}

// BenchmarkPrintTenantsJSON benchmarks the JSON printing function
func BenchmarkPrintTenantsJSON(b *testing.B) {
	tenants := []*v1.Tenant{
		{
			Uuid: "uuid1",
			Name: "tenant1",
			VirtualClusters: map[string]*v1.VCId{
				"vc1": {Name: "web-vc", ClusterName: "cluster1"},
			},
		},
		{
			Uuid: "uuid2",
			Name: "tenant2",
			VirtualClusters: map[string]*v1.VCId{
				"vc1": {Name: "db-vc", ClusterName: "cluster2"},
			},
		},
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		// Redirect output to discard
		oldStdout := os.Stdout
		os.Stdout, _ = os.Open(os.DevNull)
		_ = printTenantsJSON(tenants)
		os.Stdout = oldStdout
	}
}
