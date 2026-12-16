// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package tenant

import (
	"context"
	"errors"
	"fmt"

	"buf.build/go/protovalidate"
	"github.com/google/uuid"
	loglib "github.com/myriplane/log"
	vcapi "github.com/myriplane/pkg/api/v1/vc"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	spec "github.com/myriplane/pkg/apispec/v1/tenant"
	wkflwctl "github.com/myriplane/pkg/controller/workflow"
	apireqqueue "github.com/myriplane/pkg/queue/apireq"
	"github.com/myriplane/pkg/server/authware"
	"github.com/myriplane/pkg/server/authware/permissions"
	permcache "github.com/myriplane/pkg/server/authware/permissions/cache"
	"github.com/myriplane/pkg/store/common"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
)

var log *loglib.TaggedLogger

func init() {
	log = loglib.GetTaggedLogger("TENAPI", "Tenant API and workflow subsystem")
}

const (
// TENANT_BY_NAME_INDEX = "byname"
// // master index for tenants:
// TENANT_BY_UUID_INDEX = "byuuid"
)

type TenantServiceSetup struct {
	storage common.Storage
	// key used to store all tenant indexes
	tenantBaseKey string
	debuglevel    int
}

var setup *TenantServiceSetup

func InitTenantServiceSetup(basekey string, storage common.Storage, debuglevel int) {
	if setup != nil {
		panic("TenantServiceSetup already initialized")
	}
	setup = &TenantServiceSetup{
		storage:       storage,
		tenantBaseKey: basekey,
		debuglevel:    debuglevel,
	}

	//	WORKFLOW_NAME_PATCH
	err := wkflwctl.Ctl().RegisterWorkflow(WORKFLOW_PATCH_TENANT, Stepper, Finalizer)
	if err != nil {
		log.Errorf("CRITICAL: could not register workflow: %s --> %v", WORKFLOW_PATCH_TENANT, err)
	}
	err = wkflwctl.Ctl().RegisterWorkflow(WORKFLOW_DELETE_TENANT, DeleteStepper, DeleteFinalizer)
	if err != nil {
		log.Errorf("CRITICAL: could not register workflow: %s --> %v", WORKFLOW_DELETE_TENANT, err)
	}
}

func Setup() *TenantServiceSetup {
	if setup == nil {
		panic("TenantServiceSetup not initialized")
	}
	return setup
}

type TenantServiceImpl struct {
	spec.UnimplementedTenantServiceServer
}

// func VCToKubeConfig(vc *apiobjects.VC) (*clientcmdapi.Config, error) {
// 	var kconfig clientcmdapi.Config
// 	kconfig.Clusters = make(map[string]*clientcmdapi.Cluster)
// 	kconfig.Clusters[vc.Name] = &clientcmdapi.Cluster{
// 		Server:                   string(vc.Kubeconfig)
// 		CertificateAuthorityData: vc.CaData,
// 		InsecureSkipTLSVerify:    vc.InsecureSkipTlsVerify,
// 	}
// 	return &kconfig, nil
// }

