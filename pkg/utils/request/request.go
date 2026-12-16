// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package request

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"os"
	"time"

	urllib "net/url"

	"github.com/myriplane/log"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
)

const DEFAULT_TIMEOUT = 10 * time.Second

// MyriReqHttpError is a type for detailed error messages
type MyriReqHttpError struct {
	Message string
	Code    int
	// a response body on the error if available
	Body string
}

func (e *MyriReqHttpError) Error() string {
	if e.Body != "" {
		return fmt.Sprintf("Code: %d, Message: %s\nResponse: %s", e.Code, e.Message, e.Body)
	}
	return fmt.Sprintf("Code: %d, Message: %s", e.Code, e.Message)
}

type MyriReqOpts struct {
	Timeout              time.Duration
	InsecureSkipVerify   bool
	Debuglevel           int
	ServerCertPath       string
	AuthToken            string // a string put into the 'authorization' header
	DisableServiceConfig bool   // grpc.WithDisableServiceConfig(true)
	// DontSend means that a factory will be returned which will never actually send a request
	DontSend bool
}

func OptionServerCertPath(serverCertPath string) MyriReqOpts {
	return MyriReqOpts{ServerCertPath: serverCertPath}
}

func OptionInsecureSkipVerify() MyriReqOpts {
	return MyriReqOpts{InsecureSkipVerify: true}
}

func OptionDebuglevel(debuglevel int) MyriReqOpts {
	return MyriReqOpts{Debuglevel: debuglevel}
}

func OptionTimeout(timeout time.Duration) MyriReqOpts {
	return MyriReqOpts{Timeout: timeout}
}

func OptionDisableServiceConfig() MyriReqOpts {
	return MyriReqOpts{DisableServiceConfig: true}
}

func DefaultOpts() MyriReqOpts {
	return MyriReqOpts{Timeout: DEFAULT_TIMEOUT}
}

func OptionAuth(authtoken string) MyriReqOpts {
	return MyriReqOpts{AuthToken: authtoken}
}

func OptionDontSend() MyriReqOpts {
	return MyriReqOpts{DontSend: true}
}

func MergeOpts(opts []MyriReqOpts) MyriReqOpts {
	merged := DefaultOpts()
	for _, opt := range opts {
		if opt.Timeout != 0 {
			merged.Timeout = opt.Timeout
		}
		if opt.InsecureSkipVerify {
			merged.InsecureSkipVerify = true
		}
		if opt.Debuglevel > 0 {
			merged.Debuglevel = opt.Debuglevel
		}
		if opt.ServerCertPath != "" {
			merged.ServerCertPath = opt.ServerCertPath
		}
		if opt.AuthToken != "" {
			merged.AuthToken = opt.AuthToken
		}
		if opt.DisableServiceConfig {
			merged.DisableServiceConfig = true
		}
		if opt.DontSend {
			merged.DontSend = true
		}
	}
	return merged
}

func OverrideOpts(opts MyriReqOpts, override MyriReqOpts) MyriReqOpts {
	if override.Timeout != 0 {
		opts.Timeout = override.Timeout
	}
	if override.InsecureSkipVerify {
		opts.InsecureSkipVerify = override.InsecureSkipVerify
	}
	if override.Debuglevel > 0 {
		opts.Debuglevel = override.Debuglevel
	}
	if override.ServerCertPath != "" {
		opts.ServerCertPath = override.ServerCertPath
	}
	if override.AuthToken != "" {
		opts.AuthToken = override.AuthToken
	}
	if override.DontSend {
		opts.DontSend = override.DontSend
	}
	opts.DisableServiceConfig = override.DisableServiceConfig
	return opts
}

// Returns a http.Client with the root CAs from the given file
// and a custom timeout for the client
func HttpClientForRootCAs(rootCAs string, timeoutseconds int) (*http.Client, error) {
	tlsConfig := tls.Config{RootCAs: x509.NewCertPool()}
	rootCABytes, err := os.ReadFile(rootCAs)
	if err != nil {
		return nil, fmt.Errorf("failed to read root-ca: %v", err)
	}
	if !tlsConfig.RootCAs.AppendCertsFromPEM(rootCABytes) {
		return nil, fmt.Errorf("no certs found in root CA file %q", rootCAs)
	}
	expectcontinuetimeout := timeoutseconds / 10
	if expectcontinuetimeout < 1 {
		expectcontinuetimeout = 1
	}
	return &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tlsConfig,
			Proxy:           http.ProxyFromEnvironment,
			Dial: (&net.Dialer{
				Timeout:   3 * time.Duration(timeoutseconds) * time.Second,
				KeepAlive: 3 * time.Duration(timeoutseconds) * time.Second,
			}).Dial,
			TLSHandshakeTimeout:   time.Duration(timeoutseconds) * time.Second,
			ExpectContinueTimeout: time.Duration(expectcontinuetimeout) * time.Second,
		},
	}, nil
}

