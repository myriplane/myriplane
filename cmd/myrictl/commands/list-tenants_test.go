// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/myriplane/config"
	"github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	tenantspec "github.com/myriplane/pkg/apispec/v1/tenant"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.izuma.io/conftagz"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/yaml.v3"
)

type mockTenantServiceServer struct {
	tenantspec.UnimplementedTenantServiceServer
	t            *testing.T
	shouldError  bool
	errorCode    codes.Code
	responseData *tenantspec.ListTenantsResponse
}

func (m *mockTenantServiceServer) ListTenants(ctx context.Context, req *tenantspec.ListTenantsRequest) (*tenantspec.ListTenantsResponse, error) {
	if m.shouldError {
		return nil, status.Error(m.errorCode, "mock error")
	}

	if m.responseData != nil {
		return m.responseData, nil
	}

	return &tenantspec.ListTenantsResponse{
		Status: "ok",
		Tenants: []*apiobjects.Tenant{
			{
				Uuid:        "52897ce7-873a-4435-a133-cb56c13c36d6",
				Name:        "test-tenant",
				Description: "Test tenant description",
				VirtualClusters: map[string]*apiobjects.VCId{
					"vc1": {
						Name:               "test-vc",
						InClusterNamespace: "default",
						ClusterUuid:        "f47ac10b-58cc-4372-a567-0e02b2c3d479",
						ClusterName:        "test-cluster",
					},
				},
			},
		},
	}, nil
}

func setupListTenantsTestConfig(t *testing.T) (*config.CtlConfig, *config.CtlRunOpts) {
	t.Helper()

	tempDir, err := os.MkdirTemp("", "myrictl-test-*")
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = os.RemoveAll(tempDir)
	})

	configPath := filepath.Join(tempDir, "config.yaml")

	originalConfigPath := config.GetCtlConfigFiles().ConfPath
	t.Cleanup(func() {
		config.GetCtlConfigFiles().ConfPath = originalConfigPath
	})

	rootCmd := &cobra.Command{Use: "root"}
	listTenantsCmd := &cobra.Command{
		Use:   "list-tenants",
		Short: "list tenants in myriplane",
		RunE:  CmdListTenants,
	}
	rootCmd.AddCommand(listTenantsCmd)

	conftagz.RegisterCobraCmd("root", rootCmd)
	conftagz.RegisterCobraCmd("list-tenants", listTenantsCmd)

	config.GetCtlConfigFiles().ConfPath = configPath

	initialConfig := &config.CtlConfig{
		APIUrl:             "https://myriplane.test",
		InsecureSkipVerify: true,
		Debug:              true,
		TokenAdmin:         "test-admin-token",
		Auths: []config.ProviderLogin{
			{
				Provider:  "keycloak",
				LoginType: "password",
				Token:     "test-token",
				UserName:  "test-user",
			},
		},
	}

	err = os.MkdirAll(filepath.Dir(configPath), 0755)
	require.NoError(t, err)

	configData, err := yaml.Marshal(initialConfig)
	require.NoError(t, err)
	err = os.WriteFile(configPath, configData, 0644)
	require.NoError(t, err)

	err = config.PreProcessCtlConfigFiles()
	require.NoError(t, err)

	err = config.PreProcessCtlConfig()
	require.NoError(t, err)

	err = config.ProcessCtlConfig()
	require.NoError(t, err)

	runtimeOpts := &config.CtlRunOpts{
		Timeout:        30,
		GrpcIfPossible: false,
		LoginAdmin:     false,
	}

	return initialConfig, runtimeOpts
}

func setupTenantGRPCServer(t *testing.T, mockServer *mockTenantServiceServer) (string, func()) {
	t.Helper()

	cert, err := generateTestCertificate()
	require.NoError(t, err, "Failed to generate test certificate")

	registerServices := func(server *grpc.Server) {
		tenantspec.RegisterTenantServiceServer(server, mockServer)
	}

	return SetupGRPCTestServer(t, cert, registerServices, false)
}

