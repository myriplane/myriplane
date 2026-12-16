// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package v1

import (
	"bytes"
	"fmt"
	"net/http"
	"os"

	"github.com/davecgh/go-spew/spew"
	"github.com/myriplane/config"
	"github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	commonspec "github.com/myriplane/pkg/apispec/v1/common"
	metaspec "github.com/myriplane/pkg/apispec/v1/metadeployment"
	"github.com/myriplane/pkg/utils"
	"github.com/myriplane/pkg/utils/request"
	"google.golang.org/grpc"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/anypb"
	yaml "gopkg.in/yaml.v3"
)

type MetaInnerDeployment struct {
	Name string `json:"name" yaml:"name"`
	// deploy on the cluster (not on a VC) - this is currently not supported
	Cluster yaml.Node `json:"cluster" yaml:"cluster"`
	// if set these will override the cluster and virtual cluster in Spec
	// deploy on a specific virtual cluster
	VC yaml.Node `json:"virtualCluster" yaml:"virtualCluster"`
	//VC []*apiobjects.VCId `json:"virtualCluster" yaml:"virtualCluster"`
	// Anything under 'k8s' is passed to the k8s client library - so we keep it as a YAML node
	K8sDeployment yaml.Node `json:"k8s" yaml:"k8s"`
}

type MetaDeployment struct {
	ApiVersion string `json:"myriApiversion" yaml:"myriApiversion"`
	Kind       string `json:"kind" yaml:"kind"`
	Metadata   struct {
		// the tenant name
		TenantName string `json:"tenantName" yaml:"tenantName"`
		// or the tenant ID may be used
		TenantId string `json:"tenantId" yaml:"tenantId"`
		// the MetaDeployment name
		Name        string `json:"name" yaml:"name"`
		Description string `json:"description" yaml:"description"`
	} `json:"metadata" yaml:"metadata"`
	Spec struct {
		Name            string                   `json:"name" yaml:"name"`
		Clusters        apiobjects.ClusterMDSpec `json:"clusterSpec" yaml:"clusterSpec"`
		VirtualClusters apiobjects.VCMDSpec      `json:"vcSpec" yaml:"vcSpec"`
		Deploy          []*MetaInnerDeployment   `json:"deploy" yaml:"deploy"`
	} `json:"spec" yaml:"spec"`
}

type ErrInvalidTenantNameT struct{}

var ErrInvalidTenantName = ErrInvalidTenantNameT{}

func (e ErrInvalidTenantNameT) Error() string {
	return "invalid tenant name"
}

type ErrInvalidDeploymentT struct{}

var ErrInvalidDeployment = ErrInvalidDeploymentT{}

func (e ErrInvalidDeploymentT) Error() string {
	return "invalid deployment"
}

func ParseIfMetaDeployment(data []byte) (*MetaDeployment, error) {
	var dep MetaDeployment
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	err := decoder.Decode(&dep)
	//	err := yaml.UnmarshalStrict(data, &dep)
	if err != nil {
		return nil, err
	}
	if dep.ApiVersion != "meta/v1" {
		log.Debugf("Invalid api version: [%s]", dep.ApiVersion)
		return nil, ErrInvalidApiVersion
	}
	if dep.Kind != "MetaDeployment" {
		return nil, ErrInvalidKind
	}
	if dep.Metadata.TenantName == "" {
		return nil, ErrInvalidTenantName
	}
	if dep.Spec.Deploy == nil {
		return nil, ErrInvalidDeployment
	}
	// if config.GetCtlConfig().Verbose2 && config.GetCtlConfig().Debug {
	// 	fmt.Printf("Parsed: \n")
	// 	// Create a custom configuration with a tab as the indent character
	// 	c := spew.ConfigState{
	// 		Indent:                  "\t",
	// 		DisableCapacities:       true,
	// 		DisablePointerAddresses: true,
	// 	}
	// 	c.Dump(&dep)
	// }
	return &dep, nil
}

func (d *Determiner) PatchMetaDeploymentREST(info *PatchInfo, reqfactory *request.ReqFactory) error {
	req := info.MetaReq
	if req == nil {
		return fmt.Errorf("no MetaDeployment request provided")
	} else {
		req.Options = "merge"
	}
	respinfo := &metaspec.PatchMDResponse{}
	req.Force = info.Force
	resp, err := reqfactory.Send(d.Ctx, http.MethodPatch, config.CtlAPIPath("api", "v1", "meta"), req)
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

func (d *Determiner) PatchMetaDeployment(info *PatchInfo, conn *grpc.ClientConn) error {
	svc := metaspec.NewMetaDeploymentServiceClient(conn)
	req := info.MetaReq
	if req == nil {
		return fmt.Errorf("no MetaDeployment request provided")
	} else {
		req.Options = "merge"
	}
	req.Force = info.Force
	if config.GetCtlConfig().Verbose > 1 && config.GetCtlConfig().Debug {
		fmt.Printf("Request: \n")
		// Create a custom configuration with a tab as the indent character
		c := spew.ConfigState{
			Indent:                  "\t",
			DisableCapacities:       true,
			DisablePointerAddresses: true,
		}
		c.Dump(info.MetaReq)
	}
	if config.GetCtlRuntimeConfig().Pretend {
		fmt.Printf("Request:  PatchMetaDeployment(%+v)\n", req)
		fmt.Printf("Did not send. --pretend\n")
		return nil
	}
	res, err := svc.PatchMetaDeployment(d.Ctx, req)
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

func (d *Determiner) DeleteMetaDeployment(info *PatchInfo, conn *grpc.ClientConn) error {
	svc := metaspec.NewMetaDeploymentServiceClient(conn)
	req := info.MetaReq
	if req == nil {
		return fmt.Errorf("no MetaDeployment request provided")
	}
	//		req.Options = "merge"
	req.Force = info.Force
	res, err := svc.DeleteMetaDeployment(d.Ctx, req)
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

func (d *Determiner) DeleteMetaDeploymentREST(info *PatchInfo, reqfactory *request.ReqFactory) error {
	req := info.MetaReq
	if req == nil {
		return fmt.Errorf("no MetaDeployment request provided")
	} else {
		req.Options = "merge"
	}
	respinfo := &metaspec.PatchMDResponse{}
	req.Force = info.Force
	resp, err := reqfactory.Send(d.Ctx, http.MethodPost, config.CtlAPIPath("api", "v1", "meta", "delete"), req)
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
