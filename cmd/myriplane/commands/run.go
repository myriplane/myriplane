// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/myriplane/cmd/myriplane/app"
	"github.com/myriplane/cmd/myriplane/tokens"
	"github.com/myriplane/config"
	"github.com/myriplane/log"
	"github.com/myriplane/pkg/api/v1/auth"
	"github.com/myriplane/pkg/api/v1/cluster"
	"github.com/myriplane/pkg/api/v1/metadeployment"
	objimpl "github.com/myriplane/pkg/api/v1/object"
	"github.com/myriplane/pkg/api/v1/tenant"
	vcimpl "github.com/myriplane/pkg/api/v1/vc"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	tunables "github.com/myriplane/pkg/apitunables/v1"
	clusterctl "github.com/myriplane/pkg/controller/cluster"
	deployctl "github.com/myriplane/pkg/controller/deployment"
	hookctl "github.com/myriplane/pkg/controller/hooks"
	wkflwctl "github.com/myriplane/pkg/controller/workflow"
	"github.com/myriplane/pkg/federation"
	k8stools "github.com/myriplane/pkg/utils/k8stools"
	"github.com/spf13/cobra"

	"github.com/myriplane/pkg/plugin"
	apireq "github.com/myriplane/pkg/queue/apireq"
	"github.com/myriplane/pkg/server/authware"
	authprovider "github.com/myriplane/pkg/server/authware/provider"
	baseprovider "github.com/myriplane/pkg/server/authware/provider/base"
	myrigrpcsrv "github.com/myriplane/pkg/server/grpc"
	myrihttpsrv "github.com/myriplane/pkg/server/http"
	registrysrv "github.com/myriplane/pkg/server/registry"
	staticsrv "github.com/myriplane/pkg/server/static"
	etcdstore "github.com/myriplane/pkg/store/etcd"
)

