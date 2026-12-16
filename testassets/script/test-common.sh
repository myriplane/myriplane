#!/bin/bash
#
# test-common.sh - Shared library for myriplane functional test scripts
#
# Usage: source this file at the top of each test script:
#   MYDIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"
#   source "$MYDIR/test-common.sh"
#

# ==============================================================================
# Directory context
# ==============================================================================
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." >/dev/null 2>&1 && pwd)"
MYRICTL="${MYRICTL:-$REPO_ROOT/myrictl}"
MYRIPLANE_BIN="${MYRIPLANE_BIN:-$REPO_ROOT/myriplane}"

# ==============================================================================
# Colors
# ==============================================================================
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m'

# ==============================================================================
# Logging
# ==============================================================================
log_info()    { echo -e "${GREEN}[INFO]${NC} $1"; }
log_error()   { echo -e "${RED}[ERROR]${NC} $1"; }
log_warning() { echo -e "${YELLOW}[WARNING]${NC} $1"; }
log_success() { echo -e "${GREEN}[SUCCESS]${NC} $1"; }
log_step()    { echo -e "${BLUE}[STEP $1]${NC} $2"; }
log_debug()   { [[ "${MYRI_TEST_DEBUG:-0}" == "1" ]] && echo -e "${BLUE}[DEBUG]${NC} $1" || true; }

# ==============================================================================
# Test result tracking
# ==============================================================================
TESTS_PASSED=0
TESTS_FAILED=0
TESTS_SKIPPED=0

test_pass() {
    local msg="$1"
    log_success "PASS: ${msg}"
    TESTS_PASSED=$((TESTS_PASSED + 1))
}

test_fail() {
    local msg="$1"
    log_error "FAIL: ${msg}"
    TESTS_FAILED=$((TESTS_FAILED + 1))
}

test_skip() {
    local msg="$1"
    log_warning "SKIP: ${msg}"
    TESTS_SKIPPED=$((TESTS_SKIPPED + 1))
}

print_test_header() {
    local name="$1"
    echo ""
    echo "=========================================="
    echo "  $name"
    echo "=========================================="
    echo ""
}

print_test_summary() {
    echo ""
    echo "=========================================="
    echo "  Test Summary"
    echo "=========================================="
    echo -e "  Passed:  ${GREEN}${TESTS_PASSED}${NC}"
    echo -e "  Failed:  ${RED}${TESTS_FAILED}${NC}"
    echo -e "  Skipped: ${YELLOW}${TESTS_SKIPPED}${NC}"
    echo "=========================================="
    echo ""

    if [ "$TESTS_FAILED" -gt 0 ]; then
        log_error "Some tests failed."
        return 1
    fi
    log_success "All tests passed!"
    return 0
}

# ==============================================================================
# Server detection
# ==============================================================================
detect_server() {
    # 1. Already set
    if [ -n "${API_SERVER:-}" ]; then
        log_debug "API_SERVER already set: $API_SERVER"
        return 0
    fi

    # 2. MYRI_TEST_PORT
    if [ -n "${MYRI_TEST_PORT:-}" ]; then
        API_SERVER="https://localhost:$MYRI_TEST_PORT"
        log_debug "Using MYRI_TEST_PORT: $API_SERVER"
        return 0
    fi

    # 3. Probe 443
    if curl -sk --connect-timeout 2 "https://localhost:443/api/v1/version" >/dev/null 2>&1; then
        API_SERVER="https://localhost:443"
        log_debug "Detected server on port 443"
        return 0
    fi

    # 4. Probe 9443
    if curl -sk --connect-timeout 2 "https://localhost:9443/api/v1/version" >/dev/null 2>&1; then
        API_SERVER="https://localhost:9443"
        log_debug "Detected server on port 9443"
        return 0
    fi

    # 5. Default
    API_SERVER="https://localhost:19443"
    log_warning "No server detected, defaulting to $API_SERVER"
    return 0
}

# ==============================================================================
# Prerequisites
# ==============================================================================
require_command() {
    local name="$1"
    if ! command -v "$name" &>/dev/null; then
        log_error "Required command not found: $name"
        exit 1
    fi
}

require_myrictl() {
    if [ ! -x "$MYRICTL" ]; then
        log_error "myrictl not found or not executable at: $MYRICTL"
        log_error "Please build first: make local"
        exit 1
    fi
}

require_jq() {
    require_command jq
}

require_curl() {
    require_command curl
}

require_server() {
    detect_server
    require_curl
    if ! curl -sk --connect-timeout 5 "$API_SERVER/api/v1/version" >/dev/null 2>&1; then
        log_error "Cannot reach server at $API_SERVER - is myriplane running?"
        exit 1
    fi
    log_info "Server reachable at $API_SERVER"
}

