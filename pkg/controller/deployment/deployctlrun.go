// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package vc

import (
	"fmt"
	"strings"
	"sync"
	"time"

	loglib "github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	apispec "github.com/myriplane/pkg/apispec/v1/metadeployment"
	tunables "github.com/myriplane/pkg/apitunables/v1"
	ctltools "github.com/myriplane/pkg/controller/tools"
	"github.com/myriplane/pkg/queue/apireq"
	"github.com/myriplane/pkg/store/common"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/tools/clientcmd"
)

type CtlDeferredReqList map[string]struct{}

type CtlRequest struct {
	Type int
	// uses either ID or name
	ClusterId        string
	ClusterName      string
	MetaDeploymentId string
	// uses either ID or name
	VCId   string
	VCName string
	Opts   *ReconcileOpts
	// original request object - if provided, to get other fields from the request
	OrigRequest interface{}
	// optional on-going transcript of the request
	// transcript *apiobjects.TranscriptAdapter
	// maps 'well known deferred response type' (defined in apiobjects/cluster.go) to
	DeferredResponses map[string]CtlDeferredReqList
}

func (req *CtlRequest) TeeTranscriptWith(printers ...apiobjects.TranscriptPrinter) *apiobjects.TranscriptPrinterTee {
	printers = append(printers, req)
	return apiobjects.NewTranscriptPrinterTee(printers...)
}

// helper function to complete a deferred response by type
func (req *CtlRequest) CompleteDeferredResponseByType(typ string, status uint32, errinfo string, data string, dataobj proto.Message) {
	if req.DeferredResponses == nil {
		req.DeferredResponses = make(map[string]CtlDeferredReqList)
	}
	if req.DeferredResponses[typ] != nil {
		for uuid := range req.DeferredResponses[typ] {
			_ = apireq.GetAPIQueue().CompleteApiRequest(uuid, status, errinfo, data, dataobj)
		}
	}
}

func (req *CtlRequest) AddError(typ string, errinfo ...string) {
	if req.DeferredResponses == nil {
		req.DeferredResponses = make(map[string]CtlDeferredReqList)
	}
	if req.DeferredResponses[typ] != nil {
		for uuid := range req.DeferredResponses[typ] {
			_ = apireq.GetAPIQueue().AddErrorsToRequest(uuid, errinfo...)
		}
	}
}

func (req *CtlRequest) AddDeferredResponse(uuid string, typ string) {
	if req.DeferredResponses == nil {
		req.DeferredResponses = make(map[string]CtlDeferredReqList)
	}
	if req.DeferredResponses[typ] == nil {
		req.DeferredResponses[typ] = make(CtlDeferredReqList)
	}
	req.DeferredResponses[typ][uuid] = struct{}{}
}

// convenience function to print to the transcript of any deferred API request(s)
// associated with this CtlRequest
func (req *CtlRequest) Errorf(format string, args ...interface{}) {
	for _, resp := range req.DeferredResponses {
		for uuid := range resp {
			apireq.GetAPIQueue().GetResponseAlways(uuid).Transcript().Errorf(format, args...)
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
			apireq.GetAPIQueue().GetResponseAlways(uuid).SetDebugLevel(level)
		}
	}
}

var log *loglib.TaggedLogger

func init() {
	log = loglib.GetTaggedLogger("MDCTRL", "MetaDeployment Controller")
}

type Controller struct {
	// the storage driver
	storage        common.Storage
	clusterBaseKey string
	// the base key for the cluster index
	virtualClusterBaseKey string
	// the debug level
	debugLevel int

	queue  chan *CtlRequest
	stopCh chan struct{}

	// Request deduplication for async operations
	pendingReconciles map[string]bool
	needsReReconcile  map[string]*ReconcileOpts
	reconcileMutex    sync.Mutex

	// vcCache *utils.InMemCache // unused
}

type ReconcileOpts struct {
	Force bool
}

const (
	MAX_QUEUE_SIZE        = 20
	CHECK_DEPLOYMENT      = 1
	RECONCILE_ALL_DEPLOYS = 2
	GET_PODS              = 3
)

var globalController *Controller

func Ctl() *Controller {
	return globalController
}

func SetupController(storage common.Storage, clusterBaseKey string, virtualClusterBaseKey string, debuglevel int) error {
	if storage == nil {
		return fmt.Errorf("storage is nil")
	}
	if virtualClusterBaseKey == "" {
		return fmt.Errorf("virtualClusterBaseKey is empty")
	}
	globalController = &Controller{
		storage:               storage,
		clusterBaseKey:        clusterBaseKey,
		virtualClusterBaseKey: virtualClusterBaseKey,
		debugLevel:            debuglevel,
		queue:                 make(chan *CtlRequest, 50),
		stopCh:                make(chan struct{}),
		pendingReconciles:     make(map[string]bool),
		needsReReconcile:      make(map[string]*ReconcileOpts),
	}

	return nil
}

func (c *Controller) Run(workers int) (err error) {
	log.Debugf(" Run")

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

func (c *Controller) Shutdown() {
	close(c.stopCh)
}

func (c *Controller) worker(id int) {
	for {
		log.Debugf(" worker (%d): top of loop", id)
		select {
		case <-c.stopCh:
			log.Debugf(" worker: exit")
			return
		case req := <-c.queue:
			log.Debugf(" worker: got request: %+v", req)
			// do the work
			if req.Type == CHECK_DEPLOYMENT {
				log.Debugf(" worker: reconciling MetaDeployment: %s", req.ClusterId)
				err := c.reconcileSingleMD(req)
				if err != nil {
					log.Errorf(" worker: error reconciling virtual cluster: %v", err)
				}
				c.reconcileMutex.Lock()
				delete(c.pendingReconciles, req.MetaDeploymentId)
				reReconcileOpts, needsReReconcile := c.needsReReconcile[req.MetaDeploymentId]
				if needsReReconcile {
					delete(c.needsReReconcile, req.MetaDeploymentId)
				}
				c.reconcileMutex.Unlock()

				if needsReReconcile {
					log.Debugf(" worker: re-reconciliation requested for %s, queuing", req.MetaDeploymentId)
					c.RequestMDCheck(req.MetaDeploymentId, apiobjects.MD_DEFERRED_RESPONSE_PATCH_MD, "", reReconcileOpts)
				}
			}
			if req.Type == RECONCILE_ALL_DEPLOYS {
				log.Debugf(" worker: reconciling all meta deployments")
				err := c.reconcileAllMetaDeployments(req)
				if err != nil {
					log.Errorf(" worker: error reconciling all meta deployments: %v", err)
				}
			}
			if req.Type == GET_PODS {
				log.Debugf(" worker: getting pods")
				pods, err := c.getPods(req)
				if err != nil {
					log.Errorf(" worker: error getting pods: %v", err)
					req.CompleteDeferredResponseByType(apiobjects.MD_DEFERRED_RESPONSE_GET_PODS,
						apireq.FAILED, fmt.Sprintf("error getting pods: %v", err), "", nil)
				} else {
					// Serialize pods to protobuf format
					podsData := &apispec.GetPodsResponseData{}
					podsData.Pods = pods
					if len(pods) > 0 {
						// Serialize the data - in a real implementation, we'd use proper serialization
						log.Debugf("GET_PODS: %d pods found: ", len(pods))
					}
					req.CompleteDeferredResponseByType(apiobjects.MD_DEFERRED_RESPONSE_GET_PODS,
						apireq.SUCCESS, "", "", podsData)
				}
			}
		}
	}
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
				Type:        RECONCILE_ALL_DEPLOYS,
				ClusterId:   "",
				ClusterName: "",
			}
			_ = c.Submit(req)
		case <-c.stopCh:
			log.Debugf("Cluster Controller: stopCh")
		}
	}
}

func (c *Controller) Submit(req *CtlRequest) (err error) {
	log.Debugf("Cluster Controller: Submit(req)")
	c.queue <- req
	return
}

// defResponseId is the deferred response ID - if none just use ""
// typ is the deferred response type
func (c *Controller) RequestMDCheck(mdglobalid string, typ string, defresponseid string, opts *ReconcileOpts) {
	log.Debugf(" RequestMDCheck %s", mdglobalid)

	// Check if reconciliation is already pending (deduplication)
	c.reconcileMutex.Lock()
	if c.pendingReconciles[mdglobalid] {

		log.Debugf(" RequestMDCheck: reconciliation already pending for %s, marking for re-reconciliation", mdglobalid)
		c.needsReReconcile[mdglobalid] = opts
		c.reconcileMutex.Unlock()
		return
	}
	c.pendingReconciles[mdglobalid] = true
	c.reconcileMutex.Unlock()

	req := &CtlRequest{
		Type:             CHECK_DEPLOYMENT,
		MetaDeploymentId: mdglobalid,
		Opts:             opts,
	}
	req.AddDeferredResponse(defresponseid, typ)
	c.queue <- req
	log.Debugf(" RequestMDCheck: queued reconciliation request for %s", mdglobalid)
}

