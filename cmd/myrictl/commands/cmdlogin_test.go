// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"time"

	// "os/exec"
	"path/filepath"
	"testing"

	"github.com/myriplane/config"
	"github.com/myriplane/log"
	authsvc "github.com/myriplane/pkg/apispec/v1/auth"
	"github.com/myriplane/pkg/utils/request"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.izuma.io/conftagz"
	"google.golang.org/grpc"
	"gopkg.in/yaml.v3"
)

func setupTestConfig(t *testing.T) (*config.CtlConfig, *config.CtlRunOpts) {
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
	loginCmd := &cobra.Command{
		Use:   "login",
		Short: "login to myriplane",
		RunE:  CmdLogin,
	}
	rootCmd.AddCommand(loginCmd)

	conftagz.RegisterCobraCmd("root", rootCmd)
	conftagz.RegisterCobraCmd("login", loginCmd)

	// Initialize config
	config.GetCtlConfigFiles().ConfPath = configPath

	// Create initial config file with required values
	initialConfig := &config.CtlConfig{
		APIUrl:             "https://loginmyriplane", // Use the default API URL
		InsecureSkipVerify: true,                     // Allow self-signed certs for testing
		Debug:              true,
		Auths: []config.ProviderLogin{
			{
				Provider:  "keycloak",
				LoginType: "password",
				Token:     "test-token",
				UserName:  "test-user",
			},
		},
	}

	// Create config directory if it doesn't exist
	err = os.MkdirAll(filepath.Dir(configPath), 0755)
	require.NoError(t, err)

	// Write initial config to file
	configData, err := yaml.Marshal(initialConfig)
	require.NoError(t, err)
	err = os.WriteFile(configPath, configData, 0644)
	require.NoError(t, err)

	// Process config files in order
	err = config.PreProcessCtlConfigFiles()
	require.NoError(t, err)

	// err = config.PreProcessCtlRunConfig()
	// require.NoError(t, err)

	err = config.PreProcessCtlConfig()
	require.NoError(t, err)

	// Process final config
	err = config.ProcessCtlConfig()
	require.NoError(t, err)

	runtimeOpts := &config.CtlRunOpts{
		Timeout:       30,
		LoginProvider: "keycloak",
		LoginType:     "password",
	}

	return initialConfig, runtimeOpts
}

func TestValidateConfig(t *testing.T) {
	tests := []struct {
		name        string
		config      *config.CtlConfig
		expectError bool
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
		},
	}

	logger := log.GetSubLogger("test")
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			printTestHeader(tt.name)

			err := validateConfig(tt.config, logger)
			if tt.expectError {
				if assert.Error(t, err, "Expected an error but got none") {
					fmt.Printf("❌ Expected Error: %v\n", err)
				}
			} else {
				if assert.NoError(t, err, "Unexpected error occurred") {
					fmt.Printf("✅ Test Passed: Config validation successful\n")
				}
			}

			printTestFooter()
		})
	}
}

func TestCreateRequestFactory(t *testing.T) {
	conf, runtimeOpts := setupTestConfig(t)
	logger := log.GetSubLogger("test")

	tests := []struct {
		name        string
		config      *config.CtlConfig
		expectError bool
	}{
		{
			name:        "valid config",
			config:      conf,
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			printTestHeader(tt.name)

			factory, err := createRequestFactory(tt.config, runtimeOpts, logger)
			if tt.expectError {
				if assert.Error(t, err, "Expected an error but got none") {
					fmt.Printf("❌ Expected Error: %v\n", err)
				}
			} else {
				if assert.NoError(t, err, "Unexpected error occurred") &&
					assert.NotNil(t, factory, "Request factory should not be nil") {
					fmt.Printf("✅ Test Passed: Request factory created successfully\n")
				}
			}

			printTestFooter()
		})
	}
}

type mockAuthServiceServer struct {
	authsvc.UnimplementedAuthServiceServer
	adminLoginFunc func(context.Context, *authsvc.LoginAdminRequest) (*authsvc.LoginAdminResponse, error)
	userLoginFunc  func(context.Context, *authsvc.LoginWithSecretRequest) (*authsvc.LoginWithSecretResponse, error)
}

