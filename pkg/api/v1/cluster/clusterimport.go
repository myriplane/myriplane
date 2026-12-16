// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package cluster

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	spec "github.com/myriplane/pkg/apispec/v1/cluster"
	tunables "github.com/myriplane/pkg/apitunables/v1"
	clusterctl "github.com/myriplane/pkg/controller/cluster"
	hookctl "github.com/myriplane/pkg/controller/hooks"
	apireqqueue "github.com/myriplane/pkg/queue/apireq"
	"github.com/myriplane/pkg/store/common"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"k8s.io/apimachinery/pkg/util/validation"
)

func (s ClusterServiceImpl) ListClusters(ctx context.Context, req *spec.ListClustersRequest) (*spec.ListClustersResponse, error) {
	log.Infof("ClusterServiceImpl: ListClusters")
	setup := Setup()

	if setup.storage == nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "storage not setup", nil)
	}
	var err error
	resp := &spec.ListClustersResponse{
		Status: "ok",
	}

	// If tenant filters are provided, filter clusters by tenants
	if req.TenantFilters != nil {
		clustersData := make(map[string]*apiobjects.Cluster)

		for _, filter := range req.TenantFilters {
			log.Infof("TenantFilter: %v", filter)
			// var err error
			var tenant *apiobjects.Tenant
			if filter.ByName != "" {
				log.Infof("TenantFilter: %v", filter.ByName)
				tenant, err = apiobjects.LookupTenantByName(filter.ByName)
			} else if filter.ById != "" {
				log.Infof("TenantFilter: %v", filter.ById)
				tenant, err = apiobjects.LookupTenantByUUID(filter.ById)
			}
			if err == nil && tenant == nil {
				log.Errorf("TenantFilter: tenant not found: %v", filter.ByName)
				continue
			}
			if err != nil {
				log.Errorf("error getting tenant: %v", err)
				return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "error getting tenant", err)
			}
			for _, vc := range tenant.VirtualClusters {
				log.Infof("TenantFilter: looking up for cluster %s", vc.ClusterUuid)
				_, present := clustersData[vc.ClusterUuid]
				if present {
					continue
				}
				cluster, err := apiobjects.LookupClusterByUUID(vc.ClusterUuid)
				if err != nil {
					log.Errorf("error getting cluster: %v", err)
					return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.OK, "error getting cluster", err)
				}
				clustersData[vc.ClusterUuid] = cluster
			}
		}

		// Return filtered clusters
		resp.Clusters = make([]*apiobjects.Cluster, len(clustersData))
		n := 0
		for _, cluster := range clustersData {
			if !req.Wide {
				cluster.NodeWide = nil
			}
			resp.Clusters[n] = cluster
			n++
		}
		return resp, nil
	}

	// list all clusters if tenant filter is not passed or is empty
	all, err := setup.storage.GetObjects(setup.hostsIndexBaseKey+"/", common.OptionDebuglevel(2))
	if err != nil {
		log.Errorf("error getting all clusters: %v", err)
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.OK, "error getting all clusters", err)
	}

	resp.Clusters = make([]*apiobjects.Cluster, len(all))
	var n int
	for k, v := range all {
		cluster, ok := v.(*apiobjects.Cluster)
		if !ok {
			log.Errorf("Error casting cluster: [%s] %v", k, err)
			continue
		}
		if !req.Wide {
			cluster.NodeWide = nil
		}
		resp.Clusters[n] = cluster
		n++
	}
	return resp, nil
}

