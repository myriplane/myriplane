// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package grpc

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	loglib "github.com/myriplane/log"
	"github.com/myriplane/pkg/api/v1/auth"
	clusterimpl "github.com/myriplane/pkg/api/v1/cluster"
	federationimpl "github.com/myriplane/pkg/api/v1/federation"
	mdimpl "github.com/myriplane/pkg/api/v1/metadeployment"
	objimpl "github.com/myriplane/pkg/api/v1/object"
	statusimpl "github.com/myriplane/pkg/api/v1/status"
	tenantimpl "github.com/myriplane/pkg/api/v1/tenant"
	vcimpl "github.com/myriplane/pkg/api/v1/vc"
	versionimpl "github.com/myriplane/pkg/api/v1/version"
	authspec "github.com/myriplane/pkg/apispec/v1/auth"
	clusterspec "github.com/myriplane/pkg/apispec/v1/cluster"
	federationspec "github.com/myriplane/pkg/apispec/v1/federation"
	mdspec "github.com/myriplane/pkg/apispec/v1/metadeployment"
	networkspec "github.com/myriplane/pkg/apispec/v1/network"
	objspec "github.com/myriplane/pkg/apispec/v1/object"
	statusspec "github.com/myriplane/pkg/apispec/v1/status"
	tenantspec "github.com/myriplane/pkg/apispec/v1/tenant"
	vcspec "github.com/myriplane/pkg/apispec/v1/vc"
	versionspec "github.com/myriplane/pkg/apispec/v1/version"
	agentctlimpl "github.com/myriplane/pkg/internalapi/v1/agentctl"
	agentctlspec "github.com/myriplane/pkg/internalapispec/v1/agentctl"
	"github.com/myriplane/pkg/server/authware"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/status"
)

// func (s *server) SimpleRPC(ctx context.Context, req *pb.SimpleRequest) (*pb.SimpleResponse, error) {
// 	log.Printf("Received: %v", req.GetMessage())
// 	return &pb.SimpleResponse{Response: "Hello " + req.GetMessage()}, nil
// }

// func (s *server) StreamRPC(req *pb.StreamRequest, stream pb.ExampleService_StreamRPCServer) error {
// 	log.Printf("Received stream request: %v", req.GetMessage())
// 	for i := 0; i < 5; i++ {
// 		response := &pb.StreamResponse{Response: "Stream response " + time.Now().String()}
// 		if err := stream.Send(response); err != nil {
// 			return err
// 		}
// 		time.Sleep(1 * time.Second)
// 	}
// 	return nil
// }

const DEFAULT_TIMEOUT = 10 * time.Second

var log *loglib.TaggedLogger

func init() {
	log = loglib.GetTaggedLogger("GRPCSV", "GRPC Server subsystem")
}

type GRPCServer struct {
	Server           *grpc.Server
	ShutdownChan     <-chan struct{}
	listenAddr       string
	logger           *loglib.Sublogger
	shutdownCh       chan struct{}
	internalServices map[string]bool // Track which services require mTLS authentication
	internalCAPool   *x509.CertPool  // CA pool for validating internal client certificates
	appVersion       string
	buildTime        string
}

type GrpcServerOpts struct {
	Timeout time.Duration
	// InsecureSkipVerify bool
	Debuglevel            int
	RootCAFile            string
	UseClient             *http.Client
	CertFile              string
	KeyFile               string
	ListenAddr            string
	InterceptorMiddleware grpc.UnaryServerInterceptor
	InternalCAFile        string // CA file for internal service mTLS validation
	AppVersion            string
	BuildTime             string
}

func OptionInternalCAFile(internalCAFile string) GrpcServerOpts {
	return GrpcServerOpts{InternalCAFile: internalCAFile}
}

func OptionVersionInfo(appVersion, buildTime string) GrpcServerOpts {
	return GrpcServerOpts{AppVersion: appVersion, BuildTime: buildTime}
}

func OptionInterceptorMiddleware(interceptor grpc.UnaryServerInterceptor) GrpcServerOpts {
	return GrpcServerOpts{InterceptorMiddleware: interceptor}
}

