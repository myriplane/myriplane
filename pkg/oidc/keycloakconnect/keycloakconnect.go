// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package keycloakconnect

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/alphadose/haxmap"
	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/myriplane/log"
	"github.com/myriplane/pkg/utils"
	requtils "github.com/myriplane/pkg/utils/request"
	"golang.org/x/oauth2"
)

const (
	GET_PROVIDER  = int(1)
	SHUTDOWN_CONN = int(99)
)

var authCodeState = "example-app-state"

func init() {
	// make authCodeState a random constant
	// generated on startup
	authCodeState, _ = utils.GenerateBase64RandomString(32)
}

const DEFAULT_TIMEOUT = 10 * time.Second
const EVENT_NEW_CLAIMS = "NEW_CLAIMS"
const TOKEN_INTROSPECT_PATH = "/protocol/openid-connect/token/introspect"
const TOKEN_PATH = "/protocol/openid-connect/token"

type KeycloakConnectOpts struct {
	Timeout    time.Duration
	Debuglevel int
	RootCAFile string
	UseClient  *http.Client
}

func OptionRootCAFile(rootCAFile string) KeycloakConnectOpts {
	return KeycloakConnectOpts{RootCAFile: rootCAFile}
}

func OptionDebuglevel(debuglevel int) KeycloakConnectOpts {
	return KeycloakConnectOpts{Debuglevel: debuglevel}
}

func OptionTimeout(timeout time.Duration) KeycloakConnectOpts {
	return KeycloakConnectOpts{Timeout: timeout}
}

func OptionUseClient(client *http.Client) KeycloakConnectOpts {
	return KeycloakConnectOpts{UseClient: client}
}

func DefaultOpts() KeycloakConnectOpts {
	return KeycloakConnectOpts{Timeout: DEFAULT_TIMEOUT}
}

func MergeOpts(opts []KeycloakConnectOpts) KeycloakConnectOpts {
	merged := DefaultOpts()
	for _, opt := range opts {
		if opt.Timeout != 0 {
			merged.Timeout = opt.Timeout
		}
		if opt.Debuglevel > merged.Debuglevel {
			merged.Debuglevel = opt.Debuglevel
		}
		if opt.RootCAFile != "" {
			merged.RootCAFile = opt.RootCAFile
		}
		if opt.UseClient != nil {
			merged.UseClient = opt.UseClient
		}
	}
	return merged
}

type KeycloakConnectEvent struct {
	EventType string
	claims    json.RawMessage
}

type KeycloakConnect struct {
	ClientID     string
	ClientSecret string
	RedirectURI  string
	Realm        string
	// ctx            context.Context // unused
	verifier   *oidc.IDTokenVerifier
	provider   *oidc.Provider
	issuer     string
	cancelFunc context.CancelFunc
	// retryTimer     *time.Timer // unused
	retryInterval  time.Duration
	offlineAsScope bool
	Client         *http.Client
	eventchan      chan *KeycloakConnectEvent
	errorchan      chan error
	controlCh      chan int
	logger         *log.Sublogger
	fopts          KeycloakConnectOpts
	reqFactory     *requtils.ReqFactory
	// a cache for client secrets when doing introspection
	clientSecrets *haxmap.Map[string, string]
}

func (a *KeycloakConnect) GetClientSecret(clientID string) (string, error) {
	if a.clientSecrets == nil {
		return "", fmt.Errorf("client secrets map is not initialized")
	}

	secret, ok := a.clientSecrets.Get(clientID)
	if !ok {
		return "", fmt.Errorf("client secret not found")
	}

	return secret, nil
}

func (a *KeycloakConnect) SetClientSecret(clientID string, secret string) {
	if a.clientSecrets == nil {
		return
	}
	a.clientSecrets.Set(clientID, secret)
}

func (a *KeycloakConnect) AddHandlers(mux *http.ServeMux) {
	mux.HandleFunc("/", a.handleIndex)
	mux.HandleFunc("/login/", a.handleLogin)
	mux.HandleFunc("/callback", a.handleCallback)
}

func (a *KeycloakConnect) Stop() {
	// a.cancelFunc()
}

