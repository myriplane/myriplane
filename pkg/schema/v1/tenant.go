// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package v1

import (
	"fmt"
	"net/http"
	"os"

	"github.com/myriplane/config"
	"github.com/myriplane/log"
	commonspec "github.com/myriplane/pkg/apispec/v1/common"
	tenantspec "github.com/myriplane/pkg/apispec/v1/tenant"
	"github.com/myriplane/pkg/utils"
	"github.com/myriplane/pkg/utils/request"
	"google.golang.org/grpc"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/anypb"
	yaml "gopkg.in/yaml.v3"
)

type Tenant struct {
	ApiVersion string `json:"myriApiversion" yaml:"myriApiversion"`
	Kind       string `json:"kind" yaml:"kind"`
	Metadata   struct {
		Name string `json:"name" yaml:"name"`
		Uuid string `json:"uuid" yaml:"uuid"`
	} `json:"metadata" yaml:"metadata"`
	Spec struct {
		Name string `json:"name" yaml:"name"`
		// cluster_version_name string `json:"cluster_version_name"`
		// clusters []string `json:"clusters"`
		VirtualCluster []struct {
			Name    string `json:"name" yaml:"name"`
			Cluster string `json:"cluster" yaml:"cluster"`
			// if true all hooks will be reapplied even if they are marked as SUCCESS or FAILURE already
			ReapplyHooks     bool     `json:"reapplyHooks" yaml:"reapplyHooks"`
			PauseBeforeHooks int64    `json:"pauseBeforeHooks" yaml:"pauseBeforeHooks"`
			VcAddons         []string `json:"vcAddons" yaml:"vcAddons"`
			// uuid string `json:"uuid"`
		} `json:"virtualClusters" yaml:"virtualClusters"`
	} `json:"spec" yaml:"spec"`
}

type ErrInvalidApiVersionT struct{}

var ErrInvalidApiVersion = ErrInvalidApiVersionT{}

func (e ErrInvalidApiVersionT) Error() string {
	return "invalid api version"
}

type ErrInvalidKindT struct{}

var ErrInvalidKind = ErrInvalidKindT{}

func (e ErrInvalidKindT) Error() string {
	return "invalid kind"
}

func ParseIfTenant(data []byte) (*Tenant, error) {
	var tenant Tenant

	err := yaml.Unmarshal(data, &tenant)
	if err != nil {
		return nil, err
	}
	if tenant.ApiVersion != "tenants/v1" {
		log.Debugf("Invalid api version: [%s]", tenant.ApiVersion)
		return nil, ErrInvalidApiVersion
	}
	if tenant.Kind != "Tenant" {
		return nil, ErrInvalidKind
	}
	return &tenant, nil
}

// applyCtlFlagsToTenantPatch sets options and prune from CLI flags (--reconcile / --prune).
func applyCtlFlagsToTenantPatch(req *tenantspec.PatchTenantRequest) {
	rtc := config.GetCtlRuntimeConfig()
	if rtc.Reconcile {
		req.Options = "reconcile"
		req.Prune = rtc.Prune
	} else {
		req.Options = "merge"
		req.Prune = false
	}
}

func (d *Determiner) PatchTenantREST(info *PatchInfo, reqfactory *request.ReqFactory) error {
	req := info.TenantReq
	if req == nil {
		req = &tenantspec.PatchTenantRequest{}
	}
	applyCtlFlagsToTenantPatch(req)
	respinfo := &tenantspec.PatchTenantResponse{}
	req.Force = info.Force
	if config.GetCtlRuntimeConfig().Pretend {
		fmt.Printf("Request: PatchTenant(%+v)\n", req)
		fmt.Printf("Did not send. --pretend\n")
		fmt.Printf("Hint: use -g flag with --pretend for a detailed action preview\n")
		return nil
	}

	resp, err := reqfactory.Send(d.Ctx, http.MethodPatch, config.CtlAPIPath("api", "v1", "tenant"), req)
	//	res, err := svc.PatchMetaDeployment(d.Ctx, req)
	if err != nil {
		log.Errorf("Error sending request: %v", err)
		os.Exit(2)
	}
	if resp.StatusCode != http.StatusOK {
		log.Errorf("Error on request. %s\n%v", resp.Status, resp.Body)
	} else {
		if resp.Body != nil {
			bodyb, err := utils.ReadCloserToBytes(resp.Body)
			if err != nil {
				log.Errorf("Error reading response: %v", err)
				os.Exit(2)
			}
			err = protojson.Unmarshal(bodyb, respinfo)
			if err != nil {
				if config.GetCtlConfig().Debug {
					details := utils.GetJSONErrorContextPretty(err, bodyb)
					log.Errorf("Error unmarshalling response: %v", err)
					log.Errorf("Error context: %v", details)
					os.Exit(2)
				} else {
					details := utils.GetJSONErrorContext(err, bodyb)
					log.Errorf("Error unmarshalling response: %v", err)
					log.Errorf("Error context: %v", details)
					os.Exit(2)
				}
				return err
			}
		}
	}
	log.Debugf("Request successful")
	log.Infof("Details: %+v", respinfo)
	return nil
}

