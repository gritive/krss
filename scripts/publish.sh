#!/bin/sh
# Upload generated krss RSS feeds to a Cloudflare R2 bucket.
# Usage: publish.sh <output_dir> <bucket>
# Requires `wrangler` in PATH (auth via wrangler config or CLOUDFLARE_API_TOKEN).
# Tested with wrangler 3.x; flag names may shift in future major versions.
set -eu
dir="${1:?usage: publish.sh <output_dir> <bucket>}"
bucket="${2:?usage: publish.sh <output_dir> <bucket>}"
for f in "$dir"/*.xml; do
    [ -e "$f" ] || { echo "no .xml files in $dir" >&2; exit 1; }
    name="$(basename "$f")"
    echo "uploading $name -> $bucket/$name"
    wrangler r2 object put "$bucket/$name" --file="$f" --content-type=application/rss+xml --remote
done
