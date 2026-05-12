# systemd 배포 (수동)

`krss.service`는 `Type=oneshot` 유닛이며 `ExecStart`가 `krss run --publish`를 직접 실행합니다.
minio-go S3 클라이언트로 Cloudflare R2에 직접 업로드하므로 wrangler나 외부 스크립트가 필요 없습니다.
`krss.timer`가 이를 매일 발화시킵니다.

> ansible 기반 배포는 [`../deploy/`](../deploy/)를 보세요. 아래는 `make install`을 쓰는 수동 경로입니다.

## 전제조건

- `krss`가 `/usr/local/bin`에 설치됨
  (repo 루트에서 `make build && sudo make install`, 또는 바이너리를 직접 복사)
- 설정 파일이 `/etc/krss/config.yaml`에 있음(`config.example.yaml`을 복사·수정).
  `publish:` 블록에 `bucket`을 설정하세요.
  피드 출력 디렉토리는 그 파일의 `output_dir:`에서 옵니다.
- R2 자격증명 파일 `/etc/krss/r2.env`(0600)에 아래 세 줄:
  ```
  R2_ACCOUNT_ID=...
  R2_ACCESS_KEY_ID=...
  R2_SECRET_ACCESS_KEY=...
  ```
  R2 대시보드 → 관리 API 토큰 → S3 호환 자격증명에서 발급합니다.

## 설치

```sh
# 1. 바이너리 설치
make build && sudo make install

# 2. 설정 배치
sudo mkdir -p /etc/krss
sudo cp config.example.yaml /etc/krss/config.yaml
sudo $EDITOR /etc/krss/config.yaml   # publish.bucket, 셀렉터 등 조정

# 3. R2 자격증명 파일 작성
sudo sh -c 'cat > /etc/krss/r2.env << EOF
R2_ACCOUNT_ID=여기에-account-id
R2_ACCESS_KEY_ID=여기에-access-key-id
R2_SECRET_ACCESS_KEY=여기에-secret-access-key
EOF'
sudo chmod 0600 /etc/krss/r2.env

# 4. 유닛 설치
sudo cp systemd/krss.service systemd/krss.timer /etc/systemd/system/
sudo systemctl daemon-reload

# 5. 타이머 enable + start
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
