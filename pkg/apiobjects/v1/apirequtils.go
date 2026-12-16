// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package v1

import (
	"fmt"

	"github.com/myriplane/pkg/utils"
	"google.golang.org/protobuf/proto"
)

const (
	PENDING uint32 = iota
	SUCCESS
	SUCCESS_WITH_ERRORS // the request completed successfully, but there were errors nonetheless
	FAILED
	// EXPIRED is a special status for a failure where the request was removed from cache (hence losing its RequestFunc)
	// before it was executed
	EXPIRED
)

func ApiReqDupForNetwork(req *ApiReqStatus, wanttranscript bool) *ApiReqStatus {
	ret := proto.Clone(req).(*ApiReqStatus)
	ret.Locked = false
	if !wanttranscript {
		ret.Transcript = nil
	}
	return ret
}

func (r *ApiReqStatus) IsCompleted() bool {
	return r != nil && r.Completed != 0
}

func (r *ApiReqStatus) IsSuccess() bool {
	return r != nil && r.Completed != 0 && r.Status == SUCCESS
}

func (r *ApiReqStatus) IsSuccessWithErrors() bool {
	return r != nil && r.Completed != 0 && r.Status == SUCCESS_WITH_ERRORS
}

func (r *ApiReqStatus) IsAnySuccess() bool {
	return r != nil && (r.Status == SUCCESS || r.Status == SUCCESS_WITH_ERRORS)
}

func (r *ApiReqStatus) IsFailed() bool {
	return r != nil && r.Completed != 0 && r.Status == FAILED
}

func (r *ApiReqStatus) GetDataObject() (obj proto.Message, err error) {
	if r == nil {
		return nil, fmt.Errorf("request is nil")
	}
	if r.DataObj == nil {
		return nil, fmt.Errorf("data object is nil")
	}
	obj, _, err = utils.CreateGoTypeFromProtoAny(r.DataObj)
	return
}
