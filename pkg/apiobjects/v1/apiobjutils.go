// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package v1

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	loglib "github.com/myriplane/log"
	tunables "github.com/myriplane/pkg/apitunables/v1"
	"github.com/myriplane/pkg/store/common"
	"github.com/myriplane/pkg/utils"
)

var log *loglib.TaggedLogger

func init() {
	log = loglib.GetTaggedLogger("APIOBJ", "API Objects")
}

type Config struct {
	// the storage driver
	Storage common.Storage
	// the base key for the cluster index
	HostsIndexBaseKey string
	// the base key for the tenant index
	TenantsIndexBaseKey string
	// the base key for the user index
	UsersIndexBaseKey string
	// the base key for the virtual cluster index
	VCIndexBaseKey string
	// the base key for the meta deployment index
	MetaDeploymentsBaseKey string
	// the base key for the role index
	RolesIndexBaseKey string
	// the debug level
	DebugLevel int
}

var uconfig *Config

func InitUtils(config *Config) {
	if uconfig != nil {
		panic("InitUtils called twice")
	}
	uconfig = config
}

func LookupClusterByUUID(clusteruuid string) (clusterobj *Cluster, err error) {
	cluster, err := uconfig.Storage.GetObject(uconfig.Storage.Join(uconfig.HostsIndexBaseKey, clusteruuid))
	if err != nil {
		log.Errorf("LookupClusterByUUID: error getting cluster (%s): %v", clusteruuid, err)
		err = fmt.Errorf("error getting cluster (%s): %v", clusteruuid, err)
		return
	}
	var ok bool
	clusterobj, ok = cluster.(*Cluster)
	if !ok {
		log.Errorf("apiobjutils: error casting cluster: %v", err)
		err = fmt.Errorf("error casting cluster: %v", err)
		return
	}
	return
}

func LookupClusterByName(clustername string) (clusterobj *Cluster, err error) {
	cluster, err := uconfig.Storage.GetObjectByCollectionIndex(uconfig.HostsIndexBaseKey, "name", clustername, common.OptionDebuglevel(uconfig.DebugLevel))
	if err != nil {
		log.Errorf("LookupClusterByName: error getting cluster (%s): %v", clustername, err)
		err = fmt.Errorf("error getting cluster (%s): %v", clustername, err)
		return
	}
	var ok bool
	clusterobj, ok = cluster.(*Cluster)
	if !ok {
		log.Errorf("apiobjutils: error casting cluster: %v", err)
		err = fmt.Errorf("error casting cluster: %v", err)
	}
	return
}

func LookupVirtualClusterById(id string) (vcobj *VC, err error) {
	vc, err := uconfig.Storage.GetObject(uconfig.Storage.Join(uconfig.VCIndexBaseKey, id))
	if err != nil {
		log.Errorf("LookupVirtualClusterById: error getting virtual cluster (%s): %v", id, err)
		err = fmt.Errorf("error getting virtual cluster (%s): %v", id, err)
		return
	}
	if vc == nil {
		log.Errorf("LookupVirtualClusterById: virtual cluster not found (%s)", id)
		err = fmt.Errorf("virtual cluster not found: %s", id)
		return
	}
	var ok bool
	vcobj, ok = vc.(*VC)
	if !ok {
		log.Errorf("apiobjutils: error casting virtual cluster. type was: %t", vc)
		err = fmt.Errorf("error casting virtual cluster. type was: %t", vc)
	}
	return
}

// Given a cluster ID - returns both the cluster and a map of virtual cluster UUIDs to their VC objects
// the returned map is keyed by e virtual cluster name only
func LookupClusterAndItsVcs(clusterid string) (clusterobj *Cluster, vcs map[string]*VC, err error) {
	cluster, err := uconfig.Storage.GetObject(uconfig.Storage.Join(uconfig.HostsIndexBaseKey, clusterid), common.OptionDebuglevel(uconfig.DebugLevel))
	if err != nil {
		log.Errorf("LookupClusterAndItsVcs: error getting cluster (%s): %v", clusterid, err)
		err = fmt.Errorf("error getting cluster (%s): %v", clusterid, err)
		return
	}
	var ok bool
	clusterobj, ok = cluster.(*Cluster)
	if !ok {
		log.Errorf("apiobjutils: error casting cluster: %v", err)
		err = fmt.Errorf("error casting cluster: %v", err)
		return
	}
	prefixforcluster := VcGlobalPrefixForCluster(clusterid)
	vcsraw, err := uconfig.Storage.GetObjects(uconfig.Storage.Join(uconfig.VCIndexBaseKey, prefixforcluster), common.OptionDebuglevel(uconfig.DebugLevel), common.OptionNoTrailingSlash())
	if err != nil {
		log.Errorf("LookupClusterAndItsVcs: error getting virtual clusters for cluster (%s): %v", clusterid, err)
		err = fmt.Errorf("error getting virtual clusters for cluster (%s): %v", clusterid, err)
		return
	}
	vcs = make(map[string]*VC)
	for id, obj := range vcsraw {
		var ok bool
		vc, ok := obj.(*VC)
		if !ok {
			log.Errorf("apiobjutils: error casting virtual cluster: %v", err)
			err = fmt.Errorf("error casting virtual cluster: %v", err)
			return
		}
		// nameonly, found := strings.CutPrefix(prefixforcluster, id)
		// if !found {
		// 	log.Errorf("error finding virtual cluster name for id: %s", id)
		// 	err = fmt.Errorf("error finding virtual cluster name for id: %s", id)
		// 	return
		// }
		log.Debugf("Found virtual cluster IN DB: %s", id)
		vcs[id] = vc
	}
	return
}

