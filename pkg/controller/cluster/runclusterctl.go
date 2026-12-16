// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package cluster

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	loglib "github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	tenantspec "github.com/myriplane/pkg/apispec/v1/tenant"
	tunables "github.com/myriplane/pkg/apitunables/v1"
	commonctl "github.com/myriplane/pkg/controller"
	hookctl "github.com/myriplane/pkg/controller/hooks"
	ctltools "github.com/myriplane/pkg/controller/tools"
	vctools "github.com/myriplane/pkg/controller/vc"
	"github.com/myriplane/pkg/queue/apireq"
	"github.com/myriplane/pkg/server/registry"
	"github.com/myriplane/pkg/store/common"
	"github.com/myriplane/pkg/utils"
	"github.com/myriplane/pkg/utils/k8stools"
	tenancyv1alpha1 "github.com/myriplane/cluster-api-provider-nested/virtualcluster/pkg/apis/tenancy/v1alpha1"
	"google.golang.org/protobuf/proto"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
)

var log *loglib.TaggedLogger

func init() {
	log = loglib.GetTaggedLogger("CLCTRL", "Cluster Controller")
}

type Controller struct {
	// the storage driver
	storage common.Storage
	// the base key for the cluster index
	hostsIndexBaseKey string
	// tenat base key for the tenant index
	tenantsIndexBaseKey string
	// base key for the virtual cluster index
	vcIndexBaseKey string
	// the debug level
	debugLevel int
	// registry server for generating credentials
	registryServer *registry.Server

	vcrefCache *utils.InMemCache

	queue  chan *CtlRequest
	stopCh chan struct{}

	// tracks when we first observed kubeconfig/service-not-ready per VC name
	vcPendingSince map[string]time.Time
	clusterLocks   sync.Map
}

const (
	MAX_QUEUE_SIZE_DEFAULT = 100
	RECONCILE_CLUSTER      = 0
	RECONCILE_ALL_CLUSTERS = 1
	RECONCILE_NEW_VC       = 2
	RECONCILE_VC           = 3
	CREATE_VC              = 4
	DELETE_VC              = 5
	// request to check a single VC, for all TrackedK8SObj, and check each actual object against the VC
	// and then store its current status
	K8S_TRACK_ONE_VC = 6
	// check TrackedK8SObj for all VCs in a given cluster
	K8S_TRACK_ALL_VC = 7
)

// type DeferredReqOpts struct {
// 	DontClose bool
// 	// any additional options or parameters needed for the deferred request
// }

func (c *Controller) getClusterLock(clusterID string) *sync.Mutex {
	lock, _ := c.clusterLocks.LoadOrStore(clusterID, &sync.Mutex{})
	return lock.(*sync.Mutex)
}

func (c *Controller) tryLockCluster(clusterID string) bool {
	lock := c.getClusterLock(clusterID)
	return lock.TryLock()
}

func (c *Controller) unlockCluster(clusterID string) {
	lock := c.getClusterLock(clusterID)
	lock.Unlock()
}

type CtlDeferredReqList map[string]*apiobjects.DeferredReqOpts

// this is core request object to the controller
// tells the controller to look at a cluster in the storage system
// then reconcile the cluster to the given state
type CtlRequest struct {
	Type        int
	ClusterId   string
	ClusterName string
	// used when needed to pass in info for the controller to use
	VcName string
	VCId   string
	// to complete the request
	ReqData interface{}
	// deferred response object if applicable
	//	Resp *apireqqueue.ApiResponse
	// depending on the type, this may be used
	OnComplete commonctl.CtlCallbackOnCompletion
	// optional on-going transcript of the request
	// transcript *apiobjects.TranscriptAdapter
	// maps 'well known deferred response type' (defined in apiobjects/cluster.go) to
	DeferredResponses map[string]CtlDeferredReqList
}

// used when a VC is deleted successfully
// comes back as the data param of the OnComplete callback
type CtlDeleteVCRequestSuccessData struct {
	WasDeleted   bool
	WasNotFound  bool // a failure to delete the VC because it was not found is not an error
	ClusterUuid  string
	ClusterName  string
	VcName       string
	VcGlobalName string
}

// helper function to complete a deferred response by type
func (req *CtlRequest) CompleteDeferredResponseByType(typ string, status uint32, errinfo string, data string, obj proto.Message) {
	if req.DeferredResponses == nil {
		req.DeferredResponses = make(map[string]CtlDeferredReqList)
	}
	if req.DeferredResponses[typ] != nil {
		for uuid := range req.DeferredResponses[typ] {
			_ = apireq.GetAPIQueue().CompleteApiRequest(uuid, status, errinfo, data, obj)
		}
	}
}

// If noclose is true, the API request will not be closed after completion
// of the task in the controller
func (req *CtlRequest) AddDeferredResponse(uuid string, typ string, noclose bool) {
	if req.DeferredResponses == nil {
		req.DeferredResponses = make(map[string]CtlDeferredReqList)
	}
	if req.DeferredResponses[typ] == nil {
		req.DeferredResponses[typ] = make(CtlDeferredReqList)
	}
	req.DeferredResponses[typ][uuid] = &apiobjects.DeferredReqOpts{
		Dontclose: noclose,
	}
}

// convenience function to print to the transcript of any deferred API request(s)
// associated with this CtlRequest
func (req *CtlRequest) Errorf(format string, args ...interface{}) {
	for _, resp := range req.DeferredResponses {
		for uuid := range resp {
			apireq.GetAPIQueue().GetResponseAlways(uuid).Errorf(format, args...)
		}
	}
}

// convenience function to print to the transcript
func (req *CtlRequest) Printf(format string, args ...interface{}) {
	for _, resp := range req.DeferredResponses {
		for uuid := range resp {
			apireq.GetAPIQueue().GetResponseAlways(uuid).Transcript().Printf(format, args...)
		}
	}
}

func (req *CtlRequest) Debugf(format string, args ...interface{}) {
	for _, resp := range req.DeferredResponses {
		for uuid := range resp {
			apireq.GetAPIQueue().GetResponseAlways(uuid).Transcript().Debugf(format, args...)
		}
	}
}

func (req *CtlRequest) Debug2f(format string, args ...interface{}) {
	for _, resp := range req.DeferredResponses {
		for uuid := range resp {
			apireq.GetAPIQueue().GetResponseAlways(uuid).Transcript().Debug2f(format, args...)
		}
	}
}

func (req *CtlRequest) DebugLevel() int {
	// Return the debug level from the first available response
	for _, resp := range req.DeferredResponses {
		for uuid := range resp {
			return apireq.GetAPIQueue().GetResponseAlways(uuid).Transcript().DebugLevel()
		}
	}
	return 0
}

func (req *CtlRequest) SetDebugLevel(level int) {
	// Set debug level for all responses
	for _, resp := range req.DeferredResponses {
		for uuid := range resp {
			apireq.GetAPIQueue().GetResponseAlways(uuid).Transcript().SetDebugLevel(level)
		}
	}
}

type ControllerOpts struct {
	QueueSize int
}

func ControllerQueueSize(size int) func(*ControllerOpts) {
	return func(c *ControllerOpts) {
		c.QueueSize = size
	}
}

type CreateVCRequestData struct {
	TenantName    string
	TenantVCPatch *tenantspec.TenantVCPatch
}

type DeleteVCRequestData struct {
	TenantName string
	VcName     string
}

var globalController *Controller

func Ctl() *Controller {
	return globalController
}

func (c *Controller) GetRegistryServer() *registry.Server {
	return c.registryServer
}

func SetupController(storage common.Storage, hostsIndexBaseKey string, tenantsIndexBaseKey string, vcIndexBaseKey string, debugLevel int, registryServer *registry.Server, optfuncs ...func(*ControllerOpts)) error {
	if storage == nil {
		return fmt.Errorf("storage is nil")
	}
	if hostsIndexBaseKey == "" {
		return fmt.Errorf("hostsIndexBaseKey is empty")
	}
	var opts ControllerOpts
	opts.QueueSize = MAX_QUEUE_SIZE_DEFAULT
	for _, optfunc := range optfuncs {
		optfunc(&opts)
	}
	globalController = &Controller{
		storage:             storage,
		hostsIndexBaseKey:   hostsIndexBaseKey,
		tenantsIndexBaseKey: tenantsIndexBaseKey,
		vcIndexBaseKey:      vcIndexBaseKey,
		debugLevel:          debugLevel,
		registryServer:      registryServer,
		queue:               make(chan *CtlRequest, opts.QueueSize),
		stopCh:              make(chan struct{}),
		vcrefCache:          utils.NewInMemCache().Start(),
		vcPendingSince:      make(map[string]time.Time),
	}

	return nil
}

// Handles errors caused due to unavailability of apiserver service at early stage of VC creation
// Returns (deferAndContinue, error). If deferAndContinue is true, caller should continue the loop.
func (c *Controller) handleKubeConfigGenError(vcId string, vcName string, err error, req *CtlRequest) (bool, error) {
	// If apiserver service isn't ready yet, warn and continue until timeout; periodic reconcile will reattempt
	isTransient := apierrors.IsNotFound(err) || strings.Contains(err.Error(), tunables.VcAPIServerSvcName()) || strings.Contains(strings.ToLower(err.Error()), "not found")
	if isTransient {
		first, exists := c.vcPendingSince[vcId]
		if !exists {
			c.vcPendingSince[vcId] = time.Now()
			req.Printf("Kubeconfig not ready yet for VC %s: %v (tracking)", vcName, err)
			log.Warnf("Kubeconfig not ready yet for VC %s: %v (tracking)", vcName, err)
			return true, nil
		}
		elapsed := time.Since(first)
		if elapsed < tunables.GetVCTimeoutUntilReady() {
			req.Printf("Kubeconfig still not ready for VC %s after %v; will retry later", vcName, elapsed)
			log.Warnf("Kubeconfig still not ready for VC %s after %v; will retry later", vcName, elapsed)
			return true, nil
		}
		// Escalate after timeout
		delete(c.vcPendingSince, vcId)
		req.Errorf("Kubeconfig not ready for VC %s after %v: %v", vcName, elapsed, err)
		log.Errorf("Kubeconfig not ready for VC %s after %v: %v", vcName, elapsed, err)
		return false, fmt.Errorf("kubeconfig not ready for VC %s after %v: %w", vcName, elapsed, err)
	}

	// Non-transient error
	req.Errorf("Error generating kubeconfig: %v", err)
	log.Errorf("Error generating kubeconfig: %v", err)
	return false, fmt.Errorf("error generating kubeconfig: %w", err)
}

