# Deploy (ansible)

`make deploy` from the repo root: cross-compiles `bin/krss-linux-amd64`, then runs
[`playbook.yml`](playbook.yml) against one host.

## What it does

Against `$KRSS_DEPLOY_HOST` (ssh user `$KRSS_DEPLOY_USER`):

1. creates `$KRSS_DEPLOY_PATH`, `$KRSS_DEPLOY_PATH/feeds`, `$KRSS_DEPLOY_PATH/state`
2. copies `bin/krss-linux-amd64` → `$KRSS_DEPLOY_PATH/krss`, `scripts/run.sh` and
   `scripts/publish.sh` → `$KRSS_DEPLOY_PATH/`, and `./config.yaml` → `$KRSS_DEPLOY_PATH/config.yaml`
3. if `CLOUDFLARE_API_TOKEN` is set, writes `$KRSS_DEPLOY_PATH/wrangler.env` (mode 0600)
4. (needs root on the target) installs `krss.service` + `krss.timer` to
   `/etc/systemd/system/` from [`templates/`](templates/), `daemon-reload`s, and
   enables+starts `krss.timer`

The systemd service runs as `$KRSS_DEPLOY_USER` with `WorkingDirectory=$KRSS_DEPLOY_PATH`
and `ExecStart=$KRSS_DEPLOY_PATH/run.sh`; `run.sh` does `krss run --config $KRSS_DEPLOY_PATH/config.yaml`
then uploads the feeds to `$KRSS_BUCKET` via `wrangler` (`publish.sh`). Feed/state
locations come from `output_dir:`/`state_dir:` in your `config.yaml` — point them under
`$KRSS_DEPLOY_PATH` (e.g. `$KRSS_DEPLOY_PATH/feeds`, `$KRSS_DEPLOY_PATH/state`).

## Required environment (on the machine running ansible)

| var | meaning |
|---|---|
| `KRSS_DEPLOY_HOST` | target host (used as the `-i` inventory) |
| `KRSS_DEPLOY_USER` | ssh user on the target; the service also runs as this user |
| `KRSS_DEPLOY_PATH` | directory on the target to deploy into |
| `KRSS_BUCKET` | Cloudflare R2 bucket name (templated into the unit) |
| `CLOUDFLARE_API_TOKEN` | optional; if unset, `wrangler login` must be done on the host |

`config.yaml` in the repo root is the config that gets copied to the host (it's tracked
in git). Set its `output_dir:`/`state_dir:` to paths under `$KRSS_DEPLOY_PATH`, adjust
selectors, and verify with `krss validate --live --config config.yaml`.

## Direct invocation / options

```sh
make build-linux
ansible-playbook -i "$KRSS_DEPLOY_HOST," -u "$KRSS_DEPLOY_USER" \
    -e krss_linux_binary="$PWD/bin/krss-linux-amd64" deploy/playbook.yml
```

Pass extra ansible args via `make deploy ARGS="..."`:
- `ARGS=--ask-become-pass` — if `$KRSS_DEPLOY_USER` needs a sudo password for the systemd step
- `ARGS=-e krss_install_systemd=false` — copy files only; you set up the schedule yourself
- `ARGS=-e krss_oncalendar='*-*-* 07:00:00 Asia/Seoul'` — explicit timezone (systemd ≥ v252)
- `ARGS=-e krss_extra_path=/opt/node/bin` — prepend a dir to the unit's PATH (e.g. so `wrangler` is found)
- `ARGS=--check` — dry run
