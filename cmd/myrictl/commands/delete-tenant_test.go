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

type mockDeleteTenantServiceServer struct {
	tenantspec.UnimplementedTenantServiceServer
	t            *testing.T
	shouldError  bool
	errorCode    codes.Code
	responseData *tenantspec.PatchTenantResponse
	capturedReq  *tenantspec.PatchTenantRequest
}

func (m *mockDeleteTenantServiceServer) DeleteTenant(ctx context.Context, req *tenantspec.PatchTenantRequest) (*tenantspec.PatchTenantResponse, error) {
	m.capturedReq = req

	if m.shouldError {
		return nil, status.Error(m.errorCode, "mock error")
	}

	if m.responseData != nil {
		return m.responseData, nil
	}

	return &tenantspec.PatchTenantResponse{
		Status:     "ok",
		TenantUuid: "test-uuid-123",
		TenantName: "test-tenant",
		ReqId:      "req-123",
	}, nil
}

func setupDeleteTenantTestConfig(t *testing.T) (*config.CtlConfig, *config.CtlRunOpts) {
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
	deleteTenantCmd := &cobra.Command{
		Use:   "delete-tenant",
		Short: "delete tenant in myriplane",
		RunE:  CmdDeleteTenant,
	}
	rootCmd.AddCommand(deleteTenantCmd)

	conftagz.RegisterCobraCmd("root", rootCmd)
	conftagz.RegisterCobraCmd("delete-tenant", deleteTenantCmd)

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
		OrphanVc:       false,
	}

	return initialConfig, runtimeOpts
}

func setupDeleteTenantGRPCServer(t *testing.T, mockServer *mockDeleteTenantServiceServer) (string, func()) {
	t.Helper()

	cert, err := generateTestCertificate()
	require.NoError(t, err, "Failed to generate test certificate")

	registerServices := func(server *grpc.Server) {
		tenantspec.RegisterTenantServiceServer(server, mockServer)
	}

	return SetupGRPCTestServer(t, cert, registerServices, false)
}

func TestParseTenantIdentifier(t *testing.T) {
	printTestHeader("Test parseTenantIdentifier")

	tests := []struct {
		name        string
		args        []string
		expectedID  *TenantIdentifier
		expectError bool
		errorMsg    string
	}{
		{
			name:        "no arguments",
			args:        []string{},
			expectedID:  nil,
			expectError: true,
			errorMsg:    "need a tenant id or name",
		},
		{
			name:        "invalid format - no colon",
			args:        []string{"test-tenant"},
			expectedID:  nil,
			expectError: true,
			errorMsg:    "need a tenant id or name",
		},
		{
			name:        "invalid format - empty value",
			args:        []string{"name:"},
			expectedID:  nil,
			expectError: true,
			errorMsg:    "need a tenant id or name",
		},
		{
			name:        "invalid prefix",
			args:        []string{"invalid:test-tenant"},
			expectedID:  nil,
			expectError: true,
			errorMsg:    "need a tenant id or name",
		},
		{
			name: "valid name",
			args: []string{"name:test-tenant"},
			expectedID: &TenantIdentifier{
				Name: "test-tenant",
				UUID: "",
			},
			expectError: false,
		},
		{
			name: "valid uuid",
			args: []string{"uuid:123e4567-e89b-12d3-a456-426614174000"},
			expectedID: &TenantIdentifier{
				Name: "",
				UUID: "123e4567-e89b-12d3-a456-426614174000",
			},
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := parseTenantIdentifier(tt.args)

			if tt.expectError {
				assert.Error(t, err)
				assert.Contains(t, err.Error(), tt.errorMsg)
				assert.Nil(t, result)
				fmt.Printf("❌ Expected Error: %v\n", err)
			} else {
				assert.NoError(t, err)
				assert.NotNil(t, result)
				assert.Equal(t, tt.expectedID.Name, result.Name)
				assert.Equal(t, tt.expectedID.UUID, result.UUID)
				fmt.Printf("✅ Test Passed: %s\n", tt.name)
			}
		})
	}

	printTestFooter()
}

