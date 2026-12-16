// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package main

import (
	"fmt"
	"os"

	myriapp "github.com/myriplane/cmd/myriplane/app"
	"github.com/myriplane/cmd/myriplane/commands"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"go.izuma.io/conftagz"

	"github.com/myriplane/config"
	"github.com/myriplane/log"
)

var Version string
var BuildTime string

// type app struct {
// 	//	clientID     string
// 	//	clientSecret string
// 	redirectURI string

// 	verifier *oidc.IDTokenVerifier
// 	provider *oidc.Provider

// 	offlineAsScope bool

// 	client *http.Client
// }

// func httpClientForRootCAs(rootCAs string) (*http.Client, error) {
// 	tlsConfig := tls.Config{RootCAs: x509.NewCertPool()}
// 	rootCABytes, err := os.ReadFile(rootCAs)
// 	if err != nil {
// 		return nil, fmt.Errorf("failed to read root-ca: %v", err)
// 	}
// 	if !tlsConfig.RootCAs.AppendCertsFromPEM(rootCABytes) {
// 		return nil, fmt.Errorf("no certs found in root CA file %q", rootCAs)
// 	}
// 	return &http.Client{
// 		Transport: &http.Transport{
// 			TLSClientConfig: &tlsConfig,
// 			Proxy:           http.ProxyFromEnvironment,
// 			Dial: (&net.Dialer{
// 				Timeout:   30 * time.Second,
// 				KeepAlive: 30 * time.Second,
// 			}).Dial,
// 			TLSHandshakeTimeout:   10 * time.Second,
// 			ExpectContinueTimeout: 1 * time.Second,
// 		},
// 	}, nil
// }

// type debugTransport struct {
// 	t http.RoundTripper
// }

// func (d debugTransport) RoundTrip(req *http.Request) (*http.Response, error) {
// 	reqDump, err := httputil.DumpRequest(req, true)
// 	if err != nil {
// 		return nil, err
// 	}
// 	log.Debugf("%s", reqDump)

// 	resp, err := d.t.RoundTrip(req)
// 	if err != nil {
// 		return nil, err
// 	}

// 	respDump, err := httputil.DumpResponse(resp, true)
// 	if err != nil {
// 		resp.Body.Close()
// 		return nil, err
// 	}
// 	log.Debugf("%s", respDump)
// 	return resp, nil
// }

// // test

// var etcdcli *etcdv3.Client

