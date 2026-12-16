// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/myriplane/config"
	vcspec "github.com/myriplane/pkg/apispec/v1/vc"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.izuma.io/conftagz"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
)

type mockVCServiceServer struct {
	vcspec.UnimplementedVirtualClusterServiceServer
	t           *testing.T
	validateReq func(*vcspec.UpdateVCNPRequest) error
	shouldError bool
	// optional: allow tests to inject custom batch results
	results []*vcspec.RequestStatusTuple
}

func (m *mockVCServiceServer) UpdateVirtualClusterNetworkPolicy(ctx context.Context, req *vcspec.UpdateVCNPRequest) (*vcspec.UpdateVCNPResponse, error) {
	if m.validateReq != nil {
		if err := m.validateReq(req); err != nil {
			return nil, err
		}
	}
	if m.shouldError {
		return nil, status.Error(codes.Internal, "mock error")
	}
	// Always return Results array (server always returns Results now)
	// If results are explicitly set by test (even if empty), use them
	if m.results != nil {
		return &vcspec.UpdateVCNPResponse{Status: "queued", Results: m.results}, nil
	}
	// Generate response based on request
	numVCs := len(req.GetVcIds())
	if numVCs == 0 && (req.GetTenantName() != "" || req.GetTenantUuid() != "") {
		numVCs = 3 // Default for tenant tests
	}
	if numVCs == 0 {
		numVCs = 1 // Default for single VC (when vc_ids is set but not tenant)
	}
	def := make([]*vcspec.RequestStatusTuple, numVCs)
	for i := range def {
		def[i] = &vcspec.RequestStatusTuple{ReqId: fmt.Sprintf("task-%d", i+1), Status: "submitted"}
	}
	return &vcspec.UpdateVCNPResponse{Status: "queued", Results: def}, nil
}

type mockVCServiceServerNoTask struct {
	vcspec.UnimplementedVirtualClusterServiceServer
}

func (m *mockVCServiceServerNoTask) UpdateVirtualClusterNetworkPolicy(ctx context.Context, req *vcspec.UpdateVCNPRequest) (*vcspec.UpdateVCNPResponse, error) {
	// Return Results array with empty ReqId
	return &vcspec.UpdateVCNPResponse{
		Status: "queued",
		Results: []*vcspec.RequestStatusTuple{
			{ReqId: "", Status: "submitted"},
		},
	}, nil
}

func setupModifyVCNPTestConfig(t *testing.T) (*config.CtlConfig, *config.CtlRunOpts) {
	t.Helper()

	tmpDir, err := os.MkdirTemp("", "modify-vcnp-*")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(tmpDir) })

	cfgPath := filepath.Join(tmpDir, "config.yaml")
	orig := config.GetCtlConfigFiles().ConfPath
	t.Cleanup(func() { config.GetCtlConfigFiles().ConfPath = orig })
	config.GetCtlConfigFiles().ConfPath = cfgPath

	root := &cobra.Command{Use: "root"}
	// register to satisfy conftagz usage in some code paths
	conftagz.RegisterCobraCmd("root", root)

	conf := &config.CtlConfig{
		APIUrl:             "https://test.invalid", // will overwrite per-test
		InsecureSkipVerify: true,
		Debug:              true,
		TokenAdmin:         "admin-token",
		Auths: []config.ProviderLogin{{
			Provider:  "keycloak",
			LoginType: "password",
			Token:     "user-token",
			UserName:  "test-user",
		}},
	}

	// write minimal config file and process
	require.NoError(t, os.MkdirAll(filepath.Dir(cfgPath), 0755))
	// Process functions read file internally; emulate existing helpers
	// by serializing via yaml is used elsewhere; reuse config helpers directly
	require.NoError(t, os.WriteFile(cfgPath, []byte("apiUrl: https://test.invalid\ninsecureSkipVerify: true\ndebug: true\n"), 0644))

	require.NoError(t, config.PreProcessCtlConfigFiles())
	require.NoError(t, config.PreProcessCtlConfig())
	require.NoError(t, config.ProcessCtlConfig())

	// set the global config struct
	*config.GetCtlConfig() = *conf

	run := &config.CtlRunOpts{Timeout: 5, GrpcIfPossible: true}
	*config.GetCtlRuntimeConfig() = *run
	return conf, run
}

func startMockVCGRPCServer(t *testing.T, srv *mockVCServiceServer) (string, func()) {
	cert, err := generateTestCertificate()
	require.NoError(t, err)
	register := func(g *grpc.Server) { vcspec.RegisterVirtualClusterServiceServer(g, srv) }
	// Use HTTPS prefix so CtlBaseURL() returns https://host:port for TLS conn
	return SetupGRPCTestServer(t, cert, register, true)
}

