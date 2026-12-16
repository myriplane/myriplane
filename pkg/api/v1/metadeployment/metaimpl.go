// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package metadeployment

import (
	"context"
	"errors"
	"fmt"

	"buf.build/go/protovalidate"
	loglib "github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	spec "github.com/myriplane/pkg/apispec/v1/metadeployment"
	ctldeploy "github.com/myriplane/pkg/controller/deployment"
	ctltools "github.com/myriplane/pkg/controller/tools"
	apireqqueue "github.com/myriplane/pkg/queue/apireq"
	"github.com/myriplane/pkg/store/common"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
)

const (
	TENANT_BY_NAME_INDEX = "byname"
	// master index for tenants:
	TENANT_BY_UUID_INDEX = "byuuid"

	METADEPLOYMENTS_BY_TENANTNAME_INDEX = "byTenantName"
	METADEPLOYMENTS_BY_TENANTID_INDEX   = "byTenantId"
)

var log *loglib.TaggedLogger

func init() {
	log = loglib.GetTaggedLogger("APIMED", "API MetaDeployment")
}

// MetaDeploymentServiceImpl is the implementation of the MetaDeploymentServiceServer interface
type MDServiceSetup struct {
	storage common.Storage
	// key used to store all tenant indexes
	tenantBaseKey          string
	metaDeploymentsBaseKey string
	vcIndexBaseKey         string
	debuglevel             int
}

var setup *MDServiceSetup

type Config struct {
	// the storage driver
	Storage common.Storage
	// the base key for the cluster index
	TenantBaseKey          string
	MetaDeploymentsBaseKey string
	VCIndexBaseKey         string
	DebugLevel             int
}

func InitMDServiceSetup(conf *Config) {
	if setup != nil {
		panic("MDServiceSetup already initialized")
	}
	setup = &MDServiceSetup{
		storage:                conf.Storage,
		tenantBaseKey:          conf.TenantBaseKey,
		metaDeploymentsBaseKey: conf.MetaDeploymentsBaseKey,
		vcIndexBaseKey:         conf.VCIndexBaseKey,
		debuglevel:             conf.DebugLevel,
	}
}

func Setup() *MDServiceSetup {
	if setup == nil {
		panic("TenantServiceSetup not initialized")
	}
	return setup
}

// MetaDepoyment Service Implementation
type MDServiceImpl struct {
	spec.UnimplementedMetaDeploymentServiceServer
}

// func (s MDServiceImpl) CreateMetaDeployment(ctx context.Context, req *spec.) (resp *spec.CreateMetaDeploymentResponse, finalerr error) {
// log.Debugf("MetaDeploymentServiceImpl: CreateMetaDeployment")

// setup := Setup()

// if setup.storage == nil {
// 	return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "storage not setup", nil)
// }

// if req.MetaDeployment == nil {
// 	return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.InvalidArgument, "meta deployment is nil - no meta deployment provided", nil)
// }

// resp = &spec.CreateMetaDeploymentResponse{
// 	Uuid:   uuid.New().String(),
// 	Status: "ok",
// }

// // create a new meta deployment
// // retrieve the meta deployment

// // obj, err := setup.storage.GetObject(setup.tenantBaseKey + "/" + req.MetaDeployment.Uuid)
// // if err != nil {
// // 	log.Errorf("MetaDeploymentServiceImpl: error getting meta deployment (%s): %v", req.MetaDeployment.Uuid, err)
// // 	return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "error getting meta deployment", err)
// // }
// log.Debugf("MetaDeploymentServiceImpl: create meta deployment [%s]", req.MetaDeployment.Uuid)

// if req.MetaDeployment.Name != "" {
// 	// unimplemented - look up meta deployment by ID
// 	return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Unimplemented, "meta deployment by name unimplemented", nil)
// }
// 	return nil, nil
// }