// Situation: I have a MetaDeployment that may have changed or may be new
// I need to reconcile it with the virtual clusters...
func (c *Controller) reconcileSingleMD(req *CtlRequest) (err error) {
	log.Debugf(" reconcileSingleMD")
	// look up the MetaDeployment by ID
	md, err := apiobjects.LookupMetaDeploymentByGlobalId(req.MetaDeploymentId)
	if err != nil {
		req.Errorf(" error getting MetaDeployment (%s): %v", req.MetaDeploymentId, err)
		req.CompleteDeferredResponseByType(apiobjects.MD_DEFERRED_RESPONSE_PATCH_MD,
			apireq.FAILED, fmt.Sprintf("error getting MetaDeployment (%s): %v", req.MetaDeploymentId, err), "", nil)
		log.Errorf(" error getting MetaDeployment (%s): %v", req.MetaDeploymentId, err)
		return fmt.Errorf("error getting MetaDeployment (%s): %v", req.MetaDeploymentId, err)
	}
	if md == nil {
		log.Debugf(" reconcileSingleMD: MetaDeployment (%s) not found - already deleted, nothing to do", req.MetaDeploymentId)
		req.CompleteDeferredResponseByType(apiobjects.MD_DEFERRED_RESPONSE_PATCH_MD,
			apireq.SUCCESS, "MetaDeployment already deleted", "", nil)
		return nil
	}
	var markedForDeletion bool
	var doDelete bool
	if md.Status == apiobjects.METADEPLOYMENT_STATUS_DELETE_PENDING {
		req.Printf("MD is marked for deletion")
		//		reconcileMDDeletionForVC(md, vc)
		markedForDeletion = true
		defer func() {
			if doDelete {
				log.Debugf(" reconcileSingleMD: deleting MetaDeployment: %s", req.MetaDeploymentId)
				err = apiobjects.DeleteMetaDeploymentObject(md)
				if err != nil {
					log.Errorf(" reconcileSingleMD: error mutating MetaDeployment: %v", err)
				}
			}
		}()
	}
	log.Debugf(" reconcileSingleMD: [step 1] found MetaDeployment: %s", req.MetaDeploymentId)
	if !markedForDeletion {
		_ = apiobjects.MutateExistingMetaDeployment(md, func(k string, to *apiobjects.MetaDeployment) error {
			if to.Status != apiobjects.METADEPLOYMENT_STATUS_DELETE_PENDING {
				to.Status = apiobjects.METADEPLOYMENT_STATUS_PENDING
			}
			return nil
		})
	}
	tenant, err := apiobjects.LookupTenantByUUID(md.TenantUuid)
	if err != nil {
		log.Errorf("error getting tenant: %v", err)
		return fmt.Errorf("error getting tenant: %v", err)
	}
	req.Printf("tenant Name %s found", tenant.Name)
	log.Debugf(" reconcileSingleMD: [step 2] found tenant: %s", tenant.Name)
	// loop through each virtual cluster the tenant has access to
	errs := make([]string, 0)
	// Track clusters and virtual clusters that were actually deployed on
	deployedClusters := make(map[string]*apiobjects.Cluster)
	deployedVirtualClusters := make(map[string]*apiobjects.VC)
	// Track if any VC still has deployments that need deletion (for async approach)
	anyPendingDeletions := false

	for _, vc := range tenant.VirtualClusters {
		req.Printf("tenant %s has virtual cluster %s", tenant.Name, vc.Name)
		log.Debugf("tenant %s has virtual cluster %s", tenant.Name, vc.Name)
		// look up the virtual cluster by name
		vcobj, err := apiobjects.LookupVirtualClusterByGlobalName(vc.ClusterUuid, vc.Name)
		if err != nil {
			req.CompleteDeferredResponseByType(apiobjects.MD_DEFERRED_RESPONSE_PATCH_MD,
				apireq.FAILED, fmt.Sprintf("error getting virtual cluster (%s): %v", vc.Name, err), "", nil)
			log.Errorf("error getting virtual cluster (%s): %v", vc.Name, err)
			continue
		}
		if vcobj == nil {
			req.CompleteDeferredResponseByType(apiobjects.MD_DEFERRED_RESPONSE_PATCH_MD,
				apireq.FAILED, fmt.Sprintf("error getting virtual cluster (%s): not found", vc.Name), "", nil)
			log.Errorf("error getting virtual cluster (%s): not found", vc.Name)
			continue
		}
		req.Printf("found virtual cluster: %s in cluster %s (%s)", vcobj.Name, vc.ClusterName, vc.ClusterUuid)
		log.Debugf(" reconcileSingleMD: [step 3] found virtual cluster: %s", vcobj.Name)
		if markedForDeletion {
			log.Debugf(" reconcileSingleMD: [step 3] marked for deletion -> checking VC %s", vcobj.Name)

			vcHasPendingDeletions := false
			vcHasPermanentFailures := false

			const maxReconciliationAttempts = 5

			for _, k8sdep := range md.Deployments {
				vck8sdepkey := apiobjects.MetaDeploymentAndSubK8sCompositeKey(md.Name, k8sdep.Name)
				if vcDep, exists := vcobj.Deployments[vck8sdepkey]; exists {

					if vcDep.Status == apiobjects.STATUS_DELETION_FAILED && vcDep.Retries >= maxReconciliationAttempts {
						log.Errorf(" reconcileSingleMD: deployment %s deletion permanently failed in VC %s (attempts: %d)",
							k8sdep.Name, vcobj.Name, vcDep.Retries)
						vcHasPermanentFailures = true
						anyPendingDeletions = true
						errs = append(errs, fmt.Sprintf("deployment %s deletion failed after %d reconciliation attempts in VC %s",
							k8sdep.Name, vcDep.Retries, vcobj.Name))
					} else {
						log.Debugf(" reconcileSingleMD: deployment %s still exists in VC %s (status: %d, attempts: %d/%d)",
							k8sdep.Name, vcobj.Name, vcDep.Status, vcDep.Retries, maxReconciliationAttempts)
						vcHasPendingDeletions = true
						anyPendingDeletions = true
					}
				}
			}

			if vcHasPermanentFailures {
				log.Errorf(" reconcileSingleMD: VC %s has permanent deletion failures after %d attempts", vcobj.Name, maxReconciliationAttempts)
				req.Printf("deletion failed permanently for VC %s after %d attempts - manual intervention required", vcobj.Name, maxReconciliationAttempts)
			} else if vcHasPendingDeletions {
				// Deployments still exist - increment retry counter and launch async deletion
				log.Debugf(" reconcileSingleMD: launching async deletion for VC %s", vcobj.Name)
				req.Printf("starting async deletion for VC %s", vcobj.Name)

				for _, k8sdep := range md.Deployments {
					vck8sdepkey := apiobjects.MetaDeploymentAndSubK8sCompositeKey(md.Name, k8sdep.Name)
					if _, exists := vcobj.Deployments[vck8sdepkey]; exists {
						err := apiobjects.MutateExistingVCObject(vcobj, func(k string, vc *apiobjects.VC) error {
							if vc.Deployments[vck8sdepkey] != nil {
								vc.Deployments[vck8sdepkey].Retries++
								log.Debugf(" reconcileSingleMD: incremented retry count for %s to %d", k8sdep.Name, vc.Deployments[vck8sdepkey].Retries)
							}
							return nil
						})
						if err != nil {
							log.Errorf("error incrementing retry counter: %v", err)
						}
					}
				}

				err = c.reconcileMDDeletionForVCAsync(md, vcobj, vc, req)
				if err != nil {
					log.Errorf("error launching async deletion for VC %s: %v", vcobj.Name, err)
					errs = append(errs, fmt.Sprintf("VC %s: %v", vcobj.Name, err))
				}
			} else {
				log.Debugf(" reconcileSingleMD: VC %s already clean, no deployments to delete", vcobj.Name)
				req.Printf("VC %s has no deployments to delete", vcobj.Name)
			}
		} else {
			deploymentOccurred, err := c.reconcileMetaDeploymentForVC(md, vcobj, vc, req)
			if err != nil {
				log.Errorf("error reconciling MetaDeployment: %v", err)
				err = fmt.Errorf("error reconciling MetaDeployment: %v", err)
				errs = append(errs, fmt.Sprintf("%v", err))
			} else if deploymentOccurred {
				// Track successful deployments - only when deployments actually occurred
				// Look up the cluster for this virtual cluster
				cluster, err := apiobjects.LookupClusterByUUID(vc.ClusterUuid)
				if err == nil && cluster != nil {
					deployedClusters[cluster.Uuid] = cluster
				}
				deployedVirtualClusters[vcobj.Uuid] = vcobj
			}
		}
	}

	if markedForDeletion {
		if anyPendingDeletions {
			if len(errs) > 0 {
				log.Errorf(" reconcileSingleMD: deletion failed permanently: %v", errs)
				req.AddError(apiobjects.MD_DEFERRED_RESPONSE_PATCH_MD, errs...)
				req.CompleteDeferredResponseByType(apiobjects.MD_DEFERRED_RESPONSE_PATCH_MD,
					apireq.FAILED, "deletion failed after maximum attempts - manual intervention required", "", nil)

				_ = apiobjects.MutateExistingMetaDeployment(md, func(k string, to *apiobjects.MetaDeployment) error {
					to.Status = apiobjects.METADEPLOYMENT_STATUS_FAILED
					return nil
				})
				return fmt.Errorf("deletion failed after multiple attempts: %v", errs)
			} else {
				// Normal case - deletions in progress, will retry automatically
				log.Debugf(" reconcileSingleMD: still have pending deletions, not deleting MD yet")
				req.Printf("deletion in progress - will check again automatically...")
				req.CompleteDeferredResponseByType(apiobjects.MD_DEFERRED_RESPONSE_PATCH_MD,
					apireq.SUCCESS, "deletion in progress", "", nil)
				return nil
			}
		} else if len(errs) > 0 {
			// Errors but no pending deletions (shouldn't happen, but handle it)
			log.Errorf(" reconcileSingleMD: errors during deletion: %v", errs)
			req.AddError(apiobjects.MD_DEFERRED_RESPONSE_PATCH_MD, errs...)
			req.CompleteDeferredResponseByType(apiobjects.MD_DEFERRED_RESPONSE_PATCH_MD,
				apireq.FAILED, "deletion completed with errors", "", nil)
		} else {
			// Success - all deployments removed
			doDelete = true
			log.Debugf(" reconcileSingleMD: all deletions complete, marking MD for final deletion")
			req.Printf("all deployments removed from all virtual clusters - deleting MD")
		}
	}

	// Populate the MetaDeployment with the clusters and virtual clusters that were actually deployed on
	if len(deployedClusters) > 0 || len(deployedVirtualClusters) > 0 {
		clustersList := make([]*apiobjects.Cluster, 0, len(deployedClusters))
		for _, cluster := range deployedClusters {
			clustersList = append(clustersList, cluster)
		}

		vcsList := make([]*apiobjects.VC, 0, len(deployedVirtualClusters))
		for _, vc := range deployedVirtualClusters {
			vcsList = append(vcsList, vc)
		}

		err := apiobjects.PopulateDeployedClustersAndVirtualClusters(md, clustersList, vcsList)
		if err != nil {
			log.Errorf("error populating deployed clusters and virtual clusters for MetaDeployment %s: %v", md.Uuid, err)
		} else {
			// Persist the changes to the MetaDeployment in storage
			persistErr := apiobjects.MutateExistingMetaDeployment(md, func(k string, to *apiobjects.MetaDeployment) error {
				to.Clusters = md.Clusters
				to.VirtualClusters = md.VirtualClusters
				return nil
			})
			if persistErr != nil {
				log.Errorf("error persisting deployed clusters/VCs for MetaDeployment %s: %v", md.Uuid, persistErr)
			}
		}
	}
	if len(errs) > 0 {
		req.AddError(apiobjects.MD_DEFERRED_RESPONSE_PATCH_MD, errs...)
		req.CompleteDeferredResponseByType(apiobjects.MD_DEFERRED_RESPONSE_PATCH_MD,
			apireq.FAILED, "errors in patching", "", nil)
		_ = apiobjects.MutateExistingMetaDeployment(md, func(k string, to *apiobjects.MetaDeployment) error {
			if to.Status != apiobjects.METADEPLOYMENT_STATUS_DELETE_PENDING {
				to.Status = apiobjects.METADEPLOYMENT_STATUS_FAILED
			}
			return nil
		})
	} else {

		req.CompleteDeferredResponseByType(apiobjects.MD_DEFERRED_RESPONSE_PATCH_MD,
			apireq.SUCCESS, "", "", nil)
		_ = apiobjects.MutateExistingMetaDeployment(md, func(k string, to *apiobjects.MetaDeployment) error {
			if to.Status != apiobjects.METADEPLOYMENT_STATUS_DELETE_PENDING {
				to.Status = apiobjects.ComputeMetaDeploymentStatusFromChildren(to)
			}
			return nil
		})

	}

	log.Debugf(" done reconciling MetaDeployment: %s", req.MetaDeploymentId)

	return nil
}

