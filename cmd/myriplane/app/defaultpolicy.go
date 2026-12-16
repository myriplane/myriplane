// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package app

const DEFAULT_POLICY = `
# policy.rego
package myripolicy

import rego.v1

import data.utils

default allow := false

# Permission-based authorization (primary path)
# This checks that the Go-level permission resolution passed
# AND that the user has membership in the required tenant
allow if {
	input.permission_check_passed == true
	tenant_check_passed
}

# Tenant membership validation
# No tenant_uuid in request params means no tenant check needed
tenant_check_passed if {
	not input.request_params.tenant_uuid
}

# Wildcard tenant access (superadmins)
tenant_check_passed if {
	input.request_params.tenant_uuid
	some t in input.tenants
	t == "*"
}

# Specific tenant membership
tenant_check_passed if {
	input.request_params.tenant_uuid
	some t in input.tenants
	t == input.request_params.tenant_uuid
}

# Root role (universal access - safety net in addition to permission system)
allow if {
	some r in input.roles
	r == "root"
}

# Admin role (superadmin access - safety net in addition to permission system)
allow if {
	some r in input.roles
	r == "admin"
}

# Internal service access (certificate-based auth)
allow if {
	some r in input.roles
	r == "internal_service"
}
`