func main() {
	logmain := log.GetSubLogger("main")
	myriapp.SetVersion(Version)
	myriapp.SetBuildTime(BuildTime)
	// var (
	// 	conffiles config.ConfigFiles
	// )

	var getVersion bool

	// var (
	// 	a         app
	// 	issuerURL string
	// 	listen    string
	// 	tlsCert   string
	// 	tlsKey    string
	// 	rootCAs   string
	// 	debug     bool
	// )
	rootCmd := &cobra.Command{
		Use:   "app",
		Short: "Myriplane. A control plane for control planes.",
		RunE: func(cmd *cobra.Command, args []string) error {
			if getVersion {
				fmt.Printf("Version: %s\n", Version)
				fmt.Printf("Build time: %s\n", BuildTime)
				fmt.Printf("myriplane lib: %s\n", config.Version)
			}
			return nil
		},
	}
	///
	runCmd := &cobra.Command{
		Use:   "run",
		Short: "run myriplane - will stay in foreground.",
		RunE:  commands.RunCmd,
	}

	initCmd := &cobra.Command{
		Use:   "init",
		Short: "initialize myriplane config",
		RunE:  commands.InitCmd,
	}
	updateRootHashCmd := &cobra.Command{
		Use:   "update-root-hash",
		Short: "Update the root user hash in the config file. Password can also come from NEW_PW_MYRIPLANE env var.",
		RunE:  commands.UpdateRootHashCmd,
	}
	showLogTagsCmd := &cobra.Command{
		Use:   "show-log-tags",
		Short: "Show all log tags",
		RunE:  commands.CmdShowLogTags,
	}

	versionCmd := &cobra.Command{
		Use:   "version",
		Short: "Dumps version and build",
		RunE: func(cmd *cobra.Command, args []string) error {
			return commands.CmdVersion(cmd, Version, BuildTime, args)
		},
	}
	genMyriagentConfigMapCmd := &cobra.Command{
		Use:   "gen-myriagent-configmap",
		Short: "Generate a ConfigMap for myriagent deployment",
		RunE:  commands.GenMyriagentConfigMapCmd,
	}
	genMyriagentConfigCmd := &cobra.Command{
		Use:   "gen-myriagent-config",
		Short: "Generate a config file for myriagent",
		RunE:  commands.GenMyriagentConfigCmd,
	}
	ingestRegistryCmd := &cobra.Command{
		Use:   "ingest-registry",
		Short: "Ingest Docker tar archive into registry filesystem storage",
		RunE:  commands.IngestRegistryCmd,
	}
	// Add flags for ingest-registry command
	ingestRegistryCmd.Flags().String("tar", "", "Path to the docker save .tar file")
	ingestRegistryCmd.Flags().String("repo", "", "Repository name for the image (e.g., my-app)")
	ingestRegistryCmd.Flags().String("tag", "", "The unique tag to assign to this image")
	ingestRegistryCmd.Flags().String("data-folder", "", "Directory for registry data (overrides config file)")
	_ = ingestRegistryCmd.MarkFlagRequired("tar")
	_ = ingestRegistryCmd.MarkFlagRequired("repo")
	_ = ingestRegistryCmd.MarkFlagRequired("tag")

	genCredsRegistryCmd := &cobra.Command{
		Use:   "gen-creds-registry",
		Short: "Generate credentials for registry image access",
		RunE:  commands.GenCredsRegistryCmd,
	}
	// Add flags for gen-creds-registry command
	genCredsRegistryCmd.Flags().String("regpath", "", "Repository path with tag (e.g., my-app:v1.0.0)")
	genCredsRegistryCmd.Flags().String("authuser", "", "User ID for authentication")
	genCredsRegistryCmd.Flags().String("clusterid", "", "Cluster ID for authentication")
	genCredsRegistryCmd.Flags().Int("expire-days", 365, "Number of days until credentials expire")
	genCredsRegistryCmd.Flags().Bool("allowupload", false, "Allow these credentials to upload images to the registry")
	genCredsRegistryCmd.Flags().Bool("allowoverwrite", false, "Allow these credentials to overwrite existing images")
	genCredsRegistryCmd.Flags().Bool("allow-delete", false, "Allow these credentials to delete images from the registry")
	genCredsRegistryCmd.Flags().Bool("allow-super-delete", false, "Allow these credentials to delete any images from the registry")

	queryRegistryCmd := &cobra.Command{
		Use:   "query-registry",
		Short: "Query registry artifacts by cluster or user ID",
		RunE:  commands.QueryRegistryCmd,
	}
	// Add flags for query-registry command
	queryRegistryCmd.Flags().String("authuser", "", "User ID to query")
	queryRegistryCmd.Flags().String("clusterid", "", "Cluster ID to query")

	rootCmd.PersistentFlags().BoolVar(&getVersion, "version", false, "Get version of myriplane.")
	initCmd.PersistentFlags().Bool("hash-from-stdin", false, "Read the root user hash from stdin")
	conftagz.RegisterCobraCmd("root", rootCmd)
	conftagz.RegisterCobraCmd("run", runCmd)
	conftagz.RegisterCobraCmd("init", initCmd)
	conftagz.RegisterCobraCmd("version", versionCmd)
	conftagz.RegisterCobraCmd("show-log-tags", showLogTagsCmd)
	conftagz.RegisterCobraCmd("update-root-hash", updateRootHashCmd)
	conftagz.RegisterCobraCmd("gen-myriagent-configmap", genMyriagentConfigMapCmd)
	conftagz.RegisterCobraCmd("gen-myriagent-config", genMyriagentConfigCmd)
	conftagz.RegisterCobraCmd("ingest-registry", ingestRegistryCmd)
	conftagz.RegisterCobraCmd("gen-creds-registry", genCredsRegistryCmd)
	conftagz.RegisterCobraCmd("query-registry", queryRegistryCmd)
	err := config.PreProcess()
	if err != nil {
		log.Fatalf("Unexpected error on config.PreProcess(): %v", err)
		os.Exit(2)
	}
	err = config.PreProcessConfigFiles()
	if err != nil {
		if pflag.ErrHelp == err {
			_ = rootCmd.Help()
			os.Exit(0)
		}
		log.Fatalf("Unexpected error on config.PreProcessConfigFiles(): %v", err)
		os.Exit(2)
	}
	err = config.PreProcessServerRunOpts()
	if err != nil {
		if pflag.ErrHelp == err {
			_ = rootCmd.Help()
			os.Exit(0)
		}
		log.Fatalf("Unexpected error on config.PreProcessServerRunOpts(): %v", err)
		os.Exit(2)
	}
	rootCmd.AddCommand(versionCmd)
	rootCmd.AddCommand(runCmd)
	rootCmd.AddCommand(initCmd)
	rootCmd.AddCommand(updateRootHashCmd)
	rootCmd.AddCommand(showLogTagsCmd)
	rootCmd.AddCommand(genMyriagentConfigMapCmd)
	rootCmd.AddCommand(genMyriagentConfigCmd)
	rootCmd.AddCommand(ingestRegistryCmd)
	rootCmd.AddCommand(genCredsRegistryCmd)
	rootCmd.AddCommand(queryRegistryCmd)

	// err = conftagz.PreProcessCobraFlags(&conffiles, nil)
	// if err != nil {
	// 	if pflag.ErrHelp == err {
	// 		rootCmd.Help()
	// 		os.Exit(0)
	// 	}
	// 	log.Fatalf("Unexpected error on PreProcessCobraFlags(conffiles): %v", err)
	// 	os.Exit(2)
	// }
	_ = rootCmd.ParseFlags(os.Args)
	// if err != nil {
	// 	if pflag.ErrHelp == err {
	// 		log.Infof("Help requested")
	// 		rootCmd.Help()
	// 		os.Exit(0)
	// 	}
	// 	log.Fatalf("Unexpected error on ParseFlags(os.Args): %v", err)
	// 	os.Exit(2)
	// }
	_ = versionCmd.ParseFlags(os.Args)
	_ = runCmd.ParseFlags(os.Args)
	_ = initCmd.ParseFlags(os.Args)
	_ = updateRootHashCmd.ParseFlags(os.Args)
	_ = showLogTagsCmd.ParseFlags(os.Args)
	_ = genMyriagentConfigMapCmd.ParseFlags(os.Args)
	_ = genMyriagentConfigCmd.ParseFlags(os.Args)
	_ = ingestRegistryCmd.ParseFlags(os.Args)
	_ = genCredsRegistryCmd.ParseFlags(os.Args)
	_ = queryRegistryCmd.ParseFlags(os.Args)
	// if err != nil {
	// 	if pflag.ErrHelp == err {
	// 		rootCmd.Help()
	// 		os.Exit(0)
	// 	}
	// 	log.Fatalf("Unexpected error on init - parseFlags: %v", err)
	// 	os.Exit(2)
	// }

	// err = conftagz.Process(nil, &conffiles)
	// if err != nil {
	// 	logmain.Errorf("Conf path error: %v\n", err)
	// 	os.Exit(2)
	// }

	err = rootCmd.Execute()

	if err != nil {
		logmain.Errorf("Error with c.Execute(): %v", err)
	}

}

