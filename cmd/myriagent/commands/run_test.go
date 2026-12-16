// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"os"
	"testing"
	"time"

	"github.com/myriplane/config"
	"github.com/myriplane/log"
	mq "github.com/myriplane/pkg/agent/mq"
	agentctl "github.com/myriplane/pkg/internalapispec/v1/agentctl"
	"github.com/myriplane/pkg/monitor"
	"github.com/myriplane/pkg/network"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"google.golang.org/grpc"
	"k8s.io/apimachinery/pkg/version"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
)

// Mock implementations

// MockK8sClient mocks the Kubernetes client
type MockK8sClient struct {
	mock.Mock
	kubernetes.Interface
}

func (m *MockK8sClient) Discovery() discovery.DiscoveryInterface {
	args := m.Called()
	if disc := args.Get(0); disc != nil {
		return disc.(discovery.DiscoveryInterface)
	}
	return nil
}

// MockDiscovery mocks the Discovery interface
type MockDiscovery struct {
	mock.Mock
	discovery.DiscoveryInterface
}

func (m *MockDiscovery) ServerVersion() (*version.Info, error) {
	args := m.Called()
	if ver := args.Get(0); ver != nil {
		return ver.(*version.Info), args.Error(1)
	}
	return nil, args.Error(1)
}

// MockDynamicClient mocks the dynamic client
type MockDynamicClient struct {
	mock.Mock
	dynamic.Interface
}

// MockAgentControlServiceClient mocks the gRPC client
type MockAgentControlServiceClient struct {
	mock.Mock
}

func (m *MockAgentControlServiceClient) Status(ctx context.Context, in *agentctl.StatusRequest, opts ...grpc.CallOption) (*agentctl.StatusResponse, error) {
	args := m.Called(ctx, in, opts)
	if resp := args.Get(0); resp != nil {
		return resp.(*agentctl.StatusResponse), args.Error(1)
	}
	return nil, args.Error(1)
}

func (m *MockAgentControlServiceClient) Register(ctx context.Context, in *agentctl.RegisterRequest, opts ...grpc.CallOption) (*agentctl.RegisterResponse, error) {
	args := m.Called(ctx, in, opts)
	if resp := args.Get(0); resp != nil {
		return resp.(*agentctl.RegisterResponse), args.Error(1)
	}
	return nil, args.Error(1)
}

func (m *MockAgentControlServiceClient) HeartBeat(ctx context.Context, in *agentctl.HeartBeatRequest, opts ...grpc.CallOption) (*agentctl.HeartBeatResponse, error) {
	args := m.Called(ctx, in, opts)
	if resp := args.Get(0); resp != nil {
		return resp.(*agentctl.HeartBeatResponse), args.Error(1)
	}
	return nil, args.Error(1)
}

func (m *MockAgentControlServiceClient) TaskChannel(ctx context.Context, opts ...grpc.CallOption) (agentctl.AgentControlService_TaskChannelClient, error) {
	args := m.Called(ctx, opts)
	if stream := args.Get(0); stream != nil {
		return stream.(agentctl.AgentControlService_TaskChannelClient), args.Error(1)
	}
	return nil, args.Error(1)
}

// MockTaskChannelClient mocks the bidirectional stream
type MockTaskChannelClient struct {
	mock.Mock
	grpc.ClientStream
}

func (m *MockTaskChannelClient) Send(msg *agentctl.StreamMessage) error {
	args := m.Called(msg)
	return args.Error(0)
}

func (m *MockTaskChannelClient) Recv() (*agentctl.StreamMessage, error) {
	args := m.Called()
	if msg := args.Get(0); msg != nil {
		return msg.(*agentctl.StreamMessage), args.Error(1)
	}
	return nil, args.Error(1)
}

func (m *MockTaskChannelClient) CloseSend() error {
	args := m.Called()
	return args.Error(0)
}

// Test helper functions

func setupTestLogger() {
	log.GetSubLogger("agent-run")
}

func generateTestCertificates(commonName string) (caPEM, certPEM, keyPEM string, err error) {
	// Generate CA
	caPrivKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", "", err
	}

	caTemplate := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject: pkix.Name{
			Organization: []string{"Test CA"},
			CommonName:   "Test CA",
		},
		NotBefore:             time.Now(),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}

	caDER, err := x509.CreateCertificate(rand.Reader, &caTemplate, &caTemplate, &caPrivKey.PublicKey, caPrivKey)
	if err != nil {
		return "", "", "", err
	}

	caPEMBlock := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})

	// Generate server/client certificate
	privKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", "", err
	}

	certTemplate := x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject: pkix.Name{
			Organization: []string{"Test Org"},
			CommonName:   commonName,
		},
		NotBefore:   time.Now(),
		NotAfter:    time.Now().Add(24 * time.Hour),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
	}

	certDER, err := x509.CreateCertificate(rand.Reader, &certTemplate, &caTemplate, &privKey.PublicKey, caPrivKey)
	if err != nil {
		return "", "", "", err
	}

	certPEMBlock := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})

	privKeyBytes, err := x509.MarshalECPrivateKey(privKey)
	if err != nil {
		return "", "", "", err
	}
	keyPEMBlock := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: privKeyBytes})

	return string(caPEMBlock), string(certPEMBlock), string(keyPEMBlock), nil
}

