#!/bin/bash
#
# Test script for RBAC Permission Checking
# Tests: GetMyPermissions API, permission-based authorization via middleware
# Verifies role-based permissions work correctly with tree-based wildcard matching
#

set -e

MYDIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"
source "$MYDIR/test-common.sh"

# ==============================================================================
# Test configuration
# ==============================================================================
TEST_USER_ROOT="rbactest-root-$(date +%s)"
TEST_USER_ADMIN="rbactest-admin-$(date +%s)"
TEST_USER_VIEWER="rbactest-viewer-$(date +%s)"
TEST_PASS="TestPassword123!"

# Get permissions via REST API
get_my_permissions() {
    local token="$1"
    api_call GET "/api/v1/auth/me/permissions" "$token"
}

# ==============================================================================
# Tests
# ==============================================================================

main() {
    print_test_header "RBAC Permission Check Test"
    require_myrictl
    require_server

    # ------------------------------------------------------------------
    # Test 1: Create test user with root role
    # ------------------------------------------------------------------
    log_step 1 "Create test user with root role"
    if create_test_user "$TEST_USER_ROOT" "$TEST_PASS" "root" "Root Test User" "${TEST_USER_ROOT}@example.com"; then
        test_pass "Created user with root role"
    else
        test_fail "Failed to create user with root role"
        print_test_summary; exit $?
    fi

    # ------------------------------------------------------------------
    # Test 2: Create test user with admin role
    # ------------------------------------------------------------------
    log_step 2 "Create test user with admin role"
    if create_test_user "$TEST_USER_ADMIN" "$TEST_PASS" "admin" "Admin Test User" "${TEST_USER_ADMIN}@example.com"; then
        test_pass "Created user with admin role"
    else
        test_fail "Failed to create user with admin role"
    fi

    # ------------------------------------------------------------------
    # Test 3: Create test user with viewer role
    # ------------------------------------------------------------------
    log_step 3 "Create test user with viewer role"
    if create_test_user "$TEST_USER_VIEWER" "$TEST_PASS" "viewer" "Viewer Test User" "${TEST_USER_VIEWER}@example.com"; then
        test_pass "Created user with viewer role"
    else
        test_fail "Failed to create user with viewer role"
    fi

    # ------------------------------------------------------------------
    # Test 4: Login as root user and verify token
    # ------------------------------------------------------------------
    log_step 4 "Login as root user"
    ROOT_TOKEN=$(login_as_user "$TEST_USER_ROOT" "$TEST_PASS")

    if [ -n "$ROOT_TOKEN" ] && [ "$ROOT_TOKEN" != "null" ]; then
        test_pass "Root user login successful"
        log_debug "Token: ${ROOT_TOKEN:0:50}..."
    else
        test_fail "Root user login failed - no token received"
    fi

    # ------------------------------------------------------------------
    # Test 5: Get permissions for root user via API
    # ------------------------------------------------------------------
    log_step 5 "Get permissions for root user via GetMyPermissions API"
    if [ -n "$ROOT_TOKEN" ]; then
        PERMS_RESPONSE=$(get_my_permissions "$ROOT_TOKEN")
        log_debug "Response: $PERMS_RESPONSE"

        if echo "$PERMS_RESPONSE" | grep -q '"\*"'; then
            test_pass "Root user has wildcard (*) permission"
        else
            test_fail "Root user should have wildcard (*) permission"
            log_info "Response: $PERMS_RESPONSE"
        fi

        if echo "$PERMS_RESPONSE" | grep -qi "permissionSources\|permission_sources"; then
            test_pass "Response includes permission sources"
        else
            log_warning "Response may not include permission sources"
        fi
    else
        test_fail "Cannot test permissions - no token"
    fi

    # ------------------------------------------------------------------
    # Test 6: Login as viewer user and verify token
    # ------------------------------------------------------------------
    log_step 6 "Login as viewer user"
    VIEWER_TOKEN=$(login_as_user "$TEST_USER_VIEWER" "$TEST_PASS")

    if [ -n "$VIEWER_TOKEN" ] && [ "$VIEWER_TOKEN" != "null" ]; then
        test_pass "Viewer user login successful"
    else
        test_fail "Viewer user login failed - no token received"
    fi

    # ------------------------------------------------------------------
    # Test 7: Get permissions for viewer user via API
    # ------------------------------------------------------------------
    log_step 7 "Get permissions for viewer user via GetMyPermissions API"
    if [ -n "$VIEWER_TOKEN" ]; then
        VIEWER_PERMS=$(get_my_permissions "$VIEWER_TOKEN")
        log_debug "Response: $VIEWER_PERMS"

        if echo "$VIEWER_PERMS" | grep -q '"superadmin\.\*"'; then
            test_fail "Viewer user should NOT have superadmin.* permission"
        else
            test_pass "Viewer user correctly does not have superadmin.* permission"
        fi
    else
        test_fail "Cannot test viewer permissions - no token"
    fi

    # ------------------------------------------------------------------
    # Test 8: Root user can list users
    # ------------------------------------------------------------------
    log_step 8 "Test middleware permission check - root user can list users"
    if [ -n "$ROOT_TOKEN" ]; then
        local http_status
        http_status=$(api_status POST "/api/v1/auth/users/list" "$ROOT_TOKEN" '{"filter":""}')
        local list_body
        list_body=$(api_call POST "/api/v1/auth/users/list" "$ROOT_TOKEN" '{"filter":""}')

        if [ "$http_status" = "200" ] && echo "$list_body" | grep -q "users"; then
            test_pass "Root user can list users (permission check passed)"
        else
            test_fail "Root user should be able to list users (HTTP: $http_status)"
            log_info "Response: $list_body"
        fi
    else
        test_fail "Cannot test list users - no root token"
    fi

    # ------------------------------------------------------------------
    # Test 9: Viewer cannot create users
    # ------------------------------------------------------------------
    log_step 9 "Test middleware permission check - viewer cannot create users"
    if [ -n "$VIEWER_TOKEN" ]; then
        local http_status
        http_status=$(api_status POST "/api/v1/auth/users" "$VIEWER_TOKEN" '{"user":{"identity":"shouldfail@example.com"}}')

        if [ "$http_status" = "403" ] || [ "$http_status" = "401" ]; then
            test_pass "Viewer correctly denied create user permission (HTTP: $http_status)"
        else
            test_fail "Viewer should be denied create user (got HTTP: $http_status)"
        fi
    else
        test_fail "Cannot test create user denial - no viewer token"
    fi

    # ------------------------------------------------------------------
    # Test 10: Unauthenticated request is denied
    # ------------------------------------------------------------------
    log_step 10 "Test that unauthenticated request is denied"
    local http_status
    http_status=$(api_status GET "/api/v1/auth/me/permissions" "")

    if [ "$http_status" = "401" ] || [ "$http_status" = "403" ]; then
        test_pass "Unauthenticated request correctly denied (HTTP: $http_status)"
    else
        test_fail "Unauthenticated request should be denied (got HTTP: $http_status)"
    fi

    # ------------------------------------------------------------------
    # Test 11: Wildcard permission matching
    # ------------------------------------------------------------------
    log_step 11 "Verify wildcard permission matching (root user via superadmin endpoint)"
    if [ -n "$ROOT_TOKEN" ]; then
        local http_status
        http_status=$(api_status POST "/api/v1/auth/users/list" "$ROOT_TOKEN" '{"filter":""}')

        if [ "$http_status" = "200" ]; then
            test_pass "Wildcard (*) permission correctly matched superadmin.user.list"
        else
            test_fail "Wildcard permission should match superadmin.user.list (got HTTP: $http_status)"
        fi
    else
        test_fail "Cannot test wildcard matching - no root token"
    fi

    # ------------------------------------------------------------------
    # Summary
    # ------------------------------------------------------------------
    print_test_summary
    exit $?
}

main "$@"