// func (a *app) handleIndex(w http.ResponseWriter, r *http.Request) {
// 	renderIndex(w)
// }

// func (a *app) oauth2Config(scopes []string) *oauth2.Config {
// 	return &oauth2.Config{
// 		//		ClientID:     a.clientID,
// 		ClientID: config.GetConfig().ClientID,
// 		//		ClientSecret: a.clientSecret,
// 		ClientSecret: config.GetConfig().ClientSecret,
// 		Endpoint:     a.provider.Endpoint(),
// 		Scopes:       scopes,
// 		RedirectURL:  config.GetConfig().RedirectURI,
// 	}
// }

// const exampleAppState = "I wish to wash my irish wristwatch"

// func (a *app) handleLogin(w http.ResponseWriter, r *http.Request) {
// 	var scopes []string
// 	if extraScopes := r.FormValue("extra_scopes"); extraScopes != "" {
// 		scopes = strings.Split(extraScopes, " ")
// 	}
// 	var clients []string
// 	if crossClients := r.FormValue("cross_client"); crossClients != "" {
// 		clients = strings.Split(crossClients, " ")
// 	}
// 	for _, client := range clients {
// 		scopes = append(scopes, "audience:server:client_id:"+client)
// 	}
// 	connectorID := ""
// 	if id := r.FormValue("connector_id"); id != "" {
// 		connectorID = id
// 	}