func TestCmdModifyVCNP_Success_WithYAML(t *testing.T) {
	printTestHeader("CmdModifyVCNP_Success_WithYAML")
	defer printTestFooter()

	conf, _ := setupModifyVCNPTestConfig(t)

	server := &mockVCServiceServer{t: t, validateReq: func(req *vcspec.UpdateVCNPRequest) error {
		// For single VC, only vc_ids is set (server processes vc_ids first)
		assert.Equal(t, 1, len(req.GetVcIds()), "vc_ids should contain one element for single VC")
		assert.Equal(t, "cluster123.vcA", req.GetVcIds()[0])
		assert.Contains(t, req.GetNewPolicy(), "kind:")
		assert.False(t, req.GetRestrictTenantTraffic())
		return nil
	}}
	url, cleanup := startMockVCGRPCServer(t, server)
	defer cleanup()

	conf.APIUrl = url
	*config.GetCtlConfig() = *conf

	tmpDir := t.TempDir()
	yamlPath := filepath.Join(tmpDir, "policy.yaml")
	require.NoError(t, os.WriteFile(yamlPath, []byte("kind: CCNP\napiVersion: v1\n"), 0644))

	// capture stdout
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	vcIdFlag = "cluster123.vcA"
	adminFlag = false
	restrictTenantTraffic = false

	cmd := &cobra.Command{}
	err := CmdModifyVCNP(cmd, []string{"vcnp-policy", yamlPath})

	_ = w.Close()
	os.Stdout = old
	outb, _ := io.ReadAll(r)

	assert.NoError(t, err)
	output := string(outb)
	assert.Contains(t, output, "VC cluster123.vcA: Request ID:")
	assert.Contains(t, output, "Queued modify-vcnp for 1 VC(s)")
	assert.Contains(t, output, "1/1 submissions succeeded")
}

func TestCmdModifyVCNP_Success_RestrictWithoutYAML(t *testing.T) {
	printTestHeader("CmdModifyVCNP_Success_RestrictWithoutYAML")
	defer printTestFooter()

	conf, _ := setupModifyVCNPTestConfig(t)

	server := &mockVCServiceServer{t: t, validateReq: func(req *vcspec.UpdateVCNPRequest) error {
		// For single VC, only vc_ids is set
		assert.Equal(t, 1, len(req.GetVcIds()))
		assert.Equal(t, "clusterX.vcB", req.GetVcIds()[0])
		assert.Equal(t, "", req.GetNewPolicy())
		assert.True(t, req.GetRestrictTenantTraffic())
		return nil
	}}
	url, cleanup := startMockVCGRPCServer(t, server)
	defer cleanup()

	conf.APIUrl = url
	*config.GetCtlConfig() = *conf

	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	vcIdFlag = "clusterX.vcB"
	adminFlag = true // ensure this path toggles runtime admin flag
	restrictTenantTraffic = true

	cmd := &cobra.Command{}
	err := CmdModifyVCNP(cmd, []string{})

	_ = w.Close()
	os.Stdout = old
	outb, _ := io.ReadAll(r)

	assert.NoError(t, err)
	output := string(outb)
	assert.Contains(t, output, "VC clusterX.vcB: Request ID:")
	assert.Contains(t, output, "Queued modify-vcnp for 1 VC(s)")
	assert.Contains(t, output, "1/1 submissions succeeded")
}

func TestCmdModifyVCNP_Success_RestrictWithYAML(t *testing.T) {
	printTestHeader("CmdModifyVCNP_Success_RestrictWithYAML")
	defer printTestFooter()

	conf, _ := setupModifyVCNPTestConfig(t)

	server := &mockVCServiceServer{t: t, validateReq: func(req *vcspec.UpdateVCNPRequest) error {
		// For single VC, only vc_ids is set
		assert.Equal(t, 1, len(req.GetVcIds()))
		assert.Equal(t, "clusterY.vcC", req.GetVcIds()[0])
		assert.Contains(t, req.GetNewPolicy(), "apiVersion:")
		assert.True(t, req.GetRestrictTenantTraffic())
		return nil
	}}
	url, cleanup := startMockVCGRPCServer(t, server)
	defer cleanup()

	conf.APIUrl = url
	*config.GetCtlConfig() = *conf

	tmpDir := t.TempDir()
	yamlPath := filepath.Join(tmpDir, "policy.yaml")
	require.NoError(t, os.WriteFile(yamlPath, []byte("apiVersion: v1\nkind: CCNP\n"), 0644))

	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	vcIdFlag = "clusterY.vcC"
	adminFlag = false
	restrictTenantTraffic = true

	cmd := &cobra.Command{}
	err := CmdModifyVCNP(cmd, []string{"vcnp-policy", yamlPath})

	_ = w.Close()
	os.Stdout = old
	_, _ = io.ReadAll(r)

	assert.NoError(t, err)
}

