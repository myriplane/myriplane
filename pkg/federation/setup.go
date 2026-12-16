// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

// Package federation provides the federation subsystem for multi-instance deployments.
package federation

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/google/uuid"
	loglib "github.com/myriplane/log"
	federationapi "github.com/myriplane/pkg/api/v1/federation"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	"github.com/myriplane/pkg/federation/crdt"
	"github.com/myriplane/pkg/federation/gossip"
	"github.com/myriplane/pkg/federation/membership"
	"github.com/myriplane/pkg/store/common"
)

var log *loglib.TaggedLogger

func init() {
	log = loglib.GetTaggedLogger("FEDSETUP", "Federation Setup")
}

// SetupConfig holds the configuration for federation setup.
type SetupConfig struct {
	// Enabled turns federation on/off
	Enabled bool

	// FederationID is a unique identifier for this federation
	FederationID string

	// MemberName is a human-readable name for this member
	MemberName string

	// Region is the geographic region
	Region string

	// BootstrapEndpoints are existing members to join
	BootstrapEndpoints []string

	// GossipIntervalMs is the gossip sync interval
	GossipIntervalMs int64

	// MaxGossipPeers is max peers per gossip round
	MaxGossipPeers int

	// AntiEntropyIntervalMs is full sync interval
	AntiEntropyIntervalMs int64

	// RaftDataDir is where Raft stores its data
	RaftDataDir string

	// TombstoneRetentionHours is how long to keep tombstones
	TombstoneRetentionHours int64

	// GRPCEndpoints are this member's gRPC endpoints
	GRPCEndpoints []string

	// GossipEndpoints are this member's gossip endpoints
	GossipEndpoints []string

	// TLSConfig for mTLS connections (optional, uses system certs if nil)
	TLSConfig *tls.Config

	// Storage is the underlying etcd storage
	Storage common.Storage

	// DebugLevel for logging
	DebugLevel int
}

// FederationSetup holds all initialized federation components.
type FederationSetup struct {
	config        SetupConfig
	localMember   *apiobjects.FederationMember
	crdtStore     crdt.CRDTStore
	registry      *membership.MemberRegistry
	raftNode      *membership.RaftNode
	workflows     *membership.FederationWorkflows
	gossipService *gossip.GossipService
	running       bool
}

var globalSetup *FederationSetup

// Setup initializes the federation subsystem.
// If federation is disabled, it initializes the API in disabled mode.
// Returns the setup instance for lifecycle management.
func Setup(cfg SetupConfig) (*FederationSetup, error) {
	if globalSetup != nil {
		return nil, fmt.Errorf("federation already initialized")
	}

	if !cfg.Enabled {
		log.Infof("Federation is disabled")
		federationapi.InitFederationServiceDisabled()
		globalSetup = &FederationSetup{config: cfg}
		return globalSetup, nil
	}

	log.Infof("Initializing federation subsystem...")

	// Validate configuration
	if cfg.Storage == nil {
		return nil, fmt.Errorf("storage is required for federation")
	}

	// Generate or use provided member ID
	memberID := cfg.FederationID
	if memberID == "" {
		memberID = uuid.New().String()
		log.Infof("Generated federation member ID: %s", memberID)
	}

	// Use hostname if member name not provided
	memberName := cfg.MemberName
	if memberName == "" {
		hostname, _ := os.Hostname()
		memberName = hostname
	}

	// Create local member
	localMember := federationapi.CreateLocalMember(
		memberID,
		memberName,
		cfg.Region,
		cfg.GRPCEndpoints,
		cfg.GossipEndpoints,
	)

	log.Infof("Local federation member: %s (%s) in region %s",
		localMember.Name, localMember.Uuid, localMember.Region)

	// Create CRDT store wrapping the etcd storage
	crdtStore := crdt.NewCRDTStore(cfg.Storage, memberID)
	log.Debugf("CRDT store initialized")

	// Ensure Raft data directory exists
	raftDataDir := cfg.RaftDataDir
	if raftDataDir == "" {
		raftDataDir = "/var/lib/myriplane/raft"
	}
	if err := os.MkdirAll(raftDataDir, 0750); err != nil {
		return nil, fmt.Errorf("failed to create Raft data directory: %w", err)
	}

	// Create Raft node first (it creates the FSM internally)
	raftConfig := membership.RaftConfig{
		LocalID:    memberID,
		LocalAddr:  getFirstEndpoint(cfg.GRPCEndpoints),
		DataDir:    raftDataDir,
		Bootstrap:  len(cfg.BootstrapEndpoints) == 0, // Bootstrap if no peers
		HTTPClient: createHTTPClient(cfg.TLSConfig),
		Store:      cfg.Storage,
	}

	raftNode, err := membership.NewRaftNode(raftConfig)
	if err != nil {
		return nil, fmt.Errorf("failed to create Raft node: %w", err)
	}
	log.Debugf("Raft node initialized (bootstrap=%v)", raftConfig.Bootstrap)

	// Create member registry (needs raftNode)
	registry := membership.NewMemberRegistry(localMember, raftNode)
	log.Debugf("Member registry initialized")

	// Create federation workflows
	workflows := membership.NewFederationWorkflows(
		registry,
		raftNode,
		createHTTPClient(cfg.TLSConfig),
	)
	log.Debugf("Federation workflows initialized")

	// Create gossip service
	gossipConfig := gossip.GossipConfig{
		GossipInterval:         time.Duration(cfg.GossipIntervalMs) * time.Millisecond,
		AntiEntropyInterval:    time.Duration(cfg.AntiEntropyIntervalMs) * time.Millisecond,
		MaxPeers:               cfg.MaxGossipPeers,
		MaxDeltasPerSync:       100,
		HTTPClient:             createHTTPClient(cfg.TLSConfig),
		ExpectedMembers:        50,
		BloomFalsePositiveRate: 0.01,
	}

	gossipService := gossip.NewGossipService(gossipConfig, crdtStore, &memberProviderAdapter{registry: registry, localID: memberID})
	log.Debugf("Gossip service initialized")

	// Initialize the federation API
	federationapi.InitFederationServiceSetup(
		true,
		cfg.Storage,
		crdtStore,
		registry,
		raftNode,
		workflows,
		gossipService,
		localMember,
	)

	setup := &FederationSetup{
		config:        cfg,
		localMember:   localMember,
		crdtStore:     crdtStore,
		registry:      registry,
		raftNode:      raftNode,
		workflows:     workflows,
		gossipService: gossipService,
	}

	globalSetup = setup
	log.Infof("Federation subsystem initialized successfully")

	return setup, nil
}

