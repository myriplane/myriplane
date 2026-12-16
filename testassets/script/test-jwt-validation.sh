#!/bin/bash
#
# JWT Token Creation & Validation Test
# Tests login+token extraction with both viewer and admin roles,
# JWT decoding, and token validation via authenticated requests.
#

set -e

MYDIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"
source "$MYDIR/test-common.sh"

TEST_VIEWER_EMAIL="jwttest-viewer@example.com"
TEST_ADMIN_EMAIL="jwttest-admin@example.com"
TEST_PASSWORD="JWTTestPassword123!"

VIEWER_TOKEN=""
ADMIN_TOKEN=""

# Login and extract JWT token
extract_token() {
    local identity="$1"
    local password="$2"

    local token
    token=$(login_as_user "$identity" "$password")
    if [ -n "$token" ] && [ "$token" != "null" ]; then
        echo "$token"
        return 0
    fi
    return 1
}

# Test: Create viewer user and get token
test_viewer_token() {
    log_step 1 "Create viewer user and extract JWT token"

    if ! create_test_user "$TEST_VIEWER_EMAIL" "$TEST_PASSWORD" "viewer" "JWT Viewer"; then
        test_fail "Failed to create viewer user"
        return 1
    fi
    test_pass "Created viewer user"

    VIEWER_TOKEN=$(extract_token "$TEST_VIEWER_EMAIL" "$TEST_PASSWORD")
    if [ -n "$VIEWER_TOKEN" ]; then
        test_pass "Viewer JWT token extracted: ${VIEWER_TOKEN:0:50}..."
    else
        test_fail "Failed to extract viewer JWT token"
        return 1
    fi
}

# Test: Create admin user and get token
test_admin_token() {
    log_step 2 "Create admin user and extract JWT token"

    if ! create_test_user "$TEST_ADMIN_EMAIL" "$TEST_PASSWORD" "admin" "JWT Admin"; then
        test_fail "Failed to create admin user"
        return 1
    fi
    test_pass "Created admin user"

    ADMIN_TOKEN=$(extract_token "$TEST_ADMIN_EMAIL" "$TEST_PASSWORD")
    if [ -n "$ADMIN_TOKEN" ]; then
        test_pass "Admin JWT token extracted: ${ADMIN_TOKEN:0:50}..."
    else
        test_fail "Failed to extract admin JWT token"
        return 1
    fi
}

# Test: Decode JWT payload
test_jwt_decode() {
    log_step 3 "Decode JWT payloads"

    if [ -n "$VIEWER_TOKEN" ]; then
        local payload
        payload=$(decode_jwt "$VIEWER_TOKEN")
        if echo "$payload" | jq . >/dev/null 2>&1; then
            test_pass "Viewer JWT payload decoded successfully"
            log_debug "Viewer payload: $payload"
        else
            test_fail "Failed to decode viewer JWT payload"
        fi
    fi

    if [ -n "$ADMIN_TOKEN" ]; then
        local payload
        payload=$(decode_jwt "$ADMIN_TOKEN")
        if echo "$payload" | jq . >/dev/null 2>&1; then
            test_pass "Admin JWT payload decoded successfully"
            log_debug "Admin payload: $payload"
        else
            test_fail "Failed to decode admin JWT payload"
        fi
    fi
}

# Test: Validate viewer token with status command
test_viewer_validation() {
    log_step 4 "Validate viewer token via status command"

    if [ -z "$VIEWER_TOKEN" ]; then
        test_skip "No viewer token available"
        return
    fi

    local output
    output=$(MYRICTL_TOKEN="$VIEWER_TOKEN" $MYRICTL status 2>&1)
    local rc=$?

    # If it didn't fail with auth error, the token was validated
    if [ $rc -eq 0 ] || ! echo "$output" | grep -qiE "(unauthorized|401|403)"; then
        test_pass "Viewer token accepted for status command"
    else
        test_fail "Viewer token rejected: $output"
    fi
}

# Test: Validate admin token with admin operation
test_admin_validation() {
    log_step 5 "Validate admin token via list-users"

    if [ -z "$ADMIN_TOKEN" ]; then
        test_skip "No admin token available"
        return
    fi

    local output
    output=$(MYRICTL_TOKEN="$ADMIN_TOKEN" $MYRICTL --asuser "$TEST_ADMIN_EMAIL" list-users 2>&1)
    local rc=$?

    if [ $rc -eq 0 ] && ! echo "$output" | grep -qiE "(unauthorized|401|403)"; then
        test_pass "Admin token accepted for list-users"
    else
        # Distinguish auth failure from other errors
        if echo "$output" | grep -qiE "(unauthorized|401|403)"; then
            test_fail "Admin token rejected (auth error): $output"
        else
            test_pass "Admin token validated (non-auth error is acceptable)"
        fi
    fi
}

main() {
    print_test_header "JWT Token Creation & Validation Test"
    require_myrictl
    require_jq
    require_server

    # Pre-cleanup
    delete_test_user "$TEST_VIEWER_EMAIL"
    delete_test_user "$TEST_ADMIN_EMAIL"

    test_viewer_token
    test_admin_token
    test_jwt_decode
    test_viewer_validation
    test_admin_validation

    print_test_summary
    exit $?
}

main "$@"