func TestCmdModifyVCNP_Error_RequestFailed(t *testing.T) {
	printTestHeader("CmdModifyVCNP_Error_RequestFailed")
	defer printTestFooter()

	conf, _ := setupModifyVCNPTestConfig(t)

	server := &mockVCServiceServer{t: t, shouldError: true}
	url, cleanup := startMockVCGRPCServer(t, server)
	defer cleanup()

	conf.APIUrl = url
	*config.GetCtlConfig() = *conf

	tmpDir := t.TempDir()
	yamlPath := filepath.Join(tmpDir, "policy.yaml")
	require.NoError(t, os.WriteFile(yamlPath, []byte("kind: CCNP\n"), 0644))

	vcIdFlag = "clusterErr.vcD"
	adminFlag = false
	restrictTenantTraffic = false

	err := CmdModifyVCNP(&cobra.Command{}, []string{"vcnp-policy", yamlPath})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "request failed")
}

func TestCmdModifyVCNP_Error_GrpcConnectFailed(t *testing.T) {
	printTestHeader("CmdModifyVCNP_Error_GrpcConnectFailed")
	defer printTestFooter()

	conf, _ := setupModifyVCNPTestConfig(t)
	conf.APIUrl = "https://127.0.0.1:1"
	*config.GetCtlConfig() = *conf

	tmpDir := t.TempDir()
	yamlPath := filepath.Join(tmpDir, "policy.yaml")
	require.NoError(t, os.WriteFile(yamlPath, []byte("kind: CCNP\n"), 0644))

	vcIdFlag = "clusterBad.vcE"
	adminFlag = false
	restrictTenantTraffic = false

	err := CmdModifyVCNP(&cobra.Command{}, []string{"vcnp-policy", yamlPath})
	require.Error(t, err)
	// Depending on dial behavior, this may fail at request-time
	assert.True(t, strings.Contains(err.Error(), "grpc connect failed") || strings.Contains(err.Error(), "request failed"))
}

