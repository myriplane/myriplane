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

type UserAdapter struct {
	user *User
	common.DefaultIndexHandler
	common.DeepCopyHandler
}

func SerWrapUser(user *User) *UserAdapter {
	ret := &UserAdapter{
		user: user,
	}
	ret.Self = ret
	return ret
}

func (ua *UserAdapter) Finalize() error {
	if ua.user == nil {
		return fmt.Errorf("user is nil")
	}
	if ua.user.Apiver == "" {
		ua.user.Apiver = APIOBJECTS_VER
	}
	if ua.user.Uuid == "" {
		return fmt.Errorf("user uuid is empty")
	}
	now := time.Now().UnixNano()
	if ua.user.Created == 0 {
		ua.user.Created = now
	}
	ua.user.Updated = now
	return nil
}

// func (ua *UserAdapter) GetProtoMsg() (proto.Message, bool) {
// 	return ua.user, true
// }

func (ua *UserAdapter) GetSerialData() (ret []byte, err error) {
	var anyobj *anypb.Any
	anyobj, err = MakeAnyObject(ua.user)
	if err != nil {
		return nil, fmt.Errorf("error creating 'any' for protobuf: %v", err)
	}
	ret, err = proto.Marshal(anyobj)
	if err != nil {
		return nil, fmt.Errorf("error marshalling protobuf: %v", err)
	}
	return
}

func (u *User) UpdateLastTokenLookup() {
	u.LastTokenLookup = time.Now().UnixNano()
}

func (u *User) UpdateGoodTokenVersion() {
	u.GoodTokenVersion++
}
