// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package v1

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"buf.build/go/protovalidate"
	"github.com/myriplane/pkg/apispec/v1/common"
	"github.com/myriplane/pkg/utils"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
)

const (
	APIOBJECTS_VER       = "v1"
	TENANT_BY_NAME_INDEX = "byname"
	// master index for tenants:
	TENANT_BY_UUID_INDEX = "byuuid"

	// indexed on the generated code which is returned by the LoginOIDC() call
	PENDING_LOGIN_KEY = "plogin"

	// brand new, undeployed
	STATUS_NEW = "new"
	// a deployment is in progress
	STATUS_PENDING = "pending"
	// at the beginning of a new retry
	STATUS_RETRYING = "retrying"
	// a deployment is complete & running
	STATUS_OK              = "ok"
	STATUS_FAILED          = "failed"
	STATUS_DELETING        = "deleting"
	STATUS_DELETION_FAILED = "deletion-failed"
	STATUS_CANCELLED       = "cancelled"

	USER_BY_IDENTITY_INDEX = "byidentity"
	USER_BY_EMAIL_INDEX    = "byemail"

	// // No status specified.
	// ROLLOUT_STATUS_UNSPECIFIED = 0;

	// // The Rollout is in progress.
	// IN_PROGRESS = 1;

	// // The Rollout has completed successfully.
	// SUCCESS = 2;

	// // The Rollout has been cancelled. This can happen if you have overlapping
	// // Rollout pushes, and the previous ones will be cancelled.
	// CANCELLED = 3;

	// // The Rollout has failed and the rollback attempt has failed too.
	// FAILED = 4;

	// // The Rollout has not started yet and is pending for execution.
	// PENDING = 5;

	// for deferred get pods response
	// for deferred VC hook response
	// for deferred VC hook cancellation response
)

func MakeAnyObject(obj proto.Message) (*anypb.Any, error) {
	return anypb.New(obj)
}

func UnwrapAllErrors(err error) []string {
	var errorsList []string
	for err != nil {
		errorsList = append(errorsList, err.Error())
		err = errors.Unwrap(err)
	}
	return errorsList
}

type MyriErrorOpts struct {
	TenantId  *string
	ClusterId *string
}

func defaultOpts() *MyriErrorOpts {
	return &MyriErrorOpts{}
}

type OptModifier func(o *MyriErrorOpts) *MyriErrorOpts

func OptTenantId(tenantid string) OptModifier {
	return func(o *MyriErrorOpts) *MyriErrorOpts {
		o.TenantId = &tenantid
		return o
	}
}
func OptClusterId(clusterid string) OptModifier {
	return func(o *MyriErrorOpts) *MyriErrorOpts {
		o.ClusterId = &clusterid
		return o
	}
}

// This takes an error and wraps it as a MyriError - as defined in the protobuf spec
// at pkg/apispec/v1/common/myrierror.proto
func MakeMyriGrpcError(code codes.Code, statusstring string, err error, opts ...OptModifier) (wrappedok bool, wrappederr error) {
	finalopts := defaultOpts()

	for _, opt := range opts {
		finalopts = opt(finalopts)
	}

	// no error - nothing to do
	// if err == nil {
	// 	return false, nil
	// }

	detail := &common.MyriError{
		Code: uint32(code),
	}

	if err != nil {
		detail.Errmsg = err.Error()
	}

	// unwrap all errors in err and put in Details
	if err != nil {
		detail.Details = UnwrapAllErrors(err)
	}

	// Convert the custom error detail to an Any type
	detailAny, err2 := anypb.New(detail)
	if err2 != nil {
		log.Errorf("failed to create error detail: %v", err2)
		return false, status.Errorf(codes.Internal, "Failed to create error detail: %v", err2)
	}

	// Create a status with the custom error detail
	st := status.New(code, statusstring)
	st, err2 = st.WithDetails(detailAny)
	if err2 != nil {
		log.Errorf("failed to add error detail: %v", err2)
		return false, status.Errorf(codes.Internal, "Failed to add error detail: %v", err2)
	}

	return true, st.Err()
}

// MakeMyriGrpcErrorNoFail is the same as MakeMyriGrpcError except it always returns an error
// either the original error or the error returned from MakeMyriGrpcError
func MakeMyriGrpcErrorNoFail(code codes.Code, statusstring string, err error, opts ...OptModifier) error {
	ok, err2 := MakeMyriGrpcError(code, statusstring, err, opts...)
	if !ok {
		return err
	} else {
		return err2
	}
}