func (s ClusterServiceImpl) ModifyCluster(ctx context.Context, req *spec.ModifyClusterRequest) (*spec.ModifyClusterResponse, error) {
	log.Infof("ClusterServiceImpl: ModifyCluster (clusterId=%s)", req.ClusterId)
	setup := Setup()

	if setup.storage == nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "storage not setup", nil)
	}
	if req.Cluster == nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.InvalidArgument, "cluster payload is required", nil)
	}

	clusterID := req.ClusterId
	if clusterID == "" {
		clusterName := req.Cluster.GetName()
		if clusterName == "" {
			return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.InvalidArgument,
				"either cluster_id or cluster.name is required", nil)
		}
		resolved, err := apiobjects.LookupClusterByName(clusterName)
		if err != nil {
			return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal,
				"error looking up cluster by name", err)
		}
		if resolved == nil {
			return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound,
				fmt.Sprintf("cluster %q not found", clusterName), nil)
		}
		clusterID = resolved.Uuid
		log.Infof("ModifyCluster: resolved cluster name %q → uuid %s", clusterName, clusterID)
	} else if clusterName := req.Cluster.GetName(); clusterName != "" {
		// Both cluster_id and cluster.name provided — verify they agree.
		resolved, err := apiobjects.LookupClusterByName(clusterName)
		if err != nil {
			return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal,
				"error looking up cluster by name", err)
		}
		if resolved == nil {
			return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound,
				fmt.Sprintf("cluster %q not found", clusterName), nil)
		}
		if resolved.Uuid != clusterID {
			return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.InvalidArgument,
				fmt.Sprintf("cluster_id %q and cluster.name %q refer to different clusters", clusterID, clusterName), nil)
		}
	}


	if req.Cluster.Labels != nil {
		for labelKey, labelValue := range req.Cluster.Labels {
			if errs := validation.IsQualifiedName(labelKey); len(errs) > 0 {
				return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.InvalidArgument,
					fmt.Sprintf("invalid label key %q: %s", labelKey, strings.Join(errs, "; ")), nil)
			}
			if labelValue != "" {
				if errs := validation.IsValidLabelValue(labelValue); len(errs) > 0 {
					return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.InvalidArgument,
						fmt.Sprintf("invalid label value %q for key %q: %s", labelValue, labelKey, strings.Join(errs, "; ")), nil)
				}
			}
		}
	}

	clusterKey := setup.hostsIndexBaseKey + "/" + clusterID
	mutators := []func(*common.StoreOpts){
		common.Mutate(clusterKey, func(key string, obj *common.Unwrappable) (err error, doDelete bool) {
			err = obj.Unwrap()
			if err != nil {
				return fmt.Errorf("error unwrapping cluster (%s): %w", key, err), false
			}
			existingCluster, ok := obj.Obj().(*apiobjects.Cluster)
			if !ok {
				return fmt.Errorf("error casting cluster object (%s)", key), false
			}

			// Merge labels from request into existing cluster
			if req.Cluster.Labels != nil {
				if existingCluster.Labels == nil {
					existingCluster.Labels = make(map[string]string)
				}
				for labelKey, labelValue := range req.Cluster.Labels {
					if labelValue == "" {
						// Empty value means delete the label
						if _, exists := existingCluster.Labels[labelKey]; exists {
							delete(existingCluster.Labels, labelKey)
							log.Infof("removed label '%s' from cluster %s", labelKey, existingCluster.Name)
						} else {
							log.Warnf("label key '%s' not found on cluster %s — nothing removed", labelKey, existingCluster.Name)
						}
					} else {
						existingCluster.Labels[labelKey] = labelValue
						log.Infof("set label '%s=%s' on cluster %s", labelKey, labelValue, existingCluster.Name)
					}
				}
			}

			clusterWrapped := apiobjects.SerWrapCluster(existingCluster)
			err = obj.Rewrap(clusterWrapped)
			if err != nil {
				return fmt.Errorf("error rewrapping cluster (%s): %w", key, err), false
			}
			return nil, false
		}),
	}

	err := setup.storage.MutateObjects(mutators...)
	if err != nil {
		log.Errorf("error modifying cluster %s: %v", clusterID, err)
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "error modifying cluster", err)
	}

	return &spec.ModifyClusterResponse{
		Status:    "ok",
		ClusterId: clusterID,
	}, nil
}

func BackgroundStoreCluster(cluster *apiobjects.Cluster) {
	go func() {
		log.Debugf("ClusterServiceImpl: backgroundUpdateCluster")
		clustera := apiobjects.SerWrapCluster(cluster)
		// update the cluster in the storage system
		err := Setup().storage.PutObject(Setup().hostsIndexBaseKey+"/"+cluster.Uuid, clustera)
		if err != nil {
			log.Errorf("error storing cluster: %v", err)
		} else {
			log.Debugf("cluster %s updated in storage", cluster.Uuid)
		}
	}()
}

