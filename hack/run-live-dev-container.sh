#!/bin/bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 Authors of Myriplane


SOURCE="${BASH_SOURCE[0]}"
while [ -h "$SOURCE" ]; do
  SELF="$( cd -P "$( dirname "$SOURCE" )" && pwd )"
  SOURCE="$(readlink "$SOURCE")"
  [[ $SOURCE != /* ]] && SOURCE="$SELF/$SOURCE"
done

MYDIR="$( cd -P "$( dirname "$SOURCE" )" && pwd )"

cd "$MYDIR" || exit 1
set -e

# Define variables with defaults if not set
APP_ETC_DIR="${APP_ETC_DIR:-${MYDIR}/myri-dev-etc}"
IMAGE_NAME="${IMAGE_NAME:-myriplane-dev-env}"
CONTAINER_NAME="${CONTAINER_NAME:-myriplane-dev-env-container}"
NETWORK_NAME="${NETWORK_NAME:-etcd-dev-etc_etcd-net}"
SRC_DIR="${SRC_DIR:-${MYDIR}}"  # Replace with the actual path to your Go binary
TEMP_DOCKERFILE="Dockerfile.temp"
APP_KEY_NAME=${APP_KEY_NAME:-loginmyriplane+3-key.pem}
APP_CERT_NAME=${APP_CERT_NAME:-loginmyriplane+3.pem}
APP_ETC_DIR_BASE="${APP_ETC_DIR##*/}"


# Function to check if Docker image exists
docker_image_exists() {
  docker images -q "$1" | grep -q .
}

copy_app_tls_certs() {
    mkdir -p "${APP_ETC_DIR}"
    echo "Copying application TLS certificates..."
    if [ ! -f "${MYDIR}/${APP_CERT_NAME}" ]; then
        echo "Application TLS certificate not found! (${MYDIR}/${APP_CERT_NAME})"
        exit 1
    fi
    cp "${MYDIR}/${APP_CERT_NAME}" "${APP_ETC_DIR}/${APP_CERT_NAME}"
    if [ ! -f "${MYDIR}/${APP_KEY_NAME}" ]; then
        echo "Application key ${MYDIR}/${APP_KEY_NAME} not found!"
        exit 1
    fi
    cp "${MYDIR}/${APP_KEY_NAME}" "${APP_ETC_DIR}/${APP_KEY_NAME}"

}

copy_app_tls_certs

# Create Dockerfile as a HERE document if image does not exist
if ! docker_image_exists "$IMAGE_NAME"; then
  cat <<EOF > "$TEMP_DOCKERFILE"
# Use the official Golang image as the base image
FROM golang:1.22

# Set the working directory inside the container
WORKDIR /go/src/app
RUN mkdir -p /etc/myriplane
ADD ${APP_ETC_DIR_BASE} /etc/myriplane
# for user facing http login of app
EXPOSE 5555
# Install bash (it's usually already included, but just in case)
RUN apt-get update && apt-get install -y bash
RUN apt-get install -y iputils-ping

# Keep the container running
CMD ["bash", "-c", "while :; do sleep 2073600; done"]
EOF

  # Build the Docker image
  echo "Building Docker image..."
  docker build --no-cache -t "${IMAGE_NAME}" -f "${TEMP_DOCKERFILE}" .

  # Remove the temporary Dockerfile
  rm "${TEMP_DOCKERFILE}"
else
  echo "Docker image $IMAGE_NAME already exists. Skipping build."
fi

# Run the Docker container
echo "Running Docker container..."
docker run -p 5555:5555 -v "${SRC_DIR}:/go/src/app" -d --name "${CONTAINER_NAME}" "${IMAGE_NAME}"

# Connect the Docker container to the etcd network
echo "Connecting Docker container to the etcd network..."
docker network connect "${NETWORK_NAME}" "${CONTAINER_NAME}"

echo "Docker container is running and connected to the etcd network."
