// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package agentctl

import (
	"context"
	crand "crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/myriplane/log"
	spec "github.com/myriplane/pkg/internalapispec/v1/agentctl"
	"google.golang.org/grpc/codes"

	// "google.golang.org/grpc/credentials"
	// "google.golang.org/grpc/peer"
	//protoreflect "google.golang.org/protobuf/reflect/protoreflect"

	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
)

type AgentControlServiceImpl struct {
	spec.UnimplementedAgentControlServiceServer
}

// streamHub manages active agent task streams and tenant routing
type streamHub struct {
	mu               sync.RWMutex
	myriagentStreams map[string]*agentStream
}

type agentStream struct {
	stream        spec.AgentControlService_TaskChannelServer
	sendMu        sync.Mutex
	myriagentID   string
	keepaliveStop chan struct{}
	lastSeen      int64
}

var hub = &streamHub{
	myriagentStreams: make(map[string]*agentStream),
}

// ack store for tasks (in-memory)
var ackStore sync.Map // taskId -> *spec.TaskAck

// GetTaskAck returns an ack if present
func GetTaskAck(taskId string) (*spec.TaskAck, bool) {
	if v, ok := ackStore.Load(taskId); ok {
		if ack, ok2 := v.(*spec.TaskAck); ok2 {
			return ack, true
		}
	}
	return nil, false
}

// Need a function to check stream connectivity from myriplaneSide.
// This function should run in background and check the stream connectivity in random exponential backoff.

func (h *streamHub) registerStream(s spec.AgentControlService_TaskChannelServer, myriagentID string) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	as := &agentStream{
		stream:        s,
		myriagentID:   myriagentID,
		keepaliveStop: make(chan struct{}),
		lastSeen:      time.Now().UnixNano(),
	}
	if myriagentID == "" {
		return false, fmt.Errorf("myriagentID is required")
	}
	//remove myriagent- prefix if present
	myriagentID = strings.TrimPrefix(myriagentID, "myriagent-")
	h.myriagentStreams[myriagentID] = as
	log.Debugf("StreamHub: Registered TaskChannel stream for myriagentId %s", myriagentID)
	return true, nil
}

func (h *streamHub) unregisterStream(myriagentId string) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if myriagentId == "" {
		return false, fmt.Errorf("myriagentID is required")
	}
	myriagentId = strings.TrimPrefix(myriagentId, "myriagent-")
	log.Debugf("StreamHub: Unregistering TaskChannel stream for myriagentId %s", myriagentId)
	if _, ok := h.myriagentStreams[myriagentId]; ok {
		// signal keepalive to stop if present
		if h.myriagentStreams[myriagentId].keepaliveStop != nil {
			close(h.myriagentStreams[myriagentId].keepaliveStop)
		}
		delete(h.myriagentStreams, myriagentId)
		log.Debugf("StreamHub: Unregistered TaskChannel stream for myriagentId %s", myriagentId)
		return true, nil
	}
	return false, fmt.Errorf("myriagentId %s not found", myriagentId)
}

func (h *streamHub) getStreamByMyriAgentID(myriAgentID string) (*agentStream, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	myriAgentID = strings.TrimPrefix(myriAgentID, "myriagent-")
	present := false
	if as, present := h.myriagentStreams[myriAgentID]; present {
		return as, present
	}

	log.Debugf("StreamHub: getStreamByMyriID: stream found= %v stream-map %v", present, h.myriagentStreams)
	return nil, present
}