var mutexReconcileAllMD sync.Mutex

func (c *Controller) reconcileAllMetaDeployments(req *CtlRequest) (err error) {
	log.Debugf(" reconcileAllMetaDeployments ENTER")
	locked := mutexReconcileAllMD.TryLock()
	if !locked {
		log.Debugf(" reconcileAllMetaDeployments EXIT: already running")
		return
	}
	defer func() {
		log.Debugf(" reconcileAllMetaDeployments EXIT")
		if locked {
			mutexReconcileAllMD.Unlock()
		}
	}()

	// // get all meta deployments
	// all, err := c.storage.GetObjects(c.metaDeploymentsBaseKey+"/", common.OptionDebuglevel(c.debugLevel))
	// if err != nil {
	// 	log.Errorf(" error getting all meta deployments: %v", err)
	// 	return fmt.Errorf("error getting all meta deployments: %v", err)
	// }
	//
	all, err := apiobjects.ListMetaDeployments(nil)
	if err != nil {
		log.Errorf(" error getting all meta deployments: %v", err)
		return fmt.Errorf("error getting allC meta deployments: %v", err)
	}
	for _, md := range all {
		log.Debugf(" reconcileAllMetaDeployments: found meta deployment %s >>>", md.Uuid)
		err = c.reconcileSingleMD(&CtlRequest{
			Type:             CHECK_DEPLOYMENT,
			MetaDeploymentId: md.Uuid,
		})
		log.Debugf(" reconcileAllMetaDeployments: <<< done reconciling meta deployment %s", md.Uuid)
		if err != nil {
			log.Errorf(" error checking for meta deployment (from reconcileAllMetaDeployments): %v", err)
		}
		// enqueue a CHECK_RECONCILIATION request
		// req := &CtlRequest{
		// 	Type:             CHECK_DEPLOYMENT,
		// 	MetaDeploymentId: md.Uuid,
		// 	//			MetaDeploymentName:
		// }
		// c.Submit(req)
	}
	return nil
}

func containsNameId(slice []*apiobjects.ClusterId, str string) bool {
	for _, item := range slice {
		if item.Name == str {
			return true
		}
	}
	for _, item := range slice {
		if item.Uuid == str {
			return true
		}
	}
	return false
}

func (c *Controller) reconcileMDDeletionForVCAsync(md *apiobjects.MetaDeployment, vc *apiobjects.VC, vcid *apiobjects.VCId, req *CtlRequest) (err error) {
	log.Debugf(" reconcileMDDeletionForVCAsync: processing VC %s", vc.Name)

	deletionCount := 0

	for _, k8sdep := range md.Deployments {
		req.Printf("delete MetaDeployment %s on VC %s", md.Name, vc.Name)
		log.Debugf(" reconcileMDDeletionForVCAsync [step 1]: delete MetaDeployment %s on VC %s", md.Name, vc.Name)
		vck8sdepkey := apiobjects.MetaDeploymentAndSubK8sCompositeKey(md.Name, k8sdep.Name)
		_, ok := vc.Deployments[vck8sdepkey]
		if ok {
			deletionCount++
			req.Printf("found existing k8s deployment %s - launching async deletion", k8sdep.Name)
			log.Debugf(" reconcileMDDeletionForVCAsync [step 2]: deleting %s from VC %s", k8sdep.Name, vc.Name)

			go func(k8sdep *apiobjects.K8SDeployment, vc *apiobjects.VC, md *apiobjects.MetaDeployment, req *CtlRequest, depName string, mdUuid string) {
				log.Debugf(" async goroutine START: deleting %s", depName)

				err := doStepDeleteVCK8sDeployment(vc, k8sdep, md, req)
				if err != nil {
					log.Errorf(" async goroutine FAILED: %s - error: %v", depName, err)
				} else {
					log.Debugf(" async goroutine SUCCESS: deleted %s", depName)
				}

				log.Debugf(" async goroutine: triggering re-reconciliation for MD %s", mdUuid)

				// Request another reconciliation cycle
				// The next cycle will detect that deployments are gone and delete the MD
				opts := &ReconcileOpts{
					Force: false,
				}
				c.RequestMDCheck(mdUuid, apiobjects.MD_DEFERRED_RESPONSE_PATCH_MD, "", opts)

				log.Debugf(" async goroutine EXIT: %s", depName)

			}(k8sdep, vc, md, req, k8sdep.Name, md.Uuid)

		} else {
			log.Debugf(" reconcileMDDeletionForVCAsync [step 2]: k8s deployment %s not found in VC, already deleted", k8sdep.Name)
		}
	}

	if deletionCount > 0 {
		log.Debugf(" reconcileMDDeletionForVCAsync: launched %d async deletions for VC %s", deletionCount, vc.Name)
		req.Printf("launched %d async deletions for VC %s", deletionCount, vc.Name)
	}

	return nil
}

const (
	unknown_deploy = 0
	yes_deploy     = 1
	no_deploy      = 2
)

