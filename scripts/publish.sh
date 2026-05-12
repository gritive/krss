#!/bin/sh
# 생성된 krss RSS 피드를 Cloudflare R2 버킷에 업로드합니다.
# 사용법: publish.sh <output_dir> <bucket>
# PATH에 `wrangler`가 필요합니다 (인증: wrangler 자체 config 또는 CLOUDFLARE_API_TOKEN).
# wrangler 3.x에서 검증; 향후 메이저 버전에서 플래그 이름이 바뀔 수 있습니다.
set -eu
dir="${1:?사용법: publish.sh <output_dir> <bucket>}"
bucket="${2:?사용법: publish.sh <output_dir> <bucket>}"
for f in "$dir"/*.xml; do
    [ -e "$f" ] || { echo "$dir 에 .xml 파일이 없습니다" >&2; exit 1; }
    name="$(basename "$f")"
    echo "업로드 $name -> $bucket/$name"
    wrangler r2 object put "$bucket/$name" --file="$f" --content-type=application/rss+xml --remote
done
