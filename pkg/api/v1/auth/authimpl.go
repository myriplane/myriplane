// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package auth

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/myriplane/cmd/myriplane/tokens"
	loglib "github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	authspec "github.com/myriplane/pkg/apispec/v1/auth"
	"github.com/myriplane/pkg/server/authware"
	"github.com/myriplane/pkg/server/authware/permissions"
	authprovider "github.com/myriplane/pkg/server/authware/provider"
	"github.com/myriplane/pkg/store/common"
	"github.com/myriplane/pkg/utils"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
)

var log *loglib.TaggedLogger

func init() {
	log = loglib.GetTaggedLogger("AUTAPI", "Auth API subsystem")
}

const (
	INVALID_CREDENTIALS  = "invalid credentials"
	ROOT_TOKEN_GEN_ERROR = "error generating token for root"
)

// a singleton used to setup the auth service
type AuthServiceSetup struct {
	rootUserHashKey string
	rootUserKey     string
	storage         common.Storage
	jwtFac          *tokens.JWTFactory
	debugLevel      int
	// authspec.UnimplementedAuthServiceServer
}

var setup *AuthServiceSetup

func InitAuthServiceSetup(rootUserHashKey string, rootUserKey string, storage common.Storage, jwtfactory *tokens.JWTFactory, debuglevel int) {
	if setup != nil {
		panic("AuthServiceSetup already initialized")
	}
	setup = &AuthServiceSetup{
		rootUserHashKey: rootUserHashKey,
		rootUserKey:     rootUserKey,
		storage:         storage,
		jwtFac:          jwtfactory,
		debugLevel:      debuglevel,
	}
}

func Setup() *AuthServiceSetup {
	if setup == nil {
		panic("AuthServiceSetup not initialized")
	}
	return setup
}

type AuthServiceImpl struct {
	authspec.UnimplementedAuthServiceServer
}

var (
	invalidCredentials string
	rootTokenGenError  string
)

func init() {

	invalidCredentials = INVALID_CREDENTIALS
	rootTokenGenError = ROOT_TOKEN_GEN_ERROR
}

func (impl AuthServiceImpl) LoginAdmin(ctx context.Context, req *authspec.LoginAdminRequest) (resp *authspec.LoginAdminResponse, err error) {
	if setup.storage == nil {
		return nil, common.ErrStorageNil
	}
	resp = &authspec.LoginAdminResponse{}

	ipaddr := "unknown"
	peerinfo, ok := peer.FromContext(ctx)
	if !ok {
		log.Warnf("Error getting peer info")
		//		return nil, fmt.Errorf("error getting peer info")
	} else {
		ipaddr = peerinfo.Addr.String()
	}

	storedhash, err := setup.storage.Get(setup.rootUserHashKey)
	if err != nil {
		log.Errorf("Error accessing storage to check root key: %v", err)
		return nil, fmt.Errorf("error accessing storage to check root key: %v", err)
	}

	log.Debugf("stored hash is: %s", string(storedhash))

	good, err := utils.Argon2CompareHashAndSecret(req.Hash, string(storedhash))
	if err != nil {
		log.Errorf("Error comparing hash and secret: %v", err)
		return nil, fmt.Errorf("error comparing hash and secret: %v", err)
	}
	if !good {
		resp.Admintoken = ""
		resp.Error = &invalidCredentials
	} else {
		token, tokenid, err := setup.jwtFac.GenerateNewTokenForRoot(setup.rootUserKey, ipaddr)
		if err != nil {
			log.Errorf("Error generating token for root: %v", err)
			resp.Error = &rootTokenGenError
			return resp, nil
		}
		resp.Admintoken = token
		log.Debugf("Generated token for root: token id %s", tokenid)
	}
	return resp, nil
}

func (impl AuthServiceImpl) LoginOIDC(context.Context, *authspec.LoginOIDCRequest) (*authspec.LoginOIDCResponse, error) {
	ret := &authspec.LoginOIDCResponse{
		Url:          "https://myriplane.com/login",
		Instructions: "Please login to myriplane",
	}
	return ret, nil
}

var _ authspec.AuthServiceServer = AuthServiceImpl{}

// func NewAuthServiceImpl(storage common.Storage, rootUserHashKey string, jwtfactory *tokens.JWTFactory) *AuthServiceImpl {
// 	return &AuthServiceImpl{
// 		Storage:         storage,
// 		JwtFac:          jwtfactory,
// 		RootUserHashKey: rootUserHashKey,
// 	}
// }

