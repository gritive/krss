# systemd deployment

`krss.service` is a `oneshot` unit whose `ExecStart` runs the **`krss-run`**
wrapper (= `scripts/run.sh`), which does `krss run` and then uploads the
generated feeds to R2 with `wrangler` (= `scripts/publish.sh`). `krss.timer`
fires it daily. So systemd never calls the `krss` binary directly — it runs
the script.

## Prerequisites

- `krss`, `krss-run`, and `krss-publish` installed in `/usr/local/bin`  
  (run `make build && sudo make install` from the repo root, or copy the
  binary and scripts manually)
- `wrangler` installed and reachable on `PATH` (default: `/usr/local/bin`);
  authenticated via `wrangler login` or `CLOUDFLARE_API_TOKEN` (use an
  `EnvironmentFile=` for the token — see the commented line in `krss.service`)
- Config file at `/etc/krss/config.yaml` (copy and edit `config.example.yaml`).
  The feed output directory is taken from `output_dir:` in that file; you only
  need to set `KRSS_BUCKET` (the R2 bucket name) in the service env.

## Install

```sh
# 1. Install binaries
make build && sudo make install

# 2. Place config
sudo mkdir -p /etc/krss
sudo cp config.example.yaml /etc/krss/config.yaml
sudo $EDITOR /etc/krss/config.yaml   # adjust selectors, bucket name, etc.

# 3. Install units
sudo cp systemd/krss.service systemd/krss.timer /etc/systemd/system/
sudo systemctl daemon-reload

# 4. Enable and start the timer
sudo systemctl enable --now krss.timer
```

## Verify

```sh
# Check the timer next-trigger time
systemctl status krss.timer

# Run once immediately (useful after config changes)
sudo systemctl start krss.service

# Inspect logs
journalctl -u krss.service -n 50
```

## Alerting on failure

Add an `OnFailure=` directive to `krss.service` to hook into your alerting
pipeline, for example:

```ini
[Service]
# ...
OnFailure=status-email-user@%n.service
```

Replace `status-email-user@%n.service` with whatever notification unit you
have configured (email, Slack webhook, etc.).