func OptionListenAddr(listenAddr string) GrpcServerOpts {
	return GrpcServerOpts{ListenAddr: listenAddr}
}

func OptionRootCAFile(rootCAFile string) GrpcServerOpts {
	return GrpcServerOpts{RootCAFile: rootCAFile}
}

func OptionCertKeyFiles(certFile, keyFile string) GrpcServerOpts {
	return GrpcServerOpts{CertFile: certFile, KeyFile: keyFile}
}

func OptionDebuglevel(debuglevel int) GrpcServerOpts {
	return GrpcServerOpts{Debuglevel: debuglevel}
}

func OptionTimeout(timeout time.Duration) GrpcServerOpts {
	return GrpcServerOpts{Timeout: timeout}
}

func OptionUseClient(client *http.Client) GrpcServerOpts {
	return GrpcServerOpts{UseClient: client}
}

func DefaultOpts() GrpcServerOpts {
	return GrpcServerOpts{
		Timeout: DEFAULT_TIMEOUT,
		//		ListenAddr: ":50051",
		ListenAddr: ":443",
	}
}

func MergeOpts(opts []GrpcServerOpts) GrpcServerOpts {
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
		if opt.CertFile != "" {
			merged.CertFile = opt.CertFile
		}
		if opt.KeyFile != "" {
			merged.KeyFile = opt.KeyFile
		}
		if opt.ListenAddr != "" {
			merged.ListenAddr = opt.ListenAddr
		}
		if opt.InterceptorMiddleware != nil {
			merged.InterceptorMiddleware = opt.InterceptorMiddleware
		}
		if opt.InternalCAFile != "" {
			merged.InternalCAFile = opt.InternalCAFile
		}
		if opt.AppVersion != "" {
			merged.AppVersion = opt.AppVersion
		}
		if opt.BuildTime != "" {
			merged.BuildTime = opt.BuildTime
		}
	}
	return merged
}

// validateClientCertificate extracts and validates the client certificate from the gRPC context
// Returns the myri_id (CN) if validation succeeds, empty string if it fails
func validateClientCertificate(ctx context.Context, internalCAPool *x509.CertPool) (string, bool) {
	// Extract peer info from the gRPC context
	peer, ok := peer.FromContext(ctx)
	if !ok {
		log.Debugf("No peer info found in context")
		return "", false
	}

	// Check if the connection is using TLS
	tlsInfo, ok := peer.AuthInfo.(credentials.TLSInfo)
	if !ok {
		log.Debugf("Connection is not using TLS")
		return "", false
	}

	// Check if client certificates were presented
	if len(tlsInfo.State.PeerCertificates) == 0 {
		log.Debugf("No client certificates presented")
		return "", false
	}

	// Validate the client certificate against the internal CA pool
	clientCert := tlsInfo.State.PeerCertificates[0]
	intermediates := x509.NewCertPool()
	for i := 1; i < len(tlsInfo.State.PeerCertificates); i++ {
		intermediates.AddCert(tlsInfo.State.PeerCertificates[i])
	}

	opts := x509.VerifyOptions{
		Roots:         internalCAPool,
		Intermediates: intermediates,
		KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}

	_, err := clientCert.Verify(opts)
	if err != nil {
		log.Debugf("Client certificate validation failed: %v", err)
		return "", false
	}

	// Extract myri_id from the certificate CN
	myriID := clientCert.Subject.CommonName
	log.Debugf("Client certificate validated successfully for myri_id: %s", myriID)
	return myriID, true
}

