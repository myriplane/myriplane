// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package permissions

import (
	"testing"

	permcache "github.com/myriplane/pkg/server/authware/permissions/cache"
)

// Tests for tree-based permission matching using cache functions

func TestCacheCheckAccess_ExactMatch(t *testing.T) {
	allow := []string{"superadmin.kv.read"}
	deny := []string{}

	if !permcache.CheckAccessFromStrings(allow, deny, "superadmin.kv.read") {
		t.Error("exact match should succeed")
	}
}

func TestCacheCheckAccess_UniversalWildcard(t *testing.T) {
	allow := []string{"*"}
	deny := []string{}

	if !permcache.CheckAccessFromStrings(allow, deny, "superadmin.kv.read") {
		t.Error("universal wildcard should match anything")
	}
	if !permcache.CheckAccessFromStrings(allow, deny, "tenant.abc.vc.create") {
		t.Error("universal wildcard should match anything")
	}
}

func TestCacheCheckAccess_TrailingWildcard(t *testing.T) {
	allow := []string{"tenant.abc.*"}
	deny := []string{}

	if !permcache.CheckAccessFromStrings(allow, deny, "tenant.abc.vc.create") {
		t.Error("trailing wildcard should match")
	}
	if !permcache.CheckAccessFromStrings(allow, deny, "tenant.abc.vc.delete") {
		t.Error("trailing wildcard should match")
	}
	if permcache.CheckAccessFromStrings(allow, deny, "tenant.xyz.vc.create") {
		t.Error("wildcard should not match different tenant")
	}
}

func TestCacheCheckAccess_SuperadminWildcard(t *testing.T) {
	allow := []string{"superadmin.*"}
	deny := []string{}

	if !permcache.CheckAccessFromStrings(allow, deny, "superadmin.kv.read") {
		t.Error("superadmin wildcard should match")
	}
	if !permcache.CheckAccessFromStrings(allow, deny, "superadmin.user.create") {
		t.Error("superadmin wildcard should match")
	}
	if permcache.CheckAccessFromStrings(allow, deny, "tenant.abc.vc.create") {
		t.Error("superadmin wildcard should not match tenant permissions")
	}
}

func TestCacheCheckAccess_NoMatch(t *testing.T) {
	allow := []string{"superadmin.kv.read"}
	deny := []string{}

	if permcache.CheckAccessFromStrings(allow, deny, "superadmin.kv.write") {
		t.Error("different permissions should not match")
	}
}

func TestCacheCheckAccess_AllowOnly(t *testing.T) {
	allow := []string{"superadmin.*"}
	deny := []string{}

	if !permcache.CheckAccessFromStrings(allow, deny, "superadmin.kv.read") {
		t.Error("should allow with matching allow permission")
	}
	if permcache.CheckAccessFromStrings(allow, deny, "tenant.abc.vc.create") {
		t.Error("should deny with no matching allow permission")
	}
}

func TestCacheCheckAccess_DenyOverridesAllow(t *testing.T) {
	allow := []string{"tenant.abc.*"}
	deny := []string{"tenant.abc.vc.delete"}

	if !permcache.CheckAccessFromStrings(allow, deny, "tenant.abc.vc.create") {
		t.Error("should allow non-denied permission")
	}
	if permcache.CheckAccessFromStrings(allow, deny, "tenant.abc.vc.delete") {
		t.Error("explicit deny should override allow")
	}
}

func TestCacheHasRequiredPermissions_ORLogic(t *testing.T) {
	allow := []string{"superadmin.kv.read"}
	deny := []string{}
	required := []string{"superadmin.kv.read", "superadmin.kv.write"}

	// OR logic: any one is sufficient
	// We need to test this by calling CheckAccessFromStrings for each required permission
	anyMatch := false
	for _, req := range required {
		if permcache.CheckAccessFromStrings(allow, deny, req) {
			anyMatch = true
			break
		}
	}
	if !anyMatch {
		t.Error("OR logic should pass if any required permission matches")
	}
}

func TestCacheHasRequiredPermissions_ANDLogic(t *testing.T) {
	allow := []string{"superadmin.kv.read"}
	deny := []string{}
	required := []string{"superadmin.kv.read", "superadmin.kv.write"}

	// AND logic: all required
	allMatch := true
	for _, req := range required {
		if !permcache.CheckAccessFromStrings(allow, deny, req) {
			allMatch = false
			break
		}
	}
	if allMatch {
		t.Error("AND logic should fail if not all required permissions match")
	}

	// All match via wildcard
	allow2 := []string{"superadmin.*"}
	allMatch2 := true
	for _, req := range required {
		if !permcache.CheckAccessFromStrings(allow2, deny, req) {
			allMatch2 = false
			break
		}
	}
	if !allMatch2 {
		t.Error("AND logic should pass if all required permissions match via wildcard")
	}
}