func LookupVirtualClusterByGlobalName(clusterid string, vcname string) (vcobj *VC, err error) {
	vc, err := uconfig.Storage.GetObject(uconfig.Storage.Join(uconfig.VCIndexBaseKey, VcGlobalName(clusterid, vcname)))
	if err != nil {
		log.Errorf("LookupVirtualClusterByName: error getting virtual cluster (%s): %v", vcname, err)
		err = fmt.Errorf("error getting virtual cluster (%s): %v", vcname, err)
		return
	}
	var ok bool
	vcobj, ok = vc.(*VC)
	if !ok {
		if vc != nil {
			log.Errorf("apiobjutils: error casting virtual cluster. type was: %t", vc)
			err = fmt.Errorf("error casting virtual cluster. type was: %t", vc)
		}
	}
	return
}

func LookupTenantByUUID(tenantuuid string) (tenantobj *Tenant, err error) {
	tenant, err := uconfig.Storage.GetObject(uconfig.Storage.Join(uconfig.TenantsIndexBaseKey, tenantuuid))
	if err != nil {
		log.Errorf("LookupTenantByUUID: error getting tenant (%s): %v", tenantuuid, err)
		err = fmt.Errorf("error getting tenant (%s): %v", tenantuuid, err)
		return
	}

	if tenant == nil {
		log.Errorf("LookupTenantByUUID: tenant object is nil for (%s)", tenantuuid)
		return nil, fmt.Errorf("tenant object is nil for (%s)", tenantuuid)
	}

	var ok bool
	tenantobj, ok = tenant.(*Tenant)
	if !ok {
		log.Errorf("apiobjutils: error casting tenant: %v", err)
		err = fmt.Errorf("error casting tenant: %v", err)
	}
	return
}

func LookupTenantByUUIDForClusterImp(tenantuuid string) (tenantobj *Tenant, err error) {
	tenant, err := uconfig.Storage.GetObject(uconfig.Storage.Join(uconfig.TenantsIndexBaseKey, tenantuuid))
	if err != nil {
		log.Errorf("LookupTenantByUUID: error getting tenant (%s): %v", tenantuuid, err)
		err = fmt.Errorf("error getting tenant (%s): %v", tenantuuid, err)
		return
	}

	if tenant == nil {
		log.Errorf("LookupTenantByUUID: tenant object is nil for (%s)", tenantuuid)
		return nil, nil
	}

	var ok bool
	tenantobj, ok = tenant.(*Tenant)
	if !ok {
		log.Errorf("apiobjutils: error casting tenant: %v", err)
		err = fmt.Errorf("error casting tenant: %v", err)
	}

	return
}

func LookupTenantByName(tenantname string) (tenantobj *Tenant, err error) {
	tenant, err := uconfig.Storage.GetObjectByCollectionIndex(uconfig.TenantsIndexBaseKey, TENANT_BY_NAME_INDEX, tenantname)
	if err != nil {
		log.Errorf("LookupTenantByName: error getting tenant (%s): %v", tenantname, err)
		err = fmt.Errorf("error getting tenant (%s): %v", tenantname, err)
		return
	}

	if tenant == nil {
		log.Errorf("LookupTenantByName: object is nil for (%s)", tenantname)
		return nil, fmt.Errorf("object is nil for (%s)", tenantname)
	}

	var ok bool
	tenantobj, ok = tenant.(*Tenant)
	if !ok {
		log.Errorf("apiobjutils: error casting tenant. type was: %t", tenant)
		err = fmt.Errorf("error casting tenant. type was: %t", tenant)
	}
	return
}

// LookupTenantNameByVCId finds which tenant owns a specific virtual cluster by iterating through all tenants
func LookupTenantNameByVCId(vcId string) (tenantName string, err error) {
	allTenants, err := uconfig.Storage.GetObjects(uconfig.TenantsIndexBaseKey + "/")
	if err != nil {
		log.Errorf("LookupTenantNameByVCId: error listing tenants: %v", err)
		return "", fmt.Errorf("error listing tenants: %w", err)
	}

	for _, tenantObj := range allTenants {
		tenant, ok := tenantObj.(*Tenant)
		if !ok {
			continue
		}
		// Check if this tenant's VirtualClusters contains our VC
		if tenant.VirtualClusters != nil {
			for vcGlobalId := range tenant.VirtualClusters {
				if vcGlobalId == vcId {
					return tenant.Name, nil
				}
			}
		}
	}

	return "", fmt.Errorf("no tenant found owning VC %s", vcId)
}

// NOTE: removed legacy placeholder for LookupMyriagentIdByClusterUUID; see new implementation below

// writes out the cluster to the database
func (cluster *Cluster) Update() error {
	log.Debugf("cluster.Update (uuid: %s)", cluster.Uuid)
	mutators := make([]func(*common.StoreOpts), 0)
	mutators = append(mutators, common.Mutate(uconfig.HostsIndexBaseKey+"/"+cluster.Uuid, func(key string, obj *common.Unwrappable) (err error, dodel bool) {
		err = obj.Unwrap()
		if err != nil {
			return fmt.Errorf("error unwrapping object (%s): %v", key, err), false
		}
		clustera := SerWrapCluster(cluster)
		err = obj.Rewrap(clustera)
		if err != nil {
			return fmt.Errorf("error rewrapping object (%s): %v", key, err), false
		}
		return err, false
	}))
	mutators = append(mutators, common.OptionOrCreate())
	err := uconfig.Storage.MutateObjects(mutators...)
	if err != nil {
		err = log.WrapAndLogError("error updating cluster: %w", err)
		return err
	}
	return nil
}