func TestCmdListTenants_HTTP_Success(t *testing.T) {
	printTestHeader("Test CmdListTenants HTTP Success")

	conf, runtimeOpts := setupListTenantsTestConfig(t)

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/tenant/list" && r.Method == http.MethodPost {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)

			response := map[string]interface{}{
				"status": "ok",
				"tenants": []map[string]interface{}{
					{
						"uuid":        "52897ce7-873a-4435-a133-cb56c13c36d6",
						"name":        "test-tenant",
						"description": "Test tenant description",
						"virtualClusters": map[string]interface{}{
							"vc1": map[string]interface{}{
								"name":               "test-vc",
								"inClusterNamespace": "default",
								"clusterUuid":        "f47ac10b-58cc-4372-a567-0e02b2c3d479",
								"clusterName":        "test-cluster",
							},
						},
					},
				},
			}
			_ = json.NewEncoder(w).Encode(response)
		} else {
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	conf.APIUrl = server.URL
	globalConf := config.GetCtlConfig()
	*globalConf = *conf

	globalRuntimeOpts := config.GetCtlRuntimeConfig()
	*globalRuntimeOpts = *runtimeOpts
	globalRuntimeOpts.GrpcIfPossible = false

	// Test the command
	cmd := &cobra.Command{}
	err := CmdListTenants(cmd, []string{})

	assert.NoError(t, err)
	fmt.Printf("✅ Test Passed: HTTP list tenants successful\n")

	printTestFooter()
}

func TestCmdListTenants_HTTP_NoAuth(t *testing.T) {
	printTestHeader("Test CmdListTenants HTTP No Auth")

	conf, runtimeOpts := setupListTenantsTestConfig(t)

	conf.TokenAdmin = ""
	conf.Auths = []config.ProviderLogin{}

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer server.Close()

	conf.APIUrl = server.URL
	globalConf := config.GetCtlConfig()
	*globalConf = *conf

	globalRuntimeOpts := config.GetCtlRuntimeConfig()
	*globalRuntimeOpts = *runtimeOpts
	globalRuntimeOpts.GrpcIfPossible = false

	reqfactory, err := GetReqFactoryForConfig()
	require.NoError(t, err, "Failed to create request factory")

	_, err = listTenantsViaHTTP(context.Background(), reqfactory, log.GetSubLogger("test"))
	assert.Error(t, err, "Should fail when no auth is available")
	assert.Contains(t, err.Error(), "need auth credentials", "Error should mention missing auth")

	fmt.Printf("✅ Test Passed: No auth scenario handled correctly\n")

	printTestFooter()
}

func TestCmdListTenants_GRPC_Success(t *testing.T) {
	printTestHeader("Test CmdListTenants gRPC Success")

	conf, runtimeOpts := setupListTenantsTestConfig(t)

	mockServer := &mockTenantServiceServer{
		t:           t,
		shouldError: false,
	}

	serverURL, cleanup := setupTenantGRPCServer(t, mockServer)
	defer cleanup()

	conf.APIUrl = serverURL
	globalConf := config.GetCtlConfig()
	*globalConf = *conf

	globalRuntimeOpts := config.GetCtlRuntimeConfig()
	*globalRuntimeOpts = *runtimeOpts
	globalRuntimeOpts.GrpcIfPossible = true

	cmd := &cobra.Command{}
	err := CmdListTenants(cmd, []string{})

	assert.NoError(t, err)
	fmt.Printf("✅ Test Passed: gRPC list tenants successful\n")

	printTestFooter()
}

func TestCmdListTenants_GRPC_ServerError(t *testing.T) {
	printTestHeader("Test CmdListTenants gRPC Server Error")

	conf, runtimeOpts := setupListTenantsTestConfig(t)

	mockServer := &mockTenantServiceServer{
		t:           t,
		shouldError: true,
		errorCode:   codes.Internal,
	}

	serverURL, cleanup := setupTenantGRPCServer(t, mockServer)
	defer cleanup()

	conf.APIUrl = serverURL
	globalConf := config.GetCtlConfig()
	*globalConf = *conf

	globalRuntimeOpts := config.GetCtlRuntimeConfig()
	*globalRuntimeOpts = *runtimeOpts
	globalRuntimeOpts.GrpcIfPossible = true

	reqfactory, err := GetReqFactoryForConfig()
	require.NoError(t, err, "Failed to create request factory")

	_, err = listTenantsViaGRPC(context.Background(), reqfactory, log.GetSubLogger("test"))
	assert.Error(t, err, "Should fail when gRPC server returns an error")
	assert.Contains(t, err.Error(), "mock error", "Error should mention the server error")

	fmt.Printf("✅ Test Passed: gRPC error scenario handled correctly\n")

	printTestFooter()
}

