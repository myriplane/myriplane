// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/myriplane/config"
	"github.com/myriplane/log"
	mq "github.com/myriplane/pkg/agent/mq"
	tunables "github.com/myriplane/pkg/apitunables/v1"
	agentctl "github.com/myriplane/pkg/internalapispec/v1/agentctl"
	"github.com/myriplane/pkg/monitor"
	"github.com/myriplane/pkg/network"
	"github.com/spf13/cobra"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"gopkg.in/yaml.v3"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

// Constants for hardcoded values
const (
	// Timeout and interval constants
	REGISTRATION_TIMEOUT_SECONDS  = 30
	HEARTBEAT_TIMEOUT_SECONDS     = 5
	STATUS_UPDATE_TIMEOUT_SECONDS = 10
	INITIAL_CLEANUP_DELAY_SECONDS = 5

	// Backoff and retry constants
	INITIAL_BACKOFF_MILLISECONDS = 200
	BACKOFF_MULTIPLIER           = 2
	MAX_BACKOFF_MILLISECONDS     = 10_000
	MAX_RETRY_ATTEMPTS           = 6

	// Queue constants
	QUEUE_SIZE = 256

	// Signal channel buffer
	SIGNAL_CHANNEL_BUFFER = 1
)

func CmdRun(cmd *cobra.Command, args []string) error {
	logrun := log.GetSubLogger("agent-run")
	SetLogLevel()

	if len(args) != 0 {
		return errors.New("surplus arguments provided")
	}

	// Initialize tunables with default values
	err := initTunablesWithDefaults()
	if err != nil {
		return fmt.Errorf("failed to initialize tunables: %w", err)
	}

	// Load the agent configuration
	conffiles, err := config.GetAgentConfigFiles()
	if err != nil {
		return fmt.Errorf("failed to get config files: %w", err)
	}

	var agentConfig *config.AgentConfig

	// Check if a config file exists. If so, read it. Otherwise, load from env/flags.
	if _, err := os.Stat(conffiles.ConfPath); err == nil {
		logrun.Infof("Loading configuration from file: %s", conffiles.ConfPath)
		agentConfig, err = config.ReadAgentConfig(conffiles.ConfPath)
		if err != nil {
			return fmt.Errorf("failed to read agent config from file %s: %w", conffiles.ConfPath, err)
		}
	} else if os.IsNotExist(err) {
		logrun.Infof("Config file not found at %s. Loading configuration from environment variables and flags.", conffiles.ConfPath)
		agentConfig, err = config.ProcessAgentConfig()
		if err != nil {
			return fmt.Errorf("failed to process agent config from environment/flags: %w", err)
		}
	} else {
		// Another error occurred (e.g., permissions)
		return fmt.Errorf("error checking config file %s: %w", conffiles.ConfPath, err)
	}

	logrun.Infof("Starting myriagent")
	logrun.Infof("Agent ID: %s", agentConfig.MyriID)
	logrun.Infof("Instance ID: %s", agentConfig.InstanceID)
	logrun.Infof("Myriplane endpoint: %s", agentConfig.MyriplaneEndpoint)

	// Validate required configuration
	if agentConfig.MyriplaneEndpoint == "" {
		return fmt.Errorf("myriplane_endpoint is required")
	}
	if agentConfig.MyriplaneServerID == "" {
		return fmt.Errorf("myriplane_server_id is required for certificate validation")
	}
	if agentConfig.MyriID == "" {
		return fmt.Errorf("myri_id is required")
	}
	if agentConfig.InstanceID == "" {
		return fmt.Errorf("instance_id is required")
	}
	if agentConfig.CA == "" || agentConfig.Cert == "" || agentConfig.Key == "" {
		return fmt.Errorf("CA, Cert, and Key are required for mTLS connection")
	}

	// Initialize agent service with Kubernetes clients
	logrun.Infof("Initializing agent services...")
	err = InitAgentServiceSetup(0, "v1.0.0", time.Now().Format(time.RFC3339), agentConfig.Kubeconfig)
	if err != nil {
		return fmt.Errorf("failed to initialize agent service: %w", err)
	}

	// Create gRPC connection with mTLS
	conn, err := createGRPCConnection(agentConfig, logrun)
	if err != nil {
		return fmt.Errorf("failed to create gRPC connection: %w", err)
	}
	defer func() { _ = conn.Close() }()

	// Create agent control client
	client := agentctl.NewAgentControlServiceClient(conn)

	// Use default intervals (since the proto fields don't exist yet)
	statusInterval := time.Duration(agentConfig.StatusInterval) * time.Second
	if statusInterval <= 0 {
		statusInterval = tunables.GetMyriAgentStatusUpdateInterval()
	}

	heartbeatInterval := tunables.GetMyriAgentHeartbeatInterval()

	logrun.Infof("Starting periodic status updates every %v", statusInterval)
	logrun.Infof("Starting heartbeat every %v", heartbeatInterval)

	// Set up graceful shutdown
	sigChan := make(chan os.Signal, SIGNAL_CHANNEL_BUFFER)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	// Track startup time for uptime calculation
	startTime := time.Now()

	// Create tickers for different operations
	statusTicker := time.NewTicker(statusInterval)
	heartbeatTicker := time.NewTicker(heartbeatInterval)

	defer statusTicker.Stop()
	defer heartbeatTicker.Stop()

	// Start VC monitor in a goroutine
	go func() {
		ctx := context.Background()
		vcMonitor := Setup().GetVCMonitor()
		if vcMonitor != nil {
			if err := vcMonitor.Start(ctx); err != nil {
				logrun.Errorf("VirtualCluster monitor failed: %v", err)
			}
		}
	}()

	// Run initial cleanup of orphaned network policies
	go func() {
		time.Sleep(INITIAL_CLEANUP_DELAY_SECONDS * time.Second)
		ctx := context.Background()
		vcMonitor := Setup().GetVCMonitor()
		if vcMonitor != nil {
			logrun.Infof("Running initial cleanup of orphaned network policies...")
			if err := vcMonitor.CleanupOrphanedNetworkPolicies(ctx); err != nil {
				logrun.Errorf("Initial cleanup of orphaned network policies failed: %v", err)
			}
		}
	}()

	// Start TaskChannel stream with reconnection and keepalive (use myriagent ID, not instance ID)
	go func() {
		_ = runTaskChannelExponentialBackoff(client, agentConfig.MyriAgentID, logrun)
	}()

	// Main event loop
	for {
		select {
		case <-heartbeatTicker.C:
			// Send lightweight heartbeat using HeartBeat RPC
			go sendHeartBeat(client, agentConfig.InstanceID, agentConfig.MyriAgentID, logrun)

		case <-statusTicker.C:
			// Send periodic status update with full health information
			go sendStatusUpdate(client, agentConfig.InstanceID, startTime, logrun, "full")

		case sig := <-sigChan:
			logrun.Infof("Received signal %v, shutting down gracefully...", sig)

			// Stop VC monitor if running
			setup := Setup()
			if setup != nil {
				vcMonitor := setup.GetVCMonitor()
				if vcMonitor != nil {
					vcMonitor.Stop()
				}
			}

			return nil
		}
	}
}
func runTaskChannelExponentialBackoff(client agentctl.AgentControlServiceClient, myriID string, logger *log.Sublogger) error {
	backoff := INITIAL_BACKOFF_MILLISECONDS // milliseconds
	attemptCount := 0
	for {
		attemptCount++
		logger.Infof("TaskChannel: connection attempt #%d (backoff: %dms)", attemptCount, backoff)

		if err := runTaskChannel(client, myriID, logger); err != nil {
			logger.Warnf("TaskChannel loop ended with error: %v - reconnecting after %dms", err, backoff)
		} else {
			logger.Warnf("TaskChannel loop ended normally - reconnecting after %dms", backoff)
		}

		time.Sleep(time.Duration(backoff) * time.Millisecond)
		// backoff before reconnect
		backoff *= BACKOFF_MULTIPLIER
		if backoff > MAX_BACKOFF_MILLISECONDS { // cap backoff at 10s
			backoff = MAX_BACKOFF_MILLISECONDS
		}
	}
}

