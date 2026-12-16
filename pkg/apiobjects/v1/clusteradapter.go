// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package v1

import (
	"fmt"
	"time"

	"github.com/myriplane/pkg/store/common"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
)

type ClusterAdapter struct {
	c *Cluster
	common.DefaultIndexHandler
	common.DeepCopyHandler
}

const (
	// installed
	CLUSTER_MULTITENANCY_OK = "ok"
	// could not install or could not check
	CLUSTER_MULTITENANCY_FAILED = "failed"
	// being checked or installing
	CLUSTER_MULTITENANCY_PENDING = "pending"
	// just imported or created
	CLUSTER_MULTITENANCY_UNKNOWN = "unknown"
)

func IsValidMultitenancyClusterStatus(status string) bool {
	switch status {
	case CLUSTER_MULTITENANCY_OK, CLUSTER_MULTITENANCY_FAILED, CLUSTER_MULTITENANCY_PENDING, CLUSTER_MULTITENANCY_UNKNOWN:
		return true
	}
	return false
}

func SerWrapCluster(cluster *Cluster) *ClusterAdapter {
	ret := &ClusterAdapter{
		c: cluster,
	}
	ret.Self = ret
	return ret
}

func (ua *ClusterAdapter) Finalize() error {
	if ua.c == nil {
		return fmt.Errorf("cluster is nil")
	}
	if ua.c.Apiver == "" {
		ua.c.Apiver = APIOBJECTS_VER
	}
	if ua.c.Uuid == "" {
		return fmt.Errorf("cluster uuid is empty")
	}
	now := time.Now().UnixNano()
	if ua.c.Created == 0 {
		ua.c.Created = now
	}
	ua.c.Updated = now
	return nil
}

// func (ua *UserAdapter) GetProtoMsg() (proto.Message, bool) {
// 	return ua.user, true
// }

func (ua *ClusterAdapter) GetSerialData() (ret []byte, err error) {
	var anyobj *anypb.Any
	anyobj, err = MakeAnyObject(ua.c)
	if err != nil {
		return nil, fmt.Errorf("error creating 'any' for protobuf: %v", err)
	}
	ret, err = proto.Marshal(anyobj)
	if err != nil {
		return nil, fmt.Errorf("error marshalling protobuf: %v", err)
	}
	return
}

func FmtClusterEvent(t time.Time, eventtype string, a ...any) (ret *ClusterEvent) {
	ret = &ClusterEvent{
		Timestamp: uint64(t.UnixNano()),
		Type:      fmt.Sprintf("%s", a...),
	}
	return
}

type ClusterDeletedMarkerAdapter struct {
	c *ClusterDeletedMarker
	common.DefaultIndexHandler
	common.DeepCopyHandler
}

func SerWrapClusterDeletedMarker(cluster *ClusterDeletedMarker) *ClusterDeletedMarkerAdapter {
	ret := &ClusterDeletedMarkerAdapter{
		c: cluster,
	}
	ret.Self = ret
	return ret
}

func (ua *ClusterDeletedMarkerAdapter) Finalize() error {
	if ua.c == nil {
		return fmt.Errorf("cluster deleted marker is nil")
	}
	return nil
}

func (ua *ClusterDeletedMarkerAdapter) GetSerialData() (ret []byte, err error) {
	var anyobj *anypb.Any
	anyobj, err = MakeAnyObject(ua.c)
	if err != nil {
		return nil, fmt.Errorf("error creating 'any' for protobuf: %v", err)
	}
	ret, err = proto.Marshal(anyobj)
	if err != nil {
		return nil, fmt.Errorf("error marshalling protobuf: %v", err)
	}
	return
}
