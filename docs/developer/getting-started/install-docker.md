---
title: Install with Docker
description: Run Pursae with docker compose in a couple of minutes, on SQLite in one container or with PostgreSQL.
weight: 20
section: getting-started
---

You need **Docker** (Docker Desktop on macOS/Windows, Docker Engine with Compose v2 on Linux) and
**git**.

## One container with SQLite (beta)

The shortest way to a running site: one container, the database in a SQLite file, no database server
and nothing to configure first.

```bash
git clone https://github.com/pursae/pursae.git
cd pursae
docker compose -f docker-compose.sqlite.yml up -d --build
docker compose -f docker-compose.sqlite.yml logs pursae | grep install   # the install link
```

The site is published on `127.0.0.1:8088`. The log prints the install link with the container's own
address, `http://localhost:8080/wp-admin/install?token=…`; open it on port 8088 instead
(`http://localhost:8088/wp-admin/install?token=…`). On a server, open the same path on the site's own address, behind your TLS proxy: without
`PURSAE_SITE_URL` the installer keeps the address it is opened at as the site's address (the proxy must
pass the `Host` header and `X-Forwarded-Proto`, see [reverse proxy and TLS](../operations/reverse-proxy-and-tls.md)).
Optional settings (`PURSAE_SITE_URL`, mail, `PURSAE_PORT` …) go in `.env` (template: `.env.example`).

Everything the site keeps is in one volume, `data`, mounted at `/data`: the database (`/data/site.db`),
uploads, plugins, themes, backups and the binary Dashboard › Updates installs. SQLite runs one
`pursae serve` per database file, so run a single container. Without compose, the same is:

```bash
docker build -t pursae:local -f docker/Dockerfile .
docker run -d --name pursae -p 127.0.0.1:8088:8080 -v pursae-data:/data \
  -e DATABASE_URL=sqlite:///data/site.db --restart unless-stopped pursae:local
docker logs pursae 2>&1 | grep install
```

Mount a named volume (or a directory owned by uid 10001) at `/data` itself, not only its subdirectories:
the database file and `database.url` live directly in `/data`. Without `DATABASE_URL` the first start
opens the [database setup screen](../operations/configuration.md#sqlite-beta) instead, which offers
`/data/site.db` too. For more traffic or several instances, use PostgreSQL (below);
[database conversion](../operations/database-convert.md) moves a site between the two.

## On a server

The production build talks to `https://hub.pursae.com`, so core updates are one click in
Dashboard › Updates. Settings go in `docker/.env` (git-ignored):

```bash
git clone https://github.com/pursae/pursae.git
cd pursae
cp docker/.env.example docker/.env   # set PURSAE_DB_PASSWORD, PURSAE_SITE_URL (https://…), PURSAE_SMTP_*, PURSAE_MAIL_FROM
make prod-up                         # site on 127.0.0.1:8088; point Caddy or nginx at it
```

Without `make`:
`docker compose --env-file docker/.env -f docker/compose.yaml -f docker/compose.prod.yaml up -d --build`.
`make prod-logs` follows the log, `make prod-down` stops the stack (data is kept). Put a TLS proxy in
front ([reverse proxy and TLS](../operations/reverse-proxy-and-tls.md)), then open the install link
the server printed (`make prod-logs`: `https://…/wp-admin/install?token=…`) and finish the installer.
The setup token keeps strangers out of it; set your own with `PURSAE_SETUP_TOKEN` in `docker/.env`.
What the production file changes: [Docker](../operations/docker.md#production-changes).

## On your machine

```bash
git clone https://github.com/pursae/pursae.git
cd pursae
make docker-up
```

Without `make`, run the same thing directly:

```bash
docker compose -f docker/compose.yaml up -d --build
```

This is the **development build**: it does not talk to `hub.pursae.com` (no core updates; it looks
for a local Pursae Manager instead), uses the test database password `wpgo` and trusts the demo
plugin signing key. Use it to try Pursae, not to run a site.

The first build downloads Go modules and compiles the binary, so it takes a minute or two. When
it finishes, open the install link from `docker compose -f docker/compose.yaml logs wpgo`
(`http://localhost:8088/wp-admin/install?token=…`) — you land on the installer
([Your first site](first-site.md)).

| Service | What it is | Host port |
|---------|------------|-----------|
| `wpgo` | the Pursae server | `8088` (production: `127.0.0.1:8088`) |
| `db` | PostgreSQL 17 | `127.0.0.1:5432` (production: not published) |

## Another port or address

The site URL is written into the settings at install time. Without `PURSAE_SITE_URL` it is the address
you open the installer at; to choose it yourself, set it **before** the first run:

```bash
PURSAE_PORT=9000 PURSAE_SITE_URL=http://localhost:9000 make docker-up
```

To reach the site from another device on your network use your machine's LAN address:

```bash
PURSAE_SITE_URL=http://192.168.1.50:8088 make docker-up
```

If you already installed with the wrong URL, change it under Settings › General or start over
(see [Troubleshooting](../operations/troubleshooting.md)).

## Volumes

Compose keeps state in named volumes, so `docker compose down` does not lose anything:

| Volume | Mounted at | Contains |
|--------|------------|----------|
| `pgdata` | `/var/lib/postgresql/data` | the database |
| `bin` | `/data/bin` | the running binary; Dashboard › Updates replaces it |
| `uploads` | `/data/uploads` | media library files |
| `plugins` | `/data/plugins` | installed plugin packages |
| `themes` | `/data/themes` | theme packages and files edited in the Theme File Editor |
| `pagecache` | `/data/wpgo-cache` | Pursae Cache disk copy |
| `languages` | `/data/languages` | downloaded language packs |
| `backups` | `/data/backups` | Tools › Backups archives |
| `mail` | `/data/mail` | `.eml` files of messages sent without SMTP |

## Everyday commands

```bash
make docker-up            # development: build and start in the background
make docker-down          # stop; data is kept
make prod-up              # production: the same with docker/compose.prod.yaml and docker/.env
make prod-down
make prod-logs
docker compose -f docker/compose.yaml logs -f wpgo
docker compose -f docker/compose.yaml restart wpgo
```

The compose file builds a development (`devhub`) binary, publishes the site on 127.0.0.1 only
(`PURSAE_BIND=0.0.0.0` opens it to the network) and trusts no proxy's `X-Forwarded-For`. To install the
bundled example plugins, start it with `PURSAE_TRUST_DEV_KEY=1` (the demo key's private half is public, so it is
off by default); production binaries ignore that variable. That is for development only: `make prod-up` adds `docker/compose.prod.yaml`, which turns it off — see
[Docker](../operations/docker.md#production-changes), the [security](../operations/security.md) page and the
full [configuration reference](../operations/configuration.md).