func TestCmdListTenants_EmptyResponse(t *testing.T) {
	printTestHeader("Test CmdListTenants Empty Response")

	conf, runtimeOpts := setupListTenantsTestConfig(t)

	mockServer := &mockTenantServiceServer{
		t:           t,
		shouldError: false,
		responseData: &tenantspec.ListTenantsResponse{
			Status:  "ok",
			Tenants: []*apiobjects.Tenant{},
		},
	}

	serverURL, cleanup := setupTenantGRPCServer(t, mockServer)
	defer cleanup()

	conf.APIUrl = serverURL
	globalConf := config.GetCtlConfig()
	*globalConf = *conf

	globalRuntimeOpts := config.GetCtlRuntimeConfig()
	*globalRuntimeOpts = *runtimeOpts
	globalRuntimeOpts.GrpcIfPossible = true

	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	cmd := &cobra.Command{}
	err := CmdListTenants(cmd, []string{})

	_ = w.Close()
	os.Stdout = oldStdout

	output := make([]byte, 1024)
	n, _ := r.Read(output)
	_ = r.Close()

	outputStr := string(output[:n])

	assert.NoError(t, err)
	assert.Contains(t, outputStr, "No tenants found", "Should display 'No tenants found' message")
	fmt.Printf("✅ Test Passed: Empty tenant list handled correctly with proper output\n")

	printTestFooter()
}

func TestCmdListTenants_MultipleTenants(t *testing.T) {
	printTestHeader("Test CmdListTenants Multiple Tenants")

	conf, runtimeOpts := setupListTenantsTestConfig(t)

	mockServer := &mockTenantServiceServer{
		t:           t,
		shouldError: false,
		responseData: &tenantspec.ListTenantsResponse{
			Status: "ok",
			Tenants: []*apiobjects.Tenant{
				{
					Uuid:        "a123456b-789c-4def-0123-456789abcdef",
					Name:        "tenant-one",
					Description: "First tenant",
					VirtualClusters: map[string]*apiobjects.VCId{
						"vc1": {
							Name:               "vc-one",
							InClusterNamespace: "namespace-1",
							ClusterUuid:        "b123456c-789d-4ef0-1234-56789abcdef0",
							ClusterName:        "cluster-one",
						},
					},
				},
				{
					Uuid:        "c123456d-789e-4f01-2345-6789abcdef01",
					Name:        "tenant-two",
					Description: "Second tenant",
					VirtualClusters: map[string]*apiobjects.VCId{
						"vc2": {
							Name:               "vc-two",
							InClusterNamespace: "namespace-2",
							ClusterUuid:        "d123456e-789f-4012-3456-789abcdef012",
							ClusterName:        "cluster-two",
						},
					},
				},
			},
		},
	}

	serverURL, cleanup := setupTenantGRPCServer(t, mockServer)
	defer cleanup()

	conf.APIUrl = serverURL
	globalConf := config.GetCtlConfig()
	*globalConf = *conf

	globalRuntimeOpts := config.GetCtlRuntimeConfig()
	*globalRuntimeOpts = *runtimeOpts
	globalRuntimeOpts.GrpcIfPossible = true

	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	cmd := &cobra.Command{}
	err := CmdListTenants(cmd, []string{})

	_ = w.Close()
	os.Stdout = oldStdout

	output := make([]byte, 2048)
	n, _ := r.Read(output)
	_ = r.Close()

	outputStr := string(output[:n])

	assert.NoError(t, err)
	assert.Contains(t, outputStr, "tenant-one", "Should display first tenant name")
	assert.Contains(t, outputStr, "tenant-two", "Should display second tenant name")
	assert.Contains(t, outputStr, "vc-one", "Should display first virtual cluster")
	assert.Contains(t, outputStr, "vc-two", "Should display second virtual cluster")
	assert.Contains(t, outputStr, "cluster-one", "Should display first cluster name")
	assert.Contains(t, outputStr, "cluster-two", "Should display second cluster name")
	fmt.Printf("✅ Test Passed: Multiple tenants displayed correctly with proper assertions\n")

	printTestFooter()
}

func TestFormatTenantOutput_EmptyList(t *testing.T) {
	printTestHeader("Test formatTenantOutput Empty List")

	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	formatTenantOutput([]*apiobjects.Tenant{})

	_ = w.Close()
	os.Stdout = oldStdout

	output := make([]byte, 1024)
	n, _ := r.Read(output)
	_ = r.Close()

	outputStr := string(output[:n])

	assert.Contains(t, outputStr, "No tenants found", "Should display 'No tenants found' message")
	fmt.Printf("✅ Test Passed: Empty tenant list formatted correctly with proper output\n")
	printTestFooter()
}

