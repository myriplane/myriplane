// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	etcdv3 "go.etcd.io/etcd/client/v3"
)

func main() {
	if len(os.Args) < 2 {
		log.Fatalf("Usage: %s <certDir>", os.Args[0])
	}

	certDir := os.Args[1]

	// Load CA certificate
	caCertPath := filepath.Clean(filepath.Join(certDir, "ca.crt"))
	caCert, err := os.ReadFile(caCertPath) // #nosec G703 -- path comes from operator-provided CLI flags/environment of a dev/test tool
	if err != nil {
		log.Fatalf("failed to read CA certificate: %v", err)
	}
	caCertPool := x509.NewCertPool()
	caCertPool.AppendCertsFromPEM(caCert)

	// Load client certificate
	clientCertPath := filepath.Join(certDir, "client.crt")
	clientKeyPath := filepath.Join(certDir, "client.key")
	cert, err := tls.LoadX509KeyPair(clientCertPath, clientKeyPath)
	if err != nil {
		log.Fatalf("failed to load client certificate: %v", err)
	}

	// Setup TLS configuration
	tlsConfig := &tls.Config{
		Certificates: []tls.Certificate{cert},
		RootCAs:      caCertPool,
	}

	// Connect to etcd
	cli, err := etcdv3.New(etcdv3.Config{
		Endpoints:   []string{"https://etcd0:2379", "https://etcd1:2379", "https://etcd2:2379"},
		DialTimeout: 5 * time.Second,
		TLS:         tlsConfig,
	})
	if err != nil {
		log.Fatalf("failed to connect to etcd: %v", err)
	}
	defer func() { _ = cli.Close() }()

	// Set a key-value pair
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	key := "sample_key"
	value := "sample_value"
	_, err = cli.Put(ctx, key, value)
	if err != nil {
		log.Fatalf("failed to set key-value pair: %v", err)
	}
	fmt.Printf("Successfully set key-value pair: %s = %s\n", key, value)

	// Get the key-value pair
	resp, err := cli.Get(ctx, key)
	if err != nil {
		log.Fatalf("failed to get key-value pair: %v", err)
	}
	for _, kv := range resp.Kvs {
		fmt.Printf("Retrieved key-value pair: %s = %s\n", kv.Key, kv.Value)
	}

	// Create a lease with a TTL of 10 seconds
	lease, err := cli.Grant(context.TODO(), 20)
	if err != nil {
		log.Fatalf("Error creating lease: %v", err)
	}

	// Put a key with the lease
	_, err = cli.Put(context.TODO(), "my-key", "my-value", etcdv3.WithLease(lease.ID))
	if err != nil {
		log.Fatalf("Error putting key: %v", err)
	}

	// Keep the lease alive
	ch, kaerr := cli.KeepAlive(context.TODO(), lease.ID)
	if kaerr != nil {
		log.Fatalf("Error keeping lease alive: %v", kaerr)
	}

	// Handle keep-alive responses
	go func() {
		for ka := range ch {
			fmt.Printf("Lease keep-alive response received: ID=%v TTL=%v\n", ka.ID, ka.TTL)
		}
	}()

	// Let the lease go after 1 minute
	time.Sleep(1 * time.Minute)

	// Revoke the lease to let it expire
	_, err = cli.Revoke(context.TODO(), lease.ID)
	if err != nil {
		log.Fatalf("Error revoking lease: %v", err)
	}

	fmt.Println("Lease revoked, key should expire shortly")

	// Wait a bit to ensure the key has expired
	time.Sleep(15 * time.Second)

	// Try to get the key to confirm it has expired
	resp, err = cli.Get(context.TODO(), "my-key")
	if err != nil {
		log.Fatalf("Error getting key: %v", err)
	}

	if len(resp.Kvs) == 0 {
		fmt.Println("Key has expired as expected")
	} else {
		fmt.Printf("Key still exists: %s\n", resp.Kvs[0].Value)
	}

}
