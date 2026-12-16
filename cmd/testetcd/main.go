// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/myriplane/cmd/testetcd/examplepb"

	etcdv3 "go.etcd.io/etcd/client/v3"
	"google.golang.org/protobuf/proto"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/serializer"

	"k8s.io/apiserver/pkg/server"
	"k8s.io/apiserver/pkg/server/options"
)

// Example structure for storing in etcd
type Example struct {
	Host  string `json:"host"`
	Count int    `json:"count"`
}

var cli *etcdv3.Client

func main() {
	useTLS := flag.Bool("tls", false, "Use TLS for etcd connection")
	endpoint := flag.String("endpoint", "localhost:2379", "etcd endpoint")
	flag.Parse()

	var err error

	if *useTLS {
		caCert, err := os.ReadFile("/etc/etcd/ca.crt")
		if err != nil {
			log.Fatalf("failed to read CA certificate: %v", err)
		}
		caCertPool := x509.NewCertPool()
		caCertPool.AppendCertsFromPEM(caCert)

		cert, err := tls.LoadX509KeyPair("/etc/etcd/app.crt", "/etc/etcd/app.key")
		if err != nil {
			log.Fatalf("failed to load client certificate: %v", err)
		}

		tlsConfig := &tls.Config{
			Certificates: []tls.Certificate{cert},
			RootCAs:      caCertPool,
		}

		cli, err = etcdv3.New(etcdv3.Config{
			Endpoints:   []string{fmt.Sprintf("https://%s", *endpoint)},
			DialTimeout: 5 * time.Second,
			TLS:         tlsConfig,
		})
		if err != nil {
			log.Fatalf("failed to etcdv3.New for endpoint %s: %v", *endpoint, err)
		}
	} else {
		cli, err = etcdv3.New(etcdv3.Config{
			Endpoints:   []string{fmt.Sprintf("http://%s", *endpoint)},
			DialTimeout: 5 * time.Second,
		})
	}

	if err != nil {
		log.Fatalf("failed to connect to etcd: %v", err)
	}
	defer func() { _ = cli.Close() }()

	// Create a new Scheme for the API server
	scheme := runtime.NewScheme()
	codecs := serializer.NewCodecFactory(scheme)

	// Set up API server options
	secureServingOptions := options.SecureServingOptions{
		// leave unspecified to use IPv4 or IPv6 based on the endpoint
		//		BindAddress: net.ParseIP("0.0.0.0"),
		BindPort: 8443,
		ServerCert: options.GeneratableKeyCert{
			CertKey: options.CertKey{
				CertFile: "server.crt",
				KeyFile:  "server.key",
			},
		},
	}
	secureServingInfo := &server.SecureServingInfo{}
	secureServingInfoPtr := &secureServingInfo
	if err := secureServingOptions.ApplyTo(secureServingInfoPtr); err != nil {
		log.Fatalf("failed to apply secure serving options: %v", err)
	}

	config := server.NewConfig(codecs)
	config.SecureServing = secureServingInfo

	// Set up the handler
	http.HandleFunc("/set", setHandler)

	// Start the server
	stopCh := server.SetupSignalHandler()
	genericAPIServer, err := config.Complete(nil).New("example-apiserver", server.NewEmptyDelegate())
	if err != nil {
		log.Fatalf("failed to create server: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-stopCh
		cancel()
	}()

	go func() {
		prepared := genericAPIServer.PrepareRun()
		if err := prepared.RunWithContext(ctx); err != nil {
			log.Fatalf("failed to run server: %v", err)
		}
	}()

	// Block until stopCh receives a signal
	<-stopCh
}

func setHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Unsupported method", http.StatusMethodNotAllowed)
		return
	}

	var example Example
	if err := json.NewDecoder(r.Body).Decode(&example); err != nil {
		http.Error(w, "Failed to decode request body", http.StatusBadRequest)
		return
	}

	exampleProto := &examplepb.Example{
		Host:  example.Host,
		Count: int32(example.Count),
	}
	exampleBytes, err := proto.Marshal(exampleProto)
	if err != nil {
		http.Error(w, "Failed to marshal example struct", http.StatusInternalServerError)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	key := "demo_key"
	_, err = cli.Put(ctx, key, string(exampleBytes))
	if err != nil {
		http.Error(w, "Failed to store key-value pair in etcd", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, "Successfully stored key-value pair: %s = %s\n", key, exampleBytes)
}
