// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package v1

import (
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/myriplane/pkg/store/common"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
)

type TrackedK8sObjAdapter struct {
	t *TrackedK8SObj
	common.DefaultIndexHandler
	common.DeepCopyHandler
}

func SerWrapTrackedK8sObj(t *TrackedK8SObj) *TrackedK8sObjAdapter {
	ret := &TrackedK8sObjAdapter{
		t: t,
	}
	ret.Self = ret
	return ret
}

func (ua *TrackedK8sObjAdapter) Finalize() error {
	if ua.t == nil {
		return fmt.Errorf("trackedK8sObj is nil")
	}
	if ua.t.Apiver == "" {
		ua.t.Apiver = APIOBJECTS_VER
	}
	if ua.t.Uuid == "" {
		ua.t.Uuid = uuid.New().String()
	}
	now := time.Now().UnixNano()
	if ua.t.Created == 0 {
		ua.t.Created = now
	}
	ua.t.Updated = now
	return nil
}

// func (ua *UserAdapter) GetProtoMsg() (proto.Message, bool) {
// 	return ua.user, true
// }

func (ua *TrackedK8sObjAdapter) GetSerialData() (ret []byte, err error) {
	var anyobj *anypb.Any
	anyobj, err = MakeAnyObject(ua.t)
	if err != nil {
		return nil, fmt.Errorf("error creating 'any' for protobuf: %v", err)
	}
	ret, err = proto.Marshal(anyobj)
	if err != nil {
		return nil, fmt.Errorf("error marshalling protobuf: %v", err)
	}
	return
}
