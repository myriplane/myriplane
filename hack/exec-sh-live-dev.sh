#!/bin/bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 Authors of Myriplane


# Define variables with defaults if not set
IMAGE_NAME="${IMAGE_NAME:-myriplane-dev-env}"
CONTAINER_NAME="${CONTAINER_NAME:-myriplane-dev-env-container}"
NETWORK_NAME="${NETWORK_NAME:-etcd-dev-etc_etcd-net}"
SRC_DIR="${SRC_DIR:-/path/to/your/binary}"  # Replace with the actual path to your Go binary

# Connect to the running container and open a bash shell
docker exec -it "${CONTAINER_NAME}" bash