func (s MDServiceImpl) DeleteMetaDeployment(ctx context.Context, req *spec.PatchMDRequest) (resp *spec.PatchMDResponse, err error) {
	log.Debugf("MetaDeploymentServiceImpl: DeleteMetaDeployment")

	setup := Setup()

	if setup.storage == nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "storage not setup", nil)
	}

	// init validator
	validator, err := protovalidate.New()
	if err != nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "failed to initialize validator", nil)
	}

	if err = validator.Validate(req); err != nil {
		var valErr *protovalidate.ValidationError
		if ok := errors.As(err, &valErr); !ok {
			return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.InvalidArgument, "validation failed", nil)
		}

		return nil, apiobjects.MakeMyriGrpcValidationError(codes.InvalidArgument, "validation failed", valErr)
	}

	var tenant *apiobjects.Tenant
	if req.TenantId != "" {
		// get tenant by ID
		tenant, err = apiobjects.LookupTenantByUUID(req.TenantId)
		if err != nil {
			log.Errorf("error looking up tenant by ID: %v", err)
			return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound, "error looking up tenant", err)
		}
	}
	if tenant == nil && req.TenantName != "" {
		// get tenant by name
		tenant, err = apiobjects.LookupTenantByName(req.TenantName)
		if err != nil {
			log.Errorf("error looking up tenant by Name: %v", err)
			return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound, "error looking up tenant", err)
		}
	}

	if tenant == nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound, "tenant not found", nil)
	}
	var mdid string
	//	var updatedmd *apiobjects.MetaDeployment
	//	_, mdid, err = apiobjects.UpdateMetaDeployment(tenant, req.MetaDeployment)
	_, mdid, err = apiobjects.MarkMDForDeletion(tenant, req.MetaDeployment)
	if err != nil {
		log.Errorf("error updating meta deployment: %v", err)
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "error updating meta deployment", err)
	}

	// request a check of the deployment
	log.Debugf("Requesting controller check deployment for %s", mdid)
	opts := &ctldeploy.ReconcileOpts{
		Force: req.Force,
	}
	// ctldeploy.Ctl().RequestMDCheck(mdid, opts)

	Q := apireqqueue.GetAPIQueue()
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		log.Errorf("Not able to get metadata from context. can't create deferred request - b/c can't identify unique caller")
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "can't identify unique caller", nil)
	}
	authHeaders := md.Get("authorization")

	// get a deferred response object so the request can be tracked after
	// our initial response is sent
	defresp, err := Q.NewApiRequest(nil, authHeaders[0])
	if err != nil {
		return nil, fmt.Errorf("error creating newApiRequest %v", err)
	}

	ctldeploy.Ctl().RequestMDCheck(mdid, apiobjects.MD_DEFERRED_RESPONSE_PATCH_MD, defresp.GetUuid(), opts)

	resp = &spec.PatchMDResponse{
		Status: "pending",
		Uuid:   mdid,
		ReqId:  defresp.GetUuid(),
	}

	return resp, nil
}

func (s MDServiceImpl) ListMetaDeployments(ctx context.Context, req *spec.ListMDRequest) (resp *spec.ListMDResponse, err error) {
	log.Debugf("MetaDeploymentServiceImpl: ListMetaDeployments")

	setup := Setup()

	if setup.storage == nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "storage not setup", nil)
	}

	resp = &spec.ListMDResponse{
		Status: "ok",
	}

	resp.MetaDeployments, err = apiobjects.ListMetaDeployments(req.Filter)

	if err != nil {
		log.Errorf("error getting meta deployment: %v", err)
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "error getting meta deployment", err)
	}

	if req.Wide != nil && *req.Wide {
		if resp.K8SObjects == nil {
			resp.K8SObjects = make(map[string]*apiobjects.TrackedK8SObj)
		}
		// now we need to lookup the TrackedK8sObjs for each K8SDeployment
		for _, md := range resp.MetaDeployments {
			for _, k8sdep := range md.Deployments {
				if k8sdep.Tracking != nil {
					for gid := range k8sdep.Tracking {
						_, ok := resp.K8SObjects[gid]
						if !ok {
							obj, err := apiobjects.GetTrackedK8sObjById(gid)
							if err != nil {
								log.Errorf("error looking up tracked object: %v", err)
								resp.NonFatalErrors = append(resp.NonFatalErrors, fmt.Sprintf("error looking up tracked object: %v", err))
							} else {
								resp.K8SObjects[gid] = obj
							}
						}
					}
				}
			}
		}
	}

	if resp.Tenants == nil {
		resp.Tenants = make(map[string]*apiobjects.Tenant)
	}
	for _, md := range resp.MetaDeployments {
		if _, present := resp.Tenants[md.TenantUuid]; present {
			continue
		}
		tenantObj, err := apiobjects.LookupTenantByUUID(md.TenantUuid)
		if err != nil || tenantObj == nil {
			log.Errorf("error looking up tenant %s for meta-deployment %s: %v", md.TenantUuid, md.Uuid, err)
			return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "error looking up tenant", err)
		}
		resp.Tenants[md.TenantUuid] = tenantObj
	}
	return resp, nil
}