func TestCmdModifyVCNP_Error_CreateReqFactory(t *testing.T) {
	printTestHeader("CmdModifyVCNP_Error_CreateReqFactory")
	defer printTestFooter()

	conf, _ := setupModifyVCNPTestConfig(t)
	conf.TokenAdmin = ""
	*config.GetCtlConfig() = *conf

	vcIdFlag = "cluster.vc"
	adminFlag = true // force admin, but no token set -> factory error
	restrictTenantTraffic = true

	err := CmdModifyVCNP(&cobra.Command{}, []string{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "could not create request")
}

func TestCmdModifyVCNP_Error_GrpcConnFromMalformedURL(t *testing.T) {
	printTestHeader("CmdModifyVCNP_Error_GrpcConnFromMalformedURL")
	defer printTestFooter()

	conf, _ := setupModifyVCNPTestConfig(t)
	conf.APIUrl = "http://" // malformed: empty host; CtlBaseURL -> "http://"
	*config.GetCtlConfig() = *conf

	tmpDir := t.TempDir()
	yamlPath := filepath.Join(tmpDir, "policy.yaml")
	require.NoError(t, os.WriteFile(yamlPath, []byte("kind: CCNP\n"), 0644))

	vcIdFlag = "clusterBad2.vcF"
	adminFlag = false
	restrictTenantTraffic = false

	err := CmdModifyVCNP(&cobra.Command{}, []string{"vcnp-policy", yamlPath})
	require.Error(t, err)
	assert.True(t, strings.Contains(err.Error(), "grpc connect failed") || strings.Contains(err.Error(), "request failed"))
}

// Subprocess helpers to validate ExitWithError branches
func TestCmdModifyVCNP_Helper(t *testing.T) {
	if os.Getenv("MODIFY_VCNP_HELPER") != "1" {
		return
	}
	caseName := os.Getenv("CASE")
	switch caseName {
	case "missing-vcid":
		vcIdFlag = ""
		tenantFlag = ""
		adminFlag = false
		restrictTenantTraffic = false
		_ = CmdModifyVCNP(&cobra.Command{}, []string{})
	case "missing-yaml-no-restrict":
		vcIdFlag = "cluster.vc"
		adminFlag = false
		restrictTenantTraffic = false
		_ = CmdModifyVCNP(&cobra.Command{}, []string{"vcnp-policy"})
	case "failed-read-yaml":
		vcIdFlag = "cluster.vc"
		adminFlag = false
		restrictTenantTraffic = false
		_ = CmdModifyVCNP(&cobra.Command{}, []string{"vcnp-policy", "/nonexistent/file.yaml"})
	case "missing-apiurl":
		// minimal config setup
		_, _ = setupModifyVCNPTestConfig(t)
		cfg := config.GetCtlConfig()
		cfg.APIUrl = ""
		vcIdFlag = "cluster.vc"
		adminFlag = false
		restrictTenantTraffic = true
		_ = CmdModifyVCNP(&cobra.Command{}, []string{})
	case "tenant-with-vcid":
		tenantFlag = "name:tenant1"
		vcIdFlag = "cluster.vc"
		adminFlag = false
		restrictTenantTraffic = false
		_ = CmdModifyVCNP(&cobra.Command{}, []string{"vcnp-policy", filepath.Join(t.TempDir(), "policy.yaml")})
	}
}

// Subprocess-based exit tests below

func TestCmdModifyVCNP_Exit_MissingVCID(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run", "TestCmdModifyVCNP_Helper")
	cmd.Env = append(os.Environ(), "MODIFY_VCNP_HELPER=1", "CASE=missing-vcid")
	err := cmd.Run()
	require.Error(t, err)
}

func TestCmdModifyVCNP_Exit_MissingYAMLWithoutRestrict(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run", "TestCmdModifyVCNP_Helper")
	cmd.Env = append(os.Environ(), "MODIFY_VCNP_HELPER=1", "CASE=missing-yaml-no-restrict")
	err := cmd.Run()
	require.Error(t, err)
}

func TestCmdModifyVCNP_Exit_FailedReadYAML(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run", "TestCmdModifyVCNP_Helper")
	cmd.Env = append(os.Environ(), "MODIFY_VCNP_HELPER=1", "CASE=failed-read-yaml")
	err := cmd.Run()
	require.Error(t, err)
}

func TestCmdModifyVCNP_Exit_MissingAPIURL(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run", "TestCmdModifyVCNP_Helper")
	cmd.Env = append(os.Environ(), "MODIFY_VCNP_HELPER=1", "CASE=missing-apiurl")
	err := cmd.Run()
	require.Error(t, err)
}

func TestCmdModifyVCNP_Success_NoTaskID(t *testing.T) {
	printTestHeader("CmdModifyVCNP_Success_NoTaskID")
	defer printTestFooter()

	conf, _ := setupModifyVCNPTestConfig(t)

	server := &mockVCServiceServerNoTask{}
	cert, err := generateTestCertificate()
	require.NoError(t, err)
	register := func(g *grpc.Server) { vcspec.RegisterVirtualClusterServiceServer(g, server) }
	url, cleanup := SetupGRPCTestServer(t, cert, register, true)
	defer cleanup()

	conf.APIUrl = url
	*config.GetCtlConfig() = *conf

	tmpDir := t.TempDir()
	yamlPath := filepath.Join(tmpDir, "policy.yaml")
	require.NoError(t, os.WriteFile(yamlPath, []byte("kind: CCNP\n"), 0644))

	// capture stdout
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	vcIdFlag = "clusterNoTask.vc"
	adminFlag = false
	restrictTenantTraffic = false

	err = CmdModifyVCNP(&cobra.Command{}, []string{"vcnp-policy", yamlPath})
	_ = w.Close()
	os.Stdout = old
	out, _ := io.ReadAll(r)

	assert.NoError(t, err)
	output := string(out)
	// With Results array, even empty ReqId will show "VC ...: " format
	assert.Contains(t, output, "VC")
}

// startMockVCGRPCServer helper function already exists above

// Test tenant-wide VCNP application by tenant name
func TestCmdModifyVCNP_TenantByName_Success(t *testing.T) {
	printTestHeader("CmdModifyVCNP_TenantByName_Success")
	defer printTestFooter()

	conf, _ := setupModifyVCNPTestConfig(t)

	// Setup mock VC service to validate tenant_name is passed and return batch results
	vcServer := &mockVCServiceServer{
		t: t,
		validateReq: func(req *vcspec.UpdateVCNPRequest) error {
			// Validate that tenant_name is set
			assert.Equal(t, "test-tenant", req.GetTenantName(), "tenant_name should be set")
			assert.Equal(t, "", req.GetTenantUuid(), "tenant_uuid should not be set")
			assert.Equal(t, 0, len(req.GetVcIds()), "vc_ids should not be set for tenant mode")
			assert.Contains(t, req.GetNewPolicy(), "kind:")
			assert.False(t, req.GetRestrictTenantTraffic())
			return nil
		},
		// Return batch results
		results: []*vcspec.RequestStatusTuple{
			{ReqId: "task-1", Status: "submitted"},
			{ReqId: "task-2", Status: "submitted"},
			{ReqId: "task-3", Status: "submitted"},
		},
	}

	url, cleanup := startMockVCGRPCServer(t, vcServer)
	defer cleanup()

	conf.APIUrl = url
	*config.GetCtlConfig() = *conf

	tmpDir := t.TempDir()
	yamlPath := filepath.Join(tmpDir, "policy.yaml")
	require.NoError(t, os.WriteFile(yamlPath, []byte("kind: CCNP\napiVersion: v1\n"), 0644))

	// capture stdout
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	tenantFlag = "name:test-tenant"
	vcIdFlag = ""
	adminFlag = false
	restrictTenantTraffic = false

	cmd := &cobra.Command{}
	err := CmdModifyVCNP(cmd, []string{"vcnp-policy", yamlPath})

	_ = w.Close()
	os.Stdout = old
	outb, _ := io.ReadAll(r)

	assert.NoError(t, err)
	output := string(outb)
	assert.Contains(t, output, "Queued modify-vcnp for tenant")
	assert.Contains(t, output, "3/3 submissions succeeded")
}

// Test tenant-wide VCNP application by tenant UUID
func TestCmdModifyVCNP_TenantByUUID_Success(t *testing.T) {
	printTestHeader("CmdModifyVCNP_TenantByUUID_Success")
	defer printTestFooter()

	conf, _ := setupModifyVCNPTestConfig(t)

	vcServer := &mockVCServiceServer{
		t: t,
		validateReq: func(req *vcspec.UpdateVCNPRequest) error {
			// Validate that tenant_uuid is set
			assert.Equal(t, "tenant-uuid-123", req.GetTenantUuid(), "tenant_uuid should be set")
			assert.Equal(t, "", req.GetTenantName(), "tenant_name should not be set")
			assert.Equal(t, 0, len(req.GetVcIds()), "vc_ids should not be set for tenant mode")
			return nil
		},
		// Return batch results
		results: []*vcspec.RequestStatusTuple{
			{ReqId: "task-1", Status: "submitted"},
			{ReqId: "task-2", Status: "submitted"},
		},
	}

	url, cleanup := startMockVCGRPCServer(t, vcServer)
	defer cleanup()

	conf.APIUrl = url
	*config.GetCtlConfig() = *conf

	tmpDir := t.TempDir()
	yamlPath := filepath.Join(tmpDir, "policy.yaml")
	require.NoError(t, os.WriteFile(yamlPath, []byte("kind: CCNP\n"), 0644))

	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	tenantFlag = "id:tenant-uuid-123"
	vcIdFlag = ""
	adminFlag = false
	restrictTenantTraffic = false

	err := CmdModifyVCNP(&cobra.Command{}, []string{"vcnp-policy", yamlPath})

	_ = w.Close()
	os.Stdout = old
	outb, _ := io.ReadAll(r)

	assert.NoError(t, err)
	output := string(outb)
	assert.Contains(t, output, "Queued modify-vcnp for tenant")
	assert.Contains(t, output, "2/2 submissions succeeded")
}

// Test tenant-wide VCNP where all submissions fail -> triggers "no submissions succeeded"
func TestCmdModifyVCNP_Tenant_AllFailedSubmissions(t *testing.T) {
	printTestHeader("CmdModifyVCNP_Tenant_AllFailedSubmissions")
	defer printTestFooter()

	conf, _ := setupModifyVCNPTestConfig(t)

	// VC server returns non-submitted statuses with empty ReqId to hit else-print branch
	vcServer := &mockVCServiceServer{
		t: t,
		results: []*vcspec.RequestStatusTuple{
			{ReqId: "", Status: "failed"},
			{ReqId: "", Status: "vc not found"},
		},
	}

	url, cleanup := startMockVCGRPCServer(t, vcServer)
	defer cleanup()

	conf.APIUrl = url
	*config.GetCtlConfig() = *conf

	tmpDir := t.TempDir()
	yamlPath := filepath.Join(tmpDir, "policy.yaml")
	require.NoError(t, os.WriteFile(yamlPath, []byte("kind: CCNP\n"), 0644))

	tenantFlag = "name:allfailed"
	vcIdFlag = ""
	adminFlag = false
	restrictTenantTraffic = false

	err := CmdModifyVCNP(&cobra.Command{}, []string{"vcnp-policy", yamlPath})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no submissions succeeded")
}

// Test that invalid tenant format returns an error
func TestCmdModifyVCNP_Tenant_InvalidFormat(t *testing.T) {
	printTestHeader("CmdModifyVCNP_Tenant_InvalidFormat")
	defer printTestFooter()

	conf, _ := setupModifyVCNPTestConfig(t)

	vcServer := &mockVCServiceServer{t: t}
	url, cleanup := startMockVCGRPCServer(t, vcServer)
	defer cleanup()

	conf.APIUrl = url
	*config.GetCtlConfig() = *conf

	tmpDir := t.TempDir()
	yamlPath := filepath.Join(tmpDir, "policy.yaml")
	require.NoError(t, os.WriteFile(yamlPath, []byte("kind: CCNP\n"), 0644))

	tenantFlag = "invalid-format-without-colon"
	vcIdFlag = ""
	adminFlag = false
	restrictTenantTraffic = false

	err := CmdModifyVCNP(&cobra.Command{}, []string{"vcnp-policy", yamlPath})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid tenant format")
}

// Unit test for readPolicyData: restrict=true but args do not start with vcnp-policy -> ignored
func TestReadPolicyData_Restrict_IgnoresNonPolicyArgs(t *testing.T) {
	data, err := readPolicyData([]string{"not-policy", "foo.yaml"}, true)
	assert.NoError(t, err)
	assert.Nil(t, data)
}

// Test tenant with no VCs (server returns empty results)
func TestCmdModifyVCNP_Tenant_EmptyResult(t *testing.T) {
	printTestHeader("CmdModifyVCNP_Tenant_EmptyResult")
	defer printTestFooter()

	conf, _ := setupModifyVCNPTestConfig(t)

	vcServer := &mockVCServiceServer{
		t: t,
		// Return empty results (tenant has no VCs)
		results: []*vcspec.RequestStatusTuple{},
	}

	url, cleanup := startMockVCGRPCServer(t, vcServer)
	defer cleanup()

	conf.APIUrl = url
	*config.GetCtlConfig() = *conf

	tmpDir := t.TempDir()
	yamlPath := filepath.Join(tmpDir, "policy.yaml")
	require.NoError(t, os.WriteFile(yamlPath, []byte("kind: CCNP\n"), 0644))

	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	tenantFlag = "name:empty-tenant"
	vcIdFlag = ""
	adminFlag = false
	restrictTenantTraffic = false

	err := CmdModifyVCNP(&cobra.Command{}, []string{"vcnp-policy", yamlPath})

	_ = w.Close()
	os.Stdout = old
	outb, _ := io.ReadAll(r)

	assert.NoError(t, err)
	output := string(outb)
	assert.Contains(t, output, "0/0 submissions succeeded")
}

// Test server-side tenant discovery error
func TestCmdModifyVCNP_Tenant_DiscoveryError(t *testing.T) {
	printTestHeader("CmdModifyVCNP_Tenant_DiscoveryError")
	defer printTestFooter()

	conf, _ := setupModifyVCNPTestConfig(t)

	// Mock server returns error status for tenant discovery failure
	vcServer := &mockVCServiceServer{
		t: t,
		validateReq: func(req *vcspec.UpdateVCNPRequest) error {
			// Return an error response by returning grpc error
			return status.Error(codes.NotFound, "tenant not found")
		},
	}

	url, cleanup := startMockVCGRPCServer(t, vcServer)
	defer cleanup()

	conf.APIUrl = url
	*config.GetCtlConfig() = *conf

	tmpDir := t.TempDir()
	yamlPath := filepath.Join(tmpDir, "policy.yaml")
	require.NoError(t, os.WriteFile(yamlPath, []byte("kind: CCNP\n"), 0644))

	tenantFlag = "name:error-tenant"
	vcIdFlag = ""
	adminFlag = false
	restrictTenantTraffic = false

	err := CmdModifyVCNP(&cobra.Command{}, []string{"vcnp-policy", yamlPath})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "request failed")
}

