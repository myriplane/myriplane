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
MYRIPLANE_DEX_CLIENT_ID="${MYRIPLANE_DEX_CLIENT_ID:-myriplane-dex}"
MYRIPLANE_DEX_CLIENT_SECRET="${MYRIPLANE_DEX_CLIENT_SECRET:-ZXhhbXBsZS1hcHAtc2VjcmV0}"
APP_KEY_NAME=${APP_KEY_NAME:-loginmyriplane+1-key.pem}
APP_CERT_NAME=${APP_CERT_NAME:-loginmyriplane+1.pem}
ETCD_VERSION="${ETCD_VERSION:-v3.5.2}"
ETCD_DOCKER_IMAGE="${ETCD_DOCKER_IMAGE:-gcr.io/etcd-development/etcd:${ETCD_VERSION}}"
APP_BINARY="${APP_BINARY:-./etcd-test-app}"
ETCD_CERT_DIR="${ETCD_CERT_DIR:-${MYDIR}/etcd-dev-etc-6}"
ETCD_COMPOSE_FILE="${ETCD_COMPOSE_FILE:-${ETCD_CERT_DIR}/docker-compose-etcd-v6.yml}"
ETCD_ENDPOINT="${ETCD_ENDPOINT:-https://[::1]:23790}"
MYRIPLANE_LOGIN_HOST="${MYRIPLANE_LOGIN_HOST:-loginmyriplane:5555}"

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

    generate_cert() {
        local name="$1"
        local san="$2"
        openssl genpkey -algorithm RSA -out "${ETCD_CERT_DIR}/${name}.key" -pkeyopt rsa_keygen_bits:2048
        openssl req -new -key "${ETCD_CERT_DIR}/${name}.key" -out "${ETCD_CERT_DIR}/${name}.csr" -subj "/CN=${name}"
        openssl x509 -req -in "${ETCD_CERT_DIR}/${name}.csr" -CA "${ETCD_CERT_DIR}/ca.crt" -CAkey "${ETCD_CERT_DIR}/ca.key" -CAcreateserial -out "${ETCD_CERT_DIR}/${name}.crt" -days 365 -sha256 -extfile <(printf "subjectAltName=%s" "${san}")
    }

    # Use IPv6-only SANs and v6 hostnames
    # Static IPv6s must match those assigned in docker compose networks below
    generate_cert server "IP:::1,IP:fd00:dead:beef:1::10,IP:fd00:dead:beef:1::11,IP:fd00:dead:beef:1::12,DNS:etcd0v6,DNS:etcd1v6,DNS:etcd2v6"
    generate_cert client "IP:::1,DNS:localhost"
    generate_cert peer0 "IP:fd00:dead:beef:1::10,DNS:etcd0v6"
    generate_cert peer1 "IP:fd00:dead:beef:1::11,DNS:etcd1v6"
    generate_cert peer2 "IP:fd00:dead:beef:1::12,DNS:etcd2v6"
}

# Verify that the necessary certificate files exist
verify_certificates() {
    echo "Verifying TLS certificates..."
    for cert in ca.crt server.crt server.key peer0.crt peer0.key peer1.crt peer1.key peer2.crt peer2.key; do
        if [ ! -f "${ETCD_CERT_DIR}/${cert}" ]; then
            echo "${ETCD_CERT_DIR}/${cert} not found!"
            exit 1
        fi
    done
}

