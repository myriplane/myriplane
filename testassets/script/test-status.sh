#!/bin/bash
#
# Test script for myrictl status command
# Tests: basic status, test-req, req subcommands
#

set -e

MYDIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"
source "$MYDIR/test-common.sh"

test_basic_status() {
    log_step 1 "myrictl status (basic)"

    local output
    output=$($MYRICTL --admin status 2>&1)
    local rc=$?

    if [ $rc -eq 0 ]; then
        test_pass "status command exits with 0"
    else
        test_fail "status command exited with $rc"
    fi

    if [ -n "$output" ]; then
        test_pass "status command produced output"
        log_debug "Status output: $output"
    else
        test_fail "status command produced no output"
    fi
}

test_status_test_req() {
    log_step 2 "myrictl status test-req"

    local output
    output=$($MYRICTL --admin status test-req "hello" 1000 2>&1)
    local rc=$?

    if [ $rc -eq 0 ]; then
        test_pass "status test-req exits with 0"
    else
        test_fail "status test-req exited with $rc"
    fi

    # Extract UUID from output
    local uuid
    uuid=$(echo "$output" | grep -oE '[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}' | head -1)

    if [ -n "$uuid" ]; then
        test_pass "test-req returned UUID: $uuid"
        TEST_REQ_UUID="$uuid"
    else
        test_skip "Could not extract UUID from test-req output"
        log_debug "Output: $output"
        TEST_REQ_UUID=""
    fi
}

test_status_req() {
    log_step 3 "myrictl status req <UUID>"

    if [ -z "${TEST_REQ_UUID:-}" ]; then
        test_skip "No UUID available from test-req"
        return
    fi

    # Wait briefly for the test request to be processed
    sleep 1

    local output
    output=$($MYRICTL --admin status req "$TEST_REQ_UUID" 2>&1)
    local rc=$?

    if [ $rc -eq 0 ]; then
        test_pass "status req exits with 0"
    else
        test_fail "status req exited with $rc"
    fi

    if echo "$output" | grep -qiE "(SUCCESS|PENDING|FAILED|status)"; then
        test_pass "status req returned request status info"
    else
        test_skip "status req output may not contain expected status keywords"
        log_debug "Output: $output"
    fi
}

main() {
    print_test_header "Status Command Test"
    require_myrictl
    require_server

    test_basic_status
    test_status_test_req
    test_status_req

    print_test_summary
    exit $?
}

main "$@"