// Test functions

func TestInitTunablesWithDefaults(t *testing.T) {
	setupTestLogger()

	err := initTunablesWithDefaults()
	assert.NoError(t, err, "initTunablesWithDefaults should succeed")
}

func TestGetComponentStatus(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		expected string
	}{
		{
			name:     "healthy component",
			err:      nil,
			expected: "healthy",
		},
		{
			name:     "unhealthy component",
			err:      errors.New("test error"),
			expected: "unhealthy",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := getComponentStatus(tt.err)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestSetup(t *testing.T) {
	// Save original setup
	originalSetup := setup
	defer func() {
		setup = originalSetup
	}()

	t.Run("panic when not initialized", func(t *testing.T) {
		setup = nil
		assert.Panics(t, func() {
			Setup()
		}, "Setup should panic when not initialized")
	})

	t.Run("return setup when initialized", func(t *testing.T) {
		mockK8s := &MockK8sClient{}
		mockDynamic := &MockDynamicClient{}
		setup = &AgentServiceSetup{
			k8sClient:     mockK8s,
			dynamicClient: mockDynamic,
		}
		result := Setup()
		assert.NotNil(t, result)
		assert.Equal(t, setup, result)
	})
}

func TestGetVCMonitor(t *testing.T) {
	setupTestLogger()

	mockK8s := &MockK8sClient{}
	mockDynamic := &MockDynamicClient{}
	mockMonitor := &monitor.VirtualClusterMonitor{}

	s := &AgentServiceSetup{
		k8sClient:     mockK8s,
		dynamicClient: mockDynamic,
		vcMonitor:     mockMonitor,
	}

	result := s.GetVCMonitor()
	assert.Equal(t, mockMonitor, result)
}

func TestGetAgentHealth(t *testing.T) {
	setupTestLogger()

	// Save original setup
	originalSetup := setup
	defer func() {
		setup = originalSetup
	}()

	t.Run("healthy agent", func(t *testing.T) {
		mockK8s := &MockK8sClient{}
		mockDiscovery := &MockDiscovery{}
		mockDynamic := &MockDynamicClient{}

		mockK8s.On("Discovery").Return(mockDiscovery)
		mockDiscovery.On("ServerVersion").Return(&version.Info{GitVersion: "v1.28.0"}, nil)

		setup = &AgentServiceSetup{
			k8sClient:     mockK8s,
			dynamicClient: mockDynamic,
		}

		health := GetAgentHealth()
		assert.NotNil(t, health)
		assert.Equal(t, "healthy", health["overall_status"])
		assert.NotEqual(t, int64(0), health["last_successful_k8s_call"])

		mockK8s.AssertExpectations(t)
		mockDiscovery.AssertExpectations(t)
	})

	t.Run("unhealthy agent - k8s error", func(t *testing.T) {
		mockK8s := &MockK8sClient{}
		mockDiscovery := &MockDiscovery{}
		mockDynamic := &MockDynamicClient{}

		mockK8s.On("Discovery").Return(mockDiscovery)
		mockDiscovery.On("ServerVersion").Return(nil, errors.New("connection refused"))

		setup = &AgentServiceSetup{
			k8sClient:     mockK8s,
			dynamicClient: mockDynamic,
		}

		health := GetAgentHealth()
		assert.NotNil(t, health)
		assert.Equal(t, "unhealthy", health["overall_status"])
		assert.Equal(t, int64(0), health["last_successful_k8s_call"])

		warnings := health["warnings"].([]string)
		assert.Greater(t, len(warnings), 0)

		mockK8s.AssertExpectations(t)
		mockDiscovery.AssertExpectations(t)
	})
}

func TestSendHeartBeat(t *testing.T) {
	setupTestLogger()
	logger := log.GetSubLogger("test")

	t.Run("successful heartbeat", func(t *testing.T) {
		mockClient := &MockAgentControlServiceClient{}
		mockClient.On("HeartBeat", mock.Anything, mock.AnythingOfType("*agentctl.HeartBeatRequest"), mock.Anything).
			Return(&agentctl.HeartBeatResponse{
				Status:          "ok",
				ServerTimestamp: time.Now().UnixNano(),
			}, nil)

		sendHeartBeat(mockClient, "instance-1", "myri-1", logger)

		mockClient.AssertExpectations(t)
	})

	t.Run("heartbeat with open_stream message", func(t *testing.T) {
		mockClient := &MockAgentControlServiceClient{}
		mockClient.On("HeartBeat", mock.Anything, mock.AnythingOfType("*agentctl.HeartBeatRequest"), mock.Anything).
			Return(&agentctl.HeartBeatResponse{
				Status:          "ok",
				Message:         "open_stream",
				ServerTimestamp: time.Now().UnixNano(),
			}, nil)

		// Mock the TaskChannel call that will be triggered by the goroutine
		// Return an error to prevent infinite loop in the goroutine
		mockClient.On("TaskChannel", mock.Anything, mock.Anything).
			Return(nil, errors.New("test connection failed"))

		// Note: This will trigger a goroutine that calls runTaskChannelExponentialBackoff
		sendHeartBeat(mockClient, "instance-1", "myri-1", logger)

		// Give goroutine time to start
		time.Sleep(100 * time.Millisecond)

		mockClient.AssertExpectations(t)
	})

	t.Run("heartbeat error", func(t *testing.T) {
		mockClient := &MockAgentControlServiceClient{}
		mockClient.On("HeartBeat", mock.Anything, mock.AnythingOfType("*agentctl.HeartBeatRequest"), mock.Anything).
			Return(nil, errors.New("connection error"))

		sendHeartBeat(mockClient, "instance-1", "myri-1", logger)

		mockClient.AssertExpectations(t)
	})
}

func TestSendStatusUpdate(t *testing.T) {
	setupTestLogger()
	logger := log.GetSubLogger("test")

	// Save original setup
	originalSetup := setup
	defer func() {
		setup = originalSetup
	}()

	// Setup mock K8s client for GetAgentHealth
	mockK8s := &MockK8sClient{}
	mockDiscovery := &MockDiscovery{}
	mockDynamic := &MockDynamicClient{}

	mockK8s.On("Discovery").Return(mockDiscovery)
	mockDiscovery.On("ServerVersion").Return(&version.Info{GitVersion: "v1.28.0"}, nil)

	setup = &AgentServiceSetup{
		k8sClient:     mockK8s,
		dynamicClient: mockDynamic,
	}

	t.Run("successful status update", func(t *testing.T) {
		mockClient := &MockAgentControlServiceClient{}
		mockClient.On("Status", mock.Anything, mock.AnythingOfType("*agentctl.StatusRequest"), mock.Anything).
			Return(&agentctl.StatusResponse{
				Status: "ok",
			}, nil)

		startTime := time.Now().Add(-1 * time.Hour)
		sendStatusUpdate(mockClient, "instance-1", startTime, logger, "full")

		mockClient.AssertExpectations(t)
	})

	t.Run("status update with actions", func(t *testing.T) {
		mockClient := &MockAgentControlServiceClient{}
		mockClient.On("Status", mock.Anything, mock.AnythingOfType("*agentctl.StatusRequest"), mock.Anything).
			Return(&agentctl.StatusResponse{
				Status: "ok",
				Actions: []*agentctl.AgentActionRequest{
					{Action: "test_action"},
				},
			}, nil)

		startTime := time.Now().Add(-1 * time.Hour)
		sendStatusUpdate(mockClient, "instance-1", startTime, logger, "full")

		// Give time for goroutine to process
		time.Sleep(100 * time.Millisecond)

		mockClient.AssertExpectations(t)
	})

	t.Run("status update error", func(t *testing.T) {
		mockClient := &MockAgentControlServiceClient{}
		mockClient.On("Status", mock.Anything, mock.AnythingOfType("*agentctl.StatusRequest"), mock.Anything).
			Return(nil, errors.New("connection error"))

		startTime := time.Now().Add(-1 * time.Hour)
		sendStatusUpdate(mockClient, "instance-1", startTime, logger, "full")

		mockClient.AssertExpectations(t)
	})

	mockK8s.AssertExpectations(t)
	mockDiscovery.AssertExpectations(t)
}

func TestProcessAction(t *testing.T) {
	setupTestLogger()
	logger := log.GetSubLogger("test")

	action := &agentctl.AgentActionRequest{
		Action: "test_action",
	}

	// This function just logs, so we're mainly testing it doesn't panic
	processAction(action, "instance-1", logger)
}

func TestCreateGRPCConnection(t *testing.T) {
	setupTestLogger()
	logger := log.GetSubLogger("test")

	t.Run("invalid certificate", func(t *testing.T) {
		config := &config.AgentConfig{
			MyriplaneEndpoint: "localhost:50051",
			MyriplaneServerID: "test-server",
			CA:                "invalid-ca",
			Cert:              "invalid-cert",
			Key:               "invalid-key",
		}

		conn, err := createGRPCConnection(config, logger)
		assert.Error(t, err)
		assert.Nil(t, conn)
	})

	t.Run("invalid CA", func(t *testing.T) {
		// Generate valid cert and key but invalid CA
		_, certPEM, keyPEM, err := generateTestCertificates("test-server")
		assert.NoError(t, err)

		config := &config.AgentConfig{
			MyriplaneEndpoint: "localhost:50051",
			MyriplaneServerID: "test-server",
			CA:                "invalid-ca",
			Cert:              certPEM,
			Key:               keyPEM,
		}

		conn, err := createGRPCConnection(config, logger)
		assert.Error(t, err)
		assert.Nil(t, conn)
		assert.Contains(t, err.Error(), "failed to add server CA's certificate")
	})

	// Note: Testing successful connection requires a running gRPC server
	// which is beyond the scope of unit tests
}

func TestSendWithRetry(t *testing.T) {
	setupTestLogger()
	logger := log.GetSubLogger("test")

	msg := &agentctl.StreamMessage{
		MyriId: "test-myri",
		Msg:    &agentctl.StreamMessage_Ping{Ping: &agentctl.Ping{Ts: time.Now().UnixNano()}},
	}

	t.Run("successful send on first attempt", func(t *testing.T) {
		mockStream := &MockTaskChannelClient{}
		mockStream.On("Send", msg).Return(nil).Once()

		err := sendWithRetry(msg, mockStream, logger)
		assert.NoError(t, err)

		mockStream.AssertExpectations(t)
	})

	t.Run("successful send after retries", func(t *testing.T) {
		mockStream := &MockTaskChannelClient{}
		mockStream.On("Send", msg).Return(errors.New("temp error")).Times(2)
		mockStream.On("Send", msg).Return(nil).Once()

		err := sendWithRetry(msg, mockStream, logger)
		assert.NoError(t, err)

		mockStream.AssertExpectations(t)
	})

	t.Run("fail after max retries", func(t *testing.T) {
		mockStream := &MockTaskChannelClient{}
		mockStream.On("Send", msg).Return(errors.New("persistent error")).Times(MAX_RETRY_ATTEMPTS)

		err := sendWithRetry(msg, mockStream, logger)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "send failed after")

		mockStream.AssertExpectations(t)
	})
}

func TestVerifyServerCertificateCN(t *testing.T) {
	setupTestLogger()
	logger := log.GetSubLogger("test")

	t.Run("no certificates", func(t *testing.T) {
		certs := []*x509.Certificate{}
		caCertPool := x509.NewCertPool()

		err := verifyServerCertificateCN(certs, caCertPool, "test-server", logger)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "no certificates provided")
	})

	t.Run("invalid certificate chain", func(t *testing.T) {
		// Create a self-signed certificate
		privKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		assert.NoError(t, err)

		template := x509.Certificate{
			SerialNumber: big.NewInt(1),
			Subject: pkix.Name{
				Organization: []string{"Test"},
				CommonName:   "test-server",
			},
			NotBefore:   time.Now(),
			NotAfter:    time.Now().Add(24 * time.Hour),
			KeyUsage:    x509.KeyUsageDigitalSignature,
			ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		}

		certDER, err := x509.CreateCertificate(rand.Reader, &template, &template, &privKey.PublicKey, privKey)
		assert.NoError(t, err)

		cert, err := x509.ParseCertificate(certDER)
		assert.NoError(t, err)

		caCertPool := x509.NewCertPool()

		err = verifyServerCertificateCN([]*x509.Certificate{cert}, caCertPool, "test-server", logger)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "certificate verification failed")
	})

	t.Run("CN mismatch", func(t *testing.T) {
		// Generate valid CA and certificate
		caPEM, certPEM, _, err := generateTestCertificates("wrong-server")
		assert.NoError(t, err)

		// Parse CA cert
		block, _ := pem.Decode([]byte(caPEM))
		caCert, err := x509.ParseCertificate(block.Bytes)
		assert.NoError(t, err)

		caCertPool := x509.NewCertPool()
		caCertPool.AddCert(caCert)

		// Parse server cert
		block, _ = pem.Decode([]byte(certPEM))
		serverCert, err := x509.ParseCertificate(block.Bytes)
		assert.NoError(t, err)

		err = verifyServerCertificateCN([]*x509.Certificate{serverCert}, caCertPool, "test-server", logger)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "does not match expected myri_id")
	})

	t.Run("valid certificate", func(t *testing.T) {
		// Generate valid CA and certificate with matching CN
		caPEM, certPEM, _, err := generateTestCertificates("test-server")
		assert.NoError(t, err)

		// Parse CA cert
		block, _ := pem.Decode([]byte(caPEM))
		caCert, err := x509.ParseCertificate(block.Bytes)
		assert.NoError(t, err)

		caCertPool := x509.NewCertPool()
		caCertPool.AddCert(caCert)

		// Parse server cert
		block, _ = pem.Decode([]byte(certPEM))
		serverCert, err := x509.ParseCertificate(block.Bytes)
		assert.NoError(t, err)

		err = verifyServerCertificateCN([]*x509.Certificate{serverCert}, caCertPool, "test-server", logger)
		assert.NoError(t, err)
	})
}