func (m *mockAuthServiceServer) LoginAdmin(ctx context.Context, req *authsvc.LoginAdminRequest) (*authsvc.LoginAdminResponse, error) {
	if m.adminLoginFunc != nil {
		return m.adminLoginFunc(ctx, req)
	}
	return nil, fmt.Errorf("not implemented")
}

func (m *mockAuthServiceServer) LoginWithSecret(ctx context.Context, req *authsvc.LoginWithSecretRequest) (*authsvc.LoginWithSecretResponse, error) {
	if m.userLoginFunc != nil {
		return m.userLoginFunc(ctx, req)
	}
	return nil, fmt.Errorf("not implemented")
}

func TestHandleAdminLoginHTTP(t *testing.T) {
	baseConf, baseRuntimeOpts := setupTestConfig(t)
	logger := log.GetSubLogger("test")

	tests := []struct {
		name         string
		setupMock    func(http.ResponseWriter, *http.Request)
		useGRPC      bool
		expectError  bool
		modifyConfig func(*config.CtlConfig)
	}{
		{
			name:    "successful admin login via HTTP",
			useGRPC: false,
			setupMock: func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/auth/admin" {
					http.Error(w, "invalid path", http.StatusNotFound)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"admintoken": "test-admin-token",
				})
			},
			expectError: false,
		},
		{
			name:    "failed admin login via HTTP",
			useGRPC: false,
			setupMock: func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"error": "invalid credentials",
				})
			},
			expectError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			printTestHeader(tt.name)

			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v1/auth/admin" && r.Method == http.MethodPost {
					tt.setupMock(w, r)
				} else {
					http.NotFound(w, r)
				}
			}))
			defer server.Close()

			conf := *baseConf
			conf.APIUrl = server.URL
			conf.InsecureSkipVerify = true

			runtimeOpts := *baseRuntimeOpts
			runtimeOpts.Timeout = 5
			runtimeOpts.GrpcIfPossible = tt.useGRPC

			globalConf := config.GetCtlConfig()
			*globalConf = conf

			reqFactory, err := request.NewReqFactory(
				request.OptionInsecureSkipVerify(),
				request.OptionDebuglevel(2),
				request.OptionTimeout(time.Duration(runtimeOpts.Timeout)*time.Second),
			)
			require.NoError(t, err, "Failed to create request factory")

			opts := &LoginOptions{
				Username:    "admin",
				Password:    "test-password",
				IsAdmin:     true,
				ReqFactory:  reqFactory,
				Context:     context.Background(),
				Logger:      logger,
				Config:      &conf,
				RuntimeOpts: &runtimeOpts,
			}

			err = handleAdminLogin(opts)
			if tt.expectError {
				if assert.Error(t, err, "Expected an error but got none") {
					fmt.Printf("❌ Expected Error: %v\n", err)
				}
			} else {
				if assert.NoError(t, err, "Unexpected error occurred") {
					fmt.Printf("✅ Test Passed: Admin login successful via HTTP\n")
				}
			}
			printTestFooter()
		})
	}
}