// Start begins the federation background services (gossip).
// Note: Raft is started automatically during initialization.
func (s *FederationSetup) Start(ctx context.Context) error {
	if !s.config.Enabled {
		return nil
	}

	if s.running {
		return fmt.Errorf("federation already running")
	}

	log.Infof("Starting federation services...")

	// Raft is already running from NewRaftNode
	log.Infof("Raft node is active (state: %s)", s.raftNode.GetState())

	// If we have bootstrap endpoints, try to join the federation
	if len(s.config.BootstrapEndpoints) > 0 {
		log.Infof("Attempting to join federation via bootstrap endpoints...")
		var joined bool
		for _, endpoint := range s.config.BootstrapEndpoints {
			_, err := s.workflows.JoinFederation(ctx, endpoint, s.localMember)
			if err == nil {
				log.Infof("Successfully joined federation via %s", endpoint)
				joined = true
				break
			}
			log.Warnf("Failed to join via %s: %v", endpoint, err)
		}
		if !joined {
			log.Warnf("Could not join existing federation, will operate standalone")
		}
	}

	// Start gossip service
	if err := s.gossipService.Start(); err != nil {
		return fmt.Errorf("failed to start gossip service: %w", err)
	}
	log.Infof("Gossip service started (interval=%dms, peers=%d)",
		s.config.GossipIntervalMs, s.config.MaxGossipPeers)

	s.running = true
	log.Infof("Federation services started successfully")

	return nil
}

// Stop gracefully shuts down federation services.
func (s *FederationSetup) Stop() error {
	if !s.config.Enabled || !s.running {
		return nil
	}

	log.Infof("Stopping federation services...")

	// Stop gossip first
	s.gossipService.Stop()
	log.Debugf("Gossip service stopped")

	// Stop Raft
	if err := s.raftNode.Shutdown(); err != nil {
		log.Errorf("Error shutting down Raft: %v", err)
	}
	log.Debugf("Raft node stopped")

	s.running = false
	log.Infof("Federation services stopped")

	return nil
}

// GetCRDTStore returns the CRDT store for use by other services.
func (s *FederationSetup) GetCRDTStore() crdt.CRDTStore {
	return s.crdtStore
}

// GetLocalMemberID returns the local member's ID.
func (s *FederationSetup) GetLocalMemberID() string {
	if s.localMember == nil {
		return ""
	}
	return s.localMember.Uuid
}

// IsEnabled returns true if federation is enabled.
func (s *FederationSetup) IsEnabled() bool {
	return s.config.Enabled
}

// GetSetup returns the global federation setup instance.
func GetSetup() *FederationSetup {
	return globalSetup
}

// memberProviderAdapter adapts MemberRegistry to gossip.MemberProvider
type memberProviderAdapter struct {
	registry *membership.MemberRegistry
	localID  string
}

func (a *memberProviderAdapter) GetActiveMembers() []*apiobjects.FederationMember {
	return a.registry.GetActiveMembers()
}

func (a *memberProviderAdapter) GetLocalMemberID() string {
	return a.localID
}

func (a *memberProviderAdapter) GetCurrentEpoch() uint64 {
	config := a.registry.GetConfig()
	if config == nil {
		return 0
	}
	return config.Epoch
}

// Helper functions

func createHTTPClient(tlsConfig *tls.Config) *http.Client {
	transport := &http.Transport{
		TLSClientConfig:     tlsConfig,
		MaxIdleConns:        10,
		IdleConnTimeout:     30 * time.Second,
		DisableCompression:  true,
		TLSHandshakeTimeout: 10 * time.Second,
	}

	return &http.Client{
		Transport: transport,
		Timeout:   30 * time.Second,
	}
}

func getFirstEndpoint(endpoints []string) string {
	if len(endpoints) > 0 {
		return endpoints[0]
	}
	return ""
}
