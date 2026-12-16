#!/bin/bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 Authors of Myriplane


set -e

# Define variables with defaults if not set
CONTAINER_NAME="${CONTAINER_NAME:-etcd0}"
CA_CERT_PATH="${CA_CERT_PATH:-/etc/etcd/ca.crt}"
CLIENT_CERT_PATH="${CLIENT_CERT_PATH:-/etc/etcd/client.crt}"
CLIENT_KEY_PATH="${CLIENT_KEY_PATH:-/etc/etcd/client.key}"

# Run etcdctl member list command inside the container
docker exec "${CONTAINER_NAME}" etcdctl \
  --cacert="${CA_CERT_PATH}" \
  --cert="${CLIENT_CERT_PATH}" \
  --key="${CLIENT_KEY_PATH}" \
  member list