func TestStartOutgoingWorkers(t *testing.T) {
	setupTestLogger()
	logger := log.GetSubLogger("test")

	t.Run("worker processes messages", func(t *testing.T) {
		// Create a temporary directory for the queue
		tmpDir, err := os.MkdirTemp("", "test-queue-*")
		assert.NoError(t, err)
		defer func() { _ = os.RemoveAll(tmpDir) }()

		queuePath := tmpDir + "/outq.db"
		outq, err := mq.NewPersistentQueue(queuePath, 10)
		assert.NoError(t, err)

		mockStream := &MockTaskChannelClient{}
		mockStream.On("Send", mock.AnythingOfType("*agentctl.StreamMessage")).Return(nil)

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		startOutgoingWorkers(ctx, outq, 1, mockStream, logger)

		// Enqueue a message
		msg := &agentctl.StreamMessage{
			MyriId: "test-myri",
			Msg:    &agentctl.StreamMessage_Ping{Ping: &agentctl.Ping{Ts: time.Now().UnixNano()}},
		}
		err = outq.EnqueueNew(msg)
		assert.NoError(t, err)

		// Wait for message to be processed
		time.Sleep(200 * time.Millisecond)

		// Cancel context to stop workers
		cancel()
		time.Sleep(100 * time.Millisecond)

		mockStream.AssertExpectations(t)
	})

	t.Run("worker stops on context cancel", func(t *testing.T) {
		tmpDir, err := os.MkdirTemp("", "test-queue-*")
		assert.NoError(t, err)
		defer func() { _ = os.RemoveAll(tmpDir) }()

		queuePath := tmpDir + "/outq.db"
		outq, err := mq.NewPersistentQueue(queuePath, 10)
		assert.NoError(t, err)

		mockStream := &MockTaskChannelClient{}

		ctx, cancel := context.WithCancel(context.Background())

		startOutgoingWorkers(ctx, outq, 1, mockStream, logger)

		// Cancel immediately
		cancel()
		time.Sleep(100 * time.Millisecond)

		// Worker should have stopped
	})
}