// backgroundMergeCluster merges only controller-managed fields from the snapshot
// into the stored cluster object using a safe read-modify-write via MutateObjects.
// Operator-managed fields (Labels, credentials, Name, etc.) in etcd are preserved.
// This replaces the old backgroundStoreCluster which did a blind PutObject and would
// clobber concurrent label changes made via ModifyCluster.
func (c *Controller) backgroundMergeCluster(snapshot *apiobjects.Cluster) {
	go func() {
		log.Debugf("backgroundMergeCluster: merging controller fields for cluster %s", snapshot.Uuid)
		key := c.hostsIndexBaseKey + "/" + snapshot.Uuid
		mutators := []func(*common.StoreOpts){
			common.Mutate(key, func(k string, obj *common.Unwrappable) (err error, dodel bool) {
				if err = obj.Unwrap(); err != nil {
					return fmt.Errorf("backgroundMergeCluster: unwrap error (%s): %w", k, err), false
				}
				stored, ok := obj.Obj().(*apiobjects.Cluster)
				if !ok || stored == nil {
					// Object doesn't exist in etcd yet — fall back to full write
					stored = snapshot
				} else {
					stored.Stats = snapshot.Stats
					stored.NodeWide = snapshot.NodeWide
					stored.MultitenancyStatus = snapshot.MultitenancyStatus
					stored.MultitenancyStatusLastchange = snapshot.MultitenancyStatusLastchange
					stored.MultitenancyStatusTranscript = snapshot.MultitenancyStatusTranscript
					stored.Tracking = snapshot.Tracking
					stored.VcMap = snapshot.VcMap
					// Merge per-addr latency by position (addr list itself is immutable)
					for i := range snapshot.Addr {
						if i < len(stored.Addr) {
							stored.Addr[i].Latency = snapshot.Addr[i].Latency
						}
					}
				}
				wrapped := apiobjects.SerWrapCluster(stored)
				return obj.Rewrap(wrapped), false
			}),
			common.OptionOrCreate(),
		}
		if err := c.storage.MutateObjects(mutators...); err != nil {
			log.Errorf("backgroundMergeCluster: error merging cluster %s: %v", snapshot.Uuid, err)
		} else {
			log.Debugf("backgroundMergeCluster: cluster %s merged successfully", snapshot.Uuid)
		}
	}()
}

func (c *Controller) deleteVC(req *CtlRequest) (err error) {
	log.Debugf("deleteVC() enter")
	var clusterobj *apiobjects.Cluster
	var ok bool
	if req.ClusterId == "" {
		// lookup cluster by name then
		clusterobj, err = apiobjects.LookupClusterByName(req.ClusterName)
		if err != nil {
			req.Errorf("error looking up cluster by name: %v", err)
			log.Errorf("error looking up cluster by name: %v", err)
			if req.OnComplete != nil {
				err = fmt.Errorf("error looking up cluster by name: %v", err)
				req.OnComplete(nil, err)
			}
			return fmt.Errorf("error looking up cluster by name: %v", err)
		}
		req.Debugf("delete vc: cluster found %s by name: %s", req.ClusterName, clusterobj.Uuid)
		log.Debugf("delete vc: cluster found %s by name: %s", req.ClusterName, clusterobj.Uuid)
	} else {
		cluster, err := c.storage.GetObject(c.hostsIndexBaseKey + "/" + req.ClusterId)
		if err != nil {
			req.Errorf("error getting cluster (%s): %v", req.ClusterId, err)
			log.Errorf(" error getting cluster (%s): %v", req.ClusterId, err)
			if req.OnComplete != nil {
				err = fmt.Errorf("error getting cluster (%s): %v", req.ClusterId, err)
				req.OnComplete(nil, err)
			}
			return fmt.Errorf("error getting cluster (%s): %v", req.ClusterId, err)
		}
		clusterobj, ok = cluster.(*apiobjects.Cluster)
		if !ok {
			req.Errorf("error casting cluster: %v", err)
			log.Errorf("error casting cluster: %v", err)
			if req.OnComplete != nil {
				err = fmt.Errorf("error casting cluster: %v", err)
				req.OnComplete(nil, err)
			}
			return fmt.Errorf("error casting cluster: %v", err)
		}
	}
	reqdata, ok := req.ReqData.(*DeleteVCRequestData)
	if !ok {
		req.Errorf("error casting request to CtlRequest")
		log.Errorf("error casting request to CtlRequest")
		if req.OnComplete != nil {
			err = fmt.Errorf("error casting request to CtlRequest")
			req.OnComplete(nil, err)
		}
		return fmt.Errorf("error casting request to CtlRequest")
	}

	// attempt to delete the VC

	dynclient, err := k8stools.GetFactoryCache().GetDynamicClientNoBlock(clusterobj)
	if err != nil {
		req.Errorf("failed to get dynamic client: %v", err)
		log.Errorf("failed to get dynamic client: %v", err)
		if req.OnComplete != nil {
			err = fmt.Errorf("failed to get dynamic client: %v", err)
			req.OnComplete(nil, err)
		}
		return fmt.Errorf("failed to get dynamic client: %v", err)
	}
	defer k8stools.GetFactoryCache().ReleaseDynamicClient(clusterobj, dynclient)
	// timeout in x seconds
	ctx1, cancel1 := context.WithTimeout(context.Background(), time.Second*10)
	defer cancel1()

	needUpdate := false

	err = vctools.DeleteVirtualCluster(ctx1, dynclient, reqdata.VcName)
	if err != nil {
		if !strings.Contains(err.Error(), "not found") {
			req.Errorf("failed to delete virtual cluster: %v", err)
			log.Errorf("failed to delete virtual cluster: %v", err)
			if req.OnComplete != nil {
				err = fmt.Errorf("failed to delete virtual cluster: %v", err)
				req.OnComplete(nil, err)
			}
			return fmt.Errorf("failed to delete virtual cluster: %v", err)
		} else {
			req.Printf("virtual cluster %s not found in cluster %s - but we would delete it anyway (err: %v)", reqdata.VcName, clusterobj.Uuid, err)
			log.Warnf("virtual cluster %s not found in cluster %s - but we would delete it anyway (err: %v)", reqdata.VcName, clusterobj.Uuid, err)
			needUpdate = true
		}
	}

	// if success - update DB
	if clusterobj.GetVcMap() != nil {
		if _, ok := clusterobj.GetVcMap()[reqdata.VcName]; ok {
			delete(clusterobj.GetVcMap(), reqdata.VcName)
			needUpdate = true
		} else {
			req.Printf("cluster %s does not have vc %s in vcMap (delete requested for %s)", clusterobj.Uuid, reqdata.VcName, reqdata.VcName)
			log.Warnf("cluster %s does not have vc %s in vcMap (delete requested for %s)", clusterobj.Uuid, reqdata.VcName, reqdata.VcName)
		}
	} else {
		req.Printf("cluster %s does not have a vcMap (delete requested for %s)", clusterobj.Uuid, reqdata.VcName)
		log.Warnf("cluster %s does not have a vcMap (delete requested for %s)", clusterobj.Uuid, reqdata.VcName)
	}

	vc, err := apiobjects.LookupVirtualClusterByGlobalName(clusterobj.Uuid, reqdata.VcName)
	if vc != nil && needUpdate {
		err = c.deleteVCFromCluster(clusterobj, vc)
		if err != nil {
			if req.OnComplete != nil {
				req.OnComplete(nil, err)
			}
			req.Errorf("error deleting vc from cluster: %v", err)
			log.Errorf("error deleting vc from cluster: %v", err)
			return fmt.Errorf("error deleting vc from cluster: %v", err)
		}
		if req.OnComplete != nil {
			successData := &CtlDeleteVCRequestSuccessData{
				ClusterUuid:  clusterobj.Uuid,
				ClusterName:  clusterobj.Name,
				VcName:       reqdata.VcName,
				VcGlobalName: apiobjects.VcGlobalName(clusterobj.Uuid, reqdata.VcName),
				WasDeleted:   true,
			}
			req.OnComplete(successData, nil)
		}
	} else {
		req.Printf("virtual cluster %s not found in cluster %s", reqdata.VcName, clusterobj.Uuid)
		log.Warnf("virtual cluster %s not found in cluster %s", reqdata.VcName, clusterobj.Uuid)
		if req.OnComplete != nil {
			successData := &CtlDeleteVCRequestSuccessData{
				ClusterUuid:  clusterobj.Uuid,
				ClusterName:  clusterobj.Name,
				VcName:       reqdata.VcName,
				VcGlobalName: apiobjects.VcGlobalName(clusterobj.Uuid, reqdata.VcName),
				WasNotFound:  true,
				WasDeleted:   false,
			}
			req.OnComplete(successData, nil)
		}
	}

	return
}

// passed to the OnComplete call of the request if successful creation of a VC happens
type OnCreateVCCompleteDat struct {
	Name               string
	InClusterNamespace string
	GlobalName         string
}