// MakeMyriGrpcValidationError is make MyriError from protovalidate.ValidationError
func MakeMyriGrpcValidationError(code codes.Code, statusstring string, valErr *protovalidate.ValidationError, opts ...OptModifier) error {
	finalopts := defaultOpts()

	for _, opt := range opts {
		finalopts = opt(finalopts)
	}

	detail := &common.MyriError{
		Code:    uint32(code),
		Details: make([]string, 0),
	}

	for _, violation := range valErr.Violations {
		if violation.Proto.GetField() == nil {
			message := fmt.Sprintf("invalid field: %s",
				*violation.Proto.Message)
			detail.Details = append(detail.Details, message)
		} else {
			fieldNames := make([]string, 0)
			for _, element := range violation.Proto.GetField().Elements {
				fieldNames = append(fieldNames, *element.FieldName)
			}
			message := fmt.Sprintf("invalid field: %s %s",
				strings.Join(fieldNames, ". "),
				*violation.Proto.Message)
			detail.Details = append(detail.Details, message)
		}
	}

	// Convert the custom error detail to an Any type
	detailAny, err2 := anypb.New(detail)
	if err2 != nil {
		log.Errorf("failed to create error detail: %v", err2)
		_ = status.Errorf(codes.Internal, "Failed to create error detail: %v", err2)
	}

	// Create a status with the custom error detail
	st := status.New(code, statusstring)
	st, err2 = st.WithDetails(detailAny)
	if err2 != nil {
		log.Errorf("failed to add error detail: %v", err2)
		_ = status.Errorf(codes.Internal, "Failed to add error detail: %v", err2)
	}

	return st.Err()
}

var removeNonAlphaNumRE = regexp.MustCompile(`[^\w]`)

// func init() {
// 	removeNonAlphaNumRE = regexp.MustCompile(`[^\w]`)
// }

func MakeIndexFriendlyName(input string) string {
	// Convert to lowercase
	friendlyName := strings.ToLower(input)
	// Replace spaces with underscores
	friendlyName = strings.ReplaceAll(friendlyName, " ", "_")
	// Remove any non-alphanumeric characters except for underscores
	friendlyName = removeNonAlphaNumRE.ReplaceAllString(friendlyName, "")
	return friendlyName
}

// this is a convenience function to generate a global name for a virtual cluster
// it combines a cluster UUID with the name of the virtual cluster
// The global name is used as an index key for virtual clusters in different places
func VcGlobalName(clusteruuid string, vcname string) string {
	return clusteruuid + "-" + vcname
}

func VcGlobalPrefixForCluster(clusteruuid string) string {
	return clusteruuid + "-"
}

func ParseVcGlobalName(vcname string) (clusteruuid string, vcnameout string, err error) {
	parts := strings.SplitN(vcname, "-", 2)
	if len(parts) != 2 {
		err = fmt.Errorf("invalid virtual cluster global name: %s", vcname)
		return
	}
	clusteruuid = parts[0]
	vcnameout = parts[1]
	return
}

func MetaDeploymentGlobalName(tenantuuid string, metadeploymentname string) string {
	return tenantuuid + "." + MakeIndexFriendlyName(metadeploymentname)
}

func GetTenantIdFromMetaGlobalId(id string) (tenantuuid string, metadeploymentname string, err error) {
	parts := strings.Split(id, ".")
	if len(parts) != 2 {
		err = fmt.Errorf("invalid meta deployment global name: %s", id)
		return
	}
	tenantuuid = parts[0]
	metadeploymentname = parts[1]
	return
}

// this is used to index the k8s deployments inside the meta deployment
func MetaDeploymentAndSubK8sCompositeKey(metadeploymentname string, k8sdeployname string) string {
	return metadeploymentname + "$" + k8sdeployname
}

func IsValidTenantName(name string) bool {
	if len(name) < 1 {
		return false
	}
	return utils.IsValidRFC1123NoDot(name)
}

func IsValidClusterName(name string) bool {
	if len(name) < 1 {
		return false
	}
	return utils.IsValidRFC1123NoDot(name)
}

func IsValidVcName(name string) bool {
	if len(name) < 1 {
		return false
	}
	return utils.IsValidRFC1123(name)
}
