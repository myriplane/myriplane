// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	//"github.com/myriplane/pkg/server/registry"
)

func main() {
	port := flag.String("port", "5000", "Port to run the registry server on")
	baseDir := flag.String("base-dir", "./test_registry_data", "Base directory for registry data")
	flag.Parse()

	// Set the base directory as an environment variable for the registry handlers
	_ = os.Setenv("REGISTRY_BASE_DIR", *baseDir)

	// Create a simple HTTP server with the registry handlers
	mux := http.NewServeMux()

	// Register the registry handler at /reg/
	//mux.HandleFunc("/reg/", registry.BasicAuth(registry.HandleRegistryRequest))

	// Add a simple health check endpoint
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, "OK")
	})

	addr := fmt.Sprintf(":%s", *port)
	log.Printf("Starting registry server on %s", addr)
	log.Printf("Registry available at http://localhost:%s/reg/v2/", *port)
	log.Printf("Using registry data from: %s", *baseDir)
	log.Printf("Test with: docker pull localhost:%s/reg/vn-agent:manglefix", *port)
	log.Printf("Credentials: testuser/testpassword")

	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatal("ListenAndServe: ", err)
	}
}
