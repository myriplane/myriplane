// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package membership

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/hashicorp/raft"
	v1 "github.com/myriplane/pkg/apiobjects/v1"
)

// JoinRequest is sent to an existing federation member to request joining.
type JoinRequest struct {
	Member *v1.FederationMember `json:"member"`
}

// JoinResponse is returned after a successful join request.
type JoinResponse struct {
	Success        bool                   `json:"success"`
	Error          string                 `json:"error,omitempty"`
	LocalMember    *v1.FederationMember   `json:"local_member,omitempty"`
	Members        []*v1.FederationMember `json:"members,omitempty"`
	Config         *v1.FederationConfig   `json:"config,omitempty"`
	LeaderEndpoint string                 `json:"leader_endpoint,omitempty"`
}

// LeaveRequest is sent to the federation leader to request leaving.
type LeaveRequest struct {
	MemberID string `json:"member_id"`
}

// LeaveResponse is returned after a leave request.
type LeaveResponse struct {
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
}

// FederationWorkflows provides high-level operations for federation management.
type FederationWorkflows struct {
	registry   *MemberRegistry
	raftNode   *RaftNode
	httpClient *http.Client
}

// NewFederationWorkflows creates a new workflows instance.
func NewFederationWorkflows(registry *MemberRegistry, raftNode *RaftNode, httpClient *http.Client) *FederationWorkflows {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &FederationWorkflows{
		registry:   registry,
		raftNode:   raftNode,
		httpClient: httpClient,
	}
}

// JoinFederation joins an existing federation by contacting a bootstrap endpoint.
func (w *FederationWorkflows) JoinFederation(ctx context.Context, bootstrapEndpoint string, localMember *v1.FederationMember) (*JoinResponse, error) {
	req := JoinRequest{Member: localMember}

	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal join request: %w", err)
	}

	// Send join request to bootstrap endpoint
	url := bootstrapEndpoint + "/federation/v1/join"
	httpReq, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := w.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("join request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("join failed with status %d: %s", resp.StatusCode, string(bodyBytes))
	}

	var joinResp JoinResponse
	if err := json.NewDecoder(resp.Body).Decode(&joinResp); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	if !joinResp.Success {
		// If not the leader, redirect to leader
		if joinResp.LeaderEndpoint != "" {
			return w.JoinFederation(ctx, joinResp.LeaderEndpoint, localMember)
		}
		return nil, fmt.Errorf("join failed: %s", joinResp.Error)
	}

	return &joinResp, nil
}

// HandleJoinRequest handles an incoming join request.
// This should be called by the HTTP server when receiving POST /federation/v1/join
func (w *FederationWorkflows) HandleJoinRequest(reqBody *JoinRequest) *JoinResponse {
	// Check if we're the leader
	if !w.raftNode.IsLeader() {
		leaderAddr, _ := w.raftNode.GetLeader()
		endpoint := w.registry.LookupEndpoint(raft.ServerID(leaderAddr))
		return &JoinResponse{
			Success:        false,
			Error:          "not the leader",
			LeaderEndpoint: endpoint,
		}
	}

	member := reqBody.Member

	// Validate member
	if member.Uuid == "" || member.Name == "" {
		return &JoinResponse{
			Success: false,
			Error:   "member UUID and name are required",
		}
	}

	// Determine if this should be a voter or non-voter
	// First 5 members are voters, rest are learners
	isVoter := w.raftNode.ShouldPromoteToVoter()

	// Get member's Raft address (use first gossip endpoint)
	var raftAddr string
	if len(member.GossipEndpoints) > 0 {
		raftAddr = member.GossipEndpoints[0]
	} else if len(member.GrpcEndpoints) > 0 {
		raftAddr = member.GrpcEndpoints[0]
	} else {
		return &JoinResponse{
			Success: false,
			Error:   "member must have at least one endpoint",
		}
	}

	// Add to Raft cluster
	var err error
	if isVoter {
		err = w.raftNode.AddVoter(member.Uuid, raftAddr, 10*time.Second)
		member.IsRaftVoter = true
	} else {
		err = w.raftNode.AddNonvoter(member.Uuid, raftAddr, 10*time.Second)
		member.IsRaftVoter = false
	}

	if err != nil {
		return &JoinResponse{
			Success: false,
			Error:   fmt.Sprintf("failed to add to Raft cluster: %v", err),
		}
	}

	// Add member to FSM
	if err := w.registry.AddMember(member); err != nil {
		// Try to rollback Raft membership
		_ = w.raftNode.RemoveServer(member.Uuid, 5*time.Second)
		return &JoinResponse{
			Success: false,
			Error:   fmt.Sprintf("failed to add member: %v", err),
		}
	}

	// Return success with current state
	return &JoinResponse{
		Success:     true,
		LocalMember: member,
		Members:     w.registry.GetActiveMembers(),
		Config:      w.registry.GetConfig(),
	}
}

