#!/bin/bash
#
# Test script for myrictl apply and myrictl delete with YAML
# Tests the apply/delete workflow using tenant YAML as the subject
#

set -e

MYDIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"
source "$MYDIR/test-common.sh"

TENANT_NAME="ta$(date +%s | tail -c 6)"
YAML_FILE=""

# Override cleanup to also remove temp file
cleanup_apply_test() {
    cleanup_all
    if [ -n "$YAML_FILE" ] && [ -f "$YAML_FILE" ]; then
        rm -f "$YAML_FILE"
    fi
}
trap cleanup_apply_test EXIT

create_tenant_yaml() {
    YAML_FILE=$(mktemp /tmp/test-tenant-XXXXXX.yaml)
    cat > "$YAML_FILE" <<EOF
myriApiversion: tenants/v1
kind: Tenant
metadata:
  name: $TENANT_NAME
spec:
  name: $TENANT_NAME
EOF
    log_info "Created tenant YAML: $YAML_FILE"
}

test_apply_tenant() {
    log_step 1 "myrictl apply (tenant YAML)"

    create_tenant_yaml

    local output
    output=$($MYRICTL --admin apply "$YAML_FILE" 2>&1)
    local rc=$?

    if [ $rc -eq 0 ]; then
        test_pass "apply exits with 0"
        # Track for cleanup in case delete test fails
        _CREATED_TENANTS+=("$TENANT_NAME")
    else
        test_fail "apply exited with $rc"
        log_error "Output: $output"
    fi
}

test_verify_applied() {
    log_step 2 "Verify tenant created via apply"

    local output
    output=$($MYRICTL --admin list-tenants 2>&1)

    if echo "$output" | grep -q "$TENANT_NAME"; then
        test_pass "Tenant $TENANT_NAME found after apply"
    else
        test_fail "Tenant $TENANT_NAME not found after apply"
        log_debug "list-tenants output: $output"
    fi
}

test_delete_via_yaml() {
    log_step 3 "myrictl delete (tenant YAML)"

    if [ ! -f "$YAML_FILE" ]; then
        test_skip "No YAML file available"
        return
    fi

    # Remove from tracked tenants since we're deleting explicitly
    _CREATED_TENANTS=()

    local output
    output=$($MYRICTL --admin delete "$YAML_FILE" 2>&1)
    local rc=$?

    if [ $rc -eq 0 ]; then
        test_pass "delete via YAML exits with 0"
    else
        test_fail "delete via YAML exited with $rc"
        log_error "Output: $output"
    fi
}

test_verify_deleted() {
    log_step 4 "Verify tenant deleted"

    # Give server a moment to process deletion
    sleep 1

    local output
    output=$($MYRICTL --admin list-tenants 2>&1)

    if echo "$output" | grep -q "$TENANT_NAME"; then
        test_fail "Tenant $TENANT_NAME still present after delete"
    else
        test_pass "Tenant $TENANT_NAME no longer in list"
    fi
}

main() {
    print_test_header "Apply/Delete YAML Test"
    require_myrictl
    require_server

    test_apply_tenant
    test_verify_applied
    test_delete_via_yaml
    test_verify_deleted

    print_test_summary
    exit $?
}

main "$@"
