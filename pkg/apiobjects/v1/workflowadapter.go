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

type WorkflowRunAdapter struct {
	run *WorkflowRun
	common.DefaultIndexHandler
	common.DeepCopyHandler
}

// Wrap WorkflowRun
func SerWrapWFR(run *WorkflowRun) *WorkflowRunAdapter {
	ret := &WorkflowRunAdapter{
		run: run,
	}
	ret.Self = ret
	return ret
}

func (run *WorkflowRunAdapter) Finalize() error {
	if run.run.Apiver == "" {
		run.run.Apiver = APIOBJECTS_VER
	}
	if run.run.Uuid == "" {
		return fmt.Errorf("run uuid is empty")
	}
	now := time.Now().UnixNano()
	if run.run.Created == 0 {
		run.run.Created = now
	}
	run.run.LastTouch = now
	return nil
}

func (a *WorkflowRunAdapter) GetSerialData() (ret []byte, err error) {
	var anyobj *anypb.Any
	anyobj, err = MakeAnyObject(a.run)
	if err != nil {
		return nil, fmt.Errorf("error creating 'any' for protobuf: %v", err)
	}
	ret, err = proto.Marshal(anyobj)
	if err != nil {
		return nil, fmt.Errorf("error marshalling protobuf: %v", err)
	}
	return
}