// creates a new virtual cluster given a CtlRequest which indentifies the Cluster this
// virtual cluster should be made in
func (c *Controller) createVC(req *CtlRequest) (err error) {
	log.Debugf("createVC() enter")
	if req.ClusterId == "" {
		req.Errorf("no cluster id provided")
		return fmt.Errorf("no cluster id provided")
	}
	cluster, err := c.storage.GetObject(c.hostsIndexBaseKey + "/" + req.ClusterId)
	if err != nil {
		req.Errorf("error getting cluster (%s): %v", req.ClusterId, err)
		log.Errorf("Cluster Controller: error getting cluster (%s): %v", req.ClusterId, err)
		return fmt.Errorf("error getting cluster (%s): %v", req.ClusterId, err)
	}
	clusterobj, ok := cluster.(*apiobjects.Cluster)
	if !ok {
		req.Errorf("error casting cluster: %v", err)
		log.Errorf("Cluster Controller: error casting cluster: %v", err)
		return fmt.Errorf("error casting cluster: %v", err)
	}

	// check to make sure this request has the correct ReqData
	// which is a tenantspec.TenantVcPatch

	if req.ReqData == nil {
		req.Errorf("error: ReqData is nil")
		log.Errorf("Cluster Controller: error: ReqData is nil")
		return fmt.Errorf("error: ReqData is nil")
	}

	dat, ok := req.ReqData.(*CreateVCRequestData)
	if !ok {
		req.Errorf("error casting ReqData to CreateVCRequestData")
		log.Errorf("createVC: error casting ReqData to CreateVCRequestData")
		return fmt.Errorf("error casting ReqData to CreantVCPatchData: %v", err)
	}
	patch := dat.TenantVCPatch
	if patch == nil {
		req.Errorf("error casting ReqData to CreantVCPatchData: %v", err)
		log.Errorf("createVC: error casting ReqData to CreantVCPatchData: %v", err)
		return fmt.Errorf("error casting ReqData to CreantVCPatchData: %v", err)
	}
	if patch.Name == "" {
		patch.Name = dat.TenantName + "-vc"
	}

	// Update VC timestamp if already in CREATING status (status was set when dequeued)
	vcUuid := apiobjects.VcGlobalName(clusterobj.Uuid, patch.Name)
	existingVcObj, err := c.storage.GetObject(c.vcIndexBaseKey + "/" + vcUuid)
	if err == nil {
		if existingVC, ok := existingVcObj.(*apiobjects.VC); ok {
			// Update to CREATING if still QUEUING (shouldn't happen, but safe fallback)
			if existingVC.Status == apiobjects.VCSTATUS_QUEUING || existingVC.Status == apiobjects.VCSTATUS_CREATING {
				existingVC.Status = apiobjects.VCSTATUS_CREATING
				existingVC.LastStatusChange = uint64(time.Now().UnixNano())
				existingVC.Updated = time.Now().UnixNano()
				vcwrap := apiobjects.SerWrapVC(existingVC)
				vcwrap.SetCollectionKey(existingVC.Uuid)
				if putErr := c.storage.PutObject(c.vcIndexBaseKey+"/"+existingVC.Uuid, vcwrap); putErr != nil {
					req.Errorf("error updating VC status to Creating: %v", putErr)
					log.Errorf("error updating VC status to Creating: %v", putErr)
				} else {
					req.Printf("VC %s status is Creating", patch.Name)
					log.Debugf("VC %s status is Creating", patch.Name)
				}
			}
		}
	}

	client, err := k8stools.GetFactoryCache().GetInClusterClientNoBlock(clusterobj)
	if err != nil {
		req.Errorf("failed to get in cluster client: %v", err)
		log.Errorf("failed to get in cluster client: %v", err)
		return fmt.Errorf("failed to get in cluster client: %v", err)
	}
	defer k8stools.GetFactoryCache().ReleaseInClusterClient(clusterobj, client)

	//	f, err := k8stools.NewClientFactory()
	vcclient, err := k8stools.GetFactoryCache().GetVirtualClusterClientNoBlock(clusterobj)
	if err != nil {
		req.Errorf("failed to new vc client factory: %v", err)
		log.Errorf("failed to new vc client factory: %v", err)
		return fmt.Errorf("failed to new vc client factory: %v", err)
	}
	defer k8stools.GetFactoryCache().ReleaseVirtualClusterClient(clusterobj, vcclient)
	var needVersion string
	if patch.ClusterVersion != nil && *patch.ClusterVersion != "" {
		needVersion = *patch.ClusterVersion
	}

	if needVersion == "" {
		needVersion = tunables.VcClusterVersion()
	}

	// check that the cluster version is installed (if we can)
	gotit, versionspecname := tunables.HaveClusterVersionSpec()

	if gotit {
		dynclient, err := k8stools.GetFactoryCache().GetDynamicClientNoBlock(clusterobj)
		if err != nil {
			req.Errorf("failed to get dynamic client: %v", err)
			log.Errorf("failed to get dynamic client: %v", err)
			return fmt.Errorf("failed to get dynamic client: %v", err)
		}
		defer k8stools.GetFactoryCache().ReleaseDynamicClient(clusterobj, dynclient)
		// timeout in x seconds
		ctx1, cancel1 := context.WithTimeout(context.Background(), time.Second*10)
		defer cancel1()

		err = vctools.CreateOrUpdateClusterVersion(ctx1, dynclient, tunables.GetMyriVCClusterVersionSpec(), req)
		if err != nil {
			req.Errorf("failed to create or update cluster version: %v", err)
			log.Errorf("failed to create or update cluster version: %v", err)
			err = fmt.Errorf("failed to create or update cluster version: %v", err)
			if req.OnComplete != nil {
				req.OnComplete(nil, err)
			}
			return err
		}
	} else {
		req.Printf("Warning: Skipping check for VcClusterVersion (%s) installation as I don't have a way to install it.", versionspecname)
		log.Warnf("Skipping check for VcClusterVersion (%s) installation as I don't have a way to install it.", versionspecname)
	}

	// fileBytes, err := k8stools.ReadFromFileOrURL(specpath)
	// if err != nil {
	// 	return errors.Wrapf(err, "read \"%s\"", specpath)
	// }

	// vcclient, err := f.VirtualClusterClientSet()
	// if err != nil {
	// 	return err
	// }

	vc := &tenancyv1alpha1.VirtualCluster{}
	vc.Spec.OpaqueMetaPrefixes = []string{"tenancy.x-k8s.io"}
	resolvedAddons := make([]string, 0)
	if dat.TenantVCPatch != nil {
		resolvedAddons = dat.TenantVCPatch.VcAddons
	}
	transparentPrefixes := hookctl.Ctl().GetTransparentMetaPrefixesForAddons(resolvedAddons)
	vc.Spec.TransparentMetaPrefixes = transparentPrefixes
	log.Infof("vc=%s resolved transparentMetaPrefixes=%v from addons=%v global=%v", patch.Name, transparentPrefixes, resolvedAddons, hookctl.Ctl().GetTransparentMetaPrefixesForAddons(nil))
	req.Printf("resolved transparentMetaPrefixes=%v from addons=%v", transparentPrefixes, resolvedAddons)
	if dat != nil {
		vc.Spec.TenantName = dat.TenantName
	}
	vc.Spec.ClusterVersionName = needVersion
	if patch.ClusterNamespace != nil && *patch.ClusterNamespace != "" {
		vc.Namespace = *patch.ClusterNamespace
	} else {
		vc.Namespace = tunables.GetDefaultClusterNamespaceForVC()
	}
	if patch.ClusterDomain != nil && *patch.ClusterDomain != "" {
		vc.Spec.ClusterDomain = *patch.ClusterDomain
	} else {
		vc.Spec.ClusterDomain = tunables.GetDefaultDomainForVC()
	}
	if patch.PkiDays != nil && *patch.PkiDays != 0 {
		vc.Spec.PKIExpireDays = *patch.PkiDays
	} else {
		vc.Spec.PKIExpireDays = tunables.GetDefaultPKIInDaysForVC()
	}
	vc.Name = patch.Name
	//	vc.Spec.TenantNamespace = patch.Namespace

	// Provide indentification info for the VC

	// req.

	// 	// codecs := serializer.NewCodecFactory(scheme.Scheme)
	// 	// if err = runtime.DecodeInto(codecs.UniversalDecoder(), fileBytes, vc); err != nil {
	// 	// 	return err
	// 	// }
	// 	// client, err := getClient()
	// 	// if err != nil {
	// 	// 	return err
	// 	// }

	kubecfgBytes, err := vctools.CreateVirtualCluster(client, vcclient, vc, req)
	if err != nil {
		if strings.HasSuffix(err.Error(), "already exists") {
			req.Printf("Warning: virtual cluster %s already exists but was not in DB - progressing anyway (cluster: %s)", vc.Name, clusterobj.Name)
			log.Warnf("virtual cluster %s already exists but was not in DB - progressing anyway (cluster: %s)", vc.Name, clusterobj.Name)
		} else {
			req.Errorf("failed to create virtual cluster: %v", err)
			log.Errorf("failed to create virtual cluster: %v", err)
			err = fmt.Errorf("failed to create virtual cluster: %v", err)
			if req.OnComplete != nil {
				req.OnComplete(nil, err)
			}
			return err
		}
	}

	hash := utils.FastHash(kubecfgBytes)
	// if !same {
	req.Printf("Have kubeconfig for *new*VC %s", vc.Name)
	log.Debugf("Have kubeconfig for *new*VC %s", vc.Name)
	// TODO - write out the kubeconfig to the VC object in storage
	vcrefCached := &apiobjects.VCRef{
		Name: vc.Name,
		Uuid: apiobjects.VcGlobalName(clusterobj.Uuid, vc.Name),
		//		Namespace:          vc.Status.ClusterNamespace, // let this be filled in by the controller later
		KubeconfigChecksum: hash,
	}

	if clusterobj.GetVcMap() == nil {
		clusterobj.VcMap = make(map[string]*apiobjects.VCRef)
	}
	clusterobj.GetVcMap()[vc.Name] = vcrefCached
	// }
	ref := clusterobj.GetVcMap()[vc.Name]
	ref.LastSeen = uint64(time.Now().UnixNano())
	ref.Status = apiobjects.VCSTATUS_PENDING_HOOKS // VC created, now pending hooks

	//TODO - create utility to dump dat out of etcd and decode protobuf

	//var vcobj *apiobjects.VC
	// if vcintf != nil {
	// 	vcobj, ok = vcintf.(*apiobjects.VC)
	// 	if !ok {
	// 		log.Errorf("error casting virtual cluster object: %v", err)
	// 		return fmt.Errorf("error casting virtual cluster object: %v", err)
	// 	}
	// } else {
	vcobj := &apiobjects.VC{}
	vcobj.Kubeconfig = kubecfgBytes
	// }
	// if !same {
	// 	vcobj.Kubeconfig = conf
	// 	vcobj.KubeconfigChecksum = hash
	// }
	vcobj.LastStatusChange = uint64(time.Now().UnixNano())
	vcobj.ClusterUuid = clusterobj.Uuid
	vcobj.ClusterName = clusterobj.Name
	vcobj.Status = apiobjects.VCSTATUS_PENDING_HOOKS // VC created, now pending hooks
	vcobj.Updated = time.Now().UnixNano()
	vcobj.Uuid = apiobjects.VcGlobalName(clusterobj.Uuid, vc.Name)

	// Wait for VirtualCluster status to be populated
	req.Printf("Waiting for VirtualCluster %s status to be populated...", vc.Name)
	log.Debugf("Waiting for VirtualCluster %s status to be populated...", vc.Name)

	maxRetries := 30 // 30 seconds max wait
	retryDelay := time.Second

	for i := 0; i < maxRetries; i++ {
		// Get the updated VirtualCluster object
		updatedVC, err := vcclient.TenancyV1alpha1().VirtualClusters(vc.Namespace).Get(vc.Name, metav1.GetOptions{})

		if err != nil {
			req.Printf("Error getting VirtualCluster status (attempt %d/%d): %v", i+1, maxRetries, err)
			log.Debugf("Error getting VirtualCluster status (attempt %d/%d): %v", i+1, maxRetries, err)
		} else if updatedVC.Status.ClusterNamespace != "" {
			req.Printf("VirtualCluster %s status populated: namespace=%s", vc.Name, updatedVC.Status.ClusterNamespace)
			log.Debugf("VirtualCluster %s status populated: namespace=%s", vc.Name, updatedVC.Status.ClusterNamespace)
			// Update our vc object with the populated status
			vc.Status = updatedVC.Status
			break
		}

		if i < maxRetries-1 {
			req.Printf("VirtualCluster %s status not ready, waiting... (attempt %d/%d)", vc.Name, i+1, maxRetries)
			log.Debugf("VirtualCluster %s status not ready, waiting... (attempt %d/%d)", vc.Name, i+1, maxRetries)
			time.Sleep(retryDelay)
		}
	}

	if vc.Status.ClusterNamespace == "" {
		req.Printf("Warning: VirtualCluster %s status not populated after %d seconds", vc.Name, maxRetries)
		log.Warnf("VirtualCluster %s status not populated after %d seconds", vc.Name, maxRetries)

		// Only use constructed namespace fallback if we have proper tenant information
		if dat != nil && dat.TenantName != "" {
			req.Printf("Using constructed namespace fallback for VC %s: default-%s-%s", vc.Name, dat.TenantName, vc.Name)
			log.Debugf("Using constructed namespace fallback for VC %s: default-%s-%s", vc.Name, dat.TenantName, vc.Name)
			vcobj.InClusterNamespace = "default-" + dat.TenantName + "-" + vc.Name
		} else {
			// Store VC with empty namespace - reconciliation will update it when namespace becomes available
			req.Printf("No proper namespace available for VC %s - storing with empty namespace, will be updated by reconciliation", vc.Name)
			log.Warnf("No proper namespace available for VC %s - storing with empty namespace, will be updated by reconciliation", vc.Name)
			vcobj.InClusterNamespace = "" // Empty namespace indicates pending namespace population
		}
	} else {
		req.Printf("VirtualCluster %s using API-provided namespace: %s", vc.Name, vc.Status.ClusterNamespace)
		log.Debugf("VirtualCluster %s using API-provided namespace: %s", vc.Name, vc.Status.ClusterNamespace)
		vcobj.InClusterNamespace = vc.Status.ClusterNamespace
	}

	vcobj.ClusterVersionName = vc.Spec.ClusterVersionName
	vcobj.Name = vc.Name
	err = c.updateClusterWithVC(clusterobj, []*apiobjects.VC{vcobj})
	if err != nil {
		req.Errorf("error updating cluster with vc: %v", err)
		log.Errorf("error updating cluster with vc: %v", err)
		err = fmt.Errorf("error updating cluster with vc: %v", err)
		if req.OnComplete != nil {
			req.OnComplete(nil, err)
		}
		// TODO remove defered cluster update
		return err
	}
	// newvc := &apiobjects.VC{}
	// c.updateClusterWithVC(clusterobj, vcs)
	if req.OnComplete != nil {
		req.OnComplete(&OnCreateVCCompleteDat{
			Name:               vc.Name,
			InClusterNamespace: vcobj.InClusterNamespace,
			GlobalName:         apiobjects.VcGlobalName(clusterobj.Uuid, vc.Name),
		}, nil)
	}
	// vctools.CreateVirtualCluster(client, vcclient, vcobj)
	return
}

