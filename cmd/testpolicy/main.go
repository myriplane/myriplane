// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/myriplane/pkg/server/authware"
	"github.com/open-policy-agent/opa/v1/rego"
)

func Red(format string, a ...interface{}) string {
	return fmt.Sprintf("\033[31m%s\033[0m", fmt.Sprintf(format, a...))
}

func Green(format string, a ...interface{}) string {
	return fmt.Sprintf("\033[32m%s\033[0m", fmt.Sprintf(format, a...))
}

func main() {
	// Utility functions defined as a string

	// Main policy defined as a string
	// policy := `
	// 	package example

	// 	import data.utils  # Import the utils package from the functions string

	// 	# Default allow is false
	// 	default allow = false

	// 	# Main allow rule using the imported function
	// 	allow {
	// 		claims := input.jwt.claims
	// 		utils.contains_any_ignore_case_arr(claims.role, ["admin", "superadmin"])  # Call the imported function
	// 	}
	// `

	var policy string
	var inputfile string
	// read policy from first arg

	if len(os.Args) > 2 {
		policy = os.Args[1]
		inputfile = os.Args[2]
	} else {
		log.Fatalf("policy file not provided")
	}

	// read file
	policyBytes, err := os.ReadFile(filepath.Clean(policy)) // #nosec G703 -- path comes from operator-provided CLI flags/environment of a dev/test tool
	if err != nil {
		log.Fatalf("failed to read policy file: %v", err)
	}

	inputBytes, err := os.ReadFile(filepath.Clean(inputfile)) // #nosec G703 -- path comes from operator-provided CLI flags/environment of a dev/test tool
	if err != nil {
		log.Fatalf("failed to read input file: %v", err)
	}
	// parse input as json
	var input map[string]interface{}
	err = json.Unmarshal(inputBytes, &input)
	if err != nil {
		log.Fatalf("failed to parse input json: %v", err)
	}

	// Define the inputs for the policy
	// input := map[string]interface{}{
	// 	"jwt": map[string]interface{}{
	// 		"claims": map[string]interface{}{
	// 			"role":   []string{"user", "admin"}, // Example roles
	// 			"tenant": "tenant1",                 // Example tenant
	// 		},
	// 	},
	// 	"allowed_tenants": map[string]bool{
	// 		"tenant1": true,
	// 		"tenant2": true,
	// 	},
	// }

	ctx := context.Background()
	query, err := rego.New(
		rego.Query("data.myripolicy.allow"),
		rego.Module("utils.rego", authware.RegoUtils),   // Add the functions as a module
		rego.Module("policy.rego", string(policyBytes)), // Add the main policy as a module
	).PrepareForEval(ctx)
	if err != nil {
		log.Fatalf("failed to compile the policy: %v", err)
	}

	// Compile the policy with the functions included
	for k, mi := range input {
		m := mi.(map[string]interface{})
		inp, ok := m["input"]
		if !ok {
			log.Fatalf("No input field for test %s", k)
		}
		// Evaluate the policy with the input
		results, err := query.Eval(ctx, rego.EvalInput(inp))
		if err != nil {
			log.Fatalf("failed to evaluate the policy: %v", err)
		}

		expectedi, ok := m["expected"]
		if ok {
			expected := expectedi.(map[string]interface{})
			allowedi, ok := expected["allowed"]
			if ok {
				allowed := allowedi.(bool)
				if len(results) > 0 && results[0].Expressions[0].Value == allowed {
					fmt.Print(Green("PASS: %s passed\n", k))
				} else {
					fmt.Print(Red("FAIL: %s failed\n", k))
				}
			}
		} else {
			fmt.Print(Red("!! No expected field for %s\n", k))
		}
		// Check if the evaluation results allow access
		if len(results) > 0 && results[0].Expressions[0].Value == true {
			fmt.Println("Access allowed")
		} else {
			fmt.Println("Access denied")
		}

		// Print results (for debugging purposes)
		output, _ := json.MarshalIndent(results, "", "  ")
		fmt.Printf("Evaluation results: %s\n", string(output))

	}

}