func TestValidateConfigForTenantDeletion(t *testing.T) {
	printTestHeader("Test validateConfigForTenantDeletion")

	tests := []struct {
		name        string
		config      *config.CtlConfig
		setupFunc   func()
		expectError bool
		errorMsg    string
	}{
		{
			name: "valid config",
			config: &config.CtlConfig{
				APIUrl: "https://test.example.com",
			},
			expectError: false,
		},
		{
			name: "missing API URL",
			config: &config.CtlConfig{
				APIUrl: "",
			},
			expectError: true,
			errorMsg:    "need API URL",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.setupFunc != nil {
				tt.setupFunc()
			}

			err := validateConfigForTenantDeletion(tt.config)

			if tt.expectError {
				assert.Error(t, err)
				if tt.errorMsg != "" {
					assert.Contains(t, err.Error(), tt.errorMsg)
				}
				fmt.Printf("❌ Expected Error: %v\n", err)
			} else {
				assert.NoError(t, err)
				fmt.Printf("✅ Test Passed: %s\n", tt.name)
			}
		})
	}

	printTestFooter()
}

func TestCreateDeleteTenantRequest(t *testing.T) {
	printTestHeader("Test createDeleteTenantRequest")

	tests := []struct {
		name      string
		tenantID  TenantIdentifier
		orphanVcs bool
		expected  *tenantspec.PatchTenantRequest
	}{
		{
			name: "tenant by name",
			tenantID: TenantIdentifier{
				Name: "test-tenant",
			},
			orphanVcs: false,
			expected: &tenantspec.PatchTenantRequest{
				Tenant: &apiobjects.Tenant{
					Name: "test-tenant",
				},
				OrphanVcs: false,
			},
		},
		{
			name: "tenant by UUID",
			tenantID: TenantIdentifier{
				UUID: "123e4567-e89b-12d3-a456-426614174000",
			},
			orphanVcs: true,
			expected: &tenantspec.PatchTenantRequest{
				Tenant: &apiobjects.Tenant{
					Uuid: "123e4567-e89b-12d3-a456-426614174000",
				},
				OrphanVcs: true,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := createDeleteTenantRequest(tt.tenantID, tt.orphanVcs)

			assert.NotNil(t, result)
			assert.NotNil(t, result.Tenant)
			assert.Equal(t, tt.expected.Tenant.Name, result.Tenant.Name)
			assert.Equal(t, tt.expected.Tenant.Uuid, result.Tenant.Uuid)
			assert.Equal(t, tt.expected.OrphanVcs, result.OrphanVcs)

			fmt.Printf("✅ Test Passed: %s\n", tt.name)
		})
	}

	printTestFooter()
}

func TestFormatDeleteTenantResponse(t *testing.T) {
	printTestHeader("Test formatDeleteTenantResponse")

	tests := []struct {
		name       string
		status     string
		tenantName string
		tenantUUID string
		reqID      string
		expected   []string
	}{
		{
			name:       "ok status",
			status:     "ok",
			tenantUUID: "test-uuid-123",
			expected:   []string{"Tenant ID: test-uuid-123"},
		},
		{
			name:       "running status with full info",
			status:     "running",
			tenantName: "test-tenant",
			tenantUUID: "test-uuid-123",
			reqID:      "req-123",
			expected:   []string{"Successfully initiated deletion of tenant 'test-tenant' (test-uuid-123)", "Request ID: req-123"},
		},
		{
			name:       "running status with UUID only",
			status:     "running",
			tenantUUID: "test-uuid-123",
			reqID:      "req-123",
			expected:   []string{"Successfully initiated deletion of tenant test-uuid-123", "Request ID: req-123"},
		},
		{
			name:     "running status minimal",
			status:   "running",
			expected: []string{"Tenant deletion initiated successfully"},
		},
		{
			name:       "unknown status",
			status:     "pending",
			tenantName: "test-tenant",
			tenantUUID: "test-uuid-123",
			reqID:      "req-123",
			expected:   []string{"Status: pending", "Tenant: test-tenant (test-uuid-123)", "Request ID: req-123"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Capture stdout
			oldStdout := os.Stdout
			r, w, _ := os.Pipe()
			os.Stdout = w

			formatDeleteTenantResponse(tt.status, tt.tenantName, tt.tenantUUID, tt.reqID)

			_ = w.Close()
			os.Stdout = oldStdout

			output := make([]byte, 1024)
			n, _ := r.Read(output)
			_ = r.Close()

			outputStr := string(output[:n])

			for _, expected := range tt.expected {
				assert.Contains(t, outputStr, expected, "Output should contain: %s", expected)
			}

			fmt.Printf("✅ Test Passed: %s\n", tt.name)
		})
	}

	printTestFooter()
}