func (s TenantServiceImpl) PatchTenant(ctx context.Context, req *spec.PatchTenantRequest) (resp *spec.PatchTenantResponse, err error) {
	log.Debugf("TenantServiceImpl: PatchTenant")

	setup := Setup()

	if setup.storage == nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "storage not setup", nil)
	}

	resp = &spec.PatchTenantResponse{
		Status: "unchanged",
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

	if req.Tenant == nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.InvalidArgument, "tenant field is required", nil)
	}

	if err = normalizePatchTenantRequest(req); err != nil {
		return nil, err
	}

	// Validate virtual clusters BEFORE persisting the tenant to ensure atomicity:
	// if any referenced cluster doesn't exist, we fail without side effects.
	var debuglevel int
	if req.VirtualClusters != nil {
		for _, vcPatch := range req.VirtualClusters {
			var cluster *apiobjects.Cluster
			if !apiobjects.IsValidVcName(vcPatch.Name) {
				return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.InvalidArgument, "invalid vc name: "+vcPatch.Name, nil)
			}
			if vcPatch.ClusterId != "" {
				cluster, err = apiobjects.LookupClusterByUUID(vcPatch.ClusterId)
				if err != nil {
					log.Errorf("error looking up cluster by uuid: %v", err)
					return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound, "error looking up cluster by uuid", err)
				}
				if cluster == nil {
					log.Errorf("error looking up cluster by uuid: cluster not found")
					return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound, "error looking up cluster by uuid", nil)
				}
			}
			var cluster2 *apiobjects.Cluster
			if vcPatch.ClusterName != "" {
				cluster2, err = apiobjects.LookupClusterByName(vcPatch.ClusterName)
				if err != nil {
					log.Errorf("error looking up cluster by name: %v", err)
					return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound, "error looking up cluster by name", err)
				}
				if cluster2 == nil {
					log.Errorf("error looking up cluster by name: cluster not found")
					return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound, "error looking up cluster by name", nil)
				}
				if cluster == nil {
					cluster = cluster2
				} else {
					if cluster.Uuid != cluster2.Uuid {
						log.Errorf("error looking up cluster by name: cluster uuid mismatch")
						return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound, "error looking up cluster by name", nil)
					}
				}
				if vcPatch.DebugLevel != nil {
					if int(*vcPatch.DebugLevel) > debuglevel {
						debuglevel = int(*vcPatch.DebugLevel)
					}
				}
			}
			if cluster == nil {
				log.Errorf("error looking up cluster: cluster not found")
				return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound, "error looking up cluster", nil)
			}
			preflight := &TenantPatchWorkflow{OrigReq: req}
			if err := preflight.validateAddonClusterLabelsForVC(vcPatch, cluster); err != nil {
				log.Errorf("addon cluster label pre-flight check failed: %v", err)
				return nil, err
			}
		}
	}

	// make sure the tenant exists - or create it otherwise

	var finalerr error
	var newuuid string
	mutator := func(objs map[string]*common.Unwrappable) (err error) {
		for k, v := range objs {
			err = v.Unwrap()
			if err != nil {
				log.Errorf("malformed data in etcd? Error unwrapping object (%s): %v", k, err)
				continue
				//				return fmt.Errorf("error unwrapping object (%s): %v", k, err), false
			}
			tenant, ok := v.Obj().(*apiobjects.Tenant)
			if !ok {
				log.Errorf("malformed data in etcd? Error casting user: %v", err)
				continue
			}
			//			log.Debugf("tenant name: %s", tenant.Name)
			if tenant.Name == req.Tenant.Name {
				log.Debugf("Tenant exists. ok. Found by name: %s", tenant.Name)
				// Update response with existing tenant info
				resp.TenantUuid = tenant.Uuid
				resp.TenantName = tenant.Name
				resp.Status = "unchanged"
				// finalerr = apiobjects.MakeMyriGrpcErrorNoFail(codes.AlreadyExists, "tenant with same name already exists", nil)
				return nil
			}
		}
		newuuid = uuid.New().String()
		tenant := req.Tenant
		tenant.Apiver = apiobjects.APIOBJECTS_VER
		tenant.Uuid = newuuid
		log.Infof("Creating tenant: %s (%s)", tenant.Name, tenant.Uuid)
		resp.TenantUuid = newuuid
		resp.Status = "created"
		resp.TenantName = tenant.Name
		obj := apiobjects.SerWrapTenant(tenant)
		obj.SetCollectionKey(newuuid)
		obj.Indexes(common.UpdateIndex(apiobjects.TENANT_BY_NAME_INDEX, tenant.Name))
		objs[newuuid] = common.NewUnwrappableFromObj(obj)
		return nil
	}

	// mutate collection
	err = setup.storage.MutateCollection(setup.tenantBaseKey+"/", mutator, common.OptionDebuglevel(2))
	if err != nil {
		finalerr = fmt.Errorf("error mutating objects (tenants): %v", err)
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "error mutating objects (tenants)", finalerr)
	}

	// resp = &spec.CreateTenantResponse{
	// 	Uuid:   newuuid,
	// 	Status: "ok",
	// }

	if req.VirtualClusters != nil {
		// verify that the cluster referenced exist - SANITY CHECK
		// for _, vcPatch := range req.VirtualClusters {
		// 	if !apiobjects.IsValidVcName(vcPatch.Name) {
		// 		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.InvalidArgument, "invalid vc name: "+vcPatch.Name, nil)
		// 	}
		// 	var cluster *apiobjects.Cluster
		// 	if vcPatch.ClusterId != "" {
		// 		cluster, err = apiobjects.LookupClusterByUUID(vcPatch.ClusterId)
		// 		if err != nil {
		// 			log.Errorf("error looking up cluster by uuid: %v", err)
		// 			return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "error looking up cluster by uuid", err)
		// 		}
		// 		if cluster == nil {
		// 			log.Errorf("error looking up cluster by uuid: cluster not found")
		// 			return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound, "error looking up cluster by uuid", nil)
		// 		}
		// 	}
		// 	var cluster2 *apiobjects.Cluster
		// 	if vcPatch.ClusterName != "" {
		// 		if !apiobjects.IsValidClusterName(vcPatch.ClusterName) {
		// 			return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.InvalidArgument, "invalid cluster name: "+vcPatch.ClusterName, nil)
		// 		}
		// 		cluster2, err = apiobjects.LookupClusterByName(vcPatch.ClusterName)
		// 		if err != nil {
		// 			log.Errorf("error looking up cluster by name: %v", err)
		// 			return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "error looking up cluster by name", err)
		// 		}
		// 		if cluster2 == nil {
		// 			log.Errorf("error looking up cluster by name: cluster not found")
		// 			return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound, "error looking up cluster by name", nil)
		// 		}
		// 		if cluster == nil {
		// 			cluster = cluster2
		// 		} else {
		// 			if cluster.Uuid != cluster2.Uuid {
		// 				log.Errorf("error looking up cluster by name: cluster uuid mismatch")
		// 				return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound, "error looking up cluster by name", nil)
		// 			}
		// 		}
		// 	}
		// 	if cluster == nil {
		// 		log.Errorf("error looking up cluster: cluster not found")
		// 		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound, "error looking up cluster", nil)
		// 	}
		// }

		//	log.Debugf("TenantServiceImpl: update tenant [%s]", req.Tenant.Uuid)
		log.Debugf("TenantServiceImpl: update tenant [%s] - req: %+v", req.Tenant.Uuid, req)

		// TODO - we update tenants here, but we aren't wiping out their old settings
		// ok - now we create a deferred API request, and send the job to the workflow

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

		id, err := Q.NewApiRequest(nil, authHeaders[0])
		if err != nil {
			log.Errorf("Error creating deferred request: %v", err)
			return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "error creating deferred request", err)
		}
		id.SetDebugLevel(debuglevel)
		wflow := TenantPatchWorkflow{
			ApiReqUuid:     id.GetUuid(),
			OrigReq:        req,
			TenantVCModMap: make(map[string]*apiobjects.VCId),
		}
		resp.Status = apiobjects.AppendStringFlag(resp.Status, "running")
		resp.ReqId = wflow.ApiReqUuid
		_, err = wkflwctl.Ctl().SubmitForRun(WORKFLOW_PATCH_TENANT, LAST_STEP, id, wflow.ToWfData)
		if err != nil {
			log.Errorf("Error submitting patch tenant workflow: %v", err)
		}
	}
	return resp, nil
}