// internalServiceInterceptor creates a gRPC interceptor for validating mTLS on internal services
func internalServiceInterceptor(internalServices map[string]bool, internalCAPool *x509.CertPool) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req interface{}, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (interface{}, error) {
		// Extract service name from full method path (e.g., "/package.Service/Method" -> "package.Service")
		serviceName := extractServiceName(info.FullMethod)

		log.VDebugf(2, "Internal service interceptor: FullMethod=%s, ServiceName=%s", info.FullMethod, serviceName)
		log.VDebugf(2, "Internal services configured: %+v", internalServices)

		// Check if this service requires mTLS authentication
		if internalServices[serviceName] {
			log.VDebugf(1, "Validating mTLS for internal service: %s", serviceName)
			myriID, valid := validateClientCertificate(ctx, internalCAPool)
			if !valid {
				log.Warnf("mTLS validation failed for internal service %s", serviceName)
				return nil, status.Errorf(codes.Unauthenticated, "valid client certificate required for internal service")
			}

			log.VDebugf(1, "mTLS validation successful for internal service: %s, myri_id: %s", serviceName, myriID)

			// Inject internal authentication context using shared typed keys from authware
			ctx = context.WithValue(ctx, authware.ContextKeyInternalAuth, true)
			ctx = context.WithValue(ctx, authware.ContextKeyMyriID, myriID)
			ctx = context.WithValue(ctx, authware.ContextKeyAuthMethod, "certificate")
			ctx = context.WithValue(ctx, authware.ContextKeyAuthenticated, true)

			log.VDebugf(2, "Injected internal auth context for myri_id: %s", myriID)
		} else {
			log.Debugf("Service %s is not an internal service, skipping mTLS validation", serviceName)
		}

		return handler(ctx, req)
	}
}

// internalStreamInterceptor creates a gRPC stream interceptor for validating mTLS on internal streaming services
func internalStreamInterceptor(internalServices map[string]bool, internalCAPool *x509.CertPool) grpc.StreamServerInterceptor {
	return func(srv interface{}, stream grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		// Extract service name from full method path (e.g., "/package.Service/Method" -> "package.Service")
		serviceName := extractServiceName(info.FullMethod)

		log.VDebugf(2, "Internal stream interceptor: FullMethod=%s, ServiceName=%s", info.FullMethod, serviceName)
		log.VDebugf(2, "Internal services configured: %+v", internalServices)

		// Check if this service requires mTLS authentication
		if internalServices[serviceName] {
			log.VDebugf(1, "Validating mTLS for internal streaming service: %s", serviceName)
			myriID, valid := validateClientCertificate(stream.Context(), internalCAPool)
			if !valid {
				log.Warnf("mTLS validation failed for internal streaming service %s", serviceName)
				return status.Errorf(codes.Unauthenticated, "valid client certificate required for internal service")
			}

			log.VDebugf(1, "mTLS validation successful for internal streaming service: %s, myri_id: %s", serviceName, myriID)

			// Inject internal authentication context using shared typed keys from authware
			ctx := context.WithValue(stream.Context(), authware.ContextKeyInternalAuth, true)
			ctx = context.WithValue(ctx, authware.ContextKeyMyriID, myriID)
			ctx = context.WithValue(ctx, authware.ContextKeyAuthMethod, "certificate")
			ctx = context.WithValue(ctx, authware.ContextKeyAuthenticated, true)

			log.VDebugf(2, "Injected internal auth context for streaming service myri_id: %s", myriID)

			// Create wrapped stream with new context
			wrappedStream := &wrappedServerStream{ServerStream: stream, ctx: ctx}
			return handler(srv, wrappedStream)
		} else {
			log.Debugf("Streaming service %s is not an internal service, skipping mTLS validation", serviceName)
		}

		return handler(srv, stream)
	}
}

// wrappedServerStream wraps a grpc.ServerStream to provide a custom context
type wrappedServerStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (w *wrappedServerStream) Context() context.Context {
	return w.ctx
}

// extractServiceName extracts the service name from a gRPC method path
func extractServiceName(fullMethod string) string {
	// fullMethod format: "/package.service/method"
	if len(fullMethod) > 1 && fullMethod[0] == '/' {
		parts := strings.Split(fullMethod[1:], "/")
		if len(parts) >= 1 {
			return parts[0]
		}
	}
	return ""
}

