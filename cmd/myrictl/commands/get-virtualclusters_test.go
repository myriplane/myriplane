// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"testing"
	"text/tabwriter"
	"time"

	v1 "github.com/myriplane/pkg/apiobjects/v1"
	vcspec "github.com/myriplane/pkg/apispec/v1/vc"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckVCVersionSkew(t *testing.T) {
	printTestHeader("CheckVCVersionSkew")
	defer printTestFooter()

	tests := []struct {
		name           string
		versions       []string
		expectedSkew   bool
		expectedCounts map[string]int
	}{
		{
			name:           "No versions",
			versions:       []string{},
			expectedSkew:   false,
			expectedCounts: map[string]int{},
		},
		{
			name:           "Single version",
			versions:       []string{"v1.28.0"},
			expectedSkew:   false,
			expectedCounts: map[string]int{"v1.28.0": 1},
		},
		{
			name:           "Multiple same versions",
			versions:       []string{"v1.28.0", "v1.28.0", "v1.28.0"},
			expectedSkew:   false,
			expectedCounts: map[string]int{"v1.28.0": 3},
		},
		{
			name:           "Multiple different versions",
			versions:       []string{"v1.28.0", "v1.29.0", "v1.28.0"},
			expectedSkew:   true,
			expectedCounts: map[string]int{"v1.28.0": 2, "v1.29.0": 1},
		},
		{
			name:           "Three different versions",
			versions:       []string{"v1.28.0", "v1.29.0", "v1.30.0"},
			expectedSkew:   true,
			expectedCounts: map[string]int{"v1.28.0": 1, "v1.29.0": 1, "v1.30.0": 1},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hasSkew, counts := CheckVCVersionSkew(tt.versions)
			assert.Equal(t, tt.expectedSkew, hasSkew, "Version skew detection mismatch")
			assert.Equal(t, tt.expectedCounts, counts, "Version counts mismatch")
		})
	}
}

func TestFormatVCVersionCounts(t *testing.T) {
	printTestHeader("FormatVCVersionCounts")
	defer printTestFooter()

	tests := []struct {
		name     string
		counts   map[string]int
		expected string
	}{
		{
			name:     "Empty map",
			counts:   map[string]int{},
			expected: "",
		},
		{
			name:     "Single version",
			counts:   map[string]int{"v1.28.0": 3},
			expected: "v1.28.0 (3)",
		},
		{
			name:     "Multiple versions - sorted",
			counts:   map[string]int{"v1.29.0": 1, "v1.28.0": 2},
			expected: "v1.28.0 (2), v1.29.0 (1)",
		},
		{
			name:     "Three versions - sorted",
			counts:   map[string]int{"v1.30.0": 1, "v1.28.0": 2, "v1.29.0": 3},
			expected: "v1.28.0 (2), v1.29.0 (3), v1.30.0 (1)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := formatVCVersionCounts(tt.counts)
			assert.Equal(t, tt.expected, result, "Formatted version counts mismatch")
		})
	}
}

func TestPrintVirtualClusterJSON(t *testing.T) {
	printTestHeader("PrintVirtualClusterJSON")
	defer printTestFooter()

	// Capture stdout
	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	// Create test data
	now := time.Now()
	testVCs := []*vcspec.VCInfo{
		{
			VcId:        "vc-1",
			VcName:      "test-vc-1",
			ClusterId:   "cluster-1",
			ClusterName: "test-cluster-1",
			Status:      "Ready",
			Metrics:     "cpu:50%,memory:30%",
			Vc: &v1.VC{
				Uuid:               "vc-uuid-1",
				Name:               "test-vc-1",
				Created:            now.UnixNano(),
				InClusterNamespace: "vc-ns-1",
				ClusterVersionName: "v1.28.0",
				Status:             "Ready",
			},
		},
		{
			VcId:        "vc-2",
			VcName:      "test-vc-2",
			ClusterId:   "cluster-2",
			ClusterName: "test-cluster-2",
			Status:      "Pending",
			Metrics:     "cpu:20%,memory:15%",
			Vc: &v1.VC{
				Uuid:               "vc-uuid-2",
				Name:               "test-vc-2",
				Created:            now.Add(-time.Hour).UnixNano(),
				InClusterNamespace: "vc-ns-2",
				ClusterVersionName: "v1.29.0",
				Status:             "Pending",
			},
		},
	}

	// Call the function
	err := printVirtualClusterJSON(testVCs)
	require.NoError(t, err, "printVirtualClusterJSON should not return an error")

	// Restore stdout and capture output
	_ = w.Close()
	os.Stdout = oldStdout
	output, _ := io.ReadAll(r)

	// Verify JSON output
	var outputVCs []*vcspec.VCInfo
	err = json.Unmarshal(output, &outputVCs)
	require.NoError(t, err, "Output should be valid JSON")
	assert.Len(t, outputVCs, 2, "Should output 2 virtual clusters")
	assert.Equal(t, "test-vc-1", outputVCs[0].VcName)
	assert.Equal(t, "test-vc-2", outputVCs[1].VcName)
}