// initTunablesWithDefaults initializes tunables with default values for myriagent
func initTunablesWithDefaults() error {
	// Create a minimal YAML node with empty content - this allows SetupTunables to use defaults
	yamlData := []byte("{}")
	var yamlNode yaml.Node
	err := yaml.Unmarshal(yamlData, &yamlNode)
	if err != nil {
		return fmt.Errorf("failed to create empty YAML node: %w", err)
	}

	// Initialize tunables with empty config (will use defaults from struct tags)
	err = tunables.SetupTunables(yamlNode)
	if err != nil {
		return fmt.Errorf("failed to setup tunables: %w", err)
	}

	return nil
}

// AgentServiceSetup contains the configuration for the agent service
type AgentServiceSetup struct {
	k8sClient     kubernetes.Interface
	dynamicClient dynamic.Interface
	networkMgr    *network.NetworkPolicyManager
	debugLevel    int
	vcMonitor     *monitor.VirtualClusterMonitor
	// Version information
	version   string
	buildTime string
	inq       *mq.PersistentQueue
	outq      *mq.PersistentQueue
}

var setup *AgentServiceSetup

// InitAgentServiceSetup initializes the agent service with Kubernetes client
func InitAgentServiceSetup(debugLevel int, version, buildTime string, kubeconfigPath string) error {
	logrun := log.GetSubLogger("agent-run")
	if setup != nil {
		return fmt.Errorf("AgentServiceSetup already initialized")
	}

	// Create in-cluster Kubernetes client
	config, err := rest.InClusterConfig()
	if err != nil {
		// If not in cluster, try to use local kubeconfig for development
		logrun.Warnf("Failed to get in-cluster config, trying local kubeconfig: %v", err)

		// For development, use local kubeconfig
		if kubeconfigPath != "" {
			config, err = clientcmd.BuildConfigFromFlags("", kubeconfigPath)
		} else {
			config, err = clientcmd.BuildConfigFromFlags("", clientcmd.RecommendedHomeFile)
		}
		if err != nil {
			return fmt.Errorf("failed to create kubernetes config: %w", err)
		}
	}

	k8sClient, err := kubernetes.NewForConfig(config)
	if err != nil {
		return fmt.Errorf("failed to create Kubernetes client: %w", err)
	}

	dynamicClient, err := dynamic.NewForConfig(config)
	if err != nil {
		return fmt.Errorf("failed to create dynamic client: %w", err)
	}

	// Initialize components
	networkMgr := network.NewNetworkPolicyManager(k8sClient, dynamicClient)
	vcMonitor := monitor.NewVirtualClusterMonitor(dynamicClient, k8sClient)
	// Persistent queues (disk-backed)
	inQueueFilePath := tunables.GetMyriAgentQueueInFilePath()

	outQueueFilePath := tunables.GetMyriAgentQueueOutFilePath()

	logrun.Infof("Initializing incoming queue at %s", inQueueFilePath)
	logrun.Infof("Initializing outgoing queue at %s", outQueueFilePath)
	inq, err := mq.NewPersistentQueue(tunables.GetMyriAgentQueueInFilePath(), QUEUE_SIZE)
	if err != nil {
		return fmt.Errorf("init incoming queue: %w", err)
	}
	outq, err := mq.NewPersistentQueue(tunables.GetMyriAgentQueueOutFilePath(), QUEUE_SIZE)
	if err != nil {
		return fmt.Errorf("init outgoing queue: %w", err)
	}
	setup = &AgentServiceSetup{
		k8sClient:     k8sClient,
		dynamicClient: dynamicClient,
		networkMgr:    networkMgr,
		vcMonitor:     vcMonitor,
		debugLevel:    debugLevel,
		version:       version,
		buildTime:     buildTime,
		inq:           inq,
		outq:          outq,
	}

	logrun.Infof("Agent service initialized with Kubernetes client")
	return nil
}