// func MutateExistingVCObject(vc *VC, mutator common.MutateKVFunc) error {
// 	return uconfig.Storage.MutateObject(uconfig.Storage.Join(uconfig.VCIndexBaseKey, vc.Uuid), mutator)
// }

type VCMutator func(k string, vc *VC) error

func MutateExistingVCObject(vc *VC, mutator VCMutator) error {
	return uconfig.Storage.MutateObject(uconfig.Storage.Join(uconfig.VCIndexBaseKey, vc.Uuid), func(k string, obj *common.Unwrappable) (error, bool) {
		err := obj.Unwrap()
		if err != nil {
			return fmt.Errorf("error unwrapping object (%s): %w", k, err), false
		}
		vc, ok := obj.Obj().(*VC)
		if !ok {
			return fmt.Errorf("error casting virtual cluster"), false
		}
		err = mutator(k, vc)
		if err != nil {
			return fmt.Errorf("error running mutator: %w", err), false
		}
		vca := SerWrapVC(vc)
		err = obj.Rewrap(vca)
		if err != nil {
			return fmt.Errorf("error rewrapping object (%s): %w", k, err), false
		}
		return nil, false
	})
}

func MutateExistingVCObjectByUuid(vcuuid string, mutator VCMutator) error {
	return uconfig.Storage.MutateObject(uconfig.Storage.Join(uconfig.VCIndexBaseKey, vcuuid), func(k string, obj *common.Unwrappable) (error, bool) {
		err := obj.Unwrap()
		if err != nil {
			return fmt.Errorf("error unwrapping object (%s): %w", k, err), false
		}
		vc, ok := obj.Obj().(*VC)
		if !ok {
			return fmt.Errorf("error casting virtual cluster"), false
		}
		err = mutator(k, vc)
		if err != nil {
			return fmt.Errorf("error running mutator: %w", err), false
		}
		vca := SerWrapVC(vc)
		err = obj.Rewrap(vca)
		if err != nil {
			return fmt.Errorf("error rewrapping object (%s): %w", k, err), false
		}
		return nil, false
	})
}

func PatchClusterMDSpec(from *ClusterMDSpec, to *ClusterMDSpec) {
	if from != nil {
		to.DeployOn = from.DeployOn
		to.Clusters = from.Clusters
		to.ClustersExclude = from.ClustersExclude
	}
}

func PatchVCMDSpec(from *VCMDSpec, to *VCMDSpec) {
	if from != nil {
		log.VDebugf(2, "PatchVCMDSpec: from: PerCluster: %s, Vcs: %+v, VcsExclude: %+v, to: PerCluster: %s, Vcs: %+v, VcsExclude: %+v", from.PerCluster, from.Vcs, from.VcsExclude, to.PerCluster, to.Vcs, to.VcsExclude)
		to.PerCluster = from.PerCluster
		to.Vcs = from.Vcs
		to.VcsExclude = from.VcsExclude
	}
}

const (
	// just arrived not deployed
	METADEPLOYMENT_STATUS_NEW      = "new"
	METADEPLOYMENT_STATUS_DEPLOYED = "deployed"
	METADEPLOYMENT_STATUS_FAILED   = "failed"
	// in the deployment process
	METADEPLOYMENT_STATUS_PENDING = "pending"
	// deployed by has a new version
	METADEPLOYMENT_STATUS_DELETE_PENDING = "deleted-pending"

	CLUSTER_DEPLOY_ON_ALL = "all"
)

func ComputeMetaDeploymentStatusFromChildren(md *MetaDeployment) string {
	if md == nil || len(md.Deployments) == 0 {
		return METADEPLOYMENT_STATUS_DEPLOYED
	}

	allOk := true
	hasFailed := false
	hasPending := false

	for _, dep := range md.Deployments {
		switch dep.Status {
		case TRACK8S_FAILED:
			hasFailed = true
			allOk = false
		case TRACK8S_OK:
			// ok, continue checking others
		case TRACK8S_PENDING, TRACK8S_UNCLEAR, TRACK8S_CHECKING, STATUS_NEW, STATUS_RETRYING:
			hasPending = true
			allOk = false
		default:
			// For any other unknown status, treat as pending
			if dep.Status != "" {
				hasPending = true
				allOk = false
			}
		}
	}

	if hasFailed {
		return METADEPLOYMENT_STATUS_FAILED
	}
	if hasPending || !allOk {
		return METADEPLOYMENT_STATUS_PENDING
	}
	return METADEPLOYMENT_STATUS_DEPLOYED
}

func NewMetaDeployment(id string) *MetaDeployment {
	return &MetaDeployment{
		Apiver:  APIOBJECTS_VER,
		Uuid:    id,
		Created: int64(time.Now().UnixNano()),
		Status:  METADEPLOYMENT_STATUS_NEW,
	}
}

