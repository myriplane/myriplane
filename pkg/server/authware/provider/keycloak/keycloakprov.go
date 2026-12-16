// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package keycloakprovider

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	loglib "github.com/myriplane/log"
	"github.com/myriplane/pkg/api/v1/tenant"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	authspec "github.com/myriplane/pkg/apispec/v1/auth"
	spec "github.com/myriplane/pkg/apispec/v1/tenant"
	"github.com/myriplane/pkg/oidc/keycloakconnect"
	"github.com/myriplane/pkg/server/authware"
	baseprovider "github.com/myriplane/pkg/server/authware/provider/base"
	"github.com/open-policy-agent/opa/v1/rego"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const DefaultPolicy = `
package authz

import rego.v1

backend1_roles_path := ["resource_access", "backend_3-1", "roles"]
tenant_name_path := ["organizations", "tenantName"]
tenant_id_path := ["organizations", "tenantId"]

backend1_roles := input[backend1_roles_path[0]][backend1_roles_path[1]][backend1_roles_path[2]]

has_tenant_admin if {
	"deploy-admin-user" in backend1_roles
}

has_tenant_user if {
	"deploy-user" in backend1_roles
}

tenant_name := tn if {
	tn := input[tenant_name_path[0]][tenant_name_path[1]]
}

tenant_id := tid if {
	tid := input[tenant_id_path[0]][tenant_id_path[1]]
}
`

// KeycloakProvider implements authentication using Keycloak
type KeycloakProvider struct {
	baseprovider.BaseProvider
	// Add Keycloak specific fields here (client, connection, etc.)
	Config       KeycloakConfig
	masterConn   *keycloakconnect.KeycloakConnect
	wpToken      string
	clientSecret string
	realmConn    *keycloakconnect.KeycloakConnect
	// compiled functions from rego policy
	adminPQ rego.PreparedEvalQuery
	userPQ  rego.PreparedEvalQuery
	namePQ  rego.PreparedEvalQuery
	idPQ    rego.PreparedEvalQuery
}

type KeycloakConfig struct {
	Realm              string `yaml:"realm"`
	Server             string `yaml:"server"`
	MasterClientID     string `yaml:"master_client_id"`
	MasterClientSecret string `yaml:"master_client_secret"`
	BackendID          string `yaml:"backend_id"`
	// THis is for *TESTING* only. It will make all users admin from this provider..
	DangerousTestOnlyMakeAllUsersAdmin bool `yaml:"dangerous_test_only_make_all_users_admin"`
	// Optional. This is a JSON path into the returned claims, which determines the
	// Tenant(s) which the user being authenticated belongs to. The value may either be a string
	// or a array of strings. If the Tenant(s) - as referenced by their Name - do not exist in Myriplane
	// Myriplane will create the Tenant. No error is provided in the login API for failed Tenant creation or
	// other errors, but such errors would show up in the Myriplane logs.
	// TenantNameJsonPath string `yaml:"tenant_name_json_path"`

	// this is a rego policy. See the DefaultPolicy for an example.
	// the policy must implement:
	// - has_tenant_admin
	// - has_tenant_user
	// - tenant_name
	// - tenant_id
	Policy string `yaml:"policy"`
}

var log *loglib.TaggedLogger

func init() {
	log = loglib.GetTaggedLogger("KEYCLK", "Keycloak Provider")
}