// Test validation: tenant flag with vc-id
func TestCmdModifyVCNP_Tenant_ValidationWithVCID(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run", "TestCmdModifyVCNP_Helper")
	cmd.Env = append(os.Environ(), "MODIFY_VCNP_HELPER=1", "CASE=tenant-with-vcid")
	err := cmd.Run()
	require.Error(t, err)
}

// Test tenant-wide VCNP with partial success (some VCs succeed, some fail)
func TestCmdModifyVCNP_Tenant_PartialSuccess(t *testing.T) {
	printTestHeader("CmdModifyVCNP_Tenant_PartialSuccess")
	defer printTestFooter()

	conf, _ := setupModifyVCNPTestConfig(t)

	// VC server returns mixed results: 2 succeed, 1 fails
	vcServer := &mockVCServiceServer{
		t: t,
		results: []*vcspec.RequestStatusTuple{
			{ReqId: "task-1", Status: "submitted"},
			{ReqId: "", Status: "failed"},
			{ReqId: "task-3", Status: "submitted"},
		},
	}

	url, cleanup := startMockVCGRPCServer(t, vcServer)
	defer cleanup()

	conf.APIUrl = url
	*config.GetCtlConfig() = *conf

	tmpDir := t.TempDir()
	yamlPath := filepath.Join(tmpDir, "policy.yaml")
	require.NoError(t, os.WriteFile(yamlPath, []byte("kind: CCNP\n"), 0644))

	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	tenantFlag = "name:partial-tenant"
	vcIdFlag = ""
	adminFlag = false
	restrictTenantTraffic = false

	err := CmdModifyVCNP(&cobra.Command{}, []string{"vcnp-policy", yamlPath})

	_ = w.Close()
	os.Stdout = old
	outb, _ := io.ReadAll(r)

	assert.NoError(t, err) // Should succeed even with partial success
	output := string(outb)
	// Check that we have the expected statuses
	assert.Contains(t, output, "Request ID: task-1")
	assert.Contains(t, output, "failed")
	assert.Contains(t, output, "Request ID: task-3")
	// Verify the summary shows 2/3 succeeded
	assert.Contains(t, output, "2/3 submissions succeeded")
}