func TestDeleteTenantViaGRPC_Success(t *testing.T) {
	printTestHeader("Test deleteTenantViaGRPC Success")

	_, runtimeOpts := setupDeleteTenantTestConfig(t)

	mockServer := &mockDeleteTenantServiceServer{
		t:           t,
		shouldError: false,
		responseData: &tenantspec.PatchTenantResponse{
			Status:     "running",
			TenantUuid: "test-uuid-123",
			TenantName: "test-tenant",
			ReqId:      "req-123",
		},
	}

	serverURL, cleanup := setupDeleteTenantGRPCServer(t, mockServer)
	defer cleanup()

	conf := config.GetCtlConfig()
	conf.APIUrl = serverURL

	globalRuntimeOpts := config.GetCtlRuntimeConfig()
	*globalRuntimeOpts = *runtimeOpts

	ctx := context.Background()
	reqfactory, err := GetReqFactoryForConfig()
	require.NoError(t, err, "Failed to create request factory")

	tenantID := TenantIdentifier{UUID: "test-uuid-123"}
	req := createDeleteTenantRequest(tenantID, false)

	response, err := deleteTenantViaGRPC(ctx, reqfactory, req, log.GetSubLogger("test"))

	assert.NoError(t, err)
	assert.NotNil(t, response)
	assert.Equal(t, "running", response.Status)
	assert.Equal(t, "test-uuid-123", response.TenantUuid)
	assert.Equal(t, "test-tenant", response.TenantName)
	assert.Equal(t, "req-123", response.ReqId)

	// Verify the mock server received the request
	assert.NotNil(t, mockServer.capturedReq)
	assert.Equal(t, "test-uuid-123", mockServer.capturedReq.Tenant.Uuid)
	assert.False(t, mockServer.capturedReq.OrphanVcs)

	fmt.Printf("✅ Test Passed: deleteTenantViaGRPC success\n")
	printTestFooter()
}

func TestDeleteTenantViaGRPC_Error(t *testing.T) {
	printTestHeader("Test deleteTenantViaGRPC Error")

	_, runtimeOpts := setupDeleteTenantTestConfig(t)

	mockServer := &mockDeleteTenantServiceServer{
		t:           t,
		shouldError: true,
		errorCode:   codes.NotFound,
	}

	serverURL, cleanup := setupDeleteTenantGRPCServer(t, mockServer)
	defer cleanup()

	conf := config.GetCtlConfig()
	conf.APIUrl = serverURL

	globalRuntimeOpts := config.GetCtlRuntimeConfig()
	*globalRuntimeOpts = *runtimeOpts

	ctx := context.Background()
	reqfactory, err := GetReqFactoryForConfig()
	require.NoError(t, err, "Failed to create request factory")

	tenantID := TenantIdentifier{Name: "nonexistent-tenant"}
	req := createDeleteTenantRequest(tenantID, false)

	response, err := deleteTenantViaGRPC(ctx, reqfactory, req, log.GetSubLogger("test"))

	assert.Error(t, err)
	assert.Nil(t, response)
	assert.Contains(t, err.Error(), "error sending gRPC request")

	assert.NotNil(t, mockServer.capturedReq)
	assert.Equal(t, "nonexistent-tenant", mockServer.capturedReq.Tenant.Name)

	fmt.Printf("✅ Test Passed: deleteTenantViaGRPC error handled correctly\n")
	printTestFooter()
}

