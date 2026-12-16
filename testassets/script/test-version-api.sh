#!/bin/bash
#
# Test script for the /api/v1/version endpoint
# This endpoint requires no authentication and returns version info as JSON.
#

set -e

MYDIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"
source "$MYDIR/test-common.sh"

# Test 1: GET /api/v1/version returns 200
test_version_returns_200() {
    log_info "Test: GET /api/v1/version returns HTTP 200"

    local http_code
    http_code=$(curl -sk -o /dev/null -w "%{http_code}" "$API_SERVER/api/v1/version")

    if [ "$http_code" = "200" ]; then
        test_pass "HTTP status is 200 (got $http_code)"
    else
        test_fail "HTTP status is 200 (got $http_code)"
    fi
}

# Test 2: Response is valid JSON with expected fields
test_version_response_fields() {
    log_info "Test: Response contains version, buildTime, libVersion fields"

    local body
    body=$(curl -sk "$API_SERVER/api/v1/version")

    log_debug "Response body: $body"

    if ! echo "$body" | jq . >/dev/null 2>&1; then
        test_fail "Response is valid JSON"
        return
    fi
    test_pass "Response is valid JSON"

    for field in version buildTime libVersion; do
        local val
        val=$(echo "$body" | jq -r ".$field // empty")
        if [ -n "$val" ]; then
            test_pass "Field '$field' present (value: $val)"
        else
            test_fail "Field '$field' present"
        fi
    done
}

# Test 3: Version field is non-empty
test_version_non_empty() {
    log_info "Test: version field is non-empty"

    local body
    body=$(curl -sk "$API_SERVER/api/v1/version")

    local version
    version=$(echo "$body" | jq -r '.version // empty')

    if [ -n "$version" ]; then
        test_pass "version is non-empty ('$version')"
    else
        test_fail "version is non-empty (got empty string)"
    fi
}

# Test 4: No authentication required
test_version_no_auth_required() {
    log_info "Test: Endpoint works without any Authorization header"

    local http_code
    http_code=$(curl -sk -o /dev/null -w "%{http_code}" -H "Authorization:" "$API_SERVER/api/v1/version")

    if [ "$http_code" = "200" ]; then
        test_pass "Returns 200 without auth (got $http_code)"
    else
        test_fail "Returns 200 without auth (got $http_code)"
    fi
}

# Test 5: Content-Type is application/json
test_version_content_type() {
    log_info "Test: Content-Type is application/json"

    local content_type
    content_type=$(curl -sk -o /dev/null -w "%{content_type}" "$API_SERVER/api/v1/version")

    if echo "$content_type" | grep -q "application/json"; then
        test_pass "Content-Type is application/json (got $content_type)"
    else
        test_fail "Content-Type is application/json (got $content_type)"
    fi
}

main() {
    print_test_header "Version API Test (/api/v1/version)"
    require_jq
    require_server

    test_version_returns_200
    test_version_response_fields
    test_version_non_empty
    test_version_no_auth_required
    test_version_content_type

    print_test_summary
    exit $?
}

main "$@"
