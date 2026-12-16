#!/bin/bash
#
# Test script for all list-* commands
# Tests: list-clusters, list-tenants, list-users, list-md, list-vcs
# Each should exit 0 and produce some output.
#

set -e

MYDIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"
source "$MYDIR/test-common.sh"

test_list_command() {
    local step="$1"
    local cmd="$2"

    log_step "$step" "myrictl $cmd"

    local output
    output=$($MYRICTL --admin $cmd 2>&1)
    local rc=$?

    if [ $rc -eq 0 ]; then
        test_pass "$cmd exits with 0"
    else
        test_fail "$cmd exited with $rc"
        log_debug "Output: $output"
    fi

    if [ -n "$output" ]; then
        test_pass "$cmd produced output"
    else
        test_skip "$cmd produced no output (may have no resources)"
    fi
}

main() {
    print_test_header "List Commands Test"
    require_myrictl
    require_server

    test_list_command 1 "list-clusters"
    test_list_command 2 "list-tenants"
    test_list_command 3 "list-users"
    test_list_command 4 "list-md"
    test_list_command 5 "list-vcs"

    print_test_summary
    exit $?
}

main "$@"