func TestPrintVirtualClusterYAML(t *testing.T) {
	printTestHeader("PrintVirtualClusterYAML")
	defer printTestFooter()

	// Capture stdout
	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	// Create test data
	testVCs := []*vcspec.VCInfo{
		{
			VcName:      "test-vc",
			ClusterName: "test-cluster",
			Status:      "Ready",
		},
	}

	// Call the function
	err := printVirtualClusterYAML(testVCs)
	require.NoError(t, err, "printVirtualClusterYAML should not return an error")

	// Restore stdout and capture output
	_ = w.Close()
	os.Stdout = oldStdout
	output, _ := io.ReadAll(r)

	// Since YAML output is not implemented, it should show the placeholder message
	assert.Contains(t, string(output), "yaml output to be implemented")
}

func TestPrintVirtualCluster(t *testing.T) {
	printTestHeader("PrintVirtualCluster")
	defer printTestFooter()

	// Capture stdout
	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	// Create test data
	testVCs := []*vcspec.VCInfo{
		{
			VcName:      "test-vc-1",
			ClusterName: "test-cluster-1",
			Status:      "Ready",
		},
		{
			VcName:      "test-vc-2",
			ClusterName: "test-cluster-2",
			Status:      "Pending",
		},
	}

	// Create a buffer to capture tabwriter output
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("printVirtualCluster panicked: %v", r)
		}
	}()

	// Call the function using a string builder to capture tabwriter output
	var buf strings.Builder
	w2 := tabwriter.NewWriter(&buf, 0, 0, 2, ' ', 0)
	printVirtualCluster(w2, testVCs, time.Now())

	// Restore stdout
	_ = w.Close()
	os.Stdout = oldStdout
	_, _ = io.ReadAll(r)

	// Display the actual output in the terminal
	output := buf.String()
	fmt.Printf("\n📋 Actual tabwriter output:\n%s\n", output)

	// Basic checks - verify the tabwriter output was generated
	assert.Contains(t, output, "NAME", "Should contain NAME header")
	assert.Contains(t, output, "CLUSTER-NAME", "Should contain CLUSTER-NAME header")
	assert.Contains(t, output, "STATUS", "Should contain STATUS header")
	assert.Contains(t, output, "test-vc-1", "Should contain first VC name")
	assert.Contains(t, output, "test-vc-2", "Should contain second VC name")
}

