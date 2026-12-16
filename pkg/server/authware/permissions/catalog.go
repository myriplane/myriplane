// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

// Package permissions provides permission definitions and resolution logic for RBAC.
package permissions

// Permission constants - hierarchical dotted lowercase strings.
// These are used as documentation and for type-safety when referencing permissions.
// The actual permission strings used in APIs may include scope placeholders.
const (
	// Superadmin permissions (system-wide operations)
	SuperadminUserCreate = "superadmin.user.create"
	SuperadminUserDelete = "superadmin.user.delete"
	SuperadminUserModify = "superadmin.user.modify"
	SuperadminUserList   = "superadmin.user.list"
	SuperadminKVRead     = "superadmin.kv.read"
	SuperadminKVWrite    = "superadmin.kv.write"
	SuperadminAll        = "superadmin.*"

	// Superadmin tenant management permissions (system-level operations on tenants)
	SuperadminTenantCreate = "superadmin.tenant.create"
	SuperadminTenantDelete = "superadmin.tenant.delete"
	SuperadminTenantModify = "superadmin.tenant.modify"
	SuperadminTenantList   = "superadmin.tenant.list"
	SuperadminTenantRead   = "superadmin.tenant.read"
	SuperadminTenantStats  = "superadmin.tenant.stats"

	// Superadmin federation management
	SuperadminFederationCreate = "superadmin.federation.create"
	SuperadminFederationDelete = "superadmin.federation.delete"
	SuperadminFederationModify = "superadmin.federation.modify"
	SuperadminFederationList   = "superadmin.federation.list"

	// Non-scoped tenant permissions (no specific tenant UUID required)
	TenantListAll = "tenant.list" // List tenants (filtered by membership)

	// Tenant-scoped permissions (these use {tenant_uuid} placeholder in API annotations)
	TenantAdmin  = "tenant.{tenant_uuid}.admin"
	TenantRead   = "tenant.{tenant_uuid}.read"
	TenantModify = "tenant.{tenant_uuid}.modify"
	TenantStats  = "tenant.{tenant_uuid}.stats"
	TenantList   = "tenant.{tenant_uuid}.list"
	TenantAll    = "tenant.{tenant_uuid}.*"

	// Tenant superadmin permissions (only for superadmin owners)
	TenantSuperadminAll = "tenant.{tenant_uuid}.superadmin.*"

	// Tenant virtual cluster permissions
	TenantVCCreate = "tenant.{tenant_uuid}.vc.create"
	TenantVCDelete = "tenant.{tenant_uuid}.vc.delete"
	TenantVCModify = "tenant.{tenant_uuid}.vc.modify"
	TenantVCList   = "tenant.{tenant_uuid}.vc.list"
	TenantVCStats  = "tenant.{tenant_uuid}.vc.stats"

	// VC-scoped network policy permissions
	TenantVCNetworkPolicyRead  = "tenant.{tenant_uuid}.vc.{vc_id}.network_policy.read"
	TenantVCNetworkPolicyWrite = "tenant.{tenant_uuid}.vc.{vc_id}.network_policy.write"

	// Tenant-level network policy permissions
	TenantNetworkPolicyRead  = "tenant.{tenant_uuid}.network_policy.read"
	TenantNetworkPolicyWrite = "tenant.{tenant_uuid}.network_policy.write"

	// Tenant cluster permissions
	TenantClusterCreate = "tenant.{tenant_uuid}.cluster.create"
	TenantClusterDelete = "tenant.{tenant_uuid}.cluster.delete"
	TenantClusterModify = "tenant.{tenant_uuid}.cluster.modify"
	TenantClusterList   = "tenant.{tenant_uuid}.cluster.list"

	// Tenant metadeployment permissions
	TenantMetadeploymentCreate = "tenant.{tenant_uuid}.metadeployment.create"
	TenantMetadeploymentDelete = "tenant.{tenant_uuid}.metadeployment.delete"
	TenantMetadeploymentModify = "tenant.{tenant_uuid}.metadeployment.modify"
	TenantMetadeploymentList   = "tenant.{tenant_uuid}.metadeployment.list"

	// Tenant network permissions
	TenantNetworkCreate = "tenant.{tenant_uuid}.network.create"
	TenantNetworkDelete = "tenant.{tenant_uuid}.network.delete"
	TenantNetworkModify = "tenant.{tenant_uuid}.network.modify"
	TenantNetworkList   = "tenant.{tenant_uuid}.network.list"

	// Tenant kubeconfig export
	TenantKubeconfigExport = "tenant.{tenant_uuid}.kubeconfig.export"

	// Tenant member management permissions
	TenantMemberAdd    = "tenant.{tenant_uuid}.member.add"
	TenantMemberModify = "tenant.{tenant_uuid}.member.modify"
	TenantMemberRemove = "tenant.{tenant_uuid}.member.remove"
	TenantMemberList   = "tenant.{tenant_uuid}.member.list"

	// Tenant user management permissions
	TenantUserCreate = "tenant.{tenant_uuid}.user.create"
	TenantUserDelete = "tenant.{tenant_uuid}.user.delete"
	TenantUserModify = "tenant.{tenant_uuid}.user.modify"
	TenantUserList   = "tenant.{tenant_uuid}.user.list"
)

// Scope types for role assignments
const (
	ScopeSystem = "system"
	ScopeTenant = "tenant"
)

// Placeholders used in permission strings
const (
	PlaceholderTenantUUID = "{tenant_uuid}"
	PlaceholderVCID       = "{vc_id}"
)
