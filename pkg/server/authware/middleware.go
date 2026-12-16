// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package authware

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"

	jwt "github.com/golang-jwt/jwt/v5"
	"github.com/myriplane/pkg/server/authware/permissions"
	permcache "github.com/myriplane/pkg/server/authware/permissions/cache"
	"github.com/myriplane/pkg/store/common"
	"github.com/open-policy-agent/opa/v1/rego"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type ContextKey string

const (
	ClaimsKey               ContextKey = "claims-myri"
	ContextKeyInternalAuth  ContextKey = "internal_auth"
	ContextKeyMyriID        ContextKey = "myri_id"
	ContextKeyAuthMethod    ContextKey = "auth_method"
	ContextKeyAuthenticated ContextKey = "authenticated"
)

type DecodeTokenFunc func(jwt string) (claims *Claims, err error)

type Authware struct {
	store              common.Storage
	policy             string
	validateTokenFuncs []DecodeTokenFunc
	debuglevel         int
	queryAllow         rego.PreparedEvalQuery
	queryAllowPrepared bool
}

func NewAuthware(strg common.Storage, opapolicy string, checkTokenFuncs []DecodeTokenFunc, debuglevel int) (ware *Authware, err error) {
	// make sure we have precomputed the HTTP methods and paths for each defined gRPC method
	precomputeHTTPMethods()
	if opapolicy == "" || len(checkTokenFuncs) == 0 {
		err = errors.New("invalid parameters: policy and at least one token validation function required")
		return
	}
	ware = &Authware{
		store:              strg,
		policy:             opapolicy,
		validateTokenFuncs: checkTokenFuncs,
		debuglevel:         debuglevel,
	}

	// Initialize permission cache if not already initialized
	if !permcache.IsInitialized() {
		if strg == nil {
			log.Errorf("CRITICAL: Cannot initialize permission cache - storage is nil. RBAC will not function correctly.")
		} else {
			informerFactory := strg.GetInformerFactory()
			if initErr := permcache.Init(strg, informerFactory, permcache.WithDebugLevel(debuglevel)); initErr != nil {
				log.Errorf("CRITICAL: Failed to initialize permission cache: %v. RBAC will not function correctly.", initErr)
			}
		}
	}

	return
}

// checkPolicy is the legacy OPA policy check
// DEPRECATED: checkPolicy() called without permission checking - will be removed
func (w *Authware) checkPolicy(ctx context.Context, method, path string, claims *Claims) (bool, error) {
	log.Errorf("DEPRECATED: checkPolicy() called without permission checking - will be removed")
	var err error
	if !w.queryAllowPrepared {
		w.queryAllow, err = rego.New(
			rego.Query("data.myripolicy.allow"),
			rego.Module("utils.rego", RegoUtils),
			rego.Module("policy.rego", w.policy),
		).PrepareForEval(ctx)
		if err != nil {
			return false, err
		}
		w.queryAllowPrepared = true
	}

	input := map[string]interface{}{
		"method": method,
		"path":   path,
		"jwt":    claims.MapForOpa(),
	}

	rs, err := w.queryAllow.Eval(ctx, rego.EvalInput(input))
	if err != nil {
		return false, err
	}

	if len(rs) > 0 && rs[0].Expressions[0].Value == true {
		return true, nil
	}

	return false, nil
}