func (s TenantServiceImpl) ExportTenantKubeconfigs(ctx context.Context, req *spec.ExportTenantKubeconfigsRequest) (resp *spec.ExportTenantKubeconfigsResponse, err error) {
	log.Debugf("TenantServiceImpl: ExportTenantKubeconfigs")

	setup := Setup()

	if setup.storage == nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "storage not setup", nil)
	}
	// check for sanity
	// if req.TenantName == nil || len(req.TenantName) < 0 {
	// 	return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.InvalidArgument, "tenant list is nil", nil)
	// }

	resp = &spec.ExportTenantKubeconfigsResponse{}
	resp.Kubeconfigs = make(map[string]*spec.TenantKubeconfig)
	var err2 error
	if req.TenantUuid != nil {
		for _, v := range req.TenantUuid {
			log.Debugf("Looking up tenant by uuid: %s", v)
			obj, err := setup.storage.GetObject(setup.tenantBaseKey + "/" + v)
			if err == nil {
				ten, ok := obj.(*apiobjects.Tenant)
				if ok {
					log.Debugf("Found tenant: %s", v)
					if ten.VirtualClusters != nil {
						for _, id := range ten.VirtualClusters {
							log.Debugf("Looking up VC: %s", apiobjects.VcGlobalName(id.ClusterUuid, id.Name))
							// get each virtual cluster
							if _, ok := resp.Kubeconfigs[apiobjects.VcGlobalName(id.ClusterUuid, id.Name)]; !ok {
								// don't lookup a VC we have already looked up
								vc, err := vcapi.GetVCByUUID(apiobjects.VcGlobalName(id.ClusterUuid, id.Name))
								if err != nil {
									log.Errorf("failed to find VC in list: %v", err)
								} else {
									log.Debugf("found VC: %s", vc.Uuid)
									// now get the kubeconfig
									log.Debugf("got kubeconfig for VC: %s", vc.Uuid)
									resp.Kubeconfigs[apiobjects.VcGlobalName(id.ClusterUuid, id.Name)] = &spec.TenantKubeconfig{
										Kubeconfig:  string(vc.Kubeconfig),
										Uuid:        vc.Uuid,
										Name:        vc.Name,
										TenantName:  ten.Name,
										ClusterUuid: id.ClusterUuid,
									}
								}
							}
						}
					}
				}
			} else {
				log.Errorf("Failed to retrieve tenant %s: %v", v, err)
				err2 = apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound, "tenant not found", nil)
			}
		}
	}
	if req.TenantName != nil {
		for _, v := range req.TenantName {
			log.Debugf("Looking up tenant by name: %s", v)
			obj, err := setup.storage.GetObjectByCollectionIndex(setup.tenantBaseKey, apiobjects.TENANT_BY_NAME_INDEX, v)
			if err == nil {
				ten, ok := obj.(*apiobjects.Tenant)
				if ok {
					log.Debugf("Found tenant: %s", v)
					if ten.VirtualClusters != nil {
						for _, id := range ten.VirtualClusters {
							log.Debugf("Looking up VC: %s", apiobjects.VcGlobalName(id.ClusterUuid, id.Name))
							// get each virtual cluster
							if _, ok := resp.Kubeconfigs[apiobjects.VcGlobalName(id.ClusterUuid, id.Name)]; !ok {
								// don't lookup a VC we have already looked up
								vc, err := vcapi.GetVCByUUID(apiobjects.VcGlobalName(id.ClusterUuid, id.Name))
								if err != nil {
									log.Errorf("failed to find VC in list: %v", err)
								} else {
									log.Debugf("found VC: %s", vc.Uuid)
									// now get the kubeconfig
									log.Debugf("got kubeconfig for VC: %s - %s - %s - %s", id, apiobjects.VcGlobalName(id.ClusterUuid, id.Name), vc.Name, ten.Name)
									resp.Kubeconfigs[apiobjects.VcGlobalName(id.ClusterUuid, id.Name)] = &spec.TenantKubeconfig{
										Kubeconfig:  string(vc.Kubeconfig),
										Uuid:        vc.Uuid,
										Name:        vc.Name,
										TenantName:  ten.Name,
										ClusterUuid: id.ClusterUuid,
									}
								}
							}
						}
					}
				}

			} else {
				log.Errorf("Failed to retrieve tenant %s: %v", v, err)
				err2 = apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound, "tenant not found", nil)
			}
		}
	}
	if err2 != nil {
		err = err2
	}
	if err == nil {
		resp.Status = "ok"
	} else {
		resp.Status = "error"
	}
	return
}

