#!/bin/bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 Authors of Myriplane


set -e

# Parse command line arguments
DETACHED_MODE=false
while [[ $# -gt 0 ]]; do
    case $1 in
        -d|--detached)
            DETACHED_MODE=true
            shift
            ;;
        -h|--help)
            echo "Usage: $0 [OPTIONS]"
            echo "Options:"
            echo "  -d, --detached    Run etcd in detached mode (for CI/testing)"
            echo "  -h, --help        Show this help message"
            exit 0
            ;;
        *)
            echo "Unknown option: $1"
            echo "Use -h or --help for usage information"
            exit 1
            ;;
    esac
done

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
DEX_VERSION="${DEX_VERSION:-latest}"
ETCD_DOCKER_IMAGE="${ETCD_DOCKER_IMAGE:-gcr.io/etcd-development/etcd:${ETCD_VERSION}}"
DEX_DOCKER_IMAGE="${DEX_DOCKER_IMAGE:-dexidp/dex:${DEX_VERSION}}"
APP_BINARY="${APP_BINARY:-./etcd-test-app}"
ETCD_CERT_DIR="${ETCD_CERT_DIR:-${MYDIR}/etcd-dev-etc}"
DEX_ETC_DIR="${DEX_ETCD_DIR:-${MYDIR}/dex-dev-etc}"
ETCD_COMPOSE_FILE="${ETCD_COMPOSE_FILE:-${ETCD_CERT_DIR}/docker-compose-etcd-dex.yml}"
ETCD_ENDPOINT="${ETCD_ENDPOINT:-https://localhost:23790}"
ETCD_IPV6_ENDPOINT="${ETCD_IPV6_ENDPOINT:-https://[::1]:23790}"
MYRIPLANE_LOGIN_HOST="${MYRIPLANE_LOGIN_HOST:-loginmyriplane:5555}"
mkdir -p "${DEX_ETC_DIR}"

# Cleanup function (only set trap if not in detached mode)
if [ "$DETACHED_MODE" = false ]; then
    cleanup() {
        echo "Cleaning up..."
        docker compose -f "${ETCD_COMPOSE_FILE}" down
    }
    trap cleanup EXIT
fi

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

    generate_cert server "IP:127.0.0.1,IP:::1,DNS:etcd0,DNS:etcd1,DNS:etcd2"
    generate_cert client "IP:127.0.0.1,IP:::1,DNS:localhost"
    generate_cert peer0 "IP:192.168.112.3,DNS:etcd0"
    generate_cert peer1 "IP:192.168.112.4,DNS:etcd1"
    generate_cert peer2 "IP:192.168.112.5,DNS:etcd2"
    generate_cert dex "IP:127.0.0.1,IP:::1,DNS:dex"
}

# Verify that the necessary certificate files exist
verify_certificates() {
    echo "Verifying TLS certificates..."
    for cert in ca.crt server.crt server.key peer0.crt peer0.key peer1.crt peer1.key peer2.crt peer2.key dex.crt dex.key; do
        if [ ! -f "${ETCD_CERT_DIR}/${cert}" ]; then
            echo "${ETCD_CERT_DIR}/${cert} not found!"
            exit 1
        fi
    done
}

