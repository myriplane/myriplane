#!/bin/bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 Authors of Myriplane

# Run Federation Proof-of-Concept Tests
#
# This script runs the federation test suite and all related unit tests.
#
# Usage:
#   ./scripts/federation/run_federation_tests.sh [options]
#
# Options:
#   --unit-only    Run only unit tests
#   --poc-only     Run only proof-of-concept demo
#   --verbose      Show verbose output
#   --help         Show this help message

set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"

RED='\033[0;31m'
GREEN='\033[0;32m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

show_help() {
    head -20 "$0" | grep '^#' | sed 's/^# //' | sed 's/^#//'
    exit 0
}

log_info() {
    echo -e "${BLUE}[INFO]${NC} $1"
}

log_success() {
    echo -e "${GREEN}[PASS]${NC} $1"
}

log_error() {
    echo -e "${RED}[FAIL]${NC} $1"
}

run_unit_tests() {
    log_info "Running federation unit tests..."

    echo ""
    echo "=== CRDT Package Tests ==="
    if go test -v "$PROJECT_ROOT/pkg/federation/crdt/..." 2>&1; then
        log_success "CRDT tests passed"
    else
        log_error "CRDT tests failed"
        return 1
    fi

    echo ""
    echo "=== Gossip Package Tests ==="
    if go test -v "$PROJECT_ROOT/pkg/federation/gossip/..." 2>&1; then
        log_success "Gossip tests passed"
    else
        log_error "Gossip tests failed"
        return 1
    fi

    echo ""
    echo "=== Membership Package Tests ==="
    if go test -v "$PROJECT_ROOT/pkg/federation/membership/..." 2>&1; then
        log_success "Membership tests passed"
    else
        log_error "Membership tests failed"
        return 1
    fi

    echo ""
    echo "=== Integration Tests ==="
    if go test -v "$PROJECT_ROOT/pkg/federation/..." 2>&1; then
        log_success "Integration tests passed"
    else
        log_error "Integration tests failed"
        return 1
    fi
}

run_poc_demo() {
    log_info "Running federation proof-of-concept demo..."
    echo ""

    if go run "$PROJECT_ROOT/cmd/testfederation" 2>&1; then
        log_success "Proof-of-concept demo passed"
    else
        log_error "Proof-of-concept demo failed"
        return 1
    fi
}

# Parse arguments
UNIT_ONLY=false
POC_ONLY=false
VERBOSE=false

while [[ $# -gt 0 ]]; do
    case $1 in
        --unit-only)
            UNIT_ONLY=true
            shift
            ;;
        --poc-only)
            POC_ONLY=true
            shift
            ;;
        --verbose)
            VERBOSE=true
            shift
            ;;
        --help)
            show_help
            ;;
        *)
            echo "Unknown option: $1"
            show_help
            ;;
    esac
done

cd "$PROJECT_ROOT"

echo "========================================"
echo "Federation Test Suite"
echo "========================================"
echo ""

FAILED=0

if [ "$POC_ONLY" = false ]; then
    if ! run_unit_tests; then
        FAILED=1
    fi
fi

if [ "$UNIT_ONLY" = false ]; then
    echo ""
    if ! run_poc_demo; then
        FAILED=1
    fi
fi

echo ""
echo "========================================"
if [ $FAILED -eq 0 ]; then
    log_success "All federation tests passed!"
    exit 0
else
    log_error "Some federation tests failed"
    exit 1
fi
