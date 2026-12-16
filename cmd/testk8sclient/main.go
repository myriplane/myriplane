// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

// TLSClientConfig is used to configure TLS for a Kubernetes client
type TLSClientConfig struct {
	Insecure   bool     // Insecure skips verification of server TLS certificates
	ServerName string   // Optional server name for SNI and verification purposes
	CertFile   string   // Client certificate file
	KeyFile    string   // Client key file
	CAFile     string   // Root certificate bundle file
	CertData   []byte   // PEM-encoded client certificate data
	KeyData    []byte   // PEM-encoded client key data
	CAData     []byte   // PEM-encoded CA certificate data
	NextProtos []string // Supported application-level protocols (e.g., ["http/1.1", "h2"])
}

// ClusterAuth holds the authentication data required to connect to a Kubernetes cluster
type ClusterAuth struct {
	Hosts                  []string        // List of cluster API server hosts
	TLSConfig              TLSClientConfig // TLS configuration for secure communication
	BearerToken            string          // Bearer token for authentication
	DontVerifyConnectivity bool            // Skip connectivity verification if set to true
}

// ReadKubeConfig reads a kubeconfig file and returns a ClusterAuth struct
func ReadKubeConfig(kubeconfigPath string) (ClusterAuth, error) {
	// Read the kubeconfig file
	kubeconfig, err := os.ReadFile(filepath.Clean(kubeconfigPath)) // #nosec G703 -- path comes from operator-provided CLI flags/environment of a dev/test tool
	if err != nil {
		return ClusterAuth{}, fmt.Errorf("failed to read kubeconfig: %v", err)
	}

	// Load the kubeconfig
	config, err := clientcmd.Load(kubeconfig)
	if err != nil {
		return ClusterAuth{}, fmt.Errorf("failed to load kubeconfig: %v", err)
	}

	// Extract the current context
	contextName := config.CurrentContext
	currentContext, exists := config.Contexts[contextName]
	if !exists {
		return ClusterAuth{}, fmt.Errorf("context %s not found in kubeconfig", contextName)
	}

	// Extract the cluster and user information
	cluster, exists := config.Clusters[currentContext.Cluster]
	if !exists {
		return ClusterAuth{}, fmt.Errorf("cluster %s not found in kubeconfig", currentContext.Cluster)
	}

	authInfo, exists := config.AuthInfos[currentContext.AuthInfo]
	if !exists {
		return ClusterAuth{}, fmt.Errorf("user %s not found in kubeconfig", currentContext.AuthInfo)
	}

	// Create the ClusterAuth struct with extracted data
	auth := ClusterAuth{
		Hosts: []string{cluster.Server},
		TLSConfig: TLSClientConfig{
			CAData:   cluster.CertificateAuthorityData,
			CertData: authInfo.ClientCertificateData,
			KeyData:  authInfo.ClientKeyData,
			Insecure: cluster.InsecureSkipTLSVerify,
		},
		BearerToken: authInfo.Token,
	}

	return auth, nil
}

// VerifyK8sConnectivity verifies the connectivity to a Kubernetes cluster using the provided authentication data
func VerifyK8sConnectivity(auth ClusterAuth) (*kubernetes.Clientset, error) {
	// Check if at least one host is provided
	if len(auth.Hosts) == 0 {
		return nil, fmt.Errorf("no hosts provided for connectivity verification")
	}

	fmt.Printf("Hosts[0]: %s\n", auth.Hosts[0])

	// Load client certificate and key, preferring CertData/KeyData over CertFile/KeyFile
	// Create the rest.Config using the provided authentication data
	config := &rest.Config{
		Host: auth.Hosts[0], // Use the first host as the primary connection point
		TLSClientConfig: rest.TLSClientConfig{
			Insecure:   auth.TLSConfig.Insecure,
			ServerName: auth.TLSConfig.ServerName,
		},
		Timeout: 10 * time.Second, // Set a timeout for the request
	}

	fmt.Printf("TLSConfig.ServerName: %s\n", auth.TLSConfig.ServerName)
	fmt.Printf("TLSConfig.Insecure: %t\n", auth.TLSConfig.Insecure)

	// Load CA data if provided, preferring CAData over CAFile
	if len(auth.TLSConfig.CAData) > 0 {
		// caCertPool := x509.NewCertPool()
		// if !caCertPool.AppendCertsFromPEM(auth.TLSConfig.CAData) {
		// 	return nil, fmt.Errorf("failed to append CA certificate: invalid CA data provided")
		// }
		// config.TLSClientConfig.RootCAs = caCertPool
		config.CAData = auth.TLSConfig.CAData
	} else if auth.TLSConfig.CAFile != "" {
		config.CAFile = auth.TLSConfig.CAFile
	} else if !auth.TLSConfig.Insecure {
		return nil, fmt.Errorf("CA data or CA file is required unless InsecureSkipTlsVerify is set to true")
	}

	// Load client certificate and key, preferring CertData/KeyData over CertFile/KeyFile
	if len(auth.TLSConfig.CertData) > 0 && len(auth.TLSConfig.KeyData) > 0 {
		config.CertData = auth.TLSConfig.CertData
		config.KeyData = auth.TLSConfig.KeyData
		// cert, err := tls.X509KeyPair(auth.TLSConfig.CertData, auth.TLSConfig.KeyData)
		// if err != nil {
		// 	return nil, fmt.Errorf("failed to load client certificate and key: %v", err)
		// }
		// config.TLSClientConfig.Certificates = []tls.Certificate{cert}
	} else if auth.TLSConfig.CertFile != "" && auth.TLSConfig.KeyFile != "" {
		config.CertFile = auth.TLSConfig.CertFile
		config.KeyFile = auth.TLSConfig.KeyFile
	} else if auth.BearerToken == "" {
		return nil, fmt.Errorf("either bearer token or both client key and cert data/files must be provided for authentication")
	}

	// Set authentication method: Bearer token
	if auth.BearerToken != "" {
		config.BearerToken = auth.BearerToken
	}

	fmt.Printf("Bearer token: %s\n", config.BearerToken)

	// Skip connectivity verification if DontVerifyConnectivity is set
	if auth.DontVerifyConnectivity {
		log.Println("Skipping connectivity verification as requested.")
		return kubernetes.NewForConfig(config) // Return clientset even if skipping verification
	}

	fmt.Printf("Config: %+v\n", config)

	// Attempt to create the Kubernetes clientset
	clientset, err := kubernetes.NewForConfig(config)
	if err != nil {
		// Detect specific errors related to DNS or connectivity
		if dnsErr, ok := isDNSError(err); ok {
			return nil, fmt.Errorf("DNS resolution failure: %v", dnsErr)
		} else if isConnectivityError(err) {
			return nil, fmt.Errorf("connectivity issue: unable to reach the cluster, check your network connection")
		}
		return nil, fmt.Errorf("failed to create Kubernetes clientset: %v", err)
	}

	// Verify connectivity by listing pods in the default namespace
	_, err = clientset.CoreV1().Pods("default").List(context.TODO(), metav1.ListOptions{})
	if err != nil {
		// Additional error checks for common connectivity issues
		if strings.Contains(err.Error(), "x509: certificate signed by unknown authority") {
			return nil, fmt.Errorf("failed to verify connectivity: certificate signed by unknown authority, check CA data")
		}
		if strings.Contains(err.Error(), "Unauthorized") {
			return nil, fmt.Errorf("failed to verify connectivity: unauthorized access, check your bearer token or client certificate")
		}
		return nil, fmt.Errorf("failed to verify connectivity to the cluster: %v", err)
	}

	log.Println("Successfully connected to the Kubernetes cluster.")
	return clientset, nil
}

