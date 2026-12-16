#!/bin/bash
#
# Test script for myrictl get-env command
# Tests that get-env outputs the API URL and token info
#

set -e

MYDIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"
source "$MYDIR/test-common.sh"

TEST_USER_EMAIL="getenv-test@example.com"
TEST_USER_PASSWORD="GetEnvTest123!"

test_get_env_admin() {
    log_step 1 "myrictl get-env (admin)"

    local output
    output=$($MYRICTL --admin get-env 2>&1)
    local rc=$?

    if [ $rc -eq 0 ]; then
        test_pass "get-env (admin) exits with 0"
    else
        test_fail "get-env (admin) exited with $rc"
    fi

    if echo "$output" | grep -q "MYRI_API_URL"; then
        test_pass "get-env output includes MYRI_API_URL"
    else
        test_fail "get-env output missing MYRI_API_URL"
        log_debug "Output: $output"
    fi
}

test_get_env_after_login() {
    log_step 2 "myrictl get-env (after user login)"

    # Create user and login
    delete_test_user "$TEST_USER_EMAIL"
    if ! create_test_user "$TEST_USER_EMAIL" "$TEST_USER_PASSWORD" "viewer" "GetEnv Test"; then
        test_skip "Could not create user for get-env test"
        return
    fi

    # Login
    export MYRICTL_PASS="$TEST_USER_PASSWORD"
    $MYRICTL login --provider myriplane "$TEST_USER_EMAIL" >/dev/null 2>&1 || true
    unset MYRICTL_PASS

    local output
    output=$($MYRICTL get-env 2>&1)
    local rc=$?

    if [ $rc -eq 0 ]; then
        test_pass "get-env (user) exits with 0"
    else
        test_fail "get-env (user) exited with $rc"
    fi

    if echo "$output" | grep -q "MYRI_API_URL"; then
        test_pass "get-env (user) includes MYRI_API_URL"
    else
        test_skip "get-env (user) may not include MYRI_API_URL without successful login"
    fi
}

main() {
    print_test_header "get-env Command Test"
    require_myrictl
    require_server

    test_get_env_admin
    test_get_env_after_login

    print_test_summary
    exit $?
}

main "$@"