func TestStartIncomingWorkers(t *testing.T) {
	setupTestLogger()
	logger := log.GetSubLogger("test")

	// Save original setup
	originalSetup := setup
	defer func() {
		setup = originalSetup
	}()

	t.Run("worker processes ModifyVCNP task", func(t *testing.T) {
		tmpDir, err := os.MkdirTemp("", "test-queue-*")
		assert.NoError(t, err)
		defer func() { _ = os.RemoveAll(tmpDir) }()

		inqPath := tmpDir + "/inq.db"
		outqPath := tmpDir + "/outq.db"
		inq, err := mq.NewPersistentQueue(inqPath, 10)
		assert.NoError(t, err)

		outq, err := mq.NewPersistentQueue(outqPath, 10)
		assert.NoError(t, err)

		mockK8s := &MockK8sClient{}
		mockDynamic := &MockDynamicClient{}
		networkMgr := network.NewNetworkPolicyManager(mockK8s, mockDynamic)

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		startIncomingWorkers(ctx, inq, outq, 1, "test-myri", logger, networkMgr)

		// Enqueue a ModifyVCNP task
		task := &agentctl.StreamMessage{
			MyriId: "test-myri",
			Msg: &agentctl.StreamMessage_ModifyVcnTask{
				ModifyVcnTask: &agentctl.ModifyVCNPRequest{
					TaskId:                "task-1",
					VcName:                "test-vc",
					VcNamespace:           "test-ns",
					NewPolicy:             "allow-all",
					RestrictTenantTraffic: false,
					TenantName:            "test-tenant",
				},
			},
		}
		err = inq.EnqueueNew(task)
		assert.NoError(t, err)

		// Wait for processing
		time.Sleep(500 * time.Millisecond)

		// Cancel context
		cancel()
		time.Sleep(100 * time.Millisecond)
	})

	t.Run("worker processes Pong message", func(t *testing.T) {
		tmpDir, err := os.MkdirTemp("", "test-queue-*")
		assert.NoError(t, err)
		defer func() { _ = os.RemoveAll(tmpDir) }()

		inqPath := tmpDir + "/inq.db"
		outqPath := tmpDir + "/outq.db"
		inq, err := mq.NewPersistentQueue(inqPath, 10)
		assert.NoError(t, err)

		outq, err := mq.NewPersistentQueue(outqPath, 10)
		assert.NoError(t, err)

		mockK8s := &MockK8sClient{}
		mockDynamic := &MockDynamicClient{}
		networkMgr := network.NewNetworkPolicyManager(mockK8s, mockDynamic)

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		startIncomingWorkers(ctx, inq, outq, 1, "test-myri", logger, networkMgr)

		// Enqueue a Pong message
		pongMsg := &agentctl.StreamMessage{
			MyriId: "test-myri",
			Msg: &agentctl.StreamMessage_Pong{
				Pong: &agentctl.Pong{Ts: time.Now().UnixNano()},
			},
		}
		err = inq.EnqueueNew(pongMsg)
		assert.NoError(t, err)

		// Wait for processing
		time.Sleep(200 * time.Millisecond)

		// Cancel context
		cancel()
		time.Sleep(100 * time.Millisecond)
	})

	t.Run("worker stops on context cancel", func(t *testing.T) {
		tmpDir, err := os.MkdirTemp("", "test-queue-*")
		assert.NoError(t, err)
		defer func() { _ = os.RemoveAll(tmpDir) }()

		inqPath := tmpDir + "/inq.db"
		outqPath := tmpDir + "/outq.db"
		inq, err := mq.NewPersistentQueue(inqPath, 10)
		assert.NoError(t, err)

		outq, err := mq.NewPersistentQueue(outqPath, 10)
		assert.NoError(t, err)

		mockK8s := &MockK8sClient{}
		mockDynamic := &MockDynamicClient{}
		networkMgr := network.NewNetworkPolicyManager(mockK8s, mockDynamic)

		ctx, cancel := context.WithCancel(context.Background())

		startIncomingWorkers(ctx, inq, outq, 1, "test-myri", logger, networkMgr)

		// Cancel immediately
		cancel()
		time.Sleep(100 * time.Millisecond)
	})
}

