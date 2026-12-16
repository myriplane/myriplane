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

type TenantAdapter struct {
	t *Tenant
	common.DefaultIndexHandler
	common.DeepCopyHandler
}

func SerWrapTenant(tenant *Tenant) *TenantAdapter {
	ret := &TenantAdapter{
		t: tenant,
	}
	ret.Self = ret
	return ret
}

func (ua *TenantAdapter) Finalize() error {
	if ua.t == nil {
		return fmt.Errorf("tenant is nil")
	}
	if ua.t.Apiver == "" {
		ua.t.Apiver = APIOBJECTS_VER
	}
	if ua.t.Uuid == "" {
		return fmt.Errorf("tenant uuid is empty")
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

func (ua *TenantAdapter) GetSerialData() (ret []byte, err error) {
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
