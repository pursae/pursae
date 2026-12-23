---
title: Deploy to a server or platform
description: One command on a Linux server, or a ready-made configuration for Render, Railway, Fly.io, DigitalOcean, Vercel and Cloudflare.
weight: 35
section: getting-started
---

Pursae is one long-running server process that keeps the site's files (uploads, installed plugins
and themes, backups) on disk. It runs anywhere that keeps a disk across restarts: a Linux server, or a
platform with persistent volumes. Each option below ends at the same place: the install link with
the setup token, then the [installer](first-site.md).

| Where | Database | Effort | Notes |
|---|---|---|---|
| [Linux server (VPS)](#linux-server-vps) | SQLite or PostgreSQL | one command | HTTPS through Caddy with `--domain` |
| [Docker](install-docker.md) | SQLite or PostgreSQL | one command | any machine with Docker |
| [Render](#render) | SQLite on a disk | one button | needs a paid instance type (disks) |
| [Railway](#railway) | SQLite on a volume | a few clicks | |
| [Fly.io](#flyio) | SQLite on a volume | `fly launch` | |
| [DigitalOcean](#digitalocean) | SQLite or PostgreSQL | a droplet + one command | |
| [Vercel](#vercel-experimental) | Neon PostgreSQL | one button | experimental, see the limits |
| [Cloudflare](#cloudflare-experimental) | SQLite replicated to R2 | `npx wrangler deploy` | experimental, Workers Paid, see the limits |

Without `PURSAE_SITE_URL` the installer keeps the address you open it at as the site's address, so
open the install link on the address visitors will use (Settings › General changes it later).

## Linux server (VPS)

On a fresh Debian, Ubuntu, Fedora or Rocky server with systemd (any provider: Hetzner, DigitalOcean,
Linode, Vultr, OVH, AWS …):

```bash
curl -fsSL https://raw.githubusercontent.com/pursae/pursae/main/deploy/install.sh | sudo bash -s -- --domain example.com
```

[`deploy/install.sh`](https://github.com/pursae/pursae/blob/main/deploy/install.sh) does the steps of
[install the binary](install-binary.md) in one go:

- downloads the latest release for the machine (amd64 or arm64) and checks it against `SHA256SUMS`;
- creates the `pursae` user, `/opt/pursae/bin` (the binary, which Dashboard › Updates replaces) and
  `/var/lib/pursae` (the data: the SQLite database `site.db`, uploads, plugins, themes, backups);
- writes `/etc/pursae/pursae.env` with a random `PURSAE_SECRET` (only when the file does not exist);
- installs the hardened systemd unit of that release and starts the service;
- with `--domain`: installs [Caddy](https://caddyserver.com) from its official apt repository and
  configures it as the TLS proxy, so the site is served on `https://example.com` with a Let's Encrypt
  certificate. Point the domain's DNS at the server first, and open ports 80 and 443;
- prints the install link.

| Option | Default | |
|---|---|---|
| `--domain NAME` | none | serve on `https://NAME` through Caddy; Pursae then listens on `127.0.0.1` only |
| `--email ADDRESS` | none | e-mail for Let's Encrypt notices |
| `--database-url URL` | `sqlite:///var/lib/pursae/site.db` | PostgreSQL instead, e.g. a managed database |
| `--version X.Y.Z` | the latest release | |
| `--port N` | `8080` | without `--domain` Pursae listens on all addresses on this port |
| `--no-start` | | install, but do not enable or start the service |

Without `--domain` the site answers on `http://<server address>:8080`; put your own TLS proxy in front
([reverse proxy and TLS](../operations/reverse-proxy-and-tls.md)) before real visitors arrive. On a
system without apt, install Caddy yourself: the script prints the `Caddyfile` block to use.

Running the script again upgrades the binary to the latest (or `--version`) release and keeps
`/etc/pursae/pursae.env` and the data. The port stays the one in that file (`--port` only applies to a first
install; Caddy is pointed at the file's port). A `--domain` given later moves `PURSAE_ADDR` to `127.0.0.1` behind
Caddy and adds `PURSAE_SITE_URL=https://<domain>` when the file has none; the previous file is kept as
`pursae.env.bak`. On an installed site it also moves the stored address (`siteurl` and `home`) from an `http://`
address to `https://<domain>`, so links in e-mails and feeds lead there; an address that already is `https://` is
left alone, with a warning. Addresses inside posts stay as written (`pursae search-replace`). Day to day:

```bash
journalctl -u pursae -f                       # the log
sudoedit /etc/pursae/pursae.env               # settings (mail: PURSAE_SMTP_*), then:
sudo systemctl restart pursae
sudo systemd-run --pipe --wait --quiet -p User=pursae -p EnvironmentFile=/etc/pursae/pursae.env \
  /opt/pursae/bin/pursae setup-token          # a new install link
```

Back up `/var/lib/pursae` (with SQLite the database is in it), or use the Backup Manager plugin (off by
default: activate it under Plugins) with a remote target ([backups](../operations/backups.md)).

## Render

[![Deploy to Render](https://render.com/images/deploy-to-render-button.svg)](https://render.com/deploy?repo=https://github.com/pursae/pursae)

The button creates the services in [`render.yaml`](https://github.com/pursae/pursae/blob/main/render.yaml):
one web service built from `docker/Dockerfile`, a 5 GB disk mounted at `/data`, and the database as a
SQLite file on it (`/data/site.db`).

1. Click the button, sign in to Render and confirm the Blueprint. The disk needs a paid instance type
   (the Blueprint uses `0.5c-512mb`, Render's smallest paid one); a service with a disk always runs as
   a single instance, which is what SQLite needs.
2. Wait for the first deploy (the image builds from source, a few minutes).
3. In the service's **Environment** tab, copy `PURSAE_SETUP_TOKEN` (generated for you), open
   `https://<service>.onrender.com/wp-admin/install` and enter it. The log shows the same install link.
4. For your own domain, add it under **Settings › Custom Domains**, then change the site address under
   Settings › General in Pursae.

Render disks are mounted owned by root, so the Blueprint builds the image with `PURSAE_USER=root` (Render
passes service variables to `docker build`): the container starts as root, hands `/data` to the image's
`wpgo` user and runs the server as `wpgo`. Render keeps daily snapshots of the disk; for off-site copies
activate the Backup Manager plugin and set up its remote storage. Updates: deploy the newer release (Manual Deploy) or update
from Dashboard › Updates.

## Railway

Railway needs a template made in a Railway account for a one-click button, so the steps are:

1. **New Project › Deploy from GitHub repo** and pick `pursae/pursae` (or your fork).
2. In the service's **Variables**, add:

   | Variable | Value |
   |---|---|
   | `RAILWAY_DOCKERFILE_PATH` | `docker/Dockerfile` |
   | `DATABASE_URL` | `sqlite:///data/site.db` |
   | `PURSAE_UPLOADS_DIR` | `/data/uploads` |
   | `RAILWAY_RUN_UID` | `0` (Railway volumes are owned by root: the container starts as root and runs the server as `wpgo`) |
   | `PURSAE_SETUP_TOKEN` | a long random value (`openssl rand -hex 24`) |

3. Right-click the service › **Attach Volume**, mount path `/data`.
4. **Settings › Networking › Generate Domain** (target port `8080`, or leave Railway's `PORT`: Pursae
   listens on it when `PURSAE_ADDR` is not set).
5. Open `https://<domain>/wp-admin/install` and enter the setup token.

A service with a volume runs as one replica and has a short downtime on redeploys. To offer a button for
your own fork, turn the project into a template (**Settings › Generate Template from Project**) and use
the template's `https://railway.com/new/template/<code>` link.

## Fly.io

[`fly.toml`](https://github.com/pursae/pursae/blob/main/fly.toml) describes one Machine with a volume at
`/data` and the database as a SQLite file on it. With [flyctl](https://fly.io/docs/flyctl/install/):

```bash
fly launch --from https://github.com/pursae/pursae --copy-config --ha=false --no-deploy   # pick a name and region
fly volumes create pursae_data --size 1      # in the region you picked
fly secrets set PURSAE_SETUP_TOKEN=$(openssl rand -hex 24)
fly deploy
fly logs | grep wp-admin/install             # or open https://<app>.fly.dev/wp-admin/install with the token
```

`--ha=false` keeps it at one Machine: a volume attaches to one Machine, and SQLite runs one server per
database file. The Machine keeps running (`auto_stop_machines = "off"`) so scheduled jobs (publishing,
mail, cleanup) run on time. Fly keeps daily volume snapshots for five days. Custom domain:
`fly certs add example.com`, then change the site address under Settings › General.

## DigitalOcean

App Platform has no persistent volumes (uploads and installed plugins would vanish on every deploy), so
use a Droplet:

1. Create a Droplet (Debian or Ubuntu, 1 GB RAM is enough to start). Under **Advanced Options › Add
   Initialization scripts (user data)** paste:

   ```bash
   #!/bin/bash
   curl -fsSL https://raw.githubusercontent.com/pursae/pursae/main/deploy/install.sh | bash -s -- --domain example.com
   ```

   (without a domain, drop `--domain example.com`: the site answers on `http://<droplet IP>:8080`).
2. Point the domain's A record at the Droplet, then read the install link:
   `ssh root@<droplet> journalctl -u pursae | grep wp-admin/install`, or print a new one as shown in
   [Linux server](#linux-server-vps).

For PostgreSQL, add a DigitalOcean Managed Database and pass its connection string with
`--database-url`.

## Vercel (experimental)

[![Deploy with Vercel](https://vercel.com/button)](https://vercel.com/new/clone?repository-url=https%3A%2F%2Fgithub.com%2Fpursae%2Fpursae&project-name=pursae&repository-name=pursae&env=PORT%2CPURSAE_SETUP_TOKEN&envDefaults=%7B%22PORT%22%3A%228080%22%7D&envDescription=PORT%3A%20keep%208080.%20PURSAE_SETUP_TOKEN%3A%20a%20long%20random%20value%20you%20choose%3B%20the%20installer%20asks%20for%20it.&envLink=https%3A%2F%2Fgithub.com%2Fpursae%2Fpursae%2Fblob%2Fmain%2Fdocs%2Fdeveloper%2Fgetting-started%2Fdeploy.md%23vercel-experimental&stores=%5B%7B%22type%22%3A%22blob%22%2C%22access%22%3A%22public%22%7D%2C%7B%22type%22%3A%22integration%22%2C%22integrationSlug%22%3A%22neon%22%2C%22productSlug%22%3A%22neon%22%2C%22protocol%22%3A%22storage%22%7D%5D)

The button clones the repository, adds a [Neon](https://neon.com) PostgreSQL database and a public
[Vercel Blob](https://vercel.com/docs/vercel-blob) store for media, and deploys
[`Dockerfile.vercel`](https://github.com/pursae/pursae/blob/main/Dockerfile.vercel) on Vercel's container
runtime: the published image `ghcr.io/pursae/pursae` with Vercel's limits taken into account. Enter a
setup token of your own when Vercel asks, open `https://<project>.vercel.app/wp-admin/install` and enter
it.

Vercel runs containers without a disk, starts several when traffic grows and stops them when idle. That
works for a content site, with these limits:

- **Media need object storage.** Only `/tmp` is writable, and it is gone when an instance stops. The
  button connects a public **Vercel Blob (Beta)** store, and Vercel sets `BLOB_STORE_ID` (a store connected
  with OIDC, Vercel's default since June 2026) or `BLOB_READ_WRITE_TOKEN` (older stores, or the box "Add a
  read-write token env var" ticked when connecting). While `PURSAE_CDN_SETTINGS` is not set and nothing is
  saved on Plugins › Pursae CDN, either is enough:
  Pursae CDN is on from the first upload, sends every upload to the store without keeping a local copy,
  and serves media from `https://<store>.public.blob.vercel-storage.com`. The settings stay yours to
  change on Plugins › Pursae CDN. For a project deployed without the store, create one under the
  project's Storage tab, connect it and redeploy. With OIDC, Pursae signs in with Vercel's short-lived OIDC
  token, which Vercel passes with each request: right after a cold start, background work (offloading
  older files) waits for the first visit. A private store needs
  `PURSAE_CDN_SETTINGS={"active":true,"provider":"vercel-blob","public-read":false,"remove-local-file":true}`
  (every file is then proxied through the site). An S3-compatible bucket (Cloudflare R2, AWS S3,
  Backblaze B2 …) works too, connected on Plugins › Pursae CDN or in `PURSAE_CDN_SETTINGS`.
- **Plugins and themes from the marketplace are downloaded again by each instance.** Every install
  records the package's version, where it came from and its checksum in the database. An instance that
  starts without the files fetches that same version from Pursae Manager and checks it (themes against the
  recorded SHA-256, plugins against their signature and the recorded digest): the active theme and the
  active plugins before the instance serves its first request, the other themes when Appearance › Themes
  is opened or one is activated. If Pursae Manager no longer has that version of a theme, its current
  version is installed and logged. The site never switches themes on its own: while a theme cannot be
  fetched, the Themes screen and the dashboard say why and visitors see the default theme until it is
  back. **Uploaded packages** (Upload Theme, Upload Plugin) cannot be fetched again; install from the
  marketplace instead. Built-in plugins (Commerce, SEO, Forum, Web Builder …) and bundled themes are in
  the binary and always work.
- **Requests are limited to 4.5 MB**, so larger uploads fail.
- **Scheduled jobs run only while an instance is up** (scheduled posts publish at the next visit).
- **Core updates come from the image**: Dashboard › Updates cannot replace the binary; redeploy to get a
  new release.

Pursae uses Neon's direct connection (`DATABASE_URL_UNPOOLED`, which the integration sets next to the
pooled `DATABASE_URL`): it needs `LISTEN` and session locks, which a transaction pool does not carry. For
a site with many media files or uploaded plugins and themes, prefer a platform with a disk above.

## Cloudflare (experimental)

[`deploy/cloudflare`](https://github.com/pursae/pursae/tree/main/deploy/cloudflare) runs Pursae on
[Cloudflare Containers](https://developers.cloudflare.com/containers/). It needs the Workers Paid plan,
one R2 bucket, and Docker on the machine you deploy from (Wrangler builds the image there).

How it works:

- A Worker sends every request to one Durable Object, which runs one Pursae container. Only one runs, because
  SQLite takes one writer.
- The container's disk is empty at every start, so the site lives in the R2 bucket:
  - **The database** is a SQLite file. [Litestream](https://litestream.io) replicates it to `db/` about once
    a second, and restores it before Pursae starts.
  - **Uploads** go to `media/` through [Pursae CDN](../../gocdn-features.md). The plugin is turned on with
    `PURSAE_CDN_SETTINGS` (`"active": true`), so no upload stays on the disk. The site serves the files
    itself, so the bucket stays private and needs no public URL.
- **Sleeping.** After `SLEEP_AFTER_MINUTES` (30 by default) without a request, the Worker stops the
  container. It sends SIGTERM first and waits up to 75 seconds for Pursae and Litestream to finish, so the
  last writes reach R2. A visit during that stop waits for it and starts a new container. The next visit
  starts it again: a cold start restores the database and answers in a few seconds.

### Deploy

1. Create an R2 bucket (R2 › Create bucket). Then create an R2 API token with **Object Read & Write** on
   that bucket and note its access key ID and secret. The account ID is on the R2 overview page.
2. Clone the repository and deploy from `deploy/cloudflare`:

   ```sh
   git clone https://github.com/pursae/pursae && cd pursae/deploy/cloudflare
   npm install
   cp .dev.vars.example .secrets.env   # fill in the five values; keep the file out of git
   npx wrangler deploy --secrets-file .secrets.env
   ```

   | Secret | Value |
   |---|---|
   | `PURSAE_SETUP_TOKEN` | a long random value you choose; the installer asks for it |
   | `R2_ACCOUNT_ID` | your Cloudflare account ID |
   | `R2_BUCKET` | the bucket's name |
   | `R2_ACCESS_KEY_ID`, `R2_SECRET_ACCESS_KEY` | the R2 API token's keys |

3. Open `https://pursae.<your-subdomain>.workers.dev/wp-admin/install`, enter the setup token and install.
   To use your own domain, add it under the Worker's **Settings › Domains & Routes** first, then install on
   it (the installer keeps the address it is opened at).

Optional settings:

- **`SLEEP_AFTER_MINUTES`** (1 to 360) and **`INSTANCE_TYPE`** (`basic` by default: 1/4 vCPU, 1 GiB;
  `standard-1` and up for more) are `vars` in `wrangler.jsonc`.
- **`R2_ENDPOINT`** is for a bucket in a jurisdiction (`https://<ACCOUNT_ID>.eu.r2.cloudflarestorage.com`).
- **`PURSAE_SITE_URL`**, and the `PURSAE_SMTP_*` and `PURSAE_MAIL_FROM` secrets, are passed on to the
  container.
- **PostgreSQL instead of SQLite.** Set a `DATABASE_URL` secret pointing at a server that keeps it, such as
  Neon's direct connection. Litestream is then not used; media still go to R2.

### Updates

`npx wrangler deploy` again builds the image from the newest `ghcr.io/pursae/pursae:latest`. The running
container is restarted on the new image at its next request. Dashboard › Updates cannot replace the binary.

### Limits

- **Marketplace plugins and themes do not persist**: they are lost at the next start. The built-in plugins
  (Commerce, SEO, Forum, Web Builder …) and bundled themes are in the image and work.
- **One instance.** The site does not scale out; pick a larger `INSTANCE_TYPE` for more traffic.
- **Scheduled jobs run only while the container is up.** Scheduled posts publish at the next visit, and
  a sleeping site sends no scheduled mail.
- **A hard crash can lose up to about a second of writes**: the ones Litestream had not yet sent. A stop by
  the Worker or for a new image sends SIGTERM first and loses nothing. Host maintenance also sends SIGTERM,
  but Cloudflare does not promise how long it waits.
- Uploads are limited by your Cloudflare plan's request body size (100 MB on Free and Pro).

To keep a disk and full control, run Pursae on one of the options above instead, with Cloudflare in front
of it as the CDN and TLS proxy ([reverse proxy and TLS](../operations/reverse-proxy-and-tls.md)).