// update a MetaDeployment from an inbound request without updating anything which
// should never be updated
func PatchMetaDeployment(from *MetaDeployment, to *MetaDeployment) {
	to.Apiver = from.Apiver
	to.Name = from.Name
	to.TenantUuid = from.TenantUuid
	if to.Uuid == "" {
		to.Uuid = uuid.New().String()
	}
	to.Description = from.Description
	if to.Clusters == nil && from.Clusters != nil {
		to.Clusters = &ClusterMDSpec{}
	}
	if to.VirtualClusters == nil && from.VirtualClusters != nil {
		to.VirtualClusters = &VCMDSpec{}
	}
	PatchClusterMDSpec(from.Clusters, to.Clusters)
	PatchVCMDSpec(from.VirtualClusters, to.VirtualClusters)
	for fdeploymentkey, fdeployment := range from.Deployments {
		if to.Deployments == nil {
			to.Deployments = make(map[string]*K8SDeployment)
		}
		todep, ok := to.Deployments[fdeploymentkey]
		if ok {
			if strings.Compare(todep.DeploymentTxt, fdeployment.DeploymentTxt) != 0 {
				todep.DeploymentTxt = fdeployment.DeploymentTxt
				todep.Version++
			}
			todep.Clusters = fdeployment.Clusters
			todep.VirtualClusters = fdeployment.VirtualClusters
		} else {
			to.Deployments[fdeploymentkey] = fdeployment
		}
		log.Debugf("PatchMetaDeployment: deployment key: %s deployments: %+v", fdeploymentkey, to.Deployments[fdeploymentkey])
	}
	log.Debugf("PatchMetaDeployment: to: %+v", to)
}

// Updates or creates a MetaDeployment object and places in storage
func UpdateMetaDeployment(tenant *Tenant, md *MetaDeployment) (ret *MetaDeployment, mdIndexName string, err error) {
	if md == nil {
		return nil, "", fmt.Errorf("no meta deployment provided")
	}
	// if md.Uuid == "" {
	// 	return nil, fmt.Errorf("no meta deployment uuid provided")
	// }

	mdIndexName = MetaDeploymentGlobalName(tenant.Uuid, md.Name)

	var updatemd *MetaDeployment
	newuuid := mdIndexName
	mutator := func(key string, obj *common.Unwrappable) (err error, dodelete bool) {
		err = obj.Unwrap()
		if err != nil {
			err = fmt.Errorf("error unwrapping object: %v - here %s", err, log.Loc(log.StackLevel(2)))
			return
		}
		var ok bool
		updatemd, ok = obj.Obj().(*MetaDeployment)
		if ok {
			PatchMetaDeployment(md, updatemd)
		} else {
			if updatemd == nil {
				updatemd = NewMetaDeployment(newuuid)
				PatchMetaDeployment(md, updatemd)
			} else {
				err = fmt.Errorf("error casting meta deployment")
				return
			}
		}
		err = obj.Rewrap(SerWrapMD(updatemd))
		if err != nil {
			err = fmt.Errorf("error rewrapping object: %v - here %s", err, log.Loc(log.StackLevel(2)))
		}
		return
	}
	err = uconfig.Storage.MutateObject(uconfig.Storage.Join(uconfig.MetaDeploymentsBaseKey, mdIndexName), mutator, common.OptionDebuglevel(2), common.OptionOrCreate())
	if err != nil {
		err = fmt.Errorf("error updating meta deployment: %v", err)
	}
	if err != nil {
		return nil, "", err
	} else {
		return updatemd, mdIndexName, nil
	}
}

type MDMutator func(k string, to *MetaDeployment) error

func MutateExistingMetaDeployment(md *MetaDeployment, mutateFn MDMutator) error {
	return uconfig.Storage.MutateObject(uconfig.Storage.Join(uconfig.MetaDeploymentsBaseKey, md.Uuid), func(k string, obj *common.Unwrappable) (error, bool) {
		err := obj.Unwrap()
		if err != nil {
			return fmt.Errorf("error unwrapping object (%s): %w", k, err), false
		}
		var ok bool
		md, ok = obj.Obj().(*MetaDeployment)
		if !ok {
			return fmt.Errorf("error casting MetaDeployment"), false
		}
		err = mutateFn(k, md)
		if err != nil {
			return fmt.Errorf("error running mutator: %w", err), false
		}
		mda := SerWrapMD(md)
		err = obj.Rewrap(mda)
		if err != nil {
			return fmt.Errorf("error rewrapping object (%s): %w", k, err), false
		}
		return nil, false
	})
}

func DeleteMetaDeploymentObject(md *MetaDeployment) (err error) {
	return uconfig.Storage.Delete(uconfig.Storage.Join(uconfig.MetaDeploymentsBaseKey, md.Uuid))
}

// Marks the meta deployment for deletion
func MarkMDForDeletion(tenant *Tenant, md *MetaDeployment) (ret *MetaDeployment, mdIndexName string, err error) {
	if md == nil {
		return nil, "", fmt.Errorf("no meta deployment provided")
	}
	// if md.Uuid == "" {
	// 	return nil, fmt.Errorf("no meta deployment uuid provided")
	// }

	mdIndexName = MetaDeploymentGlobalName(tenant.Uuid, md.Name)

	var updatemd *MetaDeployment
	// newuuid := mdIndexName
	mutator := func(key string, obj *common.Unwrappable) (err error, dodelete bool) {
		err = obj.Unwrap()
		if err != nil {
			err = fmt.Errorf("error unwrapping object: %v - here %s", err, log.Loc(log.StackLevel(2)))
			return
		}
		var ok bool
		updatemd, ok = obj.Obj().(*MetaDeployment)
		if ok {
			//			PatchMetaDeployment(md, updatemd)
			updatemd.Status = METADEPLOYMENT_STATUS_DELETE_PENDING
		} else {
			if updatemd == nil {
				return fmt.Errorf("MD not found"), false
				// updatemd = NewMetaDeployment(newuuid)
				// PatchMetaDeployment(md, updatemd)
			} else {
				err = fmt.Errorf("error casting meta deployment")
				return
			}
		}
		err = obj.Rewrap(SerWrapMD(updatemd))
		if err != nil {
			err = fmt.Errorf("error rewrapping object: %v - here %s", err, log.Loc(log.StackLevel(2)))
		}
		return
	}
	err = uconfig.Storage.MutateObject(uconfig.Storage.Join(uconfig.MetaDeploymentsBaseKey, mdIndexName), mutator, common.OptionDebuglevel(2), common.OptionOrCreate())
	if err != nil {
		err = fmt.Errorf("error updating meta deployment: %v", err)
	}
	if err != nil {
		return nil, "", err
	} else {
		return updatemd, mdIndexName, nil
	}
}

