# Myriplane Functional Test Scripts

Bash-based functional tests for `myrictl` CLI and the myriplane API.

## Quick Start

```bash
# Run no-server + server tests (requires running myriplane)
./test-run-all.sh

# Run only no-server tests (no myriplane needed)
./test-run-all.sh --no-server

# Run everything including cluster import and Docker registry
./test-run-all.sh --all

# Run a specific test
./test-version-cli.sh

# Filter by pattern
./test-run-all.sh --filter jwt
```

## Prerequisites

- `myrictl` and `myriplane` binaries built (`make local`)
- For server tests: myriplane running with etcd and dex
- For cluster tests: a kubeconfig at `MYRI_TEST_KUBECONFIG` (default: `~/.kube/test2-kmaster1`)
- For Docker registry tests: Docker, mkcert, running myriplane with registry

## Common Library: `test-common.sh`

All scripts source `test-common.sh` which provides:

- **Logging**: `log_info`, `log_error`, `log_warning`, `log_success`, `log_step N MSG`, `log_debug` (requires `MYRI_TEST_DEBUG=1`)
- **Test tracking**: `test_pass MSG`, `test_fail MSG`, `test_skip MSG`, `print_test_header NAME`, `print_test_summary`
- **Server detection**: `detect_server` probes ports 443, 9443, or defaults to 19443
- **Prerequisites**: `require_command`, `require_myrictl`, `require_jq`, `require_curl`, `require_server`, `require_kubeconfig`
- **User/tenant lifecycle**: `create_test_user`, `delete_test_user`, `cleanup_test_users`, `create_test_tenant`, `delete_test_tenant`, `cleanup_test_tenants`, `cleanup_all`
- **Auth helpers**: `login_as_user`, `decode_jwt`, `jwt_field`, `api_call`, `api_status`
- **Automatic cleanup**: `trap cleanup_all EXIT` registered on source

### Writing a new test

```bash
#!/bin/bash
set -e
MYDIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"
source "$MYDIR/test-common.sh"

main() {
    print_test_header "My Test Name"
    require_server

    # your tests...
    if some_condition; then
        test_pass "thing worked"
    else
        test_fail "thing broke"
    fi

    print_test_summary
    exit $?
}
main "$@"
```

## Environment Variables

| Variable | Description | Default |
|----------|-------------|---------|
| `API_SERVER` | Override API server URL | auto-detected |
| `MYRI_TEST_PORT` | Set server port | auto-detect (443, 9443, 19443) |
| `MYRI_TEST_KUBECONFIG` | Path to kubeconfig for cluster tests | `~/.kube/test2-kmaster1` |
| `MYRI_TEST_DEBUG` | Set to `1` for debug output | `0` |
| `MYRICTL` | Override myrictl binary path | `$REPO_ROOT/myrictl` |
| `MYRIPLANE_BIN` | Override myriplane binary path | `$REPO_ROOT/myriplane` |
| `MYRICTL_PASS` | Auto-supply password for login (used by tests internally) | - |

## Test Scripts

### No server required

| Script | Coverage |
|--------|----------|
| `test-version-cli.sh` | `myrictl version`, `myrictl --version`, `myriplane version` |
| `test-init.sh` | `myrictl init` with temp config directory |

### Server required

| Script | Coverage |
|--------|----------|
| `test-version-api.sh` | `GET /api/v1/version` - status, JSON fields, no-auth, content-type |
| `test-user-login.sh` | User creation, MYRICTL_PASS login, `--interactive` expect fallback |
| `test-myrictl-pass-feature.sh` | MYRICTL_PASS env var: prompt vs. no-prompt behavior |
| `test-jwt-validation.sh` | JWT extraction for viewer+admin, decode, token validation |
| `test-rbac-permissions.sh` | RBAC: root/admin/viewer roles, GetMyPermissions API, middleware checks |
| `test-status.sh` | `status`, `status test-req`, `status req <UUID>` |
| `test-tenant-crud.sh` | `create-tenant`, `list-tenants`, `get tenants`, `delete-tenant` |
| `test-user-crud.sh` | `create-user` with roles, `list-users`, `delete-user`, duplicate rejection |
| `test-list-commands.sh` | `list-clusters`, `list-tenants`, `list-users`, `list-md`, `list-vcs` |
| `test-get-commands.sh` | `get clusters/tenants/virtualclusters/metadeployments`, `-o wide/json/yaml` |
| `test-get-env.sh` | `get-env` admin and user modes |
| `test-apply-delete.sh` | `apply` and `delete` with tenant YAML |
| `test-export-kubeconfig.sh` | `export-tenant-kubeconfig` to dir and stdout |

### Requires K8s cluster

| Script | Coverage |
|--------|----------|
| `test-cluster-import.sh` | `import-cluster`, `list-clusters`, `delete-cluster`, `--cluster-name`, `--dont-verify-import` |

### Special (requires Docker)

| Script | Coverage |
|--------|----------|
| `test-registry-docker.sh` | Registry ingest, credentials, API endpoints, OCI v1.1, Docker pull |

## Test Runner: `test-run-all.sh`

```
test-run-all.sh [options]

Options:
  --all           Run all tests (including cluster and docker)
  --no-server     Run only no-server tests
  --server-only   Run only server-required tests
  --cluster       Include cluster import tests
  --special       Include special tests (docker registry)
  --filter PAT    Run only tests matching pattern
  --stop-on-fail  Stop on first test failure
```

## Commands Without Test Coverage

| Command | Reason |
|---------|--------|
| `tenant-shell` | Launches interactive subshell |
| `contexts` / `ctx` | Uses `promptui.Select` interactive picker |
| `delete-vc` | Requires full cluster + tenant + metadeployment infrastructure |
| `delete-md` (with real MD) | Requires tenant + cluster + VC setup |
| `modify-vcnp` | Requires running virtual cluster with network policy |
| `new-cluster-template` | Currently unimplemented (TODO in source) |

These commands can only be partially tested via error-path/negative tests.
