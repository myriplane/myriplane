// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package http

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"time"

	"github.com/myriplane/config"
	loglib "github.com/myriplane/log"
	"github.com/myriplane/pkg/server/registry"
	"github.com/myriplane/pkg/utils/request"
	proxyproto "github.com/pires/go-proxyproto"
	"google.golang.org/grpc"
)

var log *loglib.TaggedLogger

func init() {
	log = loglib.GetTaggedLogger("HTTPSV", "HTTP/HTTPS server")
}

// StaticHandlerInterface defines the interface for static file handlers
type StaticHandlerInterface interface {
	ServeIfMatch(w http.ResponseWriter, r *http.Request) bool
	GetHostCertificates() map[string]*tls.Certificate
	Hosts() []string
	HostMatches(hostname string) bool
}

const DEFAULT_TIMEOUT = 10 * time.Second
const DEFAULT_LISTEN = ":8080"

type HttpServerOpts struct {
	Timeout time.Duration
	// InsecureSkipVerify bool
	Debuglevel       int
	RootCAFile       string
	UseClient        *http.Client
	CertFile         string
	KeyFile          string
	ListenAddr       string
	InternalCAFile   string // CA file for internal service mTLS validation
	InternalCertData string // Internal server certificate PEM data (for mTLS)
	InternalKeyData  string // Internal server private key PEM data (for mTLS)
}

func OptionListenAddr(listenAddr string) HttpServerOpts {
	return HttpServerOpts{ListenAddr: listenAddr}
}

func OptionRootCAFile(rootCAFile string) HttpServerOpts {
	return HttpServerOpts{RootCAFile: rootCAFile}
}

func OptionInternalCAFile(internalCAFile string) HttpServerOpts {
	return HttpServerOpts{InternalCAFile: internalCAFile}
}

func OptionInternalCertKeyData(certData, keyData string) HttpServerOpts {
	return HttpServerOpts{InternalCertData: certData, InternalKeyData: keyData}
}

func OptionCertKeyFiles(certFile, keyFile string) HttpServerOpts {
	return HttpServerOpts{CertFile: certFile, KeyFile: keyFile}
}

func OptionDebuglevel(debuglevel int) HttpServerOpts {
	return HttpServerOpts{Debuglevel: debuglevel}
}

func OptionTimeout(timeout time.Duration) HttpServerOpts {
	return HttpServerOpts{Timeout: timeout}
}

func OptionUseClient(client *http.Client) HttpServerOpts {
	return HttpServerOpts{UseClient: client}
}

func DefaultOpts() HttpServerOpts {
	return HttpServerOpts{
		Timeout: DEFAULT_TIMEOUT,
	}
}

func MergeOpts(opts []HttpServerOpts) HttpServerOpts {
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
		if opt.InternalCAFile != "" {
			merged.InternalCAFile = opt.InternalCAFile
		}
		if opt.InternalCertData != "" {
			merged.InternalCertData = opt.InternalCertData
		}
		if opt.InternalKeyData != "" {
			merged.InternalKeyData = opt.InternalKeyData
		}
	}
	return merged
}

const GRPC_ERROR = 1
const HTTP_ERROR = 2
const CMUX_ERROR = 3

type shutdownEv struct {
	// src int // unused
	err error
}

type HTTPServer struct {
	server            *http.Server
	grpcServer        *grpc.Server
	registryServer    *registry.Server
	registryHostnames map[string]bool        // Set of registry hostnames
	staticHandler     StaticHandlerInterface // Static file handler
	listenAddr        string
	// the mux which is used for everything except gRPC (true gRPC - not grpc-gateway)
	mux *http.ServeMux
	// cmx   cmux.CMux
	// grpcL net.Listener
	// httpL net.Listener
	// used to wait for shutdown
	shutdownCh chan shutdownEv
	// used by the /version handler - informational only
	AppVersion string
	BuildTime  string
	opts       HttpServerOpts
}

func (srv *HTTPServer) Mux() *http.ServeMux {
	return srv.mux
}

