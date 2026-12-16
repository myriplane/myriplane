// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package task

import (
	"context"
	"time"

	//"github.com/myriplane/log"
	taskspec "github.com/myriplane/pkg/apispec/v1/task"
)

type TaskServiceImpl struct {
	taskspec.UnimplementedTaskServiceServer
}

func (s TaskServiceImpl) PrintToTenant(ctx context.Context, req *taskspec.PrintToTenantRequest) (*taskspec.PrintToTenantResponse, error) {
	// log := log.GetSubLogger("task-service")
	if req == nil || req.Tenant == "" {
		return &taskspec.PrintToTenantResponse{Status: "error", Details: "tenant required"}, nil
	}

	_, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	//ack, err := ctl.SendPrintTaskWithAck(cctx, req.Tenant, req.Message)

	return &taskspec.PrintToTenantResponse{}, nil
}

var _ taskspec.TaskServiceServer = TaskServiceImpl{}
