#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 Authors of Myriplane


SOURCE="${BASH_SOURCE[0]}"
while [ -h "$SOURCE" ]; do # resolve $SOURCE until the file is no longer a symlink
  SELF="$( cd -P "$( dirname "${SOURCE}" )" && pwd )"
  SOURCE="$(readlink "${SOURCE}")"
  [[ "$SOURCE" != /* ]] && SOURCE="$SELF/$SOURCE" # if $SOURCE was a relative symlink, resolve it
done

MYDIR="$( cd -P "$( dirname "$SOURCE" )" && pwd )"

set -euo pipefail

# Change this if your wrapper script is in a different location
SCRIPT_PATH="${MYDIR}/etcd-ctl-etcd0.sh"

# Set your etcd endpoints here
ENDPOINTS="https://etcd0:2379,https://etcd1:2379,https://etcd2:2379"

# Default options
SELECTED_STEPS=()
REVISION=""

# Usage function
usage() {
  echo "Usage: $0 [-s step1,step2,...] [-r revision]"
  echo "  -s    Specify steps to run (e.g., compact,defrag,alarm,status)"
  echo "  -r    Specify a custom revision number"
  echo "Steps:"
  echo "  revision   - Get etcd revision"
  echo "  compact    - Compact etcd"
  echo "  defrag     - Defragment database"
  echo "  alarm      - Disarm NOSPACE alarm"
  echo "  status     - Check cluster status"
  exit 1
}

# Parse options
while getopts ":s:r:" opt; do
  case ${opt} in
    s) IFS=',' read -ra SELECTED_STEPS <<< "$OPTARG" ;;
    r) REVISION="$OPTARG" ;;
    *) usage ;;
  esac
done

run_step() {
  local step=$1
  if [[ ${#SELECTED_STEPS[@]} -eq 0 || " ${SELECTED_STEPS[@]} " =~ " ${step} " ]]; then
    return 0
  fi
  return 1
}

# ------------------------------------------------------------------------------
# 1. Get the current revision from etcd
# ------------------------------------------------------------------------------
if run_step "revision"; then
  if [[ -z "$REVISION" ]]; then
    echo "Retrieving current etcd revision from endpoints: $ENDPOINTS"
    REVISION="$($SCRIPT_PATH \
      --endpoints="$ENDPOINTS" \
      endpoint status --write-out="json" \
      | grep -o '"revision":[0-9]*' \
      | grep -o '[0-9]\+' \
      | head -n1)"
    if [[ -z "$REVISION" ]]; then
      echo "ERROR: Unable to extract revision from endpoint status."
      exit 1
    fi
  fi
  echo "Found revision: $REVISION"
fi

# ------------------------------------------------------------------------------
# 2. Compact the etcd database at that revision
# ------------------------------------------------------------------------------
if run_step "compact"; then
  if [[ -z "$REVISION" ]]; then
    echo "ERROR: Revision not specified for compaction."
    exit 1
  fi
  echo "Compacting etcd at revision $REVISION ..."
  $SCRIPT_PATH \
    --endpoints="$ENDPOINTS" \
    compact "$REVISION"
  echo "Compaction finished."
fi

# ------------------------------------------------------------------------------
# 3. Defragment the database
# ------------------------------------------------------------------------------
if run_step "defrag"; then
  echo "Defragmenting the etcd database ..."
  $SCRIPT_PATH \
    --endpoints="$ENDPOINTS" \
    defrag
  echo "Defragmentation finished."
fi

# ------------------------------------------------------------------------------
# 4. Disarm the 'NOSPACE' alarm
# ------------------------------------------------------------------------------
if run_step "alarm"; then
  echo "Disarming the NOSPACE alarm ..."
  $SCRIPT_PATH \
    --endpoints="$ENDPOINTS" \
    alarm disarm
  echo "Alarm disarmed successfully."
fi

# ------------------------------------------------------------------------------
# 5. Check endpoint status again
# ------------------------------------------------------------------------------
if run_step "status"; then
  echo "Checking the etcd cluster status after cleanup ..."
  $SCRIPT_PATH \
    --endpoints="$ENDPOINTS" \
    endpoint status --write-out="table"
  echo "Done. Etcd should now be writable again."
fi