// this is called to check if any action should be taken given a MetaDeployment and a VirtualCluster
// it does not necessarily mean that the MetaDeployment should be deployed on the VC
// Returns: (deploymentOccurred bool, err error)
func (c *Controller) reconcileMetaDeploymentForVC(md *apiobjects.MetaDeployment, vc *apiobjects.VC, vcid *apiobjects.VCId, req *CtlRequest) (deploymentOccurred bool, err error) {
	req.Debugf("reconcileMetaDeploymentForVC: %s %s %s.%s", md.Name, vc.Name, vcid.ClusterName, vcid.Name)
	// should this Meta deployment be deployed on this VC?
	shoulddeploy := unknown_deploy
	if md.Clusters != nil {
		if md.Clusters.DeployOn == "all" {
			shoulddeploy = yes_deploy
			//		nonames := strings.Split(md.Clusters.ByClusterNameExclude, ",")
			if containsNameId(md.Clusters.ClustersExclude, vcid.ClusterName) {
				req.Printf("MetaDeployment %s for VC %s - but excluded by ClusterNameExclude", md.Name, vc.Name)
				log.Debugf(" reconcileMetaDeploymentForVC [step 1]: MetaDeployment %s for VC %s - but excluded by ClusterNameExclude", md.Name, vc.Name)
				shoulddeploy = no_deploy
			}
		} else if md.Clusters.DeployOn != "" {
			// Handle single cluster name in deployOn field
			if md.Clusters.DeployOn == vcid.ClusterName {
				shoulddeploy = yes_deploy
				req.Printf("MetaDeployment %s for VC %s - matched by deployOn: %s", md.Name, vc.Name, md.Clusters.DeployOn)
				log.Debugf(" reconcileMetaDeploymentForVC [step 1]: MetaDeployment %s for VC %s - matched by deployOn: %s", md.Name, vc.Name, md.Clusters.DeployOn)
			} else {
				shoulddeploy = no_deploy
				req.Printf("MetaDeployment %s for VC %s - excluded by deployOn: %s (current cluster: %s)", md.Name, vc.Name, md.Clusters.DeployOn, vcid.ClusterName)
				log.Debugf(" reconcileMetaDeploymentForVC [step 1]: MetaDeployment %s for VC %s - excluded by deployOn: %s", md.Name, vc.Name, md.Clusters.DeployOn)
			}
		} else {
			//		names := strings.Split(md.Clusters.ByClusterName, ",")
			if containsNameId(md.Clusters.Clusters, vcid.ClusterName) {
				shoulddeploy = yes_deploy
			} else {
				// if cluster name is at all specified, and this VC's cluster is not in the list
				// then we should not deploy
				if len(md.Clusters.Clusters) > 0 {
					shoulddeploy = no_deploy
				}
			}
		}
	}

	if shoulddeploy == no_deploy {
		req.Debug2f("MetaDeployment %s for VC %s (cluster %s) - but excluded by 'clusterName' or 'byClusterNameExclude' fields", md.Name, vc.Name, vcid.ClusterName)
		log.Debugf(" reconcileMetaDeploymentForVC [step 1]: MetaDeployment %s for VC %s - but excluded by 'clusterName' or 'byClusterNameExclude' fields", md.Name, vc.Name)
		log.Debugf("  clusterName: <%v>   byClusterNameExclude: <%v>", md.Clusters.Clusters, md.Clusters.ClustersExclude)
	}

	if shoulddeploy != no_deploy {
		if md.VirtualClusters != nil {
			if md.VirtualClusters.PerCluster == "all" {
				//			nonames := strings.Split(md.VirtualClusters.ByVCNameExclude, ",")
				if containsNameId(md.VirtualClusters.VcsExclude, vc.Name) {
					shoulddeploy = no_deploy
				}
			} else {
				if len(md.VirtualClusters.Vcs) > 0 {
					foundvc := no_deploy
					//				names := strings.Split(md.VirtualClusters.ByVCName, ",")
					if containsNameId(md.VirtualClusters.Vcs, vc.Name) {
						foundvc = yes_deploy
					}
					// Only override shoulddeploy if we have a positive match
					// This preserves cluster filtering decisions when both clusterSpec and vcSpec are specified
					if foundvc == no_deploy {
						shoulddeploy = no_deploy
					}
					// If foundvc == yes_deploy, keep the existing shoulddeploy value (preserves cluster filtering)
				}
			}
		}
		if shoulddeploy == no_deploy {
			req.Debug2f("MetaDeployment %s for VC %s (cluster %s) - but excluded by 'virtualClusterName' or 'byVCNameExclude' fields (2)", md.Name, vc.Name, vcid.ClusterName)
			log.Debugf("reconcileMetaDeploymentForVC [step 1]: MetaDeployment %s for VC %s - but excluded by 'virtualClusterName' or 'byVCNameExclude' fields", md.Name, vc.Name)
			log.Debugf("  virtualClusterName: <%v>   byVCNameExclude: <%v>", md.VirtualClusters.Vcs, md.VirtualClusters.VcsExclude)
		}
	}

	switch shoulddeploy {
	case yes_deploy:
		req.Debugf("MetaDeployment %s for VC %s (cluster %s) - should deploy", md.Name, vc.Name, vcid.ClusterName)
		log.Debugf(" reconcileMetaDeploymentForVC [step 1]: should deploy MetaDeployment %s on VC %s", md.Name, vc.Name)
	case no_deploy:
		req.Debugf("MetaDeployment %s for VC %s (cluster %s) - should NOT deploy", md.Name, vc.Name, vcid.ClusterName)
		log.Debugf(" reconcileMetaDeploymentForVC [step 1]: should NOT deploy MetaDeployment %s on VC %s", md.Name, vc.Name)
	case unknown_deploy:
		req.Debugf("MetaDeployment %s for VC %s (cluster %s) - **still unknown** deployment status", md.Name, vc.Name, vcid.ClusterName)
		log.Debugf(" reconcileMetaDeploymentForVC [step 1]: **still unknown** deployment status for MetaDeployment %s on VC %s", md.Name, vc.Name)
	}
	forceit := false
	// each "deployment" is a K8sDeployment
	// which in turn has one or more TrackedK8SObj
	for depindex, k8sdep := range md.Deployments {
		shoulddeploythisdep := shoulddeploy
		if shoulddeploy == unknown_deploy {
			// if the MetaDeployment is unknown top most key for selection of VCs was not set
			// then by default we should not deploy this k8sdep
			shoulddeploythisdep = no_deploy
		}
		req.Printf("check for virtualCluster tag: VC %s Cluster %s / %s - for dep %s", vcid.Name, vcid.ClusterName, vcid.ClusterUuid, k8sdep.Name)

		found := false
		if k8sdep.VirtualClusters != nil {
			req.Debugf("check for virtualCluster tag: have VirtualClusters")
			for _, id := range k8sdep.VirtualClusters {
				req.Printf("check for virtualCluster tag: VC %s Cluster %s / %s - for dep %s", id.Name, id.ClusterName, id.ClusterUuid, k8sdep.Name)

				// For per-deployment targeting, we need BOTH cluster and VC name to match EXACTLY
				clusterMatches := false
				if id.ClusterName != "" && vcid.ClusterName != "" {
					clusterMatches = (id.ClusterName == vcid.ClusterName)
					req.Printf("  cluster match by name: %s == %s -> %t", id.ClusterName, vcid.ClusterName, clusterMatches)
				} else if id.ClusterUuid != "" && vcid.ClusterUuid != "" {
					clusterMatches = (id.ClusterUuid == vcid.ClusterUuid)
					req.Printf("  cluster match by uuid: %s == %s -> %t", id.ClusterUuid, vcid.ClusterUuid, clusterMatches)
				}

				vcNameMatches := (id.Name == vcid.Name)
				req.Printf("  vc name match: %s == %s -> %t", id.Name, vcid.Name, vcNameMatches)
				req.Printf("  final match decision: cluster=%t && vc=%t -> %t", clusterMatches, vcNameMatches, clusterMatches && vcNameMatches)

				if clusterMatches && vcNameMatches {
					req.Debugf("yes_deploy: VC specified by K8SDeployment on record for MD (%s). name: %s on %s.%s", depindex, k8sdep.Name, id.ClusterName, id.Name)
					log.Debugf(" reconcileMetaDeploymentForVC [step 1]: yes_deploy: VC specified by K8SDeployment on record for MD (%s). name: %s", depindex, k8sdep.Name)
					found = true
					break
				} else {
					req.Printf("check: no. %s [ %s %s ] [ %s %s ] [ %s %s ]", k8sdep.Name, id.ClusterUuid, vcid.ClusterUuid, id.ClusterName, vcid.ClusterName, id.Name, vcid.Name)
				}
			}
		}

		req.Printf("PRE-MATCH: shoulddeploythisdep=%d, found=%t, VirtualClusters=%v", shoulddeploythisdep, found, k8sdep.VirtualClusters != nil)

		if found {
			// we found a virtual cluster that matches the K8SDeployment
			// so we should deploy this k8sdep
			shoulddeploythisdep = yes_deploy
			req.Printf("DECISION: Found match - setting shoulddeploythisdep=yes_deploy")
			req.Debugf("MetaDeployment %s.%s for VC %s - overriding to yes_deploy", md.Name, k8sdep.Name, vc.Name)
			log.Debugf(" reconvileMetaDeploymentForVC [step 1]: MetaDeployment %s for VC %s - overriding to yes_deploy", md.Name, vc.Name)
		} else if len(k8sdep.VirtualClusters) > 0 {
			// Per-deployment targeting was specified but no match found - should NOT deploy
			shoulddeploythisdep = no_deploy
			req.Printf("DECISION: No match found - setting shoulddeploythisdep=no_deploy")
			req.Debugf("MetaDeployment %s.%s for VC %s - overriding to no_deploy (no per-deployment match)", md.Name, k8sdep.Name, vc.Name)
			log.Debugf(" reconvileMetaDeploymentForVC [step 1]: MetaDeployment %s for VC %s - overriding to no_deploy (no per-deployment match)", md.Name, vc.Name)
		} else {
			req.Printf("DECISION: No per-deployment targeting specified - keeping shoulddeploythisdep=%d", shoulddeploythisdep)
		}

		req.Printf("POST-MATCH: shoulddeploythisdep=%d", shoulddeploythisdep)

		log.Debugf(" reconcileMetaDeploymentForVC [step 1]: found k8s deployment on record for MD (%d). name: %s", depindex, k8sdep.Name)
		// check if the k8s deployment is in the virtual cluster
		vck8sdepkey := apiobjects.MetaDeploymentAndSubK8sCompositeKey(md.Name, k8sdep.Name)

		existing, foundexistingdeployment := vc.Deployments[vck8sdepkey]
		if foundexistingdeployment && req.Opts != nil && req.Opts.Force {
			req.Printf("k8s deployment %s (version %d) will force new deployment on top of existing", k8sdep.Name, existing.DeployedVersion)
			log.Debugf(" reconcileMetaDeploymentForVC [step 3]: k8s deployment %s (version %d) will force new deployment on top of existing", k8sdep.Name, existing.DeployedVersion)
			forceit = true
			foundexistingdeployment = false // force a redeploy using the same path as a new deployment
			// go doStepVCK8sDeployment(vc, k8sdep, md)
			// return nil
		}

		if foundexistingdeployment {
			req.Printf("k8s deployment %s (version %d) exists", k8sdep.Name, existing.DeployedVersion)
			log.Debugf(" reconcileMetaDeploymentForVC [step 2]: found existing k8s deployment %s", k8sdep.Name)
			// check if the version is the same
			if shoulddeploythisdep == no_deploy {
				req.Printf("k8s deployment %s (version %d) exists but should NOT be deployed", k8sdep.Name, existing.DeployedVersion)
				log.Debugf(" reconcileMetaDeploymentForVC [step 3]: k8s deployment %s (version %d) exists but should NOT be deployed", k8sdep.Name, existing.DeployedVersion)
				go func() {
					err = doStepDeleteVCK8sDeployment(vc, k8sdep, md, req)
					if err != nil {
						log.Errorf("error while executing deleting VC k8s deployment err=%v", err)
					}
				}()
			} else {
				CheckStatusK8sDep(vc, k8sdep, md, req)

				// FIXME FIXME - this section needs fixing for correct behavior on redeployment
				// Fixes:
				// - Get checksum of entire deployment
				// - if checksum is different, redeploy - auto increment version number (unless version is stated)
				// - also need an option for a force redeploy

				if existing.DeployedVersion >= k8sdep.Version {
					req.Printf("k8s deployment %s (version %d) is up to date. completing deferred response", k8sdep.Name, k8sdep.Version)
					req.CompleteDeferredResponseByType(apiobjects.MD_DEFERRED_RESPONSE_PATCH_MD, apireq.SUCCESS, "", "", nil)
					log.Debugf(" reconcileMetaDeploymentForVC [step 3]: k8s deployment %s (version %d) is up to date", k8sdep.Name, k8sdep.Version)
					// deployment is up to date
					return deploymentOccurred, nil
				}

				// Redeploy if status allows (exclude deletion states)
				if vc.Deployments[vck8sdepkey].Status != apiobjects.STATUS_DELETING &&
					vc.Deployments[vck8sdepkey].Status != apiobjects.STATUS_DELETION_FAILED {

					req.Printf("k8s deployment %s is out of date (version %d vs %d) - redeploying", k8sdep.Name, existing.DeployedVersion, k8sdep.Version)
					log.Debugf(" reconcileMetaDeploymentForVC [step 3]: k8s deployment %s is out of date - triggering redeploy", k8sdep.Name)

					var vcpass *apiobjects.VC
					err = apiobjects.MutateExistingVCObject(vc, func(k string, vc2 *apiobjects.VC) error {
						if vc2.Deployments == nil {
							vc2.Deployments = make(map[string]*apiobjects.VCDeployment)
						}
						vcpass = vc2
						dep, ok := vc2.Deployments[vck8sdepkey]
						if !ok {
							log.Errorf(" reconcileMetaDeploymentForVC [step 3]: deployment entry missing for %s", k8sdep.Name)
							return fmt.Errorf("deployment entry missing for %s", k8sdep.Name)
						}
						dep.Status = apiobjects.STATUS_PENDING
						dep.CurrentVersion = k8sdep.Version
						dep.LastStateChange = uint64(time.Now().UnixNano())
						dep.Retries = 0
						return nil
					})
					if err != nil {
						req.Errorf("error updating virtual cluster: %v", err)
						log.Errorf(" reconcileMetaDeploymentForVC [step 3]: error updating virtual cluster: %v", err)
						return false, fmt.Errorf("error updating virtual cluster: %v", err)
					}
					vc = vcpass

					deploymentOccurred = true
					go func() {
						err := doStepVCK8sDeployment(vc, k8sdep, md, req)
						if err != nil {
							log.Errorf("error while executing step VC k8s deployment err=%v", err)
						}
					}()
				}
				// If status is DELETING or DELETION_FAILED, skip redeploy - let deletion handle it
			}
			return deploymentOccurred, nil
		} else {
			if shoulddeploythisdep == yes_deploy {
				deploymentOccurred = true
				req.Printf("*new* k8s deployment %s.%s (%s.%s)", md.Name, k8sdep.Name, vc.Name, vcid.ClusterName)
				log.Debugf(" reconcileMetaDeploymentForVC [step 2]: *new* k8s deployment %s (vc %s on cluster %s)", k8sdep.Name, vc.Name, vcid.ClusterName)
				// deployment is new

				newdep := apiobjects.VCDeployment{
					DeployedVersion: 0,
					CurrentVersion:  k8sdep.Version,
					Name:            k8sdep.Name,
					Status:          apiobjects.STATUS_PENDING,
					Tracking:        make(map[string]string),
					Log:             &apiobjects.Transcript{},
				}
				vck8sdepkey := apiobjects.MetaDeploymentAndSubK8sCompositeKey(md.Name, k8sdep.Name)
				// write out to storage
				tranadapter := apiobjects.TranscriptAttach(newdep.Log)
				alltrans := req.TeeTranscriptWith(tranadapter)
				err = apiobjects.MutateExistingVCObject(vc, func(k string, vc *apiobjects.VC) error {
					log.Debugf(" reconcileMetaDeploymentForVC [step 3]: k8s deployment %s (version %d) is out of date", k8sdep.Name, k8sdep.Version)
					if vc.Deployments == nil {
						vc.Deployments = make(map[string]*apiobjects.VCDeployment)
					}
					_, ok := vc.Deployments[vck8sdepkey]
					if ok && !forceit {
						req.Printf("K8s deployment %s (version %d) is out of date - but already exists", k8sdep.Name, k8sdep.Version)
						log.Errorf(" reconcileMetaDeploymentForVC [step 3]: k8s deployment %s (version %d) is out of date - but already exists", k8sdep.Name, k8sdep.Version)
						return fmt.Errorf("k8s deployment %s (version %d) is out of date - but already exists now", k8sdep.Name, k8sdep.Version)
					}
					vc.Deployments[vck8sdepkey] = &newdep
					return nil
				})
				if err != nil {
					req.Errorf("reconcileMetaDeploymentForVC [step 3]: error updating virtual cluster: %v", err)
					log.Errorf(" reconcileMetaDeploymentForVC [step 3]: error updating virtual cluster: %v", err)
					alltrans.Printf("error updating virtual cluster: %v", err)
					return false, fmt.Errorf("error updating virtual cluster: %v", err)
				} else {
					req.Printf("reconcileMetaDeploymentForVC [step 3]: updated virtual cluster (%s) k8s deployment (%s) to PENDING", vc.Name, k8sdep.Name)
					log.Infof(" reconcileMetaDeploymentForVC [step 3]: updated virtual cluster (%s) k8s deployment (%s) to PENDING", vc.Name, k8sdep.Name)
				}

				// do deployment
				// go doStepVCK8sDeployment(vc, k8sdep)

				newobjs, _, errs := ctltools.DeployMultipartYamlOnVc(vc, k8sdep.DeploymentTxt, false, alltrans)

				// TODO - deal with errors correctly
				for _, err := range errs {
					log.Errorf(" reconcileMetaDeploymentForVC [step 3]: error deploying k8s deployment: %v", err)
				}

				// local name to global name map for TrackedK8SObj
				nameMap := make(map[string]string)

				for _, obj := range newobjs {
					if vc.ClusterUuid == "" {
						log.Warnf(" reconcileMetaDeploymentForVC [step 3]: virtual cluster has no .ClusterUuid field (legacy db?)")
						clusteruuid, _, err := apiobjects.ParseVcGlobalName(vc.Uuid)
						if err != nil {
							log.Errorf(" reconcileMetaDeploymentForVC [step 3]: error parsing virtual cluster global name: %v", err)
						}
						obj.ClusterUuid = clusteruuid
					} else {
						obj.ClusterUuid = vc.ClusterUuid
					}
					obj.VcName = vc.Name
					localname, err := obj.GetTrackedName()
					if err != nil {
						log.Errorf(" reconcileMetaDeploymentForVC [step 3]: error getting local name for tracked object: %v", err)
						continue
					}
					indexname, err := obj.GetGlobalIndexName()
					if err != nil {
						log.Errorf(" reconcileMetaDeploymentForVC [step 3]: error getting global name for tracked object: %v", err)
						continue
					}
					nameMap[localname] = indexname

					// Store or update a record of the tracked object - this is the K8SObject that we now need to periodically check for changes
					_ = apiobjects.MutateOrNewTrackedK8sObj(obj, func(globaid string, existing *apiobjects.TrackedK8SObj) (dodel bool, replace *apiobjects.TrackedK8SObj, err error) {
						apiobjects.UpdateTrackedObj(existing, obj)
						return false, nil, nil
					})

				}

				// update the virtual cluster with deployment status
				err = apiobjects.MutateExistingVCObject(vc, func(k string, vc *apiobjects.VC) error {
					log.Debugf(" reconcileMetaDeploymentForVC [step 3]: updating VC state for k8s deployment %s (version %d)", k8sdep.Name, k8sdep.Version)
					if vc.Deployments == nil {
						vc.Deployments = make(map[string]*apiobjects.VCDeployment)
					}
					_, ok := vc.Deployments[vck8sdepkey]
					if !ok {
						log.Errorf(" reconcileMetaDeploymentForVC [step 3]: failure to find new deployment! %s (version %d) ", k8sdep.Name, k8sdep.Version)
						return fmt.Errorf("failure to find new deployment! %s (version %d) ", k8sdep.Name, k8sdep.Version)
					}
					vc.Deployments[vck8sdepkey].CurrentVersion = k8sdep.Version
					vc.Deployments[vck8sdepkey].DeployedVersion = k8sdep.Version // Mark as successfully deployed
					vc.Deployments[vck8sdepkey].Status = apiobjects.STATUS_OK
					vc.Deployments[vck8sdepkey].LastStateChange = uint64(time.Now().UnixNano())

					if vc.Deployments[vck8sdepkey].Tracking == nil {
						// map is local tracking to global index id of TrackedK8SObj
						vc.Deployments[vck8sdepkey].Tracking = make(map[string]string)
					}
					for localname, globalname := range nameMap {
						vc.Deployments[vck8sdepkey].Tracking[localname] = globalname
					}

					return nil
				})
				if err != nil {
					return false, fmt.Errorf("error updating virtual cluster: %v", err)
				}

				// also update the meta deployment - with its tracking info as well for faster reference
				_ = apiobjects.MutateExistingMetaDeployment(md, func(k string, md *apiobjects.MetaDeployment) error {
					if md.Deployments[depindex].Tracking == nil {
						md.Deployments[depindex].Tracking = make(map[string]bool)
					}
					for _, globalname := range nameMap {
						md.Deployments[depindex].Tracking[globalname] = true
					}
					return nil
				})

			} else {
				log.Debugf(" reconcileMetaDeploymentForVC [step 3]: skipped k8s deployment %s for VC %s", k8sdep.Name, vc.Name)
			}
		}
	}

	return deploymentOccurred, nil
}

