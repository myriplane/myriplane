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

func GetMetaDeploymentWithOpts(ctx context.Context, req *spec.GetObjectsRequest) (resp *spec.GetObjectsResponse, err error) {
	setup := Setup()

	if setup.storage == nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "storage not setup", nil)
	}
	var innererr error
	resp = &spec.GetObjectsResponse{}
	resp.Multi = make(map[string]*spec.RespTuple)
	if len(req.Objids) > 0 {
		for _, objid := range req.Objids {
			var bytes []byte
			log.Debugf("Getting raw data for MD @  %s", setup.storage.Join(tunables.GetMetaDeploymentBaseIndexKey(), objid))
			bytes, innererr = setup.storage.GetObjectJson(setup.storage.Join(tunables.GetMetaDeploymentBaseIndexKey(), objid))
			if innererr != nil {
				log.Errorf("LookupMetaDeploymentByGlobalName: error getting meta deployment (%s): %v", objid, err)
				err = fmt.Errorf("error getting meta deployment (%s): %v", objid, err)
			}
			log.Debugf("Got raw data of len %d for MD @  %s", len(bytes), setup.storage.Join(tunables.GetMetaDeploymentBaseIndexKey(), objid))
			var waserr string
			if innererr != nil {
				waserr = innererr.Error()
			}
			resp.Multi[objid] = &spec.RespTuple{
				Data:  bytes,
				Error: waserr,
				Empty: bytes == nil,
			}
		}
	}
	return
}

func GetMetaDeployment(ctx context.Context, req *spec.GetObjRequest) (resp *spec.GetObjResponse, err error) {
	setup := Setup()

	if setup.storage == nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "storage not setup", nil)
	}
	resp = &spec.GetObjResponse{}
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