func (srv *HTTPServer) AttachGrpcServer(grpcServer *grpc.Server) {
	srv.grpcServer = grpcServer
}

func (srv *HTTPServer) AttachRegistryServer(registryServer *registry.Server) {
	srv.registryServer = registryServer

	// Parse comma-delimited hostnames into a map for O(1) lookup
	srv.registryHostnames = make(map[string]bool)
	if config.GetConfig().RegistryHostname != "" {
		hostnames := strings.Split(config.GetConfig().RegistryHostname, ",")
		for _, hostname := range hostnames {
			if colonIndex := strings.Index(hostname, ":"); colonIndex != -1 {
				hostname = hostname[:colonIndex] // Strip port if present
			}
			srv.registryHostnames[strings.TrimSpace(hostname)] = true
		}
	}

	// Registry now only works via hostname - no /reg/ path attachment
}

// AttachStaticHandler attaches a static file handler to the HTTP server
func (srv *HTTPServer) AttachStaticHandler(handler StaticHandlerInterface) {
	srv.staticHandler = handler
	log.Infof("Static file handler attached for hosts: %v", handler.Hosts())
}

func (srv *HTTPServer) GetAddr() string {
	return srv.server.Addr
}

func (srv *HTTPServer) grpcHandlerOrPassFunc() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if srv.opts.Debuglevel > 1 {
			log.Debugf("[HTTPServer] req: %s %s %s (client: %s)", r.Method, r.URL.Path, r.Host, clientIP(r))
		}

		// 1. First check: Is this gRPC? (highest priority)
		if r.ProtoMajor == 2 && strings.Contains(r.Header.Get("Content-Type"), "application/grpc") {
			if srv.grpcServer != nil {
				srv.grpcServer.ServeHTTP(w, r)
			} else {
				log.Errorf("gRPC not configured")
				http.Error(w, "gRPC not configured", http.StatusInternalServerError)
			}
			return
		}

		// 2. Second check: Is this a registry hostname? (medium priority)
		hostname := r.Host
		if colonIndex := strings.Index(hostname, ":"); colonIndex != -1 {
			hostname = hostname[:colonIndex] // Strip port if present
		}

		if srv.registryHostnames != nil && srv.registryHostnames[hostname] {
			srv.registryServer.ServeHTTP(w, r)
			return
		}

		// 3. For static hostnames: try mux first, fall back to static on 404 (lowest priority)
		// This ensures API endpoints always take precedence over static files
		if srv.staticHandler != nil && srv.staticHandler.HostMatches(hostname) {
			// Use a response recorder to capture mux's response
			rec := httptest.NewRecorder()
			srv.mux.ServeHTTP(rec, r)

			if rec.Code == http.StatusNotFound {
				// Mux returned 404, try static file serving
				if srv.staticHandler.ServeIfMatch(w, r) {
					return
				}
			}

			// Copy recorded response to actual response
			for k, v := range rec.Header() {
				w.Header()[k] = v
			}
			w.WriteHeader(rec.Code)
			_, _ = w.Write(rec.Body.Bytes())
			return
		}

		// 4. Default: Regular HTTP/REST API
		srv.mux.ServeHTTP(w, r)
	})
}