func (s TenantServiceImpl) CreateTenant(ctx context.Context, req *spec.CreateTenantRequest) (resp *spec.CreateTenantResponse, finalerr error) {
	log.Debugf("TenantServiceImpl: CreateTenant")

	setup := Setup()

	if setup.storage == nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "storage not setup", nil)
	}
	// check for sanity
	// if req.Tenant == nil {
	// 	return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.InvalidArgument, "tenant is nil", nil)
	// }

	// if req.Tenant.Name == "" {
	// 	return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.InvalidArgument, "tenant name is empty", nil)
	// }

	// if !apiobjects.IsValidTenantName(req.Tenant.Name) {
	// 	return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.InvalidArgument, "tenant name is invalid", nil)
	// }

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

	var newuuid string
	mutator := func(objs map[string]*common.Unwrappable) (err error) {
		for k, v := range objs {
			err = v.Unwrap()
			if err != nil {
				log.Errorf("malformed data in etcd? Error unwrapping object (%s): %v", k, err)
				continue
				//				return fmt.Errorf("error unwrapping object (%s): %v", k, err)
			}
			tenant, ok := v.Obj().(*apiobjects.Tenant)
			if !ok {
				log.Errorf("malformed data in etcd? Error casting user: %v", err)
				continue
			}
			log.Debugf("tenant name: %s", tenant.Name)
			if tenant.Name == req.Tenant.Name {
				finalerr = apiobjects.MakeMyriGrpcErrorNoFail(codes.AlreadyExists, "tenant with same name already exists", nil)
				return finalerr
			}
			// check to see if the tenant is already imported
			// by looking at the Addresses and see if the urls match
		}
		newuuid = uuid.New().String()
		tenant := req.Tenant
		tenant.Apiver = apiobjects.APIOBJECTS_VER
		tenant.Uuid = newuuid
		obj := apiobjects.SerWrapTenant(tenant)
		obj.Indexes(common.UpdateIndex(apiobjects.TENANT_BY_NAME_INDEX, tenant.Name))
		obj.SetCollectionKey(newuuid)
		objs[newuuid] = common.NewUnwrappableFromObj(obj)
		return
	}

	// mutate collection
	err = setup.storage.MutateCollection(setup.tenantBaseKey+"/", mutator, common.OptionDebuglevel(2))
	if err != nil {
		if finalerr == nil {
			finalerr = fmt.Errorf("error mutating objects (tenants): %v", err)
		}
		return
	}

	resp = &spec.CreateTenantResponse{
		Uuid:   newuuid,
		Status: "ok",
	}

	// Create tenant logic here
	return
}