// func (c *Controller) checkK8sObjectsInVCs(req *CtlRequest, vcglobalname string) (err error) {
// 	vcobj, err := apiobjects.LookupVirtualClusterByGlobalName(vc.ClusterUuid, vc.Name)
// 	if err != nil {
// 		log.Errorf("error getting virtual cluster (%s): %v", vc.Name, err)
// 		err = fmt.Errorf("error getting virtual cluster (%s): %v", vc.Name, err)
// 	}
// 	if vcobj == nil {
// 		log.Errorf("error getting virtual cluster (%s): not found", vc.Name)
// 		err = fmt.Errorf("error getting virtual cluster (%s): not found", vc.Name)
// 	}
// 	log.Debugf(" reconcileSingleMD: [step 3] found virtual cluster: %s", vcobj.Name)
// }

func (c *Controller) checkK8sObjectsInVC(clusterid string, vcname string) (err error) {
	log.Debugf(" enter CheckK8sObjectsInVC")

	vc, err := apiobjects.LookupVirtualClusterByGlobalName(clusterid, vcname)
	if err != nil {
		log.Errorf("error getting virtual cluster (%s): %v", vcname, err)
		err = fmt.Errorf("error getting virtual cluster (%s): %v", vcname, err)
		return
	}

	err = ctltools.CheckTrackedK8sDeploymentsStatusForVc(vc)
	if err != nil {
		log.Errorf("error checking k8s deployment status for vc= %s err=%v", vc, err)
		err = fmt.Errorf("error checking k8s deployment status for vc= %s err=%v", vc, err)
	}

	return
}

type vcreconcileinfo struct {
	seenbyapi bool
	newvc     bool
	vcfromapi *tenancyv1alpha1.VirtualCluster
	// only used when newvc is true
	kubeconfig []byte
	hash       uint64
}

// determineRecoveryStatus determines the appropriate status when a VC recovers from NotSeen state
// Based on hook execution history and current system configuration, it decides whether to go to Ready or PendingHooks
func determineRecoveryStatus(vc *apiobjects.VC) string {
	// Get current hooks configured in the system
	currentHooks, err := hookctl.Ctl().GetHooks(apiobjects.HookFunctionOnNewVc)
	if err != nil {
		log.Warnf("VC %s: failed to get current hooks during recovery, defaulting to PendingHooks: %v", vc.Name, err)
		return apiobjects.VCSTATUS_PENDING_HOOKS
	}

	// If there are currently no hooks in the system, the VC can be Ready
	if len(currentHooks) == 0 {
		log.Debugf("VC %s: no hooks currently configured in system, recovering to Ready", vc.Name)
		return apiobjects.VCSTATUS_READY
	}

	// If there are no hook runs recorded but hooks exist in system, needs hook execution
	if len(vc.HookRuns) == 0 {
		log.Debugf("VC %s has no hook runs recorded but %d hooks exist in system, recovering to PendingHooks", vc.Name, len(currentHooks))
		return apiobjects.VCSTATUS_PENDING_HOOKS
	}

	// Check if all current hooks have been executed successfully
	successfulHooks := 0
	for _, currentHook := range currentHooks {
		if hookRun, exists := vc.HookRuns[currentHook.Id]; exists {
			if hookRun.Status == uint32(apiobjects.HookRunLabel_HOOK_SUCCESS) {
				successfulHooks++
			} else {
				log.Debugf("VC %s hook %s has status %d (not success), needs PendingHooks", vc.Name, currentHook.Id, hookRun.Status)
				return apiobjects.VCSTATUS_PENDING_HOOKS
			}
		} else {
			log.Debugf("VC %s missing hook run for current hook %s, needs PendingHooks", vc.Name, currentHook.Id)
			return apiobjects.VCSTATUS_PENDING_HOOKS
		}
	}

	// All current hooks have been executed successfully
	log.Debugf("VC %s has all %d current hooks successful, recovering to Ready", vc.Name, successfulHooks)
	return apiobjects.VCSTATUS_READY
}