func TestFormatTenantOutput_SingleTenant(t *testing.T) {
	printTestHeader("Test formatTenantOutput Single Tenant")

	tenant := &apiobjects.Tenant{
		Uuid:        "52897ce7-873a-4435-a133-cb56c13c36d6",
		Name:        "test-tenant",
		Description: "Test description",
		VirtualClusters: map[string]*apiobjects.VCId{
			"vc1": {
				Name:               "test-vc",
				InClusterNamespace: "default",
				ClusterUuid:        "f47ac10b-58cc-4372-a567-0e02b2c3d479",
				ClusterName:        "test-cluster",
			},
		},
	}

	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	formatTenantOutput([]*apiobjects.Tenant{tenant})

	_ = w.Close()
	os.Stdout = oldStdout

	output := make([]byte, 1024)
	n, _ := r.Read(output)
	_ = r.Close()

	outputStr := string(output[:n])

	assert.Contains(t, outputStr, "test-tenant", "Should display tenant name")
	assert.Contains(t, outputStr, "Test description", "Should display tenant description")
	assert.Contains(t, outputStr, "test-vc", "Should display virtual cluster name")
	assert.Contains(t, outputStr, "test-cluster", "Should display cluster name")
	assert.Contains(t, outputStr, "default", "Should display namespace")
	fmt.Printf("✅ Test Passed: Single tenant formatted correctly with proper output validation\n")
	printTestFooter()
}

func TestListTenantsViaHTTP_Success(t *testing.T) {
	printTestHeader("Test listTenantsViaHTTP Success")

	conf, _ := setupListTenantsTestConfig(t)

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/tenant/list" && r.Method == http.MethodPost {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)

			response := map[string]interface{}{
				"status": "ok",
				"tenants": []map[string]interface{}{
					{
						"uuid":        "52897ce7-873a-4435-a133-cb56c13c36d6",
						"name":        "test-tenant",
						"description": "Test tenant description",
						"virtualClusters": map[string]interface{}{
							"vc1": map[string]interface{}{
								"name":               "test-vc",
								"inClusterNamespace": "default",
								"clusterUuid":        "f47ac10b-58cc-4372-a567-0e02b2c3d479",
								"clusterName":        "test-cluster",
							},
						},
					},
				},
			}
			_ = json.NewEncoder(w).Encode(response)
		} else {
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	conf.APIUrl = server.URL
	globalConf := config.GetCtlConfig()
	*globalConf = *conf

	// Create request factory
	reqFactory, err := GetReqFactoryForConfig()
	require.NoError(t, err, "Failed to create request factory")

	response, err := listTenantsViaHTTP(context.Background(), reqFactory, log.GetSubLogger("test"))
	assert.NoError(t, err, "listTenantsViaHTTP should succeed")
	assert.NotNil(t, response, "Response should not be nil")
	assert.Equal(t, "ok", response.Status, "Response status should be 'ok'")
	assert.Len(t, response.Tenants, 1, "Should have one tenant")
	assert.Equal(t, "52897ce7-873a-4435-a133-cb56c13c36d6", response.Tenants[0].Uuid, "Tenant UUID should match")

	fmt.Printf("✅ Test Passed: listTenantsViaHTTP function works correctly\n")
	printTestFooter()
}

func TestListTenantsViaGRPC_Success(t *testing.T) {
	printTestHeader("Test listTenantsViaGRPC Success")

	conf, _ := setupListTenantsTestConfig(t)

	mockServer := &mockTenantServiceServer{
		t:           t,
		shouldError: false,
	}

	serverURL, cleanup := setupTenantGRPCServer(t, mockServer)
	defer cleanup()

	conf.APIUrl = serverURL
	globalConf := config.GetCtlConfig()
	*globalConf = *conf

	reqFactory, err := GetReqFactoryForConfig()
	require.NoError(t, err, "Failed to create request factory")

	response, err := listTenantsViaGRPC(context.Background(), reqFactory, log.GetSubLogger("test"))
	assert.NoError(t, err, "listTenantsViaGRPC should succeed")
	assert.NotNil(t, response, "Response should not be nil")
	assert.Equal(t, "ok", response.Status, "Response status should be 'ok'")
	assert.Len(t, response.Tenants, 1, "Should have one tenant")
	assert.Equal(t, "52897ce7-873a-4435-a133-cb56c13c36d6", response.Tenants[0].Uuid, "Tenant UUID should match")

	fmt.Printf("✅ Test Passed: listTenantsViaGRPC function works correctly\n")
	printTestFooter()
}