func (impl AuthServiceImpl) UpdateRootHashIfChange(hash string) (err error) {
	val, err := setup.storage.Get(setup.rootUserHashKey)
	if err != nil {
		// if the key doesn't exist, we'll just set it
		// check if key is just not there
		log.Errorf("Error accessing storage to check / update root key: %v", err)
		err = fmt.Errorf("error accessing storage to check / update root key: %v", err)
		return
	}
	if val != nil {
		if string(val) == hash {
			return
		}
	}
	err = setup.storage.Put(setup.rootUserHashKey, []byte(hash))
	if err != nil {
		log.Errorf("Error updating root key: %v", err)
		err = fmt.Errorf("error updating root key: %v", err)
	} else {
		log.Infof("Updated root user hash.")
	}
	return
}

// LoginWithSecret(context.Context, *LoginWithSecretRequest) (*LoginWithSecretResponse, error) {
func (impl AuthServiceImpl) LoginWithSecret(ctx context.Context, req *authspec.LoginWithSecretRequest) (resp *authspec.LoginWithSecretResponse, err error) {

	resp = &authspec.LoginWithSecretResponse{}

	if setup.storage == nil {
		return nil, common.ErrStorageNil
	}

	ipaddr := "unknown"
	peerinfo, ok := peer.FromContext(ctx)
	if !ok {
		log.Warnf("Error getting peer info")
		//		return nil, fmt.Errorf("error getting peer info")
	} else {
		ipaddr = peerinfo.Addr.String()
	}

	if req.Identity == "" {
		return nil, fmt.Errorf("identity is required")
	}

	if req.Secret == "" {
		return nil, fmt.Errorf("secret is required")
	}
	var providerstr string
	var providerstrtype string
	var provider authprovider.AuthProvider
	if req.Provider == "" {
		provider, err = authprovider.GetProviderManager().GetDefaultProvider()
		if err != nil {
			return nil, fmt.Errorf("error getting default provider: %v", err)
		}
		if provider == nil {
			log.Infof("No default provider found, using myriplane")
			provider, err = authprovider.GetProviderManager().GetProvider("myriplane")
			if err != nil {
				return nil, fmt.Errorf("error getting internal (myriplane) provider: %v", err)
			}
		}
		providerstr = provider.Name()
		providerstrtype = provider.Type()
	} else {
		// lookup the provider
		provider, err = authprovider.GetProviderManager().GetProvider(req.Provider)
		if err != nil {
			return nil, fmt.Errorf("error getting provider: %v", err)
		}
		providerstr = provider.Name()
		providerstrtype = provider.Type()
	}
	resp, err = provider.LoginWithSecret(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("error logging in with secret: %v", err)
	}
	resp.Provider = providerstr
	resp.Providertype = providerstrtype

	// // lookup the user by identity and see if we have this identity already
	// user, err := apiobjects.FindUserByIdentity(req.Identity)
	// if err != nil {
	// 	return nil, fmt.Errorf("error getting user: %v", err)
	// }

	// if user == nil {
	// 	return nil, fmt.Errorf("user not found")
	// }

	//var userout *apiobjects.User

	err = apiobjects.CreateOrOverwriteUserByIdentity(req.Identity, req.Provider, func(user *apiobjects.User, isnew bool) (err error, dodel bool) {
		if isnew {
			user.Identity = req.Identity
		}
		user.AuthProvider = req.Provider
		user.AuthProviderToken = new(string)
		*user.AuthProviderToken = resp.Token
		user.FromIp = ipaddr
		user.LastLogin = time.Now().Unix()
		//	userout = user
		return
	})
	if err != nil {
		return nil, apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "error creating/updating user", err)
	}

	// token, _, err := setup.jwtFac.CreateToken(userout)
	// if err != nil {
	// 	return nil, fmt.Errorf("error creating token: %v", err)
	// }
	//	resp.Token = token

	return resp, nil
}

// func (impl AuthServiceImpl) CreateUser(ctx context.Context, req *authspec.CreateUserRequest) (resp *authspec.CreateUserResponse, err error) {
// 	resp = &authspec.CreateUserResponse{}

// 	var newuser *apiobjects.User

