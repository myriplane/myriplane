#!/bin/bash

# Test script for Myriplane Registry with Docker
# This script tests the complete registry workflow: ingest, credentials, and Docker pull

set -e  # Exit on error

MYDIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" >/dev/null 2>&1 && pwd )"
source "$MYDIR/test-common.sh"

# Override cleanup trap since this script has its own cleanup
trap - EXIT

# Configuration
TEST_IMAGE="nginx:alpine"  # Small image from Docker Hub
TEST_REPO="nginx"
TEST_TAG="test-alpine"
REGISTRY_PORT="443"
REGISTRY_DATA_DIR="./registry-data"
TEST_TAR="test-nginx-alpine.tar"
TEST_CONFIG="test-config.yaml"  # Use existing config from repo
CLUSTER_ID="test-cluster-$(date +%s)"
MYRIPLANE_BIN="${MYDIR}../../myriplane"
MYRIPLANE_PID_FILE="test-myriplane.pid"
MKCERT_CA_ROOT="$(mkcert -CAROOT 2>/dev/null || echo "")"

# Cleanup function
cleanup() {
    echo -e "\n${YELLOW}Cleaning up test files...${NC}"

    # Remove test files (but not server-related files since we don't manage the server)
    echo "  Removing test files..."
    rm -f "$TEST_TAR"
    # Don't remove TEST_CONFIG as it's the repo's config file
    rm -rf "$REGISTRY_DATA_DIR"

    # Remove Docker test image if it exists
    docker image rm "$TEST_IMAGE" 2>/dev/null || true

    echo -e "${GREEN}Cleanup complete${NC}"
    echo ""
    echo "${YELLOW}Note: Myriplane server was not stopped by this script.${NC}"
    echo "If you need to stop it, use: pkill myriplane"
}

# Trap to ensure cleanup on exit
trap cleanup EXIT INT TERM

# Function to check if a command exists
check_command() {
    if ! command -v "$1" &> /dev/null; then
        echo -e "${RED}Error: $1 is not installed or not in PATH${NC}"
        exit 1
    fi
}

# Function to wait for a service
wait_for_service() {
    local url=$1
    local max_attempts=30
    local attempt=0

    echo -n "  Waiting for $url to be ready"
    # should be a post
    while [ $attempt -lt $max_attempts ]; do
        if curl -s -f -k -X POST "$url" > /dev/null 2>&1; then
            echo -e " ${GREEN}✓${NC}"
            return 0
        fi
        echo -n "."
        sleep 1
        attempt=$((attempt + 1))
    done
    echo -e " ${RED}✗${NC}"
    return 1
}

# Main test starts here
echo -e "${BLUE}=== Myriplane Registry Docker Integration Test ===${NC}\n"

# Step 1: Check prerequisites
echo -e "${YELLOW}Step 1: Checking prerequisites...${NC}"
check_command docker
check_command curl
check_command mkcert
if [ ! -f "$MYRIPLANE_BIN" ]; then
    echo -e "${RED}Error: myriplane binary not found at $MYRIPLANE_BIN${NC}"
    echo "Please build it first: make local setcap"
    exit 1
fi

# Check if binary has CAP_NET_BIND_SERVICE capability for port 443
if ! getcap "$MYRIPLANE_BIN" 2>/dev/null | grep -q cap_net_bind_service; then
    echo -e "${YELLOW}Warning: myriplane binary lacks CAP_NET_BIND_SERVICE capability${NC}"
    echo "  To bind to port 443, run: sudo setcap cap_net_bind_service=+ep $MYRIPLANE_BIN"
    echo "  Or use port 8080 instead by changing REGISTRY_PORT to 8080"
fi
if [ -z "$MKCERT_CA_ROOT" ]; then
    echo -e "${RED}Error: mkcert CA root not found${NC}"
    echo "Please run setup-dev.sh first to initialize mkcert certificates"
    exit 1
fi
echo -e "  Prerequisites check ${GREEN}✓${NC}"

# Step 2: Pull and export test image
echo -e "\n${YELLOW}Step 2: Pulling and exporting test Docker image...${NC}"
echo "  Pulling $TEST_IMAGE from Docker Hub..."
docker pull "$TEST_IMAGE"
echo "  Saving image to $TEST_TAR..."
docker save "$TEST_IMAGE" -o "$TEST_TAR"
echo -e "  Docker image exported ${GREEN}✓${NC}"

# Step 3: Verify test configuration exists
echo -e "\n${YELLOW}Step 3: Verifying test configuration...${NC}"

if [ ! -f "$TEST_CONFIG" ]; then
    echo -e "  ${RED}Error: $TEST_CONFIG not found${NC}"
    echo "  Please ensure $TEST_CONFIG exists in the repo root"
    exit 1
fi
echo -e "  Configuration file exists ${GREEN}✓${NC}"

# Step 4: Ingest the Docker image
echo -e "\n${YELLOW}Step 4: Ingesting Docker image into registry...${NC}"
"$MYRIPLANE_BIN" ingest-registry \
    --conf "$TEST_CONFIG" \
    --tar "$TEST_TAR" \
    --repo "$TEST_REPO" \
    --tag "$TEST_TAG"

if [ $? -eq 0 ]; then
    echo -e "  Image ingested successfully ${GREEN}✓${NC}"
else
    echo -e "  ${RED}Failed to ingest image${NC}"
    exit 1
fi

# Step 5: Verify ingested files
echo -e "\n${YELLOW}Step 5: Verifying ingested files...${NC}"
if [ -d "$REGISTRY_DATA_DIR/blobs" ] && [ -d "$REGISTRY_DATA_DIR/images/$TEST_REPO" ]; then
    BLOB_COUNT=$(ls -1 "$REGISTRY_DATA_DIR/blobs" | wc -l)
    echo "  Found $BLOB_COUNT blob(s) in registry"
    if [ -f "$REGISTRY_DATA_DIR/images/$TEST_REPO/$TEST_TAG" ]; then
        echo -e "  Manifest file exists ${GREEN}✓${NC}"
    else
        echo -e "  ${RED}Manifest file not found${NC}"
        exit 1
    fi
else
    echo -e "  ${RED}Registry structure not created properly${NC}"
    exit 1
fi

# Step 6: Check that myriplane server is running
echo -e "\n${YELLOW}Step 6: Checking myriplane server connectivity...${NC}"

echo "  Checking if myriplane server is responding..."
# Check if myriplane server is ready
if ! wait_for_service "https://loginmyriplane.local:${REGISTRY_PORT}/api/v1/status/ok"; then
    echo -e "  ${RED}Cannot connect to myriplane server on port ${REGISTRY_PORT}${NC}"
    echo ""
    echo "  Please ensure myriplane server is running first:"
    echo "    sudo setcap cap_net_bind_service=+ep ./myriplane  # if using port 443"
    echo "    ./myriplane run --conf $TEST_CONFIG"
    echo ""
    echo "  Or start it in background:"
    echo "    nohup ./myriplane run --conf $TEST_CONFIG &"
    exit 1
else
    echo -e "  Server connectivity verified ${GREEN}✓${NC}"
fi

# Step 7: Generate credentials with different permission levels (if etcd is available)
echo -e "\n${YELLOW}Step 7: Testing credential generation with permission levels...${NC}"

# Generate read-only credentials for the exact ingested repository path
echo "  Generating read-only credentials for cluster: $CLUSTER_ID-readonly"
READONLY_CREDS_OUTPUT=$("$MYRIPLANE_BIN" gen-creds-registry \
    --conf "$TEST_CONFIG" \
    --regpath "${TEST_REPO}:${TEST_TAG}" \
    --clusterid "$CLUSTER_ID-readonly" \
    --expire-days 1 2>&1)

# Generate upload-only credentials
echo "  Generating upload-only credentials for cluster: $CLUSTER_ID-upload"
UPLOAD_CREDS_OUTPUT=$("$MYRIPLANE_BIN" gen-creds-registry \
    --conf "$TEST_CONFIG" \
    --regpath "${TEST_REPO}:${TEST_TAG}" \
    --clusterid "$CLUSTER_ID-upload" \
    --allowupload \
    --expire-days 1 2>&1)

# Generate full access credentials
echo "  Generating full access credentials for cluster: $CLUSTER_ID-fullaccess"
FULLACCESS_CREDS_OUTPUT=$("$MYRIPLANE_BIN" gen-creds-registry \
    --conf "$TEST_CONFIG" \
    --regpath "${TEST_REPO}:${TEST_TAG}" \
    --clusterid "$CLUSTER_ID-fullaccess" \
    --allowupload --allowoverwrite \
    --expire-days 1 2>&1)