func TestResolveRequiredPermission(t *testing.T) {
	params := map[string]string{
		"tenant_uuid": "abc-123",
		"vc_id":       "vc-456",
	}

	result := ResolveRequiredPermission("tenant.{tenant_uuid}.vc.{vc_id}.network_policy.write", params)
	expected := "tenant.abc-123.vc.vc-456.network_policy.write"
	if result != expected {
		t.Errorf("expected %s, got %s", expected, result)
	}
}

func TestResolveRequiredPermission_NoPlaceholders(t *testing.T) {
	params := map[string]string{"tenant_uuid": "abc"}
	result := ResolveRequiredPermission("superadmin.kv.read", params)
	if result != "superadmin.kv.read" {
		t.Errorf("permission without placeholders should be unchanged, got %s", result)
	}
}

func TestGeneratePermissionsForRoleAssignment_SystemRoot(t *testing.T) {
	perms := GeneratePermissionsForRoleAssignment("root", ScopeSystem, "")
	if len(perms) != 1 || perms[0] != "*" {
		t.Errorf("root should get [*], got %v", perms)
	}
}

func TestGeneratePermissionsForRoleAssignment_TenantAdmin(t *testing.T) {
	perms := GeneratePermissionsForRoleAssignment("tenant_admin", ScopeTenant, "tenant-uuid-123")
	want := []string{"tenant.tenant-uuid-123.*"}
	if len(perms) != len(want) {
		t.Fatalf("tenant_admin should get %d perms, got %v", len(want), perms)
	}
	for _, w := range want {
		found := false
		for _, p := range perms {
			if p == w {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("tenant_admin should include %q, got %v", w, perms)
		}
	}
}

func TestGeneratePermissionsForRoleAssignment_UnknownRole(t *testing.T) {
	perms := GeneratePermissionsForRoleAssignment("nonexistent", ScopeSystem, "")
	if perms != nil {
		t.Errorf("unknown role should return nil, got %v", perms)
	}
}

func TestIsBuiltInRole(t *testing.T) {
	if !IsBuiltInRole("root") {
		t.Error("root should be a built-in role")
	}
	if !IsBuiltInRole("tenant_admin") {
		t.Error("tenant_admin should be a built-in role")
	}
	if IsBuiltInRole("nonexistent") {
		t.Error("nonexistent should not be a built-in role")
	}
}

func TestFormatScope(t *testing.T) {
	if FormatScope(ScopeSystem, "") != "system" {
		t.Error("system scope should format as 'system'")
	}
	if FormatScope(ScopeTenant, "abc") != "tenant:abc" {
		t.Error("tenant scope should format as 'tenant:abc'")
	}
}

func TestCacheCheckAccessWithMatch(t *testing.T) {
	allow := []string{"tenant.abc.*"}
	deny := []string{"tenant.abc.vc.delete"}

	// Test successful access
	allowed, matchedAllow, matchedDeny := permcache.CheckAccessFromStringsWithMatch(allow, deny, "tenant.abc.vc.create")
	if !allowed {
		t.Error("should allow non-denied permission")
	}
	if matchedAllow != "tenant.abc.*" {
		t.Errorf("expected matchedAllow to be tenant.abc.*, got %s", matchedAllow)
	}
	if matchedDeny != "" {
		t.Errorf("expected no matchedDeny, got %s", matchedDeny)
	}

	// Test denied access
	allowed, matchedAllow, matchedDeny = permcache.CheckAccessFromStringsWithMatch(allow, deny, "tenant.abc.vc.delete")
	if allowed {
		t.Error("explicit deny should override allow")
	}
	if matchedAllow != "tenant.abc.*" {
		t.Errorf("expected matchedAllow to be tenant.abc.*, got %s", matchedAllow)
	}
	if matchedDeny != "tenant.abc.vc.delete" {
		t.Errorf("expected matchedDeny to be tenant.abc.vc.delete, got %s", matchedDeny)
	}
}

func TestExpandTenantUUIDPlaceholders_NoPlaceholder(t *testing.T) {
	out := ExpandTenantUUIDPlaceholders("tenant.list", []string{"a", "b"})
	if len(out) != 1 || out[0] != "tenant.list" {
		t.Fatalf("got %+v", out)
	}
}

func TestExpandTenantUUIDPlaceholders_Placeholder(t *testing.T) {
	out := ExpandTenantUUIDPlaceholders("tenant.{tenant_uuid}.list", []string{"u1", "*", "", "u2"})
	want := []string{"tenant.u1.list", "tenant.u2.list"}
	if len(out) != len(want) {
		t.Fatalf("got %+v want %+v", out, want)
	}
	for i := range want {
		if out[i] != want[i] {
			t.Fatalf("got %+v want %+v", out, want)
		}
	}
}

func TestExpandTenantUUIDPlaceholders_EmptyMembership(t *testing.T) {
	out := ExpandTenantUUIDPlaceholders("tenant.{tenant_uuid}.list", nil)
	if len(out) != 0 {
		t.Fatalf("got %+v", out)
	}
}
