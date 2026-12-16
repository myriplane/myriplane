#!/bin/bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 Authors of Myriplane


set -e

# Resolve the directory of this script
SOURCE="${BASH_SOURCE[0]}"
while [ -h "$SOURCE" ]; do
  SELF="$( cd -P "$( dirname "$SOURCE" )" && pwd )"
  SOURCE="$(readlink "$SOURCE")"
  [[ $SOURCE != /* ]] && SOURCE="$SELF/$SOURCE"
done
MYDIR="$( cd -P "$( dirname "$SOURCE" )" && pwd )"

#########################
# Configuration
#########################

# Client credentials (now for Keycloak instead of Dex)
MYRIPLANE_KEYCLOAK_CLIENT_ID="${MYRIPLANE_KEYCLOAK_CLIENT_ID:-myriplane-keycloak}"
MYRIPLANE_KEYCLOAK_CLIENT_SECRET="${MYRIPLANE_KEYCLOAK_CLIENT_SECRET:-ZXhhbXBsZS1hcHAtc2VjcmV0}"

# etcd and Keycloak versions/images
ETCD_VERSION="${ETCD_VERSION:-v3.5.2}"
KEYCLOAK_VERSION="${KEYCLOAK_VERSION:-latest}"
ETCD_DOCKER_IMAGE="${ETCD_DOCKER_IMAGE:-gcr.io/etcd-development/etcd:${ETCD_VERSION}}"
KEYCLOAK_DOCKER_IMAGE="${KEYCLOAK_DOCKER_IMAGE:-quay.io/keycloak/keycloak:${KEYCLOAK_VERSION}}"

APP_BINARY="${APP_BINARY:-./etcd-test-app}"
ETCD_CERT_DIR="${ETCD_CERT_DIR:-${MYDIR}/etcd-dev-etc}"
ETCD_COMPOSE_FILE="${ETCD_COMPOSE_FILE:-${ETCD_CERT_DIR}/docker-compose-etcd-keycloak.yml}"
ETCD_ENDPOINT="${ETCD_ENDPOINT:-https://localhost:23790}"
ETCD_IPV6_ENDPOINT="${ETCD_IPV6_ENDPOINT:-https://[::1]:23790}"
MYRIPLANE_LOGIN_HOST="${MYRIPLANE_LOGIN_HOST:-loginmyriplane:5555}"

mkdir -p "${ETCD_CERT_DIR}"

#########################
# Cleanup function
#########################
cleanup() {
    echo "Cleaning up..."
    docker compose -f "${ETCD_COMPOSE_FILE}" down
}
trap cleanup EXIT

#########################
# Generate TLS certificates for etcd
#########################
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

    generate_cert server "IP:127.0.0.1,IP:::1,DNS:etcd0,DNS:etcd1,DNS:etcd2"
    generate_cert client "IP:127.0.0.1,IP:::1,DNS:localhost"
    generate_cert peer0 "IP:192.168.112.3,DNS:etcd0"
    generate_cert peer1 "IP:192.168.112.4,DNS:etcd1"
    generate_cert peer2 "IP:192.168.112.5,DNS:etcd2"

    # (No Dex certificate needed now)
}

#########################
# Verify that the necessary certificate files exist
#########################
verify_certificates() {
    echo "Verifying TLS certificates..."
    for cert in ca.crt server.crt server.key peer0.crt peer0.key peer1.crt peer1.key peer2.crt peer2.key; do
        if [ ! -f "${ETCD_CERT_DIR}/${cert}" ]; then
            echo "${ETCD_CERT_DIR}/${cert} not found!"
            exit 1
        fi
    done
}

#########################
# Generate Keycloak realm configuration
#########################
generate_keycloak_realm_config() {
    echo "Generating Keycloak realm configuration..."
    cat <<EOF > "${MYDIR}/keycloak-realm.json"
{
  "realm": "myriplane",
  "enabled": true,
  "clients": [
    {
      "clientId": "${MYRIPLANE_KEYCLOAK_CLIENT_ID}",
      "secret": "${MYRIPLANE_KEYCLOAK_CLIENT_SECRET}",
      "redirectUris": [
        "http://${MYRIPLANE_LOGIN_HOST}/callback"
      ],
      "publicClient": false,
      "protocol": "openid-connect",
      "standardFlowEnabled": true
    }
  ],
  "users": [
    {
      "username": "admin",
      "enabled": true,
      "credentials": [
         {
           "type": "password",
           "value": "password",
           "temporary": false
         }
      ]
    }
  ]
}
EOF
}

#########################
# Copy TLS certificates for the application (if required)
#########################
copy_app_tls_certs() {
    echo "Copying application TLS certificates..."
    if [ ! -f "${MYDIR}/${APP_CERT_NAME}" ]; then
        echo "Application TLS certificate not found! (${MYDIR}/${APP_CERT_NAME})"
        exit 1
    fi
    cp "${MYDIR}/client.crt" "${ETCD_CERT_DIR}/${APP_CERT_NAME}"
    if [ ! -f "${MYDIR}/${APP_KEY_NAME}" ]; then
        echo "Application key not found! (${MYDIR}/${APP_KEY_NAME})"
        exit 1
    fi
    cp "${MYDIR}/client.key" "${ETCD_CERT_DIR}/${APP_KEY_NAME}"
}

#########################
# Create Docker Compose file for etcd cluster and Keycloak
#########################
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
      - default
    command: >
      /usr/local/bin/etcd
      --name etcd0
      --data-dir /etcd-data
      --listen-peer-urls https://0.0.0.0:2380
      --listen-client-urls https://0.0.0.0:2379
      --advertise-client-urls https://etcd0:2379
      --initial-advertise-peer-urls https://etcd0:2380
      --initial-cluster etcd0=https://etcd0:2380,etcd1=https://etcd1:2380,etcd2=https://etcd2:2380
      --initial-cluster-state new
      --initial-cluster-token etcd-cluster
      --cert-file /etc/etcd/server.crt
      --key-file /etc/etcd/server.key
      --trusted-ca-file /etc/etcd/ca.crt
      --client-cert-auth
      --peer-cert-file /etc/etcd/peer0.crt
      --peer-key-file /etc/etcd/peer0.key
      --peer-client-cert-auth
      --peer-trusted-ca-file /etc/etcd/ca.crt
    volumes:
      - ${ETCD_CERT_DIR}:/etc/etcd
      - etcd0-data:/etcd-data
    expose:
      - "2379"
      - "2380"
    ports:
      - "2379:2379"
      - "2380:2380"

  etcd1:
    image: ${ETCD_DOCKER_IMAGE}
    container_name: etcd1
    networks:
      - etcd-net
    command: >
      /usr/local/bin/etcd
      --name etcd1
      --data-dir /etcd-data
      --listen-peer-urls https://0.0.0.0:2380
      --listen-client-urls https://0.0.0.0:2379
      --advertise-client-urls https://etcd1:2379
      --initial-advertise-peer-urls https://etcd1:2380
      --initial-cluster etcd0=https://etcd0:2380,etcd1=https://etcd1:2380,etcd2=https://etcd2:2380
      --initial-cluster-state new
      --initial-cluster-token etcd-cluster
      --cert-file /etc/etcd/server.crt
      --key-file /etc/etcd/server.key
      --trusted-ca-file /etc/etcd/ca.crt
      --client-cert-auth
      --peer-cert-file /etc/etcd/peer1.crt
      --peer-key-file /etc/etcd/peer1.key
      --peer-client-cert-auth
      --peer-trusted-ca-file /etc/etcd/ca.crt
    volumes:
      - ${ETCD_CERT_DIR}:/etc/etcd
      - etcd1-data:/etcd-data

  etcd2:
    image: ${ETCD_DOCKER_IMAGE}
    container_name: etcd2
    networks:
      - etcd-net
    command: >
      /usr/local/bin/etcd
      --name etcd2
      --data-dir /etcd-data
      --listen-peer-urls https://0.0.0.0:2380
      --listen-client-urls https://0.0.0.0:2379
      --advertise-client-urls https://etcd2:2379
      --initial-advertise-peer-urls https://etcd2:2380
      --initial-cluster etcd0=https://etcd0:2380,etcd1=https://etcd1:2380,etcd2=https://etcd2:2380
      --initial-cluster-state new
      --initial-cluster-token etcd-cluster
      --cert-file /etc/etcd/server.crt
      --key-file /etc/etcd/server.key
      --trusted-ca-file /etc/etcd/ca.crt
      --client-cert-auth
      --peer-cert-file /etc/etcd/peer2.crt
      --peer-key-file /etc/etcd/peer2.key
      --peer-client-cert-auth
      --peer-trusted-ca-file /etc/etcd/ca.crt
    volumes:
      - ${ETCD_CERT_DIR}:/etc/etcd
      - etcd2-data:/etcd-data

  keycloak:
    image: ${KEYCLOAK_DOCKER_IMAGE}
    container_name: keycloak
    networks:
      - etcd-net
      - default
    environment:
      - KEYCLOAK_ADMIN=admin
      - KEYCLOAK_ADMIN_PASSWORD=admin
    command: start-dev --import-realm
    volumes:
      - ${MYDIR}/keycloak-realm.json:/opt/keycloak/data/import/realm.json:ro
    ports:
      - "8080:8080"

volumes:
  etcd0-data:
  etcd1-data:
  etcd2-data:

networks:
  etcd-net:
    driver: bridge
  default:
    driver: bridge
EOF
}

#########################
# Optionally, run the Go application locally
#########################
run_application() {
    echo "Running the Go application..."
    "${APP_BINARY}" --tls --endpoint "${ETCD_ENDPOINT}"
}

#########################
# Main script execution
#########################
generate_certificates
verify_certificates
generate_keycloak_realm_config
#create_app_tls_certs  # Uncomment if your app requires its own TLS certs
create_docker_compose_file

# Bring up etcd and Keycloak
docker compose -f "${ETCD_COMPOSE_FILE}" up

sleep 10  # Wait for the etcd cluster and Keycloak to be ready
# run_application
