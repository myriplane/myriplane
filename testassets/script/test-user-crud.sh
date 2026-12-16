#!/bin/bash
#
# Test script for user CRUD lifecycle (distinct from login tests)
# Tests: create-user with roles, list-users, delete-user, duplicate handling
#

set -e

MYDIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"
source "$MYDIR/test-common.sh"

TEST_USER_1="usercrud-test1-$(date +%s)@example.com"
TEST_USER_2="usercrud-test2-$(date +%s)@example.com"
TEST_PASSWORD="CrudTestPass123!"

test_create_user_with_roles() {
    log_step 1 "Create user with --roles flag"

    if create_test_user "$TEST_USER_1" "$TEST_PASSWORD" "viewer" "CRUD Test User 1"; then
        test_pass "User created with viewer role: $TEST_USER_1"
    else
        test_fail "Failed to create user: $TEST_USER_1"
    fi
}

test_create_user_admin_role() {
    log_step 2 "Create user with admin role"

    if create_test_user "$TEST_USER_2" "$TEST_PASSWORD" "admin" "CRUD Test User 2"; then
        test_pass "User created with admin role: $TEST_USER_2"
    else
        test_fail "Failed to create user: $TEST_USER_2"
    fi
}

test_list_users() {
    log_step 3 "List users (verify present)"

    local output
    output=$($MYRICTL --admin list-users 2>&1)
    local rc=$?

    if [ $rc -eq 0 ]; then
        test_pass "list-users exits with 0"
    else
        test_fail "list-users exited with $rc"
    fi

    if echo "$output" | grep -q "$TEST_USER_1"; then
        test_pass "User $TEST_USER_1 found in list"
    else
        test_fail "User $TEST_USER_1 not found in list"
    fi

    if echo "$output" | grep -q "$TEST_USER_2"; then
        test_pass "User $TEST_USER_2 found in list"
    else
        test_fail "User $TEST_USER_2 not found in list"
    fi
}

test_delete_user_by_identity() {
    log_step 4 "Delete user by --identity"

    # Remove from tracked list (we delete manually here)
    _CREATED_USERS=("${_CREATED_USERS[@]/$TEST_USER_1}")

    local output
    output=$($MYRICTL --admin delete-user --identity "$TEST_USER_1" 2>&1)
    local rc=$?

    if [ $rc -eq 0 ]; then
        test_pass "User deleted: $TEST_USER_1"
    else
        test_fail "Failed to delete user: $TEST_USER_1"
        log_debug "Output: $output"
    fi
}

test_verify_deletion() {
    log_step 5 "Verify user deletion"

    local output
    output=$($MYRICTL --admin list-users 2>&1)

    if echo "$output" | grep -q "$TEST_USER_1"; then
        test_fail "User $TEST_USER_1 still present after deletion"
    else
        test_pass "User $TEST_USER_1 no longer in list"
    fi
}

test_duplicate_creation() {
    log_step 6 "Duplicate identity creation (expect failure)"

    # TEST_USER_2 should still exist
    local output
    output=$($MYRICTL --admin create-user \
        --identity "$TEST_USER_2" \
        --email "$TEST_USER_2" \
        --displayname "Duplicate Test" \
        --user-password "$TEST_PASSWORD" \
        --roles "viewer" 2>&1)
    local rc=$?

    if [ $rc -ne 0 ] || echo "$output" | grep -qiE "(error|already exists|duplicate|conflict)"; then
        test_pass "Duplicate user creation correctly failed"
    else
        test_fail "Duplicate user creation should have failed but succeeded"
        log_debug "Output: $output"
    fi
}

main() {
    print_test_header "User CRUD Lifecycle Test"
    require_myrictl
    require_server

    # Pre-cleanup
    delete_test_user "$TEST_USER_1"
    delete_test_user "$TEST_USER_2"

    test_create_user_with_roles
    test_create_user_admin_role
    test_list_users
    test_delete_user_by_identity
    test_verify_deletion
    test_duplicate_creation

    print_test_summary
    exit $?
}

main "$@"
