// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package network

import (
	"context"

	pb "github.com/myriplane/pkg/apispec/v1/network"
)

type NetworkService struct {
	pb.UnimplementedNetworkServiceServer
}

func (s *NetworkService) AddClusterToMesh(ctx context.Context, req *pb.AddClusterToMeshRequest) (*pb.AddClusterToMeshResponse, error) {
	return nil, nil
}

func (s *NetworkService) RemoveClusterFromMesh(ctx context.Context, req *pb.RemoveClusterFromMeshRequest) (*pb.RemoveClusterFromMeshResponse, error) {
	return nil, nil
}

var _ pb.NetworkServiceServer = &NetworkService{}

var globalNetworkService NetworkService

func GetNetworkSvc() *NetworkService {
	return &globalNetworkService
}
