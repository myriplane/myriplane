// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package vc

// This is where APIs for creating virtual clusters using the K8s cluster-api-provider-nested
// will be implemented. This is a work in progress.

import (
	"context"
	"fmt"
	"strings"
	"time"

	loglib "github.com/myriplane/log"
	vcnp "github.com/myriplane/pkg/api/v1/vcnp"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	spec "github.com/myriplane/pkg/apispec/v1/vc"
	tunables "github.com/myriplane/pkg/apitunables/v1"
	clusterctl "github.com/myriplane/pkg/controller/cluster"
	wkflwctl "github.com/myriplane/pkg/controller/workflow"
	agentctlspec "github.com/myriplane/pkg/internalapispec/v1/agentctl"
	apireqqueue "github.com/myriplane/pkg/queue/apireq"
	"github.com/myriplane/pkg/store/common"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
)

const (
	VC_BY_NAME_INDEX = "byname"
	// master index for tenants:
	VC_BY_UUID_INDEX = "byuuid"
)

var log *loglib.TaggedLogger

func init() {
	log = loglib.GetTaggedLogger("APIVCS", "API for Virtual Cluster info")
}

type VCServiceSetup struct {
	storage common.Storage
	// key used to store all tenant indexes
	VCBaseKey  string
	debuglevel int
}

var setup *VCServiceSetup

func InitVCServiceSetup(basekey string, storage common.Storage, debuglevel int) {
	if setup != nil {
		panic("VCServiceSetup already initialized")
	}
	setup = &VCServiceSetup{
		storage:    storage,
		VCBaseKey:  basekey,
		debuglevel: debuglevel,
	}
}

func Setup() *VCServiceSetup {
	if setup == nil {
		panic("TenantServiceSetup not initialized")
	}
	return setup
}

// CreateVirtualCluster(context.Context, *CreateVirtualClusterRequest) (*CreateVirtualClusterResponse, error)
// DeleteVirtualCluster(context.Context, *DeleteVirtualClusterRequest) (*DeleteVirtualClusterResponse, error)
// GetVirtualClusterStats(context.Context, *GetVirtualClusterRequest) (*GetVirtualClusterResponse, error)
// // send a k8s control plane request directly to a virtual cluster
// VirtualClusterAPIRequest(context.Context, *cluster.SendAPIRequestRequest) (*cluster.SendAPIRequestResponse, error)
// VirtualClusterUpdates(VirtualClusterService_VirtualClusterUpdatesServer) error

type VirtualClusterService struct {
	spec.UnimplementedVirtualClusterServiceServer
}

func (s VirtualClusterService) CreateVirtualCluster(ctx context.Context, req *spec.CreateVirtualClusterRequest) (*spec.CreateVirtualClusterResponse, error) {
	// not implemented
	log.Errorf("CreateVirtualCluster not implemented")
	return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Unimplemented, "CreateVirtualCluster not implemented", nil)
}

// func (s VirtualClusterService) DeleteVirtualCluster(ctx context.Context, req *spec.DeleteVirtualClusterRequest) (*spec.DeleteVirtualClusterResponse, error) {

// 	ctlreq := clusterctl.CtlRequest{
// 		Type:        clusterctl.CREATE_VC,
// 		ClusterId:   cluster.Uuid,
// 		ClusterName: cluster.Name,
// 		ReqData: &clusterctl.CreateVCRequestData{
// 			TenantName:    pwf.OrigReq.Tenant.Name,
// 			TenantVCPatch: vcPatch,
// 		},
// 		OnComplete: waitforcreation,
// 	}
// 	clusterctl.Ctl().Submit(&ctlreq)

// 	return nil, nil
// }