type IntrospectTokenResult struct {
	Active            bool   `json:"active"`
	Username          string `json:"username"`
	PreferredUsername string `json:"preferred_username"`
	Email             string `json:"email"`
	// Tenant            string `json:"tenant"`
	// TenantRealm       string `json:"tenant_realm"`
	// EmailVerified   bool   `json:"email_verified"`
}

// IntrospectToken validates a token with Keycloak server
func (conn *KeycloakConnect) IntrospectTokenWithRealm(accessToken string, realm string, clientId string, clientSecret string) (valid bool, result *IntrospectTokenResult, rawjson string, err error) {
	// Build the introspect URL
	if conn == nil {
		return false, nil, "", fmt.Errorf("KeycloakConnect is nil - connection not established?")
	}
	introspectURL := fmt.Sprintf("%s/realms/%s%s", conn.issuer, realm, TOKEN_INTROSPECT_PATH)

	formData := map[string]string{
		"client_id":     clientId,
		"client_secret": clientSecret,
		"token":         accessToken,
	}

	req, client, err := conn.reqFactory.NewRequestWithForm(context.Background(), "POST", introspectURL, formData)
	if err != nil {
		return false, nil, "", err
	}

	resp, err := client.Do(req)
	if err != nil {
		return false, nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()

	// Check HTTP status code first
	if resp.StatusCode != http.StatusOK {
		var errorResult struct {
			Error            string `json:"error"`
			ErrorDescription string `json:"error_description"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&errorResult); err != nil {
			return false, nil, "", fmt.Errorf("HTTP %d: failed to decode error response: %v", resp.StatusCode, err)
		}
		return false, nil, "", fmt.Errorf("HTTP %d: %s - %s", resp.StatusCode, errorResult.Error, errorResult.ErrorDescription)
	}

	var resultval IntrospectTokenResult
	// var rawjson string
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return false, nil, "", fmt.Errorf("HTTP %d: failed to read response body: %v", resp.StatusCode, err)
	}

	if err := json.NewDecoder(bytes.NewReader(body)).Decode(&resultval); err != nil {
		return false, nil, string(body), fmt.Errorf("HTTP %d: failed to decode response: %v", resp.StatusCode, err)
	}

	log.VDebugf(2, "IntrospectTokenResult: %s", string(body))

	return resultval.Active, &resultval, string(body), nil
}

// IntrospectToken validates a token with Keycloak server
func (conn *KeycloakConnect) IntrospectToken(accessToken string) (valid bool, result *IntrospectTokenResult, rawjson string, err error) {
	// Build the introspect URL
	if conn == nil {
		return false, nil, "", fmt.Errorf("KeycloakConnect is nil - connection not established?")
	}
	introspectURL := fmt.Sprintf("%s/realms/%s%s", conn.issuer, conn.Realm, TOKEN_INTROSPECT_PATH)

	formData := map[string]string{
		"client_id":     conn.ClientID,
		"client_secret": conn.ClientSecret,
		"token":         accessToken,
	}

	req, client, err := conn.reqFactory.NewRequestWithForm(context.Background(), "POST", introspectURL, formData)
	if err != nil {
		return false, nil, "", err
	}

	resp, err := client.Do(req)
	if err != nil {
		return false, nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()

	// Check HTTP status code first
	if resp.StatusCode != http.StatusOK {
		var errorResult struct {
			Error            string `json:"error"`
			ErrorDescription string `json:"error_description"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&errorResult); err != nil {
			return false, nil, "", fmt.Errorf("HTTP %d: failed to decode error response: %v", resp.StatusCode, err)
		}
		return false, nil, "", fmt.Errorf("HTTP %d: %s - %s", resp.StatusCode, errorResult.Error, errorResult.ErrorDescription)
	}

	var resultval IntrospectTokenResult
	// var rawjson string
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return false, nil, "", fmt.Errorf("HTTP %d: failed to read response body: %v", resp.StatusCode, err)
	}

	if err := json.NewDecoder(bytes.NewReader(body)).Decode(&resultval); err != nil {

		return false, nil, string(body), fmt.Errorf("HTTP %d: failed to decode response: %v", resp.StatusCode, err)
	}

	log.VDebugf(2, "IntrospectTokenResult: %s", string(body))

	return resultval.Active, &resultval, string(body), nil
}