func TestHandleUserLogin(t *testing.T) {
	conf, runtimeOpts := setupTestConfig(t)
	logger := log.GetSubLogger("test")

	tests := []struct {
		name        string
		setupMock   func(*mockAuthServiceServer)
		loginType   string
		expectError bool
	}{
		{
			name:      "successful password login",
			loginType: "password",
			setupMock: func(m *mockAuthServiceServer) {
				m.userLoginFunc = func(ctx context.Context, req *authsvc.LoginWithSecretRequest) (*authsvc.LoginWithSecretResponse, error) {
					return &authsvc.LoginWithSecretResponse{
						Token:    "test-user-token",
						Provider: "keycloak",
					}, nil
				}
			},
			expectError: false,
		},
		{
			name:      "failed password login",
			loginType: "password",
			setupMock: func(m *mockAuthServiceServer) {
				m.userLoginFunc = func(ctx context.Context, req *authsvc.LoginWithSecretRequest) (*authsvc.LoginWithSecretResponse, error) {
					errStr := "invalid credentials"
					return &authsvc.LoginWithSecretResponse{
						Error: &errStr,
					}, nil
				}
			},
			expectError: true,
		},
		{
			name:        "unsupported login type",
			loginType:   "unknown",
			setupMock:   nil,
			expectError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			printTestHeader(tt.name)

			// Create a test HTTPS server
			httpServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v1/auth/secret" && r.Method == http.MethodPost {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusOK)
					if tt.expectError {
						_ = json.NewEncoder(w).Encode(map[string]interface{}{
							"error": "invalid credentials",
						})
					} else {
						_ = json.NewEncoder(w).Encode(map[string]interface{}{
							"token":    "test-user-token",
							"provider": "keycloak",
						})
					}
				} else {
					http.NotFound(w, r)
				}
			}))
			defer httpServer.Close()

			conf.APIUrl = httpServer.URL
			conf.InsecureSkipVerify = true
			globalConf := config.GetCtlConfig()
			*globalConf = *conf

			reqFactory, err := request.NewReqFactory(
				request.OptionInsecureSkipVerify(),
				request.OptionDebuglevel(2),
				request.OptionTimeout(5*time.Second),
				request.OptionDisableServiceConfig(),
			)
			require.NoError(t, err, "Failed to create request factory")

			opts := &LoginOptions{
				Username:    "test-user",
				Password:    "test-password",
				LoginType:   tt.loginType,
				IsAdmin:     false,
				ReqFactory:  reqFactory,
				Context:     context.Background(),
				Logger:      logger,
				Config:      globalConf,
				RuntimeOpts: runtimeOpts,
			}

			err = handleUserLogin(opts)
			if tt.expectError {
				if assert.Error(t, err, "Expected an error but got none") {
					fmt.Printf("❌ Expected Error: %v\n", err)
				}
			} else {
				if assert.NoError(t, err, "Unexpected error occurred") {
					fmt.Printf("✅ Test Passed: User login successful\n")
				}
			}
			printTestFooter()
		})
	}
}

func TestDetermineLoginType(t *testing.T) {
	tests := []struct {
		name         string
		provider     *config.ProviderLogin
		runtimeType  string
		expectedType string
	}{
		{
			name:         "use runtime type",
			provider:     nil,
			runtimeType:  "password",
			expectedType: "password",
		},
		{
			name: "use provider type",
			provider: &config.ProviderLogin{
				Provider:  "keycloak",
				LoginType: "password",
			},
			runtimeType:  "",
			expectedType: "password",
		},
		{
			name: "smart default for keycloak",
			provider: &config.ProviderLogin{
				Provider: "keycloak",
			},
			runtimeType:  "",
			expectedType: "password",
		},
		{
			name: "smart default for dex",
			provider: &config.ProviderLogin{
				Provider: "dex",
			},
			runtimeType:  "",
			expectedType: "redirectcode",
		},
		{
			name:         "fallback to password",
			provider:     nil,
			runtimeType:  "",
			expectedType: "password",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			printTestHeader(tt.name)

			loginType := determineLoginType(tt.provider, tt.runtimeType)
			if assert.Equal(t, tt.expectedType, loginType, "Login type should match expected value") {
				fmt.Printf("✅ Test Passed: Login type determined correctly as '%s'\n", loginType)
			}

			printTestFooter()
		})
	}
}

func TestCmdLogin(t *testing.T) {
	oldStdin := os.Stdin
	defer func() { os.Stdin = oldStdin }()

	conf, _ := setupTestConfig(t)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/auth/admin" && r.Method == http.MethodPost {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"admintoken": "test-admin-token",
			})
		} else {
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	conf.APIUrl = server.URL
	globalConf := config.GetCtlConfig()
	*globalConf = *conf

	tests := []struct {
		name        string
		args        []string
		setupInput  func() *os.File
		expectError bool
	}{
		{
			name:        "no username provided",
			args:        []string{},
			expectError: true,
		},
		{
			name: "valid admin login",
			args: []string{"admin"},
			setupInput: func() *os.File {
				r, w, _ := os.Pipe()
				_, _ = w.Write([]byte("admin-password\n"))
				_ = w.Close()
				return r
			},
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			printTestHeader(tt.name)

			if tt.setupInput != nil {
				os.Stdin = tt.setupInput()
			}

			globalRunOpts := config.GetCtlRuntimeConfig()
			globalRunOpts.HashFromStdin = true

			cmd := &cobra.Command{}
			err := CmdLogin(cmd, tt.args)
			if tt.expectError {
				if assert.Error(t, err, "Expected an error but got none") {
					fmt.Printf("❌ Expected Error: %v\n", err)
				}
			} else {
				if assert.NoError(t, err, "Unexpected error occurred") {
					fmt.Printf("✅ Test Passed: Login command successful\n")
				}
			}

			printTestFooter()

			globalRunOpts.HashFromStdin = false
		})
	}
}