func (s VirtualClusterService) DeleteVirtualClusters(ctx context.Context, req *spec.DeleteVirtualClusterRequest) (resp *spec.DeleteVirtualClusterResponse, err error) {

	Q := apireqqueue.GetAPIQueue()
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		log.Errorf("Not able to get metadata from context. can't create deferred request - b/c can't identify unique caller")
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "can't identify unique caller", nil)
	}
	authHeaders := md.Get("authorization")
	// this should not happen - it would be caught in the auth middleware
	if len(authHeaders) == 0 || len(authHeaders[0]) == 0 {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Unauthenticated, "no authorization header found (PatchTenant)", nil)
	}

	resp = &spec.DeleteVirtualClusterResponse{
		Status: make([]*spec.RequestStatusTuple, 0, len(req.Vc)),
	}

	for _, vcid := range req.Vc {

		id, err := Q.NewApiRequest(nil, authHeaders[0])
		if err != nil {
			log.Errorf("Error creating deferred request: %v", err)
			return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "error creating deferred request", err)
		}

		waitchan := make(chan bool)

		var successData *clusterctl.CtlDeleteVCRequestSuccessData

		waitfordeletion := func(dat interface{}, err error) {
			if err != nil {
				log.Errorf("DeleteVirtualClusters: error deleting virtual cluster: %v", err)
				err = apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "error deleting virtual cluster", err)
				_ = Q.CompleteApiRequest(id.GetUuid(), apireqqueue.FAILED, err.Error(), "", nil)
			} else {
				log.Debugf("DeleteVirtualClusters: VC %s deleted - step 1 ok", vcid.Name)
				//				Q.CompleteApiRequest(id.GetUuid(), apireqqueue.SUCCESS, "", fmt.Sprintf("Virtual cluster %s deleted", vcid.Name), nil)
			}
			if dat != nil {
				var ok bool
				successData, ok = dat.(*clusterctl.CtlDeleteVCRequestSuccessData)
				if !ok {
					log.Errorf("DeleteVirtualClusters: error casting data to CtlDeleteVCRequestSuccessData")
				}
			}
			close(waitchan)
		}

		go func() {
			select {
			case <-waitchan:
				id.Printf("DeleteVirtualClusters: VC %s deleted - step 1 ok - got waitchan", vcid.Name)
				log.Debugf("DeleteVirtualClusters: VC %s deleted - step 1 ok - got waitchan", vcid.Name)
			case <-time.After(tunables.GetVCDeletionTimeout()):
				id.Errorf("DeleteVirtualClusters: VC %s deleted - step 1 timeout", vcid.Name)
				log.Errorf("DeleteVirtualClusters: VC %s deleted - step 1 timeout", vcid.Name)
				err = apiobjects.MakeMyriGrpcErrorNoFail(codes.DeadlineExceeded, "timeout waiting for VC deletion", nil)
				_ = Q.CompleteApiRequest(id.GetUuid(), apireqqueue.FAILED, err.Error(), "", nil)
				return
			}
			// step 2: once the VC is deleted
			// remove the reference to it from any Tenants
			log.Debugf("DeleteVirtualClusters API: doing step 2 for %s", vcid.Name)
			if successData != nil {
				err = apiobjects.RemoveVCReferenceFromAllTenants(successData.VcGlobalName, id)
				if err != nil {
					id.Errorf("DeleteVirtualClusters: error removing VC reference from all tenants: %v", err)
					log.Errorf("DeleteVirtualClusters: error removing VC reference from all tenants: %v", err)
					_ = Q.CompleteApiRequest(id.GetUuid(), apireqqueue.FAILED, err.Error(), "", nil)
				} else {
					id.Printf("DeleteVirtualClusters: VC %s deleted - step 2 - removed reference from all tenants", vcid.Name)
					log.Infof("DeleteVirtualClusters: VC %s deleted - step 2 - removed reference from all tenants", vcid.Name)
					_ = Q.CompleteApiRequest(id.GetUuid(), apireqqueue.SUCCESS, "", fmt.Sprintf("VC %s deleted", vcid.Name), nil)
				}
			} else {
				id.Errorf("DeleteVirtualClusters:error deleting virtual cluster - do not have a VC global id: %v", err)
				log.Errorf("DeleteVirtualClusters:error deleting virtual cluster - do not have a VC global id: %v", err)
				err = apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "error deleting virtual cluster - no global id", err)
				_ = Q.CompleteApiRequest(id.GetUuid(), apireqqueue.FAILED, err.Error(), "", nil)
			}
		}()

		ctlreq := clusterctl.CtlRequest{
			Type:        clusterctl.DELETE_VC,
			ClusterId:   vcid.ClusterUuid,
			ClusterName: vcid.ClusterName,
			ReqData: &clusterctl.DeleteVCRequestData{
				// if a specific tenant is making this request, we need to pass that in
				// if its admin - then we should just leave it blank
				TenantName: "",
				VcName:     vcid.Name,
			},
			OnComplete: waitfordeletion,
		}
		ctlreq.AddDeferredResponse(id.GetUuid(), apiobjects.CLUSTER_DEFERRED_RESPONSE_DEL_VC, false)

		// Step 1: submit request to delete the VC
		err = clusterctl.Ctl().Submit(&ctlreq)
		if err != nil {
			log.Errorf("DeleteVirtualClusters: error deleting virtual cluster: %v", err)
			err = apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "error deleting virtual cluster: failed to submit request", err)
			_ = Q.CompleteApiRequest(id.GetUuid(), apireqqueue.FAILED, err.Error(), "", nil)
			resp.Status = append(resp.Status, &spec.RequestStatusTuple{
				ReqId:  id.GetUuid(),
				Status: "failed to submit request",
			})
		} else {
			resp.Status = append(resp.Status, &spec.RequestStatusTuple{
				ReqId:  id.GetUuid(),
				Status: "submitted",
			})
		}
	}

	return
}

