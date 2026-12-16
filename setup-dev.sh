#!/bin/bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 Authors of Myriplane


# Display trace of commands executed
set -x

# Function to load versions from external-versions.env
load_versions() {
    local versions_file="${REPO_DIR}/external-versions.env"
    if [ ! -f "${versions_file}" ]; then
        echo "❌ external-versions.env not found at ${versions_file}"
        echo "Please create this file with the following format:"
        echo "GO_VERSION=1.21.0"
        echo "PROTOC_VERSION=31.0"
        echo "MKCERT_VERSION=v1.4.4"
        echo "PROTOC_GEN_GO_VERSION=v1.36.6"
        echo "PROTOC_GEN_GO_GRPC_VERSION=v1.5.1"
        echo "PROTOC_GEN_GRPC_GATEWAY_VERSION=v2.24.0"
        echo "PROTOC_GEN_OPENAPIV2_VERSION=v2.24.0"
        echo "PROTOC_GEN_GOTAG_VERSION=v1.0.2"
        echo "GOLANGCI_LINT_VERSION=v1.61.0"
        exit 1
    fi

    # Source the versions file
    source "${versions_file}"

    # Validate required versions are set
    if [ -z "${GO_VERSION}" ] || [ -z "${PROTOC_VERSION}" ] || [ -z "${MKCERT_VERSION}" ] ||
       [ -z "${PROTOC_GEN_GO_VERSION}" ] || [ -z "${PROTOC_GEN_GO_GRPC_VERSION}" ] ||
       [ -z "${PROTOC_GEN_GRPC_GATEWAY_VERSION}" ] || [ -z "${PROTOC_GEN_OPENAPIV2_VERSION}" ] ||
       [ -z "${PROTOC_GEN_GOTAG_VERSION}" ] || [ -z "${GOLANGCI_LINT_VERSION}" ]; then
        echo "❌ Missing required versions in external-versions.env"
        echo "Please ensure GO_VERSION, PROTOC_VERSION, MKCERT_VERSION, PROTOC_GEN_GO_VERSION, PROTOC_GEN_GO_GRPC_VERSION, PROTOC_GEN_GRPC_GATEWAY_VERSION, PROTOC_GEN_OPENAPIV2_VERSION, PROTOC_GEN_GOTAG_VERSION, and GOLANGCI_LINT_VERSION are set"
        exit 1
    fi
}

# Function to check if a version is already downloaded
check_version_downloaded() {
    local component="$1"
    local version="$2"
    local file_pattern="$3"

    # Check in .external directory
    if [ -d "${EXTERNAL_DIR}/${component}" ]; then
        if ls "${EXTERNAL_DIR}/${component}/${file_pattern}" 1> /dev/null 2>&1; then
            echo "✅ ${component} version ${version} already downloaded"
            return 0
        fi
    fi

    return 1
}

# Function to download and store a file
download_and_store() {
    local component="$1"
    local version="$2"
    local url="$3"
    local filename="$4"

    # Create component directory if it doesn't exist
    mkdir -p "${EXTERNAL_DIR}/${component}"

    # Download the file
    echo "📥 Downloading ${component} version ${version}..."
    curl -L -o "${EXTERNAL_DIR}/${component}/${filename}" "${url}"

    if [ $? -ne 0 ]; then
        echo "❌ Failed to download ${component} version ${version}"
        return 1
    fi

    echo "✅ Downloaded ${component} version ${version} to ${EXTERNAL_DIR}/${component}/${filename}"
    return 0
}

# Function to temporarily disable error checking for a command
run_with_error_handling() {
    # Save current error options
    local PREV_OPTS=$(set +o)

    # Disable exit on error for this command
    set +e

    # Run the command
    "$@"
    local EXIT_CODE=$?

    # Restore previous options
    eval "$PREV_OPTS"

    # Return with the original exit code but don't cause script to exit
    return $EXIT_CODE
}

# Parse command-line arguments
INSTALL_MKCERT=false
INSTALL_DOCKER=false
INSTALL_ALL=false
INSTALL_CORE=true
CLEAN_BIN=false

# Display help message
show_help() {
    echo "Usage: $0 [OPTIONS]"
    echo "Options:"
    echo "  --help                 Display this help message"
    echo "  --all                  Install everything including Docker and mkcert"
    echo "  --docker               Install Docker"
    echo "  --mkcert               Install mkcert and generate certificates"
    echo "  --cleanbin             Remove previously built/installed items in .bin or GOBIN"
    echo "  --only <component>     Only install specific component(s)"
    echo "                         Valid components: go, protoc, protoc-gen-go, docker,"
    echo "                         mkcert, cluster-api-provider-nested, protoc-gen-openapi-v3,"
    echo "                         golangci-lint, env-script"
    echo ""
    echo "Examples:"
    echo "  $0                     Install core components only (default)"
    echo "  $0 --all               Install everything including Docker and mkcert"
    echo "  $0 --docker --mkcert   Install core components plus Docker and mkcert"
    echo "  $0 --only go protoc    Only install Go and Protoc"
    echo "  $0 --cleanbin          Clean .bin and GOBIN directories"
}

# Parse arguments
COMPONENTS_TO_INSTALL=()