// check the status of a k8s deployment live - but walking through each
// objcect in the K8SDeployment object
func CheckStatusK8sDep(vc *apiobjects.VC, k8sdep *apiobjects.K8SDeployment, md *apiobjects.MetaDeployment, req *CtlRequest) (overallstatus string, results map[string]*apiobjects.TrackedStatus, errs []error) {

	checklist := make(map[string]struct{})
	for globalname := range k8sdep.Tracking {
		checklist[globalname] = struct{}{}
	}

	// Actually perform the status check using the tracking helper
	if len(checklist) > 0 {
		// Build rest config from kubeconfig bytes
		kubeconfig, err := clientcmd.RESTConfigFromKubeConfig(vc.Kubeconfig)
		if err != nil {
			log.Errorf("CheckStatusK8sDep: Failed to create rest config: %v", err)
			errs = append(errs, fmt.Errorf("error creating rest config for virtual cluster: %v", err))
			return apiobjects.TRACK8S_FAILED, results, errs
		}

		// Create Dynamic client for checking objects
		dynamicClient, err := dynamic.NewForConfig(kubeconfig)
		if err != nil {
			log.Errorf("CheckStatusK8sDep: Failed to create dynamic client: %v", err)
			errs = append(errs, fmt.Errorf("error creating dynamic client for virtual cluster: %v", err))
			return apiobjects.TRACK8S_FAILED, results, errs
		}

		// Use the existing tracking function to check status
		overallstatus, results, checkErrs := ctltools.CheckTrackK8sStatusWithRestClient(kubeconfig, dynamicClient, checklist, false)
		if len(checkErrs) > 0 {
			errs = append(errs, checkErrs...)
		}

		// Update the LastCheck timestamp in the MetaDeployment
		now := time.Now().UnixNano()
		_ = apiobjects.MutateExistingMetaDeployment(md, func(k string, md *apiobjects.MetaDeployment) error {
			for depName, deployment := range md.Deployments {
				if deployment.Name == k8sdep.Name {
					md.Deployments[depName].LastCheck = now
					md.Deployments[depName].Status = overallstatus
					break
				}
			}
			return nil
		})

		log.Debugf("CheckStatusK8sDep: Updated LastCheck for deployment %s in meta deployment %s", k8sdep.Name, md.Name)
		return overallstatus, results, errs
	}

	return apiobjects.TRACK8S_UNCLEAR, results, errs
}

const (
	MAX_DEPLOYMENT_RETRIES  = 5
	MAX_WAIT_FOR_DEPLOYMENT = time.Minute * 1
	MAX_RETRY_DELETE_DEPLOY = 5

	DEBUG_CATCH_LOOP_DELETEVCK8S = 20
)