func NewServer(opts ...HttpServerOpts) (srv *HTTPServer, err error) {

	srv = &HTTPServer{
		shutdownCh: make(chan shutdownEv),
		opts:       MergeOpts(opts),
	}
	srv.mux = http.NewServeMux()

	if srv.opts.ListenAddr != "" {
		//		server.Addr = mergedOpts.ListenAddr
		srv.listenAddr = srv.opts.ListenAddr
	}
	if srv.opts.KeyFile != "" && srv.opts.CertFile != "" {
		if srv.listenAddr == "" {
			srv.listenAddr = ":443"
		}
	}
	if srv.listenAddr == "" {
		srv.listenAddr = DEFAULT_LISTEN
	}
	srv.server = &http.Server{
		Addr:    srv.listenAddr,
		Handler: srv.grpcHandlerOrPassFunc(),
		//		Handler: srv.mux,
	}

	log.Debugf("HTTP server using %s", srv.listenAddr)
	srv.mux.HandleFunc("/version", srv.getVersionHandler())

	// var l net.Listener
	if srv.opts.KeyFile != "" && srv.opts.CertFile != "" {
		// Load external/public certificate
		externalCert, err := loadTLSCert(srv.opts.CertFile, srv.opts.KeyFile)
		if err != nil {
			return nil, err
		}

		tc := &tls.Config{NextProtos: []string{"h2", "http/1.1"}}

		// Load internal certificate if provided
		var internalCert *tls.Certificate
		if srv.opts.InternalCertData != "" && srv.opts.InternalKeyData != "" {
			log.Debugf("Loading internal certificate data (cert length: %d, key length: %d)",
				len(srv.opts.InternalCertData), len(srv.opts.InternalKeyData))
			cert, err := tls.X509KeyPair([]byte(srv.opts.InternalCertData), []byte(srv.opts.InternalKeyData))
			if err != nil {
				return nil, fmt.Errorf("failed to load internal certificate: %v", err)
			}
			internalCert = &cert
			log.Infof("Successfully loaded internal server certificate for mTLS")
		} else {
			log.Warnf("No internal certificate data provided (cert: %d chars, key: %d chars)",
				len(srv.opts.InternalCertData), len(srv.opts.InternalKeyData))
		}

		// Configure dynamic certificate selection
		if internalCert != nil {
			tc.GetCertificate = func(clientHello *tls.ClientHelloInfo) (*tls.Certificate, error) {
				return srv.selectCertificate(clientHello, &externalCert, internalCert)
			}
		} else {
			tc.Certificates = []tls.Certificate{externalCert}
		}

		// Configure client certificate handling for internal services
		if srv.opts.InternalCAFile != "" {
			// Load internal CA pool for validating client certificates
			caPEM, err := os.ReadFile(srv.opts.InternalCAFile)
			if err != nil {
				return nil, fmt.Errorf("failed to read internal CA file (%s): %v", srv.opts.InternalCAFile, err)
			}

			internalCAPool := x509.NewCertPool()
			if !internalCAPool.AppendCertsFromPEM(caPEM) {
				return nil, fmt.Errorf("failed to parse internal CA certificate from %s", srv.opts.InternalCAFile)
			}

			// Request client certificates but don't require them
			// This allows both mTLS (internal) and regular TLS (external) connections
			tc.ClientAuth = tls.RequestClientCert
			tc.ClientCAs = internalCAPool

			log.Debugf("HTTP server configured for optional mTLS with internal CA from %s", srv.opts.InternalCAFile)
		}

		srv.server.TLSConfig = tc
	} else {
		log.Warnf("INSECURE http server - certFile and keyFile must be provided")
	}
	return
}

func (srv *HTTPServer) runSSL() (err error) {
	// Create TCP listener
	listener, err := net.Listen("tcp", srv.listenAddr)
	if err != nil {
		log.Fatalf("HTTPServer: Failed to bind to %s: %v", srv.listenAddr, err)
		close(srv.shutdownCh)
		return err
	}

	// Wrap with PROXY protocol listener (auto-detect mode)
	// This allows load balancers (nginx stream, HAProxy, AWS NLB) to pass original client IP
	// USE policy: auto-detect PROXY header, use if present, pass through if absent
	listener = &proxyproto.Listener{
		Listener: listener,
		Policy: func(upstream net.Addr) (proxyproto.Policy, error) {
			return proxyproto.USE, nil
		},
	}
	log.Infof("PROXY protocol auto-detection enabled")

	// Wrap with TLS
	tlsListener := tls.NewListener(listener, srv.server.TLSConfig)

	if err := srv.server.Serve(tlsListener); err != http.ErrServerClosed {
		log.Fatalf("HTTPServer: Failed to listen and serve (w/ TLS): %v", err)
		close(srv.shutdownCh)
		return err
	}
	return nil
}

