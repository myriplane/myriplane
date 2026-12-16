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

const (
	// well known VC Status strings
	VCSTATUS_QUEUING       = "Queuing"
	VCSTATUS_CREATING      = "Creating"
	VCSTATUS_PENDING_HOOKS = "PendingHooks"
	VCSTATUS_READY         = "Ready"
	VCSTATUS_NOT_SEEN      = "NotSeen"
	VCSTATUS_MISSING       = "Missing"
	VCSTATUS_HOOK_FAILED   = "HookFailed"
	VCSTATUS_DELETING      = "Deleting"
)

type VCAdapter struct {
	vc *VC
	common.DefaultIndexHandler
	common.DeepCopyHandler
}

func SerWrapVC(vc *VC) *VCAdapter {
	ret := &VCAdapter{
		vc: vc,
	}
	ret.Self = ret
	return ret
}

func (vc *VC) HasChanged(other *VC) (ret bool, err error) {
	if vc.Uuid != other.Uuid {
		err = fmt.Errorf("UUIDs do not match")
	} else {
		ret = vc.Updated != other.Updated
	}
	return
}

func (a *VCAdapter) Finalize() error {
	if a.vc == nil {
		return fmt.Errorf("vc is nil")
	}
	if a.vc.Apiver == "" {
		a.vc.Apiver = APIOBJECTS_VER
	}
	if a.vc.Uuid == "" {
		return fmt.Errorf("vc uuid is empty")
	}
	now := time.Now().UnixNano()
	if a.vc.Created == 0 {
		a.vc.Created = now
	}
	a.vc.Updated = now
	return nil
}

// func (ua *UserAdapter) GetProtoMsg() (proto.Message, bool) {
// 	return ua.user, true
// }

func (a *VCAdapter) GetSerialData() (ret []byte, err error) {
	var anyobj *anypb.Any
	anyobj, err = MakeAnyObject(a.vc)
	if err != nil {
		return nil, fmt.Errorf("error creating 'any' for protobuf: %v", err)
	}
	ret, err = proto.Marshal(anyobj)
	if err != nil {
		return nil, fmt.Errorf("error marshalling protobuf: %v", err)
	}
	return
}

// func (a *VCAdapter) Indexes(acts ...common.IndexAction) {
// 	a.indexes = make(map[string]map[string]string)
// 	a.delindex = make(map[string]map[string]bool)
// 	for _, act := range acts {
// 		switch act.GetAction() {
// 		case common.IndexActionUpdate:
// 			if a.indexes[act.GetName()] == nil {
// 				a.indexes[act.GetName()] = make(map[string]string)
// 			}
// 			a.indexes[act.GetName()][act.GetKey()] = act.GetPointer()
// 		case common.IndexActionDelete:
// 			if a.delindex[act.GetName()] == nil {
// 				a.delindex[act.GetName()] = make(map[string]bool)
// 			}
// 			a.delindex[act.GetName()][act.GetKey()] = true
// 		}
// 	}
// }
