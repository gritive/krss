#!/bin/sh
# Run krss then upload all generated feeds to R2, regardless of whether
# scraping fully succeeded.
#
# Rationale: krss exits non-zero when *any* source fails, but it still
# writes the XML files for the sources that *did* succeed. Blocking the
# publish step on a partial failure would leave stale feeds in R2 for
# the working sources. Instead we always publish (publish.sh skips
# gracefully if output_dir contains no .xml files), then propagate the
# worst exit code so the caller / systemd sees the failure.
#
# Environment variables:
#   KRSS_CONFIG      path to config file (default: /etc/krss/config.yaml)
#   KRSS_OUTPUT_DIR  directory where feed .xml files are written (required)
#   KRSS_BUCKET      R2 bucket name (required)
set -u

KRSS_CONFIG="${KRSS_CONFIG:-/etc/krss/config.yaml}"
KRSS_OUTPUT_DIR="${KRSS_OUTPUT_DIR:?KRSS_OUTPUT_DIR is required}"
KRSS_BUCKET="${KRSS_BUCKET:?KRSS_BUCKET is required}"

# Run the scraper; capture exit code without set -e.
krss run --config "$KRSS_CONFIG"
krss_rc=$?

# Locate the publish helper: prefer a sibling script (dev), fall back to
# the installed name (post make install: krss-publish in the same bin dir).
_dir="$(dirname "$0")"
if [ -x "$_dir/publish.sh" ]; then
    publish_cmd="$_dir/publish.sh"
else
    publish_cmd="$_dir/krss-publish"
fi

"$publish_cmd" "$KRSS_OUTPUT_DIR" "$KRSS_BUCKET"
publish_rc=$?

# Exit non-zero if either step failed; prefer krss's exit code.
if [ "$krss_rc" -ne 0 ]; then
    exit "$krss_rc"
fi
exit "$publish_rc"
