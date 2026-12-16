// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package authware

const (
	RegoUtils = `
package utils

import rego.v1

# Function to check if an array contains a specific value (name avoids Rego v1 reserved keyword contains)
array_has_value(arr, value) if {
	some _, x in arr
	x == value
}

contains_any_ignore_case_arr(input_list_arr, value_list) if {
	diff := {b | some x in value_list; b := lower(x)} & {a | some x in input_list_arr; a := lower(x)}
	count(diff) > 0
}

contains_all_ignore_case(input_list, value_list) if {
	input_list_array := split(lower(input_list), ",")
	count({b | some x in value_list; b := lower(x)} - {a | some x in input_list_array; a := lower(x)}) == 0
}

contains_any_ignore_case(input_list, value_list) if {
	input_list_array := split(lower(input_list), ",")
	diff := {b | some x in value_list; b := lower(x)} & {a | some x in input_list_array; a := lower(x)}
	count(diff) > 0
}
`
)
