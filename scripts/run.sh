#!/bin/sh
# Run krss and upload generated feeds to R2.
# Environment variables:
#   KRSS_CONFIG   path to config file (default: /etc/krss/config.yaml)
#   OUTPUT_DIR    directory where feed .xml files are written (required)
#   BUCKET        R2 bucket name (required)
set -eu
krss run --config "${KRSS_CONFIG:-/etc/krss/config.yaml}"
"$(dirname "$0")/publish.sh" "${OUTPUT_DIR:?OUTPUT_DIR is required}" "${BUCKET:?BUCKET is required}"