// looks up a meta deployment by its global name - which is created with MetaDeploymentGlobalName()
func LookupMetaDeploymentByGlobalId(id string) (md *MetaDeployment, err error) {
	obj, err := uconfig.Storage.GetObject(uconfig.Storage.Join(uconfig.MetaDeploymentsBaseKey, id))
	if err != nil {
		log.Errorf("LookupMetaDeploymentByGlobalName: error getting meta deployment (%s): %v", id, err)
		err = fmt.Errorf("error getting meta deployment (%s): %v", id, err)
		return
	}
	var ok bool
	md, ok = obj.(*MetaDeployment)
	if !ok {
		if md != nil {
			log.Errorf("apiobjutils: error casting meta deployment: %v", err)
			err = fmt.Errorf("error casting meta deployment: %v", err)
		}
	}
	return
}

type MetaDeploymentPredicate func(md *MetaDeployment) bool

func matchByDeploymentName(allowedNames []string) MetaDeploymentPredicate {
	allowedNameSet := make(map[string]bool, len(allowedNames))
	for _, name := range allowedNames {
		allowedNameSet[name] = true
	}
	return func(md *MetaDeployment) bool {
		return allowedNameSet[md.Name]
	}
}

func matchByDeploymentId(allowedIds []string) MetaDeploymentPredicate {
	allowedIdSet := make(map[string]bool, len(allowedIds))
	for _, deploymentId := range allowedIds {
		allowedIdSet[deploymentId] = true
	}
	return func(md *MetaDeployment) bool {
		return allowedIdSet[md.Uuid]
	}
}

func matchByTenantName(allowedTenantNames []string) MetaDeploymentPredicate {
	allowedTenantNameSet := make(map[string]bool, len(allowedTenantNames))
	for _, tenantName := range allowedTenantNames {
		allowedTenantNameSet[tenantName] = true
	}
	return func(md *MetaDeployment) bool {
		tenant, lookupErr := LookupTenantByUUID(md.TenantUuid)
		if lookupErr != nil || tenant == nil {
			log.Errorf("matchByTenantName: error looking up tenant %s: %v", md.TenantUuid, lookupErr)
			return false
		}
		return allowedTenantNameSet[tenant.Name]
	}
}

func matchByTenantUUID(allowedTenantUUIDs []string) MetaDeploymentPredicate {
	allowedTenantUUIDSet := make(map[string]bool, len(allowedTenantUUIDs))
	for _, tenantUUID := range allowedTenantUUIDs {
		allowedTenantUUIDSet[tenantUUID] = true
	}
	return func(md *MetaDeployment) bool {
		return allowedTenantUUIDSet[md.TenantUuid]
	}
}

func matchByClusterName(allowedClusterNames []string) MetaDeploymentPredicate {
	allowedClusterNameSet := make(map[string]bool, len(allowedClusterNames))
	for _, clusterName := range allowedClusterNames {
		allowedClusterNameSet[clusterName] = true
	}
	return func(md *MetaDeployment) bool {
		// Level 1: MD-level cluster spec (applies to all deployments in this MD)
		if md.Clusters != nil {
			if md.Clusters.DeployOn != "" && md.Clusters.DeployOn != CLUSTER_DEPLOY_ON_ALL && allowedClusterNameSet[md.Clusters.DeployOn] {
				return true
			}
			for _, clusterTarget := range md.Clusters.Clusters {
				if clusterTarget != nil && allowedClusterNameSet[clusterTarget.Name] {
					return true
				}
			}
		}
		// Level 2: Per-deployment cluster targets (overrides per K8SDeployment)
		for _, deployment := range md.Deployments {
			for _, clusterTarget := range deployment.Clusters {
				if clusterTarget != nil && allowedClusterNameSet[clusterTarget.Name] {
					return true
				}
			}
			for _, vcTarget := range deployment.VirtualClusters {
				if vcTarget != nil && allowedClusterNameSet[vcTarget.ClusterName] {
					return true
				}
			}
		}
		return false
	}
}

func matchByVCName(allowedVCNames []string) MetaDeploymentPredicate {
	allowedVCNameSet := make(map[string]bool, len(allowedVCNames))
	for _, vcName := range allowedVCNames {
		allowedVCNameSet[vcName] = true
	}
	return func(md *MetaDeployment) bool {
		// Level 1: MD-level VC spec (applies to all deployments in this MD)
		if md.VirtualClusters != nil {
			for _, vcTarget := range md.VirtualClusters.Vcs {
				if vcTarget != nil && allowedVCNameSet[vcTarget.Name] {
					return true
				}
			}
		}
		// Level 2: Per-deployment VC targets (overrides per K8SDeployment)
		for _, deployment := range md.Deployments {
			for _, vcTarget := range deployment.VirtualClusters {
				if vcTarget != nil && allowedVCNameSet[vcTarget.Name] {
					return true
				}
			}
		}
		return false
	}
}