// 	authCodeURL := ""
// 	scopes = append(scopes, "openid", "profile", "email")
// 	if r.FormValue("offline_access") != "yes" {
// 		authCodeURL = a.oauth2Config(scopes).AuthCodeURL(exampleAppState)
// 	} else if a.offlineAsScope {
// 		scopes = append(scopes, "offline_access")
// 		authCodeURL = a.oauth2Config(scopes).AuthCodeURL(exampleAppState)
// 	} else {
// 		authCodeURL = a.oauth2Config(scopes).AuthCodeURL(exampleAppState, oauth2.AccessTypeOffline)
// 	}
// 	if connectorID != "" {
// 		authCodeURL = authCodeURL + "&connector_id=" + connectorID
// 	}

// 	http.Redirect(w, r, authCodeURL, http.StatusSeeOther)
// }

// func (a *app) handleCallback(w http.ResponseWriter, r *http.Request) {
// 	var (
// 		err   error
// 		token *oauth2.Token
// 	)

// 	ctx := oidc.ClientContext(r.Context(), a.client)
// 	oauth2Config := a.oauth2Config(nil)
// 	switch r.Method {
// 	case http.MethodGet:
// 		// Authorization redirect callback from OAuth2 auth flow.
// 		if errMsg := r.FormValue("error"); errMsg != "" {
// 			http.Error(w, errMsg+": "+r.FormValue("error_description"), http.StatusBadRequest)
// 			return
// 		}
// 		code := r.FormValue("code")
// 		if code == "" {
// 			http.Error(w, fmt.Sprintf("no code in request: %q", r.Form), http.StatusBadRequest)
// 			return
// 		}
// 		if state := r.FormValue("state"); state != exampleAppState {
// 			http.Error(w, fmt.Sprintf("expected state %q got %q", exampleAppState, state), http.StatusBadRequest)
// 			return
// 		}
// 		token, err = oauth2Config.Exchange(ctx, code)
// 	case http.MethodPost:
// 		// Form request from frontend to refresh a token.
// 		refresh := r.FormValue("refresh_token")
// 		if refresh == "" {
// 			http.Error(w, fmt.Sprintf("no refresh_token in request: %q", r.Form), http.StatusBadRequest)
// 			return
// 		}
// 		t := &oauth2.Token{
// 			RefreshToken: refresh,
// 			Expiry:       time.Now().Add(-time.Hour),
// 		}
// 		token, err = oauth2Config.TokenSource(ctx, t).Token()
// 	default:
// 		http.Error(w, fmt.Sprintf("method not implemented: %s", r.Method), http.StatusBadRequest)
// 		return
// 	}

// 	if err != nil {
// 		http.Error(w, fmt.Sprintf("failed to get token: %v", err), http.StatusInternalServerError)
// 		return
// 	}

// 	rawIDToken, ok := token.Extra("id_token").(string)
// 	if !ok {
// 		http.Error(w, "no id_token in token response", http.StatusInternalServerError)
// 		return
// 	}

// 	idToken, err := a.verifier.Verify(r.Context(), rawIDToken)
// 	if err != nil {
// 		http.Error(w, fmt.Sprintf("failed to verify ID token: %v", err), http.StatusInternalServerError)
// 		return
// 	}

// 	accessToken, ok := token.Extra("access_token").(string)
// 	if !ok {
// 		http.Error(w, "no access_token in token response", http.StatusInternalServerError)
// 		return
// 	}

// 	var claims json.RawMessage
// 	if err := idToken.Claims(&claims); err != nil {
// 		http.Error(w, fmt.Sprintf("error decoding ID token claims: %v", err), http.StatusInternalServerError)
// 		return
// 	}