func NewKeycloakProvider(cfg *baseprovider.AuthProviderConfig) (*KeycloakProvider, error) {
	ret := &KeycloakProvider{
		BaseProvider: baseprovider.BaseProvider{Config: cfg},
	}

	//	log.Debugf("KeycloakProvider config before decoding: %+v", cfg)
	// if cfg.Config == nil {
	// 	return nil, fmt.Errorf("missing config field in provider configuration")
	// }

	// Debugging the Node content
	// jsonData, _ := json.Marshal(cfg.Config)
	// log.Debugf("Config Node content: %s", string(jsonData))

	if err := cfg.DecodeConfig(&ret.Config); err != nil {
		return nil, fmt.Errorf("failed to decode keycloak config: %w", err)
	} else {
		log.Debugf("Keycloak config: %+v", ret.Config)
	}
	if ret.Config.Server == "" {
		return nil, fmt.Errorf("server is required for keycloak-pw provider")
	}
	// if ret.Config.Realm == "" {
	// 	return nil, fmt.Errorf("realm is required for keycloak-pw provider")
	// }
	if ret.Config.MasterClientID == "" {
		return nil, fmt.Errorf("master client ID is required for keycloak-pw provider")
	}
	if ret.Config.MasterClientSecret == "" {
		return nil, fmt.Errorf("master client secret is required for keycloak-pw provider")
	}
	if ret.Config.Policy == "" {
		log.Printf("No policy provided. Using default policy.")
		ret.Config.Policy = DefaultPolicy
	}

	return ret, nil
}

// establish the connection to the master realm and get the client credentials token
func (p *KeycloakProvider) Initialize(ctx context.Context) (err error) {
	// TODO: do the connection to the master realm and get the client credentials token
	server := p.Config.Server
	realm := p.Config.Realm
	masterClientID := p.Config.MasterClientID
	masterClientSecret := p.Config.MasterClientSecret
	backendID := p.Config.BackendID

	if p.Name() == "" {
		return fmt.Errorf("provider name is empty. must be set in the provider config")
	}

	if backendID == "" {
		return fmt.Errorf("backend ID is required in the current keycloak-pw provider implementation")
	}

	if masterClientID == "" {
		return fmt.Errorf("master client ID is required for keycloak-pw provider")
	}

	if masterClientSecret == "" {
		return fmt.Errorf("master client secret is required for keycloak-pw provider")
	}

	// if realm == "" {
	// 	return fmt.Errorf("realm is required for keycloak-pw provider")
	// }

	if server == "" {
		return fmt.Errorf("server is required for keycloak-pw provider")
	}

	// precompile all queries
	compile := func(query string) (pq rego.PreparedEvalQuery, err error) {
		r := rego.New(
			rego.Module("authz.rego", p.Config.Policy),
			rego.Query(query),
		)
		pq, err = r.PrepareForEval(ctx)
		if err != nil {
			log.Fatalf("failed to prepare query %q: %v", query, err)
		}
		return
	}
	p.adminPQ, err = compile("data.authz.has_tenant_admin")
	if err != nil {
		return fmt.Errorf("bad policy config?: failed to compile has_tenant_admin(): %w", err)
	}
	p.userPQ, err = compile("data.authz.has_tenant_user")
	if err != nil {
		return fmt.Errorf("bad policy config?: failed to compile has_tenant_user(): %w", err)
	}
	p.namePQ, err = compile("data.authz.tenant_name")
	if err != nil {
		return fmt.Errorf("bad policy config?: failed to compile tenant_name(): %w", err)
	}
	p.idPQ, err = compile("data.authz.tenant_id")
	if err != nil {
		return fmt.Errorf("bad policy config?: failed to compile tenant_id(): %w", err)
	}

	// Create Keycloak connection for master realm
	p.masterConn, err = keycloakconnect.NewKeycloakConnectionPw(
		masterClientID,
		masterClientSecret,
		fmt.Sprintf("https://%s", server),
		"master",
		keycloakconnect.OptionDebuglevel(2),
	)
	if err != nil {
		log.Fatalf("Failed to create master Keycloak connection: %v", err)
	}

	// Get client credentials token
	p.wpToken, err = p.masterConn.GetClientCredentialsToken()
	if err != nil {
		log.Fatalf("Failed to get client credentials token: %v", err)
	}
	fmt.Printf("WP Token: %s\n", p.wpToken)

	// Get client info using the WP token
	if len(realm) > 0 {
		clientInfoURL := fmt.Sprintf("https://%s/admin/realms/%s/clients?clientId=%s", server, realm, backendID)
		req, err := http.NewRequest("GET", clientInfoURL, nil)
		if err != nil {
			log.Fatalf("Failed to create request: %v", err)
		}
		req.Header.Set("Authorization", "Bearer "+p.wpToken)
		req.Header.Set("Content-Type", "application/json; charset=utf-8")

		client := &http.Client{Timeout: 10 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			log.Fatalf("Failed to get client info: %v", err)
		}
		defer func() { _ = resp.Body.Close() }()

		// Read the full response for debugging
		bodyBytes, err := io.ReadAll(resp.Body)
		if err != nil {
			log.Errorf("Failed to read response body: %v", err)
			return fmt.Errorf("failed to read response body: %v", err)
		}

		log.Debugf("Admin API response status: %d", resp.StatusCode)
		log.Debugf("Admin API response body: %s", string(bodyBytes))

		// Check if the request was successful
		if resp.StatusCode != http.StatusOK {
			log.Errorf("Admin API returned HTTP %d: %s", resp.StatusCode, string(bodyBytes))
			return fmt.Errorf("admin API returned HTTP %d", resp.StatusCode)
		}

		// Parse as array of generic maps first to handle unknown fields
		var clients []map[string]interface{}
		if err := json.Unmarshal(bodyBytes, &clients); err != nil {
			log.Errorf("Failed to decode client info as array: %v", err)
			return fmt.Errorf("failed to decode client info: %v", err)
		}
		if len(clients) == 0 {
			log.Errorf("No client found")
			return fmt.Errorf("no client found")
		}

		// Extract the secret from the first client
		secretInterface, exists := clients[0]["secret"]
		if !exists {
			log.Errorf("No 'secret' field found in client response")
			return fmt.Errorf("no 'secret' field found in client response")
		}

		secretStr, ok := secretInterface.(string)
		if !ok {
			log.Errorf("Client secret is not a string: %T", secretInterface)
			return fmt.Errorf("client secret is not a string")
		}

		p.clientSecret = secretStr
		log.VDebugf(2, "Client Secret: %s\n", p.clientSecret)
	}
	// Create Keycloak connection for tenant realm
	// if len(realm) > 0 {
	p.realmConn, err = keycloakconnect.NewKeycloakConnectionPw(
		backendID,
		p.clientSecret,
		fmt.Sprintf("https://%s", server),
		realm,
		keycloakconnect.OptionDebuglevel(2),
	)
	if err != nil {
		log.Errorf("Failed to create tenant Keycloak connection: %v", err)
		return fmt.Errorf("failed to create tenant Keycloak connection: %v", err)
	}
	// } else {
	// 	log.Infof("Keycloak not configured with default realm. Password logins not supported.")
	// }
	return nil
}