// Test single VC ensures VcId is set for backward compatibility
func TestCmdModifyVCNP_SingleVC_SetsVcId(t *testing.T) {
	printTestHeader("CmdModifyVCNP_SingleVC_SetsVcId")
	defer printTestFooter()

	conf, _ := setupModifyVCNPTestConfig(t)

	server := &mockVCServiceServer{
		t: t,
		validateReq: func(req *vcspec.UpdateVCNPRequest) error {
			// For single VC, only VcIds is set (server processes vc_ids first)
			assert.Equal(t, 1, len(req.GetVcIds()), "VcIds should contain one element")
			assert.Equal(t, "single.vc", req.GetVcIds()[0], "VcIds[0] should match the VC ID")
			return nil
		},
	}
	url, cleanup := startMockVCGRPCServer(t, server)
	defer cleanup()

	conf.APIUrl = url
	*config.GetCtlConfig() = *conf

	tmpDir := t.TempDir()
	yamlPath := filepath.Join(tmpDir, "policy.yaml")
	require.NoError(t, os.WriteFile(yamlPath, []byte("kind: CCNP\n"), 0644))

	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	vcIdFlag = "single.vc"
	tenantFlag = ""
	adminFlag = false
	restrictTenantTraffic = false

	err := CmdModifyVCNP(&cobra.Command{}, []string{"vcnp-policy", yamlPath})

	_ = w.Close()
	os.Stdout = old
	_, _ = io.ReadAll(r)

	assert.NoError(t, err)
}