func (h *streamHub) getStreamByVirtualClusterId(vcId string) (*agentStream, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	log.VDebugf(2, "StreamHub: getStreamByVirtualClusterId: stream-map %v", h.myriagentStreams)
	myriagentID, ok, err := apiobjects.LookupMyriagentIdByVCId(vcId)
	log.VDebugf(2, "StreamHub: LookupMyriagentIdByVCId: myriagentID=%s, ok=%t, err=%v", myriagentID, ok, err)
	if err != nil || !ok || myriagentID == "" {
		return nil, false
	}
	if as, ok := h.myriagentStreams[myriagentID]; ok {
		log.Debugf("StreamHub: getStreamByVirtualClusterId: found agent stream for vcId=%s, myriagentID=%s", vcId, myriagentID)
		return as, true
	}
	log.Warnf("StreamHub: getStreamByVirtualClusterId: no agent stream found for vcId=%s", vcId)
	return nil, false
}

// SendModifyVcnpToVc forwards a VCNP modification task over the agent stream for the given VC
func SendModifyVcnpToVc(modifyVcnpRequest *spec.ModifyVCNPRequest) (taskID string, err error) {
	log.VDebugf(2, "SendModifyVcnpToVc: received  modifyVcnpRequest=%v ", modifyVcnpRequest)
	vcId := modifyVcnpRequest.GetVcId()
	as, ok := hub.getStreamByVirtualClusterId(vcId)
	if !ok {
		return "", fmt.Errorf("no agent stream found for vc %s", vcId)
	}
	// generate task id
	buf := make([]byte, 8)
	if _, err = crand.Read(buf); err != nil {
		return "", fmt.Errorf("failed to generate task id: %w", err)
	}
	taskID = hex.EncodeToString(buf)
	modifyVcnpRequest.TaskId = taskID
	msg := &spec.StreamMessage{Msg: &spec.StreamMessage_ModifyVcnTask{ModifyVcnTask: modifyVcnpRequest}}
	as.sendMu.Lock()
	defer as.sendMu.Unlock()
	if err = as.stream.Send(msg); err != nil {
		go func() {
			_, err = hub.unregisterStream(as.myriagentID)
			if err != nil {
				log.Errorf("error unregistering myriagent = %s", as.myriagentID)
			}
		}()
		return "", fmt.Errorf("failed to send modify-vcnp to instance %s: %w", as.myriagentID, err)
	}
	log.Infof("Dispatched ModifyVCNP(task_id=%s) to VC %s via instance %s", modifyVcnpRequest.TaskId, vcId, as.myriagentID)
	return taskID, nil
}

// ResolveMyriIDToStream returns the agent stream for a given myriagentId
func ResolveMyriAgentIDToStream(myriAgentID string) (spec.AgentControlService_TaskChannelServer, bool) {
	as, ok := hub.getStreamByMyriAgentID(myriAgentID)
	if !ok {
		return nil, false
	}
	return as.stream, true
}

func (s AgentControlServiceImpl) Status(ctx context.Context, req *spec.StatusRequest) (ret *spec.StatusResponse, err error) {
	log.VDebugf(2, "AgentControlService.Status called")

	if req == nil {
		log.Errorf("Status request is nil")
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.InvalidArgument, "Invalid request", nil)
	}

	log.VDebugf(2, "Agent status - Instance: %s, Uptime: %d ns, Errors: %d",
		req.InstanceId, req.Uptime, len(req.Errors))

	if len(req.Errors) > 0 {
		log.Warnf("Agent %s reported %d errors: %v", req.InstanceId, len(req.Errors), req.Errors)
	}

	// Process any action responses from the agent
	if len(req.ActionResponses) > 0 {
		log.Debugf("Agent %s reported %d action responses", req.InstanceId, len(req.ActionResponses))
		for _, actionResp := range req.ActionResponses {
			log.Debugf("Action response status: %s", actionResp.Status)
		}
	}

	// TODO: Implement logic to determine what actions to send back to the agent
	// For now, return empty actions array
	var actions []*spec.AgentActionRequest

	ret = &spec.StatusResponse{
		Status:  "OK",
		Actions: actions,
	}

	log.Debugf("Responding to agent %s with status: %s", req.InstanceId, ret.Status)
	return ret, nil
}

