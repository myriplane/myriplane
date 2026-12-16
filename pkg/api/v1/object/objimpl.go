// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package object

import (
	"context"
	"fmt"

	loglib "github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	spec "github.com/myriplane/pkg/apispec/v1/object"
	"github.com/myriplane/pkg/store/common"
	"google.golang.org/grpc/codes"
)

var log *loglib.TaggedLogger

func init() {
	log = loglib.GetTaggedLogger("OBJAPI", "Object API")
}

const (
// TENANT_BY_NAME_INDEX = "byname"
// // master index for tenants:
// TENANT_BY_UUID_INDEX = "byuuid"
)

type ObjServiceSetup struct {
	storage common.Storage
	// key used to store all tenant indexes
	// tenantBaseKey string // unused
	debuglevel int
}

var setup *ObjServiceSetup

func InitObjectServiceSetup(storage common.Storage, debuglevel int) {
	if setup != nil {
		panic("ObjServiceSetup already initialized")
	}
	setup = &ObjServiceSetup{
		storage:    storage,
		debuglevel: debuglevel,
	}
}

func Setup() *ObjServiceSetup {
	if setup == nil {
		panic("ObjServiceSetup not initialized")
	}
	return setup
}

//
// 	// for very simple retrieval of a single object
// 	GetObj(context.Context, *GetObjRequest) (*GetObjResponse, error)

type ObjServiceImpl struct {
	spec.UnimplementedObjectServiceServer
}

func (s ObjServiceImpl) GetObjWithOpts(ctx context.Context, req *spec.GetObjectsRequest) (resp *spec.GetObjectsResponse, err error) {
	log.Debugf("ObjServiceImpl: GetObjWithOpts")

	switch req.Objtype {

	case spec.OBJECT_METADEPLOYMENT:
		resp, err = GetMetaDeploymentWithOpts(ctx, req)
	default:
		log.Errorf("ObjServiceImpl: GetObjWithOpts -> invalid object type: %s", req.Objtype)
		err = apiobjects.MakeMyriGrpcErrorNoFail(codes.InvalidArgument, fmt.Sprintf("invalid object type: %s", req.Objtype), nil)
	}

	return resp, err
}

func (s ObjServiceImpl) GetObj(ctx context.Context, req *spec.GetObjRequest) (resp *spec.GetObjResponse, err error) {
	log.Debugf("ObjServiceImpl: GetObj")

	setup := Setup()

	if setup.storage == nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "storage not setup", nil)
	}

	switch req.Objtype {
	case spec.OBJECT_METADEPLOYMENT:
		log.Debugf("ObjServiceImpl: GetObjWithOpts -> GetMetaDeployment")
		resp, err = GetMetaDeployment(ctx, req)
	}

	return resp, err
}