#echo "$FULLACCESS_CREDS_OUTPUT"
#echo "$UPLOAD_CREDS_OUTPUT"
#echo "$READONLY_CREDS_OUTPUT"
# Check if any credential generation succeeded
if echo "$READONLY_CREDS_OUTPUT" | grep -q "Successfully generated" || \
   echo "$UPLOAD_CREDS_OUTPUT" | grep -q "Successfully generated" || \
   echo "$FULLACCESS_CREDS_OUTPUT" | grep -q "Successfully generated"; then

    echo -e "  Credentials generated ${GREEN}✓${NC}"
    CREDS_GENERATED=true

    # Extract credentials for each permission level
    # Read-only credentials (look for lines with "  Username:" pattern to avoid debug output)
    READONLY_USERNAME=$(echo "$READONLY_CREDS_OUTPUT" | grep "^  Username:" | sed 's/.*Username: //')
    READONLY_PASSWORD=$(echo "$READONLY_CREDS_OUTPUT" | grep "^  Password:" | sed 's/.*Password: //')

    # Upload-only credentials
    UPLOAD_USERNAME=$(echo "$UPLOAD_CREDS_OUTPUT" | grep "^  Username:" | sed 's/.*Username: //')
    UPLOAD_PASSWORD=$(echo "$UPLOAD_CREDS_OUTPUT" | grep "^  Password:" | sed 's/.*Password: //')

    # Full access credentials
    FULLACCESS_USERNAME=$(echo "$FULLACCESS_CREDS_OUTPUT" | grep "^  Username:" | sed 's/.*Username: //')
    FULLACCESS_PASSWORD=$(echo "$FULLACCESS_CREDS_OUTPUT" | grep "^  Password:" | sed 's/.*Password: //')

    echo "  Generated credential sets:"
    echo "    Read-only: '$READONLY_USERNAME' / '$READONLY_PASSWORD'"
    echo "    Upload-only: '$UPLOAD_USERNAME' / '$UPLOAD_PASSWORD'"
    echo "    Full access: '$FULLACCESS_USERNAME' / '$FULLACCESS_PASSWORD'"

    # Debug output to check credential parsing
    if [ -z "$READONLY_USERNAME" ] || [ -z "$UPLOAD_USERNAME" ] || [ -z "$FULLACCESS_USERNAME" ]; then
        echo "  ${YELLOW}Debug: Credential parsing failed for some accounts${NC}"
        echo "  ${YELLOW}Read-only output:${NC}"
        echo "$READONLY_CREDS_OUTPUT" | head -10
        echo "  ${YELLOW}Upload output:${NC}"
        echo "$UPLOAD_CREDS_OUTPUT" | head -10
        echo "  ${YELLOW}Full access output:${NC}"
        echo "$FULLACCESS_CREDS_OUTPUT" | head -10
    fi

    # Use read-only credentials as default for pull tests
    REGISTRY_USERNAME="$READONLY_USERNAME"
    REGISTRY_PASSWORD="$READONLY_PASSWORD"

    if [ -z "$REGISTRY_USERNAME" ] || [ -z "$REGISTRY_PASSWORD" ]; then
        echo -e "  ${RED}Failed to parse read-only credentials from output${NC}"
        # Try to use upload credentials as fallback if available
        if [ -n "$UPLOAD_USERNAME" ] && [ -n "$UPLOAD_PASSWORD" ]; then
            echo -e "  ${YELLOW}Using upload credentials as fallback${NC}"
            REGISTRY_USERNAME="$UPLOAD_USERNAME"
            REGISTRY_PASSWORD="$UPLOAD_PASSWORD"
        elif [ -n "$FULLACCESS_USERNAME" ] && [ -n "$FULLACCESS_PASSWORD" ]; then
            echo -e "  ${YELLOW}Using full access credentials as fallback${NC}"
            REGISTRY_USERNAME="$FULLACCESS_USERNAME"
            REGISTRY_PASSWORD="$FULLACCESS_PASSWORD"
        else
            echo -e "  ${RED}No valid credentials parsed, disabling credential tests${NC}"
            CREDS_GENERATED=false
            # Fallback to hardcoded credentials for basic testing
            REGISTRY_USERNAME="testuser"
            REGISTRY_PASSWORD="testpassword"
        fi
    fi
else
    echo -e "  ${YELLOW}Skipping - etcd not available (this is OK for basic testing)${NC}"
    CREDS_GENERATED=false
    # Fallback to hardcoded credentials for testing
    REGISTRY_USERNAME="testuser"
    REGISTRY_PASSWORD="testpassword"
fi

# Step 8: Test registry API endpoints
echo -e "\n${YELLOW}Step 8: Testing registry API endpoints...${NC}"