func (d *Determiner) PatchTenant(info *PatchInfo, conn *grpc.ClientConn) error {
	svc := tenantspec.NewTenantServiceClient(conn)
	req := info.TenantReq
	if req == nil {
		req = &tenantspec.PatchTenantRequest{}
	}
	applyCtlFlagsToTenantPatch(req)
	req.Force = info.Force
	if config.GetCtlRuntimeConfig().Pretend {
		return PretendPatchTenant(d.Ctx, svc, req)
	}

	res, err := svc.PatchTenant(d.Ctx, req)
	if err != nil {
		log.Errorf("Error sending request: %v", err)
		st, ok := status.FromError(err)
		if ok {
			// Handle gRPC error
			log.Errorf("gRPC error: %v, %v", st.Code(), st.Message())
			for _, detail := range st.Details() {
				switch t := detail.(type) {
				case *anypb.Any:
					customDetail := &commonspec.MyriError{}
					if err := t.UnmarshalTo(customDetail); err == nil {
						log.Errorf("Custom error detail: %v", customDetail)
					} else {
						log.Errorf("Failed to unmarshal custom error detail: %v", err)
					}
				default:
					log.Errorf("Unexpected error detail: %v", t)
				}
			}
			os.Exit(2)
			// return fmt.Errorf("request failed: %w", err)
		} else {
			// Handle non-gRPC error
			log.Errorf("Error sending request: %v", err)
			os.Exit(2)
			// return fmt.Errorf("request failed (2): %w", err)
		}
		return err
	}
	log.Debugf("Request successful")
	log.Infof("Details: %+v", res)
	return nil
}

func (d *Determiner) DeleteTenant(info *PatchInfo, conn *grpc.ClientConn) error {
	svc := tenantspec.NewTenantServiceClient(conn)
	req := info.TenantReq
	if req == nil {
		req = &tenantspec.PatchTenantRequest{
			Options: "merge", // which is the default
		}
	} else {
		req.Options = "merge"
	}
	req.Force = info.Force
	res, err := svc.DeleteTenant(d.Ctx, req)
	if err != nil {
		log.Errorf("Error sending request: %v", err)
		st, ok := status.FromError(err)
		if ok {
			// Handle gRPC error
			log.Errorf("gRPC error: %v, %v", st.Code(), st.Message())
			for _, detail := range st.Details() {
				switch t := detail.(type) {
				case *anypb.Any:
					customDetail := &commonspec.MyriError{}
					if err := t.UnmarshalTo(customDetail); err == nil {
						log.Errorf("Custom error detail: %v", customDetail)
					} else {
						log.Errorf("Failed to unmarshal custom error detail: %v", err)
					}
				default:
					log.Errorf("Unexpected error detail: %v", t)
				}
			}
			os.Exit(2)
			// return fmt.Errorf("request failed: %w", err)
		} else {
			// Handle non-gRPC error
			log.Errorf("Error sending request: %v", err)
			os.Exit(2)
			// return fmt.Errorf("request failed (2): %w", err)
		}
		return err
	} else {
		log.Debugf("Request successful")
		log.Infof("Details: %+v", res)
	}
	return nil
}

func (d *Determiner) DeleteTenantREST(info *PatchInfo, reqfactory *request.ReqFactory) error {
	respinfo := &tenantspec.PatchTenantResponse{}
	req := info.TenantReq
	if req == nil {
		req = &tenantspec.PatchTenantRequest{
			Options: "merge", // which is the default
		}
	} else {
		req.Options = "merge"
	}
	req.Force = info.Force
	resp, err := reqfactory.Send(d.Ctx, http.MethodPost, config.CtlAPIPath("api", "v1", "tenant", "delete"), req)

	if err != nil {
		log.Errorf("Error sending request: %v", err)
		os.Exit(2)
	}
	if resp.StatusCode != http.StatusOK {
		log.Errorf("Error on request. %s\n%v", resp.Status, resp.Body)
	} else {
		if resp.Body != nil {
			bodyb, err := utils.ReadCloserToBytes(resp.Body)
			if err != nil {
				log.Errorf("Error reading response: %v", err)
				os.Exit(2)
			}
			err = protojson.Unmarshal(bodyb, respinfo)
			if err != nil {
				if config.GetCtlConfig().Debug {
					details := utils.GetJSONErrorContextPretty(err, bodyb)
					log.Errorf("Error unmarshalling response: %v", err)
					log.Errorf("Error context: %v", details)
					os.Exit(2)
				} else {
					details := utils.GetJSONErrorContext(err, bodyb)
					log.Errorf("Error unmarshalling response: %v", err)
					log.Errorf("Error context: %v", details)
					os.Exit(2)
				}
			}
		}
	}
	log.Debugf("Request successful")
	log.Infof("Details: %+v", respinfo)
	return nil
}
