// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package v1

import (
	"errors"
	"fmt"
	"strings"
	"time"

	tunables "github.com/myriplane/pkg/apitunables/v1"
	"github.com/myriplane/pkg/store/common"
)

const (
	// TrackedK8SObj.DeploymentStatus valid values:
	// PENDING, OK, FAILED, DELETING, DELETED, CANCELLED
	TRACK8S_PENDING   = "pending"
	TRACK8S_CHECKING  = "checking"
	TRACK8S_OK        = "ok"
	TRACK8S_MISSING   = "missing" // can't find the object in the cluster
	TRACK8S_FAILED    = "failed"
	TRACK8S_DELETING  = "deleting"
	TRACK8S_DELETED   = "deleted"
	TRACK8S_CANCELLED = "cancelled"
	TRACK8S_UNCLEAR   = "unclear"

	EncodedClusterNamespace = "_cluster_"
)

// we use '$' as the delimetter between fields here b/c typically '$' is not allowed in these fields
// in K8s
func EncodeTrackedObjectName(namespace string, kind string, name string) (string, error) {
	// ensure that none of the fields have '$' in them
	if strings.Contains(namespace, "$") {
		return "", errors.New("namespace cannot contain '$'")
	}
	if strings.Contains(kind, "$") {
		return "", errors.New("kind cannot contain '$'")
	}
	if strings.Contains(name, "$") {
		return "", errors.New("name cannot contain '$'")
	}
	return namespace + "$" + kind + "$" + name, nil
}

func DecodeTrackedObjectName(trackedObjectName string) (namespace string, kind string, name string) {
	parts := strings.Split(trackedObjectName, "$")
	if len(parts) != 3 {
		return "", "", ""
	}
	return parts[0], parts[1], parts[2]
}

func EncodeTrackK8sGlobalIndexName(clusterid string, vcname string, namespace string, kind string, name string) (string, error) {
	if clusterid == "" || vcname == "" {
		return "", fmt.Errorf("clusterid or vcname is empty")
	}
	// Use a placeholder to distinguish from namespaced resources
	encodedNamespace := namespace
	if encodedNamespace == "" {
		encodedNamespace = EncodedClusterNamespace
	}
	s, err := EncodeTrackedObjectName(encodedNamespace, kind, name)
	if err == nil {
		s = fmt.Sprintf("%s.%s", VcGlobalName(clusterid, vcname), s)
	}
	return s, err
}

// creates a prefix for a tracked k8s object based on the cluster and vc
// which can be used to find all objcect belonging to a cluster/vc pair
func EncodeTrackedK8sPrefixByClusterVc(clusterid, vcname string) string {
	return fmt.Sprintf("%s.", VcGlobalName(clusterid, vcname))
}

func DecodeTrackK8sGlobalIndexName(encoded string) (clusterid, vcname, namespace, kind, name string, err error) {
	// 1. Split off everything before/after the first '.'
	dotIndex := strings.Index(encoded, ".")
	if dotIndex < 0 {
		return "", "", "", "", "", fmt.Errorf("could not find '.' in encoded index name: %s", encoded)
	}

	prefix := encoded[:dotIndex]      // This should be something like "clusterID.vcName"
	remainder := encoded[dotIndex+1:] // This should be "namespace$kind$name"

	// 2. Split the prefix by '.' to separate clusterid and vcname.
	parts := strings.SplitN(prefix, ".", 2)
	if len(parts) != 2 {
		return "", "", "", "", "", fmt.Errorf("prefix %q must be of the form \"clusterid.vcname\"", prefix)
	}
	clusterid = parts[0]
	vcname = parts[1]

	// 3. Decode the remainder using DecodeTrackedObjectName.
	ns, kd, nm := DecodeTrackedObjectName(remainder)
	if ns == "" && kd == "" && nm == "" {
		return "", "", "", "", "", fmt.Errorf("invalid tracked object remainder: %s", remainder)
	}

	// 4. Assign them to the return variables.
	// Convert placeholder back to empty string for cluster-scoped resources
	if ns == EncodedClusterNamespace {
		ns = ""
	}
	namespace = ns
	kind = kd
	name = nm

	return clusterid, vcname, namespace, kind, name, nil
}

// this is the 'incluster' tracking name (it does not include the cluster+vc so therefore is not the global index)
func (t *TrackedK8SObj) GetTrackedName() (string, error) {
	return EncodeTrackedObjectName(t.Namespace, t.Kind, t.Name)
}

func (t *TrackedK8SObj) GetGlobalIndexName() (string, error) {
	return EncodeTrackK8sGlobalIndexName(t.ClusterUuid, t.VcName, t.Namespace, t.Kind, t.Name)
}

// This updates 'existing' with information from 'newobj'
func UpdateTrackedObj(updatethis *TrackedK8SObj, newobj *TrackedK8SObj) {
	if newobj == nil {
		log.Errorf("newobj is nil!!!")
		return
	}
	if newobj.Namespace != "" {
		updatethis.Namespace = newobj.Namespace
	}
	if newobj.Name != "" {
		updatethis.Name = newobj.Name
	}
	if updatethis.Created == 0 {
		updatethis.Created = newobj.Created
	}
	if updatethis.Created == 0 {
		updatethis.Created = time.Now().UnixNano()
	}
	// if newobj.Uid != "" {
	// 	updatethis.Uid = newobj.Uid
	// }
	if newobj.Group != "" {
		updatethis.Group = newobj.Group
	}
	if newobj.K8Sversion != "" {
		updatethis.K8Sversion = newobj.K8Sversion
	}
	if newobj.Kind != "" {
		updatethis.Kind = newobj.Kind
	}
	if newobj.ClusterUuid != "" {
		updatethis.ClusterUuid = newobj.ClusterUuid
	}
	if newobj.VcName != "" {
		updatethis.VcName = newobj.VcName
	}
	updatethis.Updated = time.Now().UnixNano()
	updatethis.Version++
}

