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
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckVersionSkew(t *testing.T) {
	printTestHeader("CheckVersionSkew")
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
			versions:       []string{"v1.20.0"},
			expectedSkew:   false,
			expectedCounts: map[string]int{"v1.20.0": 1},
		},
		{
			name:           "Multiple same versions",
			versions:       []string{"v1.20.0", "v1.20.0", "v1.20.0"},
			expectedSkew:   false,
			expectedCounts: map[string]int{"v1.20.0": 3},
		},
		{
			name:           "Multiple different versions",
			versions:       []string{"v1.20.0", "v1.21.0", "v1.20.0"},
			expectedSkew:   true,
			expectedCounts: map[string]int{"v1.20.0": 2, "v1.21.0": 1},
		},
		{
			name:           "Three different versions",
			versions:       []string{"v1.20.0", "v1.21.0", "v1.22.0"},
			expectedSkew:   true,
			expectedCounts: map[string]int{"v1.20.0": 1, "v1.21.0": 1, "v1.22.0": 1},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hasSkew, counts := CheckVersionSkew(tt.versions)
			assert.Equal(t, tt.expectedSkew, hasSkew, "Version skew detection mismatch")
			assert.Equal(t, tt.expectedCounts, counts, "Version counts mismatch")
		})
	}
}

func TestFormatVersionCounts(t *testing.T) {
	printTestHeader("FormatVersionCounts")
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
			counts:   map[string]int{"v1.20.0": 3},
			expected: "v1.20.0 (3)",
		},
		{
			name:     "Multiple versions - sorted",
			counts:   map[string]int{"v1.21.0": 1, "v1.20.0": 2},
			expected: "v1.20.0 (2), v1.21.0 (1)",
		},
		{
			name:     "Three versions - sorted",
			counts:   map[string]int{"v1.22.0": 1, "v1.20.0": 2, "v1.21.0": 3},
			expected: "v1.20.0 (2), v1.21.0 (3), v1.22.0 (1)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := formatVersionCounts(tt.counts)
			assert.Equal(t, tt.expected, result, "Formatted version counts mismatch")
		})
	}
}

func TestPrintClusterJSON(t *testing.T) {
	printTestHeader("PrintClusterJSON")
	defer printTestFooter()

	// Capture stdout
	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	// Create test data
	testClusters := []*v1.Cluster{
		{
			Name:               "test-cluster-1",
			MultitenancyStatus: "Active",
			Uuid:               "uuid-1",
			Created:            time.Now().UnixNano(),
		},
		{
			Name:               "test-cluster-2",
			MultitenancyStatus: "Inactive",
			Uuid:               "uuid-2",
			Created:            time.Now().UnixNano(),
		},
	}

	// Call the function
	err := printClusterJSON(testClusters)
	require.NoError(t, err, "printClusterJSON should not return an error")

	// Restore stdout and capture output
	_ = w.Close()
	os.Stdout = oldStdout
	output, _ := io.ReadAll(r)

	// Verify JSON output
	var outputClusters []*v1.Cluster
	err = json.Unmarshal(output, &outputClusters)
	require.NoError(t, err, "Output should be valid JSON")
	assert.Len(t, outputClusters, 2, "Should output 2 clusters")
	assert.Equal(t, "test-cluster-1", outputClusters[0].Name)
	assert.Equal(t, "test-cluster-2", outputClusters[1].Name)
}

func TestPrintClusterYAML(t *testing.T) {
	printTestHeader("PrintClusterYAML")
	defer printTestFooter()

	// Capture stdout
	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	// Create test data
	testClusters := []*v1.Cluster{
		{
			Name:               "test-cluster",
			MultitenancyStatus: "Active",
		},
	}

	// Call the function
	err := printClusterYAML(testClusters)
	require.NoError(t, err, "printClusterYAML should not return an error")

	// Restore stdout and capture output
	_ = w.Close()
	os.Stdout = oldStdout
	output, _ := io.ReadAll(r)

	// Since YAML output is not implemented, it should show the placeholder message
	assert.Contains(t, string(output), "yaml output to be implemented")
}