# Fix certificate permissions for Docker container access
fix_certificate_permissions() {
    echo "Fixing certificate permissions for Docker containers..."
    # Make certificate files readable by all (needed for Docker volume mounts)
    chmod 644 "${ETCD_CERT_DIR}"/*.crt 2>/dev/null || true
    chmod 644 "${ETCD_CERT_DIR}"/*.csr 2>/dev/null || true
    # Make key files readable by owner and group (more restrictive but still accessible)
    chmod 640 "${ETCD_CERT_DIR}"/*.key 2>/dev/null || true
    # Ensure directory is accessible
    chmod 755 "${ETCD_CERT_DIR}"
}

# Fix Dex certificate permissions for Docker container access
fix_dex_permissions() {
    echo "Fixing Dex certificate permissions for Docker containers..."
    # Make config and certificate files readable by all
    chmod 644 "${DEX_ETC_DIR}"/*.yaml 2>/dev/null || true
    chmod 644 "${DEX_ETC_DIR}"/*.crt 2>/dev/null || true
    # Make key files readable by all (matching etcd permissions)
    chmod 640 "${DEX_ETC_DIR}"/*.key 2>/dev/null || true
    # Ensure directory is accessible
    chmod 755 "${DEX_ETC_DIR}"
}


# Generate Dex config.yaml
# We are not passing really arguments as $1 etc, shellcheck gets confused with the hash.
# shellcheck disable=SC2120,SC1037
generate_dex_config() {

    echo "Generating Dex config.yaml..."
    echo "    redirect-uri: http://${MYRIPLANE_LOGIN_HOST}/callback"
    cat <<EOF > "${DEX_ETC_DIR}/config.yaml"
issuer: http://dex:5556
storage:
  type: etcd
  config:
    endpoints:
      - https://etcd0:2379
      - https://etcd1:2379
      - https://etcd2:2379
    ssl:
      caFile: /etc/dex/ca.crt
      certFile: /etc/dex/dex.crt
      keyFile: /etc/dex/dex.key
web:
  http: 0.0.0.0:5556
connectors:
- type: github
  id: github
  name: GitHub
  config:
    clientID: __GITHUB_CLIENT_ID__
    clientSecret: __GITHUB_CLIENT_SECRET__
    redirectURI: http://dex:5556/callback
oauth2:
  skipApprovalScreen: true
staticClients:
- id: ${MYRIPLANE_DEX_CLIENT_ID}
  redirectURIs:
  - 'http://${MYRIPLANE_LOGIN_HOST}/callback'
  name: 'Myriplane Login'
  secret: ${MYRIPLANE_DEX_CLIENT_SECRET}
# Let dex keep a list of passwords which can be used to login to dex.
enablePasswordDB: true
staticPasswords:
- email: "admin@example.com"
  # bcrypt hash of the string "password": $(echo password | htpasswd -BinC 10 admin | cut -d: -f2)
  # hash: "$2a$10$2b2cU8CPhOTaGrs1HRQuAueS7JTT5ZHsHSzYiFPm1leZck7Mc8T4W"
  hash: "\$2y\$10\$fnAQUL/OWo0LvWoRtQtpq.J3kYf0m8yZ4l/qto1qgcnrmSTykIuSi"
  username: "admin"
  userID: "08a8684b-db88-4b73-90a9-3cd1661f5466"
EOF

cp "${ETCD_CERT_DIR}/ca.crt" "${DEX_ETC_DIR}/ca.crt"
cp "${ETCD_CERT_DIR}/dex.crt" "${DEX_ETC_DIR}/dex.crt"
cp "${ETCD_CERT_DIR}/dex.key" "${DEX_ETC_DIR}/dex.key"
}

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

# Create Docker Compose file for etcd cluster and Dex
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
    # ports:
    #   - "23791:2379"
    #   - "23801:2380"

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
    # ports:
    #   - "23792:2379"
    #   - "23802:2380"

  dex:
    image: ${DEX_DOCKER_IMAGE}
    container_name: dex
    networks:
      - etcd-net
      - default
    environment:
      - DEX_CA_CERT=/etc/dex/ca.crt
      - DEX_TLS_CERT=/etc/dex/dex.crt
      - DEX_TLS_KEY=/etc/dex/dex.key
    volumes:
      - ${DEX_ETC_DIR}:/etc/dex
    command: >
      dex serve /etc/dex/config.yaml
    ports:
      - "5556:5556"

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

# Run the Go application locally
run_application() {
    echo "Running the Go application..."
    "${APP_BINARY}" --tls --endpoint "${ETCD_ENDPOINT}"
}

# Main script execution
generate_certificates
verify_certificates
fix_certificate_permissions
generate_dex_config
fix_dex_permissions
create_docker_compose_file
docker compose -f "${ETCD_COMPOSE_FILE}" down --remove-orphans 2>/dev/null || true

if [ "$DETACHED_MODE" = true ]; then
    echo "Starting etcd in detached mode..."
    docker compose -f "${ETCD_COMPOSE_FILE}" up -d --force-recreate
    echo "etcd started in detached mode. Use 'docker compose -f ${ETCD_COMPOSE_FILE} down' to stop it."
else
    echo "Starting etcd in foreground mode..."
    docker compose -f "${ETCD_COMPOSE_FILE}" up --force-recreate
    sleep 10  # Wait for etcd cluster to be ready
    #run_application
fi