func TestRunTaskChannel(t *testing.T) {
	setupTestLogger()
	logger := log.GetSubLogger("test")

	// Save original setup
	originalSetup := setup
	defer func() {
		setup = originalSetup
	}()

	// Setup test environment
	tmpDir, err := os.MkdirTemp("", "test-queue-*")
	assert.NoError(t, err)
	defer func() { _ = os.RemoveAll(tmpDir) }()

	inqPath := tmpDir + "/inq.db"
	outqPath := tmpDir + "/outq.db"
	inq, err := mq.NewPersistentQueue(inqPath, 10)
	assert.NoError(t, err)

	outq, err := mq.NewPersistentQueue(outqPath, 10)
	assert.NoError(t, err)

	mockK8s := &MockK8sClient{}
	mockDynamic := &MockDynamicClient{}
	networkMgr := network.NewNetworkPolicyManager(mockK8s, mockDynamic)

	setup = &AgentServiceSetup{
		k8sClient:     mockK8s,
		dynamicClient: mockDynamic,
		networkMgr:    networkMgr,
		inq:           inq,
		outq:          outq,
	}

	t.Run("connection error", func(t *testing.T) {
		mockClient := &MockAgentControlServiceClient{}
		mockClient.On("TaskChannel", mock.Anything, mock.Anything).
			Return(nil, errors.New("connection failed"))

		err := runTaskChannel(mockClient, "test-myri", logger)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "TaskChannel connect failed")

		mockClient.AssertExpectations(t)
	})

	t.Run("registration send error", func(t *testing.T) {
		mockClient := &MockAgentControlServiceClient{}
		mockStream := &MockTaskChannelClient{}

		mockClient.On("TaskChannel", mock.Anything, mock.Anything).
			Return(mockStream, nil)
		mockStream.On("Send", mock.AnythingOfType("*agentctl.StreamMessage")).
			Return(errors.New("send failed"))

		err := runTaskChannel(mockClient, "test-myri", logger)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "failed to send initial registration message")

		mockClient.AssertExpectations(t)
		mockStream.AssertExpectations(t)
	})

	t.Run("recv error triggers reconnection", func(t *testing.T) {
		mockClient := &MockAgentControlServiceClient{}
		mockStream := &MockTaskChannelClient{}

		mockClient.On("TaskChannel", mock.Anything, mock.Anything).
			Return(mockStream, nil)
		mockStream.On("Send", mock.AnythingOfType("*agentctl.StreamMessage")).
			Return(nil)
		mockStream.On("Recv").
			Return(nil, io.EOF)

		// Run in goroutine with timeout
		done := make(chan error, 1)
		go func() {
			done <- runTaskChannel(mockClient, "test-myri", logger)
		}()

		select {
		case err := <-done:
			assert.Error(t, err)
		case <-time.After(2 * time.Second):
			t.Fatal("test timed out")
		}

		mockClient.AssertExpectations(t)
	})
}

