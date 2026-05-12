#!/bin/sh
# krss를 실행한 뒤, 스크래핑이 전부 성공했는지와 무관하게 생성된 피드를 R2 버킷에 업로드합니다.
#
# 이유: `krss run`은 소스 중 *하나라도* 실패하면 종료 코드 ≠ 0이지만, 성공한 소스의 .xml 파일은
# 그래도 씁니다. 부분 실패 때문에 업로드를 막아버리면 정상 동작한 소스의 피드가 R2에서 낡은 채로
# 남습니다. 그래서 항상 업로드하고(피드 파일이 하나도 없으면 publish.sh가 종료 코드 ≠ 0), 두 단계 중
# 더 나쁜 종료 코드를 전파해서 호출자/systemd가 실패를 인지하게 합니다.
#
# 설정:
#   KRSS_CONFIG      설정 파일 경로            (기본: ./config.yaml, CWD 기준)
#   KRSS_OUTPUT_DIR  피드 출력 디렉토리         (기본: KRSS_CONFIG의 `output_dir:` 값을 읽음)
#   KRSS_BUCKET      R2 버킷 이름              (필수 — 설정 파일에는 없음)
#
# PATH에 `krss`와 `wrangler`가 필요합니다. wrangler 인증: `wrangler login` 또는 CLOUDFLARE_API_TOKEN.
# systemd에서 실행할 때는 WorkingDirectory=를 배포 디렉토리로 설정하거나(그러면 ./config.yaml, ./krss가
# 해석됨) KRSS_CONFIG / PATH에 절대 경로를 넘기세요.
set -u

KRSS_CONFIG="${KRSS_CONFIG:-config.yaml}"
KRSS_BUCKET="${KRSS_BUCKET:?KRSS_BUCKET이 필요합니다 (R2 버킷 이름)}"

# KRSS_OUTPUT_DIR이 없으면 설정 파일에서 `output_dir:` 값을 꺼냅니다.
# (단순 라인 매치 — krss가 쓰는 평평한 최상위 키에는 충분합니다.)
if [ -z "${KRSS_OUTPUT_DIR:-}" ]; then
    KRSS_OUTPUT_DIR=$(sed -n 's/^output_dir:[[:space:]]*//p' "$KRSS_CONFIG" \
        | head -n1 | sed 's/[[:space:]]*#.*$//' | sed 's/^["'\'']//; s/["'\'']$//')
fi
if [ -z "${KRSS_OUTPUT_DIR:-}" ]; then
    echo "오류: KRSS_OUTPUT_DIR이 설정되지 않았고 $KRSS_CONFIG 에서 'output_dir:'을 찾지 못했습니다" >&2
    exit 2
fi

# 스크래퍼 실행; 종료 코드를 잡아둡니다(`set -e`가 아니므로 계속 진행 가능).
krss run --config "$KRSS_CONFIG"
krss_rc=$?

# publish 헬퍼 위치: 개발 환경에서는 같은 디렉토리의 스크립트, `make install` 후에는 같은 bin 디렉토리의
# `krss-publish`.
_dir="$(dirname "$0")"
if [ -x "$_dir/publish.sh" ]; then
    publish_cmd="$_dir/publish.sh"
else
    publish_cmd="$_dir/krss-publish"
fi

"$publish_cmd" "$KRSS_OUTPUT_DIR" "$KRSS_BUCKET"
publish_rc=$?

# 두 단계 중 하나라도 실패하면 종료 코드 ≠ 0; krss의 코드를 우선.
if [ "$krss_rc" -ne 0 ]; then
    exit "$krss_rc"
fi
exit "$publish_rc"