func doStepDeleteVCK8sDeployment(vc *apiobjects.VC, k8sdep *apiobjects.K8SDeployment, md *apiobjects.MetaDeployment, req *CtlRequest) (lasterr error) {
	k8sdeleteok := false
	retries := MAX_RETRY_DELETE_DEPLOY
	log.Debugf(" doStepDeleteVCK8sDeployment ENTER")
	defer log.Debugf(" doStepDeleteVCK8sDeployment EXIT")
	depname := apiobjects.MetaDeploymentAndSubK8sCompositeKey(md.Name, k8sdep.Name)

	currentVC, err := apiobjects.LookupVirtualClusterById(vc.Uuid)
	if err != nil {
		log.Errorf(" doStepDeleteVCK8sDeployment: error reloading VC %s: %v", vc.Name, err)
		return fmt.Errorf("error reloading VC: %v", err)
	}
	if currentVC == nil {
		log.Errorf(" doStepDeleteVCK8sDeployment: VC %s not found after reload", vc.Name)
		return fmt.Errorf("VC not found after reload")
	}
	vc = currentVC
	if vc.Deployments == nil {
		log.Debugf(" doStepDeleteVCK8sDeployment: vc.Deployments is nil, nothing to delete")
		return nil
	}
	if _, exists := vc.Deployments[depname]; !exists {
		log.Debugf(" doStepDeleteVCK8sDeployment: deployment %s already deleted from VC %s", depname, vc.Name)
		return nil
	}

	// mark as deleting
	err = apiobjects.MutateExistingVCObject(vc, func(k string, vc *apiobjects.VC) error {
		if vc.Deployments == nil || vc.Deployments[depname] == nil {
			return nil
		}
		vc.Deployments[depname].Status = apiobjects.STATUS_DELETING
		vc.Deployments[depname].LastStateChange = uint64(time.Now().UnixNano())
		return nil
	})
	if err != nil {
		log.Errorf(" doStepDeleteVCK8sDeployment (attempted -> DELETING): error mutating virtual cluster: %v", err)
	}

	loopcnt := 0

	for {
		loopcnt++
		if loopcnt > DEBUG_CATCH_LOOP_DELETEVCK8S {
			log.Errorf(" doStepDeleteVCK8sDeployment: loopcnt exceeded")
			return fmt.Errorf("loopcnt exceeded")
		}
		log.Debugf(" doStepDeleteVCK8sDeployment: top of for loop")

		// Check if deployment still exists before accessing its status
		if vc.Deployments == nil || vc.Deployments[depname] == nil {
			log.Debugf(" doStepDeleteVCK8sDeployment: deployment already deleted during processing")
			return nil
		}

		switch vc.Deployments[depname].Status {
		case apiobjects.STATUS_DELETION_FAILED:
			req.Errorf("DELETION_FAILED")
			log.Debugf(" doStepDeleteVCK8sDeployment (DELETION_FAILED): deploying k8s deployment %s to virtual cluster %s", k8sdep.Name, vc.Name)
			fallthrough
		case apiobjects.STATUS_NEW:
			log.Debugf(" doStepDeleteVCK8sDeployment (NEW): deploying k8s deployment %s to virtual cluster %s", k8sdep.Name, vc.Name)
			fallthrough
		case apiobjects.STATUS_FAILED:
			log.Debugf(" doStepDeleteVCK8sDeployment (FAILED): deploying k8s deployment %s to virtual cluster %s", k8sdep.Name, vc.Name)
			fallthrough
		case apiobjects.STATUS_CANCELLED:
			log.Debugf(" doStepDeleteVCK8sDeployment (CANCELLED): deploying k8s deployment %s to virtual cluster %s", k8sdep.Name, vc.Name)
			fallthrough
		case apiobjects.STATUS_OK:
			log.Debugf(" doStepDeleteVCK8sDeployment (OK): deploying k8s deployment %s to virtual cluster %s", k8sdep.Name, vc.Name)
			fallthrough
		case apiobjects.STATUS_DELETING:
			req.Printf("STATUS_DELETING")
			log.Debugf(" doStepDeleteVCK8sDeployment (DELETING): deploying k8s deployment %s to virtual cluster %s", k8sdep.Name, vc.Name)
			fallthrough
		case apiobjects.STATUS_PENDING:
			log.Debugf(" doStepDeleteVCK8sDeployment (PENDING): deploying k8s deployment %s to virtual cluster %s", k8sdep.Name, vc.Name)
			// sleep

			// Load the virtual cluster again
			// vc, err = apiobjects.LookupVirtualClusterById(vc.Uuid)
			// if err != nil {
			// 	log.Errorf(" doStepVCK8sDeployment: error getting
			// log.Debugf(" doStepVCK8sDeployment (STATUS_NEW): deploying k8s deployment %s to virtual cluster %s", k8sdep.Name, vc.Name)

			// err = apiobjects.MutateExistingVCObject(vc, func(k string, vc *apiobjects.VC) error {
			// 	vc.Deployments[depname].Status = apiobjects.STATUS_PENDING
			// 	vc.Deployments[depname].LastStateChange = uint64(time.Now().UnixNano())
			// 	vc.Deployments[depname].Retries = 0
			// 	return nil
			// })
			// vc.Deployments[depname].Status = apiobjects.STATUS_PENDING
			// vc.Deployments[depname].LastStateChange = uint64(time.Now().UnixNano())
			// vc.Deployments[depname].Retries = 0
			fallthrough
		case apiobjects.STATUS_RETRYING:
			if retries > 0 {
				req.Printf("retries %d remain", retries)
				log.Debugf(" doStepDeleteVCK8sDeployment (retries %d remain)", retries)
				if !k8sdeleteok {
					tranadapter := apiobjects.TranscriptAttach(vc.Deployments[depname].Log)
					alltrans := req.TeeTranscriptWith(tranadapter)
					_, _, errs := ctltools.DeployMultipartYamlOnVc(vc, k8sdep.DeploymentTxt, true, alltrans)
					if errs != nil {
						log.Errorf(" doStepDeleteVCK8sDeployment (status retrying): error deleting a k8s deployment object: %v", errs)
					}
					//lasterr = vcctl.DeleteK8sDeploymentOnVC(vc, []byte(k8sdep.DeploymentTxt))
					if len(errs) > 0 {
						req.Errorf("error deleting k8s deployment: %v", lasterr)
						log.Errorf(" doStepDeleteVCK8sDeployment (status untouched): error deleting k8s deployment: %v", lasterr)
						if retries > 0 {
							retries--
						} else {
							req.Errorf("error deleting k8s deployment: %v", lasterr)
							//							req.CompleteDeferredResponseByType(apiobjects.MD_DEFERRED_RESPONSE_PATCH_MD, apireq.FAILED,
							//								fmt.Sprintf("error deleting k8s deployment: %v", lasterr), "")
							return fmt.Errorf("error deleting k8s deployment: %v", lasterr)
						}
					} else {
						k8sdeleteok = true
					}
				}
				if k8sdeleteok {
					lasterr = apiobjects.MutateExistingVCObject(vc, func(k string, vc *apiobjects.VC) error {
						if vc.Deployments != nil {
							delete(vc.Deployments, depname)
						}
						// vc.Deployments[depname].Retries = 0
						// vc.Deployments[depname].LastStateChange = uint64(time.Now().UnixNano())
						// vc.Deployments[depname].Status = apiobjects.STATUS_FAILED
						return nil
					})
					if lasterr != nil {
						log.Errorf(" doStepDeleteVCK8sDeployment (attempted remove Deployment from map): error mutating virtual cluster: %v", lasterr)
						if retries > 0 {
							retries--
						} else {
							req.Errorf("error mutating virtual cluster (remove from map): %v", lasterr)
							//							req.CompleteDeferredResponseByType(apiobjects.MD_DEFERRED_RESPONSE_PATCH_MD, apireq.SUCCESS_WITH_ERRORS, fmt.Sprintf("error mutating virtual cluster (remove from map): %v", lasterr), "")
							return fmt.Errorf("error mutating virtual cluster (remove from map): %v", lasterr)

						}
					} else {
						req.Printf("removed k8s deployment from storage (%s) on virtual cluster (%s)", k8sdep.Name, vc.Name)
						log.Debugf(" doStepDeleteVCK8sDeployment (deleted): deleted k8s deployment (%s) on virtual cluster (%s)", k8sdep.Name, vc.Name)
						//						req.CompleteDeferredResponseByType(apiobjects.MD_DEFERRED_RESPONSE_PATCH_MD, apireq.SUCCESS, "", "")
						return nil
					}
				}
			} else {
				log.Errorf(" doStepDeleteVCK8sDeployment (retries exhausted)")
				req.Errorf("retries exhausted")
				if req.Opts != nil && req.Opts.Force {
					req.Printf("retries exhausted - force delete")
					log.Debugf(" doStepDeleteVCK8sDeployment (retries exhausted) - force delete")
					// force delete
					err = apiobjects.MutateExistingVCObject(vc, func(k string, vc *apiobjects.VC) error {
						vc.Deployments = make(map[string]*apiobjects.VCDeployment)
						return nil
					})
					if err != nil {
						req.Errorf("error mutating virtual cluster: %v", err)
						log.Errorf(" doStepDeleteVCK8sDeployment (force delete): error mutating virtual cluster: %v", err)
						return fmt.Errorf("error mutating virtual cluster: %v", err)
					}
					return nil
				} else {
					// remove deletion marker
					err = apiobjects.MutateExistingVCObject(vc, func(k string, vc *apiobjects.VC) error {
						if vc.Deployments == nil || vc.Deployments[depname] == nil {
							return nil
						}
						vc.Deployments[depname].Status = apiobjects.STATUS_DELETION_FAILED
						vc.Deployments[depname].LastStateChange = uint64(time.Now().UnixNano())
						return nil
					})
					if err != nil {
						req.Errorf("error mutating virtual cluster: %v", err)
						log.Errorf(" doStepDeleteVCK8sDeployment (remove deletion marker): error mutating virtual cluster: %v", err)
						return fmt.Errorf("error mutating virtual cluster: %v", err)
					} else {
						req.Printf("deletion-failed - deployment (%s) on virtual cluster (%s)", k8sdep.Name, vc.Name)
						log.Debugf(" doStepDeleteVCK8sDeployment (remove deletion marker): -> deletion-failed - deployment (%s) on virtual cluster (%s)", k8sdep.Name, vc.Name)
					}
				}
				//				req.CompleteDeferredResponseByType(apiobjects.MD_DEFERRED_RESPONSE_PATCH_MD, apireq.FAILED,
				//					fmt.Sprintf("error deleting k8s deployment: %v", lasterr), "")
				return fmt.Errorf("retries exhausted")
			}
		}
	}

}