func (s MDServiceImpl) PatchMetaDeployment(ctx context.Context, req *spec.PatchMDRequest) (resp *spec.PatchMDResponse, err error) {
	log.Debugf("MetaDeploymentServiceImpl: PatchMetaDeployment")

	setup := Setup()

	if setup.storage == nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "storage not setup", nil)
	}

	// init validator
	validator, err := protovalidate.New()
	if err != nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "failed to initialize validator", nil)
	}

	if err = validator.Validate(req); err != nil {
		var valErr *protovalidate.ValidationError
		if ok := errors.As(err, &valErr); !ok {
			return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.InvalidArgument, "validation failed", nil)
		}

		return nil, apiobjects.MakeMyriGrpcValidationError(codes.InvalidArgument, "validation failed", valErr)
	}

	var tenant *apiobjects.Tenant
	if req.TenantId != "" {
		// get tenant by ID
		tenant, err = apiobjects.LookupTenantByUUID(req.TenantId)
		if err != nil {
			log.Errorf("error looking up tenant by ID: %v", err)
			return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound, "error looking up tenant", err)
		}
	}
	if tenant == nil && req.TenantName != "" {
		// get tenant by name
		tenant, err = apiobjects.LookupTenantByName(req.TenantName)
		if err != nil {
			log.Errorf("error looking up tenant by Name: %v", err)
			return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound, "error looking up tenant", err)
		}
	}

	err = ctltools.ValidateMD(req.MetaDeployment)
	if err != nil {
		log.Errorf("error validating meta deployment: %v", err)
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.InvalidArgument, "error validating meta deployment", err)
	}

	// log.Debugf("Clusters.ByClusterName: %s", req.MetaDeployment.Clusters.ByClusterName)
	// log.Debugf("VirtualClusters.ByClusterName: %s", req.MetaDeployment.VirtualClusters.ByVCName)

	if tenant == nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound, "tenant not found", nil)
	}
	log.Debugf("validating deployment: %s", req.MetaDeployment.Name)
	// Validating that all referenced VirtualClusters exist in the tenant (Bug #116 fix)
	if req.MetaDeployment.Deployments != nil {
		for deployName, k8sDep := range req.MetaDeployment.Deployments {
			if len(k8sDep.VirtualClusters) > 0 {
				for _, vcId := range k8sDep.VirtualClusters {
					// Find the VC in the tenant by matching VC name and cluster name/UUID
					found := false
					var matchedVCKey string
					for vcKey, tenantVC := range tenant.VirtualClusters {
						if tenantVC.Name != vcId.Name {
							continue
						}
						clusterMatches := false
						if vcId.ClusterUuid != "" && tenantVC.ClusterUuid == vcId.ClusterUuid {
							clusterMatches = true
						} else if vcId.ClusterName != "" && tenantVC.ClusterName == vcId.ClusterName {
							clusterMatches = true
						}
						if clusterMatches {
							found = true
							matchedVCKey = vcKey
							break
						}
					}
					if !found {
						clusterRef := vcId.ClusterName
						if clusterRef == "" {
							clusterRef = vcId.ClusterUuid
						}
						return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound,
							fmt.Sprintf("virtual cluster '%s' on cluster '%s' not found in tenant '%s' for deployment '%s'",
								vcId.Name, clusterRef, tenant.Name, deployName), nil)
					}

					log.Debugf("Found VC '%s' in tenant '%s' (key: %s)", vcId.Name, tenant.Name, matchedVCKey)
				}
			}
		}
	}

	var mdid string
	//	var updatedmd *apiobjects.MetaDeployment
	req.MetaDeployment.TenantUuid = tenant.Uuid
	_, mdid, err = apiobjects.UpdateMetaDeployment(tenant, req.MetaDeployment)

	if err != nil {
		log.Errorf("error updating meta deployment: %v", err)
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "error updating meta deployment", err)
	}

	// request a check of the deployment
	log.Debugf("Requesting controller check deployment for %s", mdid)
	opts := &ctldeploy.ReconcileOpts{
		Force: req.Force,
	}
	Q := apireqqueue.GetAPIQueue()
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		log.Errorf("Not able to get metadata from context. can't create deferred request - b/c can't identify unique caller")
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "can't identify unique caller", nil)
	}
	authHeaders := md.Get("authorization")

	// get a deferred response object so the request can be tracked after
	// our initial response is sent
	defresp, err := Q.NewApiRequest(nil, authHeaders[0])
	if err != nil {
		return nil, fmt.Errorf("error creating newApiRequest %v", err)
	}

	if req.DebugLevel != nil {
		defresp.SetDebugLevel(int(*req.DebugLevel))
	}

	ctldeploy.Ctl().RequestMDCheck(mdid, apiobjects.MD_DEFERRED_RESPONSE_PATCH_MD, defresp.GetUuid(), opts)

	resp = &spec.PatchMDResponse{
		Status: "pending",
		Uuid:   mdid,
		ReqId:  defresp.GetUuid(),
	}

	return resp, nil
}

// update the meta deployment
// retrieve the meta deployment

// obj, err := setup.storage.GetObject(setup.metaDeploymentBaseKey + "/" + req.MetaDeployment.Uuid)
// if err != nil {

func (s MDServiceImpl) GetPods(ctx context.Context, req *spec.GetPodsRequest) (resp *spec.GetPodsResponse, err error) {
	log.Debugf("MetaDeploymentServiceImpl: GetPods")

	setup := Setup()

	if setup.storage == nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "storage not setup", nil)
	}

	// Create a deferred response to handle this asynchronously
	Q := apireqqueue.GetAPIQueue()
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		log.Errorf("Not able to get metadata from context. can't create deferred request - b/c can't identify unique caller")
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "can't identify unique caller", nil)
	}
	authHeaders := md.Get("authorization")

	// Get a deferred response object so the request can be tracked after
	// our initial response is sent
	defresp, err := Q.NewApiRequest(nil, authHeaders[0])
	if err != nil {
		log.Errorf("error creating api request: %v", err)
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "error creating api request", err)
	}

	// Request pod collection from the deployment controller
	ctldeploy.Ctl().RequestGetPods(req, defresp.GetUuid())

	// Return an immediate response with the request ID
	resp = &spec.GetPodsResponse{
		ReqId: defresp.GetUuid(),
		// Pods will be populated when the deferred response is completed
	}

	return resp, nil
}