func (srv *HTTPServer) runInsecure() (err error) {
	if err := srv.server.ListenAndServe(); err != http.ErrServerClosed {
		log.Fatalf("HTTPServer: Failed to listen and serve: %v", err)
		close(srv.shutdownCh)
		return err
	}
	return nil
}

func (srv *HTTPServer) AddGrpcRESTHandler(grpcHandler http.Handler) {
	srv.mux.Handle("/", grpcHandler)
}

// selectCertificate dynamically chooses between external and internal certificates
// based on the TLS handshake information
func (srv *HTTPServer) selectCertificate(clientHello *tls.ClientHelloInfo, externalCert, internalCert *tls.Certificate) (*tls.Certificate, error) {
	// For now, we can't easily determine if a client will present an internal certificate
	// during the initial handshake, so we need a different approach.

	// Strategy: Use ServerName from ClientHello to determine certificate
	// External clients will use hostname (loginmyriplane, etc.)
	// Internal clients will use myri_id as ServerName

	serverName := clientHello.ServerName
	log.Debugf("Certificate selection for ServerName: '%s' (length: %d)", serverName, len(serverName))

	// Check if static handler has a certificate for this hostname
	if srv.staticHandler != nil {
		hostCerts := srv.staticHandler.GetHostCertificates()
		if cert, ok := hostCerts[serverName]; ok {
			log.Debugf("Using static host certificate for: %s", serverName)
			return cert, nil
		}
	}

	// If ServerName looks like a myri_id (base64-like string without dots), use internal cert
	if serverName != "" && !strings.Contains(serverName, ".") && len(serverName) > 30 {
		// Likely a myri_id - use internal certificate
		log.Infof("Using internal certificate for myri_id ServerName: %s", serverName)
		return internalCert, nil
	}

	// Default to external certificate for hostname-based connections
	log.Debugf("Using external certificate for hostname ServerName: %s", serverName)
	return externalCert, nil
}

func (srv *HTTPServer) Start() (err error) {
	// go func() {
	// 	sErr := srv.cmx.Serve()
	// 	if sErr != nil {
	// 		log.Errorf("Failed to serve cmux")
	// 		srv.shutdownCh <- shutdownEv{src: CMUX_ERROR, err: sErr}
	// 	}
	// }()

	// go func() {
	// 	err := srv.grpcServer.Serve(srv.grpcL)
	// 	if err != nil {
	// 		log.Errorf("Failed to serve gRPC: %v", err)
	// 		srv.shutdownCh <- shutdownEv{src: GRPC_ERROR, err: err}
	// 	} else {
	// 		log.Debugf("gRPC server shut down gracefully")
	// 	}
	// }()

	if srv.server.TLSConfig != nil {
		log.Debugf("HTTPServer Start() using TLS")
		go func() {
			err = srv.runSSL()
			if err != nil {
				log.Errorf("FATAL: Shutting down: HTTPServer Start() using TLS: %v", err)
				os.Exit(1)
			}
		}()
	} else {
		log.Debugf("HTTPServer Start() using insecure")
		go func() {
			err = srv.runInsecure()
			if err != nil {
				log.Errorf("FATAL: Shutting down: HTTPServer Start() using insecure: %v", err)
				os.Exit(1)
			}
		}()
	}

	return
}

func (srv *HTTPServer) WaitForShutdown() {
	ev := <-srv.shutdownCh
	if ev.err != nil {
		log.Errorf("HTTP server shutdown: %v (%s)", ev, ev.err)
	} else {
		log.Debugf("HTTP server shut down gracefully")
	}
	// 	if err := srv.server.Shutdown(context.Background()); err != nil {
	// 	log.Debugf("HTTP server shutdown: %v", err)
	// }
	// log.Debugf("HTTP server shut down gracefully")
}

func (s *HTTPServer) StopServer() {
	if err := s.server.Shutdown(context.Background()); err != nil {
		log.Debugf("HTTP server shutdown: %v", err)
	}
}

