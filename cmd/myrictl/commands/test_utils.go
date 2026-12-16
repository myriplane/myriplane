// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
)

// generateTestCertificate generates a self-signed certificate
func generateTestCertificate() (tls.Certificate, error) {
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("failed to generate private key: %v", err)
	}

	template := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject: pkix.Name{
			CommonName: "localhost",
		},
		NotBefore:             time.Now(),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:              []string{"localhost"},
	}

	derBytes, err := x509.CreateCertificate(rand.Reader, &template, &template, &privateKey.PublicKey, privateKey)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("failed to create certificate: %v", err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: derBytes})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(privateKey)})

	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("failed to create X509 key pair: %v", err)
	}

	return cert, nil
}

func printTestHeader(name string) {
	fmt.Printf("\n🔍 Running Test: %s\n", name)
	fmt.Println("----------------------------------------")
}

func printTestFooter() {
	fmt.Println("----------------------------------------")
}

// SetupGRPCTestServer creates and starts a gRPC test server with TLS
// Parameters:
// - t: testing.T instance
// - cert: TLS certificate
// - registerServices: function to register services on the gRPC server
// - useHTTPSPrefix: if true, returns URL with https:// prefix, otherwise uses grpc://
func SetupGRPCTestServer(t *testing.T, cert tls.Certificate, registerServices func(*grpc.Server), useHTTPSPrefix bool) (string, func()) {
	t.Helper()

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err, "Failed to create TCP listener")

	serverCreds := credentials.NewTLS(&tls.Config{
		Certificates: []tls.Certificate{cert},
		ClientAuth:   tls.NoClientCert,
	})
	grpcServer := grpc.NewServer(grpc.Creds(serverCreds))

	registerServices(grpcServer)

	serverErrCh := make(chan error, 1)
	go func() {
		if err := grpcServer.Serve(lis); err != nil && err != grpc.ErrServerStopped {
			serverErrCh <- err
		}
		close(serverErrCh)
	}()

	time.Sleep(100 * time.Millisecond)

	addr := lis.Addr().String()
	t.Logf("Started gRPC test server on %s", addr)

	cleanup := func() {
		grpcServer.Stop()
		_ = lis.Close()
	}

	prefix := "grpc://"
	if useHTTPSPrefix {
		prefix = "https://"
	}

	return fmt.Sprintf("%s%s", prefix, addr), cleanup
}

func SetupGRPCTestServerIPv6(t *testing.T, cert tls.Certificate, registerServices func(*grpc.Server), useHTTPSPrefix bool) (string, func()) {
	t.Helper()

	lis, err := net.Listen("tcp6", "[::1]:0")
	require.NoError(t, err, "Failed to create TCP listener")

	serverCreds := credentials.NewTLS(&tls.Config{
		Certificates: []tls.Certificate{cert},
		ClientAuth:   tls.NoClientCert,
	})
	grpcServer := grpc.NewServer(grpc.Creds(serverCreds))

	registerServices(grpcServer)

	serverErrCh := make(chan error, 1)
	go func() {
		if err := grpcServer.Serve(lis); err != nil && err != grpc.ErrServerStopped {
			serverErrCh <- err
		}
		close(serverErrCh)
	}()

	time.Sleep(100 * time.Millisecond)

	addr := lis.Addr().String()
	t.Logf("Started gRPC test server on %s", addr)

	cleanup := func() {
		grpcServer.Stop()
		_ = lis.Close()
	}

	prefix := "grpc://"
	if useHTTPSPrefix {
		prefix = "https://"
	}

	return fmt.Sprintf("%s%s", prefix, addr), cleanup
}
