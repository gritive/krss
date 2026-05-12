# krss

krss scrapes Korean government announcement pages (K-Startup, TIPS, etc.) and
produces standard RSS feeds that are uploaded to a Cloudflare R2 bucket. It is
designed to run unattended on a daily schedule via systemd.

## Build

```sh
make build          # -> bin/krss (host platform)
make build-linux    # -> bin/krss-linux-amd64 (override DEPLOY_GOARCH=arm64 for ARM)
make test           # go test ./...
```

`make install` (optional) places `krss`, `krss-publish` (= `scripts/publish.sh`), and
`krss-run` (= `scripts/run.sh`) in `$(PREFIX)/bin` (default `/usr/local/bin`). For the
ansible-based deploy below you don't need `make install`.

## Configuration

The live config is `config.yaml` in the repo root (tracked in git — `make run`,
`make deploy`, and the systemd unit all use it). `config.example.yaml` is a
heavily-commented reference. After editing `config.yaml`:

```sh
krss validate --config config.yaml          # parse + validate
krss validate --live --config config.yaml   # also fetch each source, report counts
```

For a deploy host, set `output_dir:`/`state_dir:` to paths under your
`$KRSS_DEPLOY_PATH` (e.g. `$KRSS_DEPLOY_PATH/feeds`, `$KRSS_DEPLOY_PATH/state`).

### Schema overview

```yaml
output_dir: /var/lib/krss/feeds   # where .xml files are written
state_dir:  /var/lib/krss/state   # per-source first-seen JSON state

sources:
  - name: my-source   # becomes <name>.xml in output_dir
    type: html_list   # or: composite
    feed:
      title: "Feed title"
      link:  "https://example.com"
      description: "Feed description"

    # html_list fields (inline for html_list; under member_defaults for composite):
    url:         "https://example.com/list"
    row:         "tbody > tr"         # CSS selector matching one row per item
    title:       "td.title a"         # selector for the item title
    date:        "td.date"            # selector for the date text (optional)
    date_format: "2006-01-02"         # Go layout — required when date: is set
    link:        "td.title a"         # bare string: {selector, attr: href}
    # — or as a mapping with extract/template for JS-encoded links:
    # link:
    #   selector: "a"
    #   extract:  "view\\((\\d+)\\)"
    #   template: "https://example.com/view?id={1}"
    max_pages: 1    # pages to scrape per run (default 1; see Known Limitations)
    min_items: 1    # 0 rows → error, not silent empty feed (default 1)
```

**`html_list`** scrapes a single paginated listing page.

**`composite`** merges items from multiple URLs into one feed (deduplicates by
GUID). Put shared fetch-spec fields under `member_defaults:`; each `members:`
entry only needs a `url:` to override.

**`date_format`** uses Go's reference time layout (`2006-01-02`, `2006.01.02`,
`2006/01/02`, etc.). It is required whenever `date:` is set.

**`max_pages`** defaults to 1 (page-1-only). See [Known Limitations](#known-limitations).

**`min_items`** defaults to 1. Zero rows scraped is treated as breakage (selector
drift, site down) rather than a valid empty feed.

**`link:` bare string** is shorthand for `{selector: "...", attr: href}` and
works well for standard anchor tags. Use the mapping form with `extract:`/
`template:` when the URL is embedded in a JavaScript call or other attribute.

Run `krss validate --live --config config.yaml` to verify selectors against
the live page after editing.

## Uploading feeds to R2

`krss run` only writes local XML files. `krss-publish` (a thin `wrangler`
wrapper) uploads them:

```sh
# Manual upload
krss-publish /var/lib/krss/feeds my-r2-bucket

# Or use krss-run which does both
KRSS_OUTPUT_DIR=/var/lib/krss/feeds KRSS_BUCKET=my-r2-bucket krss-run
```

**Prerequisites:**

- `wrangler` installed (`npm install -g wrangler` or via a package manager)
- Authenticated via `wrangler login` or by setting `CLOUDFLARE_API_TOKEN`
- An R2 bucket created in your Cloudflare account
- To make feeds publicly readable, configure a public bucket URL or a custom
  domain in the Cloudflare dashboard

Subscribe to `https://<your-r2-domain>/<source-name>.xml` in your RSS reader.

## Commands

```
krss run [--source NAME...] [--config PATH]
    Scrape all (or named) sources, write .xml feeds, update state.
    Exits non-zero if any source failed; feed files for succeeded sources
    are still written.

krss list [--config PATH]
    List configured sources and their URLs.

krss validate [--live] [--config PATH]
    Parse and validate config. With --live, also fetches each source.

krss version
    Print the build version.
```

The global `--config` flag defaults to `config.yaml` in the current directory.

## Deploying

### With ansible (recommended)

`make deploy` cross-compiles for Linux and runs [`deploy/playbook.yml`](deploy/),
which copies the binary, `run.sh`/`publish.sh`, and your `config.yaml` into
`$KRSS_DEPLOY_PATH` on the host and installs a systemd timer (templated from
[`deploy/templates/`](deploy/templates/)) that runs `run.sh` daily.

```sh
export KRSS_DEPLOY_HOST=server.example.com
export KRSS_DEPLOY_USER=deploy
export KRSS_DEPLOY_PATH=/srv/krss
export KRSS_BUCKET=my-r2-bucket
export CLOUDFLARE_API_TOKEN=...      # optional; else rely on `wrangler login` on the host
make deploy
```

The deployed service uses `$KRSS_DEPLOY_PATH/config.yaml` as its config and
writes feeds/state under the paths set in that file (the repo's `config.yaml`
is copied to the host — adjust its `output_dir:`/`state_dir:` for the deploy path).
The systemd-install step needs root on the target (`become`); pass
`ARGS=--ask-become-pass` if needed, or `ARGS=-e krss_install_systemd=false` to
skip it and wire the schedule yourself. See [`deploy/README.md`](deploy/README.md).

### Manual (make install + systemd)

Alternatively: `sudo make install`, copy a config to `/etc/krss/config.yaml`,
and use the static units in [`systemd/`](systemd/). See [`systemd/README.md`](systemd/README.md).

## Architecture

```
main.go           entry point; injects version via SetVersion
cmd/              cobra subcommands: run, list, validate, version
internal/
  config/         YAML parsing, validation, defaults
  model/          Item and FeedMeta types
  source/         HTMLListSource (scraping), CompositeSource (merge+dedup)
  feed/           RSS XML generation (gorilla/feeds)
  store/          per-source JSON state (first-seen GUID→timestamp map)
scripts/
  publish.sh      wrangler r2 object put loop  (installed as krss-publish)
  run.sh          krss run + publish, always publishes, propagates exit code  (krss-run)
systemd/          static service + timer units (for the `make install` path)
deploy/           ansible playbook + templated units (for `make deploy`)
```

## Known Limitations

- **Page-1-only by default.** `max_pages: 1` means only the first page of a
  listing is scraped each run. On a day when a site publishes more
  announcements than fit on one page, items on pages 2+ will be missed. Bump
  `max_pages` per source if this is a concern, but note that scraping many
  pages increases runtime and server load.
- Selectors are fragile: a site redesign can silently break a source.
  Run `krss validate --live` after any site layout change.