func TestUpdateUserAuthInConfig(t *testing.T) {
	_, _ = setupTestConfig(t)

	tests := []struct {
		name        string
		provider    string
		loginType   string
		token       string
		username    string
		expectError bool
	}{
		{
			name:        "valid update",
			provider:    "keycloak",
			loginType:   "password",
			token:       "test-token",
			username:    "test-user",
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			printTestHeader(tt.name)

			err := updateUserAuthInConfig(tt.provider, tt.loginType, tt.token, tt.username)
			if tt.expectError {
				if assert.Error(t, err, "Expected an error but got none") {
					fmt.Printf("❌ Expected Error: %v\n", err)
				}
			} else {
				if assert.NoError(t, err, "Unexpected error occurred") {
					fmt.Printf("✅ Test Passed: User auth updated successfully\n")
				}
			}

			printTestFooter()
		})
	}
}

// setupGRPCTestServer sets up a test gRPC server with TLS
func setupGRPCTestServer(t *testing.T, cert tls.Certificate, setupMock func(*mockAuthServiceServer)) (string, func()) {
	t.Helper()

	mock := &mockAuthServiceServer{}
	if setupMock != nil {
		setupMock(mock)
	}

	registerServices := func(server *grpc.Server) {
		authsvc.RegisterAuthServiceServer(server, mock)
	}

	return SetupGRPCTestServer(t, cert, registerServices, true)
}

func setupTestLoginOptions(t *testing.T, baseConf *config.CtlConfig, baseRuntimeOpts *config.CtlRunOpts, serverURL string, isAdmin bool) *LoginOptions {
	t.Helper()

	conf := *baseConf
	conf.APIUrl = serverURL
	conf.InsecureSkipVerify = true

	runtimeOpts := *baseRuntimeOpts
	runtimeOpts.Timeout = 5
	runtimeOpts.GrpcIfPossible = true

	globalConf := config.GetCtlConfig()
	*globalConf = conf

	reqFactory, err := request.NewReqFactory(
		request.OptionInsecureSkipVerify(),
		request.OptionDebuglevel(2),
		request.OptionTimeout(time.Duration(runtimeOpts.Timeout)*time.Second),
	)
	require.NoError(t, err, "Failed to create request factory")

	username := "testuser"
	if isAdmin {
		username = "admin"
	}

	return &LoginOptions{
		Username:    username,
		Password:    "test-password",
		LoginType:   "password",
		IsAdmin:     isAdmin,
		ReqFactory:  reqFactory,
		Context:     context.Background(),
		Logger:      log.GetSubLogger("test"),
		Config:      globalConf,
		RuntimeOpts: &runtimeOpts,
	}
}