// checkPolicyWithPermissions is the primary authorization path using permission-based RBAC.
// If httpParams is non-nil, it is used instead of extracting params from req.
// This allows the HTTP middleware to supply params extracted from the HTTP request body.
func (w *Authware) checkPolicyWithPermissions(ctx context.Context, method, path string,
	claims *Claims, methodInfo *MethodInfo, req interface{}, httpParams map[string]string) (bool, error) {

	var allowPerms, denyPerms []string
	var permCheckPassed bool
	var permSet *permcache.PermissionSet
	var cacheStore permcache.PermissionCacheStore

	// 1. Load permissions from cache using claims.PermissionsChecksum
	if claims.PermissionsChecksum == 0 {
		log.Errorf("DEPRECATED: token without PermissionsChecksum - denying access")
		// Fall back to legacy check for backward compatibility during migration
		return w.checkPolicy(ctx, method, path, claims)
	}

	if permcache.IsInitialized() {
		cacheStore = permcache.GetStore()
		var err error
		permSet, err = cacheStore.Get(claims.Subject, claims.PermissionsChecksum)
		if err != nil {
			if permcache.IsPermissionsStaleError(err) {
				return false, err
			}
			log.Errorf("Error loading permissions from cache: %v", err)
			return false, fmt.Errorf("permission cache error: %w", err)
		}
		if permSet == nil {
			// Permission set not found - could be stale token
			return false, &permcache.PermissionsStaleError{
				UserUUID:    claims.Subject,
				OldChecksum: claims.PermissionsChecksum,
				Message:     "PERMISSIONS_STALE",
			}
		}
		// Get string permissions for OPA input (deprecated path, kept for OPA compatibility)
		allowPerms, denyPerms = cacheStore.GetAllPermissions(permSet)
	}

	// 2. Extract request params from protobuf request message or pre-extracted HTTP params
	var requestParams map[string]string
	if httpParams != nil {
		requestParams = httpParams
	} else {
		requestParams = extractRequestParams(req)
	}

	// 3. Determine required permissions and check access using efficient tree-based matching
	if methodInfo != nil && permSet != nil && cacheStore != nil {
		if methodInfo.HasOrRequirements {
			// Handle `or` requirements: evaluate each group, allow if ANY group passes.
			// Within a group, all listed permissions must pass (AND). Each permission may
			// expand across {tenant_uuid} using JWT tenant membership (OR per permission).
			for _, orGroup := range methodInfo.OrRequirements {
				groupOK := true
				for _, perm := range orGroup {
					resolved := permissions.ResolveRequiredPermission(perm, requestParams)
					candidates := permissions.ExpandTenantUUIDPlaceholders(resolved, claims.Tenants)
					if len(candidates) == 0 || !cacheStore.HasRequiredPermissions(permSet, candidates, false) {
						groupOK = false
						break
					}
				}
				if groupOK {
					permCheckPassed = true
					break
				}
			}
		} else if len(methodInfo.RequiredPermissions) > 0 {
			// Standard permission check using efficient tree-based matching
			resolvedPerms := make([]string, 0, len(methodInfo.RequiredPermissions))
			for _, perm := range methodInfo.RequiredPermissions {
				resolvedPerms = append(resolvedPerms, permissions.ResolveRequiredPermission(perm, requestParams))
			}
			permCheckPassed = cacheStore.HasRequiredPermissions(permSet, resolvedPerms, methodInfo.RequireAll)
		} else {
			// No specific permissions required - just having a valid token with permissions is enough
			permCheckPassed = true
		}
	} else if methodInfo == nil && permSet != nil {
		// No method info available - permissions check passes if we have a valid cache entry
		permCheckPassed = true
	}

	// 4. Build extended OPA input and evaluate policy
	var err error
	if !w.queryAllowPrepared {
		w.queryAllow, err = rego.New(
			rego.Query("data.myripolicy.allow"),
			rego.Module("utils.rego", RegoUtils),
			rego.Module("policy.rego", w.policy),
		).PrepareForEval(ctx)
		if err != nil {
			return false, err
		}
		w.queryAllowPrepared = true
	}

	var requiredPerms []string
	var requireAll bool
	if methodInfo != nil {
		requiredPerms = methodInfo.RequiredPermissions
		requireAll = methodInfo.RequireAll
	}

	opaInput := claims.MapForOpaWithPermissions(allowPerms, denyPerms, requiredPerms,
		requireAll, permCheckPassed, requestParams)
	opaInput["method"] = method
	opaInput["path"] = path

	rs, err := w.queryAllow.Eval(ctx, rego.EvalInput(opaInput))
	if err != nil {
		return false, err
	}

	if len(rs) > 0 && rs[0].Expressions[0].Value == true {
		return true, nil
	}

	if w.debuglevel > 1 {
		log.Debugf("Permission check: permCheckPassed=%v, method=%s, path=%s, requiredPerms=%v, allowPerms=%d, denyPerms=%d",
			permCheckPassed, method, path, requiredPerms, len(allowPerms), len(denyPerms))
	}

	return false, nil
}

// fieldMappings maps protobuf field names to request parameter names
var fieldMappings = map[string]string{
	"TenantUuid": "tenant_uuid",
	"TenantName": "tenant_name",
	"Uuid":       "uuid",
	"VcIds":      "vc_id",
	"ClusterId":  "cluster_id",
}