func (c *Controller) reconcileCluster(req *CtlRequest) (err error) {
	needbgclusterupdate := false
	var clusterobj *apiobjects.Cluster
	finalizer := func() {
		if needbgclusterupdate {
			c.backgroundMergeCluster(clusterobj)
		}
	}
	defer finalizer()
	log.Debugf("Cluster Controller: reconcileCluster")
	req.Printf("reconcileCluster")
	if req.ClusterId == "" {
		req.Errorf("no cluster id provided")
		return fmt.Errorf("no cluster id provided")
	}
	// cluster, err := c.storage.GetObject(c.hostsIndexBaseKey + "/" + req.ClusterId)
	// if err != nil {
	// 	log.Errorf("Cluster Controller: error getting cluster (%s): %v", req.ClusterId, err)
	// 	return fmt.Errorf("error getting cluster (%s): %v", req.ClusterId, err)
	// }
	// clusterobj, ok := cluster.(*apiobjects.Cluster)
	// if !ok {
	// 	log.Errorf("Cluster Controller: error casting cluster: %v", err)
	// 	return fmt.Errorf("error casting cluster: %v", err)
	// }
	var onrecordvcs map[string]*apiobjects.VC
	clusterobj, onrecordvcs, err = apiobjects.LookupClusterAndItsVcs(req.ClusterId)
	if err != nil {
		req.Errorf("error getting cluster (%s): %v", req.ClusterId, err)
		log.Errorf("Cluster Controller: error getting cluster (%s): %v", req.ClusterId, err)
		return fmt.Errorf("error getting cluster (%s): %v", req.ClusterId, err)
	}

	onrecordvcsinfo := make(map[string]*vcreconcileinfo)
	for n := range onrecordvcs {
		onrecordvcsinfo[n] = &vcreconcileinfo{}
	}

	// check if the cluster has connectivity
	_, err = VerifyK8sConnectivity(clusterobj)
	// at this point, no matter what, we need to store the cluster
	// when we are done with it. B/c even if connectivity is lost, we
	// still need to report it to storage
	needbgclusterupdate = true
	if err != nil {
		req.Errorf("failed to verify connectivity to cluster: %v", err)
		log.Errorf("Cluster Controller: failed to verify connectivity to cluster: %v", err)
		return fmt.Errorf("failed to verify connectivity to cluster: %v", err)
	}
	err = CheckClusterStatus(clusterobj, req)
	//k8stools.GetFactoryCache().ReleaseKubernetesClient(clusterobj,client)
	if err != nil {
		req.Errorf("failed to check cluster status: %v", err)
		log.Errorf("Cluster Controller: failed to check cluster status: %v", err)
		return fmt.Errorf("failed to check cluster status: %v", err)
	}
	// log.Debugf("Cluster status: %s", builder.String())
	// check if the cluster is already imported
	// for _, addr := range clusterobj.Addr {
	// 	if addr.Url == req.ClusterName {
	// 		log.Debugf("Cluster Controller: cluster already imported")
	// 		return nil
	// 	}
	// }

	if !apiobjects.IsValidMultitenancyClusterStatus(clusterobj.MultitenancyStatus) {
		req.Printf("Warning: Cluster Controller: cluster multitenancy status is invalid: %s", clusterobj.MultitenancyStatus)
		log.Warnf("Cluster Controller: cluster multitenancy status is invalid: %s", clusterobj.MultitenancyStatus)
		clusterobj.MultitenancyStatus = apiobjects.CLUSTER_MULTITENANCY_UNKNOWN
		req.Printf("Cluster Controller: cluster multitenancy status is now %s", clusterobj.MultitenancyStatus)
		log.Debugf("Cluster Controller: cluster multitenancy status is now %s", clusterobj.MultitenancyStatus)
	}

	req.Printf("See multitenancy status as %s", clusterobj.MultitenancyStatus)
	req.Printf("log check...")
	log.Infof("reconcileCluster: See multitenancy status as %s", clusterobj.MultitenancyStatus)
	switch clusterobj.MultitenancyStatus {
	case apiobjects.CLUSTER_MULTITENANCY_UNKNOWN:
		req.Printf("multitenancy status: unknown ---> pending")
		clusterobj.MultitenancyStatus = apiobjects.CLUSTER_MULTITENANCY_PENDING
		clusterobj.MultitenancyStatusLastchange = int64(time.Now().UnixNano())
		err = c.updateCluster(clusterobj, req)
		if err != nil {
			req.Errorf("error updating cluster: %v", err)
			log.Errorf("error updating cluster: %v", err)
		}
		// check for clusterapiprovider multitenancy status
		log.Debugf("reconcileCluster: checking/deploying multitenancy provider")
		err = CheckOrDeployMultitenancyProvider(clusterobj, req, c.registryServer)
		if err != nil {
			req.Errorf("failed to check/deploy multitenancy provider: %v", err)
			log.Errorf("failed to check/deploy multitenancy provider: %v", err)
			return fmt.Errorf("failed to check/deploy multitenancy provider: %v", err)
		}
		log.VDebugf(2, "TRACKING1: %+v", clusterobj.Tracking)

	case apiobjects.CLUSTER_MULTITENANCY_PENDING:
		// Before checking tracked objects, verify that required CRDs still exist
		// If CRDs are missing, reset to UNKNOWN so they get redeployed in next reconciliation
		dynclient_crdcheck, err_crdcheck := k8stools.GetFactoryCache().GetDynamicClientNoBlock(clusterobj)
		if err_crdcheck == nil {
			_, err_vc_check := k8stools.CheckForVCs(dynclient_crdcheck)
			_, err_cv_check := k8stools.CheckForCVs(dynclient_crdcheck)
			k8stools.GetFactoryCache().ReleaseDynamicClient(clusterobj, dynclient_crdcheck)

			if err_vc_check != nil || err_cv_check != nil {
				req.Printf("Required CRDs are missing while in PENDING status, resetting to UNKNOWN to trigger redeployment")
				log.Warnf("Required CRDs are missing while in PENDING status (vc_err=%v, cv_err=%v), resetting to UNKNOWN", err_vc_check, err_cv_check)
				clusterobj.MultitenancyStatus = apiobjects.CLUSTER_MULTITENANCY_UNKNOWN
				clusterobj.MultitenancyStatusLastchange = int64(time.Now().UnixNano())
				err = c.updateCluster(clusterobj, req)
				if err != nil {
					req.Errorf("error updating cluster: %v", err)
					log.Errorf("error updating cluster: %v", err)
				}
				return nil
			}
		}

		err = c.updateCluster(clusterobj, req)
		if err != nil {
			req.Errorf("error updating cluster: %v", err)
			log.Errorf("error updating cluster: %v", err)
		}
		log.VDebugf(2, "TRACKING2: %+v", clusterobj.Tracking)
		log.Debugf("reconcileCluster: checking multitenancy deployment status")
		req.Printf("Checking multitenancy deployment status")
		// lookup the trakced info the db
		objs, err := apiobjects.GetTrackedK8sObjsByClusterAndVc(clusterobj.Uuid, TRACK8S_MULTITENANCY_TAG)
		if err != nil {
			req.Errorf("error getting tracked k8s objs by cluster and vc: %v", err)
			log.Errorf("error getting tracked k8s objs by cluster and vc: %v", err)
		} else {
			if len(objs) > 0 {
				req.Printf("cluster multitenancy status is - %d tracked objects found", len(objs))
				log.Debugf("reconcileCluster: cluster multitenancy status is - %d tracked objects found", len(objs))
				// checkthese := make(map[string]struct{})
				// for _, ids := range clusterobj.Tracking {
				// 	checkthese[ids] = struct{}{}
				// }
				overallstatus, _, errs := ctltools.CheckTrackedK8sStatusForClusterInternal(clusterobj, clusterobj.Tracking)
				if errs != nil {
					req.Errorf("error checking tracked k8s status for cluster: %v", errs)
					log.Errorf("error checking tracked k8s status for cluster: %v", errs)
				} else {
					if overallstatus == apiobjects.TRACK8S_OK {
						req.Printf("Verifying required CRDs before marking cluster as OK")
						log.Debugf("Verifying required CRDs before marking cluster as OK")

						dynclient_verify, err := k8stools.GetFactoryCache().GetDynamicClientNoBlock(clusterobj)
						if err != nil {
							req.Printf("WARNING: failed to get dynamic client for CRD verification: %v", err)
							log.Warnf("failed to get dynamic client for CRD verification: %v", err)
							req.Printf("Keeping cluster in PENDING status until CRDs are accessible")
							log.Debugf("Keeping cluster in PENDING status until CRDs are accessible")
						} else {
							_, err_vc := k8stools.CheckForVCs(dynclient_verify)
							_, err_cv := k8stools.CheckForCVs(dynclient_verify)
							k8stools.GetFactoryCache().ReleaseDynamicClient(clusterobj, dynclient_verify)

							if err_vc != nil {
								req.Printf("WARNING: VirtualClusters CRD not accessible: %v", err_vc)
								log.Warnf("VirtualClusters CRD not accessible: %v", err_vc)
								req.Printf("Keeping cluster in PENDING status until virtualclusters.tenancy.x-k8s.io CRD is accessible")
								log.Debugf("Keeping cluster in PENDING status until virtualclusters.tenancy.x-k8s.io CRD is accessible")
							} else if err_cv != nil {
								req.Printf("WARNING: ClusterVersions CRD not accessible: %v", err_cv)
								log.Warnf("ClusterVersions CRD not accessible: %v", err_cv)
								req.Printf("Keeping cluster in PENDING status until clusterversions.tenancy.x-k8s.io CRD is accessible")
								log.Debugf("Keeping cluster in PENDING status until clusterversions.tenancy.x-k8s.io CRD is accessible")
							} else {
								req.Printf("Both required CRDs verified, marking cluster as OK")
								log.Infof("Both required CRDs verified, marking cluster as OK")
								req.Printf("Multitenancy is now enabled for cluster %s", clusterobj.Name)
								log.Infof("Multitenancy is now enabled for cluster %s", clusterobj.Name)
								clusterobj.MultitenancyStatus = apiobjects.CLUSTER_MULTITENANCY_OK
							}
						}

						if clusterobj.MultitenancyStatus == apiobjects.CLUSTER_MULTITENANCY_OK {
							hooks_on_new_cluster, err := hookctl.Ctl().GetHooks(apiobjects.HookFunctionOnNewCluster)
							if err == nil && len(hooks_on_new_cluster) > 0 {
								regCreds := ""
								if c.registryServer != nil {
									registryCreds, regErr := GetOrGenerateRegistryCredsForCluster(clusterobj.Uuid, c.registryServer)
									if regErr != nil {
										req.Printf("Warning: Failed to generate registry credentials for on_new_cluster hooks: %v", regErr)
										log.Warnf("Failed to generate registry credentials for on_new_cluster hooks for cluster %s: %v", clusterobj.Uuid, regErr)
									} else {
										regCreds = registryCreds.DockerConfigJSON
									}
								} else {
									req.Printf("Warning: Registry server not available for on_new_cluster hook credentials")
									log.Warnf("Registry server not available for on_new_cluster hooks on cluster %s", clusterobj.Uuid)
								}
								provider := &hookctl.BasicProvider{
									Cluster:             clusterobj,
									RegistryCredentials: regCreds,
								}
								transcripts, errmap := hookctl.Ctl().ExecuteHooks(apiobjects.HookFunctionOnNewCluster, provider, make(map[string]struct{}), req)
								// Handle results...
								log.Debugf("hooks_on_new_cluster: %+v", transcripts)
								if len(errmap) > 0 {
									log.Errorf("error executing hooks_on_new_cluster: %v", errmap)
								}
							}
							req.CompleteDeferredResponseByType(apiobjects.CLUSTER_DEFERRED_RESPONSE_IMPORT_CLUSTER, apireq.SUCCESS, "", "", nil)
							_ = c.closeDeferredRespForClusterByType(clusterobj, apiobjects.CLUSTER_DEFERRED_RESPONSE_IMPORT_CLUSTER)
						}
					} else {
						req.Printf("some tracked k8s objects are in %s status", overallstatus)
						log.Warnf("some tracked k8s objects are in %s status", overallstatus)
						if overallstatus == apiobjects.TRACK8S_FAILED {
							req.Errorf("Multitenancy is now marked FAILED for cluster %s", clusterobj.Name)
							log.Errorf("Multitenancy is now marked FAILED for cluster %s", clusterobj.Name)
							clusterobj.MultitenancyStatus = apiobjects.CLUSTER_MULTITENANCY_FAILED
							req.CompleteDeferredResponseByType(apiobjects.CLUSTER_DEFERRED_RESPONSE_IMPORT_CLUSTER, apireq.FAILED,
								fmt.Sprintf("some tracked k8s objects are in %s status", overallstatus), "", nil)
							_ = c.closeDeferredRespForClusterByType(clusterobj, apiobjects.CLUSTER_DEFERRED_RESPONSE_IMPORT_CLUSTER)
						}
					}
					req.Printf("reconcileCluster: updating cluster multitenancy status -> %s", clusterobj.MultitenancyStatus)
					log.Debugf("reconcileCluster: updating cluster multitenancy status -> %s", clusterobj.MultitenancyStatus)
					err = c.updateCluster(clusterobj, req)
					if err != nil {
						req.Errorf("error updating cluster: %v", err)
						log.Errorf("error updating cluster: %v", err)
					} else {
						req.Printf("updated cluster %s", clusterobj.Name)
						log.Infof("updated cluster %s", clusterobj.Name)
					}
				}
			} else {
				req.Printf("reconcileCluster: cluster multitenancy status is '%s'- no tracked objects found", clusterobj.MultitenancyStatus)
				log.Debugf("reconcileCluster: cluster multitenancy status is '%s'- no tracked objects found", clusterobj.MultitenancyStatus)
				clusterobj.MultitenancyStatus = apiobjects.CLUSTER_MULTITENANCY_UNKNOWN
				err = c.updateCluster(clusterobj, req)
				if err != nil {
					req.Errorf("error updating cluster: %v", err)
					log.Errorf("error updating cluster: %v", err)
				} else {
					req.Printf("updated cluster %s", clusterobj.Name)
					log.Infof("updated cluster %s", clusterobj.Name)
				}
			}
		}
		log.VDebugf(2, "TRACKING3: %+v", clusterobj.Tracking)
	case apiobjects.CLUSTER_MULTITENANCY_OK:
		dynclient_okcheck, err_okcheck := k8stools.GetFactoryCache().GetDynamicClientNoBlock(clusterobj)
		if err_okcheck == nil {
			_, err_vc_okcheck := k8stools.CheckForVCs(dynclient_okcheck)
			_, err_cv_okcheck := k8stools.CheckForCVs(dynclient_okcheck)
			k8stools.GetFactoryCache().ReleaseDynamicClient(clusterobj, dynclient_okcheck)

			if err_vc_okcheck != nil || err_cv_okcheck != nil {
				req.Printf("WARNING: Required CRDs are missing for cluster with OK status, resetting to UNKNOWN to trigger redeployment")
				log.Errorf("Required CRDs are missing for cluster %s with OK status (vc_err=%v, cv_err=%v), resetting to UNKNOWN", clusterobj.Name, err_vc_okcheck, err_cv_okcheck)
				clusterobj.MultitenancyStatus = apiobjects.CLUSTER_MULTITENANCY_UNKNOWN
				clusterobj.MultitenancyStatusLastchange = int64(time.Now().UnixNano())
				err = c.updateCluster(clusterobj, req)
				if err != nil {
					req.Errorf("error updating cluster: %v", err)
					log.Errorf("error updating cluster: %v", err)
				}
				// Return and let next reconciliation cycle handle the redeployment
				return nil
			}
		}
	}

	// check for virtual clusters
	dynclient, err := k8stools.GetFactoryCache().GetDynamicClientNoBlock(clusterobj)
	if err != nil {
		req.Errorf("failed to get dynamic client: %v", err)
		log.Errorf("failed to get dynamic client: %v", err)
		return fmt.Errorf("failed to get dynamic client: %v", err)
	}
	//	defer k8stools.GetFactoryCache().ReleaseDynamicClient(clusterobj)
	list, err := k8stools.CheckForVCs(dynclient)
	if err != nil {
		req.Errorf("failed to check for virtual clusters: %v", err)
		log.Errorf("failed to check for virtual clusters: %v", err)
		k8stools.GetFactoryCache().ReleaseDynamicClient(clusterobj, dynclient)
		return fmt.Errorf("failed to check for virtual clusters: %v", err)
	}
	namespaceToName := make(map[string]string)

	names := make([]string, len(list.Items))
	for n, vc := range list.Items {
		names[n] = vc.GetName()
	}

	cvlist, err := k8stools.CheckForCVs(dynclient)
	if err != nil {
		req.Errorf("failed to check for virtual clusters: %v", err)
		log.Errorf("failed to check for virtual clusters: %v", err)
		k8stools.GetFactoryCache().ReleaseDynamicClient(clusterobj, dynclient)
		return fmt.Errorf("failed to check for virtual clusters: %v", err)
	}
	cversions := make([]string, len(cvlist.Items))
	for n, cv := range cvlist.Items {
		cversions[n] = cv.GetName()
	}

	//	cvers, err : = vctools.GetVCVersionObjs(dynclient, names)
	vcs, err := vctools.GetVCObjs(dynclient, names)
	if err != nil {
		req.Errorf("error getting virtual cluster objects: %v", err)
		log.Errorf("error getting virtual cluster objects: %v", err)
		k8stools.GetFactoryCache().ReleaseDynamicClient(clusterobj, dynclient)
		return fmt.Errorf("error getting virtual cluster objects: %v", err)
	}
	cvnamesneeded := make([]string, 0, len(vcs))
	for _, vc := range vcs {
		cvnamesneeded = append(cvnamesneeded, vc.Spec.ClusterVersionName) // collected for use in GetClusterVersionObjs
	}
	clustervers, err := vctools.GetClusterVersionObjs(dynclient, cvnamesneeded)
	k8stools.GetFactoryCache().ReleaseDynamicClient(clusterobj, dynclient)
	if err != nil {
		req.Errorf("error getting cluster version objects: %v", err)
		log.Errorf("error getting cluster version objects: %v", err)
		return fmt.Errorf("error getting cluster version objects: %v", err)
	}

	// loop on each VC found through the list of VCs via the API call to the cluster
	for _, vc := range vcs {
		req.Printf("Found virtual cluster: %s ns: %s on cluster %s", vc.Name, vc.Namespace, clusterobj.Uuid)
		log.Debugf("Found virtual cluster: %s ns: %s on cluster %s", vc.Name, vc.Namespace, clusterobj.Uuid)
		vcglobalname := apiobjects.VcGlobalName(clusterobj.Uuid, vc.Name)
		// skip VCs found that are marked as deleted
		ismarked, marker, err2 := apiobjects.IsVcMarkedAsDeleted(clusterobj.Uuid, vc.Name)
		if err2 != nil {
			req.Errorf("error checking if vc %s is marked as deleted: %v", vc.Name, err)
			log.Errorf("error checking if vc %s is marked as deleted: %v", vc.Name, err) //			return fmt.Errorf("error checking if vc %s is marked as deleted: %v", vc.Name, err)
		}
		if ismarked {
			req.Debugf("VC %s is marked as deleted", vc.Name)
			log.Debugf("VC %s is marked as deleted", vc.Name)
			if marker != nil {
				req.Debugf("VC %s was deleted at %s", vc.Name, time.Unix(int64(marker.DeletedAt), 0).Format(time.RFC3339))
				log.Debugf("VC %s was deleted at %s", vc.Name, time.Unix(int64(marker.DeletedAt), 0).Format(time.RFC3339))
			}
			continue
		}
		_, ok := onrecordvcsinfo[vc.Name]
		if !ok {
			log.Debugf("No info for vc %s. Is it new?", vc.Name)
			onrecordvcsinfo[vc.Name] = &vcreconcileinfo{
				newvc: true,
			}
		}
		onrecordvcsinfo[vc.Name].seenbyapi = true
		onrecordvcsinfo[vc.Name].vcfromapi = vc

		// do i have a cached version of this?
		var vcrefCached *apiobjects.VCRef
		vcrefI, ok := c.vcrefCache.Get(vcglobalname)
		if ok {
			vcrefCached, ok = vcrefI.(*apiobjects.VCRef)
			if ok {
				log.Debugf("Found cached vcref for %s", vc.Name)
			}
		}

		namespaceToName[vc.Status.ClusterNamespace] = vc.Name
		log.Debugf("Finding secret for namespace: %s", vc.Status.ClusterNamespace)
		// secretdata, err := k8stools.FindSecret(dynclient, vc.Status.ClusterNamespace, "admin-kubeconfig")
		// if err != nil {
		// 	log.Errorf("Error finding secret: %v\n", err)
		// 	return fmt.Errorf("error finding secret: %w", err)
		// }
		client, err2 := k8stools.GetFactoryCache().GetGenericClientNoBlock(clusterobj)
		if err2 != nil {
			req.Errorf("Error getting kubernetes client: %v\n", err2)
			log.Errorf("Error getting kubernetes client: %v\n", err2)
			return fmt.Errorf("error getting kubernetes client: %w", err2)
		}

		cv, ok := clustervers[vc.Spec.ClusterVersionName]
		if !ok {
			k8stools.GetFactoryCache().ReleaseGenericClient(clusterobj, client)
			req.Errorf("Error finding cluster version: %s for cluster: %s", vc.Spec.ClusterVersionName, vc.Name)
			log.Errorf("Error finding cluster version: %s for cluster: %s", vc.Spec.ClusterVersionName, vc.Name)
			return fmt.Errorf("error finding cluster version: %s", vc.Spec.ClusterVersionName)
		}

		var same bool
		var conf []byte
		var err error
		if vcrefCached != nil {
			same, conf, err = vctools.GenKubeConfigIfNew(client, vcrefCached.KubeconfigChecksum, vc, cv)
		} else {
			conf, err = vctools.GenKubeConfig(client, vc, cv, req)
		}
		k8stools.GetFactoryCache().ReleaseGenericClient(clusterobj, client)
		if err != nil {
			if deferCont, herr := c.handleKubeConfigGenError(vcglobalname, vc.Name, err, req); herr != nil {
				return herr
			} else if deferCont {
				return nil
			}
		}
		// If err is nil, clear any previous pending status
		delete(c.vcPendingSince, vcglobalname)
		hash := utils.FastHash(conf)
		if !same {
			req.Printf("Updating kubeconfig for VC %s", vc.Name)
			log.Debugf("Updating kubeconfig for VC %s", vc.Name)
			// TODO - write out the kubeconfig to the VC object in storage
			vcrefCached = &apiobjects.VCRef{
				Name:               vc.Name,
				Namespace:          vc.Status.ClusterNamespace,
				KubeconfigChecksum: hash,
			}
			if clusterobj.GetVcMap() == nil {
				clusterobj.VcMap = make(map[string]*apiobjects.VCRef)
			}
			clusterobj.GetVcMap()[vc.Name] = vcrefCached
			recordvc, ok := onrecordvcs[vc.Name]
			if ok {
				recordvc.Kubeconfig = conf
				recordvc.KubeconfigChecksum = hash
			} else {
				onrecordvcsinfo[vc.Name].hash = hash
				onrecordvcsinfo[vc.Name].kubeconfig = conf
			}
		}
		ref := clusterobj.GetVcMap()[vc.Name]
		ref.LastSeen = uint64(time.Now().UnixNano())
		// Keep status as PendingHooks - only hook execution workflow should set to Ready
		if ref.Status == "" {
			ref.Status = apiobjects.VCSTATUS_PENDING_HOOKS
		}

		// do we have this VC in storage? Look at out

		// // get the VC from storage
		// // update the VC and the Cluster together
		// vcintf, err := c.storage.GetObject(c.vcIndexBaseKey + "/" + apiobjects.VcGlobalName(clusterobj.Uuid, vc.Name))
		// if err != nil {
		// 	log.Errorf("error getting virtual cluster object: %v", err)
		// 	return fmt.Errorf("error getting virtual cluster object: %v", err)
		// } else {
		// 	var vcobj *apiobjects.VC
		// 	if vcintf != nil {
		// 		vcobj, ok = vcintf.(*apiobjects.VC)
		// 		if !ok {
		// 			log.Errorf("error casting virtual cluster object: %v", err)
		// 			return fmt.Errorf("error casting virtual cluster object: %v", err)
		// 		}
		// 	} else {
		// 		vcobj = &apiobjects.VC{}
		// 	}
		// 	if !same {
		// 		vcobj.Kubeconfig = conf
		// 		vcobj.KubeconfigChecksum = hash
		// 	}
		// 	vcobj.LastStatusChange = uint64(time.Now().UnixNano())
		// 	vcobj.Status = "ok"
		// 	vcobj.Uuid = apiobjects.VcGlobalName(clusterobj.Uuid, vc.Name)
		// 	vcobj.InClusterNamespace = vc.Status.ClusterNamespace
		// 	vcobj.ClusterVersionName = vc.Spec.ClusterVersionName
		// 	vcobj.Name = vc.Name
		// 	err := c.updateClusterWithVC(clusterobj, []*apiobjects.VC{vcobj})
		// 	if err != nil {
		// 		log.Errorf("error updating cluster with vc: %v", err)
		// 		return fmt.Errorf("error updating cluster with vc: %v", err)
		// 		// TODO remove defered cluster update
		// 	}
		// } // end for each vc
	}

	updatevcs := make([]*apiobjects.VC, 0)
	for vcname, info := range onrecordvcsinfo {
		var newrecordvc *apiobjects.VC
		if info.newvc {
			newrecordvc = &apiobjects.VC{}
			newrecordvc.Kubeconfig = info.kubeconfig
			newrecordvc.KubeconfigChecksum = info.hash
			newrecordvc.ClusterUuid = clusterobj.Uuid
			newrecordvc.LastStatusChange = uint64(time.Now().UnixNano())
			newrecordvc.Status = apiobjects.VCSTATUS_PENDING_HOOKS // New VCs start pending hooks
			newrecordvc.Uuid = apiobjects.VcGlobalName(clusterobj.Uuid, info.vcfromapi.Name)
			newrecordvc.Name = info.vcfromapi.Name
		} else {
			newrecordvc = onrecordvcs[vcname]
			if !info.seenbyapi {
				req.Printf("Warning: Virtual cluster %s was not seen by the API", vcname)
				log.Warnf("Virtual cluster %s was not seen by the API", vcname)
				now := time.Now().UnixNano()
				sincelastupdate := now - int64(newrecordvc.LastStatusChange)
				timeoutDuration := tunables.GetVCTimeoutUntilMissing()

				// First mark as "NotSeen" if it was previously Ready/PendingHooks/etc
				// Don't mark as NotSeen if it's still in queue/creation stages
				if newrecordvc.Status != apiobjects.VCSTATUS_NOT_SEEN &&
					newrecordvc.Status != apiobjects.VCSTATUS_MISSING &&
					newrecordvc.Status != apiobjects.VCSTATUS_QUEUING &&
					newrecordvc.Status != apiobjects.VCSTATUS_CREATING {
					req.Printf("Warning: VC %s being marked as 'NotSeen' (not visible in cluster)", vcname)
					log.Warnf("VC %s being marked as 'NotSeen' (not visible in cluster)", vcname)
					newrecordvc.Status = apiobjects.VCSTATUS_NOT_SEEN
					newrecordvc.LastStatusChange = uint64(time.Now().UnixNano())
				}

				// After timeout, escalate from NotSeen to Missing
				if sincelastupdate > timeoutDuration.Nanoseconds() && newrecordvc.Status == apiobjects.VCSTATUS_NOT_SEEN {
					req.Printf("Warning: VC %s escalating from 'NotSeen' to 'Missing' (timeout exceeded).", vcname)
					log.Warnf("VC %s escalating from 'NotSeen' to 'Missing' (timeout exceeded).", vcname)
					newrecordvc.Status = apiobjects.VCSTATUS_MISSING
					newrecordvc.LastStatusChange = uint64(time.Now().UnixNano())
				}
				if sincelastupdate > tunables.GetVCTimeoutUntilDBPurge().Nanoseconds() && newrecordvc.Status == apiobjects.VCSTATUS_MISSING {
					req.Printf("Warning: VC %s being marked as missing and being purged from DB. FIXME.", vcname)
					log.Warnf("VC %s being marked as missing and being purged from DB. FIXME.", vcname)
					// TODO - if the VC is missing, and has gone past the removal period - remove it
				}
			} else {
				// VC is seen by API - handle recovery from NotSeen or Missing states
				switch newrecordvc.Status {
				case apiobjects.VCSTATUS_NOT_SEEN:
					// Determine appropriate recovery status based on hook execution state
					recoveryStatus := determineRecoveryStatus(newrecordvc)
					req.Printf("VC %s recovered: changing from 'NotSeen' to '%s'", vcname, recoveryStatus)
					log.Infof("VC %s recovered: changing from 'NotSeen' to '%s'", vcname, recoveryStatus)
					newrecordvc.Status = recoveryStatus
					newrecordvc.LastStatusChange = uint64(time.Now().UnixNano())
				case apiobjects.VCSTATUS_MISSING:
					// For MISSING VCs, always go to PendingHooks since they might need recreation
					req.Printf("VC %s recovered: changing from 'Missing' to 'PendingHooks'", vcname)
					log.Infof("VC %s recovered: changing from 'Missing' to 'PendingHooks'", vcname)
					newrecordvc.Status = apiobjects.VCSTATUS_PENDING_HOOKS
					newrecordvc.LastStatusChange = uint64(time.Now().UnixNano())
				case "":
					newrecordvc.Status = apiobjects.VCSTATUS_PENDING_HOOKS
				}
				// Only update InClusterNamespace if the API has a non-empty value AND
				// we don't already have a properly constructed namespace
				// This prevents overriding correctly constructed namespaces with partial/incorrect values
				if info.vcfromapi.Status.ClusterNamespace != "" {
					// If we don't have a namespace yet, use the API value
					if newrecordvc.InClusterNamespace == "" {
						apiNS := info.vcfromapi.Status.ClusterNamespace

						// Only use API namespace if it follows the expected format: default-{tenant}-{vc}
						// This ensures we never show misleading "default" namespace
						expectedPrefix := "default-"
						if apiNS != "default" && strings.HasPrefix(apiNS, expectedPrefix) && strings.Contains(apiNS, "-") {
							// API namespace looks properly constructed - use it
							req.Printf("Populating empty namespace for VC %s with properly constructed API value: %s", newrecordvc.Name, apiNS)
							log.Debugf("Populating empty namespace for VC %s with properly constructed API value: %s", newrecordvc.Name, apiNS)
							newrecordvc.InClusterNamespace = apiNS
						} else {
							// API namespace is "default" or malformed - don't use it
							req.Printf("Rejecting improper namespace for VC %s (API returned: %s), waiting for proper construction", newrecordvc.Name, apiNS)
							log.Debugf("Rejecting improper namespace for VC %s (API returned: %s), waiting for proper construction", newrecordvc.Name, apiNS)
						}
					} else {
						// If we already have a namespace, only update if the API value is properly constructed
						apiNS := info.vcfromapi.Status.ClusterNamespace
						currentNS := newrecordvc.InClusterNamespace

						// Only accept properly constructed namespaces: default-{tenant}-{vc}
						expectedPrefix := "default-"
						isProperlyConstructed := apiNS != "default" && strings.HasPrefix(apiNS, expectedPrefix) && strings.Contains(apiNS, "-")

						if isProperlyConstructed {
							// API has a properly constructed namespace
							if currentNS == "" || currentNS == "default" || len(apiNS) > len(currentNS) {
								req.Printf("Updating VC %s namespace from '%s' to properly constructed '%s'", newrecordvc.Name, currentNS, apiNS)
								log.Debugf("Updating VC %s namespace from '%s' to properly constructed '%s'", newrecordvc.Name, currentNS, apiNS)
								newrecordvc.InClusterNamespace = apiNS
							} else {
								req.Debugf("Keeping existing properly constructed VC %s namespace '%s' over API '%s'",
									newrecordvc.Name, currentNS, apiNS)
								log.Debugf("Keeping existing properly constructed VC %s namespace '%s' over API '%s'",
									newrecordvc.Name, currentNS, apiNS)
							}
						} else {
							// API namespace is not properly constructed - reject it
							req.Printf("Rejecting improper namespace update for VC %s (API: '%s', keeping: '%s')",
								newrecordvc.Name, apiNS, currentNS)
							log.Debugf("Rejecting improper namespace update for VC %s (API: '%s', keeping: '%s')",
								newrecordvc.Name, apiNS, currentNS)
						}
					}
				}
				newrecordvc.ClusterVersionName = info.vcfromapi.Spec.ClusterVersionName
			}
		}
		// even if the vc is new, it the VCRef should have been created and
		// put in the map above
		if clusterobj.GetVcMap() == nil {
			clusterobj.VcMap = make(map[string]*apiobjects.VCRef)
		}
		ref := clusterobj.GetVcMap()[vcname]
		if ref == nil {
			// If ref is nil, it means the VCRef was not created during the API loop
			// This can happen for VCs that exist in the database but were not seen by the API
			ref = &apiobjects.VCRef{
				Name: vcname,
			}
			clusterobj.GetVcMap()[vcname] = ref
		}
		// Update LastSeen for operational VCs (Ready or PendingHooks)
		if newrecordvc.Status == apiobjects.VCSTATUS_READY || newrecordvc.Status == apiobjects.VCSTATUS_PENDING_HOOKS {
			ref.LastSeen = uint64(time.Now().UnixNano())
		}
		ref.Status = newrecordvc.Status
		updatevcs = append(updatevcs, newrecordvc)
	}
	err = c.updateClusterWithVC(clusterobj, updatevcs)
	if err != nil {
		req.Errorf("error updating cluster with vc: %v", err)
		log.Errorf("error updating cluster with vc: %v", err)
		return fmt.Errorf("error updating cluster with vc: %v", err)
	}
	req.Printf("issuing request to check deployments in VCs")
	log.Debugf("issuing request to check deployments in VCs")

	for _, vc := range updatevcs {
		req := &CtlRequest{
			Type:        K8S_TRACK_ONE_VC,
			ClusterId:   clusterobj.Uuid,
			ClusterName: clusterobj.Name,
			VCId:        vc.Uuid,
			VcName:      vc.Name,
		}
		err = c.Submit(req)
		if err != nil {
			req.Errorf("error submitting request to check deployments in VCs: %v", err)
			log.Errorf("error submitting request to check deployments in VCs: %v", err)
		}
	}

	// get all clusters
	// all, err := c.storage.GetKeys(c.hostsIndexBaseKey + "/")
	// if err != nil {
	// 	log.Errorf("Cluster Controller: error getting all clusters: %v", err)
	// 	return fmt.Errorf("error getting all clusters: %v", err)
	// }
	// for _, clusterid := range all {
	// 	// enqueue a RECONCILE_CLUSTER request
	// 	req := &CtlRequest{
	// 		Type:        RECONCILE_CLUSTER,
	// 		ClusterId:   clusterid,
	// 		ClusterName: "",
	// 	}
	// 	c.Submit(req)
	// }

	needbgclusterupdate = false
	return nil
}