func TestCmdRun(t *testing.T) {
	setupTestLogger()

	// Save original setup
	originalSetup := setup
	defer func() {
		setup = originalSetup
		setup = nil
	}()

	t.Run("surplus arguments", func(t *testing.T) {
		// Ensure agent config is pre-initialized so SetLogLevel doesn't panic
		_ = config.PreProcessAgentConfig()
		if cfg := config.GetAgentConfig(); cfg != nil {
			cfg.LogLevel = "info"
		}
		cmd := &cobra.Command{}
		args := []string{"extra", "args"}

		err := CmdRun(cmd, args)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "surplus arguments")
	})

	t.Run("validation: missing server id", func(t *testing.T) {
		_ = config.PreProcessAgentConfig()
		if cfg := config.GetAgentConfig(); cfg != nil {
			cfg.LogLevel = "info"
			cfg.MyriplaneEndpoint = "localhost:50051"
			cfg.MyriplaneServerID = "" // missing
			cfg.MyriID = "myri-1"
			cfg.InstanceID = "inst-1"
			cfg.MyriAgentID = "agent-1"
			cfg.CA, cfg.Cert, cfg.Key = "ca", "cert", "key"
		}
		cmd := &cobra.Command{}
		err := CmdRun(cmd, nil)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "myriplane_server_id is required for certificate validation")
	})

	t.Run("validation: missing myri_id", func(t *testing.T) {
		_ = config.PreProcessAgentConfig()
		if cfg := config.GetAgentConfig(); cfg != nil {
			cfg.LogLevel = "info"
			cfg.MyriplaneEndpoint = "localhost:50051"
			cfg.MyriplaneServerID = "srv-1"
			cfg.MyriID = "" // missing
			cfg.InstanceID = "inst-1"
			cfg.MyriAgentID = "agent-1"
			cfg.CA, cfg.Cert, cfg.Key = "ca", "cert", "key"
		}
		cmd := &cobra.Command{}
		err := CmdRun(cmd, nil)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "myri_id is required")
	})

	t.Run("validation: missing instance_id", func(t *testing.T) {
		_ = config.PreProcessAgentConfig()
		if cfg := config.GetAgentConfig(); cfg != nil {
			cfg.LogLevel = "info"
			cfg.MyriplaneEndpoint = "localhost:50051"
			cfg.MyriplaneServerID = "srv-1"
			cfg.MyriID = "myri-1"
			cfg.InstanceID = "" // missing
			cfg.MyriAgentID = "agent-1"
			cfg.CA, cfg.Cert, cfg.Key = "ca", "cert", "key"
		}
		cmd := &cobra.Command{}
		err := CmdRun(cmd, nil)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "instance_id is required")
	})

	// Note: we do not test missing endpoint or certs because defaults and
	// config processing enforce values before CmdRun validation is reached.

	// Note: Full integration testing of CmdRun is complex as it requires:
	// - Mocking config file operations
	// - Mocking Kubernetes cluster access
	// - Mocking gRPC server
	// - Handling signal interrupts
	// These are better tested with integration tests
}

