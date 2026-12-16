// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package v1

import (
	"fmt"

	"github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	metaspec "github.com/myriplane/pkg/apispec/v1/metadeployment"
	tenantspec "github.com/myriplane/pkg/apispec/v1/tenant"
	"google.golang.org/grpc"
	yaml "gopkg.in/yaml.v3"
)

const (
	// patch type constants
	PATCH_TYPE_UNKNOWN = iota
	PATCH_TYPE_TENANT
	PATCH_TYPE_METADEPLOY
)

type PatchExecutor interface {
	PatchTenant(info *PatchInfo, conn *grpc.ClientConn) error
	PatchMetaDeployment(info *PatchInfo, conn *grpc.ClientConn) error
	// PatchTenant(tenant *apiobjects.Tenant, req *tenantspec.PatchTenantRequest) error
	// PatchMetaDeployment(meta *apiobjects.MetaDeployment, req *metaspec.PatchMDRequest) error
}

func DeterminePatchType(data []byte, executor PatchExecutor, debuglevel int) (info *PatchInfo, err error) {
	info = &PatchInfo{}
	debuglevelint := int32(debuglevel)
	tenantsch, err := ParseIfTenant(data)
	if err == nil {
		if info.Tenant == nil {
			info.Tenant = &apiobjects.Tenant{}
		}
		// translate the schema to the API object
		info.TenantReq = &tenantspec.PatchTenantRequest{
			Options: "merge", // which is the default
			Tenant:  info.Tenant,
		}
		info.TenantReq.Tenant.Apiver = tenantsch.ApiVersion
		info.TenantReq.Tenant.Name = tenantsch.Metadata.Name
		info.TenantReq.Tenant.Uuid = tenantsch.Metadata.Uuid

		for _, vc := range tenantsch.Spec.VirtualCluster {
			if info.TenantReq.VirtualClusters == nil {
				info.TenantReq.VirtualClusters = make([]*tenantspec.TenantVCPatch, 0)
			}
			reapplyHooks := vc.ReapplyHooks
			info.TenantReq.VirtualClusters = append(info.TenantReq.VirtualClusters, &tenantspec.TenantVCPatch{
				Name:        vc.Name,
				ClusterName: vc.Cluster,
				DebugLevel:  &debuglevelint,
				VcAddons:    vc.VcAddons,
			})
			if reapplyHooks {
				info.TenantReq.VirtualClusters[len(info.TenantReq.VirtualClusters)-1].ReapplyHooks = &reapplyHooks
			}
			if vc.PauseBeforeHooks > 0 {
				info.TenantReq.VirtualClusters[len(info.TenantReq.VirtualClusters)-1].PauseBeforeHooks = &vc.PauseBeforeHooks
			}
			// tenantobj.VirtualClusterIds = append(tenantobj.VirtualClusterIds, &apiobjects.VCId{
			// 	Name: vc.Name,
			// })
		}

		//		err = executor.PatchTenant(info)
		if err != nil {
			return nil, err
		} else {
			info.Type = PATCH_TYPE_TENANT
			return info, nil
		}
	}
	// next type of patch...
	meta, err := ParseIfMetaDeployment(data)
	if err == nil {
		// translate the schema to the API object
		var metaobj apiobjects.MetaDeployment
		info.MetaReq = &metaspec.PatchMDRequest{
			Options:    "merge", // which is the default
			TenantName: meta.Metadata.TenantName,
			TenantId:   meta.Metadata.TenantId,
			DebugLevel: &debuglevelint,
			//	MetaDeployment: &metaobj,
		}
		metaobj.Apiver = meta.ApiVersion
		metaobj.Name = meta.Metadata.Name
		metaobj.Description = meta.Metadata.Description
		metaobj.VirtualClusters = &meta.Spec.VirtualClusters
		metaobj.Clusters = &meta.Spec.Clusters

		for _, deploy := range meta.Spec.Deploy {
			innerdep := &apiobjects.K8SDeployment{}
			// check to see whether the k8s key is a string value or a subtree of more YAML
			switch deploy.K8sDeployment.Kind {
			case yaml.ScalarNode:
				innerdep.Name = deploy.Name
				innerdep.DeploymentTxt = deploy.K8sDeployment.Value
				if metaobj.Deployments == nil {
					metaobj.Deployments = make(map[string]*apiobjects.K8SDeployment)
				}
				metaobj.Deployments[deploy.Name] = innerdep
			case yaml.MappingNode:
				// turn the deploy.K8s back into text from the YAML node
				var deployyaml []byte
				deployyaml, err = yaml.Marshal(&deploy.K8sDeployment)
				if err != nil {
					log.Errorf("error re-marshalling yaml for K8s deployment prep: %v", err)
					return nil, err
				}

				innerdep.Name = deploy.Name
				innerdep.DeploymentTxt = string(deployyaml)
				if metaobj.Deployments == nil {
					metaobj.Deployments = make(map[string]*apiobjects.K8SDeployment)
				}
				metaobj.Deployments[deploy.Name] = innerdep
			default:
				err = fmt.Errorf("poor YAML structure for 'k8s' key")
				return
			}
			if deploy.Cluster.Kind != 0 {
				switch deploy.Cluster.Kind {
				case yaml.ScalarNode:
					innerdep.Clusters = []*apiobjects.ClusterId{
						{
							Name: deploy.Cluster.Value,
						},
					}
				case yaml.SequenceNode:
					var clusters []*apiobjects.ClusterId
					if err = deploy.Cluster.Decode(&clusters); err != nil {
						err = fmt.Errorf("failed to decode cluster sequence: %w", err)
						return
					}
					innerdep.Clusters = clusters
				default:
					err = fmt.Errorf("poor YAML structure for 'cluster' key")
					return
				}
			}
			// if deploy.VC != nil {
			// 	innerdep.VirtualClusters = deploy.VC
			// }
			log.Debugf("deploy.VC.Kind = %d", deploy.VC.Kind)
			if deploy.VC.Kind != 0 {
				switch deploy.VC.Kind {
				case yaml.ScalarNode:
					innerdep.VirtualClusters = []*apiobjects.VCId{
						{
							Name: deploy.VC.Value,
						},
					}
				case yaml.SequenceNode:
					log.Debugf("deploy.VC.Kind = yaml.SequenceNode (%s)", deploy.VC.Value)
					var vcs []*apiobjects.VCId

					if err = deploy.VC.Decode(&vcs); err != nil {
						err = fmt.Errorf("failed to decode cluster sequence: %w", err)
						return
					}
					innerdep.VirtualClusters = vcs
					log.Debugf("innerdep.VirtualClusters = %v %d", innerdep.VirtualClusters, len(innerdep.VirtualClusters))
					// for _, vc := range innerdep.VirtualClusters {
					// 	log.Debugf("vc = %+v", vc)
					// 	spew.Dump(vc)
					// }
				default:
					err = fmt.Errorf("poor YAML structure for 'virtualCluster' key")
					return
				}
			}

		}

		info.MetaReq.MetaDeployment = &metaobj

		// err = executor.PatchMetaDeployment(info)
		if err != nil {
			return nil, err
		} else {
			info.Type = PATCH_TYPE_METADEPLOY
			return info, nil
		}
	}

	if err != nil {
		log.Debugf("determiner: no patch API available: %v", err)
		err = fmt.Errorf("determiner: no patch API available")
	}
	return nil, err
}
