// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package v1

import (
	"context"
	"fmt"

	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	metaspec "github.com/myriplane/pkg/apispec/v1/metadeployment"
	tenantspec "github.com/myriplane/pkg/apispec/v1/tenant"
	"github.com/myriplane/pkg/utils/request"
	"google.golang.org/grpc"
)

type Determiner struct {
	//	patchType int
	// err error // unused
	Ctx context.Context
}

type PatchInfo struct {
	Type      int
	Tenant    *apiobjects.Tenant
	TenantReq *tenantspec.PatchTenantRequest
	MetaReq   *metaspec.PatchMDRequest
	Force     bool
}

func (d *Determiner) DoPatch(info *PatchInfo, conn *grpc.ClientConn) error {
	switch info.Type {
	case PATCH_TYPE_TENANT:
		return d.PatchTenant(info, conn)
	case PATCH_TYPE_METADEPLOY:
		return d.PatchMetaDeployment(info, conn)
	}
	return fmt.Errorf("no patch API available")
}

func (d *Determiner) DoPatchREST(info *PatchInfo, reqfactory *request.ReqFactory) error {
	switch info.Type {
	case PATCH_TYPE_TENANT:
		return d.PatchTenantREST(info, reqfactory)
	case PATCH_TYPE_METADEPLOY:
		return d.PatchMetaDeploymentREST(info, reqfactory)
	}
	return fmt.Errorf("no patch API available")
}

// delete is just like a patch but we call the DELETE API
func (d *Determiner) DoDelete(info *PatchInfo, conn *grpc.ClientConn) error {
	switch info.Type {
	case PATCH_TYPE_TENANT:
		return d.DeleteTenant(info, conn)
	case PATCH_TYPE_METADEPLOY:
		return d.DeleteMetaDeployment(info, conn)
	}
	return fmt.Errorf("no patch API available")
}

func (d *Determiner) DoDeleteREST(info *PatchInfo, reqfactory *request.ReqFactory) error {
	switch info.Type {
	case PATCH_TYPE_TENANT:
		return d.DeleteTenantREST(info, reqfactory)
	case PATCH_TYPE_METADEPLOY:
		return d.DeleteMetaDeploymentREST(info, reqfactory)
	}
	return fmt.Errorf("no patch API available")
}

// func (d *Determiner) PatchTenant(info *PatchInfo) error { // PatchTenant(tenant *apiobjects.Tenant, req *tenantspec.PatchTenantRequest) error {
// 	d.tenant = tenant
// 	d.tenantreq = req
// 	return nil
// }