// A request factory that can be used to create requests with the same options
type ReqFactory struct {
	Opts     MyriReqOpts
	serverCA []byte
	certPool *x509.CertPool
}

func MakeCertPoolFromFile(fname string) (pool *x509.CertPool, certbytes []byte, err error) {
	certbytes, err = os.ReadFile(fname)
	if err != nil {
		log.Errorf("failed to read server certificate (%s): %v", fname, err)
		err = fmt.Errorf("failed to read server certificate (%s): %v", fname, err)
		return
	}

	// Create a CertPool and add the server's certificate to it
	pool = x509.NewCertPool()
	if ok := pool.AppendCertsFromPEM(certbytes); !ok {
		log.Errorf("failed to append server certificate to cert pool")
		err = fmt.Errorf("failed to append server certificate to cert pool")
	}
	return
}

func NewReqFactory(opts ...MyriReqOpts) (ret *ReqFactory, err error) {
	ret = &ReqFactory{Opts: MergeOpts(opts)}
	if ret.Opts.ServerCertPath != "" {
		ret.certPool, ret.serverCA, err = MakeCertPoolFromFile(ret.Opts.ServerCertPath)
	}
	return
}

func (rf *ReqFactory) MakeTLSCredentials() (creds *tls.Config) {
	creds = &tls.Config{}
	if rf.certPool != nil {
		creds.RootCAs = rf.certPool
	}
	if rf.Opts.InsecureSkipVerify {
		creds.InsecureSkipVerify = true // #nosec G402 -- InsecureSkipVerify is only enabled by an explicit operator option
	}
	return
}

func (rf *ReqFactory) authInterceptor() grpc.UnaryClientInterceptor {
	return func(
		ctx context.Context,
		method string,
		req interface{},
		reply interface{},
		cc *grpc.ClientConn,
		invoker grpc.UnaryInvoker,
		opts ...grpc.CallOption,
	) error {
		if rf.Opts.Debuglevel > 0 {
			log.Debugf("GRPC: Interceptor")
		}
		// Add the JWT to the request metadata
		md := metadata.Pairs("authorization", rf.Opts.AuthToken)
		ctx = metadata.NewOutgoingContext(ctx, md)
		return invoker(ctx, method, req, reply, cc, opts...)
	}
}

func (rf *ReqFactory) GetGRPCConn(url string) (conn *grpc.ClientConn, err error) {
	u, err := urllib.Parse(url)
	if err != nil {
		return nil, fmt.Errorf("failed to parse url: %v", err)
	}
	addr := u.Host
	if u.Port() == "" {
		if u.Scheme == "https" {
			addr = fmt.Sprintf("%s:443", addr)
		} else {
			addr = fmt.Sprintf("%s:80", addr)
		}
	}
	// log.Debugf("GRPC: u  %+v", addr)
	// log.Debugf("Scheme:", u.Scheme)
	// log.Debugf("Host:", u.Host)
	// log.Debugf("Port:", u.Port())
	// log.Debugf("machine:", u.Hostname())
	// log.Debugf("Path:", u.Path)
	// log.Debugf("Query:", u.RawQuery)
	// log.Debugf("Fragment:", u.Fragment)
	creds := rf.MakeTLSCredentials()
	if rf.Opts.AuthToken != "" {
		if rf.Opts.Debuglevel > 0 {
			log.Debugf("GRPC (w/ auth): Connecting to %s", addr)
		}
		grpcdialopts := []grpc.DialOption{grpc.WithTransportCredentials(credentials.NewTLS(creds)), grpc.WithUnaryInterceptor(rf.authInterceptor())}
		if rf.Opts.DisableServiceConfig {
			if rf.Opts.Debuglevel > 0 {
				log.Debugf("GRPC: Disabling service config")
			}
			grpcdialopts = append(grpcdialopts, grpc.WithDisableServiceConfig())
		}
		conn, err = grpc.NewClient(addr, grpcdialopts...)
		if err != nil {
			return nil, fmt.Errorf("failed to connect to server (%s): %v", addr, err)
		}
		return conn, nil
	} else {
		if rf.Opts.Debuglevel > 0 {
			log.Debugf("GRPC: Connecting to %s", addr)
		}
		grpcdialopts := []grpc.DialOption{grpc.WithTransportCredentials(credentials.NewTLS(creds))}
		if rf.Opts.DisableServiceConfig {
			if rf.Opts.Debuglevel > 0 {
				log.Debugf("GRPC: Disabling service config")
			}
			grpcdialopts = append(grpcdialopts, grpc.WithDisableServiceConfig())
		}
		conn, err = grpc.NewClient(addr, grpcdialopts...)
		if err != nil {
			return nil, fmt.Errorf("failed to connect to server (%s): %v", addr, err)
		}
		return conn, nil
	}
	// if rf.Opts.Debuglevel > 1 {
	// 	log.Debugf("GRPC: Dialing... to %s", addr)
	// }
	//	grpc.Dial(addr, )
}

