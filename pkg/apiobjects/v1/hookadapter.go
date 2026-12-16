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

type HookAdapter struct {
	obj *Hook
	common.DefaultIndexHandler
	common.DeepCopyHandler
}

func SerWrapHook(h *Hook) *HookAdapter {
	ret := &HookAdapter{
		obj: h,
	}
	ret.Self = ret
	return ret
}

func (h *HookAdapter) GetIndexName() string {
	return h.obj.Id
}

func (h *HookAdapter) GetProtoMsg() (proto.Message, bool) {
	return h.obj, true
}

func (h *HookAdapter) Finalize() error {
	if h.obj.Id == "" {
		return fmt.Errorf("id is empty")
	}
	now := time.Now().UnixNano()
	if h.obj.Created == 0 {
		h.obj.Created = now
	}
	h.obj.Updated = now

	return nil
}

func (h *HookAdapter) GetSerialData() (ret []byte, err error) {
	var anyobj *anypb.Any
	anyobj, err = MakeAnyObject(h.obj)
	if err != nil {
		return nil, fmt.Errorf("error creating 'any' for protobuf: %v", err)
	}
	ret, err = proto.Marshal(anyobj)
	if err != nil {
		return nil, fmt.Errorf("error marshalling protobuf: %v", err)
	}
	return
}