// myriagent calls this API to register itself with myriplane only for the first time.
func (s AgentControlServiceImpl) Register(ctx context.Context, req *spec.RegisterRequest) (ret *spec.RegisterResponse, err error) {
	log.VDebugf(2, "AgentControlService.Register called")

	if req == nil {
		log.Errorf("Register request is nil")
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.InvalidArgument, "Invalid request", nil)
	}

	log.Infof("Agent registration request from myri_id: %s", req.MyriId)

	// If cluster_id provided, upsert cluster→agent mapping
	if req.Metadata != nil {
		if clusterID, ok := req.Metadata["cluster_id"]; ok && clusterID != "" {
			if err := apiobjects.StoreClusterToAgentMapping(clusterID, req.MyriId); err != nil {
				log.Errorf("Failed to store cluster→agent mapping for cluster %s: %v", clusterID, err)
			} else {
				log.Infof("Registered cluster→agent mapping: %s → %s", clusterID, req.MyriId)
			}
		}
	}

	// Generate a unique registration token
	tokenBytes := make([]byte, 16)
	_, err = crand.Read(tokenBytes)
	if err != nil {
		log.Errorf("Failed to generate registration token: %v", err)
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "Failed to generate registration token", err)
	}
	registrationToken := hex.EncodeToString(tokenBytes)

	log.Infof("Generated registration token for agent %s: %s", req.MyriId, registrationToken)

	ret = &spec.RegisterResponse{
		RegistrationToken: registrationToken,
		Status:            "registered",
	}

	log.Infof("Successfully registered agent %s with token %s", req.MyriId, registrationToken)
	return ret, nil
}

func (s AgentControlServiceImpl) HeartBeat(ctx context.Context, req *spec.HeartBeatRequest) (ret *spec.HeartBeatResponse, err error) {
	log.VDebugf(2, "AgentControlService.HeartBeat called")

	if req == nil {
		log.Errorf("HeartBeat request is nil")
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.InvalidArgument, "Invalid request", nil)
	}

	log.VDebugf(2, "Heartbeat from agent: %s at timestamp: %d", req.MyriagentId, req.Timestamp)

	// Calculate time difference for connectivity check
	currentTime := time.Now().UnixNano()
	timeDiff := currentTime - req.Timestamp

	// Log if there's significant time drift (more than 30 seconds)
	if timeDiff > 30*time.Second.Nanoseconds() || timeDiff < -30*time.Second.Nanoseconds() {
		log.Warnf("Agent %s has significant time drift: %v", req.InstanceId, time.Duration(timeDiff))
	}

	ret = &spec.HeartBeatResponse{
		Status:          "OK",
		ServerTimestamp: currentTime,
		Message:         "Heartbeat received",
	}

	if _, ok := hub.getStreamByMyriAgentID(req.MyriagentId); !ok {
		// Signal the agent to open the TaskChannel immediately
		ret.Message = "open_stream"
	}

	log.VDebugf(2, "Responding to heartbeat from agent %s", req.MyriagentId)
	return ret, nil
}

var _ spec.AgentControlServiceServer = AgentControlServiceImpl{}

