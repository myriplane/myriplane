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

// TenantAndVcVerification checks if a tenant exists and has a specific VC in a specific cluster
type TenantAndVcVerification struct {
	TenantName  string // e.g., "testtenant3"
	VCName      string // e.g., "vc-a"
	ClusterName string // e.g., "cluster3"
}

// Color output helpers
func GreenOK(format string, a ...interface{}) string {
	msg := fmt.Sprintf(format, a...)
	if useColor {
		return fmt.Sprintf("\033[32mOK\033[0m %s", msg)
	}
	return fmt.Sprintf("OK %s", msg)
}

func RedFAILED(format string, a ...interface{}) string {
	msg := fmt.Sprintf(format, a...)
	if useColor {
		return fmt.Sprintf("\033[31mFAILED\033[0m %s", msg)
	}
	return fmt.Sprintf("FAILED %s", msg)
}

// Print helpers
func PrintOK(format string, a ...interface{}) {
	fmt.Println(GreenOK(format, a...))
}

func PrintFAILED(format string, a ...interface{}) {
	fmt.Println(RedFAILED(format, a...))
}

// Verify implements the Verification interface
func (v TenantAndVcVerification) Verify(clusterClients map[string]*kubernetes.Clientset) error {
	// Execute the list-tenants command
	cmd := exec.Command(myrictlPath, "--admin", "-g", "list-tenants")
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		PrintFAILED("Failed to execute myrictl list-tenants: %v", err)
		return fmt.Errorf("failed to execute myrictl list-tenants: %v\nOutput: %s", err, out.String())
	}

	output := out.String()
	// Debug output only if needed
	// fmt.Printf("DEBUG: Full output from list-tenants:\n%s\n", output)

	// Format simple strings to search for instead of complex patterns
	tenantNameString := fmt.Sprintf("Name: %s", v.TenantName)
	vcString := fmt.Sprintf("[%s]", v.VCName)
	clusterString := fmt.Sprintf("Cluster: %s (", v.ClusterName)

	// Find tenant section by UUID line followed by name
	tenantSections := strings.Split(output, "Tenant:")

	// Skip the first section (before first "Tenant:")
	for i := 1; i < len(tenantSections); i++ {
		section := tenantSections[i]

		// If this section contains our tenant name
		if strings.Contains(section, tenantNameString) {
			// Check if the VC and cluster exist in this section
			if strings.Contains(section, vcString) && strings.Contains(section, clusterString) {
				PrintOK("Tenant %s has VC %s in cluster %s", v.TenantName, v.VCName, v.ClusterName)
				return nil // Success!
			}

			PrintFAILED("Tenant '%s' found but virtual cluster '%s' in cluster '%s' not found",
				v.TenantName, v.VCName, v.ClusterName)
			return fmt.Errorf("tenant '%s' found but virtual cluster '%s' in cluster '%s' not found.\nTenant section: %s",
				v.TenantName, v.VCName, v.ClusterName, section)
		}
	}

	PrintFAILED("Tenant '%s' not found in Myriplane tenant list", v.TenantName)
	return fmt.Errorf("tenant '%s' not found in Myriplane tenant list", v.TenantName)
}