// Setup returns the global agent service setup
func Setup() *AgentServiceSetup {
	if setup == nil {
		panic("AgentServiceSetup not initialized")
	}
	return setup
}

// GetVCMonitor returns the VirtualCluster monitor
func (s *AgentServiceSetup) GetVCMonitor() *monitor.VirtualClusterMonitor {
	return s.vcMonitor
}

// GetAgentHealth returns basic agent health info as a map
// TODO: Replace with proper agentctl.AgentHealth once protobuf is generated
func GetAgentHealth() map[string]interface{} {
	setup := Setup()

	// Check Kubernetes connectivity
	lastSuccessfulK8sCall := time.Now().Unix()
	overallStatus := "healthy"
	var warnings []string

	// Test Kubernetes connectivity
	_, err := setup.k8sClient.Discovery().ServerVersion()
	if err != nil {
		overallStatus = "unhealthy"
		warnings = append(warnings, fmt.Sprintf("Kubernetes API connectivity failed: %v", err))
		lastSuccessfulK8sCall = 0
	}

	return map[string]interface{}{
		"overall_status":           overallStatus,
		"active_tasks":             0,   // No task processor for now
		"queued_tasks":             0,   // No task processor for now
		"cpu_usage":                0.0, // TODO: Implement actual CPU monitoring
		"memory_usage":             0.0, // TODO: Implement actual memory monitoring
		"last_successful_k8s_call": lastSuccessfulK8sCall,
		"warnings":                 warnings,
		"component_status": map[string]string{
			"kubernetes_client":       getComponentStatus(err),
			"network_manager":         getComponentStatus(nil),
			"virtual_cluster_monitor": getComponentStatus(nil),
		},
	}
}

