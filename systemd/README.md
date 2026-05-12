# systemd 배포 (수동)

`krss.service`는 `Type=oneshot` 유닛이며 `ExecStart`가 **`krss-run`** 래퍼(= `scripts/run.sh`)를 실행합니다.
이 래퍼가 `krss run`을 돌리고 생성된 피드를 `wrangler`(= `scripts/publish.sh`)로 R2에 업로드합니다.
`krss.timer`가 이를 매일 발화시킵니다. 즉 systemd는 `krss` 바이너리를 직접 부르지 않고 스크립트를 실행합니다.

> ansible 기반 배포는 [`../deploy/`](../deploy/)를 보세요. 아래는 `make install`을 쓰는 수동 경로입니다.

## 전제조건

- `krss`, `krss-run`, `krss-publish`가 `/usr/local/bin`에 설치됨
  (repo 루트에서 `make build && sudo make install`, 또는 바이너리/스크립트를 직접 복사)
- `wrangler`가 설치되어 `PATH`에서 찾을 수 있음(기본 `/usr/local/bin`); `wrangler login` 또는
  `CLOUDFLARE_API_TOKEN`으로 인증(토큰은 `krss.service`의 주석 처리된 `EnvironmentFile=` 라인 참고)
- 설정 파일이 `/etc/krss/config.yaml`에 있음(`config.example.yaml`을 복사·수정). 피드 출력 디렉토리는
  그 파일의 `output_dir:`에서 옵니다. 서비스 env에는 `KRSS_BUCKET`(R2 버킷 이름)만 설정하면 됩니다.

## 설치

```sh
# 1. 바이너리 설치
make build && sudo make install

# 2. 설정 배치
sudo mkdir -p /etc/krss
sudo cp config.example.yaml /etc/krss/config.yaml
sudo $EDITOR /etc/krss/config.yaml   # 셀렉터, 버킷 이름 등 조정

# 3. 유닛 설치
sudo cp systemd/krss.service systemd/krss.timer /etc/systemd/system/
sudo systemctl daemon-reload

# 4. 타이머 enable + start
sudo systemctl enable --now krss.timer
```

## 확인

```sh
# 타이머 다음 발화 시각 확인
systemctl status krss.timer

# 지금 한 번 실행 (설정 변경 후 유용)
sudo systemctl start krss.service

# 로그 확인
journalctl -u krss.service -n 50
```

## 실패 알림

`krss.service`에 `OnFailure=` 디렉티브를 추가해서 알림 파이프라인에 연결하세요. 예:

```ini
[Service]
# ...
OnFailure=status-email-user@%n.service
```

`status-email-user@%n.service`를 실제로 설정해 둔 알림 유닛(이메일, Slack 웹훅 등)으로 바꾸세요.
