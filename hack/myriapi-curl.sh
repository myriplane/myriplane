#!/bin/bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 Authors of Myriplane


# Function to display usage
function usage {
  echo "Usage: $0 [OPTIONS] <path> <method>"
  echo "  -f, --file <file>    JSON payload file (optional)"
  echo "  -h, --help           Display this help message"
  echo ""
  echo "Examples:"
  echo "  $0 /api/v1/status/apireq GET"
  echo "  $0 -f payload.json /api/v1/tenant/create-tenant POST"
  exit 1
}

# Parse arguments
JSON_FILE=""
PATH_ARG=""
METHOD=""

while [[ $# -gt 0 ]]; do
  case "$1" in
    -f|--file)
      JSON_FILE="$2"
      shift 2
      ;;
    -h|--help)
      usage
      ;;
    *)
      if [[ -z "$PATH_ARG" ]]; then
        PATH_ARG="$1"
      elif [[ -z "$METHOD" ]]; then
        METHOD="$1"
      else
        echo "Error: Too many arguments"
        usage
      fi
      shift
      ;;
  esac
done

# Validate required arguments
if [[ -z "$PATH_ARG" || -z "$METHOD" ]]; then
  echo "Error: Missing required arguments"
  usage
fi

# Get API URL and token from myrictl
ENV_OUTPUT=$(./myrictl --admin get-env)
if [ $? -ne 0 ]; then
  echo "Error: Failed to get environment from myrictl"
  exit 1
fi

# Extract API URL and token using grep and sed
API_URL=$(echo "$ENV_OUTPUT" | grep MYRI_API_URL | sed -E 's/MYRI_API_URL="(.*)"/\1/')
API_TOKEN=$(echo "$ENV_OUTPUT" | grep MYRI_API_TOKEN | sed -E 's/MYRI_API_TOKEN="(.*)"/\1/')

if [[ -z "$API_URL" || -z "$API_TOKEN" ]]; then
  echo "Error: Failed to extract API URL or token"
  exit 1
fi

# Build the full URL
FULL_URL="${API_URL}${PATH_ARG}"
echo "Making ${METHOD} request to: ${FULL_URL}"

# Add JSON file if provided
CURL_ARGS=(-X "${METHOD}" "${FULL_URL}" -H "Authorization: ${API_TOKEN}" -H "Content-Type: application/json")

if [[ -n "$JSON_FILE" ]]; then
  if [[ ! -f "$JSON_FILE" ]]; then
    echo "Error: JSON file '${JSON_FILE}' not found"
    exit 1
  fi
  CURL_ARGS+=(-d "@${JSON_FILE}")
  echo "Using payload from ${JSON_FILE}"
fi

# Make the request
curl -s "${CURL_ARGS[@]}" | jq . || echo "Failed to parse response as JSON"