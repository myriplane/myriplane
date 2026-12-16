#!/bin/bash
#
# Test to verify MYRICTL_PASS environment variable feature
# Confirms the password is read from the environment and not prompted interactively
#

set -e

MYDIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"
source "$MYDIR/test-common.sh"

TEST_USER_EMAIL="myrictl-pass-test@example.com"
TEST_USER_PASSWORD="PassFeatureTest123!"

# Test 1: Login without MYRICTL_PASS should prompt for password
test_prompts_without_env() {
    log_step 1 "Login without MYRICTL_PASS (should show 'Password:' prompt)"

    if timeout 5s bash -c "echo '' | $MYRICTL login --provider myriplane testuser@example.com" 2>&1 | grep -qi "password"; then
        test_pass "myrictl prompts for password when MYRICTL_PASS is not set"
    else
        test_fail "myrictl did not prompt for password as expected"
    fi
}

# Test 2: Login with MYRICTL_PASS should not prompt
test_no_prompt_with_env() {
    log_step 2 "Login with MYRICTL_PASS (should NOT show 'Password:' prompt)"

    export MYRICTL_PASS="$TEST_USER_PASSWORD"
    local output
    output=$(timeout 10s $MYRICTL login --provider myriplane "$TEST_USER_EMAIL" 2>&1 || true)
    unset MYRICTL_PASS

    if echo "$output" | grep -q "Password:"; then
        test_fail "myrictl prompted for password when MYRICTL_PASS was set"
    else
        test_pass "myrictl did not prompt when MYRICTL_PASS was set"
    fi

    # Test 3: Verify password is actually processed
    log_step 3 "Verify password from env var was processed"
    if echo "$output" | grep -qi "Logging in as user\|login\|authenticat"; then
        test_pass "Password from MYRICTL_PASS was processed"
    else
        test_skip "Could not confirm password processing from output (server may be unavailable)"
    fi
}

main() {
    print_test_header "MYRICTL_PASS Environment Variable Test"
    require_myrictl

    # Pre-cleanup and create user (if server available)
    detect_server
    if curl -sk --connect-timeout 2 "$API_SERVER/api/v1/version" >/dev/null 2>&1; then
        delete_test_user "$TEST_USER_EMAIL"
        create_test_user "$TEST_USER_EMAIL" "$TEST_USER_PASSWORD" "viewer" "PASS Feature Test" || true
    fi

    test_prompts_without_env
    test_no_prompt_with_env

    print_test_summary
    exit $?
}

main "$@"