func (s TenantServiceImpl) DeleteTenant(ctx context.Context, req *spec.PatchTenantRequest) (resp *spec.PatchTenantResponse, err error) {
	log.Infof("TenantServiceImpl: DeleteTenant")

	setup := Setup()

	if setup.storage == nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "storage not setup", nil)
	}

	if req.Tenant == nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.InvalidArgument, "tenant is nil", nil)
	}

	var tenant *apiobjects.Tenant
	if req.Tenant.Name != "" {
		tenant, err = apiobjects.LookupTenantByName(req.Tenant.Name)
		if err != nil {
			log.Errorf("error looking up tenant (by name): %v", err)
			return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound, "error looking up tenant", err)
		}
		if tenant == nil {
			log.Errorf("tenant not found (by name): %s", req.Tenant.Name)
			return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound, "tenant not found", nil)
		}
	} else if req.Tenant.Uuid != "" {
		tenant, err = apiobjects.LookupTenantByUUID(req.Tenant.Uuid)
		if err != nil {
			log.Errorf("error looking up tenant (by uuid): %v", err)
			return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound, "error looking up tenant", err)
		}
		if tenant == nil {
			log.Errorf("tenant not found (by uuid): %s", req.Tenant.Uuid)
			return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound, "tenant not found", nil)
		}
	} else {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.InvalidArgument, "tenant name and uuid are empty", nil)
	}

	log.Debugf("DeleteTenant: Found tenant: %s", tenant.Name)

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

	id, err := Q.NewApiRequest(nil, authHeaders[0])
	if err != nil {
		log.Errorf("Error creating deferred request: %v", err)
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "error creating deferred request", err)
	}

	resp = &spec.PatchTenantResponse{}
	// TODO - need to add a debug level to the request
	wflow := TenantDeleteWorkflow{
		ApiReqUuid:      id.GetUuid(),
		OrigReq:         req,
		TenantUUID:      tenant.Uuid,
		TenantName:      tenant.Name,
		VirtualClusters: tenant.VirtualClusters,
	}
	resp.Status = apiobjects.AppendStringFlag(resp.Status, "running")
	resp.ReqId = wflow.ApiReqUuid
	resp.TenantUuid = tenant.Uuid
	resp.TenantName = tenant.Name
	log.Debugf("DeleteTenant: Submitting workflow for deletion: %s (tenant: %s / %s)", wflow.ApiReqUuid, wflow.TenantUUID, wflow.TenantName)
	_, err = wkflwctl.Ctl().SubmitForRun(WORKFLOW_DELETE_TENANT, DELETE_LAST_STEP, id, wflow.ToWfData)
	if err != nil {
		log.Errorf("Error submitting delete tenant workflow: %v", err)
	}

	// err = setup.storage.MutateCollection(setup.tenantBaseKey+"/", mutator, common.OptionDebuglevel(2))
	// if err != nil {
	// 	if finalerr != nil {
	// 		return
	// 	}
	// 	return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "error mutating objects (tenants)", err)
	// }

	// resp = &spec.PatchTenantResponse{
	// 	Status:     "ok",
	// 	TenantUuid: founduuid,
	// 	TenantName: foundname,
	// }
	return
}

