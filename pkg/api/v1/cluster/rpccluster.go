// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package cluster

import (
	"context"
	"fmt"

	"github.com/myriplane/cmd/myriplane/tokens"
	"github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	pb "github.com/myriplane/pkg/apispec/v1/cluster"
	"github.com/myriplane/pkg/store/common"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type ClusterServiceImpl struct {
	pb.UnimplementedClusterServiceServer
}

const (
// INVALID_CREDENTIALS  = "invalid credentials"
// ROOT_TOKEN_GEN_ERROR = "error generating token for root"
)

// a singleton used to setup the auth service
type ClusterServiceSetup struct {
	// this keys is where all indexs are stored for clusters
	hostsIndexBaseKey string
	storage           common.Storage
	debugLevel        int
}

var setup *ClusterServiceSetup

func InitClusterServiceSetup(hostsbasekey string, storage common.Storage, jwtfactory *tokens.JWTFactory, debuglevel int) {
	if setup != nil {
		panic("AuthServiceSetup already initialized")
	}
	setup = &ClusterServiceSetup{
		storage:           storage,
		debugLevel:        debuglevel,
		hostsIndexBaseKey: hostsbasekey,
	}
}

func Setup() *ClusterServiceSetup {
	if setup == nil {
		panic("ClusterServiceSetup not initialized")
	}
	return setup
}

// func NewClusterServiceClient(conn *grpc.ClientConn) *ClusterServiceImpl {
// 	return &ClusterServiceImpl{}
// }

// type ClusterServiceServer interface {
// 	ClusterImport(context.Context, *ImportClusterRequest) (*ImportClusterResponse, error)
// 	CreateCluster(context.Context, *CreateClusterRequest) (*CreateClusterResponse, error)
// 	DeleteCluster(context.Context, *DeleteClusterRequest) (*DeleteClusterResponse, error)
// 	AddClusterNode(context.Context, *AddClusterNodeRequest) (*AddClusterNodeResponse, error)
// 	RemoveClusterNode(context.Context, *RemoveClusterNodeRequest) (*RemoveClusterNodeResponse, error)
// 	AddClusterEdgeNode(context.Context, *AddClusterEdgeNodeRequest) (*AddClusterEdgeNodeResponse, error)
// 	RemoveClusterEdgeNode(context.Context, *RemoveClusterEdgeNodeRequest) (*RemoveClusterEdgeNodeResponse, error)
// 	CreateNetworkLayer(context.Context, *CreateNetworkLayerRequest) (*CreateNetworkLayerResponse, error)
// 	DeleteNetworkLayer(context.Context, *DeleteNetworkLayerRequest) (*DeleteNetworkLayerResponse, error)
// 	ClusterUpdates(ClusterService_ClusterUpdatesServer) error
// 	mustEmbedUnimplementedClusterServiceServer()
// }

// ListClusters(context.Context, *ListClustersRequest) (*ListClustersResponse, error)
// ModifyCluster(context.Context, *ModifyClusterRequest) (*ModifyClusterResponse, error)

func (s ClusterServiceImpl) CreateCluster(ctx context.Context, req *pb.CreateClusterRequest) (*pb.CreateClusterResponse, error) {
	log.Infof("Unimplemented: CreateCluster")
	// Create cluster logic here
	return nil, nil
}

func (s ClusterServiceImpl) DeleteCluster(ctx context.Context, req *pb.DeleteClusterRequest) (*pb.DeleteClusterResponse, error) {
	log.Debugf("ClusterServiceImpl: DeleteCluster")

	if req.ClusterId == "" {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.InvalidArgument, "cluster ID cannot be empty", nil)
	}

	setup := Setup()

	if setup.storage == nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "storage not setup", nil)
	}

	cluster, err := setup.storage.GetObject(setup.hostsIndexBaseKey + "/" + req.ClusterId)
	if err != nil {
		log.Errorf("error checking if cluster exists: %v", err)
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "error checking if cluster exists", err)
	}

	if cluster == nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound, fmt.Sprintf("cluster with Id %s does not exist", req.ClusterId), nil)
	}

	resp := &pb.DeleteClusterResponse{
		Status: fmt.Sprintf("ok,deleting cluster with ID: %s", req.ClusterId),
	}

	err = setup.storage.DeleteAll(setup.hostsIndexBaseKey + "/" + req.ClusterId)
	if err != nil {
		log.Errorf("error deleting cluster: %v", err)
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "error deleting cluster", err)
	}

	// Delete cluster logic here
	return resp, nil
}

func (s ClusterServiceImpl) AddClusterNode(ctx context.Context, req *pb.AddClusterNodeRequest) (*pb.AddClusterNodeResponse, error) {
	log.Infof("Unimplemented: AddClusterNode")
	// Add cluster node logic here
	return nil, nil
}

func (s ClusterServiceImpl) RemoveClusterNode(ctx context.Context, req *pb.RemoveClusterNodeRequest) (*pb.RemoveClusterNodeResponse, error) {
	log.Infof("Unimplemented: RemoveClusterNode")
	// Remove cluster node logic here
	return nil, nil
}

func (s ClusterServiceImpl) AddClusterEdgeNode(ctx context.Context, req *pb.AddClusterEdgeNodeRequest) (*pb.AddClusterEdgeNodeResponse, error) {
	log.Infof("Unimplemented: AddClusterEdgeNode")
	// Add cluster edge node logic here
	return nil, nil
}

func (s ClusterServiceImpl) RemoveClusterEdgeNode(ctx context.Context, req *pb.RemoveClusterEdgeNodeRequest) (*pb.RemoveClusterEdgeNodeResponse, error) {
	log.Infof("Unimplemented: RemoveClusterEdgeNode")
	// Remove cluster edge node logic here
	return nil, nil
}

func (s ClusterServiceImpl) CreateNetworkLayer(ctx context.Context, req *pb.CreateNetworkLayerRequest) (*pb.CreateNetworkLayerResponse, error) {
	log.Infof("Unimplemented: CreateNetworkLayer")
	// Create network layer logic here
	return nil, nil
}

func (s ClusterServiceImpl) DeleteNetworkLayer(ctx context.Context, req *pb.DeleteNetworkLayerRequest) (*pb.DeleteNetworkLayerResponse, error) {
	log.Infof("Unimplemented: DeleteNetworkLayer")
	// Delete network layer logic here
	return nil, nil
}

func (s ClusterServiceImpl) ClusterUpdates(pb.ClusterService_ClusterUpdatesServer) error {
	return status.Error(codes.Unimplemented, "Unimplemented")
}

var _ pb.ClusterServiceServer = (*ClusterServiceImpl)(nil)

// var globalClusterService ClusterServiceImpl

// func GetClusterSvc() *ClusterServiceImpl {
// 	return &globalClusterService
// }
