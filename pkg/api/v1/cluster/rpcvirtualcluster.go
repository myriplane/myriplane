// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package cluster

import (
	"context"

	"github.com/myriplane/log"
	vcnp "github.com/myriplane/pkg/api/v1/vcnp"
	spec "github.com/myriplane/pkg/apispec/v1/vc"
	wkflwctl "github.com/myriplane/pkg/controller/workflow"
)

type VirtualClusterService struct {
	spec.UnimplementedVirtualClusterServiceServer
}

var vclog = log.GetSubLogger("VCAPI")

// Init registers VC-related workflows
func InitVirtualClusterService() {
	if err := wkflwctl.Ctl().RegisterWorkflow(vcnp.WORKFLOW_MODIFY_VCNP, vcnp.Stepper, vcnp.Finalizer); err != nil {
		vclog.Errorf("CRITICAL: could not register workflow: %s --> %v", vcnp.WORKFLOW_MODIFY_VCNP, err)
	}
}

func (s *VirtualClusterService) CreateVirtualCluster(ctx context.Context, req *spec.CreateVirtualClusterRequest) (*spec.CreateVirtualClusterResponse, error) {
	log.Infof("Unimplemented: CreateVirtualCluster")
	// Create virtual cluster logic here
	return nil, nil
}

func (s *VirtualClusterService) DeleteVirtualCluster(ctx context.Context, req *spec.DeleteVirtualClusterRequest) (*spec.DeleteVirtualClusterResponse, error) {
	log.Infof("Unimplemented: DeleteVirtualCluster")
	// Delete virtual cluster logic here
	return nil, nil
}

func (s *VirtualClusterService) GetVirtualClusterStats(ctx context.Context, req *spec.GetVirtualClusterRequest) (*spec.GetVirtualClusterResponse, error) {
	log.Infof("Unimplemented: GetVirtualClusterStats")
	// Get virtual cluster stats logic here
	return nil, nil
}

func (s *VirtualClusterService) VirtualClusterAPIRequest(ctx context.Context, req *spec.SendAPIRequestRequest) (*spec.SendAPIRequestResponse, error) {
	vclog.Infof("Unimplemented: VirtualClusterAPIRequest")
	// Virtual cluster API request logic here
	return nil, nil
}

var _ spec.VirtualClusterServiceServer = &VirtualClusterService{}

var globalVirtualClusterService VirtualClusterService

func GetVirtualClusterSvc() *VirtualClusterService {
	return &globalVirtualClusterService
}