func CreateServer(grpcopts ...GrpcServerOpts) (*GRPCServer, error) {
	fopts := MergeOpts(grpcopts)
	opts := []grpc.ServerOption{}

	// Load internal CA pool if specified
	var internalCAPool *x509.CertPool
	if fopts.InternalCAFile != "" {
		caPEM, err := os.ReadFile(fopts.InternalCAFile)
		if err != nil {
			return nil, fmt.Errorf("failed to read internal CA file (%s): %v", fopts.InternalCAFile, err)
		}

		internalCAPool = x509.NewCertPool()
		if !internalCAPool.AppendCertsFromPEM(caPEM) {
			return nil, fmt.Errorf("failed to parse internal CA certificate from %s", fopts.InternalCAFile)
		}
		log.Debugf("Loaded internal CA certificate from %s", fopts.InternalCAFile)
	}

	// Initialize internal services tracking
	internalServices := make(map[string]bool)

	if fopts.CertFile == "" || fopts.KeyFile == "" || fopts.RootCAFile == "" {
		//		log.Warnf("grpc server: using insecure credentials")
		opts = append(opts, grpc.Creds(insecure.NewCredentials()))
	} else {
		// certPEM, err := os.ReadFile(fopts.CertFile)
		// if err != nil {
		// 	return nil, fmt.Errorf("failed to read certFile: %v", err)
		// }
		// keyPEM, err := os.ReadFile(fopts.KeyFile)
		// if err != nil {
		// 	return nil, fmt.Errorf("failed to read keyFile: %v", err)
		// }
		// caPEM, err := os.ReadFile(fopts.RootCAFile)
		// if err != nil {
		// 	return nil, fmt.Errorf("failed to read rootCAFile: %v", err)
		// }
		// Load server's certificate and private key
		// cert, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
		// if err != nil {
		// 	return nil, fmt.Errorf("failed to load key pair: %v", err)
		// }

		// Create a certificate pool from the CA certificate
		// certPool := x509.NewCertPool()
		// if !certPool.AppendCertsFromPEM([]byte(caPEM)) {
		// 	return nil, fmt.Errorf("failed to add CA certificate to pool")
		// }

		// Create the credentials and assign it to the server options
		// creds := credentials.NewTLS(&tls.Config{
		// 	Certificates: []tls.Certificate{cert},
		// 	ClientCAs:    certPool,
		// 	ClientAuth:   tls.RequireAndVerifyClientCert,
		// })

		// opts = append(opts, grpc.Creds(creds))
		opts = append(opts, grpc.Creds(insecure.NewCredentials()))
	}

	// Set up interceptors
	var interceptors []grpc.UnaryServerInterceptor
	var streamInterceptors []grpc.StreamServerInterceptor

	// Add internal service interceptor if we have internal CA
	if internalCAPool != nil {
		internalInterceptor := internalServiceInterceptor(internalServices, internalCAPool)
		interceptors = append(interceptors, internalInterceptor)
		log.Debugf("grpc server: added internal service mTLS interceptor")

		// Add internal stream interceptor for streaming services
		internalStreamInterceptor := internalStreamInterceptor(internalServices, internalCAPool)
		streamInterceptors = append(streamInterceptors, internalStreamInterceptor)
		log.Debugf("grpc server: added internal streaming service mTLS interceptor")
	}

	// Add custom middleware if provided
	if fopts.InterceptorMiddleware != nil {
		log.Debugf("grpc server: adding custom interceptor middleware")
		interceptors = append(interceptors, fopts.InterceptorMiddleware)
	}

	// Chain unary interceptors if we have multiple
	if len(interceptors) > 0 {
		if len(interceptors) == 1 {
			opts = append(opts, grpc.UnaryInterceptor(interceptors[0]))
		} else {
			// Chain multiple interceptors
			opts = append(opts, grpc.ChainUnaryInterceptor(interceptors...))
		}
	}

	// Chain stream interceptors if we have any
	if len(streamInterceptors) > 0 {
		if len(streamInterceptors) == 1 {
			opts = append(opts, grpc.StreamInterceptor(streamInterceptors[0]))
		} else {
			// Chain multiple stream interceptors
			opts = append(opts, grpc.ChainStreamInterceptor(streamInterceptors...))
		}
	}

	server := &GRPCServer{
		Server:           grpc.NewServer(opts...),
		ShutdownChan:     make(chan struct{}),
		listenAddr:       fopts.ListenAddr,
		logger:           loglib.GetSubLogger(fmt.Sprintf("grpc[%s]", fopts.ListenAddr)),
		shutdownCh:       make(chan struct{}),
		internalServices: internalServices,
		internalCAPool:   internalCAPool,
		appVersion:       fopts.AppVersion,
		buildTime:        fopts.BuildTime,
	}

	reflection.Register(server.Server)
	server.RegisterPublicService(&statusspec.StatusService_ServiceDesc, statusimpl.StatusServiceImpl{})
	versionSvc := versionimpl.NewVersionService(fopts.AppVersion, fopts.BuildTime)
	server.RegisterPublicService(&versionspec.VersionService_ServiceDesc, versionSvc)
	server.RegisterPublicService(&tenantspec.TenantService_ServiceDesc, tenantimpl.TenantServiceImpl{})
	server.RegisterPublicService(&authspec.AuthService_ServiceDesc, auth.AuthServiceImpl{})
	server.RegisterPublicService(&clusterspec.ClusterService_ServiceDesc, clusterimpl.ClusterServiceImpl{})
	server.RegisterPublicService(&vcspec.VirtualClusterService_ServiceDesc, vcimpl.VirtualClusterService{})
	server.RegisterPublicService(&mdspec.MetaDeploymentService_ServiceDesc, mdimpl.MDServiceImpl{})
	server.RegisterPublicService(&objspec.ObjectService_ServiceDesc, objimpl.ObjServiceImpl{})
	server.RegisterPublicService(&networkspec.NetworkService_ServiceDesc, nil)
	server.RegisterInternalService(&agentctlspec.AgentControlService_ServiceDesc, agentctlimpl.AgentControlServiceImpl{})
	return server, nil
}

