// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package authware

import (
	"fmt"
	"strings"
	"sync"

	loglib "github.com/myriplane/log"
	authannotations "github.com/myriplane/pkg/server/authware/proto"
	myriplaneauth "github.com/myriplane/protoext/myriplane/auth"
	"google.golang.org/genproto/googleapis/api/annotations"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
)

var log *loglib.TaggedLogger

func init() {
	log = loglib.GetTaggedLogger("AUTHWR", "Auth middleware subsystem")
}

// MethodInfo holds precomputed information about a gRPC method
type MethodInfo struct {
	Method              string
	Path                string
	NeedAuth            bool
	RequiredPermissions []string   // from myriplane.auth.permission annotation
	RequireAll          bool       // AND vs OR logic
	HasOrRequirements   bool       // if true, OrRequirements has entries
	OrRequirements      [][]string // alternative permission sets (from `or` field)
}

var methodHTTPMap = make(map[string]*MethodInfo)
var muMethodMap sync.RWMutex

var precomputedOk bool

// grpc uses these two way to name functions:
// example:  myriplane.v1.status.StatusService.GetStatus
// and: /myriplane.v1.status.StatusService/GetStatus
// this transforms the first into the second, which is the one used by
// grpc over HTTP2
func transformToSlashFormat(grpcMethod string) string {
	if len(grpcMethod) == 0 {
		return grpcMethod
	}

	var builder strings.Builder
	builder.WriteByte('/')

	lastDotIndex := strings.LastIndex(grpcMethod, ".")
	if lastDotIndex == -1 {
		builder.WriteString(grpcMethod)
		return builder.String()
	}

	builder.WriteString(grpcMethod[:lastDotIndex])
	builder.WriteByte('/')
	builder.WriteString(grpcMethod[lastDotIndex+1:])

	return builder.String()
}

func precomputeHTTPMethods() {
	if !precomputedOk {
		protoregistry.GlobalFiles.RangeFiles(func(fd protoreflect.FileDescriptor) bool {
			for i := 0; i < fd.Services().Len(); i++ {
				service := fd.Services().Get(i)
				for j := 0; j < service.Methods().Len(); j++ {
					method := service.Methods().Get(j)
					fn := method.FullName()
					fn2 := transformToSlashFormat(string(fn))
					// only worry about myriplane RPCs
					if strings.Contains(string(fn), "myriplane") || strings.Contains(string(fn), "cluster") {
						priv, err := getPrivileged(method)
						if err != nil {
							log.Debugf("(this is likely expected) Error extracting privileged for %s: %v", fn, err)
						} else {
							if priv {
								log.Debugf("Method %s is privileged", fn)
							}
						}
						httpMethod, httpPath, err := getHTTPMethodAndPath(method)
						if err != nil {
							log.Debugf("(this is likely expected) Error extracting HTTP method and path for %s: %v", fn, err)
						}

						// Extract permission requirements
						perms, requireAll, orGroups, permErr := getRequiredPermissions(method)
						if permErr != nil {
							log.Debugf("No permission annotation for %s: %v", fn, permErr)
						}

						info := &MethodInfo{
							Method:              httpMethod,
							Path:                httpPath,
							NeedAuth:            priv,
							RequiredPermissions: perms,
							RequireAll:          requireAll,
						}
						if len(orGroups) > 0 {
							info.HasOrRequirements = true
							info.OrRequirements = orGroups
						}

						muMethodMap.Lock()
						methodHTTPMap[string(fn2)] = info
						muMethodMap.Unlock()
						log.Debugf("Precomputed HTTP method and path for %s: %s %s (perms=%v, or=%v)", fn2, httpMethod, httpPath, perms, orGroups)
					}
				}
			}
			return true
		})
		precomputedOk = true
	}
}

// getRequiredPermissions extracts the myriplane.auth.permission extension from a method descriptor.
// Returns: (needs, requireAll, orGroups, error)
func getRequiredPermissions(methodDesc protoreflect.MethodDescriptor) ([]string, bool, [][]string, error) {
	options := methodDesc.Options().(*descriptorpb.MethodOptions)
	ext := proto.GetExtension(options, myriplaneauth.E_Permission)
	if ext == nil {
		return nil, false, nil, fmt.Errorf("no permission extension found")
	}

	permReq, ok := ext.(*myriplaneauth.PermissionRequirement)
	if !ok || permReq == nil {
		return nil, false, nil, fmt.Errorf("invalid permission extension type")
	}

	// Handle the `or` field — each entry is an alternative permission set
	var orGroups [][]string
	if len(permReq.Or) > 0 {
		for _, orReq := range permReq.Or {
			if len(orReq.Needs) > 0 {
				orGroups = append(orGroups, orReq.Needs)
			}
		}
	}

	return permReq.Needs, permReq.RequireAll, orGroups, nil
}

func getHTTPMethodAndPath(methodDesc protoreflect.MethodDescriptor) (string, string, error) {
	options := methodDesc.Options().(*descriptorpb.MethodOptions)
	ext := proto.GetExtension(options, annotations.E_Http)

	httpRule, ok := ext.(*annotations.HttpRule)
	if !ok {
		return "", "", fmt.Errorf("no HTTP rule found")
	}
	if httpRule == nil {
		return "", "", fmt.Errorf("no HTTP rule found")
	}
	if httpRule.Pattern == nil {
		return "", "", fmt.Errorf("no HTTP pattern found")
	}
	switch pattern := httpRule.Pattern.(type) {
	case *annotations.HttpRule_Get:
		return "GET", pattern.Get, nil
	case *annotations.HttpRule_Post:
		return "POST", pattern.Post, nil
	case *annotations.HttpRule_Put:
		return "PUT", pattern.Put, nil
	case *annotations.HttpRule_Delete:
		return "DELETE", pattern.Delete, nil
	case *annotations.HttpRule_Patch:
		return "PATCH", pattern.Patch, nil
	case *annotations.HttpRule_Custom:
		return pattern.Custom.Kind, pattern.Custom.Path, nil
	default:
		return "", "", fmt.Errorf("unsupported HTTP method")
	}
}

func getPrivileged(methodDesc protoreflect.MethodDescriptor) (bool, error) {
	options := methodDesc.Options().(*descriptorpb.MethodOptions)
	ext := proto.GetExtension(options, authannotations.E_Noauth)
	if ext != nil {
		noauthok, ok := ext.(bool)
		if !ok {
			return true, fmt.Errorf("invalid extension type")
		}
		return !noauthok, nil
	}
	// by default all APIs require auth
	return true, nil
}

// GetMethodPermissions returns the required permissions and requireAll flag for a gRPC method
func GetMethodPermissions(grpcMethod string) ([]string, bool) {
	muMethodMap.RLock()
	defer muMethodMap.RUnlock()
	if info, ok := methodHTTPMap[grpcMethod]; ok {
		return info.RequiredPermissions, info.RequireAll
	}
	return nil, false
}

// GetMethodInfo returns the full MethodInfo for a gRPC method
func GetMethodInfo(grpcMethod string) *MethodInfo {
	muMethodMap.RLock()
	defer muMethodMap.RUnlock()
	if info, ok := methodHTTPMap[grpcMethod]; ok {
		return info
	}
	return nil
}