func getComponentStatus(err error) string {
	if err != nil {
		return "unhealthy"
	}
	return "healthy"
}

// sendHeartBeat sends a lightweight heartbeat using the HeartBeat RPC
func sendHeartBeat(client agentctl.AgentControlServiceClient, instanceID string, myriID string, logger *log.Sublogger) {
	ctx, cancel := context.WithTimeout(context.Background(), HEARTBEAT_TIMEOUT_SECONDS*time.Second)
	defer cancel()

	req := &agentctl.HeartBeatRequest{
		InstanceId:  instanceID,
		MyriagentId: myriID,
		Timestamp:   time.Now().UnixNano(),
	}

	logger.Debugf("Sending heartbeat")
	resp, err := client.HeartBeat(ctx, req)
	if err != nil {
		logger.Errorf("Failed to send heartbeat: %v", err)
		return
	}

	logger.Debugf("Heartbeat response: %s", resp.Status)
	if resp.Message != "" {
		logger.Debugf("Heartbeat message: %s", resp.Message)
		if resp.Message == "open_stream" {
			// Fast-path: open TaskChannel immediately if not already active
			go func() {
				_ = runTaskChannelExponentialBackoff(client, myriID, logger)
			}()
		}
	}
}

// sendSimpleStatusUpdate sends a lightweight status update (for backward compatibility)
func sendStatusUpdate(client agentctl.AgentControlServiceClient, instanceID string, startTime time.Time, logger *log.Sublogger, updateType string) {
	ctx, cancel := context.WithTimeout(context.Background(), STATUS_UPDATE_TIMEOUT_SECONDS*time.Second)
	defer cancel()

	uptime := time.Since(startTime)
	health := GetAgentHealth()

	// Extract warnings from health map
	var warnings []string
	if warningsInterface, ok := health["warnings"]; ok {
		if warningsSlice, ok := warningsInterface.([]string); ok {
			warnings = warningsSlice
		}
	}

	req := &agentctl.StatusRequest{
		Uptime:          uptime.Nanoseconds(),
		InstanceId:      instanceID,
		Errors:          warnings,
		ActionResponses: []*agentctl.AgentActionResponse{}, // Empty for now
	}

	logger.Debugf("Sending %s status update", updateType)
	resp, err := client.Status(ctx, req)
	if err != nil {
		logger.Errorf("Failed to send %s status: %v", updateType, err)
		return
	}

	// Process any actions received from myriplane
	if len(resp.Actions) > 0 {
		logger.Infof("Received %d actions from myriplane", len(resp.Actions))
		for _, action := range resp.Actions {
			go processAction(action, instanceID, logger)
		}
	}
}