// 	err = apiobjects.CreateOrOverwriteUserByIdentity(req.User.Identity, req.User.AuthProvider, func(user *apiobjects.User, isnew bool) (err error, dodel bool) {
// 		if !isnew {
// 			return fmt.Errorf("user already exists"), false
// 		}
// 		user.Identity = req.User.Identity
// 		// user.AuthProvider = "" // AuthProvider is "myriplane" - we don't allow creating users for other providers
// 		user.DisplayName = req.User.DisplayName
// 		user.Email = req.User.Email
// 		user.Hash = req.User.Hash
// 		user.Roles = req.User.Roles
// 		user.TenantRoles = req.User.TenantRoles
// 		newuser = user
// 		return
// 	})

// 	if err != nil {
// 		if err.Error() == "user already exists" {
// 			// Return gRPC AlreadyExists status which maps to HTTP 409
// 			return nil, status.Errorf(codes.AlreadyExists, err.Error())
// 		}
// 		return nil, err
// 	}

// 	resp.Status = "success"
// 	resp.User = newuser

// 	return resp, nil
// }

func (impl AuthServiceImpl) ListUsers(ctx context.Context, req *authspec.ListUsersRequest) (resp *authspec.ListUsersResponse, err error) {
	resp = &authspec.ListUsersResponse{}

	users, err := apiobjects.ListUsers(req.Filter)
	if err != nil {
		return nil, fmt.Errorf("error listing users: %v", err)
	}

	resp.Users = users

	return resp, nil
}

func (impl AuthServiceImpl) CreateUser(ctx context.Context, req *authspec.CreateUserRequest) (resp *authspec.CreateUserResponse, err error) {
	resp = &authspec.CreateUserResponse{}
	var newuser *apiobjects.User
	exists, err := apiobjects.CreateOrFailIfExistsByIdentity(req.User.Identity, req.User.AuthProvider, func(user *apiobjects.User, isnew bool) (err error, dodel bool) {
		user.Identity = req.User.Identity
		user.AuthProvider = req.User.AuthProvider
		if req.User.AuthProviderToken != nil {
			user.AuthProviderToken = new(string)
			*user.AuthProviderToken = *req.User.AuthProviderToken
		}
		// Set email and display name fields
		user.Email = req.User.Email
		user.DisplayName = req.User.DisplayName
		user.Hash = req.User.Hash

		user.Roles = make(map[string]int64)
		user.TenantRoles = make(map[string]*apiobjects.RoleMap)
		for r, role := range req.User.Roles {
			user.Roles[r] = role
		}
		for t, tenantrole := range req.User.TenantRoles {
			user.TenantRoles[t] = &apiobjects.RoleMap{
				Values: make(map[string]int64),
			}
			for r, role := range tenantrole.Values {
				user.TenantRoles[t].Values[r] = role
			}
		}
		newuser = user
		return
	})

	if err != nil {
		return nil, fmt.Errorf("error creating user: %v", err)
	}
	if exists {
		resp.Status = "user already exists"
		return resp, nil
	}
	resp.User = newuser
	resp.Status = "success"

	return resp, nil
}

// func (impl AuthServiceImpl) PatchUser(ctx context.Context, req *authspec.PatchUserRequest) (resp *authspec.PatchUserResponse, err error) {
// 	resp = &authspec.PatchUserResponse{}
// 	var respuser *apiobjects.User
// 	err = apiobjects.CreateOrOverwriteUserByIdentity(req.User.Identity, req.User.AuthProvider, func(user *apiobjects.User, isnew bool) (err error, dodel bool) {
// 		user.AuthProvider = req.User.AuthProvider
// 		if req.User.AuthProviderToken != nil {
// 			user.AuthProviderToken = new(string)
// 			*user.AuthProviderToken = *req.User.AuthProviderToken
// 		}
// 		user.Roles = make(map[string]int64)
// 		user.TenantRoles = make(map[string]*apiobjects.RoleMap)
// 		for r, role := range req.User.Roles {
// 			user.Roles[r] = role
// 		}
// 		for t, tenantrole := range req.User.TenantRoles {
// 			user.TenantRoles[t] = &apiobjects.RoleMap{
// 				Values: make(map[string]int64),
// 			}
// 			for r, role := range tenantrole.Values {
// 				user.TenantRoles[t].Values[r] = role
// 			}
// 		}
// 		// remove roles and tenant_roles as needed
// 		if req.RemoveRoles != nil {
// 			for r, _ := range req.RemoveRoles {
// 				delete(user.Roles, r)
// 			}
// 		}
// 		if req.RemoveTenantRoles != nil {
// 			for t, tenantrole := range req.RemoveTenantRoles {
// 				if user.TenantRoles[t] != nil {
// 					for r, _ := range tenantrole.Values {
// 						delete(user.TenantRoles[t].Values, r)
// 					}
// 				}
// 			}
// 		}
// 		respuser = user
// 		return
// 	})

