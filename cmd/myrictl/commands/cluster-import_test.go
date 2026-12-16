// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/myriplane/config"
	"github.com/myriplane/log"
	clusterspec "github.com/myriplane/pkg/apispec/v1/cluster"
	"github.com/myriplane/pkg/utils/request"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.izuma.io/conftagz"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/yaml.v3"
)

type KubeConfigCluster struct {
	CertificateAuthorityData string `yaml:"certificate-authority-data,omitempty"`
	Server                   string `yaml:"server"`
}

type KubeConfigContext struct {
	Cluster string `yaml:"cluster"`
	User    string `yaml:"user"`
}

type KubeConfigUser struct {
	ClientCertificateData string `yaml:"client-certificate-data,omitempty"`
	ClientKeyData         string `yaml:"client-key-data,omitempty"`
	Token                 string `yaml:"token,omitempty"`
}

type KubeConfig struct {
	APIVersion     string `yaml:"apiVersion"`
	Kind           string `yaml:"kind"`
	CurrentContext string `yaml:"current-context"`
	Clusters       []struct {
		Name    string            `yaml:"name"`
		Cluster KubeConfigCluster `yaml:"cluster"`
	} `yaml:"clusters"`
	Contexts []struct {
		Name    string            `yaml:"name"`
		Context KubeConfigContext `yaml:"context"`
	} `yaml:"contexts"`
	Users []struct {
		Name string         `yaml:"name"`
		User KubeConfigUser `yaml:"user"`
	} `yaml:"users"`
	Preferences map[string]interface{} `yaml:"preferences"`
}

func generateTestKubeconfig(clusterName string) (string, error) {
	cert, err := generateTestCertificate()
	if err != nil {
		return "", fmt.Errorf("failed to generate test certificate: %v", err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{
		Type:  "CERTIFICATE",
		Bytes: cert.Certificate[0],
	})
	keyPEM := pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(cert.PrivateKey.(*rsa.PrivateKey)),
	})

	caCertB64 := base64.StdEncoding.EncodeToString(certPEM)
	clientCertB64 := base64.StdEncoding.EncodeToString(certPEM)
	clientKeyB64 := base64.StdEncoding.EncodeToString(keyPEM)

	contextName := fmt.Sprintf("%s-context", clusterName)
	userName := fmt.Sprintf("%s-admin", clusterName)

	config := KubeConfig{
		APIVersion:     "v1",
		Kind:           "Config",
		CurrentContext: contextName,
		Clusters: []struct {
			Name    string            `yaml:"name"`
			Cluster KubeConfigCluster `yaml:"cluster"`
		}{
			{
				Name: clusterName,
				Cluster: KubeConfigCluster{
					CertificateAuthorityData: caCertB64,
					Server:                   fmt.Sprintf("https://%s:6443", clusterName),
				},
			},
		},
		Contexts: []struct {
			Name    string            `yaml:"name"`
			Context KubeConfigContext `yaml:"context"`
		}{
			{
				Name: contextName,
				Context: KubeConfigContext{
					Cluster: clusterName,
					User:    userName,
				},
			},
		},
		Users: []struct {
			Name string         `yaml:"name"`
			User KubeConfigUser `yaml:"user"`
		}{
			{
				Name: userName,
				User: KubeConfigUser{
					ClientCertificateData: clientCertB64,
					ClientKeyData:         clientKeyB64,
				},
			},
		},
		Preferences: make(map[string]interface{}),
	}

	yamlData, err := yaml.Marshal(config)
	if err != nil {
		return "", fmt.Errorf("failed to marshal kubeconfig: %v", err)
	}

	return string(yamlData), nil
}

func generateSimpleTestKubeconfig(clusterName string) string {
	contextName := fmt.Sprintf("%s-context", clusterName)
	userName := fmt.Sprintf("%s-admin", clusterName)

	config := KubeConfig{
		APIVersion:     "v1",
		Kind:           "Config",
		CurrentContext: contextName,
		Clusters: []struct {
			Name    string            `yaml:"name"`
			Cluster KubeConfigCluster `yaml:"cluster"`
		}{
			{
				Name: clusterName,
				Cluster: KubeConfigCluster{
					Server: fmt.Sprintf("https://%s:6443", clusterName),
				},
			},
		},
		Contexts: []struct {
			Name    string            `yaml:"name"`
			Context KubeConfigContext `yaml:"context"`
		}{
			{
				Name: contextName,
				Context: KubeConfigContext{
					Cluster: clusterName,
					User:    userName,
				},
			},
		},
		Users: []struct {
			Name string         `yaml:"name"`
			User KubeConfigUser `yaml:"user"`
		}{
			{
				Name: userName,
				User: KubeConfigUser{
					Token: "test-token",
				},
			},
		},
		Preferences: make(map[string]interface{}),
	}

	yamlData, err := yaml.Marshal(config)
	if err != nil {
		panic(fmt.Sprintf("failed to marshal simple kubeconfig: %v", err))
	}

	return string(yamlData)
}

