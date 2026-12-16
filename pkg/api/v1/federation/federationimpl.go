// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package federation

import (
	"context"
	"fmt"
	"os"

	"github.com/google/uuid"
	loglib "github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	spec "github.com/myriplane/pkg/apispec/v1/federation"
	"github.com/myriplane/pkg/federation/crdt"
	"github.com/myriplane/pkg/federation/gossip"
	"github.com/myriplane/pkg/federation/membership"
	"github.com/myriplane/pkg/store/common"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var log *loglib.TaggedLogger

func init() {
	log = loglib.GetTaggedLogger("FEDAPI", "Federation API subsystem")
}

// FederationServiceSetup contains the federation service dependencies.
type FederationServiceSetup struct {
	enabled       bool
	storage       common.Storage
	crdtStore     crdt.CRDTStore
	registry      *membership.MemberRegistry
	raftNode      *membership.RaftNode
	workflows     *membership.FederationWorkflows
	gossipService *gossip.GossipService
	localMember   *apiobjects.FederationMember
}

var setup *FederationServiceSetup

// InitFederationServiceSetup initializes the federation service.
// If federation is disabled, this creates a minimal setup that returns
// "federation not enabled" for all API calls.
func InitFederationServiceSetup(
	enabled bool,
	storage common.Storage,
	crdtStore crdt.CRDTStore,
	registry *membership.MemberRegistry,
	raftNode *membership.RaftNode,
	workflows *membership.FederationWorkflows,
	gossipService *gossip.GossipService,
	localMember *apiobjects.FederationMember,
) {
	if setup != nil {
		panic("FederationServiceSetup already initialized")
	}
	setup = &FederationServiceSetup{
		enabled:       enabled,
		storage:       storage,
		crdtStore:     crdtStore,
		registry:      registry,
		raftNode:      raftNode,
		workflows:     workflows,
		gossipService: gossipService,
		localMember:   localMember,
	}
}

// InitFederationServiceDisabled initializes the federation service in disabled mode.
func InitFederationServiceDisabled() {
	if setup != nil {
		panic("FederationServiceSetup already initialized")
	}
	setup = &FederationServiceSetup{
		enabled: false,
	}
}

// Setup returns the federation service setup.
func Setup() *FederationServiceSetup {
	if setup == nil {
		panic("FederationServiceSetup not initialized")
	}
	return setup
}

// IsEnabled returns true if federation is enabled.
func IsEnabled() bool {
	if setup == nil {
		return false
	}
	return setup.enabled
}

// FederationServiceImpl implements the FederationService gRPC service.
type FederationServiceImpl struct {
	spec.UnimplementedFederationServiceServer
}

// GetStatus returns the current federation status.
func (s *FederationServiceImpl) GetStatus(ctx context.Context, req *spec.GetStatusRequest) (*spec.GetStatusResponse, error) {
	log.Debugf("FederationServiceImpl: GetStatus")

	setup := Setup()

	if !setup.enabled {
		return &spec.GetStatusResponse{
			Status:            "ok",
			FederationEnabled: false,
		}, nil
	}

	// Get status from workflows
	fedStatus := setup.workflows.GetFederationStatus()

	// Get leader name
	var leaderName string
	if fedStatus.LeaderID != "" {
		if member, ok := setup.registry.GetMember(fedStatus.LeaderID); ok {
			leaderName = member.Name
		}
	}

	return &spec.GetStatusResponse{
		Status:            "ok",
		LocalMemberId:     fedStatus.LocalMemberID,
		LocalMemberName:   setup.localMember.Name,
		IsLeader:          fedStatus.IsLeader,
		LeaderId:          fedStatus.LeaderID,
		LeaderName:        leaderName,
		RaftState:         fedStatus.RaftState,
		MemberCount:       int32(fedStatus.MemberCount),
		ActiveMemberCount: int32(fedStatus.ActiveCount),
		VoterCount:        int32(fedStatus.VoterCount),
		CurrentEpoch:      fedStatus.CurrentEpoch,
		LastLogIndex:      fedStatus.LastLogIndex,
		FederationEnabled: true,
	}, nil
}

// ListMembers returns all known federation members.
func (s *FederationServiceImpl) ListMembers(ctx context.Context, req *spec.ListMembersRequest) (*spec.ListMembersResponse, error) {
	log.Debugf("FederationServiceImpl: ListMembers")

	setup := Setup()

	if !setup.enabled {
		return nil, status.Error(codes.FailedPrecondition, "federation not enabled")
	}

	var members []*apiobjects.FederationMember
	if req.ActiveOnly {
		members = setup.registry.GetActiveMembers()
	} else {
		allMembers := setup.registry.GetAllMembers()
		for _, m := range allMembers {
			members = append(members, m)
		}
	}

	return &spec.ListMembersResponse{
		Status:  "ok",
		Members: members,
	}, nil
}

// GetMember returns details about a specific federation member.
func (s *FederationServiceImpl) GetMember(ctx context.Context, req *spec.GetMemberRequest) (*spec.GetMemberResponse, error) {
	log.Debugf("FederationServiceImpl: GetMember %s", req.MemberId)

	setup := Setup()

	if !setup.enabled {
		return nil, status.Error(codes.FailedPrecondition, "federation not enabled")
	}

	member, ok := setup.registry.GetMember(req.MemberId)
	if !ok {
		return nil, status.Errorf(codes.NotFound, "member %s not found", req.MemberId)
	}

	return &spec.GetMemberResponse{
		Status: "ok",
		Member: member,
	}, nil
}

// JoinFederation initiates joining an existing federation.
func (s *FederationServiceImpl) JoinFederation(ctx context.Context, req *spec.JoinFederationRequest) (*spec.JoinFederationResponse, error) {
	log.Infof("FederationServiceImpl: JoinFederation to %s", req.BootstrapEndpoint)

	setup := Setup()

	if !setup.enabled {
		return nil, status.Error(codes.FailedPrecondition, "federation not enabled")
	}

	if req.BootstrapEndpoint == "" {
		return nil, status.Error(codes.InvalidArgument, "bootstrap_endpoint is required")
	}

	// Prepare local member info
	localMember := setup.localMember
	if req.MemberName != "" {
		localMember.Name = req.MemberName
	}
	if req.Region != "" {
		localMember.Region = req.Region
	}

	// If no UUID yet, generate one
	if localMember.Uuid == "" {
		localMember.Uuid = uuid.New().String()
	}

	// Join the federation
	joinResp, err := setup.workflows.JoinFederation(ctx, req.BootstrapEndpoint, localMember)
	if err != nil {
		log.Errorf("Failed to join federation: %v", err)
		return &spec.JoinFederationResponse{
			Status: "error",
			Error:  err.Error(),
		}, nil
	}

	return &spec.JoinFederationResponse{
		Status:        "ok",
		LocalMemberId: joinResp.LocalMember.Uuid,
		Config:        joinResp.Config,
		Members:       joinResp.Members,
	}, nil
}

// LeaveFederation gracefully leaves the federation.
func (s *FederationServiceImpl) LeaveFederation(ctx context.Context, req *spec.LeaveFederationRequest) (*spec.LeaveFederationResponse, error) {
	log.Infof("FederationServiceImpl: LeaveFederation")

	setup := Setup()

	if !setup.enabled {
		return nil, status.Error(codes.FailedPrecondition, "federation not enabled")
	}

	// Leave the federation
	if err := setup.workflows.LeaveFederation(ctx); err != nil {
		log.Errorf("Failed to leave federation: %v", err)
		return &spec.LeaveFederationResponse{
			Status: "error",
			Error:  err.Error(),
		}, nil
	}

	return &spec.LeaveFederationResponse{
		Status: "ok",
	}, nil
}

// GetConfig returns the current federation configuration.
func (s *FederationServiceImpl) GetConfig(ctx context.Context, req *spec.GetConfigRequest) (*spec.GetConfigResponse, error) {
	log.Debugf("FederationServiceImpl: GetConfig")

	setup := Setup()

	if !setup.enabled {
		return nil, status.Error(codes.FailedPrecondition, "federation not enabled")
	}

	config := setup.registry.GetConfig()

	return &spec.GetConfigResponse{
		Status: "ok",
		Config: config,
	}, nil
}

// ListVCLocations returns all known virtual cluster locations across the federation.
func (s *FederationServiceImpl) ListVCLocations(ctx context.Context, req *spec.ListVCLocationsRequest) (*spec.ListVCLocationsResponse, error) {
	log.Debugf("FederationServiceImpl: ListVCLocations")

	setup := Setup()

	if !setup.enabled {
		return nil, status.Error(codes.FailedPrecondition, "federation not enabled")
	}

	// Get all VC locations from CRDT store
	prefix := setup.crdtStore.Join("replicated", "vc_locations")
	objs, err := setup.storage.GetObjects(prefix)
	if err != nil {
		log.Errorf("Failed to get VC locations: %v", err)
		return nil, status.Error(codes.Internal, "failed to get VC locations")
	}

	var locations []*apiobjects.VCLocation
	for _, obj := range objs {
		adapter, ok := obj.(*apiobjects.VCLocationAdapter)
		if !ok {
			continue
		}
		loc := adapter.GetVCLocation()

		// Apply filters
		if req.TenantUuid != "" && loc.TenantUuid != req.TenantUuid {
			continue
		}
		if req.HostingMemberId != "" && loc.HostingMemberId != req.HostingMemberId {
			continue
		}

		locations = append(locations, loc)
	}

	return &spec.ListVCLocationsResponse{
		Status:    "ok",
		Locations: locations,
	}, nil
}

// ListClusterSummaries returns summaries of all clusters across the federation.
func (s *FederationServiceImpl) ListClusterSummaries(ctx context.Context, req *spec.ListClusterSummariesRequest) (*spec.ListClusterSummariesResponse, error) {
	log.Debugf("FederationServiceImpl: ListClusterSummaries")

	setup := Setup()

	if !setup.enabled {
		return nil, status.Error(codes.FailedPrecondition, "federation not enabled")
	}

	// Get all cluster summaries from CRDT store
	prefix := setup.crdtStore.Join("replicated", "cluster_summarys")
	objs, err := setup.storage.GetObjects(prefix)
	if err != nil {
		log.Errorf("Failed to get cluster summaries: %v", err)
		return nil, status.Error(codes.Internal, "failed to get cluster summaries")
	}

	var clusters []*apiobjects.ClusterSummary
	for _, obj := range objs {
		adapter, ok := obj.(*apiobjects.ClusterSummaryAdapter)
		if !ok {
			continue
		}
		summary := adapter.GetClusterSummary()

		// Apply filters
		if req.OwnerMemberId != "" && summary.OwnerMemberId != req.OwnerMemberId {
			continue
		}
		if req.Region != "" && summary.Region != req.Region {
			continue
		}

		clusters = append(clusters, summary)
	}

	return &spec.ListClusterSummariesResponse{
		Status:   "ok",
		Clusters: clusters,
	}, nil
}

// CreateLocalMember creates a FederationMember for this instance.
func CreateLocalMember(memberID, memberName, region string, grpcEndpoints, gossipEndpoints []string) *apiobjects.FederationMember {
	if memberID == "" {
		memberID = uuid.New().String()
	}
	if memberName == "" {
		hostname, _ := os.Hostname()
		memberName = hostname
	}

	return &apiobjects.FederationMember{
		Apiver:          apiobjects.APIOBJECTS_VER,
		Uuid:            memberID,
		Name:            memberName,
		Region:          region,
		GrpcEndpoints:   grpcEndpoints,
		GossipEndpoints: gossipEndpoints,
		State:           apiobjects.MemberState_MEMBER_STATE_ACTIVE,
	}
}

// GetOwnerMemberForKey returns the owner member ID for a replicated key.
// Used by other services to check ownership before writes.
func GetOwnerMemberForKey(key string) string {
	setup := Setup()
	if !setup.enabled || setup.crdtStore == nil {
		return ""
	}
	return setup.crdtStore.GetOwnerMember(context.Background(), key)
}

// IsLocallyOwned returns true if this member owns the object at the given key.
func IsLocallyOwned(key string) bool {
	setup := Setup()
	if !setup.enabled || setup.crdtStore == nil {
		return true // If federation disabled, everything is "local"
	}
	return setup.crdtStore.IsLocallyOwned(context.Background(), key)
}

// GetLocalMemberID returns this member's ID.
func GetLocalMemberID() string {
	setup := Setup()
	if !setup.enabled || setup.crdtStore == nil {
		return ""
	}
	return setup.crdtStore.GetLocalMemberID()
}

// OwnershipError returns an error indicating the object is owned by another member.
func OwnershipError(ownerMemberID string) error {
	return fmt.Errorf("object owned by federation member %s; update must be sent to that member", ownerMemberID)
}