func buildMetaDeploymentPredicates(filter *MetaDeploymentFilter) []MetaDeploymentPredicate {
	var predicates []MetaDeploymentPredicate
	if len(filter.ByDeploymentName) > 0 {
		predicates = append(predicates, matchByDeploymentName(filter.ByDeploymentName))
	}
	if len(filter.ByDeploymentId) > 0 {
		predicates = append(predicates, matchByDeploymentId(filter.ByDeploymentId))
	}
	if len(filter.ByTenantName) > 0 {
		predicates = append(predicates, matchByTenantName(filter.ByTenantName))
	}
	if len(filter.ByTenantUUID) > 0 {
		predicates = append(predicates, matchByTenantUUID(filter.ByTenantUUID))
	}
	if len(filter.ByClusterName) > 0 {
		predicates = append(predicates, matchByClusterName(filter.ByClusterName))
	}
	if len(filter.ByVCName) > 0 {
		predicates = append(predicates, matchByVCName(filter.ByVCName))
	}
	return predicates
}

func metaDeploymentMatchesAllPredicates(md *MetaDeployment, predicates []MetaDeploymentPredicate) bool {
	for _, predicate := range predicates {
		if !predicate(md) {
			return false
		}
	}
	return true
}

func ListMetaDeployments(filter *MetaDeploymentFilter) (ret []*MetaDeployment, err error) {
	all, err := uconfig.Storage.GetObjects(uconfig.MetaDeploymentsBaseKey+"/", common.OptionDebuglevel(uconfig.DebugLevel))
	if err != nil {
		return nil, fmt.Errorf("error listing meta deployments: %w", err)
	}

	var activePredicates []MetaDeploymentPredicate
	if filter != nil {
		activePredicates = buildMetaDeploymentPredicates(filter)
		log.Debugf("ListMetaDeployments: built %d active predicates from filter", len(activePredicates))
	}

	for id, obj := range all {
		log.Debugf("Found MetaDeployment: %s", id)
		md, ok := obj.(*MetaDeployment)
		if !ok {
			log.Errorf("ListMetaDeployments: error casting meta deployment for id %s", id)
			continue
		}

		if metaDeploymentMatchesAllPredicates(md, activePredicates) {
			ret = append(ret, md)
		}
	}
	return
}

func RemoveVCReferenceFromAllTenants(vcGlobalName string, pr TranscriptPrinter) (err error) {
	// First, list all tenants
	all, err := uconfig.Storage.GetObjects(uconfig.TenantsIndexBaseKey+"/", common.OptionDebuglevel(uconfig.DebugLevel))
	if err != nil {
		pr.Errorf("error listing tenants: %w", err)
		return fmt.Errorf("error listing tenants: %w", err)
	}

	// Create mutators for each tenant that has the VC
	mutators := []func(*common.StoreOpts){}

	for tenantId, obj := range all {
		tenant, ok := obj.(*Tenant)
		if !ok {
			pr.Printf("Error casting tenant object %s", tenantId)
			log.Warnf("Error casting tenant object %s", tenantId)
			continue
		}

		// Skip if tenant has no VCs
		if len(tenant.VirtualClusters) == 0 {
			continue
		}

		// Check if tenant has reference to this VC
		needsUpdate := false
		for _, vcId := range tenant.VirtualClusters {
			if vcId != nil && VcGlobalName(vcId.ClusterUuid, vcId.Name) == vcGlobalName {
				// delete(tenant.VirtualClusters, vcKey)
				needsUpdate = true
				pr.Printf("Found VC reference %s from tenant %s", vcGlobalName, tenant.Name)
				log.Debugf("Found VC reference %s from tenant %s", vcGlobalName, tenant.Name)
			}
		}

		// Add mutator if tenant needs updating
		if needsUpdate {
			tenantKey := uconfig.Storage.Join(uconfig.TenantsIndexBaseKey, tenantId)
			mutators = append(mutators, common.Mutate(tenantKey, func(key string, obj *common.Unwrappable) (error, bool) {
				err := obj.Unwrap()
				if err != nil {
					pr.Errorf("error unwrapping tenant %s: %w", key, err)
					return fmt.Errorf("error unwrapping tenant %s: %w", key, err), false
				}

				tenant2, ok := obj.Obj().(*Tenant)
				if !ok {
					pr.Errorf("error casting tenant %s: %w", key, err)
					return fmt.Errorf("error casting tenant %s: %w", key, err), false
				}
				mutated := false
				for vcKey, vcId := range tenant2.VirtualClusters {
					if vcId != nil && VcGlobalName(vcId.ClusterUuid, vcId.Name) == vcGlobalName {
						mutated = true
						delete(tenant2.VirtualClusters, vcKey)
						pr.Printf("Removing VC reference %s from tenant %s", vcGlobalName, tenant.Name)
						log.Debugf("Removing VC reference %s from tenant %s", vcGlobalName, tenant.Name)
					}

				}
				if mutated {
					tenantObj := SerWrapTenant(tenant2)
					err = obj.Rewrap(tenantObj)
					if err != nil {
						pr.Errorf("error rewrapping tenant %s: %w", key, err)
						return fmt.Errorf("error rewrapping tenant %s: %w", key, err), false
					} else {
						pr.Debugf("mutated tenant %s", key)
						return nil, false
					}
				}
				return nil, false
			}))
		}
	}

	// No tenants need updating
	if len(mutators) == 0 {
		pr.Printf("No tenants need updating")
		return nil
	}

	// Update all tenants in a single transaction
	err = uconfig.Storage.MutateObjects(mutators...)
	if err != nil {
		pr.Errorf("error updating tenants: %w", err)
		return fmt.Errorf("error updating tenants: %w", err)
	}
	pr.Printf("Removed VC reference %s from all tenants", vcGlobalName)
	return nil
}