// LeaveFederation gracefully leaves the federation.
func (w *FederationWorkflows) LeaveFederation(ctx context.Context) error {
	localID := w.registry.GetLocalMemberID()

	// If we're the leader, transfer leadership first
	if w.raftNode.IsLeader() {
		// Try to transfer leadership
		if err := w.raftNode.raft.LeadershipTransfer().Error(); err != nil {
			fmt.Printf("warning: leadership transfer failed: %v\n", err)
		}

		// Wait for new leader
		time.Sleep(2 * time.Second)
	}

	// Find the leader and send leave request
	leaderAddr, _ := w.raftNode.GetLeader()
	if leaderAddr == "" {
		return fmt.Errorf("no leader available")
	}

	endpoint := w.registry.LookupEndpoint(raft.ServerID(leaderAddr))
	if endpoint == "" {
		return fmt.Errorf("could not find leader endpoint")
	}

	req := LeaveRequest{MemberID: localID}
	body, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("failed to marshal leave request: %w", err)
	}

	url := endpoint + "/federation/v1/leave"
	httpReq, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := w.httpClient.Do(httpReq)
	if err != nil {
		return fmt.Errorf("leave request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	var leaveResp LeaveResponse
	if err := json.NewDecoder(resp.Body).Decode(&leaveResp); err != nil {
		return fmt.Errorf("failed to decode response: %w", err)
	}

	if !leaveResp.Success {
		return fmt.Errorf("leave failed: %s", leaveResp.Error)
	}

	return nil
}

// HandleLeaveRequest handles an incoming leave request.
// This should be called by the HTTP server when receiving POST /federation/v1/leave
func (w *FederationWorkflows) HandleLeaveRequest(reqBody *LeaveRequest) *LeaveResponse {
	// Check if we're the leader
	if !w.raftNode.IsLeader() {
		return &LeaveResponse{
			Success: false,
			Error:   "not the leader",
		}
	}

	memberID := reqBody.MemberID
	if memberID == "" {
		return &LeaveResponse{
			Success: false,
			Error:   "member_id is required",
		}
	}

	// Remove from Raft cluster
	if err := w.raftNode.RemoveServer(memberID, 10*time.Second); err != nil {
		return &LeaveResponse{
			Success: false,
			Error:   fmt.Sprintf("failed to remove from Raft cluster: %v", err),
		}
	}

	// Remove from FSM
	if err := w.registry.RemoveMember(memberID); err != nil {
		return &LeaveResponse{
			Success: false,
			Error:   fmt.Sprintf("failed to remove member: %v", err),
		}
	}

	// Invalidate endpoint cache
	w.registry.InvalidateEndpointCache()

	return &LeaveResponse{Success: true}
}

// BootstrapFederation creates a new federation with this node as the first member.
func (w *FederationWorkflows) BootstrapFederation(localMember *v1.FederationMember, config *v1.FederationConfig) error {
	// Wait for Raft to elect us as leader (we're the only node)
	if err := w.raftNode.WaitForLeader(30 * time.Second); err != nil {
		return fmt.Errorf("failed to become leader: %w", err)
	}

	// Set up configuration
	if config == nil {
		config = &v1.FederationConfig{
			Apiver:                  v1.APIOBJECTS_VER,
			MaxGossipPeers:          3,
			GossipIntervalMs:        1000,
			AntiEntropyIntervalMs:   3600000,
			TombstoneRetentionHours: 168,
			CreatedAtNs:             time.Now().UnixNano(),
		}
	}

	// Update config via Raft
	if err := w.registry.UpdateConfig(config); err != nil {
		return fmt.Errorf("failed to set config: %w", err)
	}

	// Add ourselves as the first member
	localMember.IsRaftVoter = true
	localMember.State = v1.MemberState_MEMBER_STATE_ACTIVE
	if err := w.registry.AddMember(localMember); err != nil {
		return fmt.Errorf("failed to add local member: %w", err)
	}

	return nil
}

// GetFederationStatus returns the current federation status.
func (w *FederationWorkflows) GetFederationStatus() *FederationStatus {
	status := &FederationStatus{
		LocalMemberID: w.registry.GetLocalMemberID(),
		IsLeader:      w.raftNode.IsLeader(),
		RaftState:     w.raftNode.GetState().String(),
		MemberCount:   w.registry.MemberCount(),
		ActiveCount:   w.registry.ActiveMemberCount(),
		VoterCount:    w.raftNode.VoterCount(),
		CurrentEpoch:  w.registry.GetCurrentEpoch(),
		LastLogIndex:  w.raftNode.LastIndex(),
	}

	leaderAddr, leaderID := w.raftNode.GetLeader()
	status.LeaderID = string(leaderID)
	status.LeaderAddr = string(leaderAddr)

	return status
}

// FederationStatus contains the current federation status.
type FederationStatus struct {
	LocalMemberID string `json:"local_member_id"`
	IsLeader      bool   `json:"is_leader"`
	LeaderID      string `json:"leader_id"`
	LeaderAddr    string `json:"leader_addr"`
	RaftState     string `json:"raft_state"`
	MemberCount   int    `json:"member_count"`
	ActiveCount   int    `json:"active_count"`
	VoterCount    int    `json:"voter_count"`
	CurrentEpoch  uint64 `json:"current_epoch"`
	LastLogIndex  uint64 `json:"last_log_index"`
}