// Test comma-separated VC IDs
func TestCmdModifyVCNP_CommaSeparatedVCs_Success(t *testing.T) {
	printTestHeader("CmdModifyVCNP_CommaSeparatedVCs_Success")
	defer printTestFooter()

	conf, _ := setupModifyVCNPTestConfig(t)

	// Setup mock VC service to validate multiple VC IDs
	vcServer := &mockVCServiceServer{
		t: t,
		validateReq: func(req *vcspec.UpdateVCNPRequest) error {
			// Should have 3 VC IDs from comma-separated input
			assert.Equal(t, 3, len(req.GetVcIds()), "should have 3 VC IDs")
			assert.Contains(t, req.GetVcIds(), "cluster1.vc1")
			assert.Contains(t, req.GetVcIds(), "cluster1.vc2")
			assert.Contains(t, req.GetVcIds(), "cluster2.vc3")
			assert.Contains(t, req.GetNewPolicy(), "kind:")
			return nil
		},
		// Return batch results
		results: []*vcspec.RequestStatusTuple{
			{ReqId: "task-1", Status: "submitted"},
			{ReqId: "task-2", Status: "submitted"},
			{ReqId: "task-3", Status: "submitted"},
		},
	}

	url, cleanup := startMockVCGRPCServer(t, vcServer)
	defer cleanup()

	conf.APIUrl = url
	*config.GetCtlConfig() = *conf

	tmpDir := t.TempDir()
	yamlPath := filepath.Join(tmpDir, "policy.yaml")
	require.NoError(t, os.WriteFile(yamlPath, []byte("kind: CCNP\napiVersion: v1\n"), 0644))

	// capture stdout
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	vcIdFlag = "cluster1.vc1,cluster1.vc2,cluster2.vc3"
	tenantFlag = ""
	adminFlag = false
	restrictTenantTraffic = false

	cmd := &cobra.Command{}
	err := CmdModifyVCNP(cmd, []string{"vcnp-policy", yamlPath})

	_ = w.Close()
	os.Stdout = old
	outb, _ := io.ReadAll(r)

	assert.NoError(t, err)
	output := string(outb)
	assert.Contains(t, output, "VC cluster1.vc1: Request ID:")
	assert.Contains(t, output, "VC cluster1.vc2: Request ID:")
	assert.Contains(t, output, "VC cluster2.vc3: Request ID:")
	assert.Contains(t, output, "Queued modify-vcnp for 3 VC(s)")
	assert.Contains(t, output, "3/3 submissions succeeded")
}

