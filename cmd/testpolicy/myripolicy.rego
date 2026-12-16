# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 Authors of Myriplane

# policy.rego
package myripolicy

import rego.v1

import data.utils

# Default allow is false
default allow := false

# Main allow rule for checking if the role includes 'admin'
allow if {
	claims := input.jwt
	utils.contains_any_ignore_case_arr(claims.roles, {"admin"})
}

# Main allow rule for checking if the tenant is allowed
# allow if {
#     claims := input.jwt.claims
#     tenant_allowed(claims.tenant, input.allowed_tenants)
# }

# Function to check if an array contains a specific value
# contains(arr, value) if {
#     some _, x in arr
#     x == value
# }

# contains_any_ignore_case_arr(input_list_arr, value_list) if {
#     diff := {b | some x in value_list; b := lower(x)} & {a | some x in input_list_arr; a := lower(x)}
#     count(diff) > 0
# }

# contains_all_ignore_case(input_list, value_list) if {
#     input_list_array := split(lower(input_list), ",")
#     count({b | some x in value_list; b := lower(x)} - {a | some x in input_list_array; a := lower(x)}) == 0
# }

# contains_any_ignore_case(input_list, value_list) if {
#     input_list_array := split(lower(input_list), ",")
#     diff := {b | some x in value_list; b := lower(x)} & {a | some x in input_list_array; a := lower(x)}
#     count(diff) > 0
# }

# # Function to check if the tenant is in the allowed tenants list
# tenant_allowed(tenant, allowed_tenants) if {
#     allowed_tenants[tenant]
# }