func (t *TrackedK8SObj) PrettyString() string {
	var ret string
	createago := time.Duration(time.Now().UnixNano() - t.Created)
	updateago := time.Duration(time.Now().UnixNano() - t.Updated)
	ret += fmt.Sprintf("TrackedK8SObj{Namespace=%s, Name=%s, Version=%d, Group=%s, K8Sversion=%s, Kind=%s, CreatedAgo=%s, UpdatedAgo=%s}\n",
		t.Namespace, t.Name, t.Version, t.Group, t.K8Sversion, t.Kind, createago, updateago)
	return ret
}

// TrackedK8SObjMutator is a function that can mutate a TrackedK8SObj and is used by
// MutateOrNewTrackedK8sObj() and MutateOrNewTrackedK8sObjById()
// If replacewith is not nil, then the these function will writoue the content s of replacewith
// to the database (vs the passed in *TrackedK8SObj)
type TrackedK8SObjMutator func(globalid string, t *TrackedK8SObj) (dodel bool, replacewith *TrackedK8SObj, err error)

func MutateOrNewTrackedK8sObj(t *TrackedK8SObj, mutator TrackedK8SObjMutator) error {
	gid, err := t.GetGlobalIndexName()
	if err != nil {
		return fmt.Errorf("error getting global index name: %w", err)
	}
	log.Debugf("MutateOrNewTrackedK8sObj(gid=%s)", gid)
	return uconfig.Storage.MutateObject(uconfig.Storage.Join(tunables.GetTrackedK8SObjBaseIndexKey(), gid), func(k string, obj *common.Unwrappable) (error, bool) {
		err = obj.Unwrap()
		if err != nil {
			return fmt.Errorf("error unwrapping object (%s): %w", k, err), false
		}
		trk, ok := obj.Obj().(*TrackedK8SObj)
		var err error
		var dodel bool
		if !ok {
			log.Debugf("MutateOrNewTrackedK8sObj: !ok cast to TrackedK8SObj. making new TrackedK8SObj{}")
			trk = &TrackedK8SObj{}
		}
		var replacer *TrackedK8SObj
		dodel, replacer, err = mutator(k, trk)
		if err != nil {
			return fmt.Errorf("error running mutator: %w", err), false
		}
		if replacer != nil {
			trk = replacer
		}
		if dodel {
			return nil, true
		}
		vca := SerWrapTrackedK8sObj(trk)
		err = obj.Rewrap(vca)
		if err != nil {
			return fmt.Errorf("error rewrapping object (%s): %w", k, err), false
		}
		return nil, false
	}, common.OptionOrCreate())
}

func MutateOrNewTrackedK8sObjById(globalid string, mutator TrackedK8SObjMutator) error {
	return uconfig.Storage.MutateObject(uconfig.Storage.Join(tunables.GetTrackedK8SObjBaseIndexKey(), globalid), func(k string, obj *common.Unwrappable) (error, bool) {
		err := obj.Unwrap()
		if err != nil {
			return fmt.Errorf("error unwrapping object (%s): %w", k, err), false
		}
		trk, ok := obj.Obj().(*TrackedK8SObj)
		var dodel bool
		if !ok {
			log.Debugf("MutateOrNewTrackedK8sObj: !ok cast to TrackedK8SObj. making new TrackedK8SObj{}")
			trk = &TrackedK8SObj{}
		}
		var replacer *TrackedK8SObj
		dodel, replacer, err = mutator(k, trk)
		if err != nil {
			return fmt.Errorf("error running mutator: %w", err), false
		}
		if replacer != nil {
			trk = replacer
		}
		if dodel {
			return nil, true
		}
		vca := SerWrapTrackedK8sObj(trk)
		err = obj.Rewrap(vca)
		if err != nil {
			return fmt.Errorf("error rewrapping object (%s): %w", k, err), false
		}
		return nil, false
	}, common.OptionOrCreate())
}

func GetTrackedK8sObjById(globalid string) (*TrackedK8SObj, error) {
	val, err := uconfig.Storage.GetObject(uconfig.Storage.Join(tunables.GetTrackedK8SObjBaseIndexKey(), globalid))
	if err != nil {
		return nil, err
	}
	tr, ok := val.(*TrackedK8SObj)
	if !ok {
		return nil, fmt.Errorf("error getting object from storage: not a TrackedK8SObj")
	}
	return tr, nil
}

func GetTrackedK8sObjsByClusterAndVc(clusteruuid string, vcuuid string) ([]*TrackedK8SObj, error) {
	prefix := EncodeTrackedK8sPrefixByClusterVc(clusteruuid, vcuuid)
	vals, err := uconfig.Storage.GetObjects(uconfig.Storage.Join(tunables.GetTrackedK8SObjBaseIndexKey(), prefix))
	if err != nil {
		return nil, err
	}
	trks := make([]*TrackedK8SObj, 0, len(vals))
	for _, val := range vals {
		trk, ok := val.(*TrackedK8SObj)
		if !ok {
			log.Errorf("error casting object from storage: not a TrackedK8SObj")
		} else {
			trks = append(trks, trk)
		}
	}
	return trks, nil
}