// RegisterInternalService registers a gRPC service that requires mTLS authentication
func (s *GRPCServer) RegisterInternalService(desc *grpc.ServiceDesc, impl interface{}) {
	s.Server.RegisterService(desc, impl)
	s.internalServices[desc.ServiceName] = true
	s.logger.Debugf("Registered internal service (mTLS required): %s", desc.ServiceName)
}

// RegisterPublicService registers a gRPC service that uses standard authentication
func (s *GRPCServer) RegisterPublicService(desc *grpc.ServiceDesc, impl interface{}) {
	s.Server.RegisterService(desc, impl)
	// Don't add to internalServices map - will use standard auth
	s.logger.Debugf("Registered public service (standard auth): %s", desc.ServiceName)
}

// IsInternalService checks if a service is registered as internal
func (s *GRPCServer) IsInternalService(serviceName string) bool {
	return s.internalServices[serviceName]
}

// GetInternalCAPool returns the internal CA pool for certificate validation
func (s *GRPCServer) GetInternalCAPool() *x509.CertPool {
	return s.internalCAPool
}

func (servergrpc *GRPCServer) WaitForShutdown() {
	<-servergrpc.ShutdownChan
	servergrpc.Server.GracefulStop()
	servergrpc.logger.Debugf("gRPC server shutdown")
	// log.Debugf("gRPC server shut down gracefully")
}

func customGrpcLogger(ctx context.Context, mux *runtime.ServeMux, marshaler runtime.Marshaler, w http.ResponseWriter, r *http.Request, err error) {
	// Custom logging logic
	log.Errorf("HTTP grpc gateway error: %v", err)
	log.Debugf("  from: %s", loglib.Loc(loglib.StackLevel(3)))
	// Call the default HTTP error handler to handle the error response
	runtime.DefaultHTTPErrorHandler(ctx, mux, marshaler, w, r, err)
}

