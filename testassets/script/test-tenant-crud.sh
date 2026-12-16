#!/bin/bash
#
# Test script for tenant CRUD lifecycle
# Tests: create-tenant, list-tenants, get tenants, delete-tenant
#

set -e

MYDIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"
source "$MYDIR/test-common.sh"

TENANT_NAME="tc$(date +%s | tail -c 6)"
TENANT_ID=""

test_create_tenant() {
    log_step 1 "Create tenant"

    local output
    output=$(create_test_tenant "$TENANT_NAME")
    local rc=$?

    if [ $rc -eq 0 ]; then
        test_pass "Tenant created: $TENANT_NAME"
        # Try to extract tenant ID from output
        TENANT_ID=$(echo "$output" | grep -oE '[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}' | head -1)
        if [ -n "$TENANT_ID" ]; then
            log_info "Tenant ID: $TENANT_ID"
        fi
    else
        test_fail "Failed to create tenant: $TENANT_NAME"
    fi
}

test_list_tenants() {
    log_step 2 "List tenants (verify present)"

    local output
    output=$($MYRICTL --admin list-tenants 2>&1)
    local rc=$?

    if [ $rc -eq 0 ]; then
        test_pass "list-tenants exits with 0"
    else
        test_fail "list-tenants exited with $rc"
    fi

    if echo "$output" | grep -q "$TENANT_NAME"; then
        test_pass "Tenant $TENANT_NAME found in list-tenants"
    else
        test_fail "Tenant $TENANT_NAME not found in list-tenants"
        log_debug "Output: $output"
    fi
}

test_get_tenants() {
    log_step 3 "Get tenants (verify present)"

    local output
    output=$($MYRICTL --admin get tenants 2>&1)
    local rc=$?

    if [ $rc -eq 0 ]; then
        test_pass "get tenants exits with 0"
    else
        test_fail "get tenants exited with $rc"
    fi

    if echo "$output" | grep -q "$TENANT_NAME"; then
        test_pass "Tenant $TENANT_NAME found in get tenants"
    else
        test_fail "Tenant $TENANT_NAME not found in get tenants"
        log_debug "Output: $output"
    fi
}

test_delete_tenant() {
    log_step 4 "Delete tenant"

    # Use tenant name for deletion (remove from tracked list to avoid double-delete)
    _CREATED_TENANTS=()

    local output
    output=$($MYRICTL --admin delete-tenant "name:$TENANT_NAME" 2>&1)
    local rc=$?

    if [ $rc -eq 0 ]; then
        test_pass "Tenant deleted: $TENANT_NAME"
    else
        test_fail "Failed to delete tenant: $TENANT_NAME"
        log_debug "Output: $output"
    fi
}

test_verify_deleted() {
    log_step 5 "Verify tenant is gone"

    local output
    output=$($MYRICTL --admin list-tenants 2>&1)

    if echo "$output" | grep -q "$TENANT_NAME"; then
        test_fail "Tenant $TENANT_NAME still present after deletion"
    else
        test_pass "Tenant $TENANT_NAME no longer in list"
    fi
}

main() {
    print_test_header "Tenant CRUD Lifecycle Test"
    require_myrictl
    require_server

    test_create_tenant
    test_list_tenants
    test_get_tenants
    test_delete_tenant
    test_verify_deleted

    print_test_summary
    exit $?
}

main "$@"
