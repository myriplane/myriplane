// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package dexconnect

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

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

type DexConnectOpts struct {
	Timeout time.Duration
	// InsecureSkipVerify bool
	Debuglevel int
	RootCAFile string
	UseClient  *http.Client
}

func OptionRootCAFile(rootCAFile string) DexConnectOpts {
	return DexConnectOpts{RootCAFile: rootCAFile}
}

// func OptionInsecureSkipVerify() DexConnectOpts {
// 	return DexConnectOpts{InsecureSkipVerify: true}
// }

func OptionDebuglevel(debuglevel int) DexConnectOpts {
	return DexConnectOpts{Debuglevel: debuglevel}
}

func OptionTimeout(timeout time.Duration) DexConnectOpts {
	return DexConnectOpts{Timeout: timeout}
}

func OptionUseClient(client *http.Client) DexConnectOpts {
	return DexConnectOpts{UseClient: client}
}

func DefaultOpts() DexConnectOpts {
	return DexConnectOpts{Timeout: DEFAULT_TIMEOUT}
}

func MergeOpts(opts []DexConnectOpts) DexConnectOpts {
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

type DexConnectEvent struct {
	EventType string
	claims    json.RawMessage
}

type DexConnect struct {
	ClientID     string
	ClientSecret string
	RedirectURI  string
	// ctx            context.Context // unused
	verifier   *oidc.IDTokenVerifier
	provider   *oidc.Provider
	issuer     string
	cancelFunc context.CancelFunc
	// retryTimer     *time.Timer // unused
	retryInterval  time.Duration
	offlineAsScope bool
	Client         *http.Client
	eventchan      chan *DexConnectEvent
	errorchan      chan error
	controlCh      chan int
	logger         *log.Sublogger
	fopts          DexConnectOpts
}

func (a *DexConnect) AddHandlers(mux *http.ServeMux) {
	mux.HandleFunc("/", a.handleIndex)
	mux.HandleFunc("/login/", a.handleLogin)
	mux.HandleFunc("/callback", a.handleCallback)
}

func (a *DexConnect) Stop() {
	// a.cancelFunc()
}

func (conn *DexConnect) getProvider() (err error) {
	var timeoutctx context.Context
	timeoutctx, conn.cancelFunc = context.WithTimeout(context.Background(), conn.fopts.Timeout)
	ctx := oidc.ClientContext(timeoutctx, conn.Client)
	conn.provider, err = oidc.NewProvider(ctx, conn.issuer)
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

func (conn *DexConnect) sendOrDropError(err error) {
	select {
	case conn.errorchan <- err:
	default:
		log.Errorf("DexConnect: error channel full, dropping error: %+v", err)
	}
}

// internal runner which connects to Dex to construct an oidc Provider
// if it fails it continue to retry. On command it can also retry.
func (conn *DexConnect) runDexGetProvider() {
	err := conn.getProvider()
	if err != nil {
		log.Errorf("DexConnect: %+v", err)
		// make this non-blocking
		conn.sendOrDropError(err)
	}
	// make a timer
	timer := time.NewTicker(conn.retryInterval)
	defer timer.Stop()
	for {
		select {
		// also wait on timer. in timer loop check to see if Dex has connected
		case <-timer.C:
			if conn.provider == nil {
				err := conn.getProvider()
				if err != nil {
					log.Errorf("DexConnect: %+v", err)
					// make this non-blocking
					conn.sendOrDropError(err)
				}
				log.Debugf("DexConnect: done retrying to connect to Dex")
			}
		case cmd := <-conn.controlCh:
			switch cmd {
			case GET_PROVIDER:
				err := conn.getProvider()
				if err != nil {
					log.Errorf("DexConnect: %+v", err)
					// make this non-blocking
					conn.sendOrDropError(err)
				}
			case SHUTDOWN_CONN:
				return
			}
		}
	}
}

func NewDexConnection(clientID, clientSecret, redirectURI, issuer string, opts ...DexConnectOpts) (*DexConnect, error) {
	log := log.GetSubLogger(fmt.Sprintf("DexConnect[%s]", clientID))
	ret := &DexConnect{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RedirectURI:  redirectURI,
		controlCh:    make(chan int, 1),
		errorchan:    make(chan error, 10),
		eventchan:    make(chan *DexConnectEvent, 100),
		// verifier:       verifier,
		// provider:       provider,
		//offlineAsScope: offlineAsScope,
		Client:        http.DefaultClient,
		logger:        log,
		issuer:        issuer,
		retryInterval: 5 * time.Second,
	}
	var err error
	ret.fopts = MergeOpts(opts)
	//	var timeoutctx context.Context

	if ret.fopts.RootCAFile != "" {
		ret.Client, err = requtils.HttpClientForRootCAs(ret.fopts.RootCAFile, int(ret.fopts.Timeout.Seconds()))
		if err != nil {
			return nil, fmt.Errorf("error creating http client: %s", err.Error())
		} else {
			log.Debugf("Using custom http client with root CA file: %s", ret.fopts.RootCAFile)
		}
	} else {
		log.Warnf("Using default http client - INSECURE!!")
		ret.Client.Transport = http.DefaultTransport
	}

	if ret.fopts.UseClient != nil {
		ret.Client = ret.fopts.UseClient
	}

	if ret.fopts.Debuglevel > 1 {
		ret.Client.Transport = requtils.CreateDebugTransport(ret.Client.Transport, false)
	}

	go ret.runDexGetProvider()

	// timeoutctx, ret.cancelFunc = context.WithTimeout(context.Background(), fopts.Timeout)
	// ctx := oidc.ClientContext(timeoutctx, ret.Client)
	// ret.provider, err = oidc.NewProvider(ctx, issuer)
	// if err != nil {
	// 	return nil, err
	// }

	// var s struct {
	// 	ScopesSupported []string `json:"scopes_supported"`
	// }
	// if err := ret.provider.Claims(&s); err != nil {
	// 	return nil, fmt.Errorf("failed to parse provider scopes_supported: %v", err)
	// }

	// if len(s.ScopesSupported) == 0 {
	// 	ret.offlineAsScope = true
	// } else {
	// 	ret.offlineAsScope = func() bool {
	// 		for _, scope := range s.ScopesSupported {
	// 			if scope == oidc.ScopeOfflineAccess {
	// 				return true
	// 			}
	// 		}
	// 		return false
	// 	}()
	// }

	// ret.verifier = ret.provider.Verifier(&oidc.Config{ClientID: clientID})
	return ret, nil
}

func (a *DexConnect) handleIndex(w http.ResponseWriter, r *http.Request) {
	renderIndex(w)
}

func (a *DexConnect) oauth2Config(scopes []string) *oauth2.Config {
	return &oauth2.Config{
		ClientID:     a.ClientID,
		ClientSecret: a.ClientSecret,
		Endpoint:     a.provider.Endpoint(),
		Scopes:       scopes,
		RedirectURL:  a.RedirectURI,
	}
}

func (a *DexConnect) handleLogin(w http.ResponseWriter, r *http.Request) {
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

func (a *DexConnect) handleCallback(w http.ResponseWriter, r *http.Request) {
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
	a.eventchan <- &DexConnectEvent{EventType: EVENT_NEW_CLAIMS, claims: claims}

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
