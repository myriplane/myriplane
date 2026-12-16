// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package v1

import (
	"fmt"
	"time"
)

const (
	CLUSTER_DEFERRED_RESPONSE_IMPORT_CLUSTER = "import_cluster"
	CLUSTER_DEFERRED_RESPONSE_NEW_VC         = "new_vc"
	CLUSTER_DEFERRED_RESPONSE_DEL_VC         = "del_cvc"
	MD_DEFERRED_RESPONSE_PATCH_MD            = "PATCH_MD"
	MD_DEFERRED_RESPONSE_HOOK                = "RUN_HOOK"
	MD_DEFERRED_RESPONSE_HOOK_CANCELLATION   = "CANCEL_HOOK"
	MD_DEFERRED_RESPONSE_GET_PODS            = "GET_PODS"

	DELETED_SUBKEY_VC = "deleted"
)

func MarkVcAsDeleted(clusterid string, vcname string) (err error) {
	deleted_key := uconfig.Storage.Join(uconfig.VCIndexBaseKey, DELETED_SUBKEY_VC, VcGlobalName(clusterid, vcname))
	deleted_obj := &ClusterDeletedMarker{
		ClusterUuid: clusterid,
		VcName:      vcname,
		DeletedAt:   uint64(time.Now().Unix()),
	}
	err = uconfig.Storage.PutObject(deleted_key, SerWrapClusterDeletedMarker(deleted_obj))
	if err != nil {
		log.Errorf("MarkVcAsDeleted: error setting deleted object (%s): %v", deleted_key, err)
		err = fmt.Errorf("error setting deleted object (%s): %v", deleted_key, err)
		return
	}
	return
}

func UnmarkVcAsDeleted(clusterid string, vcname string) (err error) {
	deleted_key := uconfig.Storage.Join(uconfig.VCIndexBaseKey, DELETED_SUBKEY_VC, VcGlobalName(clusterid, vcname))
	err = uconfig.Storage.Delete(deleted_key)
	if err != nil {
		log.Errorf("UnmarkVcAsDeleted: error deleting deleted object (%s): %v", deleted_key, err)
		err = fmt.Errorf("error deleting deleted object (%s): %v", deleted_key, err)
		return
	}
	return
}

func IsVcMarkedAsDeleted(clusterid string, vcname string) (ismarked bool, marker *ClusterDeletedMarker, err error) {
	deleted_key := uconfig.Storage.Join(uconfig.VCIndexBaseKey, DELETED_SUBKEY_VC, VcGlobalName(clusterid, vcname))
	deleted_obj, err := uconfig.Storage.GetObject(deleted_key)
	if err != nil {
		log.Errorf("IsVcMarkedAsDeleted: error getting deleted object (%s): %v", deleted_key, err)
		err = fmt.Errorf("error getting deleted object (%s): %v", deleted_key, err)
		return
	}
	if deleted_obj == nil {
		return false, nil, nil
	}
	deleted_obj, ok := deleted_obj.(*ClusterDeletedMarker)
	if !ok {
		log.Errorf("IsVcMarkedAsDeleted: error casting deleted object (%s): %v", deleted_key, err)
		err = fmt.Errorf("error casting deleted object (%s): %v", deleted_key, err)
		return
	} else {
		ismarked = true
		marker = deleted_obj.(*ClusterDeletedMarker)
	}
	return
}
