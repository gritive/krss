# krss

K-Startup, TIPS 등 공공기관 공고를 스크래핑하여 RSS 피드로 만들어주는 도구입니다. 
생성된 피드는 Cloudflare R2에 업로드해 정적 호스팅할 수 있습니다.

## 공개 피드 (Public Feeds)

현재 아래의 RSS 피드들이 자동 생성되어 제공되고 있습니다. RSS 리더에 등록하여 바로 구독할 수 있습니다.

- **K-Startup 사업공고**: [https://krss.gritive.com/kstartup.xml](https://krss.gritive.com/kstartup.xml)
- **TIPS 공고**: [https://krss.gritive.com/tips.xml](https://krss.gritive.com/tips.xml)

## 빌드

```sh
make build          # 현재 플랫폼용 빌드 (bin/krss)
make build-linux    # 리눅스용 크로스 컴파일 (bin/krss-linux-amd64)
make test
```

## 명령어

```sh
krss run [--publish] [--config PATH]        # 피드 생성 (및 R2 업로드)
krss validate [--live] [--config PATH]      # 설정 검증 (및 실제 fetch 테스트)
krss list [--config PATH]                   # 설정된 소스 목록 출력
krss version
```

## 설정

`config.example.yaml`을 참고하여 `config.yaml`을 작성합니다.

```yaml
output_dir: /var/lib/krss/feeds
state_dir:  /var/lib/krss/state

publish:
  bucket: "my-r2-bucket"

sources:
  - name: my-source
    type: html_list # 여러 소스를 병합하려면 composite 사용
    feed:
      title: "피드 제목"
      link:  "https://example.com"
      description: "피드 설명"
    url:         "https://example.com/list"
    row:         "tbody > tr"         # 공고 행 셀렉터
    title:       "td.title a"         
    date:        "td.date"            # 선택사항
    date_format: "2006-01-02"         
    link:        "td.title a"         # 기본값은 href 속성
    max_pages: 1                      # 한 번에 긁어올 페이지 수
    min_items: 1                      # 빈 페이지일 경우 에러 처리 기준
```

자바스크립트로 링크가 처리되는 경우 정규식으로 추출할 수 있습니다:
```yaml
link:
  selector: "a"
  extract:  "view\\((\\d+)\\)"
  template: "https://example.com/view?id={1}"
```

## Cloudflare R2 업로드

`--publish` 플래그를 사용하면 S3 호환 API를 통해 피드를 R2에 직접 업로드합니다.

```sh
export R2_ACCOUNT_ID=...
export R2_ACCESS_KEY_ID=...
export R2_SECRET_ACCESS_KEY=...
krss run --publish
```

## 배포

Ansible을 사용해 원격 서버에 크로스 컴파일된 바이너리와 systemd 타이머를 배포합니다.
매일 `krss run --publish`가 실행되도록 설정됩니다.

```sh
export KRSS_DEPLOY_HOST=server.example.com
export KRSS_DEPLOY_USER=deploy
export KRSS_DEPLOY_PATH=/srv/krss
export R2_ACCOUNT_ID=...
export R2_ACCESS_KEY_ID=...
export R2_SECRET_ACCESS_KEY=...
make deploy
```

수동으로 배포하려면 `make install` 후 `systemd/` 디렉토리의 유닛 파일을 복사해 사용하세요. 자세한 내용은 [deploy/README.md](deploy/README.md)를 참고하세요.

## 주의사항

- 대상 사이트의 HTML 구조가 바뀌면 스크래퍼가 고장날 수 있습니다. 오류 발생 시 `krss validate --live`로 셀렉터를 재점검하세요.
- 여러 페이지에 걸쳐 새 공고가 올라오는 경우 누락을 방지하기 위해 `max_pages`를 적절히 높여주세요.