func RunCmd(cmd *cobra.Command, args []string) error {
	logrun := log.GetSubLogger("run")
	logrun.Debugf("Starting myriplane")
	conffiles, err := config.GetConfigFiles()
	if err != nil {
		logrun.Errorf("Error with config files: %v", err)
		os.Exit(2)
	}
	logrun.Debugf("Config files: %v", conffiles)
	_, err = config.ReadConfig(conffiles.ConfPath, true)
	// config can be accessed with config.GetConfig()
	if err != nil {
		logrun.Errorf("Error with config: %v", err)
		os.Exit(2)
	} else {
		logrun.Debugf("Config loaded: %s", config.GetReadConfigPath())
	}

	conf := config.GetConfig()

	// Load plugins if configured
	if conf.Plugins != nil {
		logrun.Infof("Loading plugins...")
		coordinator := plugin.GetCoordinator()
		if err := coordinator.LoadPlugins(); err != nil {
			logrun.Errorf("failed to load plugins: %v", err)
			// For now, continue even if plugin loading fails
		}
	}

	runopts, err := config.GetServerRunOpts()
	if err != nil {
		logrun.Errorf("Error getting server run options: %v", err)
		//		os.Exit(2)
	}

	if len(args) != 0 {
		return errors.New("surplus arguments provided")
	}
	app.InitApp(conf)
	//	var opts []dexconnect.DexConnectOpts
	var debuglevel int
	err = log.SetLevelByString(conf.LogLevel)
	if err != nil {
		logrun.Errorf("Error setting log level: %v", err)
		os.Exit(2)
	}
	err = log.SetTagFilterFromString(conf.LogTags)
	if err != nil {
		logrun.Errorf("Error setting log tags: %v", err)
		fmt.Printf("Valid tags are: %s\n", log.GetValidTagsCommaSeparated())
		os.Exit(2)
	}
	err = log.SetTagBlockFilterFromString(conf.NoLogTags)
	if err != nil {
		logrun.Errorf("Error setting no-log tags: %v", err)
		fmt.Printf("Valid tags are: %s\n", log.GetValidTagsCommaSeparated())
		os.Exit(2)
	}
	// if conf.LogLevel == "debug" {
	// 	opts = append(opts, dexconnect.OptionDebuglevel(1))
	// }

	// if conf.Debug {
	// 	opts = append(opts, dexconnect.OptionDebuglevel(2))
	// 	debuglevel = 1
	// }

	if conf.Verbose > 0 {
		debuglevel = conf.Verbose
	}

	log.SetDebugVerbosity(debuglevel)
	k8stools.SetFactoryCacheDebugLevel(debuglevel - 1)

	// if conf.IssuerRootCA != "" {
	// 	opts = append(opts, dexconnect.OptionRootCAFile(conf.IssuerRootCA))
	// }

	// if conf.Timeout > 0 {
	// 	opts = append(opts, dexconnect.OptionTimeout(time.Duration(conf.Timeout)*time.Second))
	// }

	// oidconn, err := dexconnect.NewDexConnection(conf.ClientID, conf.ClientSecret, conf.RedirectURI, conf.IssuerURL, opts...)

	// if err != nil {
	// 	logrun.Errorf("failed to create dex connection: %v", err)
	// 	return fmt.Errorf("failed to create dex connection: %v", err)
	// }

	httpopts := make([]myrihttpsrv.HttpServerOpts, 0)

	if conf.TLSCert != "" && conf.TLSKey != "" {
		httpopts = append(httpopts, myrihttpsrv.OptionCertKeyFiles(conf.TLSCert, conf.TLSKey))
	} else {
		logrun.Warnf("INSECURE http server - certFile and keyFile must be provided")
	}
	httpopts = append(httpopts, myrihttpsrv.OptionListenAddr(conf.ListenAddr))
	if conf.Debug {
		httpopts = append(httpopts, myrihttpsrv.OptionDebuglevel(2))
	}
	// Add internal CA configuration for mTLS support
	if conf.Grpc.InternalCA != "" {
		httpopts = append(httpopts, myrihttpsrv.OptionInternalCAFile(conf.Grpc.InternalCA))
		logrun.Infof("Internal CA configured for mTLS authentication: %s", conf.Grpc.InternalCA)

		// Generate internal server certificate with myri_id as CN for mTLS
		internalServerCert, internalServerKey, err := config.GenerateInternalServerCert(conf.MyriID, conf.Grpc.InternalCA, conf.Grpc.InternalCAKey)
		if err != nil {
			logrun.Errorf("failed to generate internal server certificate: %v", err)
			return fmt.Errorf("failed to generate internal server certificate: %v", err)
		}

		// Configure server to use internal certificate for mTLS connections
		httpopts = append(httpopts, myrihttpsrv.OptionInternalCertKeyData(internalServerCert, internalServerKey))
		logrun.Infof("Generated internal server certificate with CN='%s' for mTLS", conf.MyriID)
	} else {
		logrun.Errorf("No internal CA configured for mTLS authentication. Myriagent will not be able to connect to myriplane.")
	}
	httpsrv, err := myrihttpsrv.NewServer(httpopts...)
	if err != nil {
		logrun.Errorf("failed to create http server: %v", err)
		return fmt.Errorf("failed to create http server: %v", err)
	}
	httpsrv.SetVersions(app.GetApp().Version, app.GetApp().BuildTime)
	// oidconn.AddHandlers(httpsrv.Mux())

	// opts for grpc
	grpcsrvopts := make([]myrigrpcsrv.GrpcServerOpts, 0)

	//	grpcsrvopts = append(grpcsrvopts, myrigrpcsrv.OptionListenAddr(conf.Grpc.ListenAddr))
	// grpcsrvopts = append(grpcsrvopts, myrigrpcsrv.OptionCertKeyFiles(conf.Grpc.TLSCert, conf.Grpc.TLSKey))
	// grpcsrvopts = append(grpcsrvopts, myrigrpcsrv.OptionRootCAFile(conf.Grpc.CA))
	grpcsrvopts = append(grpcsrvopts, myrigrpcsrv.OptionTimeout(time.Duration(conf.Grpc.Timeout)*time.Second))
	grpcsrvopts = append(grpcsrvopts, myrigrpcsrv.OptionVersionInfo(app.GetApp().Version, app.GetApp().BuildTime))
	// Add internal CA configuration for mTLS validation
	if conf.Grpc.InternalCA != "" {
		grpcsrvopts = append(grpcsrvopts, myrigrpcsrv.OptionInternalCAFile(conf.Grpc.InternalCA))
	}

	// Start grpc-gateway services
	// Start gRPC server
	// Start Etcd services (move to more generic logic for any storage driver at some point)
	log.Debugf("Setting up storage")
	storage, err := etcdstore.NewEtcdStore(&config.GetConfig().Etcd, etcdstore.OptionDebuglevel(debuglevel),
		etcdstore.OptionTransactionTimeout(tunables.GetDBTransactionTimeout()),
		etcdstore.OptionGrpcKeepAliveTime(tunables.GetDBKeepAliveTime()),
		etcdstore.OptionGrpcKeepAliveTimeout(tunables.GetDBKeepAliveTimeout()),
		etcdstore.OptionMaintenanceInterval(tunables.GetDBMaintenanceInterval()),
	)
	if err != nil {
		logrun.Errorf("failed to create etcd store: %v", err)
		return fmt.Errorf("failed to create etcd store: %v", err)
	}
	app.GetApp().UpdateStorage(storage)

	apireq.InitAPIQueue(app.GetApp().GetAPIReqBaseKey(), tunables.GetAPIRequestQueueSize(), storage)
	err = wkflwctl.SetupController(storage, "workflow_runs", debuglevel)
	if err != nil {
		logrun.Errorf("failed to setup workflow controller: %v", err)
	}
	wkflwctl.Ctl().Start(tunables.WorkflowControllerWorkers())
	log.Infof("Verifying that the database is up")
	err = app.GetApp().UpdateLastStartKeyOrFail(tunables.GetInitialDBConnectRetryCount(), tunables.GetInitialDBConnectRetryInterval())
	if err != nil {
		logrun.Errorf("failed to establish a successful connection to the database: %v", err)
		if !tunables.GetInitialDBIgnoreFailures() {
			os.Exit(2)
		}
	} else {
		log.Infof("DB connection ok")
		err = storage.StartMaintenance()
		if err != nil {
			logrun.Errorf("!! failed to start maintenance service (non-fatal): %v", err)
		} else {
			log.Infof("DB Maintenance service started")
		}
	}
	// Initialize federation subsystem
	log.Debugf("Setting up federation")
	fedSetup, err := federation.Setup(federation.SetupConfig{
		Enabled:                 conf.Federation.Enabled,
		FederationID:            conf.Federation.FederationID,
		MemberName:              conf.Federation.MemberName,
		Region:                  conf.Federation.Region,
		BootstrapEndpoints:      conf.Federation.BootstrapEndpoints,
		GossipIntervalMs:        conf.Federation.GossipIntervalMs,
		MaxGossipPeers:          conf.Federation.MaxGossipPeers,
		AntiEntropyIntervalMs:   conf.Federation.AntiEntropyIntervalMs,
		RaftDataDir:             conf.Federation.RaftDataDir,
		TombstoneRetentionHours: conf.Federation.TombstoneRetentionHours,
		GRPCEndpoints:           conf.Federation.GRPCEndpoints,
		GossipEndpoints:         conf.Federation.GossipEndpoints,
		Storage:                 storage,
		DebugLevel:              debuglevel,
	})
	if err != nil {
		logrun.Errorf("failed to setup federation: %v", err)
		// Federation is optional, so we continue even if it fails
		// But log the error prominently
		if conf.Federation.Enabled {
			logrun.Warnf("Federation was enabled but failed to initialize - continuing without federation")
		}
	} else if conf.Federation.Enabled {
		logrun.Infof("Federation initialized (member: %s)", fedSetup.GetLocalMemberID())
	}

	log.Debugf("Setting up JWT factory")
	jwtFactory := tokens.NewJWTFactory(5, tunables.KeyDuration(), app.GetApp().GetTokenJWTBaseKey(), app.GetApp().GetRoleBaseIndexKey(), storage)
	if conf.Debug {
		jwtFactory.DebugLevel = 1
	}
	if conf.Verbose > 0 {
		jwtFactory.DebugLevel = 2
	}
	if runopts.DeleteJWTKeys {
		logrun.Infof("Deleting all JWT keys")
		err = jwtFactory.DeleteAllKeys()
		if err != nil {
			logrun.Errorf("Error deleting all JWT keys: %v", err)
		}
	}

	app.GetApp().SetJwtFactory(jwtFactory)
	apiobjects.InitUtils(&apiobjects.Config{
		Storage:                storage,
		HostsIndexBaseKey:      app.GetApp().GetHostsIndexBaseKey(),
		TenantsIndexBaseKey:    app.GetApp().GetTenantBaseIndexKey(),
		VCIndexBaseKey:         app.GetApp().GetVcIndexBaseKey(),
		MetaDeploymentsBaseKey: app.GetApp().GetMetaDeploymentBaseIndexKey(),
		UsersIndexBaseKey:      app.GetApp().GetUserBaseIndexKey(),
		RolesIndexBaseKey:      app.GetApp().GetRoleBaseIndexKey(),
		DebugLevel:             debuglevel,
	})
	objimpl.InitObjectServiceSetup(storage, debuglevel)
	vcimpl.InitVCServiceSetup(app.GetApp().GetVcIndexBaseKey(), storage, debuglevel)
	// register VC workflows (e.g., VCNP modify)
	cluster.InitVirtualClusterService()
	auth.InitAuthServiceSetup(app.GetApp().GetRootUserHashKey(), app.GetApp().GetRootUserKey(), storage, jwtFactory, debuglevel)
	cluster.InitClusterServiceSetup(app.GetApp().GetHostsIndexBaseKey(), storage, jwtFactory, debuglevel)
	tenant.InitTenantServiceSetup(app.GetApp().GetTenantBaseIndexKey(), storage, debuglevel)
	metadeployment.InitMDServiceSetup(&metadeployment.Config{
		Storage:                storage,
		MetaDeploymentsBaseKey: app.GetApp().GetMetaDeploymentBaseIndexKey(),
		TenantBaseKey:          app.GetApp().GetTenantBaseIndexKey(),
		VCIndexBaseKey:         app.GetApp().GetVcIndexBaseKey(),
		DebugLevel:             debuglevel,
	})
	log.Debugf("Setting up middleware")
	// create auth middleware
	// Setup token validation functions - try JWT factory first, then auth providers
	tokenValidators := []authware.DecodeTokenFunc{
		jwtFactory.ValidateToken,
	}

	if len(conf.AuthProviders) > 0 {
		// Add a wrapper for the provider manager's token validation
		providerTokenValidator := func(tokenString string) (*authware.Claims, error) {
			user, valid, err := authprovider.GetProviderManager().ValidateToken(tokenString)
			if err != nil {
				return nil, err
			}
			if !valid || user == nil {
				return nil, fmt.Errorf("token validation failed")
			}
			claims := authware.ClaimsForAuthProviderUser(user, jwtFactory.TokenDuration())
			if claims == nil {
				return nil, fmt.Errorf("token validation failed: user missing UUID or permission setup failed")
			}
			return claims, nil
		}
		tokenValidators = append(tokenValidators, providerTokenValidator)
	}
	authwarez, err := authware.NewAuthware(storage, app.DEFAULT_POLICY, tokenValidators, debuglevel)
	if err != nil {
		logrun.Errorf("failed to create authware: %v", err)
		return fmt.Errorf("failed to create authware: %v", err)
	}
	grpcsrvopts = append(grpcsrvopts, myrigrpcsrv.OptionInterceptorMiddleware(authwarez.AuthInterceptor))
	// let's setup the auth providers since we now have the middleware for auth going
	errs := authprovider.GetProviderManager().CreateAndRegisterProvdiders(conf.AuthProviders)
	if len(errs) > 0 {
		for name, err := range errs {
			logrun.Errorf("failed to create auth provider '%s': %v", name, err)
		}
	}

	// Initialize all registered auth providers
	logrun.VDebugf(2, "Initializing auth providers len +%v", len(authprovider.GetProviderManager().GetProviders()))
	if len(authprovider.GetProviderManager().GetProviders()) > 0 {
		ctx := context.WithValue(context.Background(), baseprovider.CtxKeyJWTFactory, jwtFactory)
		if err := authprovider.GetProviderManager().InitializeAll(ctx); err != nil {
			logrun.Errorf("failed to initialize auth providers: %v", err)
			return fmt.Errorf("failed to initialize auth providers: %v", err)
		}
		logrun.Infof("Successfully initialized %d auth provider(s)", len(authprovider.GetProviderManager().GetProviders()))
	}
	// create grpc server
	grpcsrv, err := myrigrpcsrv.CreateServer(grpcsrvopts...)
	if err != nil {
		logrun.Errorf("failed to create grpc server: %v", err)
		return fmt.Errorf("failed to create grpc server: %v", err)
	}
	// in our case grpc server does not handle the socket, http server does
	// attach it
	httpsrv.AttachGrpcServer(grpcsrv.Server)

	// Create and attach registry server
	log.Debugf("Setting up registry server")
	registryServer := registrysrv.NewServer("/reg/", storage, app.GetApp().GetRegistryBaseKey(), app.GetApp().GetRegistryCredsSubKey(), app.GetApp().GetRegistryPublishedArtifactsSubKey(), app.GetApp().GetRegistryArtifactsSubKey())
	httpsrv.AttachRegistryServer(registryServer)
	log.Debugf("Registry server attached to HTTP server")

	// Create and attach static file handler if configured
	if len(conf.Static) > 0 {
		log.Debugf("Setting up static file server with %d hosts", len(conf.Static))
		staticHandler, err := staticsrv.NewStaticHandler(conf.Static, debuglevel)
		if err != nil {
			logrun.Errorf("failed to create static handler: %v", err)
			return fmt.Errorf("failed to create static handler: %v", err)
		}
		httpsrv.AttachStaticHandler(staticHandler)
		log.Debugf("Static file server attached to HTTP server")
	}

	pool, err := httpsrv.GetCertPoolForServer()
	if err != nil {
		logrun.Errorf("failed to create cert pool for grpc gateway server: %v", err)
		return fmt.Errorf("failed to create cert pool for grpc gateway server: %v", err)
	}
	// now add the HTTP grpc handlers. These are the REST version of the grpc services
	// for more information see the server/grpc/server.go file and look into "grpc http gateway"
	err = grpcsrv.AddGrpcHandlers("/api/", httpsrv.Mux(), pool, authwarez)
	if err != nil {
		logrun.Errorf("failed to add grpc handlers: %v", err)
	}
	// start all controllers
	log.Debugf("Starting controllers")
	//	vccontroller.SetupController(storage, app.HOSTS_INDEX_BASE_KEY, jwtFactory, debuglevel)
	err = clusterctl.SetupController(storage, app.GetApp().GetHostsIndexBaseKey(), app.GetApp().GetTenantBaseIndexKey(), app.GetApp().GetVcIndexBaseKey(), debuglevel, registryServer, clusterctl.ControllerQueueSize(tunables.ClusterControllerQueueSize()))
	if err != nil {
		logrun.Errorf("failed to setup cluster controller: %v", err)
		return fmt.Errorf("failed to setup cluster controller: %v", err)
	}

	err = clusterctl.Ctl().Run(tunables.ClusterControllerWorkers())
	if err != nil {
		logrun.Errorf("failed to run cluster controller: %v", err)
		return fmt.Errorf("failed to run cluster controller: %v", err)
	}
	// start the virtual cluster controller
	err = deployctl.SetupController(storage, app.GetApp().GetHostsIndexBaseKey(), app.GetApp().GetVcIndexBaseKey(), debuglevel)
	if err != nil {
		logrun.Errorf("failed to setup virtual cluster controller: %v", err)
		return fmt.Errorf("failed to setup virtual cluster controller: %v", err)
	}
	err = deployctl.Ctl().Run(tunables.DeployControllerWorkers())
	if err != nil {
		logrun.Errorf("failed to run virtual cluster controller: %v", err)
		return fmt.Errorf("failed to run virtual cluster controller: %v", err)
	}
	log.Debugf("Registering hooks")
	err = hookctl.Ctl().RegisterStaticHooks(apiobjects.HookFunctionOnNewVc, conf.Hooks.OnNewVC)
	if err != nil {
		logrun.Errorf("failed to register static hooks (%s): %v", apiobjects.HookFunctionOnNewVc, err)
	}

	err = hookctl.Ctl().RegisterStaticHooks(apiobjects.HookFunctionOnNewVc, conf.Hooks.OnNewVCAddons)
	if err != nil {
		logrun.Errorf("failed to register static addon hooks (%s): %v", apiobjects.HookFunctionOnNewVc, err)
	}
	err = hookctl.Ctl().RegisterStaticHooks(apiobjects.HookFunctionOnNewTenant, conf.Hooks.OnNewTenant)
	if err != nil {
		logrun.Errorf("failed to register static hooks (%s): %v", apiobjects.HookFunctionOnNewTenant, err)
	}
	err = hookctl.Ctl().RegisterStaticHooks(apiobjects.HookFunctionOnNewCluster, conf.Hooks.OnNewCluster)
	if err != nil {
		logrun.Errorf("failed to register static hooks (%s): %v", apiobjects.HookFunctionOnNewCluster, err)
	}
	err = hookctl.Ctl().RegisterStaticHooks(apiobjects.HookFunctionPreImport, conf.Hooks.PreImportCluster)
	if err != nil {
		logrun.Errorf("failed to register static hooks (%s): %v", apiobjects.HookFunctionPreImport, err)
	}
	if conf.Hooks != nil {
		hookctl.Ctl().RegisterTransparentMetaPrefixes(conf.Hooks.AddonTransparentPrefixes, conf.Hooks.GlobalTransparentPrefixes)
	}

	// Start federation services (if enabled)
	if fedSetup != nil && fedSetup.IsEnabled() {
		log.Debugf("Starting federation services")
		if err := fedSetup.Start(context.Background()); err != nil {
			logrun.Errorf("failed to start federation services: %v", err)
			// Continue anyway - federation is best-effort
		}
	}

	// start the http server itself
	log.Debugf("Starting HTTP server")
	err = httpsrv.Start()
	if err != nil {
		logrun.Errorf("failed to start http server: %v", err)
	}
	log.Debugf("HTTP server started on %s", httpsrv.GetAddr())

	// err = app.GetApp().UpdateRootHashIfChange(config.GetConfig().RootUserHash)
	authsvc := &auth.AuthServiceImpl{}
	err = authsvc.UpdateRootHashIfChange(config.GetConfig().RootUserHash)
	if err != nil {
		logrun.Errorf("failed to update root hash: %v", err)
		return fmt.Errorf("failed to update root hash: %v", err)
	}
	// Start services event loop
	// React to changes in etcd
	// react to events from servers
	err = app.GetApp().Run()
	if err != nil {
		logrun.Errorf("failed to run app: %v", err)
	}

	// Stop federation services gracefully
	if fedSetup != nil && fedSetup.IsEnabled() {
		log.Debugf("Stopping federation services")
		if err := fedSetup.Stop(); err != nil {
			logrun.Errorf("error stopping federation: %v", err)
		}
	}

	httpsrv.WaitForShutdown()

	// switch listenURL.Scheme {
	// case "http":
	// 	log.Printf("listening on %s", config.Listen)
	// 	return http.ListenAndServe(listenURL.Host, nil)
	// case "https":
	// 	log.Printf("listening on %s", config.Listen)
	// 	return http.ListenAndServeTLS(listenURL.Host, config.TLSCert, config.TLSKey, nil)
	// default:
	// 	return fmt.Errorf("listen address %q is not using http or https", config.Listen)
	// }
	return nil
}