func loadTLSCert(certFile, keyFile string) (cert tls.Certificate, err error) {
	cert, err = tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		err = fmt.Errorf("failed to load TLS certificate pair (%s,%s): %v", certFile, keyFile, err)
	}
	return
}

func (s *HTTPServer) GetCertPoolForServer() (pool *x509.CertPool, err error) {
	if s.opts.CertFile == "" {
		return nil, fmt.Errorf("no cert file provided")
	}
	pool, _, err = request.MakeCertPoolFromFile(s.opts.CertFile)
	return
}

func (s *HTTPServer) SetVersions(appversion string, buildtime string) {
	s.AppVersion = appversion
	s.BuildTime = buildtime
}

func (s *HTTPServer) getVersionHandler() http.HandlerFunc {
	h := func(w http.ResponseWriter, r *http.Request) {
		// set type html
		w.Header().Set("Content-Type", "text/html")
		ver := fmt.Sprintf("myriplane version: %s<br>myriplane lib: %s<br>Build time: %s", s.AppVersion, config.Version, s.BuildTime)
		_, _ = w.Write([]byte(ver))
	}
	return h
}

// clientIP extracts the client IP from an HTTP request.
// With PROXY protocol enabled, r.RemoteAddr contains the original client IP.
func clientIP(r *http.Request) string {
	// RemoteAddr is in "IP:port" format, extract just the IP
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		// Couldn't split, return as-is (might be just IP without port)
		return r.RemoteAddr
	}
	return ip
}

// package http

// import (
// 	"context"
// 	"crypto/tls"
// 	"crypto/x509"
// 	"fmt"
// 	"net"
// 	"net/http"
// 	"time"

// 	"github.com/soheilhy/cmux"
// 	"github.com/myriplane/config"
// 	"github.com/myriplane/log"
// 	"github.com/myriplane/pkg/utils/request"
// 	"google.golang.org/grpc"
// )

// const DEFAULT_TIMEOUT = 10 * time.Second
// const DEFAULT_LISTEN = ":8080"

// type HttpServerOpts struct {
// 	Timeout time.Duration
// 	// InsecureSkipVerify bool
// 	Debuglevel int
// 	RootCAFile string
// 	UseClient  *http.Client
// 	CertFile   string
// 	KeyFile    string
// 	ListenAddr string
// }

// func OptionListenAddr(listenAddr string) HttpServerOpts {
// 	return HttpServerOpts{ListenAddr: listenAddr}
// }

// func OptionRootCAFile(rootCAFile string) HttpServerOpts {
// 	return HttpServerOpts{RootCAFile: rootCAFile}
// }

// func OptionCertKeyFiles(certFile, keyFile string) HttpServerOpts {
// 	return HttpServerOpts{CertFile: certFile, KeyFile: keyFile}
// }

// func OptionDebuglevel(debuglevel int) HttpServerOpts {
// 	return HttpServerOpts{Debuglevel: debuglevel}
// }

// func OptionTimeout(timeout time.Duration) HttpServerOpts {
// 	return HttpServerOpts{Timeout: timeout}
// }

// func OptionUseClient(client *http.Client) HttpServerOpts {
// 	return HttpServerOpts{UseClient: client}
// }

// func DefaultOpts() HttpServerOpts {
// 	return HttpServerOpts{
// 		Timeout: DEFAULT_TIMEOUT,
// 	}
// }

// func MergeOpts(opts []HttpServerOpts) HttpServerOpts {
// 	merged := DefaultOpts()
// 	for _, opt := range opts {
// 		if opt.Timeout != 0 {
// 			merged.Timeout = opt.Timeout
// 		}
// 		if opt.Debuglevel > merged.Debuglevel {
// 			merged.Debuglevel = opt.Debuglevel
// 		}
// 		if opt.RootCAFile != "" {
// 			merged.RootCAFile = opt.RootCAFile
// 		}
// 		if opt.UseClient != nil {
// 			merged.UseClient = opt.UseClient
// 		}
// 		if opt.CertFile != "" {
// 			merged.CertFile = opt.CertFile
// 		}
// 		if opt.KeyFile != "" {
// 			merged.KeyFile = opt.KeyFile
// 		}
// 		if opt.ListenAddr != "" {
// 			merged.ListenAddr = opt.ListenAddr
// 		}
// 	}
// 	return merged
// }