func TestPrintCluster(t *testing.T) {
	printTestHeader("PrintCluster")
	defer printTestFooter()

	// Capture stdout
	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	// Create test data
	now := time.Now()
	testClusters := []*v1.Cluster{
		{
			Name:               "test-cluster-1",
			MultitenancyStatus: "Active",
			Created:            now.Add(-24 * time.Hour).UnixNano(), // 1 day ago
		},
		{
			Name:               "test-cluster-2",
			MultitenancyStatus: "Inactive",
			Created:            now.Add(-2 * time.Hour).UnixNano(), // 2 hours ago
		},
	}

	// Create a buffer to capture tabwriter output
	// We can't easily test tabwriter output without mocking, so we'll just ensure no panic
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("printCluster panicked: %v", r)
		}
	}()

	// Call the function using a string builder to capture tabwriter output
	var buf strings.Builder
	w2 := tabwriter.NewWriter(&buf, 0, 0, 2, ' ', 0)
	printCluster(w2, testClusters, now)

	// Restore stdout
	_ = w.Close()
	os.Stdout = oldStdout
	_, _ = io.ReadAll(r)

	// Display the actual output in the terminal
	output := buf.String()
	fmt.Printf("\n📋 Actual tabwriter output:\n%s\n", output)

	// Basic checks - verify the tabwriter output was generated
	assert.Contains(t, output, "NAME", "Should contain NAME header")
	assert.Contains(t, output, "STATUS", "Should contain STATUS header")
	assert.Contains(t, output, "AGE", "Should contain AGE header")
	assert.Contains(t, output, "test-cluster-1", "Should contain first cluster name")
	assert.Contains(t, output, "test-cluster-2", "Should contain second cluster name")
}

func TestPrintClusterWide(t *testing.T) {
	printTestHeader("PrintClusterWide")
	defer printTestFooter()

	// Capture stdout
	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	// Create test data with node information
	now := time.Now()
	testClusters := []*v1.Cluster{
		{
			Name:               "test-cluster-1",
			MultitenancyStatus: "Active",
			Uuid:               "uuid-1",
			Created:            now.Add(-24 * time.Hour).UnixNano(),
			Stats: &v1.ClusterStats{
				LatencyFromControlplane: 100000000, // 100ms in nanoseconds
			},
			NodeWide: map[string]*v1.NodeStatusWide{
				"node1": {KubeletVersion: "v1.20.0"},
				"node2": {KubeletVersion: "v1.20.0"},
			},
			Addr: []*v1.ClusterAddr{
				{Url: "https://cluster1.example.com"},
			},
		},
		{
			Name:               "test-cluster-2",
			MultitenancyStatus: "Inactive",
			Uuid:               "uuid-2",
			Created:            now.Add(-2 * time.Hour).UnixNano(),
			Stats: &v1.ClusterStats{
				LatencyFromControlplane: 200000000, // 200ms in nanoseconds
			},
			NodeWide: map[string]*v1.NodeStatusWide{
				"node1": {KubeletVersion: "v1.20.0"},
				"node2": {KubeletVersion: "v1.21.0"}, // Different version to test skew
			},
			Addr: []*v1.ClusterAddr{
				{Url: "https://cluster2.example.com"},
			},
		},
	}

	// Call the function using a string builder to capture tabwriter output
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("printClusterWide panicked: %v", r)
		}
	}()
	var buf strings.Builder
	w2 := tabwriter.NewWriter(&buf, 0, 0, 2, ' ', 0)
	printClusterWide(w2, testClusters, now)

	// Restore stdout
	_ = w.Close()
	os.Stdout = oldStdout
	_, _ = io.ReadAll(r)

	// Display the actual output in the terminal
	output := buf.String()
	fmt.Printf("\n📋 Actual wide format output:\n%s\n", output)

	// Basic checks
	assert.Contains(t, output, "NAME", "Should contain NAME header")
	assert.Contains(t, output, "STATUS", "Should contain STATUS header")
	assert.Contains(t, output, "SKEW-STATUS", "Should contain SKEW-STATUS header")
	assert.Contains(t, output, "VERSIONS(NODE COUNT)", "Should contain VERSIONS header")
	assert.Contains(t, output, "test-cluster-1", "Should contain first cluster name")
	assert.Contains(t, output, "test-cluster-2", "Should contain second cluster name")
}

