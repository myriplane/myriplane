// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package k8stools

import (
	"fmt"
	"os"

	"k8s.io/client-go/tools/clientcmd"
)

type KubeConfigData struct {
	Host        string
	CAData      []byte
	BearerToken string
	Insecure    bool
}

// importKubeConfig reads the kubeconfig file and extracts necessary data
func ImportKubeConfig(kubeconfigPath string) (*KubeConfigData, error) {
	// Read kubeconfig file
	kubeconfig, err := os.ReadFile(kubeconfigPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read kubeconfig: %v", err)
	}

	// Load the kubeconfig from file
	config, err := clientcmd.Load(kubeconfig)
	if err != nil {
		return nil, fmt.Errorf("failed to load kubeconfig: %v", err)
	}

	// Extract the current context
	contextName := config.CurrentContext
	currentContext, exists := config.Contexts[contextName]
	if !exists {
		return nil, fmt.Errorf("context %s not found in kubeconfig", contextName)
	}

	// Extract the cluster and user information
	cluster, exists := config.Clusters[currentContext.Cluster]
	if !exists {
		return nil, fmt.Errorf("cluster %s not found in kubeconfig", currentContext.Cluster)
	}

	authInfo, exists := config.AuthInfos[currentContext.AuthInfo]
	if !exists {
		return nil, fmt.Errorf("user %s not found in kubeconfig", currentContext.AuthInfo)
	}

	// Create and return a ConfigData struct with necessary pieces
	return &KubeConfigData{
		Host:        cluster.Server,
		CAData:      cluster.CertificateAuthorityData,
		BearerToken: authInfo.Token,
		Insecure:    cluster.InsecureSkipTLSVerify,
	}, nil
}
