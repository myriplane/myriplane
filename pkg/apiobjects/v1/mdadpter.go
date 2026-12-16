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

type MDAdapter struct {
	md *MetaDeployment
	common.DefaultIndexHandler
	common.DeepCopyHandler
}

func SerWrapMD(md *MetaDeployment) *MDAdapter {
	ret := &MDAdapter{
		md: md,
	}
	ret.Self = ret
	return ret
}

func (md *MDAdapter) Finalize() error {
	if md.md.Name == "" {
		return fmt.Errorf("name is empty")
	}
	if md.md.Uuid == "" {
		return fmt.Errorf("uuid is empty")
	}
	if md.md.Apiver == "" {
		md.md.Apiver = APIOBJECTS_VER
	}
	now := time.Now().UnixNano()
	if md.md.Created == 0 {
		md.md.Created = now
	}
	md.md.Updated = now
	return nil
}

// func (ua *UserAdapter) GetProtoMsg() (proto.Message, bool) {
// 	return ua.user, true
// }

func (md *MDAdapter) GetSerialData() (ret []byte, err error) {
	var anyobj *anypb.Any
	anyobj, err = MakeAnyObject(md.md)
	if err != nil {
		return nil, fmt.Errorf("error creating 'any' for protobuf: %v", err)
	}
	ret, err = proto.Marshal(anyobj)
	if err != nil {
		return nil, fmt.Errorf("error marshalling protobuf: %v", err)
	}
	return
}