// this updates the cluster by removing all deferred responses for a given type
func (c *Controller) closeDeferredRespForClusterByType(cluster *apiobjects.Cluster, typ string) (err error) {
	log.Debugf("closeDeferredRespForClusterByType(%s)", typ)
	mutators := make([]func(*common.StoreOpts), 0)
	mutators = append(mutators, common.Mutate(c.hostsIndexBaseKey+"/"+cluster.Uuid, func(key string, obj *common.Unwrappable) (err error, dodel bool) {
		err = obj.Unwrap()
		if err != nil {
			return fmt.Errorf("error unwrapping object (%s): %v", key, err), false
		}

		clusterorig, ok := obj.Obj().(*apiobjects.Cluster)
		if ok && clusterorig != nil {
			if clusterorig.DeferredResponses != nil {
				for k := range clusterorig.DeferredResponses {
					if k == typ {
						delete(clusterorig.DeferredResponses, k)
					}
				}
			}
			clustera := apiobjects.SerWrapCluster(cluster)
			err = obj.Rewrap(clustera)
			if err != nil {
				return fmt.Errorf("error rewrapping object (%s): %v", key, err), false
			}
		}
		return err, false
	}))
	mutators = append(mutators, common.OptionOrCreate())
	err = c.storage.MutateObjects(mutators...)
	if err != nil {
		err = log.WrapAndLogError("error updating cluster (closeDeferredRespForClusterByType): %w", err)
	}
	return err
}