func StorePendingLogin(pl *PendingLogin, store common.Storage) error {
	pla := SerWrapPendingLogin(pl)
	err := store.PutObject(uconfig.Storage.Join(PENDING_LOGIN_KEY, pl.Securecode), pla)
	if err != nil {
		return fmt.Errorf("error storing pending login: %w", err)
	}
	return nil
}

func LookupPendingLoginBySecureCode(code string, store common.Storage) (ret *PendingLogin, err error) {
	obj, err := store.GetObject(uconfig.Storage.Join(PENDING_LOGIN_KEY, code))
	if err != nil {
		return nil, fmt.Errorf("error getting pending login: %w", err)
	}
	var ok bool
	ret, ok = obj.(*PendingLogin)
	if !ok {
		log.Errorf("apiobjutils: error casting pending login: %v", err)
		return nil, fmt.Errorf("error casting pending login: %v", err)
	}
	// sanity check
	if ret != nil && ret.Securecode == code {
		return ret, nil
	}
	return nil, nil
}

func ClusterUuidToShortForm(clusteruuid string) (ret string, err error) {
	// Parse the UUID
	u, err := uuid.Parse(clusteruuid)
	if err != nil {
		return "", err
	}

	// Get raw bytes from UUID
	raw := u[:]
	ret = utils.EncodeBytesToAlphabet(raw, utils.Base58Alphabet)
	return
}

// ShortFormToClusterUuid decodes a Base58-encoded short UUID string
// back into a full standard UUID string (with dashes).
func ShortFormToClusterUuid(shortform string) (string, error) {
	// Decode from custom Base58
	raw, err := utils.DecodeStringFromAlphabet(shortform, utils.Base58Alphabet)
	if err != nil {
		return "", err
	}

	if len(raw) != 16 {
		return "", fmt.Errorf("decoded short form is %d bytes, expected 16", len(raw))
	}

	// Convert bytes to a google/uuid
	u, err := uuid.FromBytes(raw)
	if err != nil {
		return "", err
	}

	// Return the standard representation (with dashes)
	return u.String(), nil
}

// if the clusteruuid is a normal UUID, return it. Otherwise, decode from short form.
// return an error if the short form is invalid.
func IfFromShortFormClusterUuid(clusteruuid string) (ret string, err error) {
	// 1) Check if clusteruuid is a valid (normal) UUID:
	if _, err = uuid.Parse(clusteruuid); err == nil {
		// Already a normal UUID (with or without dashes)
		return clusteruuid, nil
	}

	// 2) Not a normal UUID. Try decoding from short form (Base58).
	ret, err = ShortFormToClusterUuid(clusteruuid)
	if err != nil {
		return "", fmt.Errorf("failed to decode short form: %w", err)
	}
	return
}

func LookupHookById(id string) (hook *Hook, err error) {
	obj, err := uconfig.Storage.GetObject(uconfig.Storage.Join(tunables.GetHookBaseIndexKey(), id))
	if err != nil {
		log.Errorf("LookupHookById: error getting hook (%s): %v", id, err)
		err = fmt.Errorf("error getting hook (%s): %v", id, err)
		return
	}
	var ok bool
	hook, ok = obj.(*Hook)
	if !ok {
		log.Errorf("apiobjutils: error casting hook: %v", err)
		err = fmt.Errorf("error casting hook: %v", err)
	}
	return
}

// Simple ephemeral lock helpers (placeholder; implement with storage leasing in production)
// NOTE: Placeholder functions removed (no generic Exists / tunables key available)

func ReleaseEphemeralLock(key string) {
	if uconfig == nil || uconfig.Storage == nil {
		return
	}
	_ = uconfig.Storage.Delete(key)
}

// Task ack lookup (placeholder)
// Placeholder: task ack storage key not defined yet
func LookupTaskAck(taskId string) (done bool, ok bool, err error) { return false, false, nil }

// StoreClusterToAgentMapping stores cluster→myriagentId mapping in storage
func StoreClusterToAgentMapping(clusteruuid string, myriagentId string) error {
	if uconfig == nil || uconfig.Storage == nil {
		return fmt.Errorf("storage not initialized")
	}
	if clusteruuid == "" || myriagentId == "" {
		return fmt.Errorf("clusteruuid and myriagentId are required")
	}
	key := uconfig.Storage.Join(tunables.GetClusterAgentMapBaseKey(), clusteruuid)
	return uconfig.Storage.Put(key, []byte(myriagentId), common.OptionDebuglevel(uconfig.DebugLevel))
}