// func (s VirtualClusterService) DeleteVirtualCluster(ctx context.Context, req *spec.DeleteVirtualClusterRequest) (*spec.DeleteVirtualClusterResponse, error) {
// 	return nil, nil
// }

func (s VirtualClusterService) getVCInfo(vc *apiobjects.VC, wide bool) *spec.VCInfo {
	info := &spec.VCInfo{
		ClusterId:   vc.ClusterUuid,
		VcName:      vc.Name,
		VcId:        vc.Uuid,
		Status:      vc.Status,
		ClusterName: vc.ClusterName,
		//			Metrics:    vc.Metrics,
	}
	log.Debugf("getVCInfo: %s wide=%t", vc.Uuid, wide)

	info.Vc = vc
	if wide {
		info.Trackedobjs = make(map[string]*apiobjects.TrackedK8SObj)

		if vc.Deployments != nil {
			log.VDebugf(1, "Vc.Deployments: %d", len(vc.Deployments))
			for _, deployment := range vc.Deployments {
				log.VDebugf(1, "Deployment: %s", deployment.Name)
				if deployment.Tracking != nil {
					log.VDebugf(1, "Deployment.Tracking: %d", len(deployment.Tracking))
					for _, tracking := range deployment.Tracking {
						k8sobj, err := apiobjects.GetTrackedK8sObjById(tracking)
						if err != nil {
							info.Trackedobjs[tracking] = k8sobj
						} else {
							log.Errorf("error getting tracked k8s object: %v", err)
						}
					}
				}
			}
		} else {
			log.VDebugf(1, "Vc.Deployments: nil")
		}
		if vc.HookRuns != nil {
			log.VDebugf(1, "Vc.HookRuns: %d", len(vc.HookRuns))
			// for _, run := range vc.HookRuns {
			// if run.Tracking != nil {
			// 	log.VDebugf(1, "HookRun.Tracking: %d", len(run.Tracking))
			// 	for _, tracking := range run.Tracking {
			// 		k8sobj, err := apiobjects.GetTrackedK8sObjById(tracking)
			// 		if err != nil {
			// 			info.Trackedobjs[tracking] = k8sobj
			// 		} else {
			// 			log.Errorf("error getting tracked k8s object: %v", err)
			// 		}
			// 	}
			// } else {
			// 	log.VDebugf(1, "HookRun.Tracking: nil")
			// }
			// }
		} else {
			log.VDebugf(1, "Vc.HookRuns: nil")
		}
	}
	return info
}