func TestDeleteTenantViaHTTP_Success(t *testing.T) {
	printTestHeader("Test deleteTenantViaHTTP Success")

	conf, runtimeOpts := setupDeleteTenantTestConfig(t)

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/tenant/delete" && r.Method == http.MethodPost {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)

			response := map[string]interface{}{
				"status":     "ok",
				"tenantUuid": "test-uuid-123",
				"tenantName": "test-tenant",
				"reqId":      "req-123",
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

	ctx := context.Background()
	reqfactory, err := GetReqFactoryForConfig()
	require.NoError(t, err, "Failed to create request factory")

	tenantID := TenantIdentifier{Name: "test-tenant"}
	req := createDeleteTenantRequest(tenantID, false)

	response, err := deleteTenantViaHTTP(ctx, reqfactory, req, log.GetSubLogger("test"))

	assert.NoError(t, err)
	assert.NotNil(t, response)
	assert.Equal(t, "ok", response.Status)
	assert.Equal(t, "test-uuid-123", response.TenantUuid)
	assert.Equal(t, "test-tenant", response.TenantName)
	assert.Equal(t, "req-123", response.ReqId)

	fmt.Printf("✅ Test Passed: deleteTenantViaHTTP success\n")
	printTestFooter()
}

func TestDeleteTenantViaHTTP_NoAuth(t *testing.T) {
	printTestHeader("Test deleteTenantViaHTTP No Auth")

	conf, runtimeOpts := setupDeleteTenantTestConfig(t)

	conf.TokenAdmin = ""
	conf.Auths = []config.ProviderLogin{}

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// This should not be reached since auth should fail first
		http.NotFound(w, r)
	}))
	defer server.Close()

	conf.APIUrl = server.URL
	globalConf := config.GetCtlConfig()
	*globalConf = *conf

	globalRuntimeOpts := config.GetCtlRuntimeConfig()
	*globalRuntimeOpts = *runtimeOpts

	ctx := context.Background()
	reqfactory, err := GetReqFactoryForConfig()
	require.NoError(t, err, "Failed to create request factory")

	tenantID := TenantIdentifier{Name: "test-tenant"}
	req := createDeleteTenantRequest(tenantID, false)

	response, err := deleteTenantViaHTTP(ctx, reqfactory, req, log.GetSubLogger("test"))

	assert.Error(t, err)
	assert.Nil(t, response)
	assert.Contains(t, err.Error(), "need auth credentials")

	fmt.Printf("✅ Test Passed: deleteTenantViaHTTP no auth error handled correctly\n")
	printTestFooter()
}

func TestDeleteTenantViaHTTP_ServerError(t *testing.T) {
	printTestHeader("Test deleteTenantViaHTTP Server Error")

	conf, runtimeOpts := setupDeleteTenantTestConfig(t)

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/tenant/delete" && r.Method == http.MethodPost {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("Internal Server Error"))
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

	ctx := context.Background()
	reqfactory, err := GetReqFactoryForConfig()
	require.NoError(t, err, "Failed to create request factory")

	tenantID := TenantIdentifier{Name: "test-tenant"}
	req := createDeleteTenantRequest(tenantID, false)

	response, err := deleteTenantViaHTTP(ctx, reqfactory, req, log.GetSubLogger("test"))

	assert.Error(t, err)
	assert.Nil(t, response)
	assert.Contains(t, err.Error(), "error sending HTTP request")

	fmt.Printf("✅ Test Passed: deleteTenantViaHTTP server error handled correctly\n")
	printTestFooter()
}

func TestCmdDeleteTenant_GRPC_Error(t *testing.T) {
	printTestHeader("Test CmdDeleteTenant gRPC Error")

	conf, runtimeOpts := setupDeleteTenantTestConfig(t)

	mockServer := &mockDeleteTenantServiceServer{
		t:           t,
		shouldError: true,
		errorCode:   codes.NotFound,
	}

	serverURL, cleanup := setupDeleteTenantGRPCServer(t, mockServer)
	defer cleanup()

	conf.APIUrl = serverURL
	globalConf := config.GetCtlConfig()
	*globalConf = *conf

	globalRuntimeOpts := config.GetCtlRuntimeConfig()
	*globalRuntimeOpts = *runtimeOpts
	globalRuntimeOpts.GrpcIfPossible = true

	ctx := context.Background()
	reqfactory, err := GetReqFactoryForConfig()
	require.NoError(t, err, "Failed to create request factory")

	tenantID := TenantIdentifier{Name: "nonexistent-tenant"}
	req := createDeleteTenantRequest(tenantID, false)

	response, err := deleteTenantViaGRPC(ctx, reqfactory, req, log.GetSubLogger("test"))

	assert.Error(t, err)
	assert.Nil(t, response)
	assert.Contains(t, err.Error(), "error sending gRPC request")

	assert.NotNil(t, mockServer.capturedReq)
	assert.Equal(t, "nonexistent-tenant", mockServer.capturedReq.Tenant.Name)

	fmt.Printf("✅ Test Passed: gRPC error scenario handled correctly\n")
	printTestFooter()
}

