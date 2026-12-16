#!/bin/bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 Authors of Myriplane


set -e

SOURCE="${BASH_SOURCE[0]}"
while [ -h "$SOURCE" ]; do
  SELF="$( cd -P "$( dirname "$SOURCE" )" && pwd )"
  SOURCE="$(readlink "$SOURCE")"
  [[ $SOURCE != /* ]] && SOURCE="$SELF/$SOURCE"
done

MYDIR="$( cd -P "$( dirname "$SOURCE" )" && pwd )"

# Configuration
ETCD_VERSION="${ETCD_VERSION:-v3.5.2}"
ETCD_DOCKER_IMAGE="${ETCD_DOCKER_IMAGE:-gcr.io/etcd-development/etcd:${ETCD_VERSION}}"
APP_BINARY="${APP_BINARY:-./etcd-test-app}"
ETCD_CERT_DIR="${ETCD_CERT_DIR:-${MYDIR}/etcd-dev-etc}"
ETCD_COMPOSE_FILE="${ETCD_COMPOSE_FILE:-${ETCD_CERT_DIR}/docker-compose-etcd.yml}"
ETCD_ENDPOINT="${ETCD_ENDPOINT:-https://localhost:23790}"

# Cleanup function
cleanup() {
    echo "Cleaning up..."
    docker compose -f "${ETCD_COMPOSE_FILE}" down
}
trap cleanup EXIT

# Generate TLS certificates
generate_certificates() {
    echo "Generating TLS certificates..."
    mkdir -p "${ETCD_CERT_DIR}"

    if [ ! -f "${ETCD_CERT_DIR}/ca.crt" ]; then
        echo "Generating CA..."
        openssl genpkey -algorithm RSA -out "${ETCD_CERT_DIR}/ca.key" -pkeyopt rsa_keygen_bits:2048
        openssl req -x509 -new -nodes -key "${ETCD_CERT_DIR}/ca.key" -sha256 -days 365 -out "${ETCD_CERT_DIR}/ca.crt" -subj "/CN=etcd-ca"
    else
        echo "CA certificate already exists..."
    fi

    if [ ! -f "${ETCD_CERT_DIR}/server.crt" ] || [ ! -f "${ETCD_CERT_DIR}/client.crt" ]; then
        echo "Generating server and client certificates..."
        openssl genpkey -algorithm RSA -out "${ETCD_CERT_DIR}/server.key" -pkeyopt rsa_keygen_bits:2048
        openssl req -new -key "${ETCD_CERT_DIR}/server.key" -out "${ETCD_CERT_DIR}/server.csr" -subj "/CN=etcd-server"
        openssl x509 -req -in "${ETCD_CERT_DIR}/server.csr" -CA "${ETCD_CERT_DIR}/ca.crt" -CAkey "${ETCD_CERT_DIR}/ca.key" -CAcreateserial -out "${ETCD_CERT_DIR}/server.crt" -days 365 -sha256

        openssl genpkey -algorithm RSA -out "${ETCD_CERT_DIR}/client.key" -pkeyopt rsa_keygen_bits:2048
        openssl req -new -key "${ETCD_CERT_DIR}/client.key" -out "${ETCD_CERT_DIR}/client.csr" -subj "/CN=etcd-client"
        openssl x509 -req -in "${ETCD_CERT_DIR}/client.csr" -CA "${ETCD_CERT_DIR}/ca.crt" -CAkey "${ETCD_CERT_DIR}/ca.key" -CAcreateserial -out "${ETCD_CERT_DIR}/client.crt" -days 365 -sha256
    else
        echo "Server and client certificates already exist..."
    fi
}

# Verify that the necessary certificate files exist
verify_certificates() {
    echo "Verifying TLS certificates..."
    if [ ! -f "${ETCD_CERT_DIR}/ca.crt" ]; then
        echo "CA certificate ${ETCD_CERT_DIR}/ca.crt not found!"
        exit 1
    fi
    if [ ! -f "${ETCD_CERT_DIR}/server.crt" ]; then
        echo "Server certificate ${ETCD_CERT_DIR}/server.crt not found!"
        exit 1
    fi
    if [ ! -f "${ETCD_CERT_DIR}/server.key" ]; then
        echo "Server key ${ETCD_CERT_DIR}/server.key not found!"
        exit 1
    fi
}

# Create Docker Compose file for etcd cluster
create_docker_compose_file() {
    echo "Creating Docker Compose file... (/etc/etcd = ${ETCD_CERT_DIR})"
    cat <<EOF > "${ETCD_COMPOSE_FILE}"
version: '3.9'

services:
  etcd0:
    image: ${ETCD_DOCKER_IMAGE}
    container_name: etcd0
    networks:
      - etcd-net
    command: >
      /usr/local/bin/etcd
      --name etcd0
      --data-dir /etcd-data
      --listen-peer-urls http://0.0.0.0:2380
      --listen-client-urls https://0.0.0.0:2379
      --advertise-client-urls https://etcd0:2379
      --initial-advertise-peer-urls http://etcd0:2380
      --initial-cluster etcd0=http://etcd0:2380,etcd1=https://etcd1:2380,etcd2=https://etcd2:2380
      --initial-cluster-state new
      --initial-cluster-token etcd-cluster
      --cert-file /etc/etcd/server.crt
      --key-file /etc/etcd/server.key
      --trusted-ca-file /etc/etcd/ca.crt
      --client-cert-auth
    volumes:
      - ${ETCD_CERT_DIR}:/etc/etcd
      - etcd0-data:/etcd-data
    ports:
      - "23790:2379"
      - "23800:2380"

  etcd1:
    image: ${ETCD_DOCKER_IMAGE}
    container_name: etcd1
    networks:
      - etcd-net
    command: >
      /usr/local/bin/etcd
      --name etcd1
      --data-dir /etcd-data
      --listen-peer-urls http://0.0.0.0:2380
      --listen-client-urls https://0.0.0.0:2379
      --advertise-client-urls https://etcd1:2379
      --initial-advertise-peer-urls http://etcd1:2380
      --initial-cluster etcd0=http://etcd0:2380,etcd1=https://etcd1:2380,etcd2=https://etcd2:2380
      --initial-cluster-state new
      --initial-cluster-token etcd-cluster
      --cert-file /etc/etcd/server.crt
      --key-file /etc/etcd/server.key
      --trusted-ca-file /etc/etcd/ca.crt
      --client-cert-auth
    volumes:
      - ${ETCD_CERT_DIR}:/etc/etcd
      - etcd1-data:/etcd-data
    ports:
      - "23791:2379"
      - "23801:2380"

  etcd2:
    image: ${ETCD_DOCKER_IMAGE}
    container_name: etcd2
    networks:
      - etcd-net
    command: >
      /usr/local/bin/etcd
      --name etcd2
      --data-dir /etcd-data
      --listen-peer-urls http://0.0.0.0:2380
      --listen-client-urls https://0.0.0.0:2379
      --advertise-client-urls https://etcd2:2379
      --initial-advertise-peer-urls http://etcd2:2380
      --initial-cluster etcd0=http://etcd0:2380,etcd1=https://etcd1:2380,etcd2=https://etcd2:2380
      --initial-cluster-state new
      --initial-cluster-token etcd-cluster
      --cert-file /etc/etcd/server.crt
      --key-file /etc/etcd/server.key
      --trusted-ca-file /etc/etcd/ca.crt
      --client-cert-auth
    volumes:
      - ${ETCD_CERT_DIR}:/etc/etcd
      - etcd2-data:/etcd-data
    ports:
      - "23792:2379"
      - "23802:2380"

volumes:
  etcd0-data:
  etcd1-data:
  etcd2-data:

networks:
  etcd-net:
    driver: bridge
EOF
}

# Run the Go application locally
run_application() {
    echo "Running the Go application..."
    "${APP_BINARY}" --tls --endpoint "${ETCD_ENDPOINT}"
}

# Main script execution
generate_certificates
verify_certificates
create_docker_compose_file
docker compose -f "${ETCD_COMPOSE_FILE}" up
# -d
sleep 10  # Wait for etcd cluster to be ready
#run_application