func (rf *ReqFactory) HaveAuth() bool {
	return rf.Opts.AuthToken != ""
}

func (rf *ReqFactory) Token() string {
	return rf.Opts.AuthToken
}

// SendRequest sends a request with a JSON payload and handles exceptions
func (rf *ReqFactory) Send(ctx context.Context, method string, url string, payload interface{}, opts ...MyriReqOpts) (*http.Response, error) {
	fopts := rf.Opts
	myopts := MergeOpts(opts)
	fopts = OverrideOpts(fopts, myopts)
	if fopts.Debuglevel > 0 {
		log.Debugf("Debug request...")
	}
	// Marshal the payload into JSON
	jsonData, err := json.Marshal(payload)
	if err != nil {
		return nil, &MyriReqHttpError{Message: "Failed to marshal payload", Code: http.StatusInternalServerError}
	}

	certPool := rf.certPool
	// use an override cert is provided
	if myopts.ServerCertPath != "" {
		certPool, _, err = MakeCertPoolFromFile(myopts.ServerCertPath)
		if err != nil {
			return nil, err
		}
	}

	if fopts.Debuglevel > 0 {
		log.Debugf("Sending request to %s with payload: %s", url, string(jsonData))
	}

	// Create a new request with context
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, &MyriReqHttpError{Message: "Failed to create request", Code: http.StatusInternalServerError}
	}
	req.Header.Set("Content-Type", "application/json")
	if rf.Opts.AuthToken != "" {
		req.Header.Set("authorization", "Bearer "+rf.Opts.AuthToken)
	}

	// Initialize the HTTP client
	//	client := &http.Client{}

	transport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   fopts.Timeout, // Timeout for establishing a TCP connection
			KeepAlive: 3 * fopts.Timeout,
		}).DialContext,
		TLSHandshakeTimeout: 10 * time.Second,                                          // Timeout for TLS handshake
		TLSClientConfig:     &tls.Config{InsecureSkipVerify: fopts.InsecureSkipVerify}, // Disable TLS certificate verification
	}

	if certPool != nil {
		if fopts.Debuglevel > 0 {
			log.Debugf("Using custom cert pool")
		}
		transport.TLSClientConfig.RootCAs = certPool
	}

	// Initialize the HTTP client with the custom transport
	httpclient := &http.Client{
		Transport: transport,
		Timeout:   3 * fopts.Timeout * time.Second, // Overall timeout for the request
	}
	if fopts.Debuglevel > 1 {
		httpclient.Transport = CreateDebugTransport(httpclient.Transport, fopts.DontSend)
	}

	// Send the request
	resp, err := httpclient.Do(req)
	if err != nil {
		// Handle context timeout
		if errors.Is(err, context.DeadlineExceeded) {
			if fopts.Debuglevel > 0 {
				log.Debugf("ctx: Request timed out")
			}
			return nil, &MyriReqHttpError{Message: "Request timed out", Code: http.StatusGatewayTimeout}
		}
		// Handle DNS errors
		if dnsErr, ok := err.(*net.DNSError); ok {
			return nil, &MyriReqHttpError{
				Message: fmt.Sprintf("Failed to resolve host %s: %v", dnsErr.Name, dnsErr.Err),
				Code:    http.StatusBadGateway,
			}
		}
		// Handle other network errors
		if netErr, ok := err.(*net.OpError); ok {
			return nil, &MyriReqHttpError{
				Message: fmt.Sprintf("Network error: %v", netErr.Err),
				Code:    http.StatusBadGateway,
			}
		}
		// Handle other request errors
		return nil, &MyriReqHttpError{
			Message: fmt.Sprintf("Server temporarily unavailable (503): %v", err),
			Code:    http.StatusServiceUnavailable,
		}
	}

	// Check for non-2xx status codes
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer func() { _ = resp.Body.Close() }()
		ret := &MyriReqHttpError{Message: fmt.Sprintf("Received non-2xx status code: %d", resp.StatusCode), Code: resp.StatusCode}
		if resp.Body != nil {
			bodyBytes, err := io.ReadAll(resp.Body)
			if err != nil {
				log.Errorf("Failed to read response body: %v", err)
			} else {
				ret.Body = string(bodyBytes)
			}
		}
		return nil, ret
	}

	return resp, nil
}

