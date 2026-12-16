#!/bin/bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 Authors of Myriplane



COUNT=0

while true
do
    echo "debug loop: ${COUNT} seconds"
    sleep 5
    COUNT=$((COUNT + 5))
done