func (s TenantServiceImpl) GetTenantStats(ctx context.Context, req *spec.GetTenantRequest) (*spec.GetTenantResponse, error) {
	log.Infof("Unimplemented: GetTenantStats")
	// Get tenant stats logic here
	return nil, nil
}

func (s TenantServiceImpl) GetTenant(ctx context.Context, req *spec.GetTenantRequest) (*spec.GetTenantResponse, error) {
	log.Infof("Unimplemented: GetTenant")
	// Get tenant logic here
	return nil, nil
}

func (s TenantServiceImpl) UpdateTenant(ctx context.Context, req *spec.UpdateTenantRequest) (*spec.UpdateTenantResponse, error) {
	log.Infof("Unimplemented: UpdateTenant")
	// Update tenant logic here
	return nil, nil
}

func (s TenantServiceImpl) ListTenants(ctx context.Context, req *spec.ListTenantsRequest) (resp *spec.ListTenantsResponse, finalerr error) {
	log.Debugf("TenantServiceImpl: ListTenants")

	setup := Setup()

	if setup.storage == nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "storage not setup", nil)
	}

	var err error
	resp = &spec.ListTenantsResponse{
		Status: "ok",
	}
	// all we support right now is listing all tenants
	all, err := setup.storage.GetObjects(setup.tenantBaseKey+"/", common.OptionDebuglevel(2))
	if err != nil {
		log.Errorf("error getting all tenants: %v", err)
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "error getting all tenants", err)
	}
	resp.Tenants = make([]*apiobjects.Tenant, len(all))
	var n int
	for k, v := range all {
		// if strings.HasPrefix(k, "coll2/user") {
		// 	t.Errorf("Found key that should have been removed: %s", k)
		// }
		tenant, ok := v.(*apiobjects.Tenant)
		if !ok {
			log.Errorf("Error casting tenant: [%s] %v", k, err)
		}
		log.Debugf("Found tenant: %s %s", k, tenant.Uuid)
		resp.Tenants[n] = tenant
		n++
	}

	resp.Tenants, err = filterListTenantsByClaimsValue(ctx.Value(authware.ClaimsKey), resp.Tenants[:n])
	if err != nil {
		return nil, err
	}

	return
}

// filterListTenantsByClaimsValue returns tenants visible to the caller based on JWT claims
// and superadmin tenant list permission. claimsValue must be *authware.Claims.
func filterListTenantsByClaimsValue(claimsValue interface{}, tenants []*apiobjects.Tenant) ([]*apiobjects.Tenant, error) {
	if claimsValue == nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Unauthenticated, "No auth info", nil)
	}
	claims, ok := claimsValue.(*authware.Claims)
	if !ok || claims == nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Unauthenticated, "No auth info", nil)
	}
	unrestricted := false
	allowed := make(map[string]struct{})
	for _, t := range claims.Tenants {
		switch t {
		case "":
			continue
		case "*":
			unrestricted = true
		default:
			allowed[t] = struct{}{}
		}
	}
	if !unrestricted && permcache.IsInitialized() && claims.PermissionsChecksum != 0 {
		store := permcache.GetStore()
		permSet, perr := store.Get(claims.Subject, claims.PermissionsChecksum)
		if perr != nil {
			log.Warnf("ListTenants: loading permission set: %v", perr)
		} else if permSet != nil && store.CheckAccess(permSet, permissions.SuperadminTenantList) {
			unrestricted = true
		}
	}
	if !unrestricted && claimsGrantsUnrestrictedTenantList(claims) {
		unrestricted = true
	}
	if unrestricted {
		return tenants, nil
	}
	filtered := make([]*apiobjects.Tenant, 0, len(tenants))
	for _, t := range tenants {
		if t == nil {
			continue
		}
		if _, member := allowed[t.Uuid]; member {
			filtered = append(filtered, t)
		}
	}
	return filtered, nil
}