func (s ClusterServiceImpl) ClusterImport(ctx context.Context, req *spec.ImportClusterRequest) (resp *spec.ImportClusterResponse, finalerr error) {
	log.Debugf("ClusterServiceImpl: ImportCluster")

	if req != nil {
		log.Debugf("ImportCluster request: %+v", req)
	}
	setup := Setup()

	if setup.storage == nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "storage not setup", nil)
	}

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

	// get a deferred response object
	defresp, err := Q.NewApiRequest(nil, authHeaders[0])

	defresp.SetDebugLevel(int(req.DebugLevel))

	if err != nil {
		log.Errorf("Error creating deferred request: %v", err)
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "error creating deferred request", err)
	}

	cl := clusterctl.ImportRequestToCluster(req)

	// Generate a temporary UUID for the cluster BEFORE hooks run
	// This is needed so registry credentials can be generated
	// In the overwrite case, this will be replaced by the existing cluster's UUID
	tempUuid := uuid.New().String()
	cl.Uuid = tempUuid

	if !req.DontVerifyConnectivity {
		// check connectivity to the cluster
		_, err := clusterctl.VerifyK8sConnectivity(cl)

		if err != nil {
			log.Errorf("failed to verify connectivity to cluster: %v", err)
			return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound, "cluster not found or unreachable",
				fmt.Errorf("unable to establish connection to cluster at %s", req.Urls[0]))
		}

		var builder strings.Builder
		err = clusterctl.CheckClusterStatus(cl, defresp.Transcript())
		if err != nil {
			return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound, "cluster not found or unreachable",
				fmt.Errorf("unable to establish connection to cluster at %s", req.Urls[0]))
		}
		log.Debugf("Cluster status: %s", builder.String())
		//k8stools.GetFactoryCache().ReleaseKubernetesClient(cl)

		// Execute pre_import_cluster hooks
		hooks_pre_import, err := hookctl.Ctl().GetHooks(apiobjects.HookFunctionPreImport)
		if err == nil && len(hooks_pre_import) > 0 {
			defresp.Transcript().Printf("Executing pre_import_cluster hooks...")
			log.Infof("Executing %d pre_import_cluster hooks", len(hooks_pre_import))

			// Generate registry credentials for the cluster using the registry server
			// This ensures credentials match what the registry expects
			regCreds := tunables.GetMyriAgentDockerConfigJSON()

			// If no credentials from tunables, generate proper registry credentials
			if regCreds == "" {
				registryServer := clusterctl.Ctl().GetRegistryServer()
				if registryServer != nil {
					log.Infof("Generating registry credentials for cluster %s", cl.Uuid)
					registryCreds, err := clusterctl.GetOrGenerateRegistryCredsForCluster(cl.Uuid, registryServer)
					if err != nil {
						log.Warnf("Failed to generate registry credentials: %v", err)
						defresp.Transcript().Printf("Warning: Failed to generate registry credentials: %v", err)
					} else {
						regCreds = registryCreds.DockerConfigJSON
						log.Debugf("Generated registry credentials for cluster %s", cl.Uuid)
					}
				} else {
					log.Warnf("Registry server not available, cannot generate credentials")
				}
			}

			provider := &hookctl.BasicProvider{
				Cluster: cl,
				RegistryCredentials: regCreds,
			}
			transcripts, errmap := hookctl.Ctl().ExecuteHooks(apiobjects.HookFunctionPreImport, provider, make(map[string]struct{}), defresp.Transcript())
			if len(errmap) > 0 {
				log.Errorf("error executing pre_import_cluster hooks: %v", errmap)
				defresp.Transcript().Errorf("error executing pre_import_cluster hooks: %v", errmap)
				return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "pre_import_cluster hooks failed", fmt.Errorf("%v", errmap))
			}
			log.Debugf("pre_import_cluster hooks executed: %+v", transcripts)
			defresp.Transcript().Printf("pre_import_cluster hooks completed successfully")
		} else if err != nil {
			log.Debugf("No pre_import_cluster hooks registered or error getting hooks: %v", err)
		}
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
			cluster, ok := v.Obj().(*apiobjects.Cluster)
			if !ok {
				log.Errorf("malformed data in etcd? Error casting user: %v", err)
				continue
			}
			// check to see if the cluster is already imported by name
			if cl.Name != "" && cluster.Name == cl.Name {
				finalerr = apiobjects.MakeMyriGrpcErrorNoFail(codes.AlreadyExists,
					fmt.Sprintf("cluster with name %q already exists (uuid: %s)", cl.Name, cluster.Uuid), nil)
				return finalerr
			}
			// check to see if the cluster is already imported
            // by looking at the Addresses and see if the urls match
			for _, addr := range cluster.Addr {
				if addr.Url == req.Urls[0] {
					finalerr = apiobjects.MakeMyriGrpcErrorNoFail(codes.AlreadyExists, "cluster already imported", nil)
					return finalerr
				}
			}
		}
		// Reuse the UUID already assigned to the cluster (before hooks ran)
		// This ensures registry credentials generated before hooks match the final cluster UUID
		newuuid = cl.Uuid
		cl.MultitenancyStatus = apiobjects.CLUSTER_MULTITENANCY_UNKNOWN
		obj := apiobjects.SerWrapCluster(cl)
		obj.Indexes(common.UpdateIndex("name", cl.Name))
		objs[newuuid] = common.NewUnwrappableFromObj(obj)
		return
	}
	foundreplacement := false

	mutatorOverwrite := func(objs map[string]*common.Unwrappable) (err error) {
		for k, v := range objs {
			err = v.Unwrap()
			if err != nil {
				log.Errorf("malformed data in etcd? Error unwrapping object (%s): %v", k, err)
				continue
				//				return fmt.Errorf("error unwrapping object (%s): %v", k, err)
			}
			cluster, ok := v.Obj().(*apiobjects.Cluster)
			if !ok {
				log.Errorf("malformed data in etcd? Error casting user: %v", err)
				continue
			}
			if cluster.Uuid == req.OverwriteIdentity {
				log.Debugf("Overwriting cluster %s with %s", cluster.Uuid, req.OverwriteIdentity)
				cl.Uuid = cluster.Uuid
				newuuid = cluster.Uuid
				cl.MultitenancyStatus = apiobjects.CLUSTER_MULTITENANCY_UNKNOWN
				replaced := apiobjects.SerWrapCluster(cl)
				replaced.Indexes(common.UpdateIndex("name", cl.Name))
				objs[k] = common.NewUnwrappableFromObj(replaced)
				foundreplacement = true
				break
			}
			if cluster.Name == req.OverwriteIdentity {
				log.Debugf("Overwriting cluster %s with %s", cluster.Uuid, req.OverwriteIdentity)
				cl.Uuid = cluster.Uuid
				newuuid = cluster.Uuid
				cl.MultitenancyStatus = apiobjects.CLUSTER_MULTITENANCY_UNKNOWN
				replaced := apiobjects.SerWrapCluster(cl)
				replaced.Indexes(common.UpdateIndex("name", cl.Name))
				objs[k] = common.NewUnwrappableFromObj(replaced)
				foundreplacement = true
				break
			}
		}
		return
	}

	if req.OverwriteIdentity == "" {
		// mutate collection
		err := setup.storage.MutateCollection(setup.hostsIndexBaseKey+"/", mutator, common.OptionDebuglevel(2))
		if err != nil {
			if finalerr == nil {
				finalerr = fmt.Errorf("error mutating objects (clusters): %v", err)
			}
			return
		}

		// kick off a request to the cluster controller to check on the cluster
		// and reconcile any issues
		ctlreq := &clusterctl.CtlRequest{
			Type:        clusterctl.RECONCILE_CLUSTER,
			ClusterId:   newuuid,
			ClusterName: req.GetClusterName(),
		}
		ctlreq.AddDeferredResponse(defresp.GetUuid(), apiobjects.CLUSTER_DEFERRED_RESPONSE_IMPORT_CLUSTER, false)
		err = clusterctl.Ctl().Enqueue(ctlreq)
		if err != nil {
			return nil, err
		}
	} else {
		// mutate collection
		err := setup.storage.MutateCollection(setup.hostsIndexBaseKey+"/", mutatorOverwrite, common.OptionDebuglevel(2))
		if err != nil {
			if finalerr == nil {
				finalerr = fmt.Errorf("error mutating objects (clusters): %v", err)
			}
			return
		}
		if !foundreplacement {
			finalerr = apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound, "cluster not found", nil)
			return
		}
	}

	// multitenancy stuff should installed
	// in the cluster controller

	resp = &spec.ImportClusterResponse{
		ClusterId: newuuid,
		Status:    "ok",
		ReqId:     defresp.GetUuid(),
	}
	// Create cluster logic here
	return resp, nil
}