// extractRequestParams extracts request parameters from a protobuf message using reflection
func extractRequestParams(req interface{}) map[string]string {
	params := make(map[string]string)
	if req == nil {
		return params
	}

	v := reflect.ValueOf(req)
	if v.Kind() == reflect.Ptr {
		if v.IsNil() {
			return params
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return params
	}

	for fieldName, paramName := range fieldMappings {
		field := v.FieldByName(fieldName)
		if !field.IsValid() {
			continue
		}

		switch field.Kind() {
		case reflect.String:
			if val := field.String(); val != "" {
				params[paramName] = val
			}
		case reflect.Slice:
			// For repeated fields like VcIds, take first element
			if field.Len() > 0 {
				first := field.Index(0)
				if first.Kind() == reflect.String {
					if val := first.String(); val != "" {
						params[paramName] = val
					}
				}
			}
		case reflect.Ptr:
			if !field.IsNil() {
				elem := field.Elem()
				if elem.Kind() == reflect.String {
					if val := elem.String(); val != "" {
						params[paramName] = val
					}
				}
			}
		}
	}

	// If we have "uuid" but no "tenant_uuid", promote uuid to tenant_uuid.
	// Many tenant-scoped request messages use a flat "uuid" field to identify the tenant.
	if _, hasTenantUUID := params["tenant_uuid"]; !hasTenantUUID {
		if uuidVal, hasUUID := params["uuid"]; hasUUID {
			params["tenant_uuid"] = uuidVal
		}
	}

	// Also check for nested tenant/vc objects
	tenantField := v.FieldByName("Tenant")
	if tenantField.IsValid() && tenantField.Kind() == reflect.Ptr && !tenantField.IsNil() {
		tenantVal := tenantField.Elem()
		uuidField := tenantVal.FieldByName("Uuid")
		if uuidField.IsValid() && uuidField.Kind() == reflect.String {
			if val := uuidField.String(); val != "" {
				if _, exists := params["tenant_uuid"]; !exists {
					params["tenant_uuid"] = val
				}
			}
		}
	}

	return params
}

// httpJSONFieldMappings maps JSON body field names to request parameter names.
// These correspond to the protobuf JSON serialization names for the fields in fieldMappings.
var httpJSONFieldMappings = map[string]string{
	"tenant_uuid": "tenant_uuid",
	"tenant_name": "tenant_name",
	"tenantId":    "tenant_uuid",
	"uuid":        "uuid",
	"vc_ids":      "vc_id",
	"cluster_id":  "cluster_id",
}

// extractHTTPRequestParams extracts request parameters from an HTTP request body (JSON)
// and query string. The request body is read and re-buffered so downstream handlers
// can still read it. Returns extracted params and the (possibly re-buffered) request.
func extractHTTPRequestParams(r *http.Request) (map[string]string, *http.Request) {
	params := make(map[string]string)

	// Extract from query string
	for jsonField, paramName := range httpJSONFieldMappings {
		if val := r.URL.Query().Get(jsonField); val != "" {
			params[paramName] = val
		}
	}

	// Extract from JSON body (for POST/PUT/PATCH)
	if r.Body != nil && (r.Method == "POST" || r.Method == "PUT" || r.Method == "PATCH") {
		body, err := io.ReadAll(r.Body)
		_ = r.Body.Close()
		// Re-buffer the body so downstream handlers can read it
		r.Body = io.NopCloser(bytes.NewReader(body))
		if err == nil && len(body) > 0 {
			var bodyMap map[string]json.RawMessage
			if json.Unmarshal(body, &bodyMap) == nil {
				for jsonField, paramName := range httpJSONFieldMappings {
					raw, ok := bodyMap[jsonField]
					if !ok {
						continue
					}
					// Try as string first
					var strVal string
					if json.Unmarshal(raw, &strVal) == nil && strVal != "" {
						if _, exists := params[paramName]; !exists {
							params[paramName] = strVal
						}
						continue
					}
					// Try as string array (e.g. vc_ids), take first element
					var arrVal []string
					if json.Unmarshal(raw, &arrVal) == nil && len(arrVal) > 0 && arrVal[0] != "" {
						if _, exists := params[paramName]; !exists {
							params[paramName] = arrVal[0]
						}
					}
				}
			}
		}
	}

	// If we have "uuid" but no "tenant_uuid", promote uuid to tenant_uuid.
	// Many tenant-scoped request messages use a flat "uuid" field to identify the tenant.
	if _, hasTenantUUID := params["tenant_uuid"]; !hasTenantUUID {
		if uuidVal, hasUUID := params["uuid"]; hasUUID {
			params["tenant_uuid"] = uuidVal
		}
	}

	return params, r
}

// for HTTP handlers
func (ware *Authware) AuthHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Find the associated gRPC method for this HTTP endpoint
		grpcMethod := ""
		httpPath := r.URL.Path
		httpMethod := r.Method
		foundMatchingMethod := false
		var matchedInfo *MethodInfo

		// Find the corresponding gRPC method for this HTTP endpoint
		muMethodMap.RLock()
		for method, info := range methodHTTPMap {
			if info.Path == httpPath && (info.Method == httpMethod || info.Method == "") {
				grpcMethod = method
				matchedInfo = info
				foundMatchingMethod = true
				if !info.NeedAuth {
					if ware.debuglevel > 1 {
						log.Debugf("no auth needed for HTTP %s %s (mapped to gRPC %s)", httpMethod, httpPath, grpcMethod)
					}
					next.ServeHTTP(w, r)
					muMethodMap.RUnlock()
					return
				}
				break
			}
		}
		muMethodMap.RUnlock()

		if !foundMatchingMethod && ware.debuglevel > 0 {
			log.Warnf("No matching gRPC method found for HTTP %s %s - enforcing auth as fallback", httpMethod, httpPath)
		}

		// Extract the token from the Authorization header
		authHeader := r.Header.Get("Authorization")
		if authHeader == "" {
			http.Error(w, "Authorization header missing", http.StatusUnauthorized)
			return
		}

		tokenString := strings.TrimPrefix(authHeader, "Bearer ")
		if tokenString == authHeader {
			http.Error(w, "Invalid token format", http.StatusUnauthorized)
			return
		}

		claims, err := ware.validateToken(tokenString)
		if err != nil {
			http.Error(w, fmt.Sprintf("Token validation failed: %v", err), http.StatusUnauthorized)
			return
		}

		if claims == nil {
			http.Error(w, "Invalid token", http.StatusUnauthorized)
			return
		}

		// Extract request params from HTTP request body/query for permission resolution
		httpParams, r := extractHTTPRequestParams(r)

		ctx := context.WithValue(r.Context(), ClaimsKey, claims)

		// Use permission-based policy check
		allowed, err := ware.checkPolicyWithPermissions(ctx, r.Method, r.URL.Path, claims, matchedInfo, nil, httpParams)
		if err != nil {
			if permcache.IsPermissionsStaleError(err) {
				http.Error(w, "PERMISSIONS_STALE", http.StatusForbidden)
				return
			}
			http.Error(w, "Error evaluating policy", http.StatusInternalServerError)
			return
		}
		if !allowed {
			if ware.debuglevel > 1 {
				log.Debugf("forbidden for %s %s", r.Method, r.URL.Path)
				log.Debugf("  Claims: %+v", claims)
			}
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}

		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// for use with gRPC
func (ware *Authware) AuthInterceptor(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp any, err error) {
	log.Debugf("in AuthInterceptor... %s", info.FullMethod)

	// Check for internal certificate-based authentication first
	if internalAuth, ok := ctx.Value(ContextKeyInternalAuth).(bool); ok && internalAuth {
		if myriID, ok := ctx.Value(ContextKeyMyriID).(string); ok {
			log.Debugf("AuthInterceptor: Internal certificate authentication detected for myri_id: %s", myriID)

			claims := &Claims{
				RegisteredClaims: jwt.RegisteredClaims{
					Subject: myriID,
				},
				Username:       myriID,
				Roles:          []string{"internal_service"},
				IDProviderName: "certificate",
				Permissions:    []string{"internal_api_access"},
			}

			ctx = context.WithValue(ctx, ClaimsKey, claims)

			log.Debugf("AuthInterceptor: Bypassing header auth for internal service, proceeding with certificate auth")
			return handler(ctx, req)
		}
	} else {
		log.Debugf("AuthInterceptor: No internal auth context found, checking for normal auth headers")
	}

	// Look up method info
	muMethodMap.RLock()
	methodInfo, ok := methodHTTPMap[info.FullMethod]
	muMethodMap.RUnlock()
	if !ok {
		log.Debugf("Method %s not found in map table, requiring authorization header", info.FullMethod)
		methodInfo = &MethodInfo{
			NeedAuth: true,
		}
	}
	if !methodInfo.NeedAuth {
		if ware.debuglevel > 1 {
			log.Debugf("no auth needed for %s", info.FullMethod)
		}
		return handler(ctx, req)
	}

	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return nil, fmt.Errorf("missing metadata")
	}

	if md == nil {
		return nil, fmt.Errorf("metadata is nil")
	}

	// Check if this request came from the HTTP gateway with valid claims
	if hasAuthClaims, ok := md["has-auth-claims"]; ok && len(hasAuthClaims) > 0 && hasAuthClaims[0] == "true" {
		log.Debugf("Found auth claims in metadata from HTTP gateway for method: %s", info.FullMethod)

		if serializedClaims, ok := md["auth-claims-json"]; ok && len(serializedClaims) > 0 {
			log.Debugf("Found serialized claims in metadata, deserializing")

			var claims Claims
			err := json.Unmarshal([]byte(serializedClaims[0]), &claims)
			if err != nil {
				log.Errorf("Failed to deserialize claims: %v", err)
				return nil, fmt.Errorf("invalid auth claims format")
			}

			log.Debugf("Successfully deserialized claims: %+v", claims)

			ctx = context.WithValue(ctx, ClaimsKey, &claims)

			// We already verified these claims in the HTTP middleware, so we can proceed
			return handler(ctx, req)
		} else {
			log.Errorf("No auth-claims-json found in metadata even though has-auth-claims is true")
			return nil, fmt.Errorf("missing auth claims data")
		}
	}

	// Normal gRPC authentication flow for direct gRPC calls
	authheader, ok := md["authorization"]
	if !ok {
		return nil, fmt.Errorf("authorization header not found")
	}
	tokenString := authheader[0]
	claims, err2 := ware.validateToken(tokenString)
	if err2 != nil {
		return nil, fmt.Errorf("invalid token: %v", err2)
	}

	if claims == nil {
		return nil, fmt.Errorf("invalid token")
	}

	// Use permission-based policy check
	allowed, policyErr := ware.checkPolicyWithPermissions(ctx, methodInfo.Method, methodInfo.Path, claims, methodInfo, req, nil)
	if policyErr != nil {
		if permcache.IsPermissionsStaleError(policyErr) {
			return nil, status.Errorf(codes.PermissionDenied, "PERMISSIONS_STALE")
		}
		return nil, fmt.Errorf("error evaluating policy: %v", policyErr)
	}
	if !allowed {
		if ware.debuglevel > 1 {
			log.Debugf("forbidden for %s", info.FullMethod)
			log.Debugf("  Claims: %+v", claims)
		}
		return nil, status.Errorf(codes.PermissionDenied, "forbidden")
	}

	// Add claims to the context before calling the handler
	ctx = context.WithValue(ctx, ClaimsKey, claims)
	return handler(ctx, req)
}

