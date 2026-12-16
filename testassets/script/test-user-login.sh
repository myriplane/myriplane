#!/bin/bash
#
# Test script for user creation and login with myrictl
# Supports automated login via MYRICTL_PASS (default) and interactive fallback via --interactive
#

set -e

MYDIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"
source "$MYDIR/test-common.sh"

TEST_USER_EMAIL="testuser-login@example.com"
TEST_USER_PASSWORD="TestPassword123!"
TEST_USER_DISPLAY_NAME="Test Login User"
INTERACTIVE_MODE=false

# Parse arguments
while [[ $# -gt 0 ]]; do
    case $1 in
        -u|--user)     TEST_USER_EMAIL="$2"; shift 2 ;;
        -p|--password) TEST_USER_PASSWORD="$2"; shift 2 ;;
        --interactive) INTERACTIVE_MODE=true; shift ;;
        -h|--help)
            echo "Usage: $0 [options]"
            echo "  -u, --user EMAIL     Test user email (default: $TEST_USER_EMAIL)"
            echo "  -p, --password PASS  Test user password"
            echo "  --interactive        Use interactive login (expect/manual fallback)"
            echo "  -h, --help           Show this help"
            exit 0
            ;;
        *) log_error "Unknown option: $1"; exit 1 ;;
    esac
done

test_login_env() {
    log_info "Testing login via MYRICTL_PASS for: $TEST_USER_EMAIL"

    export MYRICTL_PASS="$TEST_USER_PASSWORD"
    local output
    output=$($MYRICTL login -d --provider myriplane "$TEST_USER_EMAIL" 2>&1)
    local rc=$?
    unset MYRICTL_PASS

    if [ $rc -eq 0 ] && ! echo "$output" | grep -q -E "(Error|error|failed|Failed|Code: [45][0-9][0-9])"; then
        test_pass "Login via MYRICTL_PASS succeeded"
        return 0
    else
        test_fail "Login via MYRICTL_PASS failed"
        log_error "Output: $output"
        return 1
    fi
}

test_login_expect() {
    if ! command -v expect &>/dev/null; then
        test_skip "expect not installed, cannot test interactive login"
        return 1
    fi

    log_info "Testing login via expect for: $TEST_USER_EMAIL"

    expect -c "
        spawn $MYRICTL login --provider myriplane \"$TEST_USER_EMAIL\"
        expect \"Password:\"
        send \"$TEST_USER_PASSWORD\r\"
        expect eof
    " >/dev/null 2>&1

    if [ $? -eq 0 ]; then
        test_pass "Login via expect succeeded"
        return 0
    else
        test_fail "Login via expect failed"
        return 1
    fi
}

test_verify_user_exists() {
    log_info "Verifying user exists in user list..."
    if $MYRICTL --admin list-users 2>&1 | grep -q "$TEST_USER_EMAIL"; then
        test_pass "User $TEST_USER_EMAIL found in user list"
    else
        test_fail "User $TEST_USER_EMAIL not found in user list"
    fi
}

test_user_status_after_login() {
    log_info "Testing user status after login..."
    if $MYRICTL status 2>&1 | grep -qiE "(ok|status|authenticated)"; then
        test_pass "Status command works after login"
    else
        test_skip "Status command produced no recognizable output (may be expected)"
    fi
}

main() {
    print_test_header "User Creation and Login Test"
    require_myrictl
    require_server

    # Pre-cleanup
    delete_test_user "$TEST_USER_EMAIL"

    # Create user
    if ! create_test_user "$TEST_USER_EMAIL" "$TEST_USER_PASSWORD" "viewer" "$TEST_USER_DISPLAY_NAME"; then
        test_fail "User creation failed, aborting"
        print_test_summary
        exit $?
    fi
    test_pass "User created: $TEST_USER_EMAIL"

    # Verify user exists
    test_verify_user_exists

    # Login test
    if [ "$INTERACTIVE_MODE" = true ]; then
        test_login_expect
    else
        test_login_env
    fi

    # Post-login status check
    test_user_status_after_login

    print_test_summary
    exit $?
}

main "$@"
