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

	"github.com/myriplane/pkg/concurrency/leader"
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
	defer func() {
		if closeErr := cli.Close(); closeErr != nil {
			log.Printf("failed to close etcd client: %v", closeErr)
		}
	}()

	// Define the leader election configuration
	config := leader.LeaderElectionConfig{
		Client:      cli,
		ElectionKey: "/example-election",
		//		PodName:     os.Getenv("POD_NAME"),
		OnStartedLeading: func(ctx context.Context) {
			fmt.Println("I am the leader")
		},
		OnStoppedLeading: func() {
			fmt.Println("I am no longer the leader")
		},
		OnNewLeader: func(identity string) {
			fmt.Printf("New leader elected: %s\n", identity)
		},
	}

	// Create a new leader elector
	leaderElector, err := leader.NewLeaderElector(config)
	if err != nil {
		log.Fatalf("Error creating leader elector: %v", err)
	}

	go func() {
		// wait 20 seconds
		time.Sleep(20 * time.Second)
		// Resign as leader
		fmt.Printf("Resigning as leader and stopp election thread.")
		leaderElector.ResignAndStop()
		// this process may immediately become the leader again
		// because of
	}()

	// Run the leader election process
	leaderElector.Run()
}
