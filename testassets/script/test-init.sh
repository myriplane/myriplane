#!/bin/bash
#
# Test script for myrictl init (no server required)
# Tests config file creation with a temporary HOME directory
#

set -e

MYDIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"
source "$MYDIR/test-common.sh"

# Override cleanup trap to also remove temp dir
INIT_TEST_TMPDIR=""

cleanup_init_test() {
    cleanup_all
    if [ -n "$INIT_TEST_TMPDIR" ] && [ -d "$INIT_TEST_TMPDIR" ]; then
        rm -rf "$INIT_TEST_TMPDIR"
        log_debug "Removed temp dir: $INIT_TEST_TMPDIR"
    fi
}
trap cleanup_init_test EXIT

CONF_FILE=""

test_init_creates_config() {
    log_step 1 "myrictl init creates config file"

    INIT_TEST_TMPDIR=$(mktemp -d)
    log_info "Using temp directory: $INIT_TEST_TMPDIR"

    # MYRIAGENT_CONF_PATH is the path to the config FILE itself (not a directory)
    CONF_FILE="$INIT_TEST_TMPDIR/myrictl.yaml"
    export MYRIAGENT_CONF_PATH="$CONF_FILE"

    local output
    output=$($MYRICTL init 2>&1 </dev/null || true)

    unset MYRIAGENT_CONF_PATH

    log_debug "init output: $output"

    if [ -f "$CONF_FILE" ]; then
        test_pass "Config file created at $CONF_FILE"
    else
        test_fail "Config file not created at $CONF_FILE"
        log_error "init output: $output"
    fi
}

test_config_contains_fields() {
    log_step 2 "Config file contains expected fields"

    if [ -z "$CONF_FILE" ] || [ ! -f "$CONF_FILE" ]; then
        test_skip "No config file to check"
        return
    fi

    local contents
    contents=$(cat "$CONF_FILE")
    log_debug "Config contents: $contents"

    if echo "$contents" | grep -q "api_url"; then
        test_pass "Config contains api_url"
    else
        test_fail "Config missing api_url"
    fi

    if echo "$contents" | grep -q "log_level"; then
        test_pass "Config contains log_level"
    else
        test_skip "Config does not contain log_level (may be optional)"
    fi
}

main() {
    print_test_header "myrictl init Test (no server required)"
    require_myrictl

    test_init_creates_config
    test_config_contains_fields

    print_test_summary
    exit $?
}

main "$@"