func setupClusterImportTestConfig(t *testing.T) (*config.CtlConfig, *config.CtlRunOpts) {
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
	importCmd := &cobra.Command{
		Use:   "import",
		Short: "import cluster",
		RunE:  CmdClusterImport,
	}
	rootCmd.AddCommand(importCmd)

	conftagz.RegisterCobraCmd("root", rootCmd)
	conftagz.RegisterCobraCmd("import", importCmd)

	config.GetCtlConfigFiles().ConfPath = configPath

	initialConfig := &config.CtlConfig{
		APIUrl:             "https://myriplane.test",
		InsecureSkipVerify: true,
		Debug:              true,
	}
	fmt.Printf("initialConfig buddy %v\n", initialConfig)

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

	// Get the processed config
	processedConfig := config.GetCtlConfig()
	fmt.Printf("processedConfig buddy %v\n", processedConfig)
	runtimeOpts := &config.CtlRunOpts{
		Timeout:        30,
		GrpcIfPossible: true,
	}

	return processedConfig, runtimeOpts
}

type mockClusterServiceServer struct {
	clusterspec.UnimplementedClusterServiceServer
	t           *testing.T
	shouldError bool
}

func (m *mockClusterServiceServer) ClusterImport(ctx context.Context, req *clusterspec.ImportClusterRequest) (*clusterspec.ImportClusterResponse, error) {
	if m.shouldError {
		return nil, status.Error(codes.Internal, "mock error")
	}

	assert.NotNil(m.t, req, "Request should not be nil")
	assert.NotEmpty(m.t, req.ClusterName, "Cluster name should not be empty")
	assert.NotEmpty(m.t, req.Urls, "URLs should not be empty")

	m.t.Logf("Received cluster import request: name=%s, urls=%v", req.ClusterName, req.Urls)

	return &clusterspec.ImportClusterResponse{
		Status:    "success",
		ClusterId: "test-cluster-id",
		ReqId:     "test-req-id",
	}, nil
}

func TestClusterImporter_validateConfig(t *testing.T) {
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

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			printTestHeader(tt.name)

			logger := log.GetSubLogger("test")
			importer := &ClusterImporter{
				logger: logger,
				config: tt.config,
			}

			err := importer.validateConfig()
			if tt.expectError {
				if assert.Error(t, err) {
					fmt.Printf("❌ Expected Error: %v\n", err)
				}
			} else {
				if assert.NoError(t, err) {
					fmt.Printf("✅ Test Passed: Config validation successful\n")
				}
			}

			printTestFooter()
		})
	}
}

func TestClusterImporter_getOverwriteIdentity(t *testing.T) {
	tests := []struct {
		name           string
		overwriteInfo  string
		expectedResult string
	}{
		{
			name:           "empty overwrite info",
			overwriteInfo:  "",
			expectedResult: "",
		},
		{
			name:           "non-uuid overwrite info",
			overwriteInfo:  "test-cluster",
			expectedResult: "test-cluster",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			printTestHeader(tt.name)

			logger := log.GetSubLogger("test")
			importer := &ClusterImporter{
				logger: logger,
				runtimeConfig: &config.CtlRunOpts{
					OverwriteClusterInfo: tt.overwriteInfo,
				},
			}

			result := importer.getOverwriteIdentity()
			if assert.Equal(t, tt.expectedResult, result) {
				fmt.Printf("✅ Test Passed: Overwrite identity matches expected value: %s\n", result)
			}

			printTestFooter()
		})
	}
}

func TestClusterImporter_importViaGRPC(t *testing.T) {
	tests := []struct {
		name           string
		kubeconfigPath string
		clusterName    string
		shouldError    bool
	}{
		{
			name:           "valid kubeconfig",
			kubeconfigPath: "testdata/valid-kubeconfig.yaml",
			clusterName:    "test-cluster",
			shouldError:    false,
		},
		{
			name:           "invalid kubeconfig path",
			kubeconfigPath: "testdata/nonexistent.yaml",
			clusterName:    "test-cluster",
			shouldError:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			printTestHeader(tt.name)

			conf, runtimeConf := setupClusterImportTestConfig(t)

			if !tt.shouldError {
				err := os.MkdirAll("testdata", 0755)
				require.NoError(t, err)

				kubeconfig, err := generateTestKubeconfig(tt.clusterName)
				require.NoError(t, err)
				err = os.WriteFile(tt.kubeconfigPath, []byte(kubeconfig), 0644)
				require.NoError(t, err)
				t.Cleanup(func() {
					_ = os.RemoveAll("testdata")
				})
			}

			mockServer := &mockClusterServiceServer{
				t:           t,
				shouldError: tt.shouldError,
			}

			serverAddr, cleanup := setupClusterGRPCServer(t, mockServer)
			defer cleanup()

			// Update config with test server URL and ensure it's using gRPC
			conf.APIUrl = serverAddr
			conf.InsecureSkipVerify = true

			logger := log.GetSubLogger("test")
			reqFactory, err := request.NewReqFactory(
				request.OptionInsecureSkipVerify(),
				request.OptionDebuglevel(2),
				request.OptionTimeout(5*time.Second),
			)
			require.NoError(t, err)

			importer := NewClusterImporter(logger, conf, runtimeConf, reqFactory)

			err = importer.importViaGRPC(context.Background(), []string{tt.kubeconfigPath})
			if tt.shouldError {
				if assert.Error(t, err) {
					fmt.Printf("❌ Expected Error: %v\n", err)
				}
			} else {
				if assert.NoError(t, err) {
					fmt.Printf("✅ Test Passed: Cluster import successful via gRPC\n")
				}
			}

			printTestFooter()
		})
	}
}

