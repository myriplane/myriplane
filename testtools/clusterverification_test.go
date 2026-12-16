// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package testing

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"

	"k8s.io/client-go/kubernetes"
)

type ClusterExistsVerification struct {
	ClusterName string
}

// Verify implements the Verification interface
func (v ClusterExistsVerification) Verify(clusterClients map[string]*kubernetes.Clientset) error {
	// Execute the list-clusters command
	cmd := exec.Command(myrictlPath, "--admin", "-g", "list-clusters")
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("failed to execute myrictl list-clusters: %v\nOutput: %s", err, out.String())
	}

	// Parse the output line by line
	lines := strings.Split(out.String(), "\n")
	for i := 0; i < len(lines)-1; i++ { // -1 because we check the next line
		line := strings.TrimSpace(lines[i])
		if strings.HasPrefix(line, "Cluster:") {
			// Check the next line for the Name field
			nextLine := strings.TrimSpace(lines[i+1])
			if strings.HasPrefix(nextLine, "Name: ") {
				clusterName := strings.TrimPrefix(nextLine, "Name: ")
				if clusterName == v.ClusterName {
					return nil // Cluster found
				}
			}
		}
	}

	return fmt.Errorf("cluster '%s' not found in Myriplane cluster list", v.ClusterName)
}
