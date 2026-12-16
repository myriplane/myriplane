// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package object

import (
	"context"
	"fmt"

	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	spec "github.com/myriplane/pkg/apispec/v1/object"
	tunables "github.com/myriplane/pkg/apitunables/v1"
	"google.golang.org/grpc/codes"
)

func GetK8sTrackWithOpts(ctx context.Context, req *spec.GetObjectsRequest) (resp *spec.GetObjectsResponse, err error) {
	setup := Setup()

	if setup.storage == nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "storage not setup", nil)
	}
	var innererr error
	if len(req.Objids) > 0 {
		for _, objid := range req.Objids {
			var bytes []byte
			bytes, innererr = setup.storage.GetObjectBytes(setup.storage.Join(tunables.GetMetaDeploymentBaseIndexKey(), objid))
			if innererr != nil {
				log.Errorf("LookupMetaDeploymentByGlobalName: error getting meta deployment (%s): %v", objid, err)
				err = fmt.Errorf("error getting meta deployment (%s): %v", objid, err)
			}
			resp.Multi[objid] = &spec.RespTuple{
				Data:  bytes,
				Error: innererr.Error(),
				Empty: bytes == nil,
			}
		}
	}
	return
}

func GetK8sTrack(ctx context.Context, req *spec.GetObjRequest) (resp *spec.GetObjResponse, err error) {
	setup := Setup()

	if setup.storage == nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "storage not setup", nil)
	}

	bytes, innererr := setup.storage.GetObjectBytes(setup.storage.Join(tunables.GetMetaDeploymentBaseIndexKey(), req.Objid))
	if innererr != nil {
		log.Errorf("LookupMetaDeploymentByGlobalName: error getting meta deployment (%s): %v", req.Objid, err)
		err = fmt.Errorf("error getting meta deployment (%s): %v", req.Objid, err)
	}
	resp.Data = bytes
	resp.Error = innererr.Error()
	resp.Empty = bytes == nil

	return
}