// validateToken tries each validation function until one succeeds or all fail
func (w *Authware) validateToken(tokenString string) (*Claims, error) {
	var lastErr error

	for i, validateFunc := range w.validateTokenFuncs {
		if w.debuglevel > 1 {
			log.Debugf("Trying token validation function %d/%d", i+1, len(w.validateTokenFuncs))
		}

		claims, err := validateFunc(tokenString)
		if err == nil && claims != nil {
			if w.debuglevel > 1 {
				log.Infof("Token validation succeeded with function %d/%d", i+1, len(w.validateTokenFuncs))
			}
			return claims, nil
		}

		if w.debuglevel > 1 {
			log.Debugf("Token validation failed with function %d/%d: %v", i+1, len(w.validateTokenFuncs), err)
		}
		lastErr = err
	}

	if lastErr != nil {
		return nil, fmt.Errorf("all token validation functions failed, last error: %v", lastErr)
	}
	return nil, fmt.Errorf("all token validation functions failed")
}

// NewAuthwareSingle creates an Authware instance with a single token validation function
// This is provided for backward compatibility
func NewAuthwareSingle(strg common.Storage, opapolicy string, checkTokenFunc DecodeTokenFunc, debuglevel int) (ware *Authware, err error) {
	return NewAuthware(strg, opapolicy, []DecodeTokenFunc{checkTokenFunc}, debuglevel)
}

// AddTokenValidator adds an additional token validation function to the Authware instance
func (w *Authware) AddTokenValidator(validateFunc DecodeTokenFunc) {
	if validateFunc != nil {
		w.validateTokenFuncs = append(w.validateTokenFuncs, validateFunc)
		if w.debuglevel > 0 {
			log.Debugf("Added token validator, total count: %d", len(w.validateTokenFuncs))
		}
	}
}
