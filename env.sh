#!/bin/bash

# This script sets up the environment for local development
# Source this file with: source env.sh

# Handle symbolic links properly by resolving the real path of this script
get_script_path() {
     # Support both Zsh and Bash for sourced scripts
    if [ -n "$ZSH_VERSION" ]; then
        local SOURCE="${(%):-%x}"
    else
    local SOURCE="${BASH_SOURCE[0]}"
    fi

    # Resolve $SOURCE until the file is no longer a symlink
    while [ -h "$SOURCE" ]; do
        DIR="$( cd -P "$( dirname "$SOURCE" )" && pwd )"
        SOURCE="$(readlink "$SOURCE")"
        # If $SOURCE was a relative symlink, we need to resolve it relative to the path
        # where the symlink file was located
        [[ $SOURCE != /* ]] && SOURCE="$DIR/$SOURCE"
    done

    DIR="$( cd -P "$( dirname "$SOURCE" )" && pwd )"
    echo "$DIR"
}

# Variable definitions - these can be overridden by setting them before sourcing this script
REPO_DIR=${REPO_DIR:-"$(get_script_path)"}
BIN_DIR=${BIN_DIR:-"${REPO_DIR}/.bin"}
# Force local Go version, overriding any global GOROOT
GOROOT="${BIN_DIR}/go"

# Add local bin directory to path
export PATH="${BIN_DIR}:${GOROOT}/bin:${PATH}"

# Set Go environment variables
export GOROOT="${GOROOT}"
export PATH="${GOROOT}/bin:${PATH}"

# Disable cgo to force internal linking and avoid external gcc/ld issues
export CGO_ENABLED=0

echo "✅ Environment configured for local development"
echo "Local tools available in: ${BIN_DIR}"