// LookupMyriagentIdByClusterUUID returns the myriagentId for a given cluster
func LookupMyriagentIdByVCId(vcUuid string) (string, bool, error) {

	if uconfig == nil || uconfig.Storage == nil {
		return "", false, fmt.Errorf("storage not initialized")
	}
	vcobj, err := LookupVirtualClusterById(vcUuid)
	if err != nil {
		return "", false, err
	}
	if vcobj == nil {
		return "", false, fmt.Errorf("virtual cluster object is nil")
	}

	if vcobj.ClusterUuid == "" {
		return "", false, fmt.Errorf("clusteruuid is empty for the given virtual cluster")
	}
	key := uconfig.Storage.Join(tunables.GetClusterAgentMapBaseKey(), vcobj.ClusterUuid)
	data, err := uconfig.Storage.Get(key, common.OptionDebuglevel(uconfig.DebugLevel), common.OptionOrCreate())
	if err != nil {
		if len(data) == 0 {
			return "", false, nil
		}
		return "", false, err
	}
	if len(data) == 0 {
		return "", false, nil
	}
	return string(data), true, nil
}

type HookMutator func(key string, hookobj *Hook) (hookout *Hook, err error, dodelete bool)

func UpdateOrCreateHook(hook *Hook, mutator HookMutator) (err error) {
	err = uconfig.Storage.MutateObject(uconfig.Storage.Join(tunables.GetHookBaseIndexKey(), hook.Id), func(key string, obj *common.Unwrappable) (error, bool) {
		err := obj.Unwrap()
		if err != nil {
			return fmt.Errorf("error unwrapping object (%s): %w", key, err), false
		}
		var dodelete bool
		hookin, ok := obj.Obj().(*Hook)
		if !ok {
			if obj.Obj() == nil {
				hookin, _, dodelete = mutator(key, nil)
				if dodelete {
					return nil, true
				}
			} else {
				return fmt.Errorf("error casting hook"), false
			}
			if hookin != nil {
				hookout := SerWrapHook(hookin)
				err = obj.Rewrap(hookout)
				if err != nil {
					return fmt.Errorf("error rewrapping object (%s): %w", key, err), false
				}
			}
			return nil, false
		} else {
			hookin, err, dodelete = mutator(key, hookin)
			if dodelete {
				return nil, true
			}
			if err != nil {
				return fmt.Errorf("error running mutator: %w", err), false
			}
			hookout := SerWrapHook(hookin)
			err = obj.Rewrap(hookout)
			if err != nil {
				return fmt.Errorf("error rewrapping object (%s): %w", key, err), false
			}
			return nil, false
		}
	}, common.OptionDebuglevel(2), common.OptionOrCreate())
	if err != nil {
		return fmt.Errorf("error updating or creating hook: %w", err)
	}
	return
}

func GetHooks() (hooks []*Hook, err error) {
	var all map[string]interface{}
	all, err = uconfig.Storage.GetObjects(uconfig.Storage.Join(tunables.GetHookBaseIndexKey(), "/"), common.OptionDebuglevel(uconfig.DebugLevel))
	if err != nil {
		log.Errorf("GetHooks: error getting hooks: %v", err)
		err = fmt.Errorf("error getting hooks: %v", err)
		return
	}
	for _, obj := range all {
		var ok bool
		hook, ok := obj.(*Hook)
		if !ok {
			log.Errorf("apiobjutils: error casting hook: %v", err)
			err = fmt.Errorf("error casting hook: %v", err)
			return
		}
		hooks = append(hooks, hook)
	}
	return
}

func DeleteHook(hook *Hook) (err error) {
	return uconfig.Storage.Delete(uconfig.Storage.Join(tunables.GetHookBaseIndexKey(), hook.Id))
}

func AppendStringFlag(in string, flag string) (ret string) {
	vals := strings.Split(in, ",")
	flags := make(map[string]struct{})
	for _, v := range vals {
		if v != "" {
			flags[v] = struct{}{}
		}
	}
	flags[flag] = struct{}{}
	ret = strings.Join(utils.Keys(flags), ",")
	return
}

// will remove the flag it it exists
// will return with err if the flag is not found
// but will return original string on error or otherwise the string
// with the flag removed
func RemoveStringFlag(in string, flag string) (ret string, err error) {
	vals := strings.Split(in, ",")
	flags := make(map[string]struct{})
	for _, v := range vals {
		flags[v] = struct{}{}
	}
	_, ok := flags[flag]
	if !ok {
		err = fmt.Errorf("flag not found")
	} else {
		delete(flags, flag)
	}
	ret = strings.Join(utils.Keys(flags), ",")
	return
}

// PopulateDeployedClustersAndVirtualClusters populates the Clusters and VirtualClusters fields
// with the actual clusters and virtual clusters that the MetaDeployment is deployed on
// This should be called during deployment, not during listing
func PopulateDeployedClustersAndVirtualClusters(md *MetaDeployment, deployedClusters []*Cluster, deployedVirtualClusters []*VC) error {
	// Initialize clusters and virtual clusters if they don't exist
	if md.Clusters == nil {
		md.Clusters = &ClusterMDSpec{}
	}
	if md.VirtualClusters == nil {
		md.VirtualClusters = &VCMDSpec{}
	}

	// Clear the lists to be populated with actual deployment data
	md.Clusters.Clusters = []*ClusterId{}
	md.VirtualClusters.Vcs = []*ClusterId{}

	// Populate with the clusters that were actually deployed on
	for _, cluster := range deployedClusters {
		if cluster != nil {
			md.Clusters.Clusters = append(md.Clusters.Clusters, &ClusterId{
				Name: cluster.Name,
				Uuid: cluster.Uuid,
			})
		}
	}

	// Populate with the virtual clusters that were actually deployed on
	for _, vc := range deployedVirtualClusters {
		if vc != nil {
			md.VirtualClusters.Vcs = append(md.VirtualClusters.Vcs, &ClusterId{
				Name: vc.Name,
				Uuid: vc.Uuid,
			})
		}
	}

	return nil
}
