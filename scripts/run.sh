#!/bin/sh
# Run krss, then upload all generated feeds to a Cloudflare R2 bucket.
#
# Rationale: `krss run` exits non-zero when *any* source fails, but it still
# writes the .xml files for the sources that *did* succeed. Blocking the
# upload on a partial failure would leave stale feeds in R2 for the working
# sources. So we always publish, then propagate the worst exit code so the
# caller (and systemd) sees the failure.
#
# Configuration:
#   KRSS_CONFIG      path to config file        (default: ./config.yaml, relative to CWD)
#   KRSS_OUTPUT_DIR  feed output directory       (default: read `output_dir:` from KRSS_CONFIG)
#   KRSS_BUCKET      R2 bucket name              (required — not stored in config)
#
# Requires `krss` and `wrangler` in PATH. wrangler auth: `wrangler login` or
# the CLOUDFLARE_API_TOKEN env var. When run from systemd, set WorkingDirectory=
# to the deploy directory (so ./config.yaml and ./krss resolve), or pass
# absolute paths via KRSS_CONFIG / PATH.
set -u

KRSS_CONFIG="${KRSS_CONFIG:-config.yaml}"
KRSS_BUCKET="${KRSS_BUCKET:?KRSS_BUCKET is required (the R2 bucket name)}"

# If KRSS_OUTPUT_DIR isn't set, pull `output_dir:` out of the config file.
# (Simple line match — fine for the flat top-level key krss uses.)
if [ -z "${KRSS_OUTPUT_DIR:-}" ]; then
    KRSS_OUTPUT_DIR=$(sed -n 's/^output_dir:[[:space:]]*//p' "$KRSS_CONFIG" \
        | head -n1 | sed 's/[[:space:]]*#.*$//' | sed 's/^["'\'']//; s/["'\'']$//')
fi
if [ -z "${KRSS_OUTPUT_DIR:-}" ]; then
    echo "error: KRSS_OUTPUT_DIR not set and no 'output_dir:' found in $KRSS_CONFIG" >&2
    exit 2
fi

# Run the scraper; capture its exit code (no `set -e`, so we can keep going).
krss run --config "$KRSS_CONFIG"
krss_rc=$?

# Locate the publish helper: a sibling script in dev, or `krss-publish` in the
# same bin dir after `make install`.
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