while [[ $# -gt 0 ]]; do
    case "$1" in
        --help)
            show_help
            exit 0
            ;;
        --all)
            INSTALL_ALL=true
            INSTALL_DOCKER=true
            INSTALL_MKCERT=true
            shift
            ;;
        --docker)
            INSTALL_DOCKER=true
            shift
            ;;
        --mkcert)
            INSTALL_MKCERT=true
            shift
            ;;
        --cleanbin)
            CLEAN_BIN=true
            shift
            ;;
        --only)
            INSTALL_CORE=false
            INSTALL_ALL=false
            shift
            while [[ $# -gt 0 && ! "$1" =~ ^-- ]]; do
                COMPONENTS_TO_INSTALL+=("$1")
                shift
            done
            ;;
        *)
            echo "Unknown option: $1"
            show_help
            exit 1
            ;;
    esac
done

# Helper function to check if a component should be installed
should_install_component() {
    local component="$1"

    if [[ "$INSTALL_ALL" == "true" ]]; then
        return 0  # true, install everything
    fi

    # Core components are installed by default unless --only is specified
    if [[ "$INSTALL_CORE" == "true" ]]; then
        if [[ "$component" == "go" || "$component" == "protoc" ||
              "$component" == "protoc-gen-go" || "$component" == "dependencies" ||
              "$component" == "cluster-api-provider-nested" ||
              "$component" == "protoc-gen-openapi-v3" || "$component" == "golangci-lint" ||
              "$component" == "env-script" ]]; then
            return 0  # true, it's a core component
        fi
    fi

    # Docker and mkcert need explicit flags
    if [[ "$component" == "docker" && "$INSTALL_DOCKER" == "true" ]]; then
        return 0  # true, docker flag was set
    fi

    if [[ "$component" == "mkcert" && "$INSTALL_MKCERT" == "true" ]]; then
        return 0  # true, mkcert flag was set
    fi

    # Check specific components in --only list
    for c in "${COMPONENTS_TO_INSTALL[@]}"; do
        if [[ "$c" == "$component" ]]; then
            return 0  # true, component found in list
        fi
    done

    return 1  # false, component not in list
}

# Function to clean .bin and GOBIN directories
clean_bin_directories() {
    echo "🧹 Cleaning .bin and GOBIN directories..."

    # Clean .bin directory
    if [ -d "${BIN_DIR}" ]; then
        echo "📁 Removing contents of ${BIN_DIR}..."
        rm -rf "${BIN_DIR:?}"/*
        echo "✅ Cleaned ${BIN_DIR}"
    else
        echo "ℹ️ ${BIN_DIR} does not exist, nothing to clean"
    fi

    # Clean GOBIN directory if it exists and is different from .bin
    if [ -n "${GOBIN}" ] && [ "${GOBIN}" != "${BIN_DIR}" ] && [ -d "${GOBIN}" ]; then
        echo "📁 Removing contents of ${GOBIN}..."
        rm -rf "${GOBIN:?}"/*
        echo "✅ Cleaned ${GOBIN}"
    elif [ -z "${GOBIN}" ]; then
        # If GOBIN is not set, check the default location
        DEFAULT_GOBIN="${HOME}/go/bin"
        if [ -d "${DEFAULT_GOBIN}" ]; then
            echo "📁 Removing contents of default GOBIN ${DEFAULT_GOBIN}..."
            rm -rf "${DEFAULT_GOBIN:?}"/*
            echo "✅ Cleaned ${DEFAULT_GOBIN}"
        fi
    fi

    echo "✅ Bin directory cleanup complete"
}

# Architecture and OS detection
ARCH=$(uname -m)
OS=$(uname -s | tr '[:upper:]' '[:lower:]')

# Convert architecture to canonical form
case "${ARCH}" in
    x86_64|amd64)
        ARCH="amd64"
        ;;
    aarch64|arm64)
        ARCH="arm64"
        ;;
    armv7l)
        ARCH="armv7"
        ;;
    *)
        echo "⚠️ Unsupported architecture: ${ARCH}"
        echo "This script might not work correctly"
        ;;
esac

# Convert OS to canonical form
case "${OS}" in
    linux)
        OS="linux"
        ;;
    darwin)
        OS="darwin"
        ;;
    *)
        echo "⚠️ Unsupported OS: ${OS}"
        echo "This script might not work correctly"
        ;;
esac

echo "📊 Detected OS: ${OS}, Architecture: ${ARCH}"

# Variable definitions - these can be overridden by setting them before running this script
REPO_DIR=${REPO_DIR:-"$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"}
BIN_DIR=${BIN_DIR:-"${REPO_DIR}/.bin"}
EXTERNAL_DIR=${EXTERNAL_DIR:-"${REPO_DIR}/.external"}
PROTOC_VERSION=${PROTOC_VERSION:-"31.0"}
PROTOC_ZIP=${PROTOC_ZIP:-"protoc-${PROTOC_VERSION}-${OS}-${ARCH}.zip"}
PROTOC_URL=${PROTOC_URL:-"https://github.com/protocolbuffers/protobuf/releases/download/v${PROTOC_VERSION}/${PROTOC_ZIP}"}

# Load versions at the start of the script
load_versions

# Create our local bin directory if it doesn't exist
mkdir -p "${BIN_DIR}"
mkdir -p "${EXTERNAL_DIR}"

# Install dependencies based on OS
install_dependencies() {
    # Check what dependencies need to be installed
    DEPS_TO_INSTALL=""

    # Check for unzip
    if ! command -v unzip &> /dev/null; then
        echo "ℹ️ unzip not found, will install"
        DEPS_TO_INSTALL="${DEPS_TO_INSTALL} unzip"
    else
        echo "✅ unzip already installed"
    fi

    # Check for make
    if ! command -v make &> /dev/null; then
        echo "ℹ️ make not found, will install"
        DEPS_TO_INSTALL="${DEPS_TO_INSTALL} make"
    else
        echo "✅ make already installed"
    fi

    # If no dependencies needed, return early
    if [ -z "$DEPS_TO_INSTALL" ]; then
        echo "✅ All required dependencies are already installed"
        return 0
    fi

    # Install any missing dependencies
    case "${OS}" in
        linux)
            if command -v apt-get &> /dev/null; then
                echo "📦 Installing dependencies via apt: ${DEPS_TO_INSTALL}"

                # Make apt update less interactive and handle repository errors
                echo "🔄 Updating apt repository information..."
                run_with_error_handling sudo apt-get update -y --allow-releaseinfo-change
                if [ $? -ne 0 ]; then
                    echo "⚠️ APT update encountered errors, but continuing with installation..."
                fi

                # Try to install dependencies
                echo "📦 Installing dependencies: ${DEPS_TO_INSTALL}"
                run_with_error_handling sudo apt-get install -y ${DEPS_TO_INSTALL}
                if [ $? -ne 0 ]; then
                    echo "⚠️ Failed to install some dependencies through apt."
                    echo "Please install the following packages manually: ${DEPS_TO_INSTALL}"
                    echo "Continuing with the rest of the setup..."
                fi
            elif command -v dnf &> /dev/null; then
                echo "📦 Installing dependencies via dnf: ${DEPS_TO_INSTALL}"
                run_with_error_handling sudo dnf install -y ${DEPS_TO_INSTALL}
                if [ $? -ne 0 ]; then
                    echo "⚠️ Failed to install some dependencies through dnf."
                    echo "Please install the following packages manually: ${DEPS_TO_INSTALL}"
                fi
            elif command -v yum &> /dev/null; then
                echo "📦 Installing dependencies via yum: ${DEPS_TO_INSTALL}"
                run_with_error_handling sudo yum install -y ${DEPS_TO_INSTALL}
                if [ $? -ne 0 ]; then
                    echo "⚠️ Failed to install some dependencies through yum."
                    echo "Please install the following packages manually: ${DEPS_TO_INSTALL}"
                fi
            else
                echo "⚠️ Unsupported Linux distribution. Please install missing dependencies manually: ${DEPS_TO_INSTALL}"
            fi
            ;;
        darwin)
            if command -v brew &> /dev/null; then
                echo "📦 Installing dependencies via brew: ${DEPS_TO_INSTALL}"
                run_with_error_handling brew install ${DEPS_TO_INSTALL}
                if [ $? -ne 0 ]; then
                    echo "⚠️ Failed to install some dependencies through brew."
                    echo "Please install the following packages manually: ${DEPS_TO_INSTALL}"
                fi
            else
                echo "⚠️ Homebrew not found. Please install missing dependencies manually: ${DEPS_TO_INSTALL}"
            fi
            ;;
        *)
            echo "⚠️ Unsupported OS for automatic dependency installation."
            echo "Please ensure you have these dependencies installed: unzip, make"
            ;;
    esac

    # Ensure we return success no matter what
    return 0
}

install_go() {
    # Check if Go is already installed in our local directory
    if [ -d "${BIN_DIR}/go" ]; then
        echo "✅ Go is already installed locally"
        ${BIN_DIR}/go/bin/go version
        return
    fi

    # Use version from external-versions.env
    GO_VERSION="${GO_VERSION}"
    GO_TARBALL="go${GO_VERSION}.${OS}-${ARCH}.tar.gz"
    GO_URL="https://go.dev/dl/${GO_TARBALL}"

    # Check if version is already downloaded
    if check_version_downloaded "go" "${GO_VERSION}" "${GO_TARBALL}"; then
        GO_TARBALL="${EXTERNAL_DIR}/go/${GO_TARBALL}"
    else
        # Download and store the file
        if ! download_and_store "go" "${GO_VERSION}" "${GO_URL}" "${GO_TARBALL}"; then
            echo "❌ Failed to download Go ${GO_VERSION}"
            return 1
        fi
        GO_TARBALL="${EXTERNAL_DIR}/go/${GO_TARBALL}"
    fi

    echo "🧹 Removing any previous local Go installation..."
    rm -rf "${BIN_DIR}/go"

    echo "📂 Extracting Go to local directory..."
    tar -C "${BIN_DIR}" -xzf "${GO_TARBALL}"

    echo "🚀 Verifying Go installation..."
    ${BIN_DIR}/go/bin/go version
}

install_protoc() {
    # Check if protoc is already installed locally
    if [ -f "${BIN_DIR}/protoc" ]; then
        echo "✅ protoc is already installed locally"
        ${BIN_DIR}/protoc --version
        return
    fi

    # Use version from external-versions.env
    PROTOC_VERSION="${PROTOC_VERSION}"

    # Handle different OS/arch combinations for protoc
    if [ "${OS}" = "darwin" ]; then
        if [ "${ARCH}" = "arm64" ]; then
            PROTOC_ZIP="protoc-${PROTOC_VERSION}-osx-universal_binary.zip"
        else
            PROTOC_ZIP="protoc-${PROTOC_VERSION}-osx-universal_binary.zip"
        fi
    else
        if [ "${ARCH}" = "amd64" ]; then
            PROTOC_ZIP="protoc-${PROTOC_VERSION}-linux-x86_64.zip"
        elif [ "${ARCH}" = "arm64" ]; then
            PROTOC_ZIP="protoc-${PROTOC_VERSION}-linux-aarch_64.zip"
        fi
    fi

    PROTOC_URL="https://github.com/protocolbuffers/protobuf/releases/download/v${PROTOC_VERSION}/${PROTOC_ZIP}"

    # Check if version is already downloaded
    if check_version_downloaded "protoc" "${PROTOC_VERSION}" "${PROTOC_ZIP}"; then
        PROTOC_ZIP="${EXTERNAL_DIR}/protoc/${PROTOC_ZIP}"
    else
        # Download and store the file
        if ! download_and_store "protoc" "${PROTOC_VERSION}" "${PROTOC_URL}" "${PROTOC_ZIP}"; then
            echo "❌ Failed to download protoc ${PROTOC_VERSION}"
            return 1
        fi
        PROTOC_ZIP="${EXTERNAL_DIR}/protoc/${PROTOC_ZIP}"
    fi

    echo "📂 Installing protoc locally..."
    unzip -o "${PROTOC_ZIP}" -d "${BIN_DIR}/protoc_temp"
    if [ $? -ne 0 ]; then
        echo "❌ Failed to unzip protoc archive"
        return 1
    fi

    mv "${BIN_DIR}/protoc_temp/bin/protoc" "${BIN_DIR}/"
    mkdir -p "${BIN_DIR}/include"
    cp -R "${BIN_DIR}/protoc_temp/include/"* "${BIN_DIR}/include/"
    rm -rf "${BIN_DIR}/protoc_temp"
    chmod +x "${BIN_DIR}/protoc"

    echo "🚀 Verifying protoc installation..."
    ${BIN_DIR}/protoc --version
}

install_protoc_gen_go() {
    # Check if protoc-gen-go tools are already installed locally
    if [ -f "${BIN_DIR}/protoc-gen-go" ] && \
       [ -f "${BIN_DIR}/protoc-gen-go-grpc" ] && \
       [ -f "${BIN_DIR}/protoc-gen-grpc-gateway" ] && \
       [ -f "${BIN_DIR}/protoc-gen-openapiv2" ] && \
       [ -f "${BIN_DIR}/protoc-gen-gotag" ]; then
        echo "✅ protoc-gen-go tools are already installed locally"
        return
    fi

    # Ensure Go is installed before proceeding
    if [ ! -f "${BIN_DIR}/go/bin/go" ]; then
        echo "❌ Go is not installed. Please install Go first."
        return 1
    fi

    echo "📦 Installing protoc-gen-go tools locally with locked versions..."

    # CRITICAL: Reset GOOS/GOARCH in Go's config to match host platform
    # The Makefile's cross-compilation targets use 'go env -w' which persists these values.
    # If they're set to a cross-compilation target, Go will refuse to install when GOBIN is set.
    # Get the actual host platform from Go itself
    HOST_GOOS=$(${BIN_DIR}/go/bin/go env GOHOSTOS)
    HOST_GOARCH=$(${BIN_DIR}/go/bin/go env GOHOSTARCH)
    
    # Reset Go's config to use host platform (this overrides any previous 'go env -w' settings)
    ${BIN_DIR}/go/bin/go env -w GOOS="${HOST_GOOS}"
    ${BIN_DIR}/go/bin/go env -w GOARCH="${HOST_GOARCH}"
    
    echo "🔧 Reset Go config: GOOS=${HOST_GOOS} GOARCH=${HOST_GOARCH} (host platform)"

    # Set GOROOT so the local Go binary uses its own toolchain (not the system's)
    # Without this, a system Go at a different version causes:
    #   compile: version "goX.Y.Z" does not match go tool version "goA.B.C"
    export GOROOT="${BIN_DIR}/go"

    # Set GOBIN to install binaries to our local .bin directory
    export GOBIN="${BIN_DIR}"
    
    # Use versions from external-versions.env
    echo "Installing protoc-gen-go ${PROTOC_GEN_GO_VERSION}..."
    ${BIN_DIR}/go/bin/go install google.golang.org/protobuf/cmd/protoc-gen-go@${PROTOC_GEN_GO_VERSION}

    echo "Installing protoc-gen-go-grpc ${PROTOC_GEN_GO_GRPC_VERSION}..."
    ${BIN_DIR}/go/bin/go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@${PROTOC_GEN_GO_GRPC_VERSION}

    echo "Installing protoc-gen-grpc-gateway ${PROTOC_GEN_GRPC_GATEWAY_VERSION}..."
    ${BIN_DIR}/go/bin/go install github.com/grpc-ecosystem/grpc-gateway/v2/protoc-gen-grpc-gateway@${PROTOC_GEN_GRPC_GATEWAY_VERSION}

    echo "Installing protoc-gen-openapiv2 ${PROTOC_GEN_OPENAPIV2_VERSION}..."
    ${BIN_DIR}/go/bin/go install github.com/grpc-ecosystem/grpc-gateway/v2/protoc-gen-openapiv2@${PROTOC_GEN_OPENAPIV2_VERSION}

    echo "Installing protoc-gen-gotag ${PROTOC_GEN_GOTAG_VERSION}..."
    ${BIN_DIR}/go/bin/go install github.com/srikrsna/protoc-gen-gotag@${PROTOC_GEN_GOTAG_VERSION}

    # Unset GOBIN to avoid affecting other operations
    unset GOBIN
    unset GOROOT

    echo "🚀 Verifying protoc-gen-go tools installation..."
    ls -la "${BIN_DIR}/protoc-gen-"*
}

install_docker() {
    # Check if Docker is already installed
    if command -v docker >/dev/null 2>&1 && command -v docker compose >/dev/null 2>&1; then
        echo "✅ Docker and Docker Compose are already installed"
        docker --version
        docker compose version
        return 0
    fi
    echo "⚠️ Docker requires system-wide installation for proper functionality"
    echo "📦 Installing Docker for ${OS}..."

    case "${OS}" in
        linux)
            # Remove any old versions
            run_with_error_handling sudo apt-get remove -y docker docker-engine docker.io containerd runc || true

            # Install prerequisites
            run_with_error_handling sudo apt-get update
            run_with_error_handling sudo apt-get install -y \
                ca-certificates \
                curl \
                gnupg \
                lsb-release

            if [ $? -ne 0 ]; then
                echo "⚠️ Failed to install Docker prerequisites. Please install Docker manually."
                return 0
            fi

            # Add Docker's official GPG key
            run_with_error_handling sudo mkdir -p /etc/apt/keyrings
            run_with_error_handling curl -fsSL https://download.docker.com/linux/ubuntu/gpg | sudo gpg --dearmor -o /etc/apt/keyrings/docker.gpg

            # Set up Docker repository
            run_with_error_handling echo \
                "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.gpg] https://download.docker.com/linux/ubuntu \
                $(lsb_release -cs) stable" | sudo tee /etc/apt/sources.list.d/docker.list > /dev/null

            # Install Docker Engine
            run_with_error_handling sudo apt-get update

            if [ $? -ne 0 ]; then
                echo "⚠️ Failed to update apt after adding Docker repository. Please install Docker manually."
                return 0
            fi

            run_with_error_handling sudo apt-get install -y docker-ce docker-ce-cli containerd.io docker-compose-plugin

            if [ $? -ne 0 ]; then
                echo "⚠️ Failed to install Docker packages. Please install Docker manually."
                return 0
            fi

            # Add current user to docker group
            run_with_error_handling sudo usermod -aG docker $USER

            # Start and enable Docker service
            run_with_error_handling sudo systemctl start docker
            run_with_error_handling sudo systemctl enable docker
            ;;
        darwin)
            echo "ℹ️ For macOS, please install Docker Desktop manually from https://www.docker.com/products/docker-desktop/"
            echo "ℹ️ Alternatively, you can use Homebrew: brew install --cask docker"
            return 0
            ;;
        *)
            echo "⚠️ Unsupported OS for Docker installation: ${OS}"
            echo "Please install Docker manually according to your OS instructions"
            return 0
            ;;
    esac

    echo "🚀 Verifying Docker installation..."
    run_with_error_handling docker --version
    run_with_error_handling docker compose version

    echo "✅ Docker and Docker Compose installed successfully!"
    if [ "${OS}" = "linux" ]; then
        echo "🔄 Please log out and back in for group changes to take effect"
    fi

    return 0
}

install_mkcert_and_generate_certs() {
    echo "📦 Installing mkcert locally..."

    # Check if mkcert is already installed locally
    if [ -f "${BIN_DIR}/mkcert" ]; then
        echo "✅ mkcert is already installed locally"
        ${BIN_DIR}/mkcert -version
    else
        # Use version from external-versions.env
        MKCERT_VERSION="${MKCERT_VERSION}"

        # Install mkcert dependencies based on OS
        case "${OS}" in
            linux)
                run_with_error_handling sudo apt-get update
                run_with_error_handling sudo apt-get install -y libnss3-tools
                if [ $? -ne 0 ]; then
                    echo "⚠️ Failed to install mkcert dependencies. Some certificates may not work properly."
                fi
                ;;
            darwin)
                echo "ℹ️ No additional dependencies needed for mkcert on macOS"
                ;;
            *)
                echo "⚠️ Unsupported OS for mkcert installation: ${OS}"
                echo "Please install mkcert dependencies manually according to your OS instructions"
                ;;
        esac

        # Download and install mkcert with correct OS/arch
        echo "📥 Downloading mkcert for ${OS}-${ARCH}..."
        MKCERT_URL="https://dl.filippo.io/mkcert/${MKCERT_VERSION}?for=${OS}/${ARCH}"
        MKCERT_FILENAME="mkcert-${MKCERT_VERSION}-${OS}-${ARCH}"

        # Check if version is already downloaded
        if check_version_downloaded "mkcert" "${MKCERT_VERSION}" "${MKCERT_FILENAME}"; then
            MKCERT_FILE="${EXTERNAL_DIR}/mkcert/${MKCERT_FILENAME}"
        else
            # Download and store the file
            if ! download_and_store "mkcert" "${MKCERT_VERSION}" "${MKCERT_URL}" "${MKCERT_FILENAME}"; then
                echo "❌ Failed to download mkcert ${MKCERT_VERSION}"
                return 1
            fi
            MKCERT_FILE="${EXTERNAL_DIR}/mkcert/${MKCERT_FILENAME}"
        fi

        run_with_error_handling chmod +x "${MKCERT_FILE}"
        run_with_error_handling cp "${MKCERT_FILE}" "${BIN_DIR}/mkcert"
        if [ $? -ne 0 ]; then
            echo "❌ Failed to install mkcert. Please install manually."
            return 0
        fi
    fi

    # Install the local CA
    echo "🔐 Installing local CA..."
    run_with_error_handling ${BIN_DIR}/mkcert -install
    if [ $? -ne 0 ]; then
        echo "⚠️ Failed to install local CA. Certificates may not be trusted by your system."
    fi

    # Generate certificates for myriplane
    echo "📜 Generating certificates for myriplane..."
    run_with_error_handling cd "${REPO_DIR}"
    run_with_error_handling ${BIN_DIR}/mkcert loginmyriplane loginmyriplane.local loginmyriplane6 loginmyriplane6.local myrireg myrireg.local
    if [ $? -ne 0 ]; then
        echo "❌ Failed to generate certificates."
        return 0
    fi

    # Move generated certs to repo-local etc directory
    DEST_ETC_DIR="${REPO_DIR}/myri-dev-etc"
    mkdir -p "${DEST_ETC_DIR}"
    if ls "${REPO_DIR}"/loginmyriplane*.pem >/dev/null 2>&1; then
        run_with_error_handling mv -f "${REPO_DIR}"/loginmyriplane*.pem "${DEST_ETC_DIR}/"
    fi

    echo "✅ mkcert installed and certificates generated"
    echo "🔑 Certificate files moved to: ${DEST_ETC_DIR}"
    echo "🔑 Certificate files created:"
    echo "   - loginmyriplane+5.pem"
    echo "   - loginmyriplane+5-key.pem"

    # Add hosts entries based on OS
    echo "📝 Adding entries to hosts file..."
    case "${OS}" in
        linux)
            run_with_error_handling sudo grep -q "loginmyriplane" /etc/hosts
            if [ $? -ne 0 ]; then
                run_with_error_handling echo "127.0.0.1 myrireg myrireg.local loginmyriplane loginmyriplane.local dex" | sudo tee -a /etc/hosts
            fi
            run_with_error_handling sudo grep -q "loginmyriplane6" /etc/hosts
            if [ $? -ne 0 ]; then
                run_with_error_handling echo "::1 myrireg6 myrireg6.local loginmyriplane6 loginmyriplane6.local" | sudo tee -a /etc/hosts
            fi
            run_with_error_handling sudo grep -q "etcd0" /etc/hosts
            if [ $? -ne 0 ]; then
                run_with_error_handling echo "127.0.0.1 etcd0" | sudo tee -a /etc/hosts
            fi
            run_with_error_handling sudo grep -q "etcd0v6" /etc/hosts
            if [ $? -ne 0 ]; then
                run_with_error_handling echo "::1 etcd0v6" | sudo tee -a /etc/hosts
            fi
            ;;
        darwin)
            run_with_error_handling sudo grep -q "loginmyriplane" /etc/hosts
            if [ $? -ne 0 ]; then
                run_with_error_handling echo "127.0.0.1 myrireg.local myrireg loginmyriplane loginmyriplane.local dex" | sudo tee -a /etc/hosts
            fi
            run_with_error_handling sudo grep -q "loginmyriplane6" /etc/hosts
            if [ $? -ne 0 ]; then
                run_with_error_handling echo "::1 myrireg6 myrireg6.local loginmyriplane6 loginmyriplane6.local" | sudo tee -a /etc/hosts
            fi
            run_with_error_handling sudo grep -q "etcd0" /etc/hosts
            if [ $? -ne 0 ]; then
                run_with_error_handling echo "127.0.0.1 etcd0" | sudo tee -a /etc/hosts
            fi
            run_with_error_handling sudo grep -q "etcd0v6" /etc/hosts
            if [ $? -ne 0 ]; then
                run_with_error_handling echo "::1 etcd0v6" | sudo tee -a /etc/hosts
            fi
            ;;
        *)
            echo "⚠️ Please manually add the following to your hosts file:"
            echo "127.0.0.1 myrireg myrireg.local loginmyriplane loginmyriplane.local dex"
            echo "127.0.0.1 etcd0"
            ;;
    esac

    return 0
}

install_cluster_api_provider_nested() {
    echo "📦 Installing cluster-api-provider-nested..."

    # Use external dependencies directory defined at the top of the script
    cd "${EXTERNAL_DIR}"

    # Configuration: Set your custom branch name here
    # You can also set this via environment variable: CLUSTER_API_PROVIDER_NESTED_BRANCH
    CLUSTER_API_BRANCH="${CLUSTER_API_PROVIDER_NESTED_BRANCH:-k8-version-upgrade}"
    CLUSTER_API_REPO="${CLUSTER_API_PROVIDER_NESTED_REPO:-myriplane/cluster-api-provider-nested}"

    # Check if directory already exists
    if [ -d "cluster-api-provider-nested" ]; then
        echo "📂 cluster-api-provider-nested directory already exists"
        cd cluster-api-provider-nested
        git fetch
        git checkout "${CLUSTER_API_BRANCH}"
        git pull
        cd "${REPO_DIR}"
        return
    fi

    # Clone the repo
    # git clone git@github.com:myriplane/cluster-api-provider-nested.git
    git clone https://x-access-token:${GIT_TOKEN}@github.com/${CLUSTER_API_REPO}.git
    # Change into directory and switch branch
    cd cluster-api-provider-nested
    git checkout "${CLUSTER_API_BRANCH}"
    cd "${REPO_DIR}"

    echo "✅ cluster-api-provider-nested installed successfully (branch: ${CLUSTER_API_BRANCH})"
}

install_protoc_gen_openapi_v3() {
    echo "📦 Installing protoc-gen-openapi-v3..."

    # Check if already installed
    if [ -f "${BIN_DIR}/protoc-gen-openapi-v3" ]; then
        echo "✅ protoc-gen-openapi-v3 is already installed locally"
        return
    fi

    # Ensure Go is installed before proceeding
    if [ ! -f "${BIN_DIR}/go/bin/go" ]; then
        echo "❌ Go is not installed. Please install Go first."
        return 1
    fi

    # Use external dependencies directory defined at the top of the script
    cd "${EXTERNAL_DIR}"

    # Check if directory already exists
    if [ -d "protoc-gen-openapi-v3" ]; then
        echo "📂 protoc-gen-openapi-v3 directory already exists"
        cd protoc-gen-openapi-v3
        # Fix Git ownership issue in CI environments (Git 2.35.2+ security feature)
        git config --global --add safe.directory "${EXTERNAL_DIR}/protoc-gen-openapi-v3" 2>/dev/null || true
        git fetch || true
        git checkout main || true
        git pull || true
    else
        # Clone the repo
        # git clone git@github.com:myriplane/protoc-gen-openapi-v3.git
        git clone https://x-access-token:${GIT_TOKEN}@github.com/myriplane/protoc-gen-openapi-v3.git
        cd protoc-gen-openapi-v3
        # Fix Git ownership issue in CI environments
        git config --global --add safe.directory "${EXTERNAL_DIR}/protoc-gen-openapi-v3" 2>/dev/null || true
        git checkout main
    fi

    # Build and install locally
    # Use -buildvcs=false to avoid VCS status errors in CI environments
    echo "🔨 Building protoc-gen-openapi-v3..."
    if ! ${BIN_DIR}/go/bin/go build -buildvcs=false -o "${BIN_DIR}/protoc-gen-openapi-v3"; then
        echo "❌ Failed to build protoc-gen-openapi-v3"
        cd "${REPO_DIR}"
        return 1
    fi

    # Make the binary executable
    chmod +x "${BIN_DIR}/protoc-gen-openapi-v3"

    cd "${REPO_DIR}"

    echo "✅ protoc-gen-openapi-v3 installed successfully"
    echo "Binary location: ${BIN_DIR}/protoc-gen-openapi-v3"
}

install_golangci_lint() {
    # Check if golangci-lint is already installed locally
    if [ -f "${BIN_DIR}/golangci-lint" ]; then
        echo "✅ golangci-lint is already installed locally"
        ${BIN_DIR}/golangci-lint version
        return
    fi

    # Use version from external-versions.env
    GOLANGCI_LINT_VERSION="${GOLANGCI_LINT_VERSION}"
    GOLANGCI_LINT_TARBALL="golangci-lint-${GOLANGCI_LINT_VERSION#v}-${OS}-${ARCH}.tar.gz"
    GOLANGCI_LINT_URL="https://github.com/golangci/golangci-lint/releases/download/${GOLANGCI_LINT_VERSION}/${GOLANGCI_LINT_TARBALL}"

    # Check if version is already downloaded
    if check_version_downloaded "golangci-lint" "${GOLANGCI_LINT_VERSION}" "${GOLANGCI_LINT_TARBALL}"; then
        GOLANGCI_LINT_TARBALL="${EXTERNAL_DIR}/golangci-lint/${GOLANGCI_LINT_TARBALL}"
    else
        # Download and store the file
        if ! download_and_store "golangci-lint" "${GOLANGCI_LINT_VERSION}" "${GOLANGCI_LINT_URL}" "${GOLANGCI_LINT_TARBALL}"; then
            echo "❌ Failed to download golangci-lint ${GOLANGCI_LINT_VERSION}"
            return 1
        fi
        GOLANGCI_LINT_TARBALL="${EXTERNAL_DIR}/golangci-lint/${GOLANGCI_LINT_TARBALL}"
    fi

    echo "📂 Extracting golangci-lint to local directory..."
    tar -C "${BIN_DIR}" -xzf "${GOLANGCI_LINT_TARBALL}" --strip-components=1 "golangci-lint-${GOLANGCI_LINT_VERSION#v}-${OS}-${ARCH}/golangci-lint"

    if [ $? -ne 0 ]; then
        echo "❌ Failed to extract golangci-lint"
        return 1
    fi

    chmod +x "${BIN_DIR}/golangci-lint"

    echo "🚀 Verifying golangci-lint installation..."
    ${BIN_DIR}/golangci-lint version
}

# Create environment setup script
create_env_script() {
    ENV_SCRIPT="${REPO_DIR}/env.sh"
    echo "📝 Creating environment script: ${ENV_SCRIPT}"

    cat > "${ENV_SCRIPT}" << EOL
#!/bin/bash

# This script sets up the environment for local development
# Source this file with: source env.sh

# Handle symbolic links properly by resolving the real path of this script
get_script_path() {
     # Support both Zsh and Bash for sourced scripts
    if [ -n "\$ZSH_VERSION" ]; then
        local SOURCE="\${(%):-%x}"
    else
    local SOURCE="\${BASH_SOURCE[0]}"
    fi

    # Resolve \$SOURCE until the file is no longer a symlink
    while [ -h "\$SOURCE" ]; do
        DIR="\$( cd -P "\$( dirname "\$SOURCE" )" && pwd )"
        SOURCE="\$(readlink "\$SOURCE")"
        # If \$SOURCE was a relative symlink, we need to resolve it relative to the path
        # where the symlink file was located
        [[ \$SOURCE != /* ]] && SOURCE="\$DIR/\$SOURCE"
    done

    DIR="\$( cd -P "\$( dirname "\$SOURCE" )" && pwd )"
    echo "\$DIR"
}

# Variable definitions - these can be overridden by setting them before sourcing this script
REPO_DIR=\${REPO_DIR:-"\$(get_script_path)"}
BIN_DIR=\${BIN_DIR:-"\${REPO_DIR}/.bin"}
# Force local Go version, overriding any global GOROOT
GOROOT="\${BIN_DIR}/go"

# Add local bin directory to path
export PATH="\${BIN_DIR}:\${GOROOT}/bin:\${PATH}"

# Set Go environment variables
export GOROOT="\${GOROOT}"
export PATH="\${GOROOT}/bin:\${PATH}"

# Disable cgo to force internal linking and avoid external gcc/ld issues
export CGO_ENABLED=0

echo "✅ Environment configured for local development"
echo "Local tools available in: \${BIN_DIR}"
EOL

    chmod +x "${ENV_SCRIPT}"
    echo "✅ Environment script created: ${ENV_SCRIPT}"
    echo "To activate the environment, run: source ${ENV_SCRIPT}"
}

# Run installation steps based on command-line arguments
if [[ "$INSTALL_MKCERT" == "true" && "$INSTALL_ALL" == "false" && "$INSTALL_CORE" == "false" && "${#COMPONENTS_TO_INSTALL[@]}" -eq 0 ]]; then
    # Only mkcert was specified, install it and exit
    echo "Installing mkcert and generating certificates only"
    install_mkcert_and_generate_certs
    exit 0
fi

# Handle --cleanbin option
if [[ "$CLEAN_BIN" == "true" ]]; then
    clean_bin_directories
    # If only cleaning was requested, exit here
    if [[ "$INSTALL_ALL" == "false" && "$INSTALL_CORE" == "false" && "${#COMPONENTS_TO_INSTALL[@]}" -eq 0 ]]; then
        echo "✅ Cleanup complete. No other installation requested."
        exit 0
    fi
fi

# For normal installation flow, install components based on flags
# IMPORTANT: Install Go first, before any Go-related tools
if [[ "$INSTALL_ALL" == "true" || "$INSTALL_CORE" == "true" || $(should_install_component "dependencies") -eq 0 ]]; then
    echo "Installing dependencies"
    install_dependencies
fi

if [[ "$INSTALL_ALL" == "true" || "$INSTALL_CORE" == "true" || $(should_install_component "go") -eq 0 ]]; then
    echo "Installing go"
    install_go
fi

if [[ "$INSTALL_ALL" == "true" || "$INSTALL_CORE" == "true" || $(should_install_component "protoc") -eq 0 ]]; then
    echo "Installing protoc"
    install_protoc
fi

# Install Go-related tools AFTER Go is installed
if [[ "$INSTALL_ALL" == "true" || "$INSTALL_CORE" == "true" || $(should_install_component "protoc-gen-go") -eq 0 ]]; then
    echo "Installing protoc-gen-go"
    install_protoc_gen_go
fi

if [[ "$INSTALL_ALL" == "true" || "$INSTALL_CORE" == "true" || $(should_install_component "protoc-gen-openapi-v3") -eq 0 ]]; then
    echo "Installing protoc-gen-openapi-v3"
    install_protoc_gen_openapi_v3
fi

# Non-Go related tools can be installed in any order
if [[ "$INSTALL_ALL" == "true" || "$INSTALL_DOCKER" == "true" || $(should_install_component "docker") -eq 0 ]]; then
    echo "Installing docker"
    install_docker
fi

if [[ "$INSTALL_ALL" == "true" || "$INSTALL_MKCERT" == "true" || $(should_install_component "mkcert") -eq 0 ]]; then
    echo "Installing mkcert"
    install_mkcert_and_generate_certs
fi

if [[ "$INSTALL_ALL" == "true" || "$INSTALL_CORE" == "true" || $(should_install_component "cluster-api-provider-nested") -eq 0 ]]; then
    echo "Installing cluster-api-provider-nested"
    install_cluster_api_provider_nested
fi

if [[ "$INSTALL_ALL" == "true" || "$INSTALL_CORE" == "true" || $(should_install_component "golangci-lint") -eq 0 ]]; then
    echo "Installing golangci-lint"
    install_golangci_lint
fi

if [[ "$INSTALL_ALL" == "true" || "$INSTALL_CORE" == "true" || $(should_install_component "env-script") -eq 0 ]]; then
    echo "Creating environment script"
    create_env_script
fi

echo "Dev environment setup complete."
echo "To activate the environment, run: source ${ENV_SCRIPT}"