// processAction processes AgentActionRequest from myriplane
func processAction(action *agentctl.AgentActionRequest, instanceID string, logger *log.Sublogger) {
	logger.Infof("Processing action: %s", action.Action)

	// TODO: Implement actual action processing logic
	// For now, just log the action
	logger.Infof("Action %s - not implemented yet", action.Action)
	// 1. Execute the requested action
	// 2. Create an AgentActionResponse with the result
	// 3. Include it in the next StatusRequest.ActionResponses
}

func createGRPCConnection(config *config.AgentConfig, logger *log.Sublogger) (*grpc.ClientConn, error) {
	// Parse the PEM-encoded certificates
	clientCert, err := tls.X509KeyPair([]byte(config.Cert), []byte(config.Key))
	if err != nil {
		return nil, fmt.Errorf("failed to parse client certificate and key: %w", err)
	}

	// Parse the CA certificate
	caCertPool := x509.NewCertPool()

	if !caCertPool.AppendCertsFromPEM([]byte(config.CA)) {
		return nil, fmt.Errorf("failed to add server CA's certificate")
	}

	// Configure TLS with client certificate for mTLS
	// Internal APIs use myri_id for server certificate validation
	tlsConfig := &tls.Config{
		Certificates: []tls.Certificate{clientCert},
		RootCAs:      caCertPool,
		ServerName:   config.MyriplaneServerID, // Use myri_id for internal server certificate validation
		VerifyConnection: func(cs tls.ConnectionState) error {
			// Perform additional certificate validation using our custom function
			if err := verifyServerCertificateCN(cs.PeerCertificates, caCertPool, config.MyriplaneServerID, logger); err != nil {
				logger.Errorf("Custom certificate verification failed: %v", err)
				return fmt.Errorf("server certificate validation failed: %w", err)
			}
			logger.Debugf("Custom certificate verification passed")
			return nil
		},
	}

	// Create gRPC credentials
	creds := credentials.NewTLS(tlsConfig)

	logger.Debugf("Connecting to myriplane at %s", config.MyriplaneEndpoint)

	// Create gRPC connection
	conn, err := grpc.NewClient(
		config.MyriplaneEndpoint,
		grpc.WithTransportCredentials(creds),
		grpc.WithDefaultCallOptions(
			grpc.WaitForReady(true),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to myriplane: %w", err)
	}

	logger.Infof("Successfully established gRPC connection to myriplane")
	return conn, nil
}

func sendWithRetry(msg *agentctl.StreamMessage, stream agentctl.AgentControlService_TaskChannelClient, logger *log.Sublogger) error {
	var attempt int
	var backoff = INITIAL_BACKOFF_MILLISECONDS * time.Millisecond
	for {
		if err := stream.Send(msg); err != nil {
			attempt++
			if attempt >= MAX_RETRY_ATTEMPTS { // ~200ms,400ms,800ms,1.6s,3.2s,6.4s
				return fmt.Errorf("send failed after %d attempts: %w", attempt, err)
			}
			logger.Warnf("send failed (attempt %d): %v; backing off %v", attempt, err, backoff)
			time.Sleep(backoff)
			backoff *= BACKOFF_MULTIPLIER
			continue
		}
		return nil
	}
}

// startOutgoingWorkers launches n workers that drain the outgoing persistent queue and send over the stream.
// Workers will stop when ctx is cancelled to prevent sending on stale streams.
func startOutgoingWorkers(ctx context.Context, outq *mq.PersistentQueue, n int, stream agentctl.AgentControlService_TaskChannelClient, logger *log.Sublogger) {
	for i := 0; i < n; i++ {
		go func(workerID int) {
			logger.Debugf("Starting outgoing worker %d", workerID)
			defer logger.Debugf("Outgoing worker %d stopped", workerID)

			for {
				select {
				case <-ctx.Done():
					// Stream closed, stop worker to prevent EOF errors on stale stream
					logger.Debugf("Outgoing worker %d: context cancelled, stopping", workerID)
					return
				case m := <-outq.Chan():
					if err := sendWithRetry(m.Msg, stream, logger); err != nil {
						logger.Errorf("failed to send message after retries: %v", err)
						// Don't ack failed messages so they can be retried on reconnection
					} else {
						_ = outq.Ack(m)
					}
				}
			}
		}(i)
	}
}

// startIncomingWorkers launches n workers that process incoming persistent queue items and enqueue responses.
// Workers will stop when ctx is cancelled to prevent processing on stale streams.
func startIncomingWorkers(ctx context.Context, inq *mq.PersistentQueue, outq *mq.PersistentQueue, n int, myriID string, logger *log.Sublogger, networkMgr *network.NetworkPolicyManager) {
	sem := make(chan struct{}, n)
	go func() {
		logger.Debugf("Starting incoming worker dispatcher")
		defer logger.Debugf("Incoming worker dispatcher stopped")

		for {
			select {
			case <-ctx.Done():
				// Stream closed, stop dispatcher
				logger.Debugf("Incoming worker dispatcher: context cancelled, stopping")
				return
			case m := <-inq.Chan():
				sem <- struct{}{}
				go func(sm *mq.StoredMessage) {
					defer func() { <-sem }()
					switch v := sm.Msg.Msg.(type) {
					case *agentctl.StreamMessage_ModifyVcnTask:
						task := v.ModifyVcnTask
						logger.Infof("ModifyVCNP task received: vc=%s task_id=%s restrict_tenant_traffic=%v tenant=%s", task.VcName, task.TaskId, task.RestrictTenantTraffic, task.TenantName)
						err := networkMgr.UpdateNetworkPolicyForVC(task.VcName, task.VcNamespace, task.TenantName, task.NewPolicy, task.RestrictTenantTraffic)
						status := "ok"
						details := "applied"
						if err != nil {
							logger.Errorf("failed to apply VCNP for %s: %v", task.VcName, err)
							status = "error"
							details = err.Error()
						}
						ack := &agentctl.StreamMessage{
							MyriId: myriID,
							Msg:    &agentctl.StreamMessage_TaskAck{TaskAck: &agentctl.TaskAck{TaskId: task.TaskId, Status: status, Details: details}},
						}
						_ = outq.EnqueueNew(ack)
					case *agentctl.StreamMessage_Pong:
						logger.Debugf("TaskChannel: Pong received ts=%d", v.Pong.Ts)
					default:
						// ignore unrecognized message
						logger.Debugf("TaskChannel: unrecognized message type: %T", v)
					}
					_ = inq.Ack(sm)
				}(m)
			}
		}
	}()
}

// runTaskChannel establishes and maintains the bidirectional TaskChannel
func runTaskChannel(client agentctl.AgentControlServiceClient, myriID string, logger *log.Sublogger) error {
	// Create cancellable context - when this stream breaks, all workers will be stopped
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel() // Ensure workers are stopped when function exits

	logger.Infof("TaskChannel: establishing stream for myri_id=%s", myriID)
	stream, err := client.TaskChannel(ctx)
	if err != nil {
		return fmt.Errorf("TaskChannel connect failed: %w", err)
	}

	// Send initial registration message that the server expects
	registerMsg := &agentctl.StreamMessage{
		MyriId: myriID,
		Msg:    &agentctl.StreamMessage_Register{Register: &agentctl.RegisterInfo{InstanceId: "agent-instance"}},
	}
	if err := stream.Send(registerMsg); err != nil {
		return fmt.Errorf("failed to send initial registration message: %w", err)
	}
	logger.Debugf("Sent initial registration message for myriAgentID: %s", myriID)

	// Start workers after successful registration
	asetup := Setup()
	outgoingWorkersCount := tunables.GetMyriAgentOutgoingWorkersCount()
	logger.Debugf("TaskChannel: starting %d outgoing workers and incoming worker dispatcher", outgoingWorkersCount)
	startOutgoingWorkers(ctx, asetup.outq, outgoingWorkersCount, stream, logger)
	incomingWorkersCount := tunables.GetMyriAgentIncomingWorkersCount()
	startIncomingWorkers(ctx, asetup.inq, asetup.outq, incomingWorkersCount, myriID, logger, asetup.networkMgr)

	// Reader loop: push inbound messages into persistent incoming queue
	go func() {
		logger.Debugf("TaskChannel: starting reader loop")
		defer logger.Debugf("TaskChannel: reader loop stopped")

		for {
			select {
			case <-ctx.Done():
				logger.Debugf("TaskChannel: reader loop context cancelled")
				return
			default:
				in, err := stream.Recv()
				if err != nil {
					logger.Warnf("TaskChannel recv error: %v - triggering reconnection", err)
					cancel() // Cancel context to stop all workers
					return
				}
				_ = asetup.inq.EnqueueNew(in)
			}
		}
	}()

	// Keepalive ping ticker (more frequent pings to maintain registration)
	pingTick := time.NewTicker(tunables.GetMyriAgentKeepalivePingInterval())
	defer pingTick.Stop()

	logger.Infof("TaskChannel: stream fully established, entering keepalive loop")
	for {
		select {
		case <-ctx.Done():
			logger.Infof("TaskChannel: context cancelled, stream closing")
			return ctx.Err()
		case <-pingTick.C:
			// enqueue ping to keep connection alive
			_ = asetup.outq.EnqueueNew(&agentctl.StreamMessage{
				MyriId: myriID,
				Msg:    &agentctl.StreamMessage_Ping{Ping: &agentctl.Ping{Ts: time.Now().UnixNano()}},
			})
			logger.Debugf("TaskChannel: keepalive ping enqueued")
		}
	}
}

// verifyServerCertificateCN performs custom certificate validation for internal mTLS
// It verifies the certificate against the CA pool and checks that the CN matches the expected myri_id
func verifyServerCertificateCN(certs []*x509.Certificate, caCertPool *x509.CertPool, expectedMyriID string, logger *log.Sublogger) error {
	if len(certs) == 0 {
		return fmt.Errorf("no certificates provided by server")
	}

	// Get the server certificate (first in the chain)
	serverCert := certs[0]

	// Verify the certificate chain against our internal CA
	intermediates := x509.NewCertPool()
	for i := 1; i < len(certs); i++ {
		intermediates.AddCert(certs[i])
	}

	opts := x509.VerifyOptions{
		Roots:         caCertPool,
		Intermediates: intermediates,
		KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}

	_, err := serverCert.Verify(opts)
	if err != nil {
		return fmt.Errorf("server certificate verification failed: %w", err)
	}

	// Verify that the CN matches the expected myri_id
	if serverCert.Subject.CommonName != expectedMyriID {
		return fmt.Errorf("server certificate CN '%s' does not match expected myri_id '%s'",
			serverCert.Subject.CommonName, expectedMyriID)
	}

	logger.Infof("Server certificate verified: CN '%s' matches expected myri_id", serverCert.Subject.CommonName)
	return nil
}