func TestCmdDeleteTenant_HTTP_NoAuth(t *testing.T) {
	printTestHeader("Test CmdDeleteTenant HTTP No Auth")

	conf, runtimeOpts := setupDeleteTenantTestConfig(t)

	// Remove auth credentials
	conf.TokenAdmin = ""
	conf.Auths = []config.ProviderLogin{}

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// This should not be reached since auth should fail first
		http.NotFound(w, r)
	}))
	defer server.Close()

	conf.APIUrl = server.URL
	globalConf := config.GetCtlConfig()
	*globalConf = *conf

	globalRuntimeOpts := config.GetCtlRuntimeConfig()
	*globalRuntimeOpts = *runtimeOpts
	globalRuntimeOpts.GrpcIfPossible = false

	// Test the helper function directly since the main command calls ExitWithError
	ctx := context.Background()
	reqfactory, err := GetReqFactoryForConfig()
	require.NoError(t, err, "Failed to create request factory")

	tenantID := TenantIdentifier{Name: "test-tenant"}
	req := createDeleteTenantRequest(tenantID, false)

	// Test that the helper function returns the expected error
	response, err := deleteTenantViaHTTP(ctx, reqfactory, req, log.GetSubLogger("test"))

	assert.Error(t, err)
	assert.Nil(t, response)
	assert.Contains(t, err.Error(), "need auth credentials")

	fmt.Printf("✅ Test Passed: HTTP no auth error handled correctly\n")
	printTestFooter()
}

func TestCmdDeleteTenant_OrphanVcs(t *testing.T) {
	printTestHeader("Test CmdDeleteTenant with OrphanVcs")

	conf, runtimeOpts := setupDeleteTenantTestConfig(t)

	mockServer := &mockDeleteTenantServiceServer{
		t:           t,
		shouldError: false,
	}

	serverURL, cleanup := setupDeleteTenantGRPCServer(t, mockServer)
	defer cleanup()

	conf.APIUrl = serverURL
	globalConf := config.GetCtlConfig()
	*globalConf = *conf

	globalRuntimeOpts := config.GetCtlRuntimeConfig()
	*globalRuntimeOpts = *runtimeOpts
	globalRuntimeOpts.GrpcIfPossible = true
	globalRuntimeOpts.OrphanVc = true // Enable orphan VCs

	cmd := &cobra.Command{}
	err := CmdDeleteTenant(cmd, []string{"name:test-tenant"})

	assert.NoError(t, err)

	// Verify the request was correctly formed with OrphanVcs = true
	assert.NotNil(t, mockServer.capturedReq)
	assert.Equal(t, "test-tenant", mockServer.capturedReq.Tenant.Name)
	assert.True(t, mockServer.capturedReq.OrphanVcs)

	fmt.Printf("✅ Test Passed: OrphanVcs option handled correctly\n")
	printTestFooter()
}

func TestValidateConfigForTenantDeletion_Complete(t *testing.T) {
	printTestHeader("Test validateConfigForTenantDeletion Complete")

	tests := []struct {
		name        string
		config      *config.CtlConfig
		setupFunc   func() (*config.CtlConfig, func())
		expectError bool
		errorMsg    string
	}{
		{
			name: "valid config",
			config: &config.CtlConfig{
				APIUrl: "https://test.example.com",
			},
			expectError: false,
		},
		{
			name: "missing API URL",
			config: &config.CtlConfig{
				APIUrl: "",
			},
			expectError: true,
			errorMsg:    "need API URL",
		},
		{
			name: "config with minimal required fields",
			config: &config.CtlConfig{
				APIUrl:             "https://myriplane.test",
				InsecureSkipVerify: true,
			},
			expectError: false,
		},
		{
			name: "config with all auth fields",
			config: &config.CtlConfig{
				APIUrl:     "https://myriplane.test",
				TokenAdmin: "admin-token",
				Auths: []config.ProviderLogin{
					{
						Provider:  "keycloak",
						LoginType: "password",
						Token:     "user-token",
						UserName:  "testuser",
					},
				},
			},
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cleanup func()
			if tt.setupFunc != nil {
				tt.config, cleanup = tt.setupFunc()
				defer cleanup()
			}

			err := validateConfigForTenantDeletion(tt.config)

			if tt.expectError {
				assert.Error(t, err)
				if tt.errorMsg != "" {
					assert.Contains(t, err.Error(), tt.errorMsg)
				}
				fmt.Printf("❌ Expected Error: %v\n", err)
			} else {
				assert.NoError(t, err)
				fmt.Printf("✅ Test Passed: %s\n", tt.name)
			}
		})
	}

	printTestFooter()
}