// const GRPC_ERROR = 1
// const HTTP_ERROR = 2
// const CMUX_ERROR = 3

// type shutdownEv struct {
// 	src int
// 	err error
// }

// type HTTPServer struct {
// 	server     *http.Server
// 	grpcServer *grpc.Server
// 	listenAddr string
// 	// the mux which is used for everything except gRPC (true gRPC - not grpc-gateway)
// 	mux   *http.ServeMux
// 	cmx   cmux.CMux
// 	grpcL net.Listener
// 	httpL net.Listener
// 	// used to wait for shutdown
// 	shutdownCh chan shutdownEv
// 	// used by the /version handler - informational only
// 	AppVersion string
// 	BuildTime  string
// 	opts       HttpServerOpts
// }

// func (srv *HTTPServer) Mux() *http.ServeMux {
// 	return srv.mux
// }

// func (srv *HTTPServer) AttachGrpcServer(grpcServer *grpc.Server) {
// 	srv.grpcServer = grpcServer
// }

// func (srv *HTTPServer) GetAddr() string {
// 	return srv.server.Addr
// }

// func NewServer(opts ...HttpServerOpts) (srv *HTTPServer, err error) {

// 	srv = &HTTPServer{
// 		shutdownCh: make(chan shutdownEv),
// 		opts:       MergeOpts(opts),
// 	}
// 	srv.mux = http.NewServeMux()

// 	server := &http.Server{
// 		//Addr: DEFAULT_LISTEN,
// 		//		Handler: grpcHandlerOrPassFunc(),
// 		Handler: srv.mux,
// 	}

// 	if srv.opts.ListenAddr != "" {
// 		//		server.Addr = mergedOpts.ListenAddr
// 		srv.listenAddr = srv.opts.ListenAddr
// 	}
// 	if srv.opts.KeyFile != "" && srv.opts.CertFile != "" {
// 		if srv.listenAddr == "" {
// 			srv.listenAddr = ":443"
// 		}
// 	}
// 	if srv.listenAddr == "" {
// 		srv.listenAddr = DEFAULT_LISTEN
// 	}
// 	log.Debugf("HTTP server using %s", srv.listenAddr)
// 	srv.mux.HandleFunc("/version", srv.getVersionHandler())

// 	var l net.Listener
// 	if srv.opts.KeyFile != "" && srv.opts.CertFile != "" {
// 		tc := &tls.Config{
// 			Certificates: []tls.Certificate{loadTLSCert(srv.opts.CertFile, srv.opts.KeyFile)},
// 		}
// 		l, err = tls.Listen("tcp", srv.listenAddr, tc)
// 	} else {
// 		l, err = net.Listen("tcp", srv.listenAddr)
// 	}
// 	if err != nil {
// 		return nil, fmt.Errorf("failed to listen (cmux): %v", err)
// 	}

// 	srv.cmx = cmux.New(l)
// 	// README has this
// 	//	srv.grpcL = srv.cmx.Match(cmux.HTTP2HeaderField("content-type", "application/grpc"))
// 	// but it has been updated in a pull request, but not merged
// 	// https://github.com/soheilhy/cmux/pull/90/commits/e885ea5a5a23da7fd80f953d13c3c79c11f3f983
// 	// For debugging grpc, these env vars are useful:  GRPC_GO_LOG_VERBOSITY_LEVEL=99 GRPC_GO_LOG_SEVERITY_LEVEL=info
// 	srv.grpcL = srv.cmx.MatchWithWriters(cmux.HTTP2MatchHeaderFieldSendSettings("content-type", "application/grpc"))
// 	srv.httpL = srv.cmx.Match(cmux.Any())

// 	srv.server = server
// 	return
// }