func (p *KeycloakProvider) getClientSecretWithRealm(clientID string, realm string) (string, error) {

	if p.masterConn == nil {
		return "", fmt.Errorf("master connection is not initialized")
	}

	secret, err := p.masterConn.GetClientSecret(realm + "$" + clientID)
	if err == nil && secret != "" {
		log.VDebugf(2, "Got Client Secret from cache: %p\n", secret)
		return secret, nil
	}

	// if the secret is not in the cache, get it from the master realm
	if err := p.validateAndRefreshWPToken(); err != nil {
		return "", fmt.Errorf("failed to validate/refresh wpToken: %w", err)
	}

	server := p.Config.Server
	clientInfoURL := fmt.Sprintf("https://%s/admin/realms/%s/clients?clientId=%s", server, realm, clientID)
	req, err := http.NewRequest("GET", clientInfoURL, nil)
	if err != nil {
		log.Fatalf("Failed to create request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+p.wpToken)
	req.Header.Set("Content-Type", "application/json; charset=utf-8")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		log.Fatalf("Failed to get client info: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	// Read the full response for debugging
	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		log.Errorf("Failed to read response body: %v", err)
		return "", fmt.Errorf("failed to read response body: %v", err)
	}

	log.Debugf("Admin API response status: %d", resp.StatusCode)
	log.Debugf("Admin API response body: %s", string(bodyBytes))

	// Check if the request was successful
	if resp.StatusCode != http.StatusOK {
		log.Errorf("Admin API returned HTTP %d: %s", resp.StatusCode, string(bodyBytes))
		return "", fmt.Errorf("admin API returned HTTP %d", resp.StatusCode)
	}

	// Parse as array of generic maps first to handle unknown fields
	var clients []map[string]interface{}
	if err := json.Unmarshal(bodyBytes, &clients); err != nil {
		log.Errorf("Failed to decode client info as array: %v", err)
		return "", fmt.Errorf("failed to decode client info: %v", err)
	}
	if len(clients) == 0 {
		log.Errorf("No client found")
		return "", fmt.Errorf("no client found")
	}

	// Extract the secret from the first client
	secretInterface, exists := clients[0]["secret"]
	if !exists {
		log.Errorf("No 'secret' field found in client response")
		return "", fmt.Errorf("no 'secret' field found in client response")
	}

	secretStr, ok := secretInterface.(string)
	if !ok {
		log.Errorf("Client secret is not a string: %T", secretInterface)
		return "", fmt.Errorf("client secret is not a string")
	}

	//	p.clientSecret = secretStr
	log.VDebugf(2, "Got Client Secret: %p\n", loglib.MaskSecret(secretStr))

	p.masterConn.SetClientSecret(realm+"$"+clientID, secretStr)
	return secretStr, nil
}

func (p *KeycloakProvider) Shutdown(ctx context.Context) error {
	// Implement Keycloak-specific shutdown
	return nil
}

func (p *KeycloakProvider) IsHealthy(ctx context.Context) bool {
	// Implement Keycloak-specific health check
	return true
}

type ClientInfo struct {
	Secret string `json:"secret"`
}

func (p *KeycloakProvider) LoginWithSecret(ctx context.Context, apireq *authspec.LoginWithSecretRequest) (apiresp *authspec.LoginWithSecretResponse, err error) {
	// // Parse command line flags
	// server := p.Config.Server
	// realm := p.Config.Realm
	// masterClientID := p.Config.MasterClientID
	// masterClientSecret := p.Config.MasterClientSecret
	username := apireq.Identity
	password := apireq.Secret
	// tenantClientID := p.Config.TenantClientID

	// apiresp = &authspec.LoginWithSecretResponse{}

	// // if apireq.TenantId != nil && *apireq.TenantId != "" {
	// // 	tenantClientID = *apireq.TenantId
	// // }

	// if apireq.ClientId != nil && *apireq.ClientId != "" {
	// 	tenantClientID = *apireq.ClientId
	// }

	// if tenantClientID == "" {
	// 	return nil, fmt.Errorf("tenant client ID is required in the current keycloak-pw provider implementation")
	// }

	// if masterClientID == "" {
	// 	return nil, fmt.Errorf("master client ID is required for keycloak-pw provider")
	// }

	// if masterClientSecret == "" {
	// 	return nil, fmt.Errorf("master client secret is required for keycloak-pw provider")
	// }

	// if realm == "" {
	// 	return nil, fmt.Errorf("realm is required for keycloak-pw provider")
	// }

	// if server == "" {
	// 	return nil, fmt.Errorf("server is required for keycloak-pw provider")
	// }

	// // Create Keycloak connection for master realm
	// p.masterConn, err = keycloakconnect.NewKeycloakConnectionPw(
	// 	masterClientID,
	// 	masterClientSecret,
	// 	fmt.Sprintf("https://%s", server),
	// 	"master",
	// 	keycloakconnect.OptionDebuglevel(2),
	// )
	// if err != nil {
	// 	log.Fatalf("Failed to create master Keycloak connection: %v", err)
	// }

	// // Get client credentials token
	// p.wpToken, err = p.masterConn.GetClientCredentialsToken()
	// if err != nil {
	// 	log.Fatalf("Failed to get client credentials token: %v", err)
	// }
	// fmt.Printf("WP Token: %s\n", p.wpToken)

	// // Get client info using the WP token
	// clientInfoURL := fmt.Sprintf("https://%s/admin/realms/%s/clients?clientId=%s", server, realm, tenantClientID)
	// req, err := http.NewRequest("GET", clientInfoURL, nil)
	// if err != nil {
	// 	log.Fatalf("Failed to create request: %v", err)
	// }
	// req.Header.Set("Authorization", "Bearer "+p.wpToken)
	// req.Header.Set("Content-Type", "application/json; charset=utf-8")

	// client := &http.Client{Timeout: 10 * time.Second}
	// resp, err := client.Do(req)
	// if err != nil {
	// 	log.Fatalf("Failed to get client info: %v", err)
	// }
	// defer resp.Body.Close()

	// var clients []ClientInfo
	// if err := json.NewDecoder(resp.Body).Decode(&clients); err != nil {
	// 	log.Errorf("Failed to decode client info: %v", err)
	// 	return nil, fmt.Errorf("failed to decode client info: %v", err)
	// }
	// if len(clients) == 0 {
	// 	log.Errorf("No client found")
	// 	return nil, fmt.Errorf("no client found")
	// }
	// clientSecret := clients[0].Secret
	// log.VDebugf(2, "Client Secret: %s\n", clientSecret)

	// // Create Keycloak connection for tenant realm
	// tenantConn, err := keycloakconnect.NewKeycloakConnectionPw(
	// 	tenantClientID,
	// 	clientSecret,
	// 	fmt.Sprintf("https://%s", server),
	// 	realm,
	// 	keycloakconnect.OptionDebuglevel(2),
	// )
	// if err != nil {
	// 	log.Errorf("Failed to create tenant Keycloak connection: %v", err)
	// 	return nil, fmt.Errorf("failed to create tenant Keycloak connection: %v", err)
	// }

	var req *http.Request
	var resp *http.Response
	client := &http.Client{Timeout: 10 * time.Second}

	if p.Config.Realm == "" {
		log.Errorf("No default realm is configured. A default realm is required for keycloak-pw provider password login.")
		return nil, fmt.Errorf("realm is empty")
	}
	// Get password grant token
	passwordGrantURL := fmt.Sprintf("https://%s/realms/%s/protocol/openid-connect/token", p.Config.Server, p.Config.Realm)
	log.VDebugf(2, "Password Grant URL: %s\n", passwordGrantURL)
	log.VDebugf(2, "Username: %s\n", username)
	log.VDebugf(2, "Password: <%d bytes>\n", len(password))
	data := fmt.Sprintf("grant_type=password&client_id=frontend&username=%s&password=%s", username, password)
	log.VDebugf(2, "Data: %s\n", data)
	req, err = http.NewRequest("POST", passwordGrantURL, strings.NewReader(data))
	if err != nil {
		log.Errorf("Failed to create request: %v", err)
		return nil, fmt.Errorf("failed to create request: %v", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err = client.Do(req)
	if err != nil {
		log.Errorf("Failed to get password grant token: %v", err)
		return nil, fmt.Errorf("failed to get password grant token: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	var tokenResp struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tokenResp); err != nil {
		log.Errorf("Failed to decode token response: %v", err)
		return nil, fmt.Errorf("failed to decode token response: %v", err)
	}
	accessToken := tokenResp.AccessToken
	log.VDebugf(2, "Access Token: %s\n", accessToken)

	// Introspect the access token
	valid, result, _, err := p.realmConn.IntrospectToken(accessToken)
	if err != nil {
		log.Errorf("Failed to introspect token: %v", err)
		return nil, fmt.Errorf("failed to introspect token: %v", err)
	}
	if !valid {
		log.Warnf("Token is INVALID")
		return nil, fmt.Errorf("token is invalid")
	}

	log.Infof("Token is VALID")

	res := &authspec.LoginWithSecretResponse{
		Token:        accessToken,
		Username:     result.Username,
		Email:        result.Email,
		Providertype: "keycloak-pw",
	}
	return res, nil
}

func evalBool(ctx context.Context, pq rego.PreparedEvalQuery, inputData interface{}) bool {
	rs, err := pq.Eval(ctx, rego.EvalInput(inputData))
	if err != nil {
		log.Errorf("eval error: %v", err)
	}
	if len(rs) > 0 {
		if b, ok := rs[0].Expressions[0].Value.(bool); ok {
			return b
		}
	}
	return false
}

func evalString(ctx context.Context, pq rego.PreparedEvalQuery, inputData interface{}) string {
	rs, err := pq.Eval(ctx, rego.EvalInput(inputData))
	if err != nil {
		log.Errorf("eval error: %v", err)
	}
	if len(rs) > 0 {
		if s, ok := rs[0].Expressions[0].Value.(string); ok {
			return s
		}
	}
	return ""
}

// KeycloakProvider.ValidateToken validates a token and returns a user if the token is valid
// It will also create a user if the user does not exist and it will update a user if the user exists. It will prefer
// the email over the username. the email claim is there.
func (p *KeycloakProvider) ValidateToken(token string) (returnuser *apiobjects.User, valid bool, err error) {
	// Decode JWT token to JSON
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		log.Errorf("Invalid JWT token format")
		return nil, false, fmt.Errorf("invalid JWT token format")
	}

	// Decode the origtokenjson (second part)
	origtokenjson, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		log.Errorf("Failed to decode JWT payload: %v", err)
		return nil, false, fmt.Errorf("failed to decode JWT payload: %v", err)
	}

	log.VDebugf(2, "JWT payload: %s", string(origtokenjson))

	var origTokenData interface{}
	if err := json.Unmarshal(origtokenjson, &origTokenData); err != nil {
		log.Errorf("Failed to unmarshal original token JSON: %v", err)
		return nil, false, fmt.Errorf("failed to unmarshal original token JSON: %v", err)
	}
	// the iss field will be like:
	//   "iss": "KEYCLOAK_URL/realms/REALM_NAME",
	// Extract just the realm uuid:
	var realm string
	m, ok := origTokenData.(map[string]interface{})
	if ok {
		iss, ok := m["iss"].(string)
		if ok {
			parts = strings.Split(iss, "/")
			if len(parts) < 4 {
				log.Errorf("Invalid iss field in original token JSON: %v", origTokenData)
				return nil, false, fmt.Errorf("invalid iss field in original token JSON: %v", origTokenData)
			}
			realm = parts[4]
			log.VDebugf(2, "Determined realm from original token: %s", realm)
		}
	}
	if realm == "" {
		log.Warnf("Could not determine realm from original token. Using default realm.")
		realm = p.Config.Realm
	}

	clientId := p.Config.BackendID
	secret, err := p.getClientSecretWithRealm(clientId, realm)
	if err != nil {
		log.Errorf("Failed to get client secret: %v", err)
		return
	}
	valid, result, keycloakrespjson, err := p.realmConn.IntrospectTokenWithRealm(token, realm, clientId, secret)
	if err != nil {
		return nil, false, err
	}
	if valid {
		// use the username to get the user from the database
		identity := result.Username
		if result.Email != "" {
			identity = result.Email
		}

		var tenantName string
		var tenantId string
		var hasTenantAdmin bool
		var hasTenantUser bool

		if !p.Config.DangerousTestOnlyMakeAllUsersAdmin {
			ctx := context.Background()

			// Parse Keycloak response JSON once
			var keycloakData interface{}
			if err := json.Unmarshal([]byte(keycloakrespjson), &keycloakData); err != nil {
				log.Errorf("Failed to unmarshal keycloak response JSON: %v", err)
				return nil, false, fmt.Errorf("failed to unmarshal keycloak response JSON: %v", err)
			}

			// Evaluate all policies against the keycloak response
			tenantName = evalString(ctx, p.namePQ, keycloakData)
			tenantId = evalString(ctx, p.idPQ, keycloakData)
			hasTenantAdmin = evalBool(ctx, p.adminPQ, keycloakData)
			hasTenantUser = evalBool(ctx, p.userPQ, keycloakData)

			log.Debugf("Tenant: %s (ID: %s), Admin: %t, User: %t", tenantName, tenantId, hasTenantAdmin, hasTenantUser)

			// If values are missing, try to get them from the original token
			if tenantName == "" || tenantId == "" || (!hasTenantAdmin && !hasTenantUser) {
				// Parse original token JSON once

				// Evaluate missing values against the original token
				if tenantName == "" {
					tenantName = evalString(ctx, p.namePQ, origTokenData)
				}
				if tenantId == "" {
					tenantId = evalString(ctx, p.idPQ, origTokenData)
				}
				if !hasTenantAdmin {
					hasTenantAdmin = evalBool(ctx, p.adminPQ, origTokenData)
				}
				if !hasTenantUser {
					hasTenantUser = evalBool(ctx, p.userPQ, origTokenData)
				}
			}

			log.Debugf("Tenant: [%s] (ID: [%s]), Admin: %t, User: %t", tenantName, tenantId, hasTenantAdmin, hasTenantUser)

			// if tenantName is not present, reject the access gitLabIssue:91
			if tenantName == "" {
				log.Errorf("Token validation failed: tenant name is required but not found in token")
				return nil, false, fmt.Errorf("token validation failed: tenant name is required but not found in token")
			}

			// Check if user has at least one valid role
			if !hasTenantAdmin && !hasTenantUser {
				log.Errorf("Token validation failed: user has no valid tenant roles (neither admin nor user)")
				return nil, false, fmt.Errorf("token validation failed: user has no valid tenant roles")
			}

			// Update the user object with information:
		}

		// NOTE: this is a trivial implementation of this
		// TODO: this should be faster. We should not write to the db if there user status has not changed. We should
		// cache the information in memory in order to prevent multiple DB lookups.
		// Questions:
		// If a user comes in as an tenant admin, in then in another instance has a different tenant admin access
		// what to do?

		err = apiobjects.CreateOrOverwriteUserByIdentity(identity, p.Name(), func(user *apiobjects.User, isnew bool) (err error, dodel bool) {
			if isnew {
				user.Identity = result.Username
				user.Email = result.Email
				user.Username = result.Username
				user.DisplayName = result.PreferredUsername

			}
			if user.TenantRoles == nil {
				user.TenantRoles = make(map[string]*apiobjects.RoleMap)
			}
			if !p.Config.DangerousTestOnlyMakeAllUsersAdmin {
				// Keycloak sync must not retain legacy system admin from old tenant-admin mapping.
				if user.Roles != nil {
					delete(user.Roles, authware.ROLE_ADMIN)
				}
				// this block needs to be further enhanced with the new RoleAssignment model
				// currently it has only the tenant_admin
				if hasTenantAdmin {
					if user.TenantRoles[tenantName] == nil {
						user.TenantRoles[tenantName] = &apiobjects.RoleMap{Values: make(map[string]int64)}
					}

					user.TenantRoles[tenantName].Values[authware.ROLE_TENANT_ADMIN] = user.GoodTokenVersion
					delete(user.TenantRoles[tenantName].Values, authware.ROLE_ADMIN) // legacy Keycloak sync used system role name at tenant scope
				} else {
					if user.TenantRoles[tenantName] != nil {
						delete(user.TenantRoles[tenantName].Values, authware.ROLE_TENANT_ADMIN)
						delete(user.TenantRoles[tenantName].Values, authware.ROLE_ADMIN) // legacy tenant-scoped "admin" from old Keycloak sync
					}
				}
				if hasTenantUser {
					if user.TenantRoles[tenantName] == nil {
						user.TenantRoles[tenantName] = &apiobjects.RoleMap{Values: make(map[string]int64)}
					}
					user.TenantRoles[tenantName].Values[authware.ROLE_USER] = 1
				} else {
					if user.TenantRoles[tenantName] != nil {
						delete(user.TenantRoles[tenantName].Values, authware.ROLE_USER)
					}
				}
			}
			returnuser = user
			return
		})

		if returnuser == nil {
			return nil, false, fmt.Errorf("error creating or updating user: %v", err)
		}

		if p.Config.DangerousTestOnlyMakeAllUsersAdmin {
			log.Warnf("DangerousTestOnlyMakeAllUsersAdmin is enabled. Making user %s an admin", returnuser.Identity)
			if returnuser.Roles == nil {
				returnuser.Roles = make(map[string]int64)
			}
			returnuser.Roles[authware.ROLE_ADMIN] = 1
		}

		if err != nil {
			err = fmt.Errorf("error creating or updating user: %v", err)
			return nil, false, err
		}
		if tenantName != "" {
			// Use the existing CreateTenant API function to create the tenant
			tenantService := &tenant.TenantServiceImpl{}
			createReq := &spec.CreateTenantRequest{
				Tenant: &apiobjects.Tenant{
					Name: tenantName,
					Uuid: tenantId,
				},
			}

			ctx := context.Background()
			createResp, err := tenantService.CreateTenant(ctx, createReq)
			if err != nil {
				// Check if it's an "already exists" error, which is acceptable
				if grpcStatus, ok := status.FromError(err); ok && grpcStatus.Code() == codes.AlreadyExists {
					log.Debugf("Tenant %s already exists, continuing", tenantName)
				} else {
					err = fmt.Errorf("error creating tenant: %v", err)
					return nil, false, err
				}
			} else if createResp != nil && createResp.Status == "ok" {
				log.Debugf("Successfully created tenant %s with UUID %s", tenantName, createResp.Uuid)
			}
		}

		return returnuser, true, nil
	}
	return nil, false, nil
}

// validateAndRefreshWPToken validates the wpToken and refreshes it if expired
func (p *KeycloakProvider) validateAndRefreshWPToken() error {
	if p.wpToken == "" {
		return fmt.Errorf("wp token is not initialized")
	}

	// Check if token is expired
	if p.isTokenExpired(p.wpToken) {
		log.Debugf("wpToken is expired, refreshing...")
		return p.refreshWPToken()
	}

	return nil
}

// isTokenExpired checks if a JWT token is expired
func (p *KeycloakProvider) isTokenExpired(tokenString string) bool {
	// Parse the token without verification (we just want to check expiration)
	token, _, err := new(jwt.Parser).ParseUnverified(tokenString, jwt.MapClaims{})
	if err != nil {
		log.Errorf("Failed to parse token for expiration check: %v", err)
		return true // Assume expired if we can't parse it
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		log.Errorf("Failed to extract claims from token")
		return true
	}

	// Check if token has expiration claim
	exp, exists := claims["exp"]
	if !exists {
		log.Errorf("Token has no expiration claim")
		return true
	}

	// Convert expiration to time
	var expTime time.Time
	switch v := exp.(type) {
	case float64:
		expTime = time.Unix(int64(v), 0)
	case int64:
		expTime = time.Unix(v, 0)
	default:
		log.Errorf("Unexpected expiration claim type: %T", exp)
		return true
	}

	// Add a 30-second buffer to refresh before actual expiration
	bufferTime := time.Now().Add(30 * time.Second)
	isExpired := expTime.Before(bufferTime)

	if isExpired {
		log.Debugf("Token expires at %v, current time is %v", expTime, time.Now())
	}

	return isExpired
}

// refreshWPToken gets a new admin token from Keycloak
func (p *KeycloakProvider) refreshWPToken() error {
	if p.masterConn == nil {
		return fmt.Errorf("master connection is not initialized")
	}

	log.Debugf("Refreshing wpToken...")
	newToken, err := p.masterConn.GetClientCredentialsToken()
	if err != nil {
		log.Errorf("Failed to refresh wpToken: %v", err)
		return fmt.Errorf("failed to refresh wpToken: %w", err)
	}

	p.wpToken = newToken
	log.Debugf("wpToken refreshed successfully")
	return nil
}

// func CreateOrUpdateTenant(tenantName string, tenantId string) (err error) {
// 	err = apiobjects.CreateOrUpdateTenant(tenantName, tenantId)
// 	return err
// }