// Helper function to create a test cobra command
func createTestGetClustersCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "get-clusters",
		Short: "Get clusters",
		RunE:  CmdGetClusters,
	}
	cmd.Flags().String("output", "", "Output format (json, yaml, wide)")
	return cmd
}

// TestGetClustersCommandFlags tests the command flag parsing
func TestGetClustersCommandFlags(t *testing.T) {
	printTestHeader("GetClustersCommandFlags")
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
			cmd := createTestGetClustersCommand()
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

// TestNanosToTime tests the time conversion utility function
func TestNanosToTime(t *testing.T) {
	printTestHeader("NanosToTime")
	defer printTestFooter()

	tests := []struct {
		name     string
		nanos    int64
		expected time.Time
	}{
		{
			name:     "Zero nanoseconds",
			nanos:    0,
			expected: time.Unix(0, 0),
		},
		{
			name:     "Unix epoch",
			nanos:    1000000000, // 1 second in nanoseconds
			expected: time.Unix(0, 1000000000),
		},
		{
			name:     "Current time approximation",
			nanos:    time.Now().UnixNano(),
			expected: time.Unix(0, time.Now().UnixNano()),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := nanosToTime(tt.nanos)
			// For current time test, we allow some difference due to execution time
			if tt.name == "Current time approximation" {
				assert.WithinDuration(t, tt.expected, result, time.Second, "Time conversion should be close")
			} else {
				assert.Equal(t, tt.expected, result, "Time conversion mismatch")
			}
		})
	}
}

// TestVersionSkewIntegration tests the integration of version skew detection with formatting
func TestVersionSkewIntegration(t *testing.T) {
	printTestHeader("VersionSkewIntegration")
	defer printTestFooter()

	versions := []string{"v1.20.0", "v1.21.0", "v1.20.0", "v1.22.0", "v1.21.0"}

	hasSkew, counts := CheckVersionSkew(versions)
	assert.True(t, hasSkew, "Should detect version skew")

	formatted := formatVersionCounts(counts)

	// Check that all versions are represented
	assert.Contains(t, formatted, "v1.20.0 (2)", "Should show v1.20.0 with count 2")
	assert.Contains(t, formatted, "v1.21.0 (2)", "Should show v1.21.0 with count 2")
	assert.Contains(t, formatted, "v1.22.0 (1)", "Should show v1.22.0 with count 1")

	// Check that it's properly formatted with commas
	parts := strings.Split(formatted, ", ")
	assert.Len(t, parts, 3, "Should have 3 version parts")
}