func TestClusterImporter_importViaHTTP(t *testing.T) {
	tests := []struct {
		name           string
		kubeconfigPath string
		serverResponse int
		shouldError    bool
	}{
		{
			name:           "successful import",
			kubeconfigPath: "testdata/valid-kubeconfig.yaml",
			serverResponse: http.StatusOK,
			shouldError:    false,
		},
		{
			name:           "server error",
			kubeconfigPath: "testdata/valid-kubeconfig.yaml",
			serverResponse: http.StatusInternalServerError,
			shouldError:    true,
		},
		{
			name:           "invalid kubeconfig path",
			kubeconfigPath: "testdata/nonexistent.yaml",
			serverResponse: http.StatusOK,
			shouldError:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			printTestHeader(tt.name)

			conf, runtimeConf := setupClusterImportTestConfig(t)

			if tt.kubeconfigPath == "testdata/valid-kubeconfig.yaml" {
				err := os.MkdirAll("testdata", 0755)
				require.NoError(t, err)

				kubeconfig := generateSimpleTestKubeconfig("test-server")
				err = os.WriteFile(tt.kubeconfigPath, []byte(kubeconfig), 0644)
				require.NoError(t, err)
				t.Cleanup(func() {
					_ = os.RemoveAll("testdata")
				})
			}

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.serverResponse)
				if tt.serverResponse == http.StatusOK {
					_, _ = w.Write([]byte(`{"status":"success","cluster_id":"test-cluster-id","req_id":"test-req-id"}`))
				} else {
					_, _ = w.Write([]byte(`{"error":"Internal server error"}`))
				}
			}))
			defer server.Close()

			conf.APIUrl = server.URL

			logger := log.GetSubLogger("test")
			reqFactory, err := request.NewReqFactory()
			require.NoError(t, err)

			importer := NewClusterImporter(logger, conf, runtimeConf, reqFactory)

			err = importer.importViaHTTP(context.Background(), []string{tt.kubeconfigPath})
			if tt.shouldError {
				if assert.Error(t, err) {
					fmt.Printf("❌ Expected Error: %v\n", err)
				}
			} else {
				if assert.NoError(t, err) {
					fmt.Printf("✅ Test Passed: Cluster import successful via HTTP\n")
				}
			}

			printTestFooter()
		})
	}
}

func TestCmdClusterImport(t *testing.T) {
	tests := []struct {
		name        string
		args        []string
		expectError bool
	}{
		{
			name:        "no args",
			args:        []string{},
			expectError: true,
		},
		{
			name:        "valid args",
			args:        []string{"testdata/valid-kubeconfig.yaml"},
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			printTestHeader(tt.name)

			conf, _ := setupClusterImportTestConfig(t)

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v1/clusters/import" && r.Method == http.MethodPost {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusOK)
					_ = json.NewEncoder(w).Encode(map[string]interface{}{
						"status":     "success",
						"cluster_id": "test-cluster-id",
						"req_id":     "test-req-id",
					})
				} else {
					http.NotFound(w, r)
				}
			}))
			defer server.Close()

			conf.APIUrl = server.URL
			conf.InsecureSkipVerify = true
			globalConf := config.GetCtlConfig()
			*globalConf = *conf

			if len(tt.args) > 0 {
				err := os.MkdirAll("testdata", 0755)
				require.NoError(t, err)

				kubeconfig := generateSimpleTestKubeconfig("test-server")
				err = os.WriteFile(tt.args[0], []byte(kubeconfig), 0644)
				require.NoError(t, err)
				t.Cleanup(func() {
					_ = os.RemoveAll("testdata")
				})
			}

			cmd := &cobra.Command{
				Use: "import",
			}

			fmt.Printf("args %v\n", tt.args)
			err := CmdClusterImport(cmd, tt.args)
			if tt.expectError {
				if assert.Error(t, err) {
					fmt.Printf("❌ Expected Error: %v\n", err)
				}
			} else {
				if assert.NoError(t, err) {
					fmt.Printf("✅ Test Passed: Cluster import command successful\n")
				}
			}

			printTestFooter()
		})
	}
}

// setupClusterGRPCServer creates and starts a gRPC server
func setupClusterGRPCServer(t *testing.T, mockServer *mockClusterServiceServer) (string, func()) {
	t.Helper()

	// Generate TLS certificate
	cert, err := generateTestCertificate()
	require.NoError(t, err, "Failed to generate test certificate")

	registerServices := func(server *grpc.Server) {
		clusterspec.RegisterClusterServiceServer(server, mockServer)
	}

	return SetupGRPCTestServer(t, cert, registerServices, false)
}
