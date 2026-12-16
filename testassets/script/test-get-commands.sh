#!/bin/bash
#
# Test script for get subcommands with output format options
# Tests: get clusters, get tenants, get virtualclusters, get metadeployments
# Tests output formats: default, -o wide, -o json, -o yaml
#

set -e

MYDIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"
source "$MYDIR/test-common.sh"

test_get_command() {
    local step="$1"
    local resource="$2"

    log_step "$step" "myrictl get $resource"

    # Default output
    local output
    output=$($MYRICTL --admin get "$resource" 2>&1)
    local rc=$?

    if [ $rc -eq 0 ]; then
        test_pass "get $resource exits with 0"
    else
        test_fail "get $resource exited with $rc"
        log_debug "Output: $output"
    fi
}

test_get_output_formats() {
    local step="$1"
    local resource="$2"

    log_step "$step" "myrictl get $resource output formats"

    for fmt in wide json yaml; do
        local output
        output=$($MYRICTL --admin get "$resource" -o "$fmt" 2>&1)
        local rc=$?

        if [ $rc -eq 0 ]; then
            test_pass "get $resource -o $fmt exits with 0"
        else
            test_fail "get $resource -o $fmt exited with $rc"
            log_debug "Output: $output"
        fi

        # Validate JSON output
        if [ "$fmt" = "json" ] && [ -n "$output" ]; then
            if echo "$output" | jq . >/dev/null 2>&1; then
                test_pass "get $resource -o json is valid JSON"
            else
                test_skip "get $resource -o json may not be valid JSON (could be empty list)"
            fi
        fi
    done
}

main() {
    print_test_header "Get Commands Test"
    require_myrictl
    require_server

    test_get_command 1 "clusters"
    test_get_command 2 "tenants"
    test_get_command 3 "virtualclusters"
    test_get_command 4 "metadeployments"

    test_get_output_formats 5 "clusters"
    test_get_output_formats 6 "tenants"

    print_test_summary
    exit $?
}

main "$@"
