# krss

krss는 한국 정부 공고 페이지(K-Startup, TIPS 등)를 스크래핑해서 표준 RSS 피드를 만들고,
이를 Cloudflare R2 버킷에 업로드합니다. 서버에서 systemd 타이머로 하루 1회 무인 실행하도록
설계됐습니다.

## 빌드

```sh
make build          # -> bin/krss (현재 플랫폼)
make build-linux    # -> bin/krss-linux-amd64 (ARM이면 DEPLOY_GOARCH=arm64)
make test           # go test ./...
```

`make install`(선택)은 `krss`를 `$(PREFIX)/bin`(기본값 `/usr/local/bin`)에 설치합니다.
아래의 ansible 배포를 쓴다면 `make install`은 필요 없습니다.

## 설정

live 설정 파일은 repo 루트의 `config.yaml`입니다(git으로 관리 — `make run`, `make deploy`, systemd
유닛 모두 이 파일을 씁니다). `config.example.yaml`은 주석이 잔뜩 달린 레퍼런스입니다. `config.yaml`을
편집한 뒤:

```sh
krss validate --config config.yaml          # 파싱 + 검증
krss validate --live --config config.yaml   # 각 소스를 실제로 fetch해서 항목 수 출력
```

배포 호스트용으로는 `output_dir:`/`state_dir:`을 `$KRSS_DEPLOY_PATH` 아래 경로
(예: `$KRSS_DEPLOY_PATH/feeds`, `$KRSS_DEPLOY_PATH/state`)로 바꿔 두세요.

### 스키마 개요

```yaml
output_dir: /var/lib/krss/feeds   # .xml 피드 파일을 쓰는 디렉토리
state_dir:  /var/lib/krss/state   # 소스별 first-seen JSON 상태 디렉토리

# R2 업로드 설정 (krss run --publish 일 때만 사용; 생략하면 로컬 파일만 씀)
publish:
  account_id: "your-cloudflare-account-id"  # 비밀 아님; R2 대시보드에서 확인
  bucket: my-r2-bucket

sources:
  - name: my-source   # output_dir/<name>.xml 로 출력됨
    type: html_list   # 또는: composite
    feed:
      title: "피드 제목"
      link:  "https://example.com"
      description: "피드 설명"

    # html_list 필드 (html_list는 소스 레벨에 inline, composite는 member_defaults 아래):
    url:         "https://example.com/list"
    row:         "tbody > tr"         # 공고 한 건 = 한 행에 매치되는 CSS 셀렉터
    title:       "td.title a"         # 제목 셀렉터
    date:        "td.date"            # 날짜 텍스트 셀렉터 (선택)
    date_format: "2006-01-02"         # Go 레이아웃 — date: 가 있으면 필수
    link:        "td.title a"         # 문자열 형태: {selector, attr: href}
    # — 또는 JS로 인코딩된 링크는 extract/template 매핑 형태:
    # link:
    #   selector: "a"
    #   extract:  "view\\((\\d+)\\)"
    #   template: "https://example.com/view?id={1}"
    max_pages: 1    # 실행당 스크래핑할 페이지 수 (기본 1; 아래 "알려진 한계" 참고)
    min_items: 1    # 0행이면 빈 피드 대신 에러 (기본 1)
```

**`html_list`** — 페이지네이션된 목록 페이지 하나를 스크래핑.

**`composite`** — 여러 URL의 항목을 GUID로 중복 제거해서 한 피드로 합침. 공유 fetch-spec 필드는
`member_defaults:` 아래에 두고, 각 `members:` 항목은 `url:`만 적으면 됩니다(필요하면 다른 키도 오버라이드).

**`date_format`** — Go의 레퍼런스 시간 레이아웃(`2006-01-02`, `2006.01.02`, `2006/01/02` 등).
`date:`가 설정되면 반드시 함께 지정해야 합니다.