func (s VirtualClusterService) GetVirtualClusterStats(ctx context.Context, req *spec.GetVirtualClusterRequest) (*spec.GetVirtualClusterResponse, error) {
	resp := &spec.GetVirtualClusterResponse{}
	if req.ClusterId == nil {
		log.Debugf("GetVirtualClusterStats: all vcs")
		// all vcs
		vcs, err := GetVCs()
		if err != nil {
			return nil, err
		}
		for _, vc := range vcs {
			info := s.getVCInfo(vc, req.Wide)
			resp.Vc = append(resp.Vc, info)
		}
	} else {
		log.Debugf("GetVirtualClusterStats: specific vcs: %v", req.ClusterId)
		for _, id := range req.ClusterId {
			vc, err := GetVCByUUID(id)
			if err != nil {
				return nil, err
			}
			info := s.getVCInfo(vc, req.Wide)
			resp.Vc = append(resp.Vc, info)
		}
	}
	return resp, nil
}

func (s VirtualClusterService) VirtualClusterAPIRequest(context.Context, *spec.SendAPIRequestRequest) (*spec.SendAPIRequestResponse, error) {
	return nil, nil
}

func (s VirtualClusterService) VirtualClusterUpdates(sp spec.VirtualClusterService_VirtualClusterUpdatesServer) error {
	return nil
}

// submitVCNPUpdateWorkflow is a helper function that processes a single VC update request.
// It looks up the VC, creates an API request, prepares the workflow request, and submits it.
// Returns the request ID and an error status string (empty if successful).
func (s VirtualClusterService) submitVCNPUpdateWorkflow(vcIdStr string, baseReq *spec.UpdateVCNPRequest, authHeader string) (reqId string, status string) {
	vc, err := apiobjects.LookupVirtualClusterById(vcIdStr)
	if err != nil || vc == nil {
		return "", "vc not found"
	}

	Q := apireqqueue.GetAPIQueue()
	id, err := Q.NewApiRequest(nil, authHeader)
	if err != nil {
		return "", "failed to create request"
	}

	per := &agentctlspec.ModifyVCNPRequest{
		VcId:                  vc.Uuid,
		VcName:                vc.Name,
		VcNamespace:           vc.InClusterNamespace,
		NewPolicy:             baseReq.GetNewPolicy(),
		RestrictTenantTraffic: baseReq.GetRestrictTenantTraffic(),
	}
	if tname, err := apiobjects.LookupTenantNameByVCId(vc.Uuid); err == nil {
		per.TenantName = tname
	}

	wf := vcnp.NewVCNPWorkflow(id.GetUuid(), per)
	_, err = wkflwctl.Ctl().SubmitForRun(vcnp.WORKFLOW_MODIFY_VCNP, vcnp.LAST_STEP, id, wf.ToWfData)
	if err != nil {
		return id.GetUuid(), "failed to submit"
	}
	return id.GetUuid(), "submitted"
}

// getVCIdsForTenant retrieves all VC IDs for a given tenant (by name or UUID)
func getVCIdsForTenant(tenantName, tenantUuid string) ([]string, error) {
	var tenant *apiobjects.Tenant
	var err error

	// Lookup tenant by name or UUID
	if tenantName != "" {
		tenant, err = apiobjects.LookupTenantByName(tenantName)
		if err != nil {
			return nil, fmt.Errorf("failed to lookup tenant by name '%s': %w", tenantName, err)
		}
	} else if tenantUuid != "" {
		tenant, err = apiobjects.LookupTenantByUUID(tenantUuid)
		if err != nil {
			return nil, fmt.Errorf("failed to lookup tenant by UUID '%s': %w", tenantUuid, err)
		}
	} else {
		return nil, fmt.Errorf("either tenant name or UUID must be provided")
	}

	if tenant == nil {
		return nil, fmt.Errorf("tenant not found")
	}

	// Extract VC IDs from tenant
	if len(tenant.VirtualClusters) == 0 {
		return []string{}, nil
	}

	vcIds := make([]string, 0, len(tenant.VirtualClusters))
	for _, vc := range tenant.VirtualClusters {
		vcGlobalName := apiobjects.VcGlobalName(vc.ClusterUuid, vc.Name)
		vcIds = append(vcIds, vcGlobalName)
	}

	return vcIds, nil
}

