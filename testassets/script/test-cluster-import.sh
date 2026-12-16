#!/bin/bash
#
# Test script for myrictl import-cluster
# Requires a kubeconfig for a local K8s cluster (MYRI_TEST_KUBECONFIG or ~/.kube/test2-kmaster1)
# Skips entirely if kubeconfig not found.
#

set -e

MYDIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"
source "$MYDIR/test-common.sh"

CLUSTER_NAME_OVERRIDE="test-import-$(date +%s)"
IMPORTED_CLUSTER_ID=""

test_import_cluster() {
    log_step 1 "Import cluster from kubeconfig"

    local output
    output=$($MYRICTL --admin import-cluster "$MYRI_TEST_KUBECONFIG" 2>&1)
    local rc=$?

    if [ $rc -eq 0 ]; then
        test_pass "import-cluster exits with 0"
        # Try to extract cluster ID
        IMPORTED_CLUSTER_ID=$(echo "$output" | grep -oE '[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}' | head -1)
        if [ -n "$IMPORTED_CLUSTER_ID" ]; then
            log_info "Imported cluster ID: $IMPORTED_CLUSTER_ID"
        fi
    else
        test_fail "import-cluster exited with $rc"
        log_debug "Output: $output"
    fi
}

test_cluster_in_list() {
    log_step 2 "Verify cluster in list-clusters"

    local output
    output=$($MYRICTL --admin list-clusters 2>&1)

    if [ -n "$IMPORTED_CLUSTER_ID" ]; then
        if echo "$output" | grep -q "$IMPORTED_CLUSTER_ID"; then
            test_pass "Cluster found in list-clusters by ID"
        else
            # Try short form
            local short_id="${IMPORTED_CLUSTER_ID:0:8}"
            if echo "$output" | grep -q "$short_id"; then
                test_pass "Cluster found in list-clusters by short ID"
            else
                test_fail "Imported cluster not found in list-clusters"
            fi
        fi
    else
        test_skip "No cluster ID to verify"
    fi
}

test_cluster_in_get() {
    log_step 3 "Verify cluster in get clusters"

    local output
    output=$($MYRICTL --admin get clusters 2>&1)
    local rc=$?

    if [ $rc -eq 0 ]; then
        test_pass "get clusters exits with 0"
    else
        test_fail "get clusters exited with $rc"
    fi
}

test_delete_cluster() {
    log_step 4 "Delete imported cluster"

    if [ -z "$IMPORTED_CLUSTER_ID" ]; then
        test_skip "No cluster ID to delete"
        return
    fi

    local output
    output=$($MYRICTL --admin delete-cluster "$IMPORTED_CLUSTER_ID" 2>&1)
    local rc=$?

    if [ $rc -eq 0 ]; then
        test_pass "Cluster deleted: $IMPORTED_CLUSTER_ID"
    else
        test_fail "Failed to delete cluster"
        log_debug "Output: $output"
    fi
}

test_verify_cluster_deleted() {
    log_step 5 "Verify cluster is gone"

    if [ -z "$IMPORTED_CLUSTER_ID" ]; then
        test_skip "No cluster ID to verify"
        return
    fi

    local output
    output=$($MYRICTL --admin list-clusters 2>&1)

    if echo "$output" | grep -q "$IMPORTED_CLUSTER_ID"; then
        test_fail "Cluster still present after deletion"
    else
        test_pass "Cluster no longer in list"
    fi
}

test_import_with_name_override() {
    log_step 6 "Import cluster with --cluster-name override"

    local output
    output=$($MYRICTL --admin import-cluster --cluster-name "$CLUSTER_NAME_OVERRIDE" "$MYRI_TEST_KUBECONFIG" 2>&1)
    local rc=$?

    if [ $rc -eq 0 ]; then
        test_pass "import-cluster with --cluster-name exits with 0"
        # Extract ID for cleanup
        local id
        id=$(echo "$output" | grep -oE '[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}' | head -1)
        if [ -n "$id" ]; then
            $MYRICTL --admin delete-cluster "$id" 2>/dev/null || true
        fi
    else
        test_fail "import-cluster with --cluster-name exited with $rc"
        log_debug "Output: $output"
    fi
}

test_import_dont_verify() {
    log_step 7 "Import cluster with --dont-verify-import"

    local output
    output=$($MYRICTL --admin import-cluster --dont-verify-import "$MYRI_TEST_KUBECONFIG" 2>&1)
    local rc=$?

    if [ $rc -eq 0 ]; then
        test_pass "import-cluster with --dont-verify-import exits with 0"
        # Extract ID for cleanup
        local id
        id=$(echo "$output" | grep -oE '[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}' | head -1)
        if [ -n "$id" ]; then
            $MYRICTL --admin delete-cluster "$id" 2>/dev/null || true
        fi
    else
        test_fail "import-cluster with --dont-verify-import exited with $rc"
        log_debug "Output: $output"
    fi
}

main() {
    print_test_header "Cluster Import Test (requires K8s kubeconfig)"
    require_myrictl
    require_server

    if ! require_kubeconfig; then
        print_test_summary
        exit $?
    fi

    test_import_cluster
    test_cluster_in_list
    test_cluster_in_get
    test_delete_cluster
    test_verify_cluster_deleted
    test_import_with_name_override
    test_import_dont_verify

    print_test_summary
    exit $?
}

main "$@"