**`max_pages`** — 기본 1(1페이지만). [알려진 한계](#알려진-한계) 참고.

**`min_items`** — 기본 1. 0행 스크래핑은 정상적인 빈 피드가 아니라 깨짐(셀렉터 drift, 사이트 다운)으로
간주해서 에러를 냅니다.

**`link:` 문자열 형태**는 `{selector: "...", attr: href}`의 줄임이며 보통의 `<a>` 태그에 잘 맞습니다.
URL이 JavaScript 호출이나 다른 속성에 박혀 있으면 `extract:`/`template:` 매핑 형태를 쓰세요.

설정을 고친 뒤에는 `krss validate --live --config config.yaml`로 셀렉터가 실제 페이지와 맞는지
확인하세요.

## R2에 피드 업로드

`krss run --publish`는 피드 파일 생성 후 minio-go S3 클라이언트로 Cloudflare R2에 직접 업로드합니다
(wrangler 불필요). `--publish` 없이 실행하면 로컬에 `.xml` 파일만 씁니다.

**설정 방법:**

1. `config.yaml`에 `publish:` 블록 추가 (`account_id`, `bucket`):
   ```yaml
   publish:
     account_id: "your-cloudflare-account-id"   # R2 대시보드에서 확인 (비밀 아님)
     bucket: my-r2-bucket
   ```

2. R2 자격증명을 환경변수로 설정:
   ```sh
   export R2_ACCESS_KEY_ID=...
   export R2_SECRET_ACCESS_KEY=...
   ```
   R2 대시보드 → 관리 API 토큰 → S3 호환 자격증명에서 발급합니다.

3. 실행:
   ```sh
   krss run --publish --config config.yaml
   ```

**전제조건:**

- Cloudflare 계정에 R2 버킷 생성
- 피드를 공개하려면 Cloudflare 대시보드에서 public bucket URL 또는 커스텀 도메인을 설정

RSS 리더에서 `https://<your-r2-domain>/<source-name>.xml`을 구독하세요.

## 명령어

```
krss run [--publish] [--source NAME...] [--config PATH]
    모든(또는 지정한) 소스를 스크래핑하고 .xml 피드를 쓰고 상태를 갱신.
    --publish 시 피드 파일을 R2에도 업로드 (config의 publish: 블록 + R2_* 환경변수 필요).
    소스 중 하나라도 실패하면 종료 코드 ≠ 0; 성공한 소스의 피드 파일은 그대로 쓰임.

krss list [--config PATH]
    설정된 소스와 URL 목록 출력.

krss validate [--live] [--config PATH]
    설정 파싱/검증. --live면 각 소스도 실제로 fetch.

krss version
    빌드 버전 출력.
```

전역 `--config` 플래그 기본값은 현재 디렉토리의 `config.yaml`입니다.

## 배포

### ansible (권장)

`make deploy`는 리눅스용 크로스 컴파일을 한 뒤 [`deploy/playbook.yml`](deploy/)을 실행합니다. 이 플레이북은
바이너리와 `config.yaml`을 호스트의 `$KRSS_DEPLOY_PATH`에 복사하고,
[`deploy/templates/`](deploy/templates/)에서 렌더링한 systemd 타이머를 설치해서
`krss run --publish`를 매일 돌립니다.

```sh
export KRSS_DEPLOY_HOST=server.example.com
export KRSS_DEPLOY_USER=deploy
export KRSS_DEPLOY_PATH=/srv/krss
export R2_ACCESS_KEY_ID=...         # 선택; 설정 시 <path>/r2.env (0600)에 자동 기록
export R2_SECRET_ACCESS_KEY=...     # 선택; 위와 동일
make deploy
```

배포된 서비스는 `$KRSS_DEPLOY_PATH/config.yaml`을 설정으로 쓰고 그 파일에 적힌 경로에 피드/상태를
씁니다(repo의 `config.yaml`이 호스트로 복사됨 — `output_dir:`/`state_dir:`을 배포 경로에 맞게 조정,
`publish:` 블록에 `account_id`/`bucket` 설정). systemd 설치 단계는 타깃에서 root 권한이 필요합니다
(`become`); 필요하면 `ARGS=--ask-become-pass`, 또는 systemd 설치를 건너뛰고 스케줄을 직접 잡으려면
`ARGS=-e krss_install_systemd=false`. 자세한 건 [`deploy/README.md`](deploy/README.md) 참고.

### 수동 (make install + systemd)

대안: `sudo make install` → 설정을 `/etc/krss/config.yaml`에 복사 → [`systemd/`](systemd/)의 정적 유닛 사용.
[`systemd/README.md`](systemd/README.md) 참고.

## 구조

```
main.go           진입점; SetVersion으로 버전 주입
cmd/              cobra 서브커맨드: run, list, validate, version
internal/
  config/         YAML 파싱, 검증, 기본값 (publish: 블록 포함)
  model/          Item, FeedMeta 타입
  source/         HTMLListSource(스크래핑), CompositeSource(머지+dedup)
  feed/           RSS XML 생성 (gorilla/feeds)
  store/          소스별 JSON 상태 (first-seen GUID→타임스탬프 맵)
  publish/        minio-go S3 클라이언트로 R2에 직접 업로드 (krss run --publish)
systemd/          정적 service + timer 유닛 (`make install` 경로용)
deploy/           ansible 플레이북 + 템플릿 유닛 (`make deploy`용)
```

## 알려진 한계

- **기본적으로 1페이지만.** `max_pages: 1`이라 실행마다 목록의 첫 페이지만 스크래핑합니다. 어떤 사이트가
  하루에 한 페이지를 넘는 공고를 올린 날에는 2페이지 이후의 항목을 놓칩니다. 신경 쓰이면 소스별로
  `max_pages`를 올리세요. 단 여러 페이지를 긁으면 실행 시간과 서버 부하가 늘어납니다.
- 셀렉터는 깨지기 쉽습니다: 사이트 개편 한 번에 소스가 조용히 망가질 수 있습니다. 사이트 레이아웃이
  바뀌면 `krss validate --live`로 확인하세요.