// Test comma-separated VC IDs with whitespace
func TestCmdModifyVCNP_CommaSeparatedVCs_WithWhitespace(t *testing.T) {
	printTestHeader("CmdModifyVCNP_CommaSeparatedVCs_WithWhitespace")
	defer printTestFooter()

	conf, _ := setupModifyVCNPTestConfig(t)

	vcServer := &mockVCServiceServer{
		t: t,
		validateReq: func(req *vcspec.UpdateVCNPRequest) error {
			// Should have 2 VC IDs after trimming whitespace
			assert.Equal(t, 2, len(req.GetVcIds()))
			assert.Contains(t, req.GetVcIds(), "vc1")
			assert.Contains(t, req.GetVcIds(), "vc2")
			return nil
		},
		results: []*vcspec.RequestStatusTuple{
			{ReqId: "task-1", Status: "submitted"},
			{ReqId: "task-2", Status: "submitted"},
		},
	}

	url, cleanup := startMockVCGRPCServer(t, vcServer)
	defer cleanup()

	conf.APIUrl = url
	*config.GetCtlConfig() = *conf

	tmpDir := t.TempDir()
	yamlPath := filepath.Join(tmpDir, "policy.yaml")
	require.NoError(t, os.WriteFile(yamlPath, []byte("kind: CCNP\n"), 0644))

	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	vcIdFlag = " vc1 , vc2 "
	tenantFlag = ""
	adminFlag = false
	restrictTenantTraffic = false

	err := CmdModifyVCNP(&cobra.Command{}, []string{"vcnp-policy", yamlPath})

	_ = w.Close()
	os.Stdout = old
	_, _ = io.ReadAll(r)

	assert.NoError(t, err)
}

// Test HTTP/REST path for single VC
func TestCmdModifyVCNP_HTTPSingleVC_Success(t *testing.T) {
	printTestHeader("CmdModifyVCNP_HTTPSingleVC_Success")
	defer printTestFooter()

	conf, _ := setupModifyVCNPTestConfig(t)

	// Create mock HTTP server
	httpServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/virtualclusters/modify-vcnp" && r.Method == http.MethodPost {
			// Read and validate request
			var req vcspec.UpdateVCNPRequest
			body, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			err = json.Unmarshal(body, &req)
			require.NoError(t, err)

			// Validate request - only vc_ids is set
			assert.Equal(t, 1, len(req.GetVcIds()))
			assert.Equal(t, "http-vc.test", req.GetVcIds()[0])
			assert.Contains(t, req.GetNewPolicy(), "kind:")

			// Return response with Results array
			resp := &vcspec.UpdateVCNPResponse{
				Status: "queued",
				Results: []*vcspec.RequestStatusTuple{
					{ReqId: "http-task-12345", Status: "submitted"},
				},
			}
			respJSON, err := protojson.Marshal(resp)
			require.NoError(t, err)

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(respJSON)
		} else {
			http.NotFound(w, r)
		}
	}))
	defer httpServer.Close()

	conf.APIUrl = httpServer.URL
	*config.GetCtlConfig() = *conf
	config.GetCtlRuntimeConfig().GrpcIfPossible = false

	tmpDir := t.TempDir()
	yamlPath := filepath.Join(tmpDir, "policy.yaml")
	require.NoError(t, os.WriteFile(yamlPath, []byte("kind: CCNP\napiVersion: v1\n"), 0644))

	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	vcIdFlag = "http-vc.test"
	tenantFlag = ""
	adminFlag = false
	restrictTenantTraffic = false

	err := CmdModifyVCNP(&cobra.Command{}, []string{"vcnp-policy", yamlPath})

	_ = w.Close()
	os.Stdout = old
	outb, _ := io.ReadAll(r)

	assert.NoError(t, err)
	output := string(outb)
	assert.Contains(t, output, "VC http-vc.test: Request ID:")
	assert.Contains(t, output, "Queued modify-vcnp for 1 VC(s)")
	assert.Contains(t, output, "1/1 submissions succeeded")
}

// Test HTTP/REST path error handling
func TestCmdModifyVCNP_HTTPError_NonOKStatus(t *testing.T) {
	printTestHeader("CmdModifyVCNP_HTTPError_NonOKStatus")
	defer printTestFooter()

	conf, _ := setupModifyVCNPTestConfig(t)

	// Create mock HTTP server that returns error
	httpServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/virtualclusters/modify-vcnp" && r.Method == http.MethodPost {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error": "internal server error"}`))
		} else {
			http.NotFound(w, r)
		}
	}))
	defer httpServer.Close()

	conf.APIUrl = httpServer.URL
	*config.GetCtlConfig() = *conf
	config.GetCtlRuntimeConfig().GrpcIfPossible = false

	tmpDir := t.TempDir()
	yamlPath := filepath.Join(tmpDir, "policy.yaml")
	require.NoError(t, os.WriteFile(yamlPath, []byte("kind: CCNP\n"), 0644))

	vcIdFlag = "error-vc.test"
	tenantFlag = ""
	adminFlag = false
	restrictTenantTraffic = false

	err := CmdModifyVCNP(&cobra.Command{}, []string{"vcnp-policy", yamlPath})
	require.Error(t, err)
	// The error may come from request factory or our code
	assert.True(t, strings.Contains(err.Error(), "error on request") || strings.Contains(err.Error(), "request failed"))
}
