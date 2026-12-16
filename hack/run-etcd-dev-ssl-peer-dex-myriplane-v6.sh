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
TMP_ASSETS_NAME="${TMP_ASSETS_NAME:-tmp-assets}"
TMP_ASSETS="${MYDIR}/tmp-assets"
DOCKERFILE=${DOCKERFILE:-${MYDIR}/Dockerfile-local-compose}
MYRIPLANE_DEX_CLIENT_ID="${MYRIPLANE_DEX_CLIENT_ID:-myriplane-dex}"
MYRIPLANE_DEX_CLIENT_SECRET="${MYRIPLANE_DEX_CLIENT_SECRET:-ZXhhbXBsZS1hcHAtc2VjcmV0}"
APP_KEY_NAME=${APP_KEY_NAME:-loginmyriplane+1-key.pem}
APP_CERT_NAME=${APP_CERT_NAME:-loginmyriplane+1.pem}
ETCD_VERSION="${ETCD_VERSION:-v3.5.2}"
DEX_VERSION="${DEX_VERSION:-latest}"
ETCD_DOCKER_IMAGE="${ETCD_DOCKER_IMAGE:-gcr.io/etcd-development/etcd:${ETCD_VERSION}}"
DEX_DOCKER_IMAGE="${DEX_DOCKER_IMAGE:-ghcr.io/dexidp/dex:${DEX_VERSION}}"
APP_BINARY="${APP_BINARY:-./etcd-test-app}"
ETCD_CERT_DIR="${ETCD_CERT_DIR:-${MYDIR}/etcd-dev-etc}"
DEX_ETC_DIR="${DEX_ETCD_DIR:-${MYDIR}/dex-dev-etc}"
MYRI_ETC_DIRNAME="${MYRI_ETC_DIRNAME:-myri-dev-etc}"
MYRI_ETC_DIR="${MYRI_ETC_DIR:-${TMP_ASSETS}/${MYRI_ETC_DIRNAME}}"
COMPOSE_FILE="${COMPOSE_FILE:-${TMP_ASSETS}/docker-compose-etcd-dex-myriplane-v6.yml}"
ETCD_ENDPOINT="${ETCD_ENDPOINT:-https://[::1]:23790}"
MYRIPLANE_LOGIN_HOST="${MYRIPLANE_LOGIN_HOST:-loginmyriplane:5555}"
MKCERT_ROOT_CA_FOLDER="${MKCERT_ROOT_CA_FOLDER:-${HOME}/.local/share/mkcert}"
BRANCH_NAME=$(git branch --show-current)
DOCKER_IMAGE_DEFAULT="myriplane:${BRANCH_NAME}-latest"
DOCKER_IMAGE="${DOCKER_IMAGE:-${DOCKER_IMAGE_DEFAULT}}"
FORCE_REBUILD="${FORCE_REBUILD:-false}"
MYRIPLANE_ROOT_PASSWORD="${MYRIPLANE_ROOT_PASSWORD:-pass123}"
mkdir -p "${DEX_ETC_DIR}"
mkdir -p "${TMP_ASSETS}"
mkdir -p "${MYRI_ETC_DIR}"

# Cleanup function
cleanup() {
    echo "Cleaning up..."
    docker compose -f "${COMPOSE_FILE}" down
}
trap cleanup EXIT

get_mkcert_ca() {
    echo "Getting mkcert CA..."
    if [ ! -f "${MKCERT_ROOT_CA}" ]; then
        if [ ! -f "${MKCERT_ROOT_CA_FOLDER}/rootCA.pem" ]; then
            echo "mkcert root CA not found! (${MKCERT_ROOT_CA_FOLDER}/rootCA.pem) .. will check mkcert."
            MKCERT_ROOT_CA_FOLDER=$(mkcert -CAROOT)
            if [ ! -f "${MKCERT_ROOT_CA_FOLDER}/rootCA.pem" ]; then
                echo "mkcert root CA not found! (${MKCERT_ROOT_CA_FOLDER}/rootCA.pem)"
                exit 1
            fi
        fi
        echo "mkcert root CA found! (${MKCERT_ROOT_CA_FOLDER}/rootCA.pem)"
        MKCERT_ROOT_CA="${MKCERT_ROOT_CA_FOLDER}/rootCA.pem"
    fi
    if [ ! -f "${MKCERT_ROOT_CA_KEY}" ]; then
        MKCERT_ROOT_CA_KEY="${MKCERT_ROOT_CA_FOLDER}/rootCA-key.pem"
    fi
    if [ ! -f "${MKCERT_ROOT_CA_KEY}" ]; then
        echo "mkcert root CA key not found! (${MKCERT_ROOT_CA_FOLDER}/rootCA.pem)"
        exit 1
    fi
    cp "${MKCERT_ROOT_CA}" "${MYRI_ETC_DIR}/rootCA.pem"
    cp "${MKCERT_ROOT_CA_KEY}" "${MYRI_ETC_DIR}/rootCA-key.pem"
    chmod 644 "${MYRI_ETC_DIR}/rootCA.pem" || echo "ok"
    chmod 644 "${MYRI_ETC_DIR}/rootCA-key.pem" || echo "ok"
}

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

