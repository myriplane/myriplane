#!/bin/bash
#
# Test runner: executes all test scripts and produces a combined summary
#
# Usage:
#   ./test-run-all.sh              # Run server + no-server tests
#   ./test-run-all.sh --all        # Run all tests including cluster and docker
#   ./test-run-all.sh --no-server  # Run only no-server tests
#   ./test-run-all.sh --filter jwt # Run tests matching pattern
#   ./test-run-all.sh --stop-on-fail  # Stop at first failure
#

set -e

MYDIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"

# Colors
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m'

# Test categories
NO_SERVER_TESTS=(
    test-version-cli.sh
    test-init.sh
)

SERVER_TESTS=(
    test-version-api.sh
    test-user-login.sh
    test-myrictl-pass-feature.sh
    test-jwt-validation.sh
    test-rbac-permissions.sh
    test-rbac-tenant-api.sh
    test-status.sh
    test-tenant-crud.sh
    test-user-crud.sh
    test-list-commands.sh
    test-get-commands.sh
    test-get-env.sh
    test-apply-delete.sh
    test-export-kubeconfig.sh
)

CLUSTER_TESTS=(
    test-cluster-import.sh
)

SPECIAL_TESTS=(
    test-registry-docker.sh
)

# Options
RUN_NO_SERVER=true
RUN_SERVER=true
RUN_CLUSTER=false
RUN_SPECIAL=false
FILTER=""
STOP_ON_FAIL=false

# Parse arguments
while [[ $# -gt 0 ]]; do
    case $1 in
        --all)
            RUN_CLUSTER=true
            RUN_SPECIAL=true
            shift
            ;;
        --no-server)
            RUN_NO_SERVER=true
            RUN_SERVER=false
            RUN_CLUSTER=false
            RUN_SPECIAL=false
            shift
            ;;
        --server-only)
            RUN_NO_SERVER=false
            RUN_SERVER=true
            shift
            ;;
        --cluster)
            RUN_CLUSTER=true
            shift
            ;;
        --special)
            RUN_SPECIAL=true
            shift
            ;;
        --filter)
            FILTER="$2"
            shift 2
            ;;
        --stop-on-fail)
            STOP_ON_FAIL=true
            shift
            ;;
        -h|--help)
            echo "Usage: $0 [options]"
            echo ""
            echo "Options:"
            echo "  --all           Run all tests (including cluster and docker)"
            echo "  --no-server     Run only no-server tests"
            echo "  --server-only   Run only server-required tests"
            echo "  --cluster       Include cluster import tests"
            echo "  --special       Include special tests (docker registry)"
            echo "  --filter PAT    Run only tests matching pattern"
            echo "  --stop-on-fail  Stop on first test failure"
            echo "  -h, --help      Show this help"
            echo ""
            echo "Environment:"
            echo "  API_SERVER          Override API server URL"
            echo "  MYRI_TEST_PORT      Set server port (auto-detects 443, 9443, 19443)"
            echo "  MYRI_TEST_KUBECONFIG  Path to kubeconfig for cluster tests"
            echo "  MYRI_TEST_DEBUG=1   Enable debug output in tests"
            exit 0
            ;;
        *)
            echo -e "${RED}Unknown option: $1${NC}"
            exit 1
            ;;
    esac
done

# Counters
TOTAL_SCRIPTS=0
SCRIPTS_PASSED=0
SCRIPTS_FAILED=0
SCRIPTS_SKIPPED=0
FAILED_SCRIPTS=()

run_test() {
    local script="$1"
    local category="$2"

    # Apply filter
    if [ -n "$FILTER" ] && ! echo "$script" | grep -q "$FILTER"; then
        return
    fi

    local script_path="$MYDIR/$script"
    if [ ! -f "$script_path" ]; then
        echo -e "  ${YELLOW}SKIP${NC} $script (not found)"
        SCRIPTS_SKIPPED=$((SCRIPTS_SKIPPED + 1))
        TOTAL_SCRIPTS=$((TOTAL_SCRIPTS + 1))
        return
    fi

    if [ ! -x "$script_path" ]; then
        chmod +x "$script_path"
    fi

    TOTAL_SCRIPTS=$((TOTAL_SCRIPTS + 1))
    echo -e "${BLUE}--- Running: $script ($category) ---${NC}"

    if bash "$script_path" 2>&1; then
        echo -e "  ${GREEN}PASSED${NC} $script"
        SCRIPTS_PASSED=$((SCRIPTS_PASSED + 1))
    else
        echo -e "  ${RED}FAILED${NC} $script"
        SCRIPTS_FAILED=$((SCRIPTS_FAILED + 1))
        FAILED_SCRIPTS+=("$script")

        if [ "$STOP_ON_FAIL" = true ]; then
            echo -e "\n${RED}Stopping on first failure (--stop-on-fail)${NC}"
            print_summary
            exit 1
        fi
    fi
    echo ""
}

print_summary() {
    echo ""
    echo "=========================================="
    echo "  Combined Test Summary"
    echo "=========================================="
    echo -e "  Total scripts: $TOTAL_SCRIPTS"
    echo -e "  Passed:  ${GREEN}${SCRIPTS_PASSED}${NC}"
    echo -e "  Failed:  ${RED}${SCRIPTS_FAILED}${NC}"
    echo -e "  Skipped: ${YELLOW}${SCRIPTS_SKIPPED}${NC}"

    if [ ${#FAILED_SCRIPTS[@]} -gt 0 ]; then
        echo ""
        echo -e "  ${RED}Failed scripts:${NC}"
        for s in "${FAILED_SCRIPTS[@]}"; do
            echo -e "    - $s"
        done
    fi

    echo "=========================================="
}

# Main
echo ""
echo "=========================================="
echo "  Myriplane Functional Test Suite"
echo "=========================================="
echo ""

if [ "$RUN_NO_SERVER" = true ]; then
    echo -e "${BLUE}=== No-Server Tests ===${NC}"
    for script in "${NO_SERVER_TESTS[@]}"; do
        run_test "$script" "no-server"
    done
fi

if [ "$RUN_SERVER" = true ]; then
    echo -e "${BLUE}=== Server Tests ===${NC}"
    for script in "${SERVER_TESTS[@]}"; do
        run_test "$script" "server"
    done
fi

if [ "$RUN_CLUSTER" = true ]; then
    echo -e "${BLUE}=== Cluster Tests ===${NC}"
    for script in "${CLUSTER_TESTS[@]}"; do
        run_test "$script" "cluster"
    done
fi

if [ "$RUN_SPECIAL" = true ]; then
    echo -e "${BLUE}=== Special Tests ===${NC}"
    for script in "${SPECIAL_TESTS[@]}"; do
        run_test "$script" "special"
    done
fi

print_summary

if [ "$SCRIPTS_FAILED" -gt 0 ]; then
    exit 1
fi
exit 0