require_kubeconfig() {
    MYRI_TEST_KUBECONFIG="${MYRI_TEST_KUBECONFIG:-$HOME/.kube/test2-kmaster1}"
    if [ ! -f "$MYRI_TEST_KUBECONFIG" ]; then
        test_skip "Kubeconfig not found at $MYRI_TEST_KUBECONFIG (set MYRI_TEST_KUBECONFIG)"
        return 1
    fi
    log_info "Using kubeconfig: $MYRI_TEST_KUBECONFIG"
    return 0
}

# ==============================================================================
# User/tenant lifecycle tracking
# ==============================================================================
_CREATED_USERS=()
_CREATED_TENANTS=()

create_test_user() {
    local identity="$1"
    local password="$2"
    local roles="${3:-viewer}"
    local display_name="${4:-Test User}"
    local email="${5:-$identity}"

    log_info "Creating test user: $identity (roles: $roles)"
    if $MYRICTL --admin create-user \
        --identity "$identity" \
        --email "$email" \
        --displayname "$display_name" \
        --user-password "$password" \
        --roles "$roles" 2>&1; then
        _CREATED_USERS+=("$identity")
        return 0
    else
        log_error "Failed to create user: $identity"
        return 1
    fi
}

delete_test_user() {
    local identity="$1"
    $MYRICTL --admin delete-user --identity "$identity" 2>/dev/null || true
}

cleanup_test_users() {
    if [ ${#_CREATED_USERS[@]} -gt 0 ]; then
        log_info "Cleaning up ${#_CREATED_USERS[@]} test user(s)..."
        for identity in "${_CREATED_USERS[@]}"; do
            delete_test_user "$identity"
        done
        _CREATED_USERS=()
    fi
}

create_test_tenant() {
    local name="$1"
    log_info "Creating test tenant: $name"
    local output
    output=$($MYRICTL --admin create-tenant "$name" 2>&1)
    local rc=$?
    if [ $rc -eq 0 ]; then
        _CREATED_TENANTS+=("$name")
        echo "$output"
        return 0
    else
        log_error "Failed to create tenant: $name"
        echo "$output"
        return 1
    fi
}

delete_test_tenant() {
    local id="$1"
    # delete-tenant expects name:NAME or uuid:UUID format
    if [[ "$id" =~ ^[0-9a-f]{8}- ]]; then
        $MYRICTL --admin delete-tenant "uuid:$id" 2>/dev/null || true
    else
        $MYRICTL --admin delete-tenant "name:$id" 2>/dev/null || true
    fi
}

cleanup_test_tenants() {
    if [ ${#_CREATED_TENANTS[@]} -gt 0 ]; then
        log_info "Cleaning up ${#_CREATED_TENANTS[@]} test tenant(s)..."
        for name in "${_CREATED_TENANTS[@]}"; do
            delete_test_tenant "$name"
        done
        _CREATED_TENANTS=()
    fi
}

cleanup_all() {
    cleanup_test_users
    cleanup_test_tenants
}

# Register cleanup on EXIT
trap cleanup_all EXIT

# ==============================================================================
# Auth helpers
# ==============================================================================
login_as_user() {
    local identity="$1"
    local password="$2"
    local provider="${3:-myriplane}"

    export MYRICTL_PASS="$password"
    local output
    output=$($MYRICTL login -d --provider "$provider" "$identity" 2>&1)
    unset MYRICTL_PASS

    # Extract token
    local token
    token=$(echo "$output" | grep -o '"token":"[^"]*"' | cut -d'"' -f4 | head -1)
    if [ -z "$token" ]; then
        token=$(echo "$output" | grep -oP 'Token: \K[^\s]+' | head -1)
    fi
    echo "$token"
}

decode_jwt() {
    local token="$1"
    local payload
    payload=$(echo "$token" | cut -d. -f2)
    # Add padding if needed
    local pad=$((4 - ${#payload} % 4))
    if [ $pad -ne 4 ]; then
        payload="${payload}$(printf '=%.0s' $(seq 1 $pad))"
    fi
    echo "$payload" | base64 -d 2>/dev/null
}

jwt_field() {
    local token="$1"
    local field="$2"
    decode_jwt "$token" | jq -r ".$field // empty"
}

api_call() {
    local method="$1"
    local path="$2"
    local token="$3"
    local data="${4:-}"

    detect_server

    local args=(-sk -X "$method")
    if [ -n "$token" ]; then
        args+=(-H "Authorization: Bearer $token")
    fi
    args+=(-H "Content-Type: application/json")
    if [ -n "$data" ]; then
        args+=(-d "$data")
    fi

    curl "${args[@]}" "${API_SERVER}${path}"
}

api_status() {
    local method="$1"
    local path="$2"
    local token="$3"
    local data="${4:-}"

    detect_server

    local args=(-sk -o /dev/null -w "%{http_code}" -X "$method")
    if [ -n "$token" ]; then
        args+=(-H "Authorization: Bearer $token")
    fi
    args+=(-H "Content-Type: application/json")
    if [ -n "$data" ]; then
        args+=(-d "$data")
    fi

    curl "${args[@]}" "${API_SERVER}${path}"
}
