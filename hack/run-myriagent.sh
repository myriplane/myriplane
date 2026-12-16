#!/bin/bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 Authors of Myriplane


# Script to generate myriagent config using myriplane and run myriagent
# Usage: ./run-myriagent.sh [-e] [AGENT_ID]
#   -e: Use existing config file if it exists (don't regenerate)

set -e  # Exit on any error

# Parse command line arguments
USE_EXISTING=false
AGENT_ID=""

while [[ $# -gt 0 ]]; do
    case $1 in
        -e|--existing)
            USE_EXISTING=true
            shift
            ;;
        -h|--help)
            echo "Usage: $0 [-e] [AGENT_ID]"
            echo "  -e, --existing    Use existing config file if it exists (don't regenerate)"
            echo "  -h, --help        Show this help message"
            echo "  AGENT_ID          Agent identifier (default: test-agent-<timestamp>)"
            exit 0
            ;;
        *)
            if [ -z "$AGENT_ID" ]; then
                AGENT_ID="$1"
            else
                echo "Error: Unknown argument '$1'"
                echo "Usage: $0 [-e] [AGENT_ID]"
                exit 1
            fi
            shift
            ;;
    esac
done

# Set default agent ID if not provided
if [ -z "$AGENT_ID" ]; then
    # Use nanosecond precision timestamp + random number for uniqueness
    TIMESTAMP=$(date +%s%N | cut -c1-16)  # Nanoseconds truncated to 16 chars
    RANDOM_SUFFIX=$(shuf -i 100-999 -n 1)
    AGENT_ID="test-agent-${TIMESTAMP}-${RANDOM_SUFFIX}"
fi

# Configuration
MYRIPLANE_CONFIG="test-config.yaml"
MYRIAGENT_CONFIG="generated-myriagent-config.yaml"

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

echo -e "${GREEN}Starting myriagent with generated config${NC}"
echo -e "${YELLOW}Agent ID: ${AGENT_ID}${NC}"
echo -e "${YELLOW}Myriplane config: ${MYRIPLANE_CONFIG}${NC}"
echo -e "${YELLOW}Myriagent config: ${MYRIAGENT_CONFIG}${NC}"
if [ "$USE_EXISTING" = true ]; then
    echo -e "${YELLOW}Mode: Use existing config if available${NC}"
else
    echo -e "${YELLOW}Mode: Generate new config${NC}"
fi
echo

# Check if myriplane binary exists
if [ ! -f "./myriplane" ]; then
    echo -e "${RED}Error: myriplane binary not found in current directory${NC}"
    echo "Please make sure you've built myriplane and are running this script from the correct directory"
    exit 1
fi

# Check if myriagent binary exists
if [ ! -f "./myriagent" ]; then
    echo -e "${RED}Error: myriagent binary not found in current directory${NC}"
    echo "Please make sure you've built myriagent and are running this script from the correct directory"
    exit 1
fi

# Check if myriplane config file exists
if [ ! -f "${MYRIPLANE_CONFIG}" ]; then
    echo -e "${RED}Error: Myriplane config file '${MYRIPLANE_CONFIG}' not found${NC}"
    echo "Please create the myriplane config file first using: ./myriplane init -c ${MYRIPLANE_CONFIG}"
    exit 1
fi

# Handle config generation or use existing
GENERATED_NEW_CONFIG=false
if [ "$USE_EXISTING" = true ] && [ -f "${MYRIAGENT_CONFIG}" ]; then
    echo -e "${GREEN}Using existing myriagent config: ${MYRIAGENT_CONFIG}${NC}"
else
    if [ "$USE_EXISTING" = true ] && [ ! -f "${MYRIAGENT_CONFIG}" ]; then
        echo -e "${YELLOW}Existing config not found, generating new config...${NC}"
    else
        echo -e "${GREEN}Generating new myriagent config...${NC}"
    fi
    
    if ! ./myriplane -c "${MYRIPLANE_CONFIG}" gen-myriagent-config "${AGENT_ID}" | awk '/^#/{flag=1} flag' > "${MYRIAGENT_CONFIG}"; then
        echo -e "${RED}Error: Failed to generate myriagent config${NC}"
        exit 1
    fi
    
    GENERATED_NEW_CONFIG=true
    echo -e "${GREEN}Config generated successfully: ${MYRIAGENT_CONFIG}${NC}"
fi
echo

# Display the first few lines of the generated config for verification
echo -e "${YELLOW}Generated config preview:${NC}"
head -10 "${MYRIAGENT_CONFIG}"
echo "..."
echo

# Function to cleanup on exit
cleanup() {
    echo
    echo -e "${YELLOW}Cleaning up...${NC}"
    if [ "$USE_EXISTING" = true ] && [ -f "${MYRIAGENT_CONFIG}" ]; then
        echo -e "${GREEN}Keeping config file for future use: ${MYRIAGENT_CONFIG}${NC}"
    elif [ "$GENERATED_NEW_CONFIG" = true ] && [ -f "${MYRIAGENT_CONFIG}" ]; then
        rm -f "${MYRIAGENT_CONFIG}"
        echo -e "${GREEN}Removed generated config file${NC}"
    fi
}

# Set trap to cleanup on script exit
trap cleanup EXIT

# Start myriagent with the generated config
echo -e "${GREEN}Starting myriagent...${NC}"
echo -e "${YELLOW}Press Ctrl+C to stop myriagent${NC}"
echo

# Run myriagent with the generated config
./myriagent -c "${MYRIAGENT_CONFIG}" run 