generate_myri_config() {
    echo "Generating myriconfig.yaml..."
    mkdir -p "${MYRI_ETC_DIR}"
    cat <<EOF > "${MYRI_ETC_DIR}/config.yaml"
redirect_uri: http://${MYRIPLANE_LOGIN_HOST}/callback
issuer_url:  http://${MYRIPLANE_LOGIN_HOST}
#root_user_hash: XXXXXXXXXXXXXXXX
#listen: :8080
tls_cert: "/etc/myriplane/loginmyriplane+3.pem"
tls_key: "/etc/myriplane/loginmyriplane+3-key.pem"
issuer_root_ca:
log_level: debug
client_id: myri
client_secret: ZXhhbXBsZS1hcHAtc2VjcmV0
etcd:
    endpoints:
        - https://etcd0:2379
        - https://etcd1:2379
        - https://etcd2:2379
    tls_cert: "/etc/myriplane/etcd/client.crt"
    tls_key: "/etc/myriplane/etcd/client.key"
    tls_ca: "/etc/myriplane/etcd/ca.crt"
    namespace: myri/
tune:
    key_duration: 12h
    cluster_controller_reconcile_timer: 10s
    initial_db_ignore_failures: true
    # db_maintenance_interval: 10s
EOF
}

copy_etcd_config_to_myri() {
    mkdir -p "${MYRI_ETC_DIR}/etcd"
    cp -a "${ETCD_CERT_DIR}"/* "${MYRI_ETC_DIR}/etcd"
}

docker_build_image() {
    cd "${MYDIR}"
    if [ "${FORCE_REBUILD}" == "false" ]; then
        docker build -f "${DOCKERFILE}" -t "${DOCKER_IMAGE}" --build-arg MYRI_DEV_ETC_DIR="${TMP_ASSETS_NAME}/${MYRI_ETC_DIRNAME}" .
    else
        echo "Forcing rebuild of docker image ${DOCKER_IMAGE}"
        docker build --no-cache -f "${DOCKERFILE}" -t "${DOCKER_IMAGE}" --build-arg MYRI_DEV_ETC_DIR="${TMP_ASSETS_NAME}/${MYRI_ETC_DIRNAME}" .
    fi
}

update_etc_dir() {
    docker run --rm -it -v "${MYRI_ETC_DIR}:/etc/myriplane" --entrypoint /bin/bash "${DOCKER_IMAGE}" -c "cd /work/mkcert && ./mkcert loginmyriplane loginmyriplane.local dex 127.0.0.1 && cp loginmyriplane* /etc/myriplane"
    docker run --rm -it -v "${MYRI_ETC_DIR}:/etc/myriplane" --entrypoint /bin/bash "${DOCKER_IMAGE}" -c "NEW_PW_MYRIPLANE=\"${MYRIPLANE_ROOT_PASSWORD}\" ./myriplane update-root-hash -c /etc/myriplane/config.yaml"
}

# Create Docker Compose file for etcd cluster, Dex and myriplane (IPv6)
create_docker_compose_file() {
    echo "Creating Docker Compose file... (/etc/etcd = ${ETCD_CERT_DIR})"
    cat <<EOF > "${COMPOSE_FILE}"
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
      --listen-peer-urls https://[::]:2380
      --listen-client-urls https://[::]:2379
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
      --listen-peer-urls https://[::]:2380
      --listen-client-urls https://[::]:2379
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
      --listen-peer-urls https://[::]:2380
      --listen-client-urls https://[::]:2379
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

  myriplane:
    image: ${DOCKER_IMAGE}
    container_name: myriplane
    networks:
      - etcd-net
      - default
    volumes:
      - ${MYRI_ETC_DIR}:/etc/myriplane
    ports:
      - "443:443"
    command: run -d -v 2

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

# Main script execution
generate_certificates
verify_certificates
generate_dex_config() { :; } # no-op placeholder retained for compatibility
generate_myri_config
get_mkcert_ca
docker_build_image
update_etc_dir
create_docker_compose_file
copy_etcd_config_to_myri
echo "To run myriplane with this image:"
echo "  docker run --rm -it -p 443:443 -v ${MYRI_ETC_DIR}:/etc/myriplane ${DOCKER_IMAGE}"
echo "To run entire deployment with docker compose:"
echo "  docker compose -f ${COMPOSE_FILE} up"