type DebugTransport struct {
	t        http.RoundTripper
	dontSend bool
}

func CreateDebugTransport(t http.RoundTripper, nosend bool) DebugTransport {
	return DebugTransport{t: t, dontSend: nosend}
}

func (d DebugTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	reqDump, err := httputil.DumpRequest(req, true)
	if err != nil {
		return nil, err
	}
	log.Debugf("[->%s] %s", req.Host, reqDump)
	if d.dontSend {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewBufferString("DIDNTSEND"))}, nil
	}
	if d.t == nil {
		log.Errorf("No transport!! Will fail.")
	}
	//	resp, err := d.t.RoundTrip(req)
	resp, err := d.t.RoundTrip(req)
	if err != nil {
		log.Debugf("Error in roundtrip: %v", err)
		return nil, err
	}

	respDump, err := httputil.DumpResponse(resp, true)
	if err != nil {
		_ = resp.Body.Close()
		return nil, err
	}
	log.Debugf("[%s->] %s", resp.Request.Host, respDump)
	return resp, nil
}

// NewRequestWithForm creates a new HTTP request with form data and debugging capabilities
func (rf *ReqFactory) NewRequestWithForm(ctx context.Context, method string, url string, formData map[string]string, opts ...MyriReqOpts) (*http.Request, *http.Client, error) {
	fopts := rf.Opts
	myopts := MergeOpts(opts)
	fopts = OverrideOpts(fopts, myopts)

	if fopts.Debuglevel > 0 {
		log.Debugf("Creating %s request to %s with form data", method, url)
	}

	// Convert form data to URL-encoded format
	formValues := urllib.Values{}
	for key, value := range formData {
		formValues.Set(key, value)
	}
	formBody := formValues.Encode()

	if fopts.Debuglevel > 1 {
		log.Debugf("Form data: %s", formBody)
	}

	// Create the request
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewBufferString(formBody))
	if err != nil {
		return nil, nil, &MyriReqHttpError{Message: "Failed to create request", Code: http.StatusInternalServerError}
	}

	// Set form content type
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	// Add auth header if available
	if fopts.AuthToken != "" {
		req.Header.Set("Authorization", "Bearer "+fopts.AuthToken)
	}

	// Create HTTP client with debugging if needed
	certPool := rf.certPool
	// use an override cert if provided
	if myopts.ServerCertPath != "" {
		certPool, _, err = MakeCertPoolFromFile(myopts.ServerCertPath)
		if err != nil {
			return nil, nil, err
		}
	}

	transport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   fopts.Timeout,
			KeepAlive: 3 * fopts.Timeout,
		}).DialContext,
		TLSHandshakeTimeout: 10 * time.Second,
		TLSClientConfig:     &tls.Config{InsecureSkipVerify: fopts.InsecureSkipVerify},
	}

	if certPool != nil {
		if fopts.Debuglevel > 0 {
			log.Debugf("Using custom cert pool")
		}
		transport.TLSClientConfig.RootCAs = certPool
	}

	client := &http.Client{
		Transport: transport,
		Timeout:   3 * fopts.Timeout,
	}

	// Add debug transport if debugging level is high enough
	if fopts.Debuglevel > 1 {
		client.Transport = CreateDebugTransport(client.Transport, fopts.DontSend)
	}

	return req, client, nil
}
