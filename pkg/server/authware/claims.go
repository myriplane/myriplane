// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package authware

import (
	"time"

	jwt "github.com/golang-jwt/jwt/v5"
	"github.com/myriplane/config"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	"github.com/myriplane/pkg/server/authware/permissions"
	permcache "github.com/myriplane/pkg/server/authware/permissions/cache"
)

const (
	// basic role stuff for now
	ROLE_ROOT         = "root"  // root has the ability to create new admins
	ROLE_ADMIN        = "admin" // admin can do full admin on myriplane, but cant create new admins
	ROLE_USER         = "user"
	ROLE_TENANT_ADMIN = "tenant_admin" // tenant-scoped full control (e.g. Keycloak deploy-admin-user)
)

// these are the claims that are stored in the JWT token
// this custom claims here are the myriplane specific claims
type Claims struct {
	jwt.RegisteredClaims          // standard claims (RFC 7519)
	Username             string   `json:"username"`
	Roles                []string `json:"roles"`
	// TenantRoles is a map of tenant name to role.
	// this enable fast lookup of role
	TenantRoles map[string]map[string]struct{} `json:"tenant_roles"`
	// DEPRECATED: use PermissionsChecksum + permission cache instead
	Permissions         []string `json:"permissions"`
	Tenants             []string `json:"tenants"`                        // tenant UUIDs (["*"] for superadmins)
	PermissionsChecksum uint64   `json:"permissions_checksum,omitempty"` // lookup key for permission cache
	SessionID           string   `json:"session_id"`
	IPAddress           string   `json:"ip_address"`
	TokenVersion        int64    `json:"token_version"`
	// a token provided by an identity provider if applicable
	IDProviderToken string `json:"id_provider_token"`
	// if using an identity provider, this is the name of the provider
	// (this name will match an entry in the myriplane config under auth_providers)
	IDProviderName string `json:"id_provider_name"`
}

// storePermissionsChecksumInCache persists allow/deny permission lists for the given user id in the
// permission cache and sets claims.PermissionsChecksum on success. logContext only labels the error
// message (e.g. "root", "user", "legacy user"); denyPerms may be nil for legacy-only allow lists.
func storePermissionsChecksumInCache(claims *Claims, userUUID string, allowPerms, denyPerms []string, logContext string) {
	if !permcache.IsInitialized() {
		return
	}
	checksum, err := permcache.GetStore().Store(userUUID, allowPerms, denyPerms)
	if err != nil {
		log.Errorf("Failed to store %s permissions in cache: %v", logContext, err)
		return
	}
	claims.PermissionsChecksum = checksum
}

// MapForOpa creates a map used by OPA - include anything needed in the policy
// DEPRECATED: use MapForOpaWithPermissions() instead
func (claims *Claims) MapForOpa() (m map[string]interface{}) {
	log.Errorf("DEPRECATED: MapForOpa() called - use MapForOpaWithPermissions()")
	m = map[string]interface{}{
		"roles":   claims.Roles,
		"user":    claims.Subject,
		"tenants": claims.Tenants,
		"exp":     claims.ExpiresAt,
		"iat":     claims.IssuedAt,
		"nbf":     claims.NotBefore,
		"aud":     claims.Audience,
		"iss":     claims.Issuer,
	}
	return
}

// MapForOpaWithPermissions builds the full OPA input with permission checking results
func (claims *Claims) MapForOpaWithPermissions(allowPerms, denyPerms, requiredPerms []string,
	requireAll, permCheckPassed bool, requestParams map[string]string) map[string]interface{} {

	// Build tenant_roles for OPA
	tenantRoles := make(map[string]interface{})
	for tenantName, roleNameSet := range claims.TenantRoles {
		roleList := make([]string, 0, len(roleNameSet))
		for roleName := range roleNameSet {
			roleList = append(roleList, roleName)
		}
		tenantRoles[tenantName] = roleList
	}

	m := map[string]interface{}{
		"roles":                   claims.Roles,
		"user":                    claims.Subject,
		"tenants":                 claims.Tenants,
		"tenant_roles":            tenantRoles,
		"allow_permissions":       allowPerms,
		"deny_permissions":        denyPerms,
		"required_permissions":    requiredPerms,
		"require_all":             requireAll,
		"permission_check_passed": permCheckPassed,
		"request_params":          requestParams,
	}
	return m
}

func GenClaimsForRoot(tokenID string, goodTokenVersion int64, sessionTokenLifetime time.Duration, sess *apiobjects.SessionAdapter, ip string) (claims *Claims) {
	claims = &Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    config.GetConfig().Hostname,
			Subject:   "admin",
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(sessionTokenLifetime)),
			NotBefore: jwt.NewNumericDate(time.Now()),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			ID:        tokenID,
		},
		Roles:        []string{ROLE_ADMIN, ROLE_ROOT},
		Tenants:      []string{"*"},
		SessionID:    sess.GetSessionId(),
		IPAddress:    ip,
		TokenVersion: goodTokenVersion,
	}

	storePermissionsChecksumInCache(claims, "admin", []string{"*"}, nil, "root")

	return
}