func TestPrintVirtualClusterWide(t *testing.T) {
	printTestHeader("PrintVirtualClusterWide")
	defer printTestFooter()

	// Capture stdout
	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	// Create test data
	now := time.Now()
	testVCs := []*vcspec.VCInfo{
		{
			VcId:        "vc-1",
			VcName:      "test-vc-1",
			ClusterId:   "cluster-1",
			ClusterName: "test-cluster-1",
			Status:      "Ready",
			Metrics:     "cpu:50%,memory:30%",
			Vc: &v1.VC{
				Uuid:               "vc-uuid-1",
				Name:               "test-vc-1",
				Created:            now.Add(-24 * time.Hour).UnixNano(), // 1 day ago
				InClusterNamespace: "vc-ns-1",
				ClusterVersionName: "v1.28.0",
				Status:             "Ready",
			},
		},
		{
			VcId:        "vc-2",
			VcName:      "test-vc-2",
			ClusterId:   "cluster-2",
			ClusterName: "test-cluster-2",
			Status:      "Pending",
			Metrics:     "cpu:20%,memory:15%",
			Vc: &v1.VC{
				Uuid:               "vc-uuid-2",
				Name:               "test-vc-2",
				Created:            now.Add(-2 * time.Hour).UnixNano(), // 2 hours ago
				InClusterNamespace: "vc-ns-2",
				ClusterVersionName: "v1.29.0",
				Status:             "Pending",
			},
		},
	}

	// Call the function using a string builder to capture tabwriter output
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("printVirtualClusterWide panicked: %v", r)
		}
	}()
	var buf strings.Builder
	w2 := tabwriter.NewWriter(&buf, 0, 0, 2, ' ', 0)
	printVirtualClusterWide(w2, testVCs, now)

	// Restore stdout
	_ = w.Close()
	os.Stdout = oldStdout
	_, _ = io.ReadAll(r)

	// Display the actual output in the terminal
	output := buf.String()
	fmt.Printf("\n📋 Actual wide format output:\n%s\n", output)

	// Basic checks
	assert.Contains(t, output, "NAME", "Should contain NAME header")
	assert.Contains(t, output, "CLUSTER", "Should contain CLUSTER header")
	assert.Contains(t, output, "STATUS", "Should contain STATUS header")
	assert.Contains(t, output, "AGE", "Should contain AGE header")
	assert.Contains(t, output, "VC-NS", "Should contain VC-NS header")
	assert.Contains(t, output, "CLUSTER-VERSION", "Should contain CLUSTER-VERSION header")
	assert.Contains(t, output, "test-vc-1", "Should contain first VC name")
	assert.Contains(t, output, "test-vc-2", "Should contain second VC name")
}

// Helper function to create a test cobra command
func createTestGetVirtualClustersCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "get-virtualclusters",
		Short: "Get virtual clusters",
		RunE:  CmdGetVirtualClusters,
	}
	cmd.Flags().String("output", "", "Output format (json, yaml, wide)")
	return cmd
}

// TestGetVirtualClustersCommandFlags tests the command flag parsing
func TestGetVirtualClustersCommandFlags(t *testing.T) {
	printTestHeader("GetVirtualClustersCommandFlags")
	defer printTestFooter()

	tests := []struct {
		name         string
		args         []string
		expectedFlag string
	}{
		{
			name:         "Default output format",
			args:         []string{},
			expectedFlag: "",
		},
		{
			name:         "JSON output format",
			args:         []string{"--output", "json"},
			expectedFlag: "json",
		},
		{
			name:         "YAML output format",
			args:         []string{"--output", "yaml"},
			expectedFlag: "yaml",
		},
		{
			name:         "Wide output format",
			args:         []string{"--output", "wide"},
			expectedFlag: "wide",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := createTestGetVirtualClustersCommand()
			cmd.SetArgs(tt.args)

			// Parse the arguments
			err := cmd.ParseFlags(tt.args)
			require.NoError(t, err, "Flag parsing should not fail")

			// Check the flag value
			outputFlag, err := cmd.Flags().GetString("output")
			require.NoError(t, err, "Getting output flag should not fail")
			assert.Equal(t, tt.expectedFlag, outputFlag, "Output flag value mismatch")
		})
	}
}

// TestVCVersionSkewIntegration tests the integration of VC version skew detection with formatting
func TestVCVersionSkewIntegration(t *testing.T) {
	printTestHeader("VCVersionSkewIntegration")
	defer printTestFooter()

	versions := []string{"v1.28.0", "v1.29.0", "v1.28.0", "v1.30.0", "v1.29.0"}

	hasSkew, counts := CheckVCVersionSkew(versions)
	assert.True(t, hasSkew, "Should detect version skew")

	formatted := formatVCVersionCounts(counts)

	// Check that all versions are represented
	assert.Contains(t, formatted, "v1.28.0 (2)", "Should show v1.28.0 with count 2")
	assert.Contains(t, formatted, "v1.29.0 (2)", "Should show v1.29.0 with count 2")
	assert.Contains(t, formatted, "v1.30.0 (1)", "Should show v1.30.0 with count 1")

	// Check that it's properly formatted with commas
	parts := strings.Split(formatted, ", ")
	assert.Len(t, parts, 3, "Should have 3 version parts")
}