func doStepVCK8sDeployment(vc *apiobjects.VC, k8sdep *apiobjects.K8SDeployment, md *apiobjects.MetaDeployment, req *CtlRequest) (err error) {
	log.Debugf(" doStepVCK8sDeployment ENTER")
	defer log.Debugf(" doStepVCK8sDeployment EXIT")
	depname := apiobjects.MetaDeploymentAndSubK8sCompositeKey(md.Name, k8sdep.Name)
	for {
		log.Debugf(" doStepVCK8sDeployment: top of for loop")
		switch vc.Deployments[depname].Status {
		case apiobjects.STATUS_NEW:
			log.Debugf(" doStepVCK8sDeployment (STATUS_NEW): deploying k8s deployment %s to virtual cluster %s", k8sdep.Name, vc.Name)
			//			err = vcctl.DeployK8sYAMLOnVC(vc, []byte(k8sdep.DeploymentTxt))
			if vc.Deployments[depname].Log == nil {
				vc.Deployments[depname].Log = &apiobjects.Transcript{}
			}
			tranadapter := apiobjects.TranscriptAttach(vc.Deployments[depname].Log)
			alltrans := req.TeeTranscriptWith(tranadapter)
			newobjs, _, errs := ctltools.DeployMultipartYamlOnVc(vc, k8sdep.DeploymentTxt, false, alltrans)
			// TODO - deal with errors correctly
			if errs != nil {
				for _, err := range errs {
					log.Errorf(" reconcileMetaDeploymentForVC [step 3]: error deploying k8s deployment: %v", err)
				}
				log.Errorf(" doStepVCK8sDeployment (STATUS_NEW): error deploying k8s deployment: %v", err)
				err = apiobjects.MutateExistingVCObject(vc, func(k string, vc *apiobjects.VC) error {
					vc.Deployments[depname].Retries = 0
					vc.Deployments[depname].LastStateChange = uint64(time.Now().UnixNano())
					vc.Deployments[depname].Status = apiobjects.STATUS_FAILED
					return nil
				})
				log.Errorf(" doStepVCK8sDeployment (STATUS_NEW -> STATUS_FAILED): error deploying k8s deployment: %v", err)
				req.CompleteDeferredResponseByType(apiobjects.MD_DEFERRED_RESPONSE_PATCH_MD, apireq.FAILED,
					fmt.Sprintf("error deleting k8s deployment: %v", err), "", nil)
				return fmt.Errorf("error deploying k8s deployment: %v", err)
			}

			log.Infof(" doStepVCK8sDeployment (STATUS_NEW -> STATUS_PENDING): deployed k8s deployment (%s) to virtual cluster (%s)", k8sdep.Name, vc.Name)

			nameMap := make(map[string]string)
			var n int
			for _, obj := range newobjs {
				obj.ClusterUuid = vc.ClusterUuid
				obj.VcName = vc.Name
				localname, err := obj.GetTrackedName()
				if err != nil {
					log.Errorf(" doStepVCK8sDeployment [step 3]: error getting local name for tracked object: %v", err)
					continue
				}
				indexname, err := obj.GetGlobalIndexName()
				if err != nil {
					log.Errorf(" doStepVCK8sDeployment [step 3]: error getting global name for tracked object: %v", err)
					continue
				}
				nameMap[localname] = indexname
				// Store or update a record of the tracked object - this is the K8SObject that we now need to periodically check for changes
				err2 := apiobjects.MutateOrNewTrackedK8sObj(obj, func(globaid string, existing *apiobjects.TrackedK8SObj) (dodel bool, replace *apiobjects.TrackedK8SObj, err error) {
					apiobjects.UpdateTrackedObj(existing, obj)
					return false, nil, nil
				})
				if err2 != nil {
					log.Errorf(" doStepVCK8sDeployment [step 3]: error updating tracked object (%s): %v", indexname, err)
					continue
				} else {
					log.Infof(" doStepVCK8sDeployment [step 3]: updated tracked object (%s)", indexname)
				}
				n++
			}

			log.Infof(" doStepVCK8sDeployment: updated %d Trakced objects", n)

			err = apiobjects.MutateExistingVCObject(vc, func(k string, vc *apiobjects.VC) error {
				vc.Deployments[depname].Status = apiobjects.STATUS_PENDING
				vc.Deployments[depname].DeployedVersion = k8sdep.Version // Mark as successfully deployed
				vc.Deployments[depname].LastStateChange = uint64(time.Now().UnixNano())
				vc.Deployments[depname].Retries = 0

				if vc.Deployments[depname].Tracking == nil {
					// map is local tracking to global index id of TrackedK8SObj
					vc.Deployments[depname].Tracking = make(map[string]string)
				}
				for localname, globalname := range nameMap {
					vc.Deployments[depname].Tracking[localname] = globalname
				}

				return nil
			})
			if err != nil {
				log.Errorf(" doStepVCK8sDeployment: error updating virtual cluster: %v", err)
			}
			// vc.Deployments[depname].Status = apiobjects.STATUS_PENDING
			// vc.Deployments[depname].LastStateChange = uint64(time.Now().UnixNano())
			// vc.Deployments[depname].Retries = 0
		case apiobjects.STATUS_RETRYING:
			log.Debugf(" doStepVCK8sDeployment (STATUS_RETRYING): waiting for deployment %s to complete", k8sdep.Name)
			if vc.Deployments[depname].Log == nil {
				vc.Deployments[depname].Log = &apiobjects.Transcript{}
			}
			tranadapter := apiobjects.TranscriptAttach(vc.Deployments[depname].Log)
			alltrans := req.TeeTranscriptWith(tranadapter)

			newobjs, _, errs := ctltools.DeployMultipartYamlOnVc(vc, k8sdep.DeploymentTxt, false, alltrans)
			// TODO - deal with errors correctly
			if errs != nil {
				for _, err := range errs {
					log.Errorf(" doStepVCK8sDeployment [step 3]: error deploying k8s deployment: %v", err)
				}

				nameMap := make(map[string]string)
				var n int
				for _, obj := range newobjs {
					obj.ClusterUuid = vc.ClusterUuid
					obj.VcName = vc.Name
					localname, err := obj.GetTrackedName()
					if err != nil {
						log.Errorf(" doStepVCK8sDeployment [step 3]: error getting local name for tracked object: %v", err)
						continue
					}
					indexname, err := obj.GetGlobalIndexName()
					if err != nil {
						log.Errorf(" doStepVCK8sDeployment [step 3]: error getting global name for tracked object: %v", err)
						continue
					}
					nameMap[localname] = indexname
					// Store or update a record of the tracked object - this is the K8SObject that we now need to periodically check for changes
					err2 := apiobjects.MutateOrNewTrackedK8sObj(obj, func(globaid string, existing *apiobjects.TrackedK8SObj) (dodel bool, replace *apiobjects.TrackedK8SObj, err error) {
						apiobjects.UpdateTrackedObj(existing, obj)
						return false, nil, nil
					})
					if err2 != nil {
						log.Errorf(" doStepVCK8sDeployment [step 3]: error updating tracked object (%s): %v", indexname, err)
						continue
					} else {
						log.Infof(" doStepVCK8sDeployment [step 3]: updated tracked object (%s)", indexname)
					}
					n++
				}

				log.Infof(" doStepVCK8sDeployment: updated %d Trakced objects", n)

				err = apiobjects.MutateExistingVCObject(vc, func(k string, vc2 *apiobjects.VC) error {
					vc2.Deployments[depname].Retries = 0
					vc2.Deployments[depname].LastStateChange = uint64(time.Now().UnixNano())
					vc2.Deployments[depname].Status = apiobjects.STATUS_FAILED

					if vc2.Deployments[depname].Tracking == nil {
						// map is local tracking to global index id of TrackedK8SObj
						vc2.Deployments[depname].Tracking = make(map[string]string)
					}
					for localname, globalname := range nameMap {
						vc2.Deployments[depname].Tracking[localname] = globalname
					}

					return nil
				})
				if err != nil {
					log.Errorf(" doStepVCK8sDeployment [step 3]: error updating virtual cluster: %v", err)
				}
				log.Errorf(" doStepVCK8sDeployment [step 3]: error deploying k8s deployment: %v", errs)
				return fmt.Errorf("error deploying k8s deployment: %v", errs)
			} else {

				nameMap := make(map[string]string)
				var n int
				for _, obj := range newobjs {
					obj.ClusterUuid = vc.ClusterUuid
					obj.VcName = vc.Name
					localname, err := obj.GetTrackedName()
					if err != nil {
						log.Errorf(" doStepVCK8sDeployment [step 3]: error getting local name for tracked object: %v", err)
						continue
					}
					indexname, err := obj.GetGlobalIndexName()
					if err != nil {
						log.Errorf(" doStepVCK8sDeployment [step 3]: error getting global name for tracked object: %v", err)
						continue
					}
					nameMap[localname] = indexname
					// Store or update a record of the tracked object - this is the K8SObject that we now need to periodically check for changes
					err2 := apiobjects.MutateOrNewTrackedK8sObj(obj, func(globaid string, existing *apiobjects.TrackedK8SObj) (dodel bool, replace *apiobjects.TrackedK8SObj, err error) {
						apiobjects.UpdateTrackedObj(existing, obj)
						return false, nil, nil
					})
					if err2 != nil {
						log.Errorf(" doStepVCK8sDeployment [step 3]: error updating tracked object: %v", err)
						continue
					}
					n++
				}

				log.Infof(" doStepVCK8sDeployment: updated %d Trakced objects", n)

				err = apiobjects.MutateExistingVCObject(vc, func(k string, vc2 *apiobjects.VC) error {
					vc2.Deployments[depname].Retries = 0
					vc2.Deployments[depname].LastStateChange = uint64(time.Now().UnixNano())
					vc2.Deployments[depname].Status = apiobjects.STATUS_PENDING
					vc2.Deployments[depname].DeployedVersion = k8sdep.Version // Mark as successfully deployed
					vc2.Deployments[depname].Log = vc.Deployments[depname].Log

					if vc2.Deployments[depname].Tracking == nil {
						// map is local tracking to global index id of TrackedK8SObj
						vc2.Deployments[depname].Tracking = make(map[string]string)
					}
					for localname, globalname := range nameMap {
						vc2.Deployments[depname].Tracking[localname] = globalname
					}

					return nil
				})
				log.Infof(" doStepVCK8sDeployment [step 3]: deployed k8s deployment (%s) to virtual cluster (%s)", k8sdep.Name, vc.Name)
				if err != nil {
					log.Errorf(" doStepVCK8sDeployment [step 3]: error updating virtual cluster: %v", err)
				}
			}

		case apiobjects.STATUS_PENDING:
			log.Debugf(" doStepVCK8sDeployment (STATUS_PENDING): waiting for deployment %s to complete", k8sdep.Name)
			// check how the deployment is doing

			if vc.Deployments[depname].Retries > MAX_DEPLOYMENT_RETRIES {
				log.Errorf(" doStepVCK8sDeployment: deployment %s retries exceeded", k8sdep.Name)
				err = apiobjects.MutateExistingVCObject(vc, func(k string, vc *apiobjects.VC) error {
					vc.Deployments[depname].Retries = 0
					vc.Deployments[depname].LastStateChange = uint64(time.Now().UnixNano())
					vc.Deployments[depname].Status = apiobjects.STATUS_FAILED
					return nil
				})
				return fmt.Errorf("deployment %s retries exceeded", k8sdep.Name)
			}
			// check how the deployment is doing
			err = apiobjects.MutateExistingVCObject(vc, func(k string, vc *apiobjects.VC) error {
				vc.Deployments[depname].Retries++
				vc.Deployments[depname].LastStateChange = uint64(time.Now().UnixNano())
				vc.Deployments[depname].Status = apiobjects.STATUS_RETRYING
				return nil
			})
		case apiobjects.STATUS_OK:
			log.Debugf(" doStepVCK8sDeployment (STATUS_OK): deployment %s is complete", k8sdep.Name)
			// store the virtual cluster
			err = apiobjects.MutateExistingVCObject(vc, func(k string, vc *apiobjects.VC) error {
				vc.Deployments[depname].Status = apiobjects.STATUS_OK
				return nil
			})

			if err != nil {
				log.Errorf(" doStepVCK8sDeployment: error updating virtual cluster: %v", err)
				return fmt.Errorf("error updating virtual cluster: %v", err)
			}
			return nil
		default:
			log.Debugf(" doStepVCK8sDeployment (default switch) \"%s\": sleeping for 5 seconds", vc.Deployments[depname].Status)
		}
		// sleep
		log.Debugf(" doStepVCK8sDeployment: sleeping for 5 seconds")
		time.Sleep(time.Second * 5)
		log.Debugf(" doStepVCK8sDeployment: waking up")
		// Load the virtual cluster again
		vc, err = apiobjects.LookupVirtualClusterById(vc.Uuid)
		if err != nil {
			log.Errorf(" doStepVCK8sDeployment: error getting virtual cluster (%s): %v", vc.Name, err)
			return fmt.Errorf("error getting virtual cluster (%s): %v", vc.Name, err)
		}
		if vc == nil {
			log.Errorf(" doStepVCK8sDeployment: error getting virtual cluster (nil) not found")
			return fmt.Errorf("error getting virtual cluster (nil): not found")
		}
		// you also need to save state for the k8dep and the md
		if _, ok := vc.Deployments[depname]; !ok {
			log.Infof(" doStepVCK8sDeployment: deployment %s was deleted, exiting gracefully", k8sdep.Name)
			return nil
		}

	}
}

// RequestGetPods requests retrieval of pods based on tenant and meta deployment filters
// typ is the deferred response type, and defresponseid is the deferred response ID
func (c *Controller) RequestGetPods(req *apispec.GetPodsRequest, defresponseid string) {
	log.Debugf(" RequestGetPods")
	req2 := &CtlRequest{
		Type:        GET_PODS,
		OrigRequest: req,
	}
	// Add filters as custom fields attached to the request
	// req.DeferredResponses["tenant_filters"] = make(CtlDeferredReqList)
	// req.DeferredResponses["md_filters"] = make(CtlDeferredReqList)

	// Store request ID for response
	req2.AddDeferredResponse(defresponseid, apiobjects.MD_DEFERRED_RESPONSE_GET_PODS)
	c.queue <- req2
}