// Test constants
func TestConstants(t *testing.T) {
	assert.Equal(t, 30, REGISTRATION_TIMEOUT_SECONDS)
	assert.Equal(t, 5, HEARTBEAT_TIMEOUT_SECONDS)
	assert.Equal(t, 10, STATUS_UPDATE_TIMEOUT_SECONDS)
	assert.Equal(t, 5, INITIAL_CLEANUP_DELAY_SECONDS)
	assert.Equal(t, 200, INITIAL_BACKOFF_MILLISECONDS)
	assert.Equal(t, 2, BACKOFF_MULTIPLIER)
	assert.Equal(t, 10_000, MAX_BACKOFF_MILLISECONDS)
	assert.Equal(t, 6, MAX_RETRY_ATTEMPTS)
	assert.Equal(t, 256, QUEUE_SIZE)
	assert.Equal(t, 1, SIGNAL_CHANNEL_BUFFER)
}

// Test AgentServiceSetup structure
func TestAgentServiceSetup(t *testing.T) {
	mockK8s := &MockK8sClient{}
	mockDynamic := &MockDynamicClient{}
	mockMonitor := &monitor.VirtualClusterMonitor{}
	mockNetworkMgr := &network.NetworkPolicyManager{}

	tmpDir, err := os.MkdirTemp("", "test-queue-*")
	assert.NoError(t, err)
	defer func() { _ = os.RemoveAll(tmpDir) }()

	inqPath := tmpDir + "/inq.db"
	outqPath := tmpDir + "/outq.db"
	inq, err := mq.NewPersistentQueue(inqPath, 10)
	assert.NoError(t, err)

	outq, err := mq.NewPersistentQueue(outqPath, 10)
	assert.NoError(t, err)

	agentSetup := &AgentServiceSetup{
		k8sClient:     mockK8s,
		dynamicClient: mockDynamic,
		networkMgr:    mockNetworkMgr,
		debugLevel:    1,
		vcMonitor:     mockMonitor,
		version:       "v1.0.0",
		buildTime:     "2024-01-01",
		inq:           inq,
		outq:          outq,
	}

	assert.NotNil(t, agentSetup)
	assert.Equal(t, mockK8s, agentSetup.k8sClient)
	assert.Equal(t, mockDynamic, agentSetup.dynamicClient)
	assert.Equal(t, mockNetworkMgr, agentSetup.networkMgr)
	assert.Equal(t, 1, agentSetup.debugLevel)
	assert.Equal(t, mockMonitor, agentSetup.vcMonitor)
	assert.Equal(t, "v1.0.0", agentSetup.version)
	assert.Equal(t, "2024-01-01", agentSetup.buildTime)
	assert.Equal(t, inq, agentSetup.inq)
	assert.Equal(t, outq, agentSetup.outq)
}