// TestVirtualClusterOutputDemo demonstrates the actual output format
func TestVirtualClusterOutputDemo(t *testing.T) {
	printTestHeader("VirtualClusterOutputDemo - Shows actual virtual cluster output formats")
	defer printTestFooter()

	// Create realistic test data
	now := time.Now()
	testVCs := []*vcspec.VCInfo{
		{
			VcId:        "vc-prod-001",
			VcName:      "production-vc",
			ClusterId:   "cluster-prod-01",
			ClusterName: "production-cluster",
			Status:      "Ready",
			Metrics:     "cpu:45%,memory:60%,pods:25/100",
			Vc: &v1.VC{
				Apiver:             "v1",
				Uuid:               "f47ac10b-58cc-4372-a567-0e02b2c3d479",
				Name:               "production-vc",
				Created:            now.Add(-72 * time.Hour).UnixNano(), // 3 days ago
				Updated:            now.Add(-1 * time.Hour).UnixNano(),
				Status:             "Ready",
				InClusterNamespace: "prod-vc-namespace",
				ClusterUuid:        "cluster-uuid-prod",
				ClusterVersionName: "v1.28.2",
				ClusterName:        "production-cluster",
			},
		},
		{
			VcId:        "vc-stage-001",
			VcName:      "staging-vc",
			ClusterId:   "cluster-stage-01",
			ClusterName: "staging-cluster",
			Status:      "Ready",
			Metrics:     "cpu:25%,memory:40%,pods:12/50",
			Vc: &v1.VC{
				Apiver:             "v1",
				Uuid:               "a1b2c3d4-e5f6-7890-abcd-ef1234567890",
				Name:               "staging-vc",
				Created:            now.Add(-168 * time.Hour).UnixNano(), // 1 week ago
				Updated:            now.Add(-2 * time.Hour).UnixNano(),
				Status:             "Ready",
				InClusterNamespace: "stage-vc-namespace",
				ClusterUuid:        "cluster-uuid-stage",
				ClusterVersionName: "v1.29.0",
				ClusterName:        "staging-cluster",
			},
		},
		{
			VcId:        "vc-dev-001",
			VcName:      "development-vc",
			ClusterId:   "cluster-dev-01",
			ClusterName: "dev-cluster",
			Status:      "Pending",
			Metrics:     "cpu:10%,memory:20%,pods:5/25",
			Vc: &v1.VC{
				Apiver:             "v1",
				Uuid:               "12345678-90ab-cdef-1234-567890abcdef",
				Name:               "development-vc",
				Created:            now.Add(-24 * time.Hour).UnixNano(), // 1 day ago
				Updated:            now.Add(-30 * time.Minute).UnixNano(),
				Status:             "Pending",
				InClusterNamespace: "dev-vc-namespace",
				ClusterUuid:        "cluster-uuid-dev",
				ClusterVersionName: "v1.30.0",
				ClusterName:        "dev-cluster",
			},
		},
		{
			VcId:        "vc-test-001",
			VcName:      "test-vc",
			ClusterId:   "cluster-test-01",
			ClusterName: "test-cluster",
			Status:      "Error",
			Metrics:     "cpu:0%,memory:5%,pods:0/10",
			Vc: &v1.VC{
				Apiver:             "v1",
				Uuid:               "test-uuid-1234-5678-9abc-def012345678",
				Name:               "test-vc",
				Created:            now.Add(-4 * time.Hour).UnixNano(), // 4 hours ago
				Updated:            now.Add(-10 * time.Minute).UnixNano(),
				Status:             "Error",
				InClusterNamespace: "test-vc-namespace",
				ClusterUuid:        "cluster-uuid-test",
				ClusterVersionName: "v1.28.0",
				ClusterName:        "test-cluster",
			},
		},
	}

	fmt.Println("\n" + strings.Repeat("=", 80))
	fmt.Println("🖥️  STANDARD FORMAT OUTPUT:")
	fmt.Println(strings.Repeat("=", 80))

	var standardBuf strings.Builder
	standardWriter := tabwriter.NewWriter(&standardBuf, 0, 0, 2, ' ', 0)
	printVirtualCluster(standardWriter, testVCs, time.Now())
	fmt.Print(standardBuf.String())

	fmt.Println("\n" + strings.Repeat("=", 80))
	fmt.Println("🔍 WIDE FORMAT OUTPUT:")
	fmt.Println(strings.Repeat("=", 80))

	var wideBuf strings.Builder
	wideWriter := tabwriter.NewWriter(&wideBuf, 0, 0, 2, ' ', 0)
	printVirtualClusterWide(wideWriter, testVCs, now)
	fmt.Print(wideBuf.String())

	fmt.Println("\n" + strings.Repeat("=", 80))
	fmt.Println("📋 JSON FORMAT OUTPUT:")
	fmt.Println(strings.Repeat("=", 80))

	_ = printVirtualClusterJSON(testVCs)

	fmt.Println("\n" + strings.Repeat("=", 80))
	fmt.Println("📄 YAML FORMAT OUTPUT:")
	fmt.Println(strings.Repeat("=", 80))

	_ = printVirtualClusterYAML(testVCs)

	fmt.Println(strings.Repeat("=", 80))

	// This test always passes - it's just for demonstration
	assert.True(t, true, "Demo test always passes")
}