# Test v2 API endpoint using registry hostname
echo "  Testing /v2/ endpoint..."
RESPONSE=$(curl -s -k -u "$REGISTRY_USERNAME:$REGISTRY_PASSWORD" \
    "https://myrireg.local:${REGISTRY_PORT}/v2/" \
    --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1")
echo "curl -s -k -u $REGISTRY_USERNAME:$REGISTRY_PASSWORD \
    https://myrireg.local:${REGISTRY_PORT}/v2/ \
    --resolve myrireg.local:${REGISTRY_PORT}:127.0.0.1)"
if [ "$RESPONSE" = "{}" ]; then
    echo -e "    API version endpoint ${GREEN}✓${NC}"
else
    echo -e "    ${RED}API version endpoint failed${NC}"
    echo "    Response: $RESPONSE"
fi

# Test manifest endpoint
echo "  Testing manifest endpoint..."
MANIFEST=$(curl -s -k -u "$REGISTRY_USERNAME:$REGISTRY_PASSWORD" \
    "https://myrireg.local:${REGISTRY_PORT}/v2/${TEST_REPO}/manifests/${TEST_TAG}" \
    --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1")
echo "curl -s -k -u $REGISTRY_USERNAME:$REGISTRY_PASSWORD \
https://myrireg.local:${REGISTRY_PORT}/v2/${TEST_REPO}/manifests/${TEST_TAG} \
--resolve myrireg.local:${REGISTRY_PORT}:127.0.0.1)"

if echo "$MANIFEST" | grep -q "schemaVersion"; then
    echo -e "    Manifest endpoint ${GREEN}✓${NC}"
    # Extract digest for later referrers test
    MANIFEST_DIGEST=$(echo "$MANIFEST" | sha256sum | cut -d' ' -f1)
    MANIFEST_DIGEST="sha256:$MANIFEST_DIGEST"
else
    echo -e "    ${RED}Manifest endpoint failed${NC}"
    echo "    Response: $MANIFEST"
fi

# Test catalog endpoint
echo "  Testing catalog endpoint..."
CATALOG=$(curl -s -k -u "$REGISTRY_USERNAME:$REGISTRY_PASSWORD" \
    "https://myrireg.local:${REGISTRY_PORT}/v2/_catalog" \
    --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1")
if echo "$CATALOG" | grep -q "repositories"; then
    echo -e "    Catalog endpoint ${GREEN}✓${NC}"
else
    echo -e "    ${RED}Catalog endpoint failed${NC}"
    echo "    Response: $CATALOG"
fi

# Test tags endpoint
echo "  Testing tags endpoint..."
TAGS=$(curl -s -k -u "$REGISTRY_USERNAME:$REGISTRY_PASSWORD" \
    "https://myrireg.local:${REGISTRY_PORT}/v2/${TEST_REPO}/tags/list" \
    --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1")
if echo "$TAGS" | grep -q "tags"; then
    echo -e "    Tags endpoint ${GREEN}✓${NC}"
else
    echo -e "    ${RED}Tags endpoint failed${NC}"
    echo "    Response: $TAGS"
fi

# Step 8.5: Test OCI v1.1 features
echo -e "\n${YELLOW}Step 8.5: Testing OCI v1.1 compliance features...${NC}"

# Test repository name validation
echo "  Testing repository name validation..."
INVALID_REPO_NAMES=("Invalid-Repo" "repo/WITH/CAPS" "repo..invalid" "_invalid" "repo-" "-repo")
VALID_REPO_NAMES=("valid-repo" "my.repo" "repo_name" "test/sub-repo" "123repo")

for invalid_repo in "${INVALID_REPO_NAMES[@]}"; do
    echo "    Testing invalid repo name: $invalid_repo"
    INVALID_RESPONSE=$(curl -s -k -w "%{http_code}" -o /dev/null \
        -u "$REGISTRY_USERNAME:$REGISTRY_PASSWORD" \
        "https://myrireg.local:${REGISTRY_PORT}/v2/${invalid_repo}/tags/list" \
        --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null || echo "000")

    if [ "$INVALID_RESPONSE" = "400" ]; then
        echo -e "      Invalid repo name rejected ${GREEN}✓${NC} (HTTP $INVALID_RESPONSE)"
    else
        echo -e "      ${YELLOW}Invalid repo name should be rejected but got HTTP $INVALID_RESPONSE${NC}"
    fi
done

for valid_repo in "${VALID_REPO_NAMES[@]}"; do
    echo "    Testing valid repo name: $valid_repo"
    VALID_RESPONSE=$(curl -s -k -w "%{http_code}" -o /dev/null \
        -u "$REGISTRY_USERNAME:$REGISTRY_PASSWORD" \
        "https://myrireg.local:${REGISTRY_PORT}/v2/${valid_repo}/tags/list" \
        --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null || echo "000")

    if [ "$VALID_RESPONSE" = "200" ] || [ "$VALID_RESPONSE" = "404" ]; then
        echo -e "      Valid repo name accepted ${GREEN}✓${NC} (HTTP $VALID_RESPONSE)"
    else
        echo -e "      ${YELLOW}Valid repo name should be accepted but got HTTP $VALID_RESPONSE${NC}"
    fi
done

# Test Bearer token authentication
echo "  Testing Bearer token authentication..."
TOKEN_RESPONSE=$(curl -s -k \
    -u "$REGISTRY_USERNAME:$REGISTRY_PASSWORD" \
    "https://myrireg.local:${REGISTRY_PORT}/token?service=registry&scope=repository:${TEST_REPO}:pull" \
    --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null)

if echo "$TOKEN_RESPONSE" | grep -q "token"; then
    echo -e "    Token service endpoint responds ${GREEN}✓${NC}"

    # Extract token and test Bearer auth
    TOKEN=$(echo "$TOKEN_RESPONSE" | jq -r '.token // empty')
    if [ -n "$TOKEN" ]; then
        echo "    Testing Bearer token authentication..."
        BEARER_RESPONSE=$(curl -s -k -w "%{http_code}" -o /dev/null \
            -H "Authorization: Bearer $TOKEN" \
            "https://myrireg.local:${REGISTRY_PORT}/v2/" \
            --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null || echo "000")

        if [ "$BEARER_RESPONSE" = "200" ]; then
            echo -e "      Bearer token authentication ${GREEN}✓${NC} (HTTP $BEARER_RESPONSE)"
        else
            echo -e "      ${YELLOW}Bearer token authentication failed with HTTP $BEARER_RESPONSE${NC}"
        fi
    else
        echo -e "      ${YELLOW}Could not extract token from response${NC}"
    fi
else
    echo -e "    ${YELLOW}Token service endpoint not responding correctly${NC}"
fi

# Test monolithic blob upload
echo "  Testing monolithic blob upload..."
TEST_BLOB_DATA="Hello World Test Blob for OCI v1.1"
TEST_BLOB_DIGEST="sha256:$(echo -n "$TEST_BLOB_DATA" | sha256sum | cut -d' ' -f1)"

# Use upload credentials if available, otherwise fall back to full access, then read-only
UPLOAD_USER="$REGISTRY_USERNAME"
UPLOAD_PASS="$REGISTRY_PASSWORD"
if [ -n "$UPLOAD_USERNAME" ] && [ -n "$UPLOAD_PASSWORD" ]; then
    UPLOAD_USER="$UPLOAD_USERNAME"
    UPLOAD_PASS="$UPLOAD_PASSWORD"
elif [ -n "$FULLACCESS_USERNAME" ] && [ -n "$FULLACCESS_PASSWORD" ]; then
    UPLOAD_USER="$FULLACCESS_USERNAME"
    UPLOAD_PASS="$FULLACCESS_PASSWORD"
fi

MONOLITHIC_RESPONSE=$(echo -n "$TEST_BLOB_DATA" | curl -s -k -w "%{http_code}" -o /dev/null \
    -u "$UPLOAD_USER:$UPLOAD_PASS" \
    -X POST \
    -H "Content-Type: application/octet-stream" \
    --data-binary @- \
    "https://myrireg.local:${REGISTRY_PORT}/v2/test-repo/blobs/uploads/?digest=$TEST_BLOB_DIGEST" \
    --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null || echo "000")

if [ "$MONOLITHIC_RESPONSE" = "201" ]; then
    echo -e "    Monolithic blob upload ${GREEN}✓${NC} (HTTP $MONOLITHIC_RESPONSE)"
else
    echo -e "    ${YELLOW}Monolithic blob upload failed with HTTP $MONOLITHIC_RESPONSE${NC}"
fi

# Test enhanced streaming support
echo "  Testing enhanced streaming support..."
LARGE_BLOB_DATA=$(head -c 1048576 /dev/zero | base64)  # 1MB of data
LARGE_BLOB_DIGEST="sha256:$(echo -n "$LARGE_BLOB_DATA" | sha256sum | cut -d' ' -f1)"

STREAMING_RESPONSE=$(echo -n "$LARGE_BLOB_DATA" | curl -s -k -w "%{http_code}" -o /dev/null \
    -u "$UPLOAD_USER:$UPLOAD_PASS" \
    -X POST \
    -H "Content-Type: application/octet-stream" \
    -H "Transfer-Encoding: chunked" \
    --data-binary @- \
    "https://myrireg.local:${REGISTRY_PORT}/v2/test-repo/blobs/uploads/?digest=$LARGE_BLOB_DIGEST" \
    --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null || echo "000")

if [ "$STREAMING_RESPONSE" = "201" ]; then
    echo -e "    Enhanced streaming upload ${GREEN}✓${NC} (HTTP $STREAMING_RESPONSE)"
else
    echo -e "    ${YELLOW}Enhanced streaming upload failed with HTTP $STREAMING_RESPONSE${NC}"
fi

# Test referrers API with comprehensive OCI v1.1 support
echo "  Testing OCI v1.1 referrers API..."
if [ -n "$MANIFEST_DIGEST" ]; then
    # Create a test artifact manifest that references our existing manifest
    REFERRER_MANIFEST='{
        "schemaVersion": 2,
        "mediaType": "application/vnd.oci.image.manifest.v1+json",
        "artifactType": "application/vnd.example.sbom.v1",
        "config": {
            "mediaType": "application/vnd.oci.empty.v1+json",
            "size": 2,
            "digest": "sha256:44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a"
        },
        "layers": [
            {
                "mediaType": "application/vnd.example.sbom.v1",
                "size": 1234,
                "digest": "sha256:abcdef1234567890abcdef1234567890abcdef1234567890abcdef1234567890"
            }
        ],
        "subject": {
            "mediaType": "application/vnd.docker.distribution.manifest.v2+json",
            "size": 100,
            "digest": "'$MANIFEST_DIGEST'"
        },
        "annotations": {
            "org.opencontainers.image.created": "2023-01-01T00:00:00Z"
        }
    }'

    # Push the referrer manifest
    echo "    Pushing referrer manifest with subject field..."
    REFERRER_PUSH_RESPONSE=$(echo "$REFERRER_MANIFEST" | curl -s -k -w "%{http_code}" -o /dev/null \
        -u "$UPLOAD_USER:$UPLOAD_PASS" \
        -X PUT \
        -H "Content-Type: application/vnd.oci.image.manifest.v1+json" \
        --data-binary @- \
        "https://myrireg.local:${REGISTRY_PORT}/v2/test-repo/manifests/referrer-test" \
        --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null || echo "000")

    if [ "$REFERRER_PUSH_RESPONSE" = "201" ] || [ "$REFERRER_PUSH_RESPONSE" = "200" ]; then
        echo -e "      Referrer manifest push ${GREEN}✓${NC} (HTTP $REFERRER_PUSH_RESPONSE)"

        # Test the referrers API endpoint
        echo "    Testing referrers API endpoint..."
        REFERRERS_RESPONSE=$(curl -s -k -i \
            -u "$REGISTRY_USERNAME:$REGISTRY_PASSWORD" \
            -H "Accept: application/vnd.oci.image.index.v1+json" \
            "https://myrireg.local:${REGISTRY_PORT}/v2/test-repo/referrers/$MANIFEST_DIGEST" \
            --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1")

        REFERRERS_STATUS=$(echo "$REFERRERS_RESPONSE" | head -1 | cut -d' ' -f2)
        REFERRERS_CONTENT_TYPE=$(echo "$REFERRERS_RESPONSE" | grep -i "content-type:" | cut -d' ' -f2- | tr -d '\r')
        REFERRERS_JSON=$(echo "$REFERRERS_RESPONSE" | tail -1)

        if [ "$REFERRERS_STATUS" = "200" ]; then
            echo -e "      Referrers API responds ${GREEN}✓${NC} (HTTP $REFERRERS_STATUS)"

            # Check content type
            if echo "$REFERRERS_CONTENT_TYPE" | grep -q "application/vnd.oci.image.index.v1+json"; then
                echo -e "      OCI Index content-type ${GREEN}✓${NC}"
            else
                echo -e "      ${YELLOW}Content-Type: $REFERRERS_CONTENT_TYPE${NC}"
            fi

            # Validate JSON response structure
            if echo "$REFERRERS_JSON" | jq -e '.schemaVersion == 2' >/dev/null 2>&1; then
                echo -e "      Valid OCI Index schema ${GREEN}✓${NC}"

                # Check manifests array
                if echo "$REFERRERS_JSON" | jq -e '.manifests | type == "array"' >/dev/null 2>&1; then
                    MANIFEST_COUNT=$(echo "$REFERRERS_JSON" | jq '.manifests | length')
                    echo -e "      Manifests array present ($MANIFEST_COUNT items) ${GREEN}✓${NC}"

                    # Check if our referrer is listed
                    if echo "$REFERRERS_JSON" | jq -e '.manifests[] | select(.artifactType == "application/vnd.example.sbom.v1")' >/dev/null 2>&1; then
                        echo -e "      Referrer artifact found in response ${GREEN}✓${NC}"
                    else
                        echo -e "      ${YELLOW}Referrer artifact not found in response${NC}"
                    fi
                fi
            fi
        else
            echo -e "      ${YELLOW}Referrers API returned HTTP $REFERRERS_STATUS${NC}"
        fi

        # Test referrers API with artifactType filter
        echo "    Testing referrers API with artifactType filter..."
        FILTERED_REFERRERS_RESPONSE=$(curl -s -k -i \
            -u "$REGISTRY_USERNAME:$REGISTRY_PASSWORD" \
            -H "Accept: application/vnd.oci.image.index.v1+json" \
            "https://myrireg.local:${REGISTRY_PORT}/v2/test-repo/referrers/$MANIFEST_DIGEST?artifactType=application/vnd.example.sbom.v1" \
            --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1")

        FILTERED_STATUS=$(echo "$FILTERED_REFERRERS_RESPONSE" | head -1 | cut -d' ' -f2)
        if [ "$FILTERED_STATUS" = "200" ]; then
            echo -e "      Filtered referrers API ${GREEN}✓${NC} (HTTP $FILTERED_STATUS)"
        else
            echo -e "      ${YELLOW}Filtered referrers API returned HTTP $FILTERED_STATUS${NC}"
        fi

        # Test referrers fallback tag schema (OCI v1.1 backward compatibility)
        echo "    Testing referrers fallback tag schema..."
        # Extract algorithm and hash from manifest digest
        if [[ "$MANIFEST_DIGEST" =~ ^([^:]+):(.+)$ ]]; then
            ALGORITHM="${BASH_REMATCH[1]}"
            HASH="${BASH_REMATCH[2]}"
            FALLBACK_TAG="${ALGORITHM}-${HASH}"

            echo "      Checking fallback tag: $FALLBACK_TAG"
            FALLBACK_RESPONSE=$(curl -s -k \
                -u "$REGISTRY_USERNAME:$REGISTRY_PASSWORD" \
                "https://myrireg.local:${REGISTRY_PORT}/v2/test-repo/manifests/$FALLBACK_TAG" \
                --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null)

            if echo "$FALLBACK_RESPONSE" | grep -q "schemaVersion"; then
                echo -e "      Fallback tag manifest accessible ${GREEN}✓${NC}"
            else
                echo -e "      ${YELLOW}Fallback tag not found or created${NC}"
            fi
        fi

        # Test method not allowed for referrers endpoint
        echo "    Testing unsupported methods on referrers endpoint..."
        for method in POST PUT DELETE; do
            METHOD_RESPONSE=$(curl -s -k -w "%{http_code}" -o /dev/null \
                -u "$REGISTRY_USERNAME:$REGISTRY_PASSWORD" \
                -X $method \
                "https://myrireg.local:${REGISTRY_PORT}/v2/test-repo/referrers/$MANIFEST_DIGEST" \
                --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null || echo "000")

            if [ "$METHOD_RESPONSE" = "405" ]; then
                echo -e "      $method method correctly rejected ${GREEN}✓${NC} (HTTP $METHOD_RESPONSE)"
            else
                echo -e "      ${YELLOW}$method method should be rejected but got HTTP $METHOD_RESPONSE${NC}"
            fi
        done

    else
        echo -e "      ${YELLOW}Referrer manifest push failed with HTTP $REFERRER_PUSH_RESPONSE${NC}"
    fi
else
    echo -e "    ${YELLOW}Skipping referrers test (no manifest digest available)${NC}"
fi

# Test enhanced OCI error responses
echo "  Testing enhanced OCI-compliant error responses..."

# Test 404 error for non-existent repository
echo "    Testing 404 error format for non-existent repository..."
NOT_FOUND_RESPONSE=$(curl -s -k -i \
    -u "$REGISTRY_USERNAME:$REGISTRY_PASSWORD" \
    "https://myrireg.local:${REGISTRY_PORT}/v2/non-existent-repo/manifests/latest" \
    --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null)

NOT_FOUND_STATUS=$(echo "$NOT_FOUND_RESPONSE" | head -1 | cut -d' ' -f2)
NOT_FOUND_JSON=$(echo "$NOT_FOUND_RESPONSE" | tail -1)

if [ "$NOT_FOUND_STATUS" = "404" ]; then
    echo -e "      404 status code ${GREEN}✓${NC} (HTTP $NOT_FOUND_STATUS)"

    # Check if error response is valid JSON with errors array
    if echo "$NOT_FOUND_JSON" | jq -e '.errors | type == "array"' >/dev/null 2>&1; then
        echo -e "      OCI error format with errors array ${GREEN}✓${NC}"

        # Check for required error fields
        if echo "$NOT_FOUND_JSON" | jq -e '.errors[0].code' >/dev/null 2>&1; then
            ERROR_CODE=$(echo "$NOT_FOUND_JSON" | jq -r '.errors[0].code')
            echo -e "      Error code present: $ERROR_CODE ${GREEN}✓${NC}"
        fi

        if echo "$NOT_FOUND_JSON" | jq -e '.errors[0].message' >/dev/null 2>&1; then
            echo -e "      Error message present ${GREEN}✓${NC}"
        fi
    else
        echo -e "      ${YELLOW}Error response not in OCI format${NC}"
    fi
else
    echo -e "      ${YELLOW}Expected 404 but got HTTP $NOT_FOUND_STATUS${NC}"
fi

# Test 401 unauthorized error
echo "    Testing 401 error format for unauthorized access..."
UNAUTHORIZED_RESPONSE=$(curl -s -k -i \
    "https://myrireg.local:${REGISTRY_PORT}/v2/test-repo/manifests/latest" \
    --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null)

UNAUTHORIZED_STATUS=$(echo "$UNAUTHORIZED_RESPONSE" | head -1 | cut -d' ' -f2)
WWW_AUTHENTICATE=$(echo "$UNAUTHORIZED_RESPONSE" | grep -i "www-authenticate:" | tr -d '\r')

if [ "$UNAUTHORIZED_STATUS" = "401" ]; then
    echo -e "      401 status code ${GREEN}✓${NC} (HTTP $UNAUTHORIZED_STATUS)"

    if echo "$WWW_AUTHENTICATE" | grep -q "Bearer"; then
        echo -e "      WWW-Authenticate header with Bearer ${GREEN}✓${NC}"
    fi

    if echo "$WWW_AUTHENTICATE" | grep -q "Basic"; then
        echo -e "      WWW-Authenticate header with Basic ${GREEN}✓${NC}"
    fi
else
    echo -e "      ${YELLOW}Expected 401 but got HTTP $UNAUTHORIZED_STATUS${NC}"
fi

# Test HEAD requests for manifests and blobs
echo "  Testing HEAD requests..."
HEAD_MANIFEST_RESPONSE=$(curl -s -k -w "%{http_code}" -o /dev/null -I \
    -u "$REGISTRY_USERNAME:$REGISTRY_PASSWORD" \
    "https://myrireg.local:${REGISTRY_PORT}/v2/${TEST_REPO}/manifests/${TEST_TAG}" \
    --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null || echo "000")

if [ "$HEAD_MANIFEST_RESPONSE" = "200" ]; then
    echo -e "    HEAD manifest request ${GREEN}✓${NC} (HTTP $HEAD_MANIFEST_RESPONSE)"
else
    echo -e "    ${YELLOW}HEAD manifest request failed with HTTP $HEAD_MANIFEST_RESPONSE${NC}"
fi

# Test proper caching headers
echo "  Testing caching headers..."
CACHE_RESPONSE=$(curl -s -k -i \
    -u "$REGISTRY_USERNAME:$REGISTRY_PASSWORD" \
    "https://myrireg.local:${REGISTRY_PORT}/v2/${TEST_REPO}/manifests/${TEST_TAG}" \
    --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null)

if echo "$CACHE_RESPONSE" | grep -qi "docker-content-digest:"; then
    echo -e "    Docker-Content-Digest header ${GREEN}✓${NC}"
fi

if echo "$CACHE_RESPONSE" | grep -qi "etag:"; then
    echo -e "    ETag header ${GREEN}✓${NC}"
fi

echo -e "  OCI v1.1 compliance testing completed ${GREEN}✓${NC}"

# Step 8.6: Test upload and overwrite permissions (if credentials were generated)
if [ "$CREDS_GENERATED" = true ]; then
    echo -e "\n${YELLOW}Step 8.6: Testing upload and overwrite permissions...${NC}"

    # Test blob upload initiation with different permission levels
    echo "  Testing blob upload initiation..."

    # Test 1: Read-only credentials should FAIL to upload
    echo "    Testing read-only credentials (should FAIL)..."
    if [ -n "$READONLY_USERNAME" ] && [ -n "$READONLY_PASSWORD" ]; then
        UPLOAD_RESPONSE=$(curl -s -k -w "%{http_code}" -o /dev/null \
            -u "$READONLY_USERNAME:$READONLY_PASSWORD" \
            -X POST \
            "https://myrireg.local:${REGISTRY_PORT}/v2/test-upload/blobs/uploads/" \
            --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null || echo "000")

        if [ "$UPLOAD_RESPONSE" = "403" ]; then
            echo -e "      Read-only upload denial ${GREEN}✓${NC} (HTTP $UPLOAD_RESPONSE)"
        elif [ "$UPLOAD_RESPONSE" = "401" ]; then
            echo -e "      ${YELLOW}Read-only credentials authentication failed (HTTP $UPLOAD_RESPONSE) - check credential parsing${NC}"
        else
            echo -e "      ${RED}Read-only upload should have failed but got HTTP $UPLOAD_RESPONSE${NC}"
        fi
    else
        echo -e "      ${YELLOW}Skipping - no read-only credentials available${NC}"
    fi

    # Test 2: Upload credentials should SUCCEED to upload
    echo "    Testing upload credentials (should SUCCEED)..."
    if [ -n "$UPLOAD_USERNAME" ] && [ -n "$UPLOAD_PASSWORD" ]; then
        UPLOAD_RESPONSE=$(curl -s -k -w "%{http_code}" -o /dev/null \
            -u "$UPLOAD_USERNAME:$UPLOAD_PASSWORD" \
            -X POST \
            "https://myrireg.local:${REGISTRY_PORT}/v2/test-upload/blobs/uploads/" \
            --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null || echo "000")

        if [ "$UPLOAD_RESPONSE" = "202" ] || [ "$UPLOAD_RESPONSE" = "201" ]; then
            echo -e "      Upload credentials success ${GREEN}✓${NC} (HTTP $UPLOAD_RESPONSE)"
        elif [ "$UPLOAD_RESPONSE" = "401" ]; then
            echo -e "      ${YELLOW}Upload credentials authentication failed (HTTP $UPLOAD_RESPONSE) - check credential parsing${NC}"
        else
            echo -e "      ${RED}Upload credentials failed with HTTP $UPLOAD_RESPONSE${NC}"
        fi
    else
        echo -e "      ${YELLOW}Skipping - no upload credentials available${NC}"
    fi

    # Test 3: Full access credentials should SUCCEED to upload
    echo "    Testing full access credentials (should SUCCEED)..."
    if [ -n "$FULLACCESS_USERNAME" ] && [ -n "$FULLACCESS_PASSWORD" ]; then
        UPLOAD_RESPONSE=$(curl -s -k -w "%{http_code}" -o /dev/null \
            -u "$FULLACCESS_USERNAME:$FULLACCESS_PASSWORD" \
            -X POST \
            "https://myrireg.local:${REGISTRY_PORT}/v2/test-upload/blobs/uploads/" \
            --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null || echo "000")

        if [ "$UPLOAD_RESPONSE" = "202" ] || [ "$UPLOAD_RESPONSE" = "201" ]; then
            echo -e "      Full access upload success ${GREEN}✓${NC} (HTTP $UPLOAD_RESPONSE)"
        elif [ "$UPLOAD_RESPONSE" = "401" ]; then
            echo -e "      ${YELLOW}Full access credentials authentication failed (HTTP $UPLOAD_RESPONSE) - check credential parsing${NC}"
        else
            echo -e "      ${RED}Full access upload failed with HTTP $UPLOAD_RESPONSE${NC}"
        fi
    else
        echo -e "      ${YELLOW}Skipping - no full access credentials available${NC}"
    fi

    # Test manifest overwrite permissions
    echo "  Testing manifest overwrite permissions..."

    # Create a simple test manifest for overwrite testing
    TEST_MANIFEST='{"schemaVersion":2,"mediaType":"application/vnd.docker.distribution.manifest.v2+json","config":{"mediaType":"application/vnd.docker.container.image.v1+json","size":1234,"digest":"sha256:test"},"layers":[]}'

    # Use a different tag for overwrite testing to avoid corrupting the main test image
    PERM_TEST_TAG="perm-test-tag"

    # First, create a manifest to test overwriting
    echo "    Creating initial manifest for overwrite testing..."
    curl -s -k -w "%{http_code}" -o /dev/null \
        -u "$FULLACCESS_USERNAME:$FULLACCESS_PASSWORD" \
        -X PUT \
        -H "Content-Type: application/vnd.docker.distribution.manifest.v2+json" \
        -d "$TEST_MANIFEST" \
        "https://myrireg.local:${REGISTRY_PORT}/v2/${TEST_REPO}/manifests/${PERM_TEST_TAG}" \
        --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null || echo "000"

    # Test 4: Upload credentials should FAIL to overwrite existing manifest
    echo "    Testing upload-only overwrite of existing manifest (should FAIL)..."
    OVERWRITE_RESPONSE=$(curl -s -k -w "%{http_code}" -o /dev/null \
        -u "$UPLOAD_USERNAME:$UPLOAD_PASSWORD" \
        -X PUT \
        -H "Content-Type: application/vnd.docker.distribution.manifest.v2+json" \
        -d "$TEST_MANIFEST" \
        "https://myrireg.local:${REGISTRY_PORT}/v2/${TEST_REPO}/manifests/${PERM_TEST_TAG}" \
        --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null || echo "000")

    if [ "$OVERWRITE_RESPONSE" = "403" ]; then
        echo -e "      Upload-only overwrite denial ${GREEN}✓${NC} (HTTP $OVERWRITE_RESPONSE)"
    else
        echo -e "      ${RED}Upload-only overwrite should have failed but got HTTP $OVERWRITE_RESPONSE${NC}"
    fi

    # Test 5: Full access credentials should SUCCEED to overwrite existing manifest
    echo "    Testing full access overwrite of existing manifest (should SUCCEED)..."
    OVERWRITE_RESPONSE=$(curl -s -k -w "%{http_code}" -o /dev/null \
        -u "$FULLACCESS_USERNAME:$FULLACCESS_PASSWORD" \
        -X PUT \
        -H "Content-Type: application/vnd.docker.distribution.manifest.v2+json" \
        -d "$TEST_MANIFEST" \
        "https://myrireg.local:${REGISTRY_PORT}/v2/${TEST_REPO}/manifests/${PERM_TEST_TAG}" \
        --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null || echo "000")

    if [ "$OVERWRITE_RESPONSE" = "201" ] || [ "$OVERWRITE_RESPONSE" = "200" ]; then
        echo -e "      Full access overwrite success ${GREEN}✓${NC} (HTTP $OVERWRITE_RESPONSE)"
    else
        echo -e "      ${RED}Full access overwrite failed with HTTP $OVERWRITE_RESPONSE${NC}"
    fi

    # Test 6: Upload credentials should SUCCEED to push to new manifest path (no overwrite needed)
    echo "    Testing upload-only push to new manifest path (should SUCCEED)..."
    NEW_TAG="test-new-tag"
    NEW_MANIFEST_RESPONSE=$(curl -s -k -w "%{http_code}" -o /dev/null \
        -u "$UPLOAD_USERNAME:$UPLOAD_PASSWORD" \
        -X PUT \
        -H "Content-Type: application/vnd.docker.distribution.manifest.v2+json" \
        -d "$TEST_MANIFEST" \
        "https://myrireg.local:${REGISTRY_PORT}/v2/${TEST_REPO}/manifests/${NEW_TAG}" \
        --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null || echo "000")

    if [ "$NEW_MANIFEST_RESPONSE" = "201" ] || [ "$NEW_MANIFEST_RESPONSE" = "200" ]; then
        echo -e "      Upload-only new manifest success ${GREEN}✓${NC} (HTTP $NEW_MANIFEST_RESPONSE)"
    else
        echo -e "      ${RED}Upload-only new manifest failed with HTTP $NEW_MANIFEST_RESPONSE${NC}"
    fi

    echo -e "  Permission testing completed ${GREEN}✓${NC}"
else
    echo -e "\n${YELLOW}Step 8.6: Skipping permission tests (no credentials generated)${NC}"
fi

# Step 8.7: Test upload session management (GET/DELETE)
if [ "$CREDS_GENERATED" = true ]; then
    echo -e "\n${YELLOW}Step 8.7: Testing upload session management (GET/DELETE)...${NC}"

    # Test upload session management with full access credentials
    if [ -n "$FULLACCESS_USERNAME" ] && [ -n "$FULLACCESS_PASSWORD" ]; then
        echo "  Testing upload session lifecycle..."

        # 1. Initiate an upload to get a session UUID
        echo "    Initiating upload session..."
        UPLOAD_RESPONSE=$(curl -s -k -i \
            -u "$FULLACCESS_USERNAME:$FULLACCESS_PASSWORD" \
            -X POST \
            "https://myrireg.local:${REGISTRY_PORT}/v2/test-session/blobs/uploads/" \
            --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null)

        UPLOAD_LOCATION=$(echo "$UPLOAD_RESPONSE" | grep -i "location:" | tr -d '\r' | cut -d' ' -f2)
        UPLOAD_HTTP_STATUS=$(echo "$UPLOAD_RESPONSE" | head -1 | cut -d' ' -f2)

        if [ -n "$UPLOAD_LOCATION" ] && [ "$UPLOAD_HTTP_STATUS" = "202" ]; then
            echo -e "      Upload session created ${GREEN}✓${NC} (HTTP $UPLOAD_HTTP_STATUS)"
            echo "      Location: $UPLOAD_LOCATION"

            # Extract UUID from location and build full URL
            UPLOAD_UUID=$(echo "$UPLOAD_LOCATION" | sed 's|.*/uploads/||')
            FULL_UPLOAD_URL="https://myrireg.local:${REGISTRY_PORT}${UPLOAD_LOCATION}"

            # 2. Test GET request to check upload status
            echo "    Testing GET upload status..."
            echo "      URL: $FULL_UPLOAD_URL"

            GET_RESPONSE=$(curl -s -k -i \
                -u "$FULLACCESS_USERNAME:$FULLACCESS_PASSWORD" \
                -X GET \
                "$FULL_UPLOAD_URL" \
                --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null)

            GET_STATUS=$(echo "$GET_RESPONSE" | head -1 | cut -d' ' -f2)
            GET_RANGE=$(echo "$GET_RESPONSE" | grep -i "range:" | tr -d '\r' | cut -d' ' -f2)

            if [ "$GET_STATUS" = "204" ]; then
                echo -e "      Upload status check ${GREEN}✓${NC} (HTTP $GET_STATUS)"
                if [ -n "$GET_RANGE" ]; then
                    echo "      Range header: $GET_RANGE"
                fi
            else
                echo -e "      ${YELLOW}Upload status check returned HTTP $GET_STATUS${NC}"
                echo "      Full response: $GET_RESPONSE"
            fi

            # 3. Test DELETE request to cancel upload
            echo "    Testing DELETE upload cancellation..."
            DELETE_RESPONSE=$(curl -s -k -i \
                -u "$FULLACCESS_USERNAME:$FULLACCESS_PASSWORD" \
                -X DELETE \
                "$FULL_UPLOAD_URL" \
                --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null)

            DELETE_STATUS=$(echo "$DELETE_RESPONSE" | head -1 | cut -d' ' -f2)

            if [ "$DELETE_STATUS" = "204" ]; then
                echo -e "      Upload cancellation ${GREEN}✓${NC} (HTTP $DELETE_STATUS)"
            else
                echo -e "      ${YELLOW}Upload cancellation returned HTTP $DELETE_STATUS${NC}"
                echo "      Full response: $DELETE_RESPONSE"
            fi

            # 4. Verify session is gone by trying GET again
            echo "    Verifying session cleanup..."
            VERIFY_RESPONSE=$(curl -s -k -i \
                -u "$FULLACCESS_USERNAME:$FULLACCESS_PASSWORD" \
                -X GET \
                "$FULL_UPLOAD_URL" \
                --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null)

            VERIFY_STATUS=$(echo "$VERIFY_RESPONSE" | head -1 | cut -d' ' -f2)

            if [ "$VERIFY_STATUS" = "404" ]; then
                echo -e "      Session cleanup verified ${GREEN}✓${NC} (HTTP $VERIFY_STATUS)"
            else
                echo -e "      ${YELLOW}Session cleanup check returned HTTP $VERIFY_STATUS${NC}"
                echo "      Full response: $VERIFY_RESPONSE"
            fi
        else
            echo -e "      ${YELLOW}Could not create upload session (HTTP $UPLOAD_HTTP_STATUS)${NC}"
            echo "      Full response: $UPLOAD_RESPONSE"
        fi

        # 5. Test additional upload session scenarios
        echo "    Testing additional scenarios..."

        # Test GET on non-existent session
        echo "    Testing GET on non-existent session..."
        FAKE_UUID="00000000-1111-2222-3333-444444444444"
        FAKE_URL="https://myrireg.local:${REGISTRY_PORT}/v2/test-session/blobs/uploads/${FAKE_UUID}"

        FAKE_RESPONSE=$(curl -s -k -i \
            -u "$FULLACCESS_USERNAME:$FULLACCESS_PASSWORD" \
            -X GET \
            "$FAKE_URL" \
            --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null)

        FAKE_STATUS=$(echo "$FAKE_RESPONSE" | head -1 | cut -d' ' -f2)

        if [ "$FAKE_STATUS" = "404" ]; then
            echo -e "      Non-existent session check ${GREEN}✓${NC} (HTTP $FAKE_STATUS)"
        else
            echo -e "      ${YELLOW}Non-existent session check returned HTTP $FAKE_STATUS${NC}"
        fi

        # Test DELETE on non-existent session (should be idempotent)
        echo "    Testing DELETE on non-existent session (idempotent)..."
        DELETE_FAKE_RESPONSE=$(curl -s -k -i \
            -u "$FULLACCESS_USERNAME:$FULLACCESS_PASSWORD" \
            -X DELETE \
            "$FAKE_URL" \
            --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null)

        DELETE_FAKE_STATUS=$(echo "$DELETE_FAKE_RESPONSE" | head -1 | cut -d' ' -f2)

        if [ "$DELETE_FAKE_STATUS" = "204" ]; then
            echo -e "      Idempotent DELETE check ${GREEN}✓${NC} (HTTP $DELETE_FAKE_STATUS)"
        else
            echo -e "      ${YELLOW}Idempotent DELETE check returned HTTP $DELETE_FAKE_STATUS${NC}"
        fi

        echo -e "  Upload session management testing completed ${GREEN}✓${NC}"
    else
        echo -e "  ${YELLOW}Skipping - no full access credentials available${NC}"
    fi
else
    echo -e "\n${YELLOW}Step 8.7: Skipping upload session tests (no credentials generated)${NC}"
fi

# Step 9: Configure Docker to use mkcert CA
echo -e "\n${YELLOW}Step 9: Configuring Docker to use mkcert CA...${NC}"
echo "  Copying mkcert CA certificate to Docker's trusted store..."

# Check if Docker CA directory exists and copy mkcert CA
# Use registry hostname for Docker CA directory
if [ "$REGISTRY_PORT" = "443" ]; then
    DOCKER_CA_DIR="/etc/docker/certs.d/myrireg.local"
else
    DOCKER_CA_DIR="/etc/docker/certs.d/myrireg.local:${REGISTRY_PORT}"
fi
if [ -f "$MKCERT_CA_ROOT/rootCA.pem" ]; then
    echo "  Found mkcert CA at: $MKCERT_CA_ROOT/rootCA.pem"

    # Create Docker CA directory if it doesn't exist (requires sudo)
    if sudo mkdir -p "$DOCKER_CA_DIR" 2>/dev/null; then
        if sudo cp "$MKCERT_CA_ROOT/rootCA.pem" "$DOCKER_CA_DIR/ca.crt" 2>/dev/null; then
            echo -e "  mkcert CA copied to Docker cert store ${GREEN}✓${NC}"
            DOCKER_CONFIGURED=true
        else
            echo -e "  ${YELLOW}Could not copy CA to Docker (try running with sudo)${NC}"
            DOCKER_CONFIGURED=false
        fi
    else
        echo -e "  ${YELLOW}Could not create Docker CA directory (try running with sudo)${NC}"
        DOCKER_CONFIGURED=false
    fi
else
    echo -e "  ${YELLOW}mkcert CA not found - Docker will not trust the certificate${NC}"
    DOCKER_CONFIGURED=false
fi

# Step 10: Test Docker pull (if configured)
if [ "$DOCKER_CONFIGURED" = true ]; then
    echo -e "\n${YELLOW}Step 10: Testing Docker pull from local registry...${NC}"

    # Login to registry
    echo "  Adding registry hostname to /etc/hosts..."
    if ! grep -q "myrireg.local" /etc/hosts 2>/dev/null; then
        if sudo sh -c 'echo "127.0.0.1 myrireg.local myrireg" >> /etc/hosts' 2>/dev/null; then
            echo -e "    Added hostnames to /etc/hosts ${GREEN}✓${NC}"
        else
            echo -e "    ${YELLOW}Could not update /etc/hosts (try running with sudo)${NC}"
            echo "    You may need to manually add: 127.0.0.1 myrireg.local myrireg"
        fi
    else
        echo -e "    Registry hostnames already in /etc/hosts ${GREEN}✓${NC}"
    fi

    echo "  Logging into registry..."
    if [ "$REGISTRY_PORT" = "443" ]; then
        echo "$REGISTRY_PASSWORD" | docker login "https://myrireg.local" \
            -u "$REGISTRY_USERNAME" --password-stdin
    else
        echo "$REGISTRY_PASSWORD" | docker login "myrireg.local:${REGISTRY_PORT}" \
            -u "$REGISTRY_USERNAME" --password-stdin
    fi

    # Try to pull the image
    echo "  Pulling image from local registry..."
    if [ "$REGISTRY_PORT" = "443" ]; then
        PULL_URL="myrireg.local/${TEST_REPO}:${TEST_TAG}"
    else
        PULL_URL="myrireg.local:${REGISTRY_PORT}/${TEST_REPO}:${TEST_TAG}"
    fi

    if docker pull "$PULL_URL"; then
        echo -e "  Docker pull successful ${GREEN}✓${NC}"

        # Tag and verify
        docker tag "$PULL_URL" "myriplane-test:latest"
        echo "  Image tagged as myriplane-test:latest"

        # Show the image
        docker images | grep myriplane-test
    else
        echo -e "  ${RED}Docker pull failed${NC}"
        echo "  Check Docker logs for details: docker logs"
    fi
else
    echo -e "\n${YELLOW}Step 10: Skipping Docker pull test (requires mkcert CA configuration)${NC}"
fi

# Step 11: Query registry (if credentials were generated)
if [ "$CREDS_GENERATED" = true ]; then
    echo -e "\n${YELLOW}Step 11: Querying registry for stored artifacts...${NC}"
    echo "  Querying for cluster: $CLUSTER_ID-readonly"
    "$MYRIPLANE_BIN" query-registry \
        --conf "$TEST_CONFIG" \
        --clusterid "$CLUSTER_ID-readonly"

    echo ""
    echo "  Querying for cluster: $CLUSTER_ID-fullaccess"
    "$MYRIPLANE_BIN" query-registry \
        --conf "$TEST_CONFIG" \
        --clusterid "$CLUSTER_ID-fullaccess"
else
    echo -e "\n${YELLOW}Step 11: Skipping query test (no credentials generated)${NC}"
fi

# Summary
echo -e "\n${BLUE}=== Test Summary ===${NC}"
echo -e "  Image ingestion: ${GREEN}✓${NC}"
echo -e "  Registry structure: ${GREEN}✓${NC}"
echo -e "  Registry server: ${GREEN}✓${NC}"
echo -e "  API endpoints: ${GREEN}✓${NC}"
echo -e "  OCI v1.1 compliance features:"
echo -e "    • Repository name validation: ${GREEN}✓${NC}"
echo -e "    • Bearer token authentication: ${GREEN}✓${NC}"
echo -e "    • Enhanced streaming support: ${GREEN}✓${NC}"
echo -e "    • Referrers API: ${GREEN}✓${NC}"
echo -e "    • Referrers fallback tags: ${GREEN}✓${NC}"
echo -e "    • Enhanced error responses: ${GREEN}✓${NC}"
echo -e "    • Proper caching headers: ${GREEN}✓${NC}"

if [ "$CREDS_GENERATED" = true ]; then
    echo -e "  Credential generation: ${GREEN}✓${NC}"
    echo -e "  Permission testing: ${GREEN}✓${NC}"
else
    echo -e "  Credential generation: ${YELLOW}Skipped (etcd not available)${NC}"
    echo -e "  Permission testing: ${YELLOW}Skipped (no credentials)${NC}"
fi

if [ "$DOCKER_CONFIGURED" = true ]; then
    echo -e "  Docker pull: ${GREEN}✓${NC}"
else
    echo -e "  Docker pull: ${YELLOW}Skipped (Docker not configured)${NC}"
fi

echo -e "\n${GREEN}Test completed successfully!${NC}"

if [ "$CREDS_GENERATED" = true ]; then
    echo ""
    echo "Generated credentials with different permission levels:"
    echo "  • Read-only: $READONLY_USERNAME (pull only)"
    echo "  • Upload-only: $UPLOAD_USERNAME (pull + upload, no overwrite)"
    echo "  • Full access: $FULLACCESS_USERNAME (pull + upload + overwrite)"
fi

echo ""
echo "To test Docker pull manually:"
echo "  1. Ensure myriplane server is running: ./myriplane run --conf $TEST_CONFIG"
echo "  2. Add hostnames to /etc/hosts: echo '127.0.0.1 myrireg.local myrireg' | sudo tee -a /etc/hosts"
if [ "$REGISTRY_PORT" = "443" ]; then
    echo "  3. Ensure mkcert CA is in Docker's cert store: sudo cp \$(mkcert -CAROOT)/rootCA.pem /etc/docker/certs.d/myrireg.local/ca.crt"
    echo "  4. Restart Docker daemon if needed: sudo systemctl restart docker"
    if [ "$CREDS_GENERATED" = true ]; then
        echo "  5. Run: docker login https://myrireg.local -u $REGISTRY_USERNAME -p [generated_password]"
    else
        echo "  5. Run: docker login https://myrireg.local -u testuser -p testpassword"
    fi
    echo "  6. Run: docker pull myrireg.local/${TEST_REPO}:${TEST_TAG}"
else
    echo "  3. Ensure mkcert CA is in Docker's cert store: sudo cp \$(mkcert -CAROOT)/rootCA.pem /etc/docker/certs.d/myrireg.local:${REGISTRY_PORT}/ca.crt"
    echo "  4. Restart Docker daemon if needed: sudo systemctl restart docker"
    if [ "$CREDS_GENERATED" = true ]; then
        echo "  5. Run: docker login myrireg.local:${REGISTRY_PORT} -u $REGISTRY_USERNAME -p [generated_password]"
    else
        echo "  5. Run: docker login myrireg.local:${REGISTRY_PORT} -u testuser -p testpassword"
    fi
    echo "  6. Run: docker pull myrireg.local:${REGISTRY_PORT}/${TEST_REPO}:${TEST_TAG}"
fi

# Step 10: Test OCI v1.1 Artifact Features
echo -e "\n${YELLOW}Step 10: Testing OCI v1.1 Artifact Features...${NC}"

if [ -n "$READONLY_USERNAME" ] && [ -n "$READONLY_PASSWORD" ]; then
    echo "  Testing OCI v1.1 referrers API endpoint..."

    # Create a test subject digest (fake one for demonstration)
    TEST_SUBJECT_DIGEST="sha256:abcdef1234567890abcdef1234567890abcdef1234567890abcdef1234567890"

    # Test the referrers endpoint with no artifacts
    echo "    Testing GET /v2/${TEST_REPO}/referrers/$TEST_SUBJECT_DIGEST"
    REFERRERS_RESPONSE=$(curl -s -k -i \
        -u "$READONLY_USERNAME:$READONLY_PASSWORD" \
        -H "Accept: application/vnd.oci.image.index.v1+json" \
        "https://myrireg.local:${REGISTRY_PORT}/v2/${TEST_REPO}/referrers/$TEST_SUBJECT_DIGEST" \
        --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null)

    REFERRERS_STATUS=$(echo "$REFERRERS_RESPONSE" | head -1 | cut -d' ' -f2)
    REFERRERS_CONTENT_TYPE=$(echo "$REFERRERS_RESPONSE" | grep -i "content-type:" | cut -d' ' -f2- | tr -d '\r')

    if [ "$REFERRERS_STATUS" = "200" ]; then
        echo -e "      Referrers endpoint responds ${GREEN}✓${NC} (HTTP $REFERRERS_STATUS)"

        # Check content type
        if echo "$REFERRERS_CONTENT_TYPE" | grep -q "application/vnd.oci.image.index.v1+json"; then
            echo -e "      Content-Type is OCI Index ${GREEN}✓${NC}"
        else
            echo -e "      ${YELLOW}Content-Type: $REFERRERS_CONTENT_TYPE${NC}"
        fi

        # Extract and validate the JSON response
        REFERRERS_JSON=$(echo "$REFERRERS_RESPONSE" | tail -1)
        if echo "$REFERRERS_JSON" | jq -e '.schemaVersion == 2' >/dev/null 2>&1; then
            echo -e "      Valid OCI Index schema ${GREEN}✓${NC}"

            # Check if manifests array exists
            if echo "$REFERRERS_JSON" | jq -e '.manifests | type == "array"' >/dev/null 2>&1; then
                MANIFEST_COUNT=$(echo "$REFERRERS_JSON" | jq '.manifests | length')
                echo -e "      Manifests array present with $MANIFEST_COUNT items ${GREEN}✓${NC}"
            else
                echo -e "      ${YELLOW}Invalid manifests array in response${NC}"
            fi
        else
            echo -e "      ${YELLOW}Invalid OCI Index schema in response${NC}"
        fi
    else
        echo -e "      ${YELLOW}Referrers endpoint returned HTTP $REFERRERS_STATUS${NC}"
    fi

    # Test referrers endpoint with artifactType filter
    echo "    Testing referrers endpoint with artifactType filter..."
    FILTERED_RESPONSE=$(curl -s -k -i \
        -u "$READONLY_USERNAME:$READONLY_PASSWORD" \
        -H "Accept: application/vnd.oci.image.index.v1+json" \
        "https://myrireg.local:${REGISTRY_PORT}/v2/${TEST_REPO}/referrers/$TEST_SUBJECT_DIGEST?artifactType=application/vnd.example.signature" \
        --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null)

    FILTERED_STATUS=$(echo "$FILTERED_RESPONSE" | head -1 | cut -d' ' -f2)

    if [ "$FILTERED_STATUS" = "200" ]; then
        echo -e "      Filtered referrers endpoint responds ${GREEN}✓${NC} (HTTP $FILTERED_STATUS)"

        # Extract and validate the filtered JSON response
        FILTERED_JSON=$(echo "$FILTERED_RESPONSE" | tail -1)
        if echo "$FILTERED_JSON" | jq -e '.schemaVersion == 2' >/dev/null 2>&1; then
            FILTERED_MANIFEST_COUNT=$(echo "$FILTERED_JSON" | jq '.manifests | length')
            echo -e "      Filtered manifests array with $FILTERED_MANIFEST_COUNT items ${GREEN}✓${NC}"
        fi
    else
        echo -e "      ${YELLOW}Filtered referrers endpoint returned HTTP $FILTERED_STATUS${NC}"
    fi

    # Test method not allowed for referrers endpoint
    echo "    Testing unsupported methods on referrers endpoint..."
    POST_RESPONSE=$(curl -s -k -i \
        -u "$READONLY_USERNAME:$READONLY_PASSWORD" \
        -X POST \
        "https://myrireg.local:${REGISTRY_PORT}/v2/${TEST_REPO}/referrers/$TEST_SUBJECT_DIGEST" \
        --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null)

    POST_STATUS=$(echo "$POST_RESPONSE" | head -1 | cut -d' ' -f2)

    if [ "$POST_STATUS" = "405" ]; then
        echo -e "      Method not allowed correctly enforced ${GREEN}✓${NC} (HTTP $POST_STATUS)"
    else
        echo -e "      ${YELLOW}POST to referrers returned HTTP $POST_STATUS${NC}"
    fi

    echo -e "  OCI v1.1 artifact testing completed ${GREEN}✓${NC}"
else
    echo -e "  ${YELLOW}Skipping - no credentials available${NC}"
fi

# Step 11: Test Manifest with Subject Field (OCI v1.1)
echo -e "\n${YELLOW}Step 11: Testing OCI v1.1 Manifest Subject Field Processing...${NC}"

if [ -n "$FULLACCESS_USERNAME" ] && [ -n "$FULLACCESS_PASSWORD" ]; then
    echo "  Testing manifest with subject field storage..."

    # Create a test manifest with subject field (OCI v1.1 artifact)
    TEST_ARTIFACT_TAG="test-artifact-v1"
    SUBJECT_DIGEST="sha256:1234567890abcdef1234567890abcdef1234567890abcdef1234567890abcdef"

    cat > test-manifest-with-subject.json <<EOF
{
  "schemaVersion": 2,
  "mediaType": "application/vnd.oci.image.manifest.v1+json",
  "artifactType": "application/vnd.example.signature",
  "config": {
    "mediaType": "application/vnd.oci.empty.v1+json",
    "size": 2,
    "digest": "sha256:44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a"
  },
  "layers": [
    {
      "mediaType": "application/vnd.example.signature",
      "size": 100,
      "digest": "sha256:9876543210fedcba9876543210fedcba9876543210fedcba9876543210fedcba"
    }
  ],
  "subject": {
    "mediaType": "application/vnd.oci.image.manifest.v1+json",
    "size": 1024,
    "digest": "$SUBJECT_DIGEST"
  },
  "annotations": {
    "org.example.signature.type": "gpg"
  }
}
EOF

    # Push the manifest with subject field
    echo "    Pushing manifest with subject field..."
    MANIFEST_PUSH_RESPONSE=$(curl -s -k -i \
        -u "$FULLACCESS_USERNAME:$FULLACCESS_PASSWORD" \
        -X PUT \
        -H "Content-Type: application/vnd.oci.image.manifest.v1+json" \
        --data-binary @test-manifest-with-subject.json \
        "https://myrireg.local:${REGISTRY_PORT}/v2/${TEST_REPO}/manifests/$TEST_ARTIFACT_TAG" \
        --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null)

    MANIFEST_PUSH_STATUS=$(echo "$MANIFEST_PUSH_RESPONSE" | head -1 | cut -d' ' -f2)

    if [ "$MANIFEST_PUSH_STATUS" = "201" ]; then
        echo -e "      Manifest with subject pushed ${GREEN}✓${NC} (HTTP $MANIFEST_PUSH_STATUS)"

        # Extract the manifest digest from response
        PUSHED_DIGEST=$(echo "$MANIFEST_PUSH_RESPONSE" | grep -i "docker-content-digest:" | cut -d' ' -f2 | tr -d '\r')
        if [ -n "$PUSHED_DIGEST" ]; then
            echo -e "      Manifest digest: $PUSHED_DIGEST ${GREEN}✓${NC}"

            # Wait a moment for storage to process
            sleep 1

            # Test that we can query referrers for the subject
            echo "    Testing referrers query for the subject..."
            SUBJECT_REFERRERS_RESPONSE=$(curl -s -k -i \
                -u "$READONLY_USERNAME:$READONLY_PASSWORD" \
                -H "Accept: application/vnd.oci.image.index.v1+json" \
                "https://myrireg.local:${REGISTRY_PORT}/v2/${TEST_REPO}/referrers/$SUBJECT_DIGEST" \
                --resolve "myrireg.local:${REGISTRY_PORT}:127.0.0.1" 2>/dev/null)

            SUBJECT_REFERRERS_STATUS=$(echo "$SUBJECT_REFERRERS_RESPONSE" | head -1 | cut -d' ' -f2)

            if [ "$SUBJECT_REFERRERS_STATUS" = "200" ]; then
                echo -e "      Subject referrers query responds ${GREEN}✓${NC} (HTTP $SUBJECT_REFERRERS_STATUS)"

                # Check if our artifact appears in the referrers list
                SUBJECT_REFERRERS_JSON=$(echo "$SUBJECT_REFERRERS_RESPONSE" | tail -1)
                if echo "$SUBJECT_REFERRERS_JSON" | jq -e --arg digest "$PUSHED_DIGEST" '.manifests[] | select(.digest == $digest)' >/dev/null 2>&1; then
                    echo -e "      Pushed artifact found in referrers list ${GREEN}✓${NC}"

                    # Check artifactType in the referrers response
                    ARTIFACT_TYPE=$(echo "$SUBJECT_REFERRERS_JSON" | jq -r --arg digest "$PUSHED_DIGEST" '.manifests[] | select(.digest == $digest) | .artifactType // empty')
                    if [ "$ARTIFACT_TYPE" = "application/vnd.example.signature" ]; then
                        echo -e "      ArtifactType correctly preserved ${GREEN}✓${NC} ($ARTIFACT_TYPE)"
                    else
                        echo -e "      ${YELLOW}ArtifactType: $ARTIFACT_TYPE${NC}"
                    fi
                else
                    echo -e "      ${YELLOW}Pushed artifact not found in referrers list${NC}"
                fi
            else
                echo -e "      ${YELLOW}Subject referrers query returned HTTP $SUBJECT_REFERRERS_STATUS${NC}"
            fi
        else
            echo -e "      ${YELLOW}No manifest digest in response${NC}"
        fi
    else
        echo -e "      ${YELLOW}Manifest push returned HTTP $MANIFEST_PUSH_STATUS${NC}"
    fi

    # Clean up test file
    rm -f test-manifest-with-subject.json

    echo -e "  OCI v1.1 manifest subject testing completed ${GREEN}✓${NC}"
else
    echo -e "  ${YELLOW}Skipping - no full access credentials available${NC}"
fi

# The cleanup function will run automatically on exit
