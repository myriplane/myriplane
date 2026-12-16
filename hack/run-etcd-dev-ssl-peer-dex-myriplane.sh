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
COMPOSE_FILE="${COMPOSE_FILE:-${TMP_ASSETS}/docker-compose-etcd-dex-myriplane.yml}"
ETCD_ENDPOINT="${ETCD_ENDPOINT:-https://localhost:23790}"
ETCD_IPV6_ENDPOINT="${ETCD_IPV6_ENDPOINT:-https://[::1]:23790}"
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
    # Make key files readable by owner and group (matching etcd permissions)
    chmod 640 "${DEX_ETC_DIR}"/*.key 2>/dev/null || true
    # Ensure directory is accessible
    chmod 755 "${DEX_ETC_DIR}"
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
# NEW_PW_MYRIPLANE="${MYRIPLANE_ROOT_PASSWORD}" ./myriplane update-root-hash -c /etc/myriplane/config.yaml
}

copy_etcd_config_to_myri() {
    mkdir -p "${MYRI_ETC_DIR}/etcd"
    cp -a "${ETCD_CERT_DIR}"/* "${MYRI_ETC_DIR}/etcd"
}

update_myri_root_password() {
    echo "Updating myri root hash..."
    if [ ! -f "${MYRI_ETC_DIR}/config.yaml" ]; then
        echo "myri config file not found! (${MYRI_ETC_DIR}/config.yaml)"
        exit 1
    fi
    export NEW_PW_MYRIPLANE="pass123"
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

# function to check if the docker image 'myriplane:{branch-name}-latest' exists locally
docker_build_image() {
    # build the docker image
    # --no-cache is used to force a rebuild of the image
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
# create_myri_startup_script() {
#     cat <<EOF > "${MYRI_ETC_DIR}/startup.sh"
# #!/bin/bash
# # mkdir -p /root/.local/share/mkcert
# # chmod 700 /root/.local/share/mkcert
# # cp /etc/myriplane/rootCA.pem /root/.local/share/mkcert
# # cp /etc/myriplane/rootCA-key.pem /root/.local/share/mkcert
# # cd /work/mkcert
# # ./mkcert 127.0.0.1 loginmyriplane loginmyriplane.local dex
# # cp the certs to
# cd /work/app
# NEW_PW_MYRIPLANE="${MYRIPLANE_ROOT_PASSWORD}" ./myriplane update-root-hash -c /etc/myriplane/config.yaml
# EOF
# }

# Create Docker Compose file for etcd cluster and Dex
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
      - "5555:5555"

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

# Run the Go application locally
# run_application() {
#     echo "Running the Go application..."
#     "${APP_BINARY}" --tls --endpoint "${ETCD_ENDPOINT}"
# }

# Main script execution
generate_certificates
verify_certificates
fix_certificate_permissions
generate_dex_config
fix_dex_permissions
generate_myri_config
#create_myri_startup_script
get_mkcert_ca
docker_build_image
update_etc_dir
copy_etcd_config_to_myri
create_docker_compose_file
echo "To run myriplane with this image:"
echo "  docker run --rm -it -p 443:443 -v ${MYRI_ETC_DIR}:/etc/myriplane ${DOCKER_IMAGE}"
echo "To run entire deployment with docker compose:"
echo "  docker compose -f tmp-assets/docker-compose-etcd-dex-myriplane.yml up --force-recreate"
#docker compose -f "${ETCD_COMPOSE_FILE}" up --force-recreate
#sleep 10  # Wait for etcd cluster to be ready