// update the cluster object in storage
// if req is not nil, then it is a request to update the cluster
// then the request will checked for pending deferred API requests (ApiReqStatus objects)
// and if there are any, they will be added to the cluster. And if the cluster already has any they will be updated
// to the req also. This sync will allow the caller to complete any API requests that are now done
func (c *Controller) updateCluster(cluster *apiobjects.Cluster, req *CtlRequest) error {

	log.Debugf("updateCluster")
	mutators := make([]func(*common.StoreOpts), 0)
	mutators = append(mutators, common.Mutate(c.hostsIndexBaseKey+"/"+cluster.Uuid, func(key string, obj *common.Unwrappable) (err error, dodel bool) {
		err = obj.Unwrap()
		if err != nil {
			return fmt.Errorf("error unwrapping object (%s): %v", key, err), false
		}
		if req != nil {
			// make sure the cluster object we are going to store has the deferred API response IDs
			// that are in the request
			for k, list := range req.DeferredResponses {
				if cluster.DeferredResponses == nil {
					cluster.DeferredResponses = make(map[string]*apiobjects.DeferredResponseList)
				}
				if cluster.DeferredResponses[k] == nil {
					cluster.DeferredResponses[k] = &apiobjects.DeferredResponseList{}
				}
				for uuid, resp := range list {
					if cluster.DeferredResponses[k].ApiReqStatusUuids == nil {
						cluster.DeferredResponses[k].ApiReqStatusUuids = make(map[string]*apiobjects.DeferredReqOpts)
					}
					cluster.DeferredResponses[k].ApiReqStatusUuids[uuid] = proto.Clone(resp).(*apiobjects.DeferredReqOpts)
				}
			}
			clusterorig, ok := obj.Obj().(*apiobjects.Cluster)
			if ok && clusterorig != nil {
				for k, list := range clusterorig.DeferredResponses {
					// if the current cluster in storage has deferred API response IDs
					// then we need to add them to the request and make sure they are in the cluster
					// object we store
					if cluster.DeferredResponses == nil {
						cluster.DeferredResponses = make(map[string]*apiobjects.DeferredResponseList)
					}
					if cluster.DeferredResponses[k] == nil {
						cluster.DeferredResponses[k] = &apiobjects.DeferredResponseList{}
					}
					for uuid, opts := range list.ApiReqStatusUuids {
						if cluster.DeferredResponses[k].ApiReqStatusUuids == nil {
							cluster.DeferredResponses[k].ApiReqStatusUuids = make(map[string]*apiobjects.DeferredReqOpts)
						}
						cluster.DeferredResponses[k].ApiReqStatusUuids[uuid] = proto.Clone(opts).(*apiobjects.DeferredReqOpts)
					}
					if req.DeferredResponses == nil {
						req.DeferredResponses = make(map[string]CtlDeferredReqList)
					}
					if req.DeferredResponses[k] == nil {
						req.DeferredResponses[k] = CtlDeferredReqList{}
					}
					for uuid, opts := range list.ApiReqStatusUuids {
						req.DeferredResponses[k][uuid] = proto.Clone(opts).(*apiobjects.DeferredReqOpts)
					}
				}
			}
		}
		clustera := apiobjects.SerWrapCluster(cluster)
		err = obj.Rewrap(clustera)
		if err != nil {
			return fmt.Errorf("error rewrapping object (%s): %v", key, err), false
		}
		return err, false
	}))
	mutators = append(mutators, common.OptionOrCreate())
	err := c.storage.MutateObjects(mutators...)
	if err != nil {
		err = log.WrapAndLogError("error updating cluster: %w", err)
		return err
	}
	return nil
}