// ClaimsForAuthProviderUser builds claims and permission-cache state for a user authenticated
// through an external IdP (e.g. Keycloak). The returned claims include Subject (user UUID),
// PermissionsChecksum, and Tenants so checkPolicyWithPermissions can authorize API requests.
// sessionTokenLifetime should match JWTFactory.TokenDuration() so synthesized exp matches internal tokens.
// Call after the user record exists in storage (e.g. after CreateOrOverwriteUserByIdentity).
func ClaimsForAuthProviderUser(user *apiobjects.User, sessionTokenLifetime time.Duration) *Claims {
	if user == nil || user.Uuid == "" {
		return nil
	}

	if sessionTokenLifetime <= 0 {
		sessionTokenLifetime = 24 * time.Hour
	}
	goodTokenVersion := user.GoodTokenVersion
	sess := apiobjects.NewSessionForUser(user)

	claims := &Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    config.GetConfig().Hostname,
			Subject:   user.Uuid,
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(sessionTokenLifetime)),
			NotBefore: jwt.NewNumericDate(time.Now()),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
		Roles:          []string{ROLE_USER},
		Username:       user.Identity,
		TenantRoles:    make(map[string]map[string]struct{}),
		Tenants:        make([]string, 0),
		SessionID:      sess.GetSessionId(),
		TokenVersion:   goodTokenVersion,
		IDProviderName: user.AuthProvider,
	}

	if user.AuthProviderToken != nil {
		storedIDPAccessToken := *user.AuthProviderToken
		claims.IDProviderToken = storedIDPAccessToken
	}

	for systemRoleName, minTokenVersionForRole := range user.Roles {
		if goodTokenVersion >= minTokenVersionForRole {
			claims.Roles = append(claims.Roles, systemRoleName)
		} else {
			log.Warnf("ClaimsForAuthProviderUser: user %s has role %s with token version %d, but current token version is %d", user.Uuid, systemRoleName, minTokenVersionForRole, goodTokenVersion)
		}
	}

	for tenantName, tenantRoleMap := range user.TenantRoles {
		if claims.TenantRoles[tenantName] == nil {
			claims.TenantRoles[tenantName] = make(map[string]struct{})
		}
		for tenantRoleName, minTokenVersionForTenantRole := range tenantRoleMap.Values {
			if goodTokenVersion >= minTokenVersionForTenantRole {
				claims.TenantRoles[tenantName][tenantRoleName] = struct{}{}
			}
		}
	}

	if len(user.RoleAssignments) > 0 {
		allowPerms, denyPerms := permissions.ResolveEffectivePermissions(
			user.RoleAssignments,
			user.PermissionGrants,
			user.DenyPermissionGrants,
		)
		allowPerms = append(allowPerms, "self.*")

		tenantSet := make(map[string]struct{})
		for _, ra := range user.RoleAssignments {
			if ra.ScopeType == permissions.ScopeSystem {
				tenantSet["*"] = struct{}{}
			} else if ra.TenantUuid != "" {
				tenantSet[ra.TenantUuid] = struct{}{}
			}
		}
		for t := range tenantSet {
			claims.Tenants = append(claims.Tenants, t)
		}

		storePermissionsChecksumInCache(claims, user.Uuid, allowPerms, denyPerms, "user")
	} else if len(user.Roles) > 0 || len(user.TenantRoles) > 0 {
		allowPerms := []string{"self.*"}
		tenantSet := make(map[string]struct{})

		for systemRoleNameForPermissions := range user.Roles {
			perms := permissions.GeneratePermissionsForRoleAssignment(systemRoleNameForPermissions, permissions.ScopeSystem, "")
			allowPerms = append(allowPerms, perms...)
		}

		for tenantName, tenantRoleMapByName := range user.TenantRoles {
			tenantObj, err := apiobjects.LookupTenantByName(tenantName)
			if err != nil || tenantObj == nil {
				log.Warnf("ClaimsForAuthProviderUser: could not resolve tenant name %q to UUID: %v", tenantName, err)
				continue
			}
			tenantUUID := tenantObj.Uuid
			tenantSet[tenantUUID] = struct{}{}
			for tenantRoleNameForPermissions := range tenantRoleMapByName.Values {
				perms := permissions.GeneratePermissionsForRoleAssignment(tenantRoleNameForPermissions, permissions.ScopeTenant, tenantUUID)
				allowPerms = append(allowPerms, perms...)
			}
		}

		for t := range tenantSet {
			claims.Tenants = append(claims.Tenants, t)
		}

		storePermissionsChecksumInCache(claims, user.Uuid, allowPerms, nil, "legacy user")
	}

	return claims
}

