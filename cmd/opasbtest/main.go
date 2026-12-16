// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"

	"github.com/open-policy-agent/opa/v1/rego"
)

const policy = `
package authz

import rego.v1

backend1_roles_path := ["resource_access", "backend_3-1", "roles"]
tenant_name_path := ["organizations", "tenantName"]
tenant_id_path := ["organizations", "tenantId"]

backend1_roles := input[backend1_roles_path[0]][backend1_roles_path[1]][backend1_roles_path[2]]

has_tenant_admin if {
	"deploy-admin-user" in backend1_roles
}

has_tenant_user if {
	"deploy-user" in backend1_roles
}

tenant_name := tn if {
	tn := input[tenant_name_path[0]][tenant_name_path[1]]
}

tenant_id := tid if {
	tid := input[tenant_id_path[0]][tenant_id_path[1]]
}
`

const inputJSON = `
{
  "resource_access": {
    "backend_3-1": {
      "roles": ["applicationapi-admin-user","applicationapi-user","deploy-admin-user","deploy-user"]
    }
  },
  "organizations": {
    "tenantId": "3e0ccfc5-981a-404e-abfb-d7ac084033c3",
    "tenantName": "a000001"
  }
}
`

func main() {
	ctx := context.Background()

	// 1) Parse the input once
	var input map[string]interface{}
	if err := json.Unmarshal([]byte(inputJSON), &input); err != nil {
		log.Fatalf("parse input JSON: %v", err)
	}

	// 2) Prepare each query exactly once
	compile := func(query string) rego.PreparedEvalQuery {
		r := rego.New(
			rego.Module("authz.rego", policy),
			rego.Query(query),
		)
		pq, err := r.PrepareForEval(ctx)
		if err != nil {
			log.Fatalf("failed to prepare query %q: %v", query, err)
		}
		return pq
	}

	adminPQ := compile("data.authz.has_tenant_admin")
	userPQ := compile("data.authz.has_tenant_user")
	namePQ := compile("data.authz.tenant_name")
	idPQ := compile("data.authz.tenant_id")

	// 3) Eval each prepared query against the same input
	evalBool := func(pq rego.PreparedEvalQuery) bool {
		rs, err := pq.Eval(ctx, rego.EvalInput(input))
		if err != nil {
			log.Fatalf("eval error: %v", err)
		}
		if len(rs) > 0 {
			if b, ok := rs[0].Expressions[0].Value.(bool); ok {
				return b
			}
		}
		return false
	}

	evalString := func(pq rego.PreparedEvalQuery) string {
		rs, err := pq.Eval(ctx, rego.EvalInput(input))
		if err != nil {
			log.Fatalf("eval error: %v", err)
		}
		if len(rs) > 0 {
			if s, ok := rs[0].Expressions[0].Value.(string); ok {
				return s
			}
		}
		return ""
	}

	// 4) Print results
	fmt.Printf("deploy-admin-user? %v\n", evalBool(adminPQ))
	fmt.Printf("deploy-user?       %v\n", evalBool(userPQ))
	fmt.Printf("tenantName:        %q\n", evalString(namePQ))
	fmt.Printf("tenantId:          %q\n", evalString(idPQ))
}