// claimsGrantsUnrestrictedTenantList is true when legacy JWT roles include system admin/root.
// Used when permcache is unavailable or PermissionsChecksum is unset, so filtering stays
// consistent with OPA/legacy authorization.
func claimsGrantsUnrestrictedTenantList(claims *authware.Claims) bool {
	for _, r := range claims.Roles {
		if r == authware.ROLE_ADMIN || r == authware.ROLE_ROOT {
			return true
		}
	}
	return false
}

/*
func (s TenantServiceImpl) ListTenantUsers(ctx context.Context, req *spec.ListTenantUsersRequest) (*spec.ListTenantUsersResponse, error) {
	log.Infof("Unimplemented: ListTenantUsers")
	// List tenant users logic here
	return nil, nil
}

func (s TenantServiceImpl) CreateTenantUser(ctx context.Context, req *spec.CreateTenantUserRequest) (*spec.CreateTenantUserResponse, error) {
	log.Infof("Unimplemented: CreateTenantUser")
	// Create tenant user logic here
	return nil, nil
}

func (s TenantServiceImpl) DeleteTenantUser(ctx context.Context, req *spec.DeleteTenantUserRequest) (*spec.DeleteTenantUserResponse, error) {
	log.Infof("Unimplemented: DeleteTenantUser")
	// Delete tenant user logic here
	return nil, nil
}

func (s TenantServiceImpl) GetTenantUser(ctx context.Context, req *spec.GetTenantUserRequest) (*spec.GetTenantUserResponse, error) {
	log.Infof("Unimplemented: GetTenantUser")
	// Get tenant user logic here
	return nil, nil
}

func (s TenantServiceImpl) UpdateTenantUser(ctx context.Context, req *spec.UpdateTenantUserRequest) (*spec.UpdateTenantUserResponse, error) {
	log.Infof("Unimplemented: UpdateTenantUser")
	// Update tenant user logic here
	return nil, nil
}

func (s TenantServiceImpl) ListTenantUserRoles(ctx context.Context, req *spec.ListTenantUserRolesRequest) (*spec.ListTenantUserRolesResponse, error) {
	log.Infof("Unimplemented: ListTenantUserRoles")
	// List tenant user roles logic here
	return nil, nil
}

func (s TenantServiceImpl) ListTenantUserPermissions(ctx context.Context, req *spec.ListTenantUserPermissionsRequest) (*spec.ListTenantUserPermissionsResponse, error) {
	log.Infof("Unimplemented: ListTenantUserPermissions")
	// List tenant user permissions logic here
	return nil, nil
}

func (s TenantServiceImpl) ListTenantUserGroups(ctx context.Context, req *spec.ListTenantUserGroupsRequest) (*spec.ListTenantUserGroupsResponse, error) {
	log.Infof("Unimplemented: ListTenantUserGroups")
	// List tenant user groups logic here
	return nil, nil
}

func (s TenantServiceImpl) CreateTenantUserRole(ctx context.Context, req *spec.CreateTenantUserRoleRequest) (*spec.CreateTenantUserRoleResponse, error) {
	log.Infof("Unimplemented: CreateTenantUserRole")
	// Create tenant user role logic here
	return nil, nil
}

func (s TenantServiceImpl) DeleteTenantUserRole(ctx context.Context, req *spec.DeleteTenantUserRoleRequest) (*spec.DeleteTenantUserRoleResponse, error) {
	log.Infof("Unimplemented: DeleteTenantUserRole")
	// Delete tenant user role logic here
	return nil, nil
}

func (s TenantServiceImpl) GetTenantUserRole(ctx context.Context, req *spec.GetTenantUserRoleRequest) (*spec.GetTenantUserRoleResponse, error) {
	log.Infof("Unimplemented: GetTenantUserRole")
	// Get tenant user role logic here
	return nil, nil
}

func (s TenantServiceImpl) UpdateTenantUserRole(ctx context.Context, req *spec.UpdateTenantUserRoleRequest) (*spec.UpdateTenantUserRoleResponse, error) {
	log.Infof("Unimplemented: UpdateTenantUserRole")
	// Update tenant user role logic here
	return nil, nil
}
*/