func handleRoutingError(ctx context.Context, mux *runtime.ServeMux, marshaler runtime.Marshaler, w http.ResponseWriter, r *http.Request, httpStatus int) {
	if httpStatus == http.StatusMethodNotAllowed {
		err := &runtime.HTTPStatusError{
			HTTPStatus: http.StatusMethodNotAllowed,
			Err:        status.Error(codes.Unimplemented, http.StatusText(httpStatus)),
		}
		runtime.DefaultHTTPErrorHandler(ctx, mux, marshaler, w, r, err)
		return
	}
	runtime.DefaultRoutingErrorHandler(ctx, mux, marshaler, w, r, httpStatus)
}

// installs the Grpc handlers for the grpc-gateway
// onto an existing http.ServeMux
func (servergrpc *GRPCServer) AddGrpcHandlers(prefix string, mux *http.ServeMux, certpool *x509.CertPool, authMiddleware *authware.Authware) (err error) {
	// Create a function to transfer auth claims from HTTP context to gRPC context
	transferAuthClaims := func(ctx context.Context, req *http.Request) metadata.MD {
		md := metadata.MD{}

		// Look for claims in the HTTP request context
		if claimsValue := req.Context().Value(authware.ClaimsKey); claimsValue != nil {
			log.Debugf("Found auth claims in HTTP request, transferring to metadata")

			// Since we can't directly modify the context through metadata,
			// we need to serialize the fact that we have valid claims
			md.Set("has-auth-claims", "true")

			// We also need to set up the authorization handler to extract the claims
			// and put them back in the context during request processing
			if claims, ok := claimsValue.(*authware.Claims); ok {
				log.Debugf("Serializing claims data for HTTP->gRPC transfer")

				// Serialize the entire claims object to JSON
				claimsJson, err := json.Marshal(claims)
				if err != nil {
					log.Errorf("Failed to serialize claims to JSON: %v", err)
				} else {
					// Store the serialized claims in metadata
					md.Set("auth-claims-json", string(claimsJson))
					log.Debugf("Claims successfully serialized to JSON (%d bytes)", len(claimsJson))
				}
			} else {
				log.Errorf("Found claims in context but couldn't cast to *authware.Claims")
			}
		} else {
			log.Debugf("No auth claims found in HTTP request")
		}

		return md
	}

	gwmux := runtime.NewServeMux(
		runtime.WithErrorHandler(customGrpcLogger), // Use the custom logging function
		// Add our custom annotator to transfer auth claims
		runtime.WithMetadata(transferAuthClaims),
		// Add a custom incomingHeaderMatcher to preserve authorization header
		runtime.WithIncomingHeaderMatcher(func(key string) (string, bool) {
			// Default behavior for most headers
			if key == "Authorization" || key == "authorization" {
				return key, true
			}
			// Otherwise, use the default behavior
			return runtime.DefaultHeaderMatcher(key)
		}),
		runtime.WithRoutingErrorHandler(handleRoutingError),
	)
	// Register all the service handlers with the gateway
	log.Debugf("Register grpc-gateway handler: RegsiterTenantServiceHandlerServer")
	err = tenantspec.RegisterTenantServiceHandlerServer(context.Background(), gwmux, tenantimpl.TenantServiceImpl{})
	if err != nil {
		log.Errorf("failed to RegisterTenantServiceHandlerServer %v", err)
		return err
	}
	log.Debugf("Register grpc-gateway handler: RegisterClusterServiceHandlerFromEndpoint")
	err = clusterspec.RegisterClusterServiceHandlerServer(context.Background(), gwmux, clusterimpl.ClusterServiceImpl{})
	if err != nil {
		log.Errorf("failed to RegisterClusterServiceHandlerServer %v", err)
		return err
	}
	log.Debugf("Register grpc-gateway handler: RegisterVirtualClusterServiceHandlerFromEndpoint")
	err = vcspec.RegisterVirtualClusterServiceHandlerServer(context.Background(), gwmux, vcimpl.VirtualClusterService{})
	if err != nil {
		log.Errorf("failed to RegisterVirtualClusterServiceHandlerServer %v", err)
		return err
	}
	// metadeployments
	log.Debugf("Register metadeployments handler: RegisterMetaDeploymentServiceHandlerServer")
	err = mdspec.RegisterMetaDeploymentServiceHandlerServer(context.Background(), gwmux, mdimpl.MDServiceImpl{})
	if err != nil {
		log.Errorf("failed to RegisterMetaDeploymentServiceHandlerServer %v", err)
		return err
	}
	log.Debugf("Register grpc-gateway handler: RegisterStatusServiceHandlerServer")
	err = statusspec.RegisterStatusServiceHandlerServer(context.Background(), gwmux, statusimpl.StatusServiceImpl{})
	if err != nil {
		log.Errorf("failed to RegisterStatusServiceHandlerServer %v", err)
		return err
	}
	log.Debugf("Register grpc-gateway handler: RegisterVersionServiceHandlerServer")
	err = versionspec.RegisterVersionServiceHandlerServer(context.Background(), gwmux, versionimpl.NewVersionService(servergrpc.appVersion, servergrpc.buildTime))
	if err != nil {
		log.Errorf("failed to RegisterVersionServiceHandlerServer %v", err)
		return err
	}
	log.Debugf("Register grpc HTTP handler: RegisterAuthServiceHandlerServer")
	err = authspec.RegisterAuthServiceHandlerServer(context.Background(), gwmux, auth.AuthServiceImpl{})
	if err != nil {
		log.Errorf("failed to RegisterAuthServiceHandlerServer %v", err)
		return err
	}
	// Federation service - only register if federation package is initialized
	if federationimpl.IsEnabled() {
		log.Debugf("Register grpc HTTP handler: RegisterFederationServiceHandlerServer")
		err = federationspec.RegisterFederationServiceHandlerServer(context.Background(), gwmux, &federationimpl.FederationServiceImpl{})
		if err != nil {
			log.Errorf("failed to RegisterFederationServiceHandlerServer %v", err)
			return err
		}
	} else {
		log.Debugf("Federation not enabled, registering stub federation service")
		// Register anyway so the API endpoints exist (they will return "federation not enabled")
		err = federationspec.RegisterFederationServiceHandlerServer(context.Background(), gwmux, &federationimpl.FederationServiceImpl{})
		if err != nil {
			log.Errorf("failed to RegisterFederationServiceHandlerServer (stub) %v", err)
			return err
		}
	}

	// Apply the auth middleware to HTTP requests before they reach the gRPC gateway
	// This is necessary to validate authentication for REST API calls
	log.Debugf("Applying auth middleware to gRPC gateway for REST API requests")
	wrappedGwMux := authMiddleware.AuthHandler(gwmux)

	// Add the wrapped gateway handler to the HTTP mux
	mux.Handle(prefix, wrappedGwMux)

	return
}