// CheckClusterStatus queries the cluster status, listing control plane and worker nodes with their IP addresses and measuring latency
func CheckClusterStatus(clientset *kubernetes.Clientset) error {
	// Measure the start time
	start := time.Now()

	// List all nodes in the cluster
	nodes, err := clientset.CoreV1().Nodes().List(context.TODO(), metav1.ListOptions{})
	if err != nil {
		return fmt.Errorf("failed to list nodes: %v", err)
	}

	// Measure the latency
	latency := time.Since(start)

	// Separate control plane (master) nodes and worker nodes
	var controlPlaneNodes []v1.Node
	var workerNodes []v1.Node

	for _, node := range nodes.Items {
		// Check if the node is a control plane node
		_, controlPlaneLabel := node.Labels["node-role.kubernetes.io/control-plane"]
		_, masterLabel := node.Labels["node-role.kubernetes.io/master"]

		if controlPlaneLabel || masterLabel {
			controlPlaneNodes = append(controlPlaneNodes, node)
		} else {
			workerNodes = append(workerNodes, node)
		}
	}

	// Print control plane nodes information
	fmt.Printf("\nControl Plane Nodes (%d):\n", len(controlPlaneNodes))
	for _, node := range controlPlaneNodes {
		printNodeInfo(node)
	}

	// Print worker nodes information
	fmt.Printf("\nWorker Nodes (%d):\n", len(workerNodes))
	for _, node := range workerNodes {
		printNodeInfo(node)
	}

	// Print the measured latency
	fmt.Printf("\nAPI Server Response Latency: %v\n", latency)

	return nil
}

// printNodeInfo prints IP addresses and other details of a node
func printNodeInfo(node v1.Node) {
	fmt.Printf("Name: %s\n", node.Name)
	for _, addr := range node.Status.Addresses {
		if addr.Type == v1.NodeInternalIP || addr.Type == v1.NodeExternalIP {
			fmt.Printf("  %s: %s\n", addr.Type, addr.Address)
		}
	}
}

// isDNSError checks if an error is related to DNS resolution failure
func isDNSError(err error) (*net.DNSError, bool) {
	if urlErr, ok := err.(*url.Error); ok {
		if dnsErr, ok := urlErr.Err.(*net.DNSError); ok {
			return dnsErr, true
		}
	}
	return nil, false
}

// isConnectivityError checks if an error is related to general connectivity issues (e.g., timeouts)
func isConnectivityError(err error) bool {
	if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
		return true
	}
	return false
}

func main() {
	if len(os.Args) < 2 {
		log.Fatalf("Usage: %s <kubeconfig>", os.Args[0])
		os.Exit(1)
	}
	kubeconfigPath := os.Args[1]

	// Define the path to the kubeconfig file

	// Read the kubeconfig file and extract authentication information
	auth, err := ReadKubeConfig(kubeconfigPath)
	if err != nil {
		log.Fatalf("Error reading kubeconfig: %v", err)
	}

	// Verify connectivity and obtain the clientset
	clientset, err := VerifyK8sConnectivity(auth)
	if err != nil {
		log.Fatalf("Connectivity verification failed: %v", err)
	}

	// Check the cluster status and list nodes
	if err := CheckClusterStatus(clientset); err != nil {
		log.Fatalf("Error checking cluster status: %v", err)
	}
}