// updates the cluster object with one or more virtual clusters in a single transaction
func (c *Controller) updateClusterWithVC(cluster *apiobjects.Cluster, vcs []*apiobjects.VC) error {
	log.Debugf("ClusterController: updateClusterWithVC")

	// this makes use of MutateObjects() to update the cluster object with the virtual cluster objects in a single transaction

	mutators := make([]func(*common.StoreOpts), 0)
	// this creates an update mutators for each vc
	for _, vc := range vcs {
		//		vca = append(vca, apiobjects.SerWrapVC(vc))
		mutators = append(mutators, common.Mutate(c.vcIndexBaseKey+"/"+vc.Uuid, func(key string, obj *common.Unwrappable) (err error, dodel bool) {
			err = obj.Unwrap()
			if err != nil {
				return fmt.Errorf("error unwrapping object (%s): %v", key, err), false
			}
			vca := apiobjects.SerWrapVC(vc)
			err = obj.Rewrap(vca)
			if err != nil {
				return fmt.Errorf("error rewrapping object (%s): %v", key, err), false
			}
			return
		}))
	}

	mutators = append(mutators, common.Mutate(c.hostsIndexBaseKey+"/"+cluster.Uuid, func(key string, obj *common.Unwrappable) (err error, dodel bool) {
		err = obj.Unwrap()
		if err != nil {
			return fmt.Errorf("error unwrapping object (%s): %v", key, err), false
		}
		clustera := apiobjects.SerWrapCluster(cluster)
		err = obj.Rewrap(clustera)
		if err != nil {
			return fmt.Errorf("error rewrapping object (%s): %v", key, err), false
		}
		return err, false
	}))
	mutators = append(mutators, common.OptionOrCreate())
	err := c.storage.MutateObjects(mutators...)
	if err != nil {
		err = log.WrapAndLogError("error updating cluster with vcs: %w", err)
		return err
	}
	return nil
}

func (c *Controller) deleteVCFromCluster(cluster *apiobjects.Cluster, vc *apiobjects.VC) error {
	log.Debugf("ClusterController: deleteVCFromCluster")

	err := apiobjects.MarkVcAsDeleted(cluster.Uuid, vc.Name)
	if err != nil {
		log.Errorf("error marking vc as deleted: %v", err)
	}

	// delete the VC from the cluster
	mutators := make([]func(*common.StoreOpts), 0)
	mutators = append(mutators, common.Mutate(c.vcIndexBaseKey+"/"+vc.Uuid, func(key string, obj *common.Unwrappable) (err error, dodel bool) {
		return nil, true
	}))
	mutators = append(mutators, common.Mutate(c.hostsIndexBaseKey+"/"+cluster.Uuid, func(key string, obj *common.Unwrappable) (err error, dodel bool) {
		err = obj.Unwrap()
		if err != nil {
			return fmt.Errorf("error unwrapping object (%s): %v", key, err), false
		}
		clustera := apiobjects.SerWrapCluster(cluster)
		err = obj.Rewrap(clustera)
		if err != nil {
			return fmt.Errorf("error rewrapping object (%s): %v", key, err), false
		}
		return err, false
	}))

	err = c.storage.MutateObjects(mutators...)
	if err != nil {
		err = log.WrapAndLogError("error deleting vc from cluster: %w", err)
		return err
	}
	return nil
}

func (c *Controller) worker(id int) {
	for {
		log.Debugf("worker (%d): top of loop", id)
		select {
		case <-c.stopCh:
			return
		case req := <-c.queue:
			log.Debugf("worker: got request: %+v", req)
			// do the work
			if req.Type == RECONCILE_CLUSTER {
				log.Debugf("worker: reconciling cluster: %s", req.ClusterId)
				if req.ClusterId == "" {
					log.Debugf("worker: no cluster id provided - skipping reconcile")
				} else {
					if !c.tryLockCluster(req.ClusterId) {
						log.Debugf("worker (%d): cluster %s already being reconciled by another worker, skipping", id, req.ClusterId)
						continue
					}
					err := c.reconcileCluster(req)
					c.unlockCluster(req.ClusterId)
					if err != nil {
						log.Errorf("worker: error reconciling cluster: %v", err)
					}
				}
			}
			if req.Type == RECONCILE_ALL_CLUSTERS {
				log.Debugf("worker: reconciling all clusters")
				err := c.reconcileAllClusters(req)
				if err != nil {
					log.Errorf("worker: error reconciling all clusters: %v", err)
				}
			}
			if req.Type == CREATE_VC {
				log.Debugf("worker: create vc")
				err := c.createVC(req)
				if err != nil {
					log.Errorf("worker: error creating vc: %v", err)
				}
			}
			if req.Type == DELETE_VC {
				log.Debugf("worker: delete vc")
				err := c.deleteVC(req)
				if err != nil {
					log.Errorf("worker: error deleting vc: %v", err)
				}
			}
			if req.Type == K8S_TRACK_ONE_VC {
				log.Debugf("worker: check deployments in VC")
				err := c.checkK8sObjectsInVC(req.ClusterId, req.VcName)
				if err != nil {
					log.Errorf("worker: error checking deployments in VC: %v", err)
				}
			}
			if req.Type == K8S_TRACK_ALL_VC {
				log.Errorf("K8S_TRACK_ALL_VC not implemented")
			}
		}
	}
}

func (c *Controller) reconcileAllClusters(req *CtlRequest) (err error) {
	log.Debugf("Cluster Controller: reconcileAllClusters")

	// get all clusters
	all, err := c.storage.GetKeys(c.hostsIndexBaseKey + "/")
	if err != nil {
		log.Errorf("Cluster Controller: error getting all clusters: %v", err)
		return fmt.Errorf("error getting all clusters: %v", err)
	}
	for _, clusterid := range all {
		// enqueue a RECONCILE_CLUSTER request
		req := &CtlRequest{
			Type:        RECONCILE_CLUSTER,
			ClusterId:   clusterid,
			ClusterName: "",
		}
		_ = c.Submit(req)
	}
	return nil
}

func (c *Controller) timers() {
	// send RECONCILE_CLUSTER requests every X seconds
	ticker := time.NewTicker(tunables.GetClusterControllerReconcileTimer())
	for {
		select {
		case <-ticker.C:
			log.Debugf("Cluster Controller: ticker")
			// enqueue a RECONCILE_CLUSTER request
			req := &CtlRequest{
				Type:        RECONCILE_ALL_CLUSTERS,
				ClusterId:   "",
				ClusterName: "",
			}
			_ = c.Submit(req)
		case <-c.stopCh:
			log.Debugf("Cluster Controller: stopCh")
		}
	}
}

func (c *Controller) Run(workers int) (err error) {
	log.Debugf("Cluster Controller: Run")

	for i := 0; i < workers; i++ {
		go c.worker(i)
	}
	go c.timers()

	// start the informer
	// informer := NewInformer(c.hostsIndexBaseKey, c.etcdclient, c.debugLevel)
	// informer.AddCallback(c.jwtFactory)
	// informer.Run(ctx, workers)

	return nil
}

func (c *Controller) Submit(req *CtlRequest) (err error) {
	select {
	case c.queue <- req:
		log.Debugf("Cluster Controller: Submit(req: %+v) - enqueued", req)
	default:
		log.Errorf("Cluster Controller: Submit(req: %+v) - queue is full", req)
		req.Errorf("queue is full")
		return fmt.Errorf("queue is full")
	}

	return
}

func (c *Controller) Enqueue(obj interface{}) (err error) {
	// enqueue the cluster
	req, ok := obj.(*CtlRequest)
	if !ok {
		log.Errorf("error casting object to CtlRequest")
		return fmt.Errorf("error casting object to CtlRequest")
	}
	return c.Submit(req)
}

func (c *Controller) Shutdown() {
	close(c.stopCh)
}