func (s *GRPCServer) StopServer() {
	s.Server.GracefulStop()
	close(s.shutdownCh)
}

/*
Example usage for internal services with mTLS authentication:

1. Configuration (config.yaml):
   grpc:
     internal_ca: "/path/to/internal-ca.pem"
     tls_cert: "/path/to/server.pem"
     tls_key: "/path/to/server.key"

2. Service Registration:
   // For internal services that require mTLS
   grpcsrv.RegisterInternalService(&InternalServiceDesc, InternalServiceImpl{})

   // For public services using standard authentication
   grpcsrv.RegisterPublicService(&PublicServiceDesc, PublicServiceImpl{})

3. Client Usage:
   // Internal clients must present valid certificates signed by internal CA
   cert, _ := tls.LoadX509KeyPair("client.pem", "client.key")
   creds := credentials.NewTLS(&tls.Config{
       Certificates: []tls.Certificate{cert},
   })
   conn, _ := grpc.Dial("server:443", grpc.WithTransportCredentials(creds))

   // Public clients use standard authentication (JWT, etc.)
   conn, _ := grpc.Dial("server:443", grpc.WithInsecure())

4. Certificate Requirements:
   - Internal CA certificate for validating client certificates
   - Server certificate and key for TLS termination
   - Client certificates signed by the internal CA for internal API access

Note: The same port serves both internal (mTLS) and public (standard auth) APIs.
Service-level validation determines which authentication method is required.
*/