// GetClientCredentialsToken gets a token using client credentials flow
func (conn *KeycloakConnect) GetClientCredentialsToken() (string, error) {
	tokenURL := fmt.Sprintf("%s/realms/%s%s", conn.issuer, conn.Realm, TOKEN_PATH)

	formData := map[string]string{
		"grant_type":    "client_credentials",
		"client_id":     conn.ClientID,
		"client_secret": conn.ClientSecret,
	}

	req, client, err := conn.reqFactory.NewRequestWithForm(context.Background(), "POST", tokenURL, formData)
	if err != nil {
		return "", err
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()

	var result struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
		ErrorDesc   string `json:"error_description"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("HTTP %d: failed to decode response: %v", resp.StatusCode, err)
	}

	// Check for OAuth2 error in response
	if result.Error != "" {
		return "", fmt.Errorf("HTTP %d: %s - %s", resp.StatusCode, result.Error, result.ErrorDesc)
	}

	// Check HTTP status code
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d: unexpected status code", resp.StatusCode)
	}

	if result.AccessToken == "" {
		return "", fmt.Errorf("HTTP %d: no access token in response", resp.StatusCode)
	}

	return result.AccessToken, nil
}

func (conn *KeycloakConnect) getProvider() (err error) {
	var timeoutctx context.Context
	timeoutctx, conn.cancelFunc = context.WithTimeout(context.Background(), conn.fopts.Timeout)
	ctx := oidc.ClientContext(timeoutctx, conn.Client)

	// For Keycloak, issuer includes the realm path
	realmIssuer := fmt.Sprintf("%s/realms/%s", conn.issuer, conn.Realm)
	conn.provider, err = oidc.NewProvider(ctx, realmIssuer)
	if err != nil {
		conn.provider = nil
		return err
	}

	var s struct {
		ScopesSupported []string `json:"scopes_supported"`
	}
	if err := conn.provider.Claims(&s); err != nil {
		return fmt.Errorf("failed to parse provider scopes_supported: %v", err)
	}

	if len(s.ScopesSupported) == 0 {
		conn.offlineAsScope = true
	} else {
		conn.offlineAsScope = func() bool {
			for _, scope := range s.ScopesSupported {
				if scope == oidc.ScopeOfflineAccess {
					return true
				}
			}
			return false
		}()
	}

	conn.verifier = conn.provider.Verifier(&oidc.Config{ClientID: conn.ClientID})
	return nil
}

func (conn *KeycloakConnect) sendOrDropError(err error) {
	select {
	case conn.errorchan <- err:
	default:
		log.Errorf("KeycloakConnect: error channel full, dropping error: %+v", err)
	}
}

// internal runner which connects to Keycloak to construct an oidc Provider
// if it fails it continue to retry. On command it can also retry.
func (conn *KeycloakConnect) runKeycloakGetProvider() {
	if conn.Realm == "" {
		log.Infof("KeycloakConnect: Realm is empty. Not connecting to Keycloak. Password logins not supported.")
		return
	}
	err := conn.getProvider()
	if err != nil {
		log.Errorf("KeycloakConnect: %+v", err)
		// make this non-blocking
		conn.sendOrDropError(err)
	}
	// make a timer
	timer := time.NewTicker(conn.retryInterval)
	defer timer.Stop()
	for {
		select {
		// also wait on timer. in timer loop check to see if Keycloak has connected
		case <-timer.C:
			if conn.provider == nil {
				err := conn.getProvider()
				if err != nil {
					log.Errorf("KeycloakConnect: %+v", err)
					// make this non-blocking
					conn.sendOrDropError(err)
				}
				log.Debugf("KeycloakConnect: done retrying to connect to Keycloak")
			}
		case cmd := <-conn.controlCh:
			switch cmd {
			case GET_PROVIDER:
				err := conn.getProvider()
				if err != nil {
					log.Errorf("KeycloakConnect: %+v", err)
					// make this non-blocking
					conn.sendOrDropError(err)
				}
			case SHUTDOWN_CONN:
				return
			}
		}
	}
}

// NewKeycloakConnectionPw creates a new Keycloak connection using password grant flow
func NewKeycloakConnectionPw(clientID, clientSecret, issuer, realm string, opts ...KeycloakConnectOpts) (*KeycloakConnect, error) {
	log := log.GetSubLogger(fmt.Sprintf("KeycloakConnect[%s]", clientID))
	ret := &KeycloakConnect{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		//		RedirectURI:   redirectURI,
		Realm:         realm,
		controlCh:     make(chan int, 1),
		errorchan:     make(chan error, 10),
		eventchan:     make(chan *KeycloakConnectEvent, 100),
		Client:        http.DefaultClient,
		logger:        log,
		issuer:        issuer,
		retryInterval: 5 * time.Second,
		clientSecrets: haxmap.New[string, string](),
	}
	var err error
	ret.fopts = MergeOpts(opts)

	if ret.fopts.RootCAFile != "" {
		ret.Client, err = requtils.HttpClientForRootCAs(ret.fopts.RootCAFile, int(ret.fopts.Timeout.Seconds()))
		if err != nil {
			return nil, fmt.Errorf("error creating http client: %s", err.Error())
		} else {
			log.Debugf("Using custom http client with root CA file: %s", ret.fopts.RootCAFile)
		}
	} else {
		ret.Client.Transport = http.DefaultTransport
	}

	if ret.fopts.UseClient != nil {
		ret.Client = ret.fopts.UseClient
	}

	if ret.fopts.Debuglevel > 1 {
		ret.Client.Transport = requtils.CreateDebugTransport(ret.Client.Transport, false)
	}

	// Initialize request factory with same options as client
	reqFactoryOpts := []requtils.MyriReqOpts{
		requtils.OptionTimeout(ret.fopts.Timeout),
		requtils.OptionDebuglevel(ret.fopts.Debuglevel),
	}
	if ret.fopts.RootCAFile != "" {
		reqFactoryOpts = append(reqFactoryOpts, requtils.OptionServerCertPath(ret.fopts.RootCAFile))
	}
	ret.reqFactory, err = requtils.NewReqFactory(reqFactoryOpts...)
	if err != nil {
		return nil, fmt.Errorf("error creating request factory: %s", err.Error())
	}

	go ret.runKeycloakGetProvider()

	return ret, nil
}

func (a *KeycloakConnect) handleIndex(w http.ResponseWriter, r *http.Request) {
	renderIndex(w)
}

func (a *KeycloakConnect) oauth2Config(scopes []string) *oauth2.Config {
	return &oauth2.Config{
		ClientID:     a.ClientID,
		ClientSecret: a.ClientSecret,
		Endpoint:     a.provider.Endpoint(),
		Scopes:       scopes,
		RedirectURL:  a.RedirectURI,
	}
}

func (a *KeycloakConnect) handleLogin(w http.ResponseWriter, r *http.Request) {
	var scopes []string
	if extraScopes := r.FormValue("extra_scopes"); extraScopes != "" {
		scopes = strings.Split(extraScopes, " ")
	}
	var clients []string
	if crossClients := r.FormValue("cross_client"); crossClients != "" {
		clients = strings.Split(crossClients, " ")
	}
	for _, client := range clients {
		scopes = append(scopes, "audience:server:client_id:"+client)
	}
	connectorID := ""
	if id := r.FormValue("connector_id"); id != "" {
		connectorID = id
	}

	authCodeURL := ""
	scopes = append(scopes, "openid", "profile", "email")
	if r.FormValue("offline_access") != "yes" {
		authCodeURL = a.oauth2Config(scopes).AuthCodeURL(authCodeState)
	} else if a.offlineAsScope {
		scopes = append(scopes, "offline_access")
		authCodeURL = a.oauth2Config(scopes).AuthCodeURL(authCodeState)
	} else {
		authCodeURL = a.oauth2Config(scopes).AuthCodeURL(authCodeState, oauth2.AccessTypeOffline)
	}
	if connectorID != "" {
		authCodeURL = authCodeURL + "&connector_id=" + connectorID
	}

	http.Redirect(w, r, authCodeURL, http.StatusSeeOther)
}

func (a *KeycloakConnect) handleCallback(w http.ResponseWriter, r *http.Request) {
	var (
		err   error
		token *oauth2.Token
	)

	ctx := oidc.ClientContext(r.Context(), a.Client)
	oauth2Config := a.oauth2Config(nil)
	switch r.Method {
	case http.MethodGet:
		// Authorization redirect callback from OAuth2 auth flow.
		if errMsg := r.FormValue("error"); errMsg != "" {
			http.Error(w, errMsg+": "+r.FormValue("error_description"), http.StatusBadRequest)
			return
		}
		code := r.FormValue("code")
		if code == "" {
			http.Error(w, fmt.Sprintf("no code in request: %q", r.Form), http.StatusBadRequest)
			return
		}
		if state := r.FormValue("state"); state != authCodeState {
			http.Error(w, fmt.Sprintf("expected state %q got %q", authCodeState, state), http.StatusBadRequest)
			return
		}
		token, err = oauth2Config.Exchange(ctx, code)
	case http.MethodPost:
		// Form request from frontend to refresh a token.
		refresh := r.FormValue("refresh_token")
		if refresh == "" {
			http.Error(w, fmt.Sprintf("no refresh_token in request: %q", r.Form), http.StatusBadRequest)
			return
		}
		t := &oauth2.Token{
			RefreshToken: refresh,
			Expiry:       time.Now().Add(-time.Hour),
		}
		token, err = oauth2Config.TokenSource(ctx, t).Token()
	default:
		http.Error(w, fmt.Sprintf("method not implemented: %s", r.Method), http.StatusBadRequest)
		return
	}

	if err != nil {
		http.Error(w, fmt.Sprintf("failed to get token: %v", err), http.StatusInternalServerError)
		return
	}

	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok {
		http.Error(w, "no id_token in token response", http.StatusInternalServerError)
		return
	}

	idToken, err := a.verifier.Verify(r.Context(), rawIDToken)
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to verify ID token: %v", err), http.StatusInternalServerError)
		return
	}

	accessToken, ok := token.Extra("access_token").(string)
	if !ok {
		http.Error(w, "no access_token in token response", http.StatusInternalServerError)
		return
	}

	var claims json.RawMessage
	if err := idToken.Claims(&claims); err != nil {
		http.Error(w, fmt.Sprintf("error decoding ID token claims: %v", err), http.StatusInternalServerError)
		return
	}

	buff := new(bytes.Buffer)
	if err := json.Indent(buff, []byte(claims), "", "  "); err != nil {
		http.Error(w, fmt.Sprintf("error indenting ID token claims: %v", err), http.StatusInternalServerError)
		return
	}

	// Print message and store in etcd
	fmt.Println("Storing ID token claims in etcd")

	//	storeInEtcd(string(claims))
	a.eventchan <- &KeycloakConnectEvent{EventType: EVENT_NEW_CLAIMS, claims: claims}

	renderToken(w, a.RedirectURI, rawIDToken, accessToken, token.RefreshToken, buff.String())
}

func renderIndex(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html")
	_, _ = fmt.Fprintf(w, `
<html>
	<head>
		<title>Example App</title>
	</head>
	<body>
		<h1>Example App</h1>
		<a href="/login">Log in</a>
	</body>
</html>`)
}

func renderToken(w http.ResponseWriter, redirectURI, idToken, accessToken, refreshToken, claims string) {
	w.Header().Set("Content-Type", "text/html")
	_, _ = fmt.Fprintf(w, `
<html>
	<head>
		<title>Tokens</title>
	</head>
	<body>
		<h1>Tokens</h1>
		<p>ID Token: %s</p>
		<p>Access Token: %s</p>
		<p>Refresh Token: %s</p>
		<h2>Claims</h2>
		<pre>%s</pre>
		<form action="%s" method="post">
			<input type="hidden" name="refresh_token" value="%s">
			<input type="submit" value="Refresh">
		</form>
	</body>
</html>`, idToken, accessToken, refreshToken, claims, redirectURI, refreshToken)
}