// TaskChannel implements the bidirectional control stream between agent and plane
func (s AgentControlServiceImpl) TaskChannel(stream spec.AgentControlService_TaskChannelServer) error {
	// Expect the first message to be RegisterInfo
	first, err := stream.Recv()
	if err != nil {
		log.Errorf("TaskChannel: failed to receive initial register info: %v", err)
		return err
	}
	log.VDebugf(2, "TaskChannel: received initial register info: myri_id=%s", first.MyriId)

	myriAgentId := first.MyriId
	// check to make sure that the first message is RegistrationRequest
	firstMessage := first.Msg.(*spec.StreamMessage_Register)
	if firstMessage == nil {
		log.Errorf("TaskChannel: first message is not a RegistrationRequest")
		return apiobjects.MakeMyriGrpcErrorNoFail(codes.InvalidArgument, "first message is not a RegistrationRequest", nil)
	}

	as, exists := hub.getStreamByMyriAgentID(myriAgentId)
	//
	//

	if !exists {
		//If stream doesnt exist, register it.
		log.Infof("TaskChannel: no agent stream found for myri_id %s registering now", myriAgentId)
		ok, err := hub.registerStream(stream, myriAgentId)
		if err != nil || !ok {
			if err != nil {
				log.Errorf("TaskChannel: failed to register stream for %s: %v", myriAgentId, err)
			} else {
				log.Errorf("TaskChannel: registerStream returned false for %s", myriAgentId)
			}
			return apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "stream registration failed", err)
		}
		// assign the registered stream to the as variable
		as, _ = hub.getStreamByMyriAgentID(myriAgentId)
	} else {
		// refresh stream reference and lastSeen
		log.VDebugf(2, "TaskChannel: stream found for myri_id %s refreshing stream", myriAgentId)
		as.stream = stream
		as.lastSeen = time.Now().UnixNano()
	}
	log.Infof("TaskChannel: stream registered for myri_id=%s", myriAgentId)

	// No server-initiated keepalive; rely on agent-side Ping and ensure registration on every inbound message

	for {
		in, err := stream.Recv()
		if err != nil {
			log.Warnf("TaskChannel: stream closed for instance %s: %v", myriAgentId, err)
			return nil
		}
		// update lastSeen on any message
		if as != nil {
			as.lastSeen = time.Now().UnixNano()
		}
		switch v := in.Msg.(type) {
		case *spec.StreamMessage_Ping:
			// Use the authenticated myri_id from context (no need to extract from message)
			log.VDebugf(2, "TaskChannel: received ping from authenticated myriagentId %s", myriAgentId)

			inboundId := in.GetMyriId()
			log.VDebugf(2, "TaskChannel: received ping from Inbound message myriagentId %s", inboundId)
			if inboundId == "" {
				inboundId = myriAgentId
			}
			if inboundId != "" {
				// refresh/update the stream registration to guard against missing map entries
				cs, present := hub.getStreamByMyriAgentID(inboundId)
				if !present || cs == nil {
					// register (or re-register) the stream under this myri_id
					log.VDebugf(2, "TaskChannel: ping-triggered , the stream is not present, registering stream for myriagentId %s", inboundId)
					if ok, err := hub.registerStream(stream, inboundId); !ok || err != nil {
						if err != nil {
							log.Warnf("TaskChannel: ping-triggered re-register failed for %s: %v", inboundId, err)
						}
					} else {
						as, _ = hub.getStreamByMyriAgentID(inboundId)
						log.Debugf("TaskChannel: ping-triggered stream registration ensured for myriagentId %s", inboundId)
					}
				}
			}
			// Respond with Pong including myri_id
			_ = sendPong(stream, myriAgentId, v.Ping.Ts)
		case *spec.StreamMessage_TaskAck:
			log.Infof("TaskAck from %s: task_id=%s status=%s details=%s", myriAgentId, v.TaskAck.TaskId, v.TaskAck.Status, v.TaskAck.Details)
			ackStore.Store(v.TaskAck.TaskId, v.TaskAck)
		default:
			log.Debugf("TaskChannel: received unhandled message type from %s", myriAgentId)
		}
	}
}

func sendPong(stream spec.AgentControlService_TaskChannelServer, myriID string, ts int64) error {
	msg := &spec.StreamMessage{MyriId: myriID, Msg: &spec.StreamMessage_Pong{Pong: &spec.Pong{Ts: ts}}}
	// Protect concurrent sends using the hub lock to find stream object and its mutex
	// Since we don't have the agentStream here, just do best-effort send without extra lock
	if err := stream.Send(msg); err != nil {
		log.Debugf("TaskChannel: failed to send Pong: %v", err)
		return err
	}
	return nil
}