// 	buff := new(bytes.Buffer)
// 	if err := json.Indent(buff, []byte(claims), "", "  "); err != nil {
// 		http.Error(w, fmt.Sprintf("error indenting ID token claims: %v", err), http.StatusInternalServerError)
// 		return
// 	}

// 	// Print message and store in etcd
// 	fmt.Println("Storing ID token claims in etcd")
// 	err = storeInEtcd(string(claims))
// 	if err != nil {
// 		http.Error(w, fmt.Sprintf("error storing to Etcd: %v", err), http.StatusInternalServerError)
// 	}
// 	renderToken(w, a.redirectURI, rawIDToken, accessToken, token.RefreshToken, buff.String())
// }

// func storeInEtcd(value string) (err error) {
// 	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
// 	defer cancel()

// 	key := "id_token_claims"
// 	_, err = etcdcli.Put(ctx, key, value)
// 	if err != nil {
// 		log.Errorf("failed to store key-value pair in etcd: %v", err)
// 	} else {
// 		fmt.Printf("Successfully stored key-value pair: %s = %s\n", key, value)
// 	}
// 	return
// }

// func initEtcdClient() {
// 	//	caCert, err := os.ReadFile("/path/to/etcd-dev-etc/ca.crt")
// 	caCert, err := os.ReadFile(config.GetConfig().Etcd.CA)
// 	if err != nil {
// 		log.Fatalf("failed to read CA certificate '%s': %v", config.GetConfig().Etcd.CA, err)
// 	}
// 	caCertPool := x509.NewCertPool()
// 	caCertPool.AppendCertsFromPEM(caCert)

// 	// cert, err := tls.LoadX509KeyPair("/path/to/etcd-dev-etc/client.crt", "/path/to/etcd-dev-etc/client.key")
// 	cert, err := tls.LoadX509KeyPair(config.GetConfig().Etcd.TLSCert, config.GetConfig().Etcd.TLSKey)
// 	if err != nil {
// 		log.Fatalf("failed to load client certificate: %v", err)
// 	}

// 	tlsConfig := &tls.Config{
// 		Certificates: []tls.Certificate{cert},
// 		RootCAs:      caCertPool,
// 	}

// 	etcdConfig := etcdv3.Config{
// 		//		Endpoints:   []string{"https://etcd0:2379", "https://etcd1:2379", "https://etcd2:2379"},
// 		DialTimeout: 5 * time.Second,
// 		TLS:         tlsConfig,
// 	}

// 	etcdConfig.Endpoints = make([]string, len(config.GetConfig().Etcd.Endpoints))
// 	copy(etcdConfig.Endpoints, config.GetConfig().Etcd.Endpoints)

// 	etcdcli, err = etcdv3.New(etcdConfig)
// 	if err != nil {
// 		log.Fatalf("failed to connect to etcd: %v", err)
// 	} else {
// 		log.Infof("Successfully created etcd client")
// 	}
// }

// func renderIndex(w http.ResponseWriter) {
// 	w.Header().Set("Content-Type", "text/html")
// 	fmt.Fprintf(w, `
// <html>
// 	<head>
// 		<title>Example App</title>
// 	</head>
// 	<body>
// 		<h1>Example App</h1>
// 		<a href="/login">Log in</a>
// 	</body>
// </html>`)
// }

// func renderToken(w http.ResponseWriter, redirectURI, idToken, accessToken, refreshToken, claims string) {
// 	w.Header().Set("Content-Type", "text/html")
// 	fmt.Fprintf(w, `
// <html>
// 	<head>
// 		<title>Tokens</title>
// 	</head>
// 	<body>
// 		<h1>Tokens</h1>
// 		<p>ID Token: %s</p>
// 		<p>Access Token: %s</p>
// 		<p>Refresh Token: %s</p>
// 		<h2>Claims</h2>
// 		<pre>%s</pre>
// 		<form action="%s" method="post">
// 			<input type="hidden" name="refresh_token" value="%s">
// 			<input type="submit" value="Refresh">
// 		</form>
// 	</body>
// </html>`, idToken, accessToken, refreshToken, claims, redirectURI, refreshToken)
// }