// // func (srv *HTTPServer) runSSL() {
// // 	if err := srv.server.ListenAndServeTLS("", ""); err != http.ErrServerClosed {
// // 		log.Fatalf("HTTPServer: Failed to listen and serve (w/ TLS): %v", err)
// // 		close(srv.shutdownCh)
// // 	}
// // }

// // func (srv *HTTPServer) runInsecure() {
// // 	if err := srv.server.ListenAndServe(); err != http.ErrServerClosed {
// // 		log.Fatalf("HTTPServer: Failed to listen and serve: %v", err)
// // 		close(srv.shutdownCh)
// // 	}
// // }

// func (srv *HTTPServer) AddGrpcHandler(grpcHandler http.Handler) {
// 	srv.mux.Handle("/", grpcHandler)
// }

// func (srv *HTTPServer) Start() (err error) {
// 	go func() {
// 		sErr := srv.cmx.Serve()
// 		if sErr != nil {
// 			log.Errorf("Failed to serve cmux")
// 			srv.shutdownCh <- shutdownEv{src: CMUX_ERROR, err: sErr}
// 		}
// 	}()

// 	go func() {
// 		err := srv.grpcServer.Serve(srv.grpcL)
// 		if err != nil {
// 			log.Errorf("Failed to serve gRPC: %v", err)
// 			srv.shutdownCh <- shutdownEv{src: GRPC_ERROR, err: err}
// 		} else {
// 			log.Debugf("gRPC server shut down gracefully")
// 		}
// 	}()

// 	go func() {
// 		err := srv.server.Serve(srv.httpL)
// 		if err != nil {
// 			log.Errorf("Failed to serve HTTP: %+v", err)
// 			srv.shutdownCh <- shutdownEv{src: HTTP_ERROR, err: err}
// 		} else {
// 			log.Debugf("HTTP server shut down gracefully")
// 		}
// 	}()

// 	// gRPC-Gateway or other HTTP2 features would go here
// 	// if srv.server.TLSConfig != nil {
// 	// 	go srv.runSSL()
// 	// } else {
// 	// 	go srv.runInsecure()
// 	// }

// 	return
// }

// func (srv *HTTPServer) WaitForShutdown() {
// 	ev := <-srv.shutdownCh
// 	if ev.err != nil {
// 		log.Errorf("HTTP server shutdown: %v (%s)", ev, ev.err)
// 	} else {
// 		log.Debugf("HTTP server shut down gracefully")
// 	}
// 	// 	if err := srv.server.Shutdown(context.Background()); err != nil {
// 	// 	log.Debugf("HTTP server shutdown: %v", err)
// 	// }
// 	// log.Debugf("HTTP server shut down gracefully")
// }

// func (s *HTTPServer) StopServer() {
// 	if err := s.server.Shutdown(context.Background()); err != nil {
// 		log.Debugf("HTTP server shutdown: %v", err)
// 	}
// }

// func loadTLSCert(certFile, keyFile string) tls.Certificate {
// 	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
// 	if err != nil {
// 		log.Fatalf("failed to load TLS certificate: %v", err)
// 	}
// 	return cert
// }

// func (s *HTTPServer) GetCertPoolForServer() (pool *x509.CertPool, err error) {
// 	if s.opts.CertFile == "" {
// 		return nil, fmt.Errorf("no cert file provided")
// 	}
// 	pool, _, err = request.MakeCertPoolFromFile(s.opts.CertFile)
// 	return
// }

// func (s *HTTPServer) SetVersions(appversion string, buildtime string) {
// 	s.AppVersion = appversion
// 	s.BuildTime = buildtime
// }

// func (s *HTTPServer) getVersionHandler() http.HandlerFunc {
// 	h := func(w http.ResponseWriter, r *http.Request) {
// 		// set type html
// 		w.Header().Set("Content-Type", "text/html")
// 		ver := fmt.Sprintf("myriplane version: %s<br>myriplane lib: %s<br>Build time: %s", s.AppVersion, config.Version, s.BuildTime)
// 		w.Write([]byte(ver))
// 	}
// 	return h
// }