# Create Docker Compose file for etcd cluster (IPv6)
create_docker_compose_file() {
    echo "Creating Docker Compose file... (/etc/etcd = ${ETCD_CERT_DIR})"
    cat <<EOF > "${ETCD_COMPOSE_FILE}"
version: '3.9'
services:
  etcd0v6:
    image: ${ETCD_DOCKER_IMAGE}
    container_name: etcd0v6
    networks:
      etcd-net:
        ipv6_address: fd00:dead:beef:1::10
    command: >
      /usr/local/bin/etcd
      --name etcd0v6
      --data-dir /etcd-data
      --listen-peer-urls https://[::]:2380
      --listen-client-urls https://[::]:2379
      --advertise-client-urls https://etcd0v6:2379
      --initial-advertise-peer-urls https://etcd0v6:2380
      --initial-cluster etcd0v6=https://etcd0v6:2380,etcd1v6=https://etcd1v6:2380,etcd2v6=https://etcd2v6:2380
      --initial-cluster-state new
      --initial-cluster-token etcd-cluster
      --cert-file /etc/etcd/server.crt
      --key-file /etc/etcd/server.key
      --trusted-ca-file /etc/etcd/ca.crt
      --client-cert-auth
      --peer-cert-file /etc/etcd/peer0.crt
      --peer-key-file /etc/etcd/peer0.key
      --peer-trusted-ca-file /etc/etcd/ca.crt
      --peer-client-cert-auth
    volumes:
      - ${ETCD_CERT_DIR}:/etc/etcd
      - etcd0-data:/etcd-data
    expose:
      - "2379"
      - "2380"
    ports:
      - "2379:2379"
      - "2380:2380"

  etcd1v6:
    image: ${ETCD_DOCKER_IMAGE}
    container_name: etcd1v6
    networks:
      etcd-net:
        ipv6_address: fd00:dead:beef:1::11
    command: >
      /usr/local/bin/etcd
      --name etcd1v6
      --data-dir /etcd-data
      --listen-peer-urls https://[::]:2380
      --listen-client-urls https://[::]:2379
      --advertise-client-urls https://etcd1v6:2379
      --initial-advertise-peer-urls https://etcd1v6:2380
      --initial-cluster etcd0v6=https://etcd0v6:2380,etcd1v6=https://etcd1v6:2380,etcd2v6=https://etcd2v6:2380
      --initial-cluster-state new
      --initial-cluster-token etcd-cluster
      --cert-file /etc/etcd/server.crt
      --key-file /etc/etcd/server.key
      --trusted-ca-file /etc/etcd/ca.crt
      --client-cert-auth
      --peer-cert-file /etc/etcd/peer1.crt
      --peer-key-file /etc/etcd/peer1.key
      --peer-trusted-ca-file /etc/etcd/ca.crt
      --peer-client-cert-auth
    volumes:
      - ${ETCD_CERT_DIR}:/etc/etcd
      - etcd1-data:/etcd-data

  etcd2v6:
    image: ${ETCD_DOCKER_IMAGE}
    container_name: etcd2v6
    networks:
      etcd-net:
        ipv6_address: fd00:dead:beef:1::12
    command: >
      /usr/local/bin/etcd
      --name etcd2v6
      --data-dir /etcd-data
      --listen-peer-urls https://[::]:2380
      --listen-client-urls https://[::]:2379
      --advertise-client-urls https://etcd2v6:2379
      --initial-advertise-peer-urls https://etcd2v6:2380
      --initial-cluster etcd0v6=https://etcd0v6:2380,etcd1v6=https://etcd1v6:2380,etcd2v6=https://etcd2v6:2380
      --initial-cluster-state new
      --initial-cluster-token etcd-cluster
      --cert-file /etc/etcd/server.crt
      --key-file /etc/etcd/server.key
      --trusted-ca-file /etc/etcd/ca.crt
      --client-cert-auth
      --peer-cert-file /etc/etcd/peer2.crt
      --peer-key-file /etc/etcd/peer2.key
      --peer-trusted-ca-file /etc/etcd/ca.crt
      --peer-client-cert-auth
    volumes:
      - ${ETCD_CERT_DIR}:/etc/etcd
      - etcd2-data:/etcd-data

volumes:
  etcd0-data:
  etcd1-data:
  etcd2-data:

networks:
  etcd-net:
    driver: bridge
    enable_ipv6: true
    ipam:
      driver: default
      config:
        - subnet: fd00:dead:beef:1::/64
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
sleep 10  # Wait for etcd cluster to be ready
#run_application


