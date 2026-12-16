// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package permissions

// SystemRolePermissions defines permissions granted when a role is assigned at system level.
var SystemRolePermissions = map[string][]string{
	"root": {
		"*", // Root has all permissions
	},
	"admin": {
		"superadmin.*", // All superadmin operations
	},
	"viewer": {
		"tenant.list", // Allow listing tenants (results filtered by membership)
	},
}

// TenantRolePermissions defines permissions granted when a role is assigned to a tenant.
// The {tenant_uuid} placeholder is replaced with the actual tenant UUID at assignment time.
var TenantRolePermissions = map[string][]string{
	"tenant_admin": {
		"tenant.{tenant_uuid}.*", // Full control over tenant
	},
	// tenant_superadmin_owner: First owner (creator) and delegated superadmins
	// Has all tenant permissions PLUS superadmin-specific permissions
	"tenant_superadmin_owner": {
		"tenant.{tenant_uuid}.*",
		"tenant.{tenant_uuid}.superadmin.*",
	},
	// tenant_owner: Regular owner without superadmin privileges
	"tenant_owner": {
		"tenant.{tenant_uuid}.*",
	},
	"tenant_operator": {
		"tenant.{tenant_uuid}.vc.create",
		"tenant.{tenant_uuid}.vc.delete",
		"tenant.{tenant_uuid}.vc.modify",
		"tenant.{tenant_uuid}.vc.list",
		"tenant.{tenant_uuid}.vc.stats",
		"tenant.{tenant_uuid}.cluster.create",
		"tenant.{tenant_uuid}.cluster.delete",
		"tenant.{tenant_uuid}.cluster.modify",
		"tenant.{tenant_uuid}.cluster.list",
		"tenant.{tenant_uuid}.metadeployment.create",
		"tenant.{tenant_uuid}.metadeployment.delete",
		"tenant.{tenant_uuid}.metadeployment.modify",
		"tenant.{tenant_uuid}.metadeployment.list",
		"tenant.{tenant_uuid}.network.create",
		"tenant.{tenant_uuid}.network.delete",
		"tenant.{tenant_uuid}.network.modify",
		"tenant.{tenant_uuid}.network.list",
		"tenant.{tenant_uuid}.network_policy.read",
		"tenant.{tenant_uuid}.network_policy.write",
		"tenant.{tenant_uuid}.kubeconfig.export",
		"tenant.{tenant_uuid}.user.list",
	},
	"tenant_viewer": {
		"tenant.{tenant_uuid}.*.list",
		"tenant.{tenant_uuid}.*.read",
		"tenant.{tenant_uuid}.*.stats",
		"tenant.{tenant_uuid}.read",
		"tenant.{tenant_uuid}.stats",
		"tenant.{tenant_uuid}.list",
	},
	"tenant_member": {
		"tenant.{tenant_uuid}.vc.list",
		"tenant.{tenant_uuid}.cluster.list",
	},
}

// BuiltInRoles lists all built-in role names
var BuiltInRoles = map[string]bool{
	// System roles
	"root":   true,
	"admin":  true,
	"viewer": true,
	// Tenant roles
	"tenant_admin":            true,
	"tenant_superadmin_owner": true,
	"tenant_owner":            true,
	"tenant_operator":         true,
	"tenant_viewer":           true,
	"tenant_member":           true,
}

// IsBuiltInRole checks if a role name is a built-in role
func IsBuiltInRole(roleName string) bool {
	return BuiltInRoles[roleName]
}

// GetRolePermissions returns the permission templates for a role at a given scope
func GetRolePermissions(roleName, scopeType string) []string {
	switch scopeType {
	case ScopeSystem:
		if perms, ok := SystemRolePermissions[roleName]; ok {
			return perms
		}
	case ScopeTenant:
		if perms, ok := TenantRolePermissions[roleName]; ok {
			return perms
		}
	}
	return nil
}
