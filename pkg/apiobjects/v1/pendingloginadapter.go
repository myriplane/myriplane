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

type PendingLoginAdapter struct {
	pl *PendingLogin
	common.DefaultIndexHandler
	common.DeepCopyHandler
}

func SerWrapPendingLogin(pl *PendingLogin) *PendingLoginAdapter {
	ret := &PendingLoginAdapter{
		pl: pl,
	}
	ret.Self = ret
	return ret
}

func (ua *PendingLoginAdapter) Finalize() error {
	if ua.pl == nil {
		return fmt.Errorf("pending login is nil")
	}
	if ua.pl.Apiver == "" {
		ua.pl.Apiver = APIOBJECTS_VER
	}

	now := time.Now().UnixNano()
	if ua.pl.Created == 0 {
		ua.pl.Created = now
	}
	return nil
}

func (ua *PendingLoginAdapter) GetSerialData() (ret []byte, err error) {
	var anyobj *anypb.Any
	anyobj, err = MakeAnyObject(ua.pl)
	if err != nil {
		return nil, fmt.Errorf("error creating 'any' for protobuf: %v", err)
	}
	ret, err = proto.Marshal(anyobj)
	if err != nil {
		return nil, fmt.Errorf("error marshalling protobuf: %v", err)
	}
	return
}