// 	if err != nil {
// 		return nil, fmt.Errorf("error patching user: %v", err)
// 	}
// 	if err != nil {
// 		return nil, fmt.Errorf("error patching user: %v", err)
// 	}
// 	resp.User = respuser
// 	return resp, nil
// }

func (impl AuthServiceImpl) DeleteUser(ctx context.Context, req *authspec.DeleteUserRequest) (resp *authspec.DeleteUserResponse, err error) {
	resp = &authspec.DeleteUserResponse{}

	identity := req.Identity
	provider := req.Authprovider
	if provider == "" {
		provider = "myriplane"
	}

	// If email is provided but no identity, delete by email directly (transactionally safe)
	if req.Email != nil && *req.Email != "" && identity == "" {
		err = apiobjects.DeleteUserByEmail(*req.Email)
		if err != nil {
			if strings.Contains(err.Error(), "not found") {
				return nil, status.Errorf(codes.NotFound, "user with email '%s' not found", *req.Email)
			}
			return nil, err
		}
		resp.Status = "success"
		return resp, nil
	}

	// Validate that we have an identity to delete
	if identity == "" {
		return nil, status.Errorf(codes.InvalidArgument, "either identity or email must be provided")
	}

	err = apiobjects.DeleteUserByIdentity(identity, provider)
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			return nil, status.Errorf(codes.NotFound, "user not found: %v", err)
		}
		return nil, err
	}

	resp.Status = "success"
	return resp, nil
}

func (impl AuthServiceImpl) PatchUser(ctx context.Context, req *authspec.PatchUserRequest) (resp *authspec.PatchUserResponse, err error) {
	resp = &authspec.PatchUserResponse{}

	var respuser *apiobjects.User
	var wasnew bool

	err = apiobjects.CreateOrOverwriteUserByIdentity(req.User.Identity, req.User.AuthProvider, func(user *apiobjects.User, isnew bool) (err error, dodel bool) {
		if isnew {
			if !req.CreateIfNotExists {
				return fmt.Errorf("not found"), false
			}
			wasnew = true
		}
		// user.AuthProvider = "" // AuthProvider is "myriplane" - we don't allow creating users for other providers
		if req.User.DisplayName != "" {
			user.DisplayName = req.User.DisplayName
		}
		if req.User.Email != "" {
			user.Email = req.User.Email
		}
		if req.User.Hash != nil { // && *req.User.Hash != "" {
			user.Hash = req.User.Hash
		}

		if req.User.Roles != nil || len(req.User.Roles) > 0 {
			if user.Roles == nil {
				user.Roles = make(map[string]int64)
			}
			for r, role := range req.User.Roles {
				user.Roles[r] = role
			}
		}
		if req.User.TenantRoles != nil || len(req.User.TenantRoles) > 0 {
			if user.TenantRoles == nil {
				user.TenantRoles = make(map[string]*apiobjects.RoleMap)
			}
			for t, tenantrole := range req.User.TenantRoles {
				user.TenantRoles[t] = &apiobjects.RoleMap{
					Values: make(map[string]int64),
				}
				for r, role := range tenantrole.Values {
					user.TenantRoles[t].Values[r] = role
				}
			}
		}
		// remove roles and tenant_roles as needed
		if req.RemoveRoles != nil && user.Roles != nil {
			for r := range req.RemoveRoles {
				delete(user.Roles, r)
			}
		}
		if req.RemoveTenantRoles != nil && user.TenantRoles != nil {
			for t, tenantrole := range req.RemoveTenantRoles {
				if user.TenantRoles[t] != nil {
					for r := range tenantrole.Values {
						delete(user.TenantRoles[t].Values, r)
					}
				}
			}
		}

		respuser = user
		return
	})

	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			return nil, status.Errorf(codes.NotFound, "user not found: %v", err)
		}
		return nil, err
	}

	resp.User = respuser
	if wasnew {
		resp.Status = "created"
	} else {
		resp.Status = "updated"
	}

	return resp, nil
}