// Test TLS configuration
func TestTLSConfiguration(t *testing.T) {
	setupTestLogger()

	t.Run("valid TLS setup", func(t *testing.T) {
		caPEM, certPEM, keyPEM, err := generateTestCertificates("test-server")
		assert.NoError(t, err)

		// Test that we can create a TLS config
		clientCert, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
		assert.NoError(t, err)
		assert.NotNil(t, clientCert)

		caCertPool := x509.NewCertPool()
		ok := caCertPool.AppendCertsFromPEM([]byte(caPEM))
		assert.True(t, ok)

		tlsConfig := &tls.Config{
			Certificates: []tls.Certificate{clientCert},
			RootCAs:      caCertPool,
			ServerName:   "test-server",
		}

		assert.NotNil(t, tlsConfig)
		assert.Equal(t, "test-server", tlsConfig.ServerName)
	})

	t.Run("invalid cert/key pair", func(t *testing.T) {
		_, err := tls.X509KeyPair([]byte("invalid-cert"), []byte("invalid-key"))
		assert.Error(t, err)
	})
}

// Test InitAgentServiceSetup error cases
func TestInitAgentServiceSetup(t *testing.T) {
	setupTestLogger()

	// Save original setup
	originalSetup := setup
	defer func() {
		setup = originalSetup
	}()

	t.Run("already initialized error", func(t *testing.T) {
		// Set setup to non-nil
		setup = &AgentServiceSetup{}

		err := InitAgentServiceSetup(0, "v1.0.0", "2024-01-01", "")
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "already initialized")

		// Reset for other tests
		setup = nil
	})

	// Note: Testing successful initialization requires K8s cluster access
	// which is beyond scope of unit tests - should be in integration tests
}

// Test runTaskChannelExponentialBackoff
func TestRunTaskChannelExponentialBackoff(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping test with infinite loop in short mode")
	}

	setupTestLogger()
	logger := log.GetSubLogger("test")

	mockClient := &MockAgentControlServiceClient{}

	// Mock TaskChannel to return error multiple times to test backoff
	callCount := 0
	testComplete := make(chan bool, 1)
	mockClient.On("TaskChannel", mock.Anything, mock.Anything).
		Return(nil, errors.New("connection failed")).
		Run(func(args mock.Arguments) {
			callCount++
			if callCount >= 3 {
				// After 3 calls, we've tested enough of the backoff logic
				// Signal that the test can complete
				select {
				case testComplete <- true:
				default:
				}
			}
		})

	// Run in goroutine with timeout
	done := make(chan bool)
	go func() {
		// This will run indefinitely, but we'll stop after testing enough
		_ = runTaskChannelExponentialBackoff(mockClient, "test-myri", logger)
		done <- true
	}()

	// Wait for 3 calls to complete (with timeout as fallback)
	select {
	case <-testComplete:
		// Successfully tested backoff logic with 3 calls
	case <-time.After(5 * time.Second):
		// Fallback timeout if something goes wrong
		t.Logf("Test timed out after 5 seconds, callCount: %d", callCount)
	}

	// Verify we got at least 3 calls
	assert.GreaterOrEqual(t, callCount, 3, "Should have made at least 3 calls to test backoff logic")
}

// Test edge cases
func TestEdgeCases(t *testing.T) {
	t.Run("empty warnings slice", func(t *testing.T) {
		health := map[string]interface{}{
			"warnings": []string{},
		}

		var warnings []string
		if warningsInterface, ok := health["warnings"]; ok {
			if warningsSlice, ok := warningsInterface.([]string); ok {
				warnings = warningsSlice
			}
		}

		assert.Empty(t, warnings)
	})

	t.Run("nil warnings", func(t *testing.T) {
		health := map[string]interface{}{}

		var warnings []string
		if warningsInterface, ok := health["warnings"]; ok {
			if warningsSlice, ok := warningsInterface.([]string); ok {
				warnings = warningsSlice
			}
		}

		assert.Empty(t, warnings)
	})

	t.Run("wrong type for warnings", func(t *testing.T) {
		health := map[string]interface{}{
			"warnings": "not a slice",
		}

		var warnings []string
		if warningsInterface, ok := health["warnings"]; ok {
			if warningsSlice, ok := warningsInterface.([]string); ok {
				warnings = warningsSlice
			}
		}

		assert.Empty(t, warnings)
	})
}
