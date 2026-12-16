// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package v1

import (
	"fmt"

	"github.com/myriplane/pkg/store/common"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
)

type LastStartAdapter struct {
	last *LastStart
	common.DefaultIndexHandler
	common.DeepCopyHandler
}

func SerWrapLastStart(obj *LastStart) *LastStartAdapter {
	if obj == nil {
		return nil
	}
	ret := &LastStartAdapter{
		last: obj,
	}
	ret.Self = ret
	return ret
}

func (ls *LastStartAdapter) GetSerialData() (ret []byte, err error) {
	var anyobj *anypb.Any
	anyobj, err = MakeAnyObject(ls.last)
	if err != nil {
		return nil, fmt.Errorf("error creating 'any' for protobuf: %v", err)
	}
	ret, err = proto.Marshal(anyobj)
	if err != nil {
		return nil, fmt.Errorf("error marshalling protobuf: %v", err)
	}
	return
}

func (ls *LastStartAdapter) Finalize() error {
	return nil
}