// GetMyPermissions returns the effective permissions for the current authenticated user.
func (impl AuthServiceImpl) GetMyPermissions(ctx context.Context, req *authspec.GetMyPermissionsRequest) (resp *authspec.GetMyPermissionsResponse, err error) {
	resp = &authspec.GetMyPermissionsResponse{
		AllowPermissions:  []string{},
		DenyPermissions:   []string{},
		PermissionSources: []*authspec.PermissionSourceInfo{},
	}

	// Get caller identity from JWT claims
	claims, ok := ctx.Value(authware.ClaimsKey).(*authware.Claims)
	if !ok || claims == nil {
		return nil, status.Errorf(codes.Unauthenticated, "authentication required")
	}

	callerSubject := claims.Subject
	if callerSubject == "" {
		return nil, status.Errorf(codes.Unauthenticated, "invalid token: no user identity")
	}

	// Find the user in the database
	var user *apiobjects.User
	if claims.Username != "" {
		user, err = apiobjects.FindUserByIdentity(claims.Username, claims.IDProviderName)
		if err != nil {
			user = nil // fall through to JWT-based permissions
		}
	}

	// If user not found in database, use roles from JWT claims.
	// This handles built-in users like admin that aren't in the user database.
	if user == nil {
		for _, roleName := range claims.Roles {
			perms := permissions.GeneratePermissionsForRoleAssignment(roleName, permissions.ScopeSystem, "")
			for _, p := range perms {
				resp.AllowPermissions = append(resp.AllowPermissions, p)
				resp.PermissionSources = append(resp.PermissionSources, &authspec.PermissionSourceInfo{
					Permission: p,
					SourceType: "role",
					SourceName: roleName + " (jwt)",
					Scope:      "system",
					IsDeny:     false,
				})
			}
		}

		log.Debugf("GetMyPermissions: user=%s (from JWT), allowCount=%d",
			callerSubject, len(resp.AllowPermissions))
		return resp, nil
	}

	// Add permissions from role assignments
	for _, ra := range user.RoleAssignments {
		perms := permissions.GeneratePermissionsForRoleAssignment(
			ra.RoleName, ra.ScopeType, ra.TenantUuid)
		for _, p := range perms {
			resp.AllowPermissions = append(resp.AllowPermissions, p)
			resp.PermissionSources = append(resp.PermissionSources, &authspec.PermissionSourceInfo{
				Permission: p,
				SourceType: "role",
				SourceName: ra.RoleName,
				Scope:      permissions.FormatScope(ra.ScopeType, ra.TenantUuid),
				IsDeny:     false,
			})
		}
	}

	// Add permissions from legacy Roles map (for backwards compatibility)
	for roleName := range user.Roles {
		perms := permissions.GeneratePermissionsForRoleAssignment(roleName, permissions.ScopeSystem, "")
		for _, p := range perms {
			resp.AllowPermissions = append(resp.AllowPermissions, p)
			resp.PermissionSources = append(resp.PermissionSources, &authspec.PermissionSourceInfo{
				Permission: p,
				SourceType: "role",
				SourceName: roleName + " (legacy)",
				Scope:      "system",
				IsDeny:     false,
			})
		}
	}

	// Add direct allow permissions
	for _, pg := range user.PermissionGrants {
		if !pg.IsDeny {
			resp.AllowPermissions = append(resp.AllowPermissions, pg.Permission)
			resp.PermissionSources = append(resp.PermissionSources, &authspec.PermissionSourceInfo{
				Permission: pg.Permission,
				SourceType: "direct",
				SourceName: "direct_grant",
				Scope:      permissions.FormatScope(pg.ScopeType, pg.TenantUuid),
				IsDeny:     false,
			})
		}
	}

	// Add direct deny permissions
	for _, pg := range user.DenyPermissionGrants {
		if pg.IsDeny {
			resp.DenyPermissions = append(resp.DenyPermissions, pg.Permission)
			resp.PermissionSources = append(resp.PermissionSources, &authspec.PermissionSourceInfo{
				Permission: pg.Permission,
				SourceType: "direct",
				SourceName: "direct_deny",
				Scope:      permissions.FormatScope(pg.ScopeType, pg.TenantUuid),
				IsDeny:     true,
			})
		}
	}

	log.Debugf("GetMyPermissions: user=%s, allowCount=%d, denyCount=%d",
		callerSubject, len(resp.AllowPermissions), len(resp.DenyPermissions))

	return resp, nil
}