// TestClusterOutputDemo demonstrates the actual output format
func TestClusterOutputDemo(t *testing.T) {
	printTestHeader("ClusterOutputDemo - Shows actual cluster output formats")
	defer printTestFooter()

	// Create realistic test data
	now := time.Now()
	testClusters := []*v1.Cluster{
		{
			Name:               "production-cluster",
			MultitenancyStatus: "Active",
			Uuid:               "f47ac10b-58cc-4372-a567-0e02b2c3d479",
			Created:            now.Add(-72 * time.Hour).UnixNano(), // 3 days ago
			Stats: &v1.ClusterStats{
				LatencyFromControlplane: uint64(50000000), // 50ms in nanoseconds - explicit uint64
				CurrentStatus:           "OK",
				LastContact:             uint64(now.Add(-5 * time.Minute).UnixNano()),
			},
			NodeWide: map[string]*v1.NodeStatusWide{
				"node1": {
					KubeletVersion: "v1.28.0",
					Name:           "prod-node-1",
					Ready:          true,
				},
				"node2": {
					KubeletVersion: "v1.28.0",
					Name:           "prod-node-2",
					Ready:          true,
				},
				"node3": {
					KubeletVersion: "v1.28.1", // Slight version skew
					Name:           "prod-node-3",
					Ready:          true,
				},
			},
			Addr: []*v1.ClusterAddr{
				{Url: "https://prod-k8s.company.com:6443"},
			},
		},
		{
			Name:               "staging-cluster",
			MultitenancyStatus: "Active",
			Uuid:               "a1b2c3d4-e5f6-7890-abcd-ef1234567890",
			Created:            now.Add(-168 * time.Hour).UnixNano(), // 1 week ago
			Stats: &v1.ClusterStats{
				LatencyFromControlplane: uint64(25000000), // 25ms in nanoseconds - explicit uint64
				CurrentStatus:           "OK",
				LastContact:             uint64(now.Add(-2 * time.Minute).UnixNano()),
			},
			NodeWide: map[string]*v1.NodeStatusWide{
				"node1": {
					KubeletVersion: "v1.29.0",
					Name:           "staging-node-1",
					Ready:          true,
				},
				"node2": {
					KubeletVersion: "v1.29.0",
					Name:           "staging-node-2",
					Ready:          true,
				},
			},
			Addr: []*v1.ClusterAddr{
				{Url: "https://staging-k8s.company.com:6443"},
			},
		},
		{
			Name:               "dev-cluster",
			MultitenancyStatus: "Inactive",
			Uuid:               "12345678-90ab-cdef-1234-567890abcdef",
			Created:            now.Add(-24 * time.Hour).UnixNano(), // 1 day ago
			Stats: &v1.ClusterStats{
				LatencyFromControlplane: uint64(100000000), // 100ms in nanoseconds - explicit uint64
				CurrentStatus:           "ERROR",           // Different status for testing
				LastContact:             uint64(now.Add(-30 * time.Minute).UnixNano()),
			},
			NodeWide: map[string]*v1.NodeStatusWide{
				"node1": {
					KubeletVersion: "v1.30.0",
					Name:           "dev-node-1",
					Ready:          false, // Node not ready for testing
				},
			},
			Addr: []*v1.ClusterAddr{
				{Url: "https://dev-k8s.company.com:6443"},
			},
		},
	}

	fmt.Println("\n" + strings.Repeat("=", 80))
	fmt.Println("🖥️  STANDARD FORMAT OUTPUT:")
	fmt.Println(strings.Repeat("=", 80))

	var standardBuf strings.Builder
	standardWriter := tabwriter.NewWriter(&standardBuf, 0, 0, 2, ' ', 0)
	printCluster(standardWriter, testClusters, now)
	fmt.Print(standardBuf.String())

	fmt.Println("\n" + strings.Repeat("=", 80))
	fmt.Println("🔍 WIDE FORMAT OUTPUT:")
	fmt.Println(strings.Repeat("=", 80))

	var wideBuf strings.Builder
	wideWriter := tabwriter.NewWriter(&wideBuf, 0, 0, 2, ' ', 0)
	printClusterWide(wideWriter, testClusters, now)
	fmt.Print(wideBuf.String())

	fmt.Println("\n" + strings.Repeat("=", 80))
	fmt.Println("📋 JSON FORMAT OUTPUT:")
	fmt.Println(strings.Repeat("=", 80))

	_ = printClusterJSON(testClusters)

	fmt.Println("\n" + strings.Repeat("=", 80))
	fmt.Println("📄 YAML FORMAT OUTPUT:")
	fmt.Println(strings.Repeat("=", 80))

	_ = printClusterYAML(testClusters)

	fmt.Println(strings.Repeat("=", 80))

	// This test always passes - it's just for demonstration
	assert.True(t, true, "Demo test always passes")
}

// TestCmdGetClustersFlags tests the command creation and flag validation
func TestCmdGetClustersFlags(t *testing.T) {
	printTestHeader("CmdGetClustersFlags")
	defer printTestFooter()

	cmd := &cobra.Command{
		Use:   "get-clusters",
		Short: "Get clusters",
		RunE:  CmdGetClusters,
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
} // BenchmarkCheckVersionSkew benchmarks the version skew detection function
func BenchmarkCheckVersionSkew(b *testing.B) {
	versions := []string{"v1.20.0", "v1.21.0", "v1.20.0", "v1.22.0", "v1.21.0", "v1.20.0"}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = CheckVersionSkew(versions)
	}
}

// BenchmarkFormatVersionCounts benchmarks the version count formatting function
func BenchmarkFormatVersionCounts(b *testing.B) {
	counts := map[string]int{
		"v1.20.0": 3,
		"v1.21.0": 2,
		"v1.22.0": 1,
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = formatVersionCounts(counts)
	}
}