// UpdateVirtualClusterNetworkPolicy queues a workflow to modify the VCNP for a VC
func (s VirtualClusterService) UpdateVirtualClusterNetworkPolicy(ctx context.Context, req *spec.UpdateVCNPRequest) (*spec.UpdateVCNPResponse, error) {
	log.Infof("UpdateVirtualClusterNetworkPolicy: %v", req)

	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return &spec.UpdateVCNPResponse{Status: "error", Error: "missing metadata"}, nil
	}
	authHeaders := md.Get("authorization")
	if len(authHeaders) == 0 || len(authHeaders[0]) == 0 {
		return &spec.UpdateVCNPResponse{Status: "error", Error: "unauthenticated"}, nil
	}

	// Validation: tenant_name and tenant_uuid are mutually exclusive
	if req.GetTenantName() != "" && req.GetTenantUuid() != "" {
		return &spec.UpdateVCNPResponse{
			Status: "error",
			Error:  "tenant_name and tenant_uuid cannot both be specified",
		}, nil
	}

	// If tenant is specified, discover VC IDs for the tenant
	if req.GetTenantName() != "" || req.GetTenantUuid() != "" {
		vcIds, err := getVCIdsForTenant(req.GetTenantName(), req.GetTenantUuid())
		log.VDebugf(2, "UpdateVirtualClusterNetworkPolicy: VC IDs for tenant: %v", vcIds)
		if err != nil {
			return &spec.UpdateVCNPResponse{
				Status: "error",
				Error:  fmt.Sprintf("failed to discover VCs for tenant: %v", err),
			}, nil
		}

		if len(vcIds) == 0 {
			// No VCs found for tenant - return success with empty results
			return &spec.UpdateVCNPResponse{
				Status:  "queued",
				Results: []*spec.RequestStatusTuple{},
			}, nil
		}

		// Process all VCs in the tenant
		tuples := make([]*spec.RequestStatusTuple, 0, len(vcIds))
		for _, vcId := range vcIds {
			reqId, status := s.submitVCNPUpdateWorkflow(vcId, req, authHeaders[0])
			tuples = append(tuples, &spec.RequestStatusTuple{ReqId: reqId, Status: status})
		}
		return &spec.UpdateVCNPResponse{Status: "queued", Results: tuples}, nil
	}

	// If multiple VC IDs provided, process them all and return aggregated status
	if len(req.GetVcIds()) > 0 {
		tuples := make([]*spec.RequestStatusTuple, 0, len(req.GetVcIds()))
		for _, idStr := range req.GetVcIds() {
			reqId, status := s.submitVCNPUpdateWorkflow(idStr, req, authHeaders[0])
			tuples = append(tuples, &spec.RequestStatusTuple{ReqId: reqId, Status: status})
		}
		return &spec.UpdateVCNPResponse{Status: "queued", Results: tuples}, nil
	}

	return &spec.UpdateVCNPResponse{Status: "error", Error: "invalid request"}, nil
}

// compile time check
var _ spec.VirtualClusterServiceServer = &VirtualClusterService{}

// UUid is based on the global name. Also see apiobjects.VcGlobalName() and LookupVirtualClusterByGlobalName()
func GetVCByUUID(uuid string) (ret *apiobjects.VC, err error) {
	setup := Setup()

	obj, err := setup.storage.GetObject(setup.VCBaseKey + "/" + uuid)
	if err != nil {
		err = fmt.Errorf("error retrieving VC by uuid: %w", err)
		return
	}
	vc, ok := obj.(*apiobjects.VC)
	if ok {
		ret = vc
	} else {
		err = fmt.Errorf("cast failed: key was not a VC")
	}
	return
}

func GetVCs() (ret []*apiobjects.VC, err error) {
	setup := Setup()
	objs, err := setup.storage.GetObjects(setup.VCBaseKey)
	if err != nil {
		err = fmt.Errorf("error retrieving VCs: %w", err)
		return
	}
	for k, obj := range objs {
		if obj == nil {
			continue
		}
		vc, ok := obj.(*apiobjects.VC)
		if ok {
			ret = append(ret, vc)
		} else {
			if strings.HasPrefix(k, apiobjects.DELETED_SUBKEY_VC) {
				continue
			}
			log.Errorf("cast failed: key was not a VC (was %T)", obj)
		}
	}
	return
}