func GenClaimsForUser(user *apiobjects.User, tokenID string, goodTokenVersion int64, sessionTokenLifetime time.Duration, sess *apiobjects.SessionAdapter, ip string) (claims *Claims) {
	claims = &Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    config.GetConfig().Hostname,
			Subject:   user.Uuid,
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(sessionTokenLifetime)),
			NotBefore: jwt.NewNumericDate(time.Now()),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			ID:        tokenID,
		},
		Roles:          []string{ROLE_USER},
		Username:       user.Identity,
		TenantRoles:    make(map[string]map[string]struct{}),
		Tenants:        make([]string, 0),
		SessionID:      sess.GetSessionId(),
		IPAddress:      ip,
		TokenVersion:   goodTokenVersion,
		IDProviderName: user.AuthProvider,
	}

	if user.AuthProviderToken != nil {
		storedIDPAccessToken := *user.AuthProviderToken
		claims.IDProviderToken = storedIDPAccessToken
	}

	// DEPRECATED: legacy role building from User.Roles map - migrate to RoleAssignment
	log.Errorf("DEPRECATED: legacy role building from User.Roles map - migrate to RoleAssignment")
	for systemRoleName, minTokenVersionForRole := range user.Roles {
		if goodTokenVersion >= minTokenVersionForRole {
			claims.Roles = append(claims.Roles, systemRoleName)
		} else {
			log.Warnf("GenClaimsForUser: user %s has role %s with token version %d, but current token version is %d", user.Uuid, systemRoleName, minTokenVersionForRole, goodTokenVersion)
		}
	}

	for tenantName, tenantRoleMap := range user.TenantRoles {
		if claims.TenantRoles[tenantName] == nil {
			claims.TenantRoles[tenantName] = make(map[string]struct{})
		}
		for tenantRoleName, minTokenVersionForTenantRole := range tenantRoleMap.Values {
			if goodTokenVersion >= minTokenVersionForTenantRole {
				claims.TenantRoles[tenantName][tenantRoleName] = struct{}{}
			}
		}
	}

	// New RBAC path: resolve permissions from RoleAssignments
	if len(user.RoleAssignments) > 0 {
		allowPerms, denyPerms := permissions.ResolveEffectivePermissions(
			user.RoleAssignments,
			user.PermissionGrants,
			user.DenyPermissionGrants,
		)
		// All authenticated users get "self.*" permission for self-service endpoints
		allowPerms = append(allowPerms, "self.*")

		// Build tenants list from role assignments
		tenantSet := make(map[string]struct{})
		for _, ra := range user.RoleAssignments {
			if ra.ScopeType == permissions.ScopeSystem {
				// System-scoped roles get wildcard tenant access
				tenantSet["*"] = struct{}{}
			} else if ra.TenantUuid != "" {
				tenantSet[ra.TenantUuid] = struct{}{}
			}
		}
		for t := range tenantSet {
			claims.Tenants = append(claims.Tenants, t)
		}

		storePermissionsChecksumInCache(claims, user.Uuid, allowPerms, denyPerms, "user")
	} else if len(user.Roles) > 0 || len(user.TenantRoles) > 0 {
		// Legacy path: compute permissions from User.Roles and User.TenantRoles maps
		// All authenticated users get "self.*" permission for self-service endpoints
		allowPerms := []string{"self.*"}
		tenantSet := make(map[string]struct{})

		for systemRoleNameForPermissions := range user.Roles {
			// Generate permissions for this legacy role (assumed system scope)
			perms := permissions.GeneratePermissionsForRoleAssignment(systemRoleNameForPermissions, permissions.ScopeSystem, "")
			allowPerms = append(allowPerms, perms...)
		}

		// Process tenant-scoped roles from legacy TenantRoles map
		for tenantName, tenantRoleMapByName := range user.TenantRoles {
			// Resolve tenant name to UUID
			tenantObj, err := apiobjects.LookupTenantByName(tenantName)
			if err != nil || tenantObj == nil {
				log.Warnf("GenClaimsForUser: could not resolve tenant name %q to UUID: %v", tenantName, err)
				continue
			}
			tenantUUID := tenantObj.Uuid
			tenantSet[tenantUUID] = struct{}{}
			for tenantRoleNameForPermissions := range tenantRoleMapByName.Values {
				perms := permissions.GeneratePermissionsForRoleAssignment(tenantRoleNameForPermissions, permissions.ScopeTenant, tenantUUID)
				allowPerms = append(allowPerms, perms...)
			}
		}

		for t := range tenantSet {
			claims.Tenants = append(claims.Tenants, t)
		}

		storePermissionsChecksumInCache(claims, user.Uuid, allowPerms, nil, "legacy user")
	}

	return
}
