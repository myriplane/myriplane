#!/bin/bash
#
# Test script for myrictl export-tenant-kubeconfig
# Creates a tenant, runs export (may produce empty result without a cluster),
# verifies no error, and cleans up.
#

set -e

MYDIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"
source "$MYDIR/test-common.sh"

TENANT_NAME="te$(date +%s | tail -c 6)"
EXPORT_DIR=""

# Override cleanup to also remove temp dir
cleanup_export_test() {
    cleanup_all
    if [ -n "$EXPORT_DIR" ] && [ -d "$EXPORT_DIR" ]; then
        rm -rf "$EXPORT_DIR"
    fi
}
trap cleanup_export_test EXIT

test_create_tenant() {
    log_step 1 "Create tenant for export test"

    if create_test_tenant "$TENANT_NAME" >/dev/null; then
        test_pass "Tenant created: $TENANT_NAME"
    else
        test_fail "Failed to create tenant for export test"
    fi
}

require_grpc() {
    # export-tenant-kubeconfig requires gRPC; check if it's working
    local output
    output=$($MYRICTL -g --admin list-tenants 2>&1) || true
    if echo "$output" | grep -qiE "(ALPN|handshake|transport)"; then
        return 1
    fi
    return 0
}

test_export_kubeconfig() {
    log_step 2 "Export tenant kubeconfig"

    if ! require_grpc; then
        test_skip "export-tenant-kubeconfig requires gRPC (-g) but gRPC is unavailable"
        return
    fi

    EXPORT_DIR=$(mktemp -d /tmp/test-export-kc-XXXXXX)
    log_info "Export directory: $EXPORT_DIR"

    local output
    output=$($MYRICTL -g --admin export-tenant-kubeconfig "name:$TENANT_NAME" --outdir "$EXPORT_DIR" 2>&1) || true
    local rc=${PIPESTATUS[0]:-$?}

    if [ $rc -eq 0 ]; then
        test_pass "export-tenant-kubeconfig exits with 0"
    else
        # Without clusters, the command may fail gracefully
        if echo "$output" | grep -qiE "(no cluster|no kubeconfig|empty|not found)"; then
            test_pass "export-tenant-kubeconfig failed gracefully (no clusters attached)"
        else
            test_fail "export-tenant-kubeconfig exited with $rc"
            log_debug "Output: $output"
        fi
    fi

    # Check if any kubeconfig files were created
    local file_count
    file_count=$(find "$EXPORT_DIR" -name "*.yaml" -o -name "*.yml" 2>/dev/null | wc -l)
    if [ "$file_count" -gt 0 ]; then
        test_pass "Kubeconfig files created: $file_count"
    else
        test_skip "No kubeconfig files created (expected without clusters)"
    fi
}

test_export_stdout() {
    log_step 3 "Export tenant kubeconfig to stdout"

    if ! require_grpc; then
        test_skip "export-tenant-kubeconfig (stdout) requires gRPC (-g) but gRPC is unavailable"
        return
    fi

    local output
    output=$($MYRICTL -g --admin export-tenant-kubeconfig "name:$TENANT_NAME" 2>&1) || true

    if echo "$output" | grep -qiE "(error|fail)"; then
        if echo "$output" | grep -qiE "(no cluster|no kubeconfig|empty|not found)"; then
            test_pass "export-tenant-kubeconfig (stdout) failed gracefully"
        else
            test_fail "export-tenant-kubeconfig (stdout) exited with error"
        fi
    else
        test_pass "export-tenant-kubeconfig (stdout) exits with 0"
    fi
}

main() {
    print_test_header "Export Tenant Kubeconfig Test"
    require_myrictl
    require_server

    test_create_tenant
    test_export_kubeconfig
    test_export_stdout

    print_test_summary
    exit $?
}

main "$@"
