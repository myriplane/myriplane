// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package status

import (
	"context"
	"fmt"
	"time"

	"github.com/myriplane/config"
	"github.com/myriplane/log"
	spec "github.com/myriplane/pkg/apispec/v1/status"
	"github.com/myriplane/pkg/server/authware"
	"google.golang.org/grpc/codes"

	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	apireq "github.com/myriplane/pkg/queue/apireq"
)

type StatusServiceImpl struct {
	spec.UnimplementedStatusServiceServer
}

func (s StatusServiceImpl) GetStatus(context.Context, *spec.GetStatusRequest) (*spec.GetStatusResponse, error) {
	return &spec.GetStatusResponse{
		Status: "OK",
	}, nil
}
func (s StatusServiceImpl) GetStatusWithAuth(ctx context.Context, req *spec.GetStatusRequest) (ret *spec.GetStatusResponse, err error) {
	log.Debugf("GetStatusWithAuth called")

	cfg := config.GetConfig()
	var myriID *string
	if cfg != nil {
		myriID = &cfg.MyriID
	} else {
		log.Debugf("Config is nil")
	}

	ret = &spec.GetStatusResponse{
		Status: "OK (Auth)",
		MyriId: myriID,
	}
	// get the user out of the authorization header

	// Get claims from context
	claimsValue := ctx.Value(authware.ClaimsKey)
	if claimsValue == nil {
		log.Errorf("No claims value found in context")
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Unauthenticated, "No auth info", nil)
	}

	auth, ok := claimsValue.(*authware.Claims)
	if !ok || auth == nil {
		log.Errorf("Claims value found but couldn't be converted to *authware.Claims: %T", claimsValue)
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Unauthenticated, "No auth info", nil)
	}

	log.Debugf("Found claims in GetStatusWithAuth: %+v", auth)

	// Set the username from claims
	// First try Username field, then fall back to Subject from RegisteredClaims
	var whoami string
	if auth.Username != "" {
		whoami = auth.Username
	} else {
		whoami = auth.Subject
	}
	whoami = fmt.Sprintf("%s@%s", whoami, auth.IDProviderName)
	log.Debugf("User identified as: %s", whoami)
	ret.Whoami = &whoami
	return ret, nil
}

func (s StatusServiceImpl) GetAPIReqStatus(ctx context.Context, req *spec.GetAPIReqStatusRequest) (ret *spec.GetAPIReqStatusResponse, err error) {
	queue := apireq.GetAPIQueue()

	ret = &spec.GetAPIReqStatusResponse{
		Status: make([]*spec.StatusResponseTuple, 0, 1),
		// Status:    status.Status.Status,
		// Uuid:      status.Status.Uuid,
		// Submitted: status.Status.Submitted,
		// Completed: status.Status.Completed,
		// Data:      status.Status.Data,
	}
	log.Debugf("RPC GetAPIReqStatus %+v", req.Uuids)
	for _, uuid := range req.Uuids {
		var status *apireq.ApiResponse
		status, err = queue.GetResponse(uuid)
		// if err != nil {
		// 	return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound, err.Error(), nil)
		// }
		var errstr string
		if err != nil {
			errstr = err.Error()
		}
		var tuple *spec.StatusResponseTuple
		if status == nil {
			if errstr == "" {
				errstr = "not found"
			}
			// if len(req.Uuids) < 2 {
			// 	return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.NotFound, err.Error(), nil)
			// } else {
			// var str string
			// if err != nu
			// := err.Error()
			tuple = &spec.StatusResponseTuple{
				Uuid:     uuid,
				ApiError: errstr,
			}
			// }
		} else {
			dupstatus := apiobjects.ApiReqDupForNetwork(status.Status, !req.NoTranscript)
			tuple = &spec.StatusResponseTuple{
				Status: dupstatus,
				Uuid:   uuid,
			}
			// if len(status.Status.ErrorInfo) > 0 {
			// 	tuple.ApiError = make([]string, 0, len(status.Status.ErrorInfo))
			// 	for _, v := range status.Status.ErrorInfo {
			// 		tuple.ApiError = append(tuple.ApiError, v)
			// 	}
			// }
		}
		ret.Status = append(ret.Status, tuple)
	}

	return
}

var _ spec.StatusServiceServer = StatusServiceImpl{}

func (s StatusServiceImpl) DoAPIReqTest(ctx context.Context, req *spec.DoAPIReqTestRequest) (ret *spec.DoAPIReqTestResponse, err error) {
	log.Debugf("RPC DoAPIReqTest %+v", req)
	queue := apireq.GetAPIQueue()

	doTimedResponse := func(uuid string) (data string, err error) {
		time.Sleep(time.Duration(req.TimeoutForTest) * time.Millisecond)
		data = req.SomeValue
		return
	}

	resp, err := queue.NewApiRequest(doTimedResponse, "testtoken")
	if err != nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "error creating API request", err)
	}

	ret = &spec.DoAPIReqTestResponse{
		Uuid: resp.GetUuid(),
	}
	return
}
