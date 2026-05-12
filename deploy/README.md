# 배포 (ansible)

repo 루트에서 `make deploy`: `bin/krss-linux-amd64`를 크로스 컴파일한 뒤 [`playbook.yml`](playbook.yml)을
호스트 하나에 대해 실행합니다.

## 하는 일

`$KRSS_DEPLOY_HOST`(ssh 유저 `$KRSS_DEPLOY_USER`)에 대해:

1. `$KRSS_DEPLOY_PATH`, `$KRSS_DEPLOY_PATH/feeds`, `$KRSS_DEPLOY_PATH/state` 생성
2. `bin/krss-linux-amd64` → `$KRSS_DEPLOY_PATH/krss`, `./config.yaml` → `$KRSS_DEPLOY_PATH/config.yaml` 복사
3. `R2_ACCOUNT_ID`, `R2_ACCESS_KEY_ID`, `R2_SECRET_ACCESS_KEY`가 모두 설정돼 있으면 `$KRSS_DEPLOY_PATH/r2.env`(0600) 작성
4. (타깃에서 root 필요) [`templates/`](templates/)에서 `krss.service`+`krss.timer`를 `/etc/systemd/system/`에
   렌더링, `daemon-reload`, `krss.timer` enable+start

배포된 systemd 서비스는 `User=$KRSS_DEPLOY_USER`, `WorkingDirectory=$KRSS_DEPLOY_PATH`,
`ExecStart=$KRSS_DEPLOY_PATH/krss run --publish --config $KRSS_DEPLOY_PATH/config.yaml`으로 동작합니다.
bucket은 `config.yaml`의 `publish:` 블록에서 읽고, `R2_ACCOUNT_ID`와 자격증명은 `r2.env`에서 읽습니다.
피드/상태 위치는 `config.yaml`의 `output_dir:`/`state_dir:`에서 옵니다 — 플레이북이 복사 직후
`output_dir: $KRSS_DEPLOY_PATH/feeds`, `state_dir: $KRSS_DEPLOY_PATH/state`로 자동 재작성하므로
이 두 경로는 미리 편집하지 않아도 됩니다. 단, `publish:` 블록의 `bucket` 및 소스
셀렉터는 사전에 설정해 두어야 합니다.

## 필요한 환경변수 (ansible을 돌리는 쪽)

| 변수 | 의미 |
|---|---|
| `KRSS_DEPLOY_HOST` | 타깃 호스트 (`-i` 인벤토리로 사용) |
| `KRSS_DEPLOY_USER` | 타깃의 ssh 유저; 서비스도 이 유저로 실행 |
| `KRSS_DEPLOY_PATH` | 타깃에서 배포할 디렉토리 |
| `R2_ACCOUNT_ID` | 선택; 세 변수 모두 설정 시 `r2.env`에 자동 기록 |
| `R2_ACCESS_KEY_ID` | 선택; 위와 동일 (R2 대시보드 → 관리 API 토큰 → S3 호환 자격증명) |
| `R2_SECRET_ACCESS_KEY` | 선택; 위와 동일 |

`config.yaml`(repo 루트)이 호스트로 복사되는 설정 파일입니다(git으로 관리됨).
`output_dir:`/`state_dir:`을 `$KRSS_DEPLOY_PATH` 아래로 설정하고, `publish:` 블록에 `bucket`을
지정한 뒤, 셀렉터를 조정해서 `krss validate --live --config config.yaml`로 확인하세요.

## 직접 실행 / 옵션

```sh
make build-linux
ansible-playbook -i "$KRSS_DEPLOY_HOST," -u "$KRSS_DEPLOY_USER" \
    -e krss_linux_binary="$PWD/bin/krss-linux-amd64" deploy/playbook.yml
```

`make deploy ARGS="..."`로 추가 ansible 인자 전달:
- `ARGS=--ask-become-pass` — `$KRSS_DEPLOY_USER`가 systemd 단계에서 sudo 비번이 필요할 때
- `ARGS=-e krss_install_systemd=false` — 파일만 복사; 스케줄은 직접 설정
- `ARGS=-e krss_oncalendar='*-*-* 07:00:00 Asia/Seoul'` — 명시적 타임존 (systemd ≥ v252)
- `ARGS=-e krss_extra_path=/opt/custom/bin` — 유닛의 PATH 앞에 디렉토리 추가
- `ARGS=--check` — dry run