// getPods retrieves pods based on tenant and meta deployment filters
func (c *Controller) getPods(req *CtlRequest) ([]*apiobjects.Pod, error) {
	log.Debugf(" getPods")

	// Get all relevant tenants based on filters
	// In a real implementation, we would parse the tenant filters from the request
	var tenants []*apiobjects.Tenant
	var err error

	// get original request
	var origreq *apispec.GetPodsRequest
	if req.OrigRequest != nil {
		var ok bool
		origreq, ok = req.OrigRequest.(*apispec.GetPodsRequest)
		if !ok {
			log.Errorf("getPods: original request is not a GetPodsRequest")
			return nil, fmt.Errorf("original request is not a GetPodsRequest")
		}
	}

	// If no tenant filters, get all tenants
	// if len(req.DeferredResponses["tenant_filters"]) == 0 {
	// 	tenants, err = c.getAllTenants()
	// 	if err != nil {
	// 		return nil, fmt.Errorf("error getting all tenants: %v", err)
	// 	}
	// } else {
	// 	// Get tenants based on filters
	// 	// This is a placeholder - in a real implementation we would filter based on criteria
	// 	tenants, err = c.getAllTenants()
	// 	if err != nil {
	// 		return nil, fmt.Errorf("error getting filtered tenants: %v", err)
	// 	}
	// }

	if origreq != nil && origreq.TenantFilter != nil {
		tenants, err = c.getTenants(origreq.TenantFilter)
		if err != nil {
			log.Errorf("getPods: error getting tenants please check filters passed: %v", err)
			return nil, fmt.Errorf("error getting tenants please check filters passed: %v", err)
		}

	} else {
		tenants, err = c.getTenants(nil)
		if err != nil {
			log.Errorf("getPods: error getting all tenants: %v", err)
			return nil, fmt.Errorf("error getting all tenants: %v", err)
		}
	}

	log.Debugf("getPods: got %d tenants", len(tenants))

	// Initialize our pods slice
	allPods := make([]*apiobjects.Pod, 0)

	// For each tenant, get its VCs and get pods from each VC
	for _, tenant := range tenants {
		req.Printf("getPods: Processing tenant: %s", tenant.Name)

		// Group VCs by cluster to minimize API calls
		vcsByCluster := make(map[string][]*apiobjects.VCId)
		for _, vc := range tenant.VirtualClusters {
			if vcsByCluster[vc.ClusterUuid] == nil {
				vcsByCluster[vc.ClusterUuid] = make([]*apiobjects.VCId, 0)
			}
			vcsByCluster[vc.ClusterUuid] = append(vcsByCluster[vc.ClusterUuid], vc)
		}

		// Process each cluster
		for clusterUUID, vcs := range vcsByCluster {
			// Get cluster info
			cluster, err := apiobjects.LookupClusterByUUID(clusterUUID)
			if err != nil {
				log.Errorf("getPods: error getting cluster %s: %v", clusterUUID, err)
				req.Printf("Error getting cluster %s: %v", clusterUUID, err)
				continue
			}

			if cluster == nil {
				req.Printf("Cluster %s not found", clusterUUID)
				continue
			}

			// Process each VC in the cluster
			for _, vcid := range vcs {
				vcobj, err := apiobjects.LookupVirtualClusterByGlobalName(vcid.ClusterUuid, vcid.Name)
				if err != nil {
					log.Errorf("getPods: error getting VC %s: %v", vcid.Name, err)
					req.Printf("Error getting VC %s: %v", vcid.Name, err)
					continue
				}

				if vcobj == nil {
					log.Debugf("getPods: VC %s not found", vcid.Name)
					req.Printf("VC %s not found", vcid.Name)
					continue
				}

				// Check if this VC matches any MD filters
				// This is a placeholder - in a real implementation we would check MD filters

				// Get pods for this VC
				pods, err := getPodsFromVC(vcobj, cluster, tenant)
				if err != nil {
					log.Errorf("getPods: error getting pods from VC %s: %v", vcid.Name, err)
					req.Printf("Error getting pods from VC %s: %v", vcid.Name, err)
					continue
				}

				// Apply meta deployment filters if any
				// This is a placeholder - in a real implementation we would filter based on criteria

				// Add pods to our collection
				log.Debugf("getPods: adding %d pods to collection", len(pods))
				allPods = append(allPods, pods...)
			}
		}
	}

	log.Debugf("getPods: returning %d pods", len(allPods))
	return allPods, nil
}

// Helper function to get all tenants
func (c *Controller) getTenants(filters []*apispec.TenantFilter) ([]*apiobjects.Tenant, error) {
	// If filters passed
	tenants := make([]*apiobjects.Tenant, 0)
	fmt.Printf("getTenants: filters: %v\n", filters)
	if filters != nil {
		for _, filter := range filters {
			var tenant *apiobjects.Tenant
			var err error
			if filter.ByName != "" {
				tenant, err = apiobjects.LookupTenantByName(filter.ByName)
				if err != nil {
					return nil, fmt.Errorf("error getting tenant %s: %v", filter.ByName, err)
				}
			} else if filter.ById != "" {
				tenant, err = apiobjects.LookupTenantByUUID(filter.ById)
				if err != nil {
					return nil, fmt.Errorf("error getting tenant %s: %v", filter.ById, err)
				}
			}
			if tenant != nil {
				tenants = append(tenants, tenant)
			}
		}
		return tenants, nil
	}
	// If filter is nil, get all tenants
	// Get all tenant keys
	tenantKeys, err := c.storage.GetKeys(tunables.GetTenantBaseIndexKey())
	if err != nil {
		return nil, fmt.Errorf("error listing tenant keys: %v", err)
	}
	// Get each tenant
	for _, key := range tenantKeys {
		// Extract tenant UUID from the key
		// prefix := c.storage.Join(tunables.GetTenantBaseIndexKey(), "")
		// tenantUUID := key
		// if len(key) > len(prefix) {
		// 	tenantUUID = key[len(prefix):]
		// }

		tenant, err := apiobjects.LookupTenantByUUID(key)
		if err != nil {
			log.Errorf("Error getting tenant %s: %v", key, err)
			continue
		}
		if tenant != nil {
			tenants = append(tenants, tenant)
		}
	}
	return tenants, nil
}

// Helper function to get pods from a virtual cluster
func getPodsFromVC(vc *apiobjects.VC, cluster *apiobjects.Cluster, tenant *apiobjects.Tenant) ([]*apiobjects.Pod, error) {
	pods := make([]*apiobjects.Pod, 0)

	// Get tracked K8s objects from this VC
	trackedObjs, err := apiobjects.GetTrackedK8sObjsByClusterAndVc(vc.ClusterUuid, vc.Name)
	if err != nil {
		return nil, fmt.Errorf("error getting tracked objects: %v", err)
	}

	// Find deployments with pods
	for _, obj := range trackedObjs {
		if obj.Kind == "Pod" || obj.Kind == "Deployment" || obj.Kind == "StatefulSet" || obj.Kind == "DaemonSet" || obj.Kind == "ReplicaSet" {
			// For each object with pods, get the pod details
			for _, podDetail := range obj.PodDetail {
				// createdTime := podDetail.Seen
				// if createdTime == 0 {
				// 	createdTime = obj.Created
				// }
				// updatedTime := podDetail.Seen

				// Create the pod with basic information
				pod := &apiobjects.Pod{
					// Basic pod information
					Name:      podDetail.Name,
					Namespace: podDetail.Namespace,
					Uuid:      fmt.Sprintf("%s-%s-%s", vc.ClusterUuid, vc.Name, podDetail.Name), // Generate a unique ID
					Created:   obj.Created,
					Updated:   obj.Updated,

					// Pod status
					Phase:            podDetail.Phase,
					Status:           podDetail.Status,
					LastStatusChange: uint64(podDetail.Seen),

					// Pod scheduling
					NodeName: podDetail.NodeName,
					HostIp:   "", // Not available in PodDetails
					PodIp:    "", // Not available in PodDetails

					// Myriplane specific information
					ClusterName: cluster.Name,
					ClusterUuid: vc.ClusterUuid,
					VcName:      vc.Name,
					VcUuid:      vc.Uuid,
					TenantName:  tenant.Name,
					TenantUuid:  tenant.Uuid,
				}

				// Build container information - if available
				// Since we don't have direct container data, create placeholder containers
				if obj.Kind == "Pod" {
					// Create a default container based on pod name
					container := &apiobjects.Container{
						Name:  podDetail.Name + "-container",
						Image: "unknown", // We don't have this info from PodDetails
					}
					pod.Containers = append(pod.Containers, container)
				}

				// Add conditions if available
				if obj.Status != nil && len(obj.Status.Conditions) > 0 {
					for _, cond := range obj.Status.Conditions {
						condition := &apiobjects.PodCondition{
							Type:    cond.Type,
							Status:  cond.Status,
							Reason:  cond.Reason,
							Message: cond.Message,
						}

						// Convert last transition time to timestamp
						if cond.LastTransitionTime > 0 {
							condition.LastTransitionTime = &timestamppb.Timestamp{
								Seconds: cond.LastTransitionTime / 1000000000,
								Nanos:   int32(cond.LastTransitionTime % 1000000000),
							}
						}

						pod.Conditions = append(pod.Conditions, condition)
					}
				}

				// Add metadata - if we don't have real labels/annotations, use reasonable defaults
				pod.Labels = make(map[string]string)
				pod.Labels["app"] = podDetail.Name
				pod.Labels["cluster"] = cluster.Name
				pod.Labels["vc"] = vc.Name
				pod.Labels["namespace"] = podDetail.Namespace

				pod.Annotations = make(map[string]string)
				pod.Annotations["myriplane.io/tracked-by"] = obj.Kind
				pod.Annotations["myriplane.io/tracked-name"] = obj.Name

				// Set restart policy - use a reasonable default
				pod.RestartPolicy = "Always" // Common default in K8s

				// Try to determine parent metadata
				// Find meta deployment info using the VC
				if len(vc.Deployments) > 0 {
					// Just use the first deployment info for now
					for mdName := range vc.Deployments {
						// Extract metadata deployment name/uuid from the deployment name
						parts := strings.Split(mdName, "$")
						pod.MdName = parts[0]
						if len(parts) > 1 {
							pod.DeployId = parts[1]
						}

						// Get tenant info from the meta deployment ID
						tenantUUID, _, _ := apiobjects.GetTenantIdFromMetaGlobalId(mdName)
						if tenantUUID != "" {
							pod.TenantUuid = tenantUUID

							// Optionally lookup tenant name
							tenant, _ := apiobjects.LookupTenantByUUID(tenantUUID)
							if tenant != nil {
								pod.TenantName = tenant.Name
							}
						}

						pod.MdUuid = mdName
						break
					}
				}

				pods = append(pods, pod)
			}
		}
	}

	return pods, nil
}
