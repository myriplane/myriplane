// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"log"
	"math/big"
	"net"
	"os"
	"time"
)

const (
	certDir   = "./certs"
	bitSize   = 2048
	validFor  = 365 * 24 * time.Hour
	caSubject = "MyCA"
)

func main() {
	err := os.MkdirAll(certDir, 0755)
	if err != nil {
		log.Fatalf("failed to create cert directory: %s", err)
	}

	// Generate CA certificate
	caCert, caKey := generateCA()

	// Generate server certificate with IPv4 and IPv6 addresses
	generateCert("server", []string{"127.0.0.1", "::1", "localhost"}, caCert, caKey)

	// Generate client certificate with IPv4 and IPv6 addresses
	generateCert("client", []string{"127.0.0.1", "::1", "localhost"}, caCert, caKey)
}

func generateCA() (*x509.Certificate, *rsa.PrivateKey) {
	ca := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject: pkix.Name{
			Organization: []string{"MyCA"},
		},
		NotBefore:             time.Now(),
		NotAfter:              time.Now().Add(validFor),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}

	caKey, _ := rsa.GenerateKey(rand.Reader, bitSize)
	caCertDER, _ := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)

	saveCert(caCertDER, "ca")
	saveKey(caKey, "ca")

	return ca, caKey
}

func generateCert(name string, hosts []string, caCert *x509.Certificate, caKey *rsa.PrivateKey) {
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject: pkix.Name{
			Organization: []string{"MyOrganization"},
			CommonName:   name,
		},
		NotBefore:   time.Now(),
		NotAfter:    time.Now().Add(validFor),
		KeyUsage:    x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
	}

	for _, h := range hosts {
		if ip := net.ParseIP(h); ip != nil {
			cert.IPAddresses = append(cert.IPAddresses, ip)
		} else {
			cert.DNSNames = append(cert.DNSNames, h)
		}
	}

	certKey, _ := rsa.GenerateKey(rand.Reader, bitSize)
	certDER, _ := x509.CreateCertificate(rand.Reader, cert, caCert, &certKey.PublicKey, caKey)

	saveCert(certDER, name)
	saveKey(certKey, name)
}

func saveCert(derBytes []byte, name string) {
	certOut, err := os.Create(fmt.Sprintf("%s/%s.crt", certDir, name))
	if err != nil {
		log.Fatalf("failed to open %s.crt for writing: %s", name, err)
	}
	defer func() {
		if closeErr := certOut.Close(); closeErr != nil {
			log.Printf("failed to close %s.crt: %s", name, closeErr)
		}
	}()
	err = pem.Encode(certOut, &pem.Block{Type: "CERTIFICATE", Bytes: derBytes})
	if err != nil {
		log.Fatalf("failed to write data to %s.crt: %s", name, err)
	}
}

func saveKey(key *rsa.PrivateKey, name string) {
	keyOut, err := os.Create(fmt.Sprintf("%s/%s.key", certDir, name))
	if err != nil {
		log.Fatalf("failed to open %s.key for writing: %s", name, err)
	}
	defer func() {
		if closeErr := keyOut.Close(); closeErr != nil {
			log.Printf("failed to close %s.key: %s", name, closeErr)
		}
	}()
	err = pem.Encode(keyOut, &pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	if err != nil {
		log.Fatalf("failed to write data to %s.key: %s", name, err)
	}
}