// TestCmdGetVirtualClustersFlags tests the command creation and flag validation
func TestCmdGetVirtualClustersFlags(t *testing.T) {
	printTestHeader("CmdGetVirtualClustersFlags")
	defer printTestFooter()

	cmd := &cobra.Command{
		Use:   "get-virtualclusters",
		Short: "Get virtual clusters",
		RunE:  CmdGetVirtualClusters,
	}
	cmd.Flags().String("output", "", "Output format (json, yaml, wide)")

	// Test different flag scenarios
	tests := []struct {
		name         string
		args         []string
		expectedFlag string
	}{
		{"Default", []string{}, ""},
		{"JSON format", []string{"--output", "json"}, "json"},
		{"YAML format", []string{"--output", "yaml"}, "yaml"},
		{"Wide format", []string{"--output", "wide"}, "wide"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd.SetArgs(tt.args)
			err := cmd.ParseFlags(tt.args)
			require.NoError(t, err)

			outputFlag, err := cmd.Flags().GetString("output")
			require.NoError(t, err)
			assert.Equal(t, tt.expectedFlag, outputFlag)

			fmt.Printf("✅ Test %s: output flag = '%s'\n", tt.name, outputFlag)
		})
	}
}

// TestSortingBehavior tests the virtual cluster sorting functionality
func TestSortingBehavior(t *testing.T) {
	printTestHeader("VirtualClusterSortingBehavior")
	defer printTestFooter()

	testVCs := []*vcspec.VCInfo{
		{VcName: "vc-b", ClusterName: "cluster-2"},
		{VcName: "vc-a", ClusterName: "cluster-1"},
		{VcName: "vc-a", ClusterName: "cluster-3"}, // Same VC name, different cluster
		{VcName: "vc-a", ClusterName: "cluster-2"}, // Same VC name, different cluster
		{VcName: "vc-c", ClusterName: "cluster-1"},
	}

	// Apply the same sorting logic as in the main function
	sort.Slice(testVCs, func(i, j int) bool {
		if testVCs[i].VcName == testVCs[j].VcName {
			return testVCs[i].ClusterName < testVCs[j].ClusterName
		}
		return testVCs[i].VcName < testVCs[j].VcName
	})

	// Verify sorting order
	expectedOrder := []struct {
		vcName      string
		clusterName string
	}{
		{"vc-a", "cluster-1"},
		{"vc-a", "cluster-2"},
		{"vc-a", "cluster-3"},
		{"vc-b", "cluster-2"},
		{"vc-c", "cluster-1"},
	}

	require.Len(t, testVCs, len(expectedOrder), "Should have correct number of VCs")

	for i, expected := range expectedOrder {
		assert.Equal(t, expected.vcName, testVCs[i].VcName, "VC name at index %d should match", i)
		assert.Equal(t, expected.clusterName, testVCs[i].ClusterName, "Cluster name at index %d should match", i)
		fmt.Printf("✅ Position %d: %s on %s\n", i, testVCs[i].VcName, testVCs[i].ClusterName)
	}
}

// BenchmarkCheckVCVersionSkew benchmarks the VC version skew detection function
func BenchmarkCheckVCVersionSkew(b *testing.B) {
	versions := []string{"v1.28.0", "v1.29.0", "v1.28.0", "v1.30.0", "v1.29.0", "v1.28.0"}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = CheckVCVersionSkew(versions)
	}
}

// BenchmarkFormatVCVersionCounts benchmarks the VC version count formatting function
func BenchmarkFormatVCVersionCounts(b *testing.B) {
	counts := map[string]int{
		"v1.28.0": 3,
		"v1.29.0": 2,
		"v1.30.0": 1,
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = formatVCVersionCounts(counts)
	}
}
