#!/bin/bash
#
# Test script for CLI version commands (no server required)
# Tests: myrictl version, myrictl --version, myriplane version
#

set -e

MYDIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"
source "$MYDIR/test-common.sh"

test_myrictl_version_command() {
    log_step 1 "myrictl version command"

    if [ ! -x "$MYRICTL" ]; then
        test_skip "myrictl not found at $MYRICTL"
        return
    fi

    local output
    output=$($MYRICTL version 2>&1)
    local rc=$?

    if [ $rc -eq 0 ]; then
        test_pass "myrictl version exits with 0"
    else
        test_fail "myrictl version exited with $rc"
    fi

    if echo "$output" | grep -qiE "version|build"; then
        test_pass "myrictl version output contains version info"
    else
        test_fail "myrictl version output missing version info: $output"
    fi
}

test_myrictl_version_flag() {
    log_step 2 "myrictl --version flag"

    if [ ! -x "$MYRICTL" ]; then
        test_skip "myrictl not found at $MYRICTL"
        return
    fi

    local output
    output=$($MYRICTL --version 2>&1)
    local rc=$?

    if [ $rc -eq 0 ]; then
        test_pass "myrictl --version exits with 0"
    else
        test_fail "myrictl --version exited with $rc"
    fi

    if echo "$output" | grep -qiE "version|build"; then
        test_pass "myrictl --version output contains version info"
    else
        test_fail "myrictl --version output missing version info: $output"
    fi
}

test_myriplane_version_command() {
    log_step 3 "myriplane version command"

    if [ ! -x "$MYRIPLANE_BIN" ]; then
        test_skip "myriplane not found at $MYRIPLANE_BIN"
        return
    fi

    local output
    output=$($MYRIPLANE_BIN version 2>&1)
    local rc=$?

    if [ $rc -eq 0 ]; then
        test_pass "myriplane version exits with 0"
    else
        test_fail "myriplane version exited with $rc"
    fi

    if echo "$output" | grep -qiE "version|build"; then
        test_pass "myriplane version output contains version info"
    else
        test_fail "myriplane version output missing version info: $output"
    fi
}

main() {
    print_test_header "CLI Version Commands Test (no server required)"

    test_myrictl_version_command
    test_myrictl_version_flag
    test_myriplane_version_command

    print_test_summary
    exit $?
}

main "$@"