func TestHandleAdminLoginGRPC(t *testing.T) {
	baseConf, baseRuntimeOpts := setupTestConfig(t)

	// Generate TLS credentials for the test server
	cert, err := generateTestCertificate()
	require.NoError(t, err, "Failed to generate test certificate")

	tests := []struct {
		name         string
		setupMock    func(*mockAuthServiceServer)
		expectError  bool
		modifyConfig func(*config.CtlConfig)
	}{
		{
			name: "successful admin login via gRPC",
			setupMock: func(m *mockAuthServiceServer) {
				m.adminLoginFunc = func(ctx context.Context, req *authsvc.LoginAdminRequest) (*authsvc.LoginAdminResponse, error) {
					return &authsvc.LoginAdminResponse{
						Admintoken: "test-admin-token",
					}, nil
				}
			},
			expectError: false,
		},
		{
			name: "failed admin login via gRPC - invalid credentials",
			setupMock: func(m *mockAuthServiceServer) {
				m.adminLoginFunc = func(ctx context.Context, req *authsvc.LoginAdminRequest) (*authsvc.LoginAdminResponse, error) {
					errStr := "invalid credentials"
					return &authsvc.LoginAdminResponse{
						Error: &errStr,
					}, nil
				}
			},
			expectError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			printTestHeader(tt.name)

			serverURL, cleanup := setupGRPCTestServer(t, cert, tt.setupMock)
			defer cleanup()

			opts := setupTestLoginOptions(t, baseConf, baseRuntimeOpts, serverURL, true)

			// Test the login
			err = handleAdminLogin(opts)
			if tt.expectError {
				if assert.Error(t, err, "Expected an error but got none") {
					if !strings.Contains(err.Error(), "invalid credentials") {
						t.Errorf("Expected 'invalid credentials' error, got: %v", err)
					}
					fmt.Printf("❌ Expected Error: %v\n", err)
				}
			} else {
				if assert.NoError(t, err, "Unexpected error occurred") {
					fmt.Printf("✅ Test Passed: Admin login successful via gRPC\n")
				}
			}

			printTestFooter()
		})
	}
}

func TestHandleUserPasswordLoginGRPC(t *testing.T) {
	baseConf, baseRuntimeOpts := setupTestConfig(t)

	// Generate TLS credentials for the test server
	cert, err := generateTestCertificate()
	require.NoError(t, err, "Failed to generate test certificate")

	tests := []struct {
		name         string
		setupMock    func(*mockAuthServiceServer)
		expectError  bool
		modifyConfig func(*config.CtlConfig)
	}{
		{
			name: "successful user login via gRPC",
			setupMock: func(m *mockAuthServiceServer) {
				m.userLoginFunc = func(ctx context.Context, req *authsvc.LoginWithSecretRequest) (*authsvc.LoginWithSecretResponse, error) {
					return &authsvc.LoginWithSecretResponse{
						Token:    "test-user-token",
						Provider: "keycloak",
					}, nil
				}
			},
			expectError: false,
		},
		{
			name: "failed user login via gRPC - invalid credentials",
			setupMock: func(m *mockAuthServiceServer) {
				m.userLoginFunc = func(ctx context.Context, req *authsvc.LoginWithSecretRequest) (*authsvc.LoginWithSecretResponse, error) {
					errStr := "invalid credentials"
					return &authsvc.LoginWithSecretResponse{
						Error: &errStr,
					}, nil
				}
			},
			expectError: true,
		},
		{
			name: "failed user login via gRPC - empty token",
			setupMock: func(m *mockAuthServiceServer) {
				m.userLoginFunc = func(ctx context.Context, req *authsvc.LoginWithSecretRequest) (*authsvc.LoginWithSecretResponse, error) {
					return &authsvc.LoginWithSecretResponse{
						Token:    "",
						Provider: "keycloak",
					}, nil
				}
			},
			expectError: true,
		},
		{
			name: "failed user login via gRPC - server error",
			setupMock: func(m *mockAuthServiceServer) {
				m.userLoginFunc = func(ctx context.Context, req *authsvc.LoginWithSecretRequest) (*authsvc.LoginWithSecretResponse, error) {
					return nil, fmt.Errorf("internal server error")
				}
			},
			expectError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			printTestHeader(tt.name)

			serverURL, cleanup := setupGRPCTestServer(t, cert, tt.setupMock)
			defer cleanup()

			opts := setupTestLoginOptions(t, baseConf, baseRuntimeOpts, serverURL, false)

			// Create login request data
			logindat := &authsvc.LoginWithSecretRequest{
				Identity: opts.Username,
				Secret:   opts.Password,
			}

			// Test the login
			err = handleUserPasswordLoginGRPC(opts, logindat)
			if tt.expectError {
				if assert.Error(t, err, "Expected an error but got none") {
					fmt.Printf("❌ Expected Error: %v\n", err)
				}
			} else {
				if assert.NoError(t, err, "Unexpected error occurred") {
					fmt.Printf("✅ Test Passed: User login successful via gRPC\n")
				}
			}

			printTestFooter()
		})
	}
}
