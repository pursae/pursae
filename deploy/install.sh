#!/usr/bin/env bash
# Pursae installer for a Linux server (Debian, Ubuntu, Fedora, Rocky … with systemd).
#
#   curl -fsSL https://raw.githubusercontent.com/pursae/pursae/main/deploy/install.sh | sudo bash
#   curl -fsSL https://raw.githubusercontent.com/pursae/pursae/main/deploy/install.sh | sudo bash -s -- --domain example.com
#
# It does what docs/developer/getting-started/install-binary.md describes, in one go:
#   - downloads the release binary for this machine from GitHub and checks it against SHA256SUMS;
#   - creates the `pursae` user, /opt/pursae/bin (the binary; Dashboard › Updates replaces it) and
#     /var/lib/pursae (the site's data: the SQLite database, uploads, plugins, themes, backups …);
#   - writes /etc/pursae/pursae.env once (an existing file is kept as it is);
#   - installs the hardened systemd unit of that release and starts the service;
#   - with --domain: installs Caddy (on apt-based systems) as the TLS proxy, so the site gets a
#     Let's Encrypt certificate and is served on https://<domain>;
#   - prints the install link with the setup token.
#
# Options:
#   --domain NAME        serve the site on https://NAME through Caddy (DNS must already point here)
#   --email ADDRESS      e-mail for Let's Encrypt notices (optional, with --domain)
#   --database-url URL   PostgreSQL instead of SQLite, e.g. postgres://user:pass@host:5432/db?sslmode=require
#   --version X.Y.Z      install this release (default: the latest)
#   --port N             port Pursae listens on (default 8080; on 127.0.0.1 with --domain, else on all addresses)
#   --no-start           install everything but do not enable or start the service
#   -h, --help           this text
#
# Running it again upgrades the binary to the requested release and keeps the settings and data. The
# port stays the one in the existing environment file (Caddy is pointed at it); a --domain added later
# moves Pursae to 127.0.0.1 behind Caddy and sets PURSAE_SITE_URL if the file has none.

set -euo pipefail

REPO="pursae/pursae"
DOMAIN=""
EMAIL=""
DATABASE_URL_OPT=""
VERSION=""
PORT="8080"
PORT_SET=0
START=1

say() { printf '\033[1m==> %s\033[0m\n' "$*"; }
warn() { printf '\033[33mwarning:\033[0m %s\n' "$*" >&2; }
die() { printf '\033[31merror:\033[0m %s\n' "$*" >&2; exit 1; }
usage() {
	cat <<'USAGE'
Pursae installer for a Linux server with systemd.

  curl -fsSL https://raw.githubusercontent.com/pursae/pursae/main/deploy/install.sh | sudo bash -s -- [options]

  --domain NAME        serve the site on https://NAME through Caddy (DNS must already point here)
  --email ADDRESS      e-mail for Let's Encrypt notices (optional, with --domain)
  --database-url URL   PostgreSQL instead of SQLite (postgres://user:pass@host:5432/db?sslmode=require)
  --version X.Y.Z      install this release (default: the latest)
  --port N             port Pursae listens on (default 8080)
  --no-start           install everything but do not enable or start the service

Running it again upgrades the binary and keeps the settings and data.
USAGE
}

while [ $# -gt 0 ]; do
	case "$1" in
	--domain) DOMAIN="${2:-}"; shift 2 ;;
	--email) EMAIL="${2:-}"; shift 2 ;;
	--database-url) DATABASE_URL_OPT="${2:-}"; shift 2 ;;
	--version) VERSION="${2#v}"; shift 2 ;;
	--port) PORT="${2:-}"; PORT_SET=1; shift 2 ;;
	--no-start) START=0; shift ;;
	-h | --help) usage; exit 0 ;;
	*) die "unknown option: $1 (see --help)" ;;
	esac
done

# ─── Checks ──────────────────────────────────────────────────────────────────────────────────────

[ "$(id -u)" -eq 0 ] || die "run as root (curl … | sudo bash)"
[ "$(uname -s)" = "Linux" ] || die "this installer is for Linux; see install-binary.md for other systems"
case "$(uname -m)" in
x86_64 | amd64) ARCH=amd64 ;;
aarch64 | arm64) ARCH=arm64 ;;
*) die "no Pursae release for $(uname -m) (amd64 and arm64 only)" ;;
esac
case "$PORT" in '' | *[!0-9]*) die "--port must be a number" ;; esac
if [ -n "$DOMAIN" ]; then
	case "$DOMAIN" in
	*[!A-Za-z0-9.-]* | .* | *. | "") die "--domain must be a host name like example.com (no scheme, path or port)" ;;
	esac
	DOMAIN=$(printf '%s' "$DOMAIN" | tr 'A-Z' 'a-z')
fi
case "$EMAIL" in *[[:space:]]*) die "--email must not contain spaces" ;; esac
if [ -n "$DATABASE_URL_OPT" ]; then
	case "$DATABASE_URL_OPT" in
	postgres://* | postgresql://* | sqlite://*) ;;
	*) die "--database-url must start with postgres://, postgresql:// or sqlite://" ;;
	esac
	case "$DATABASE_URL_OPT" in *[[:space:]]*) die "--database-url must not contain spaces" ;; esac
fi
for cmd in curl tar sha256sum install; do
	command -v "$cmd" >/dev/null 2>&1 || die "$cmd is required (install it with your package manager)"
done
if [ "$START" -eq 1 ] && ! command -v systemctl >/dev/null 2>&1; then
	die "systemd is required to run the service (or use --no-start and your own supervisor)"
fi

# ─── Download and verify ─────────────────────────────────────────────────────────────────────────

if [ -z "$VERSION" ]; then
	latest=$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/$REPO/releases/latest") ||
		die "could not reach github.com to find the latest release"
	VERSION="${latest##*/v}"
	case "$VERSION" in '' | */*) die "could not read the latest release from $latest" ;; esac
fi
case "$VERSION" in *[!0-9A-Za-z.-]*) die "--version must look like 0.6.8" ;; esac

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
base="https://github.com/$REPO/releases/download/v$VERSION"
asset="pursae-linux-$ARCH"

say "Downloading Pursae $VERSION ($ARCH)"
curl -fsSL -o "$work/$asset.tar.gz" "$base/$asset.tar.gz" || die "download failed: $base/$asset.tar.gz"
curl -fsSL -o "$work/SHA256SUMS" "$base/SHA256SUMS" || die "download failed: $base/SHA256SUMS"
(cd "$work" && grep " $asset.tar.gz\$" SHA256SUMS | sha256sum --check --quiet) ||
	die "checksum mismatch for $asset.tar.gz"
tar -xzf "$work/$asset.tar.gz" -C "$work"
want=$(grep " $asset\$" "$work/SHA256SUMS" | cut -d' ' -f1)
echo "$want  $work/$asset/pursae" | sha256sum --check --quiet || die "checksum mismatch for the extracted binary"
"$work/$asset/pursae" version >/dev/null || die "the downloaded binary does not run on this machine"

# ─── User, directories, binary ───────────────────────────────────────────────────────────────────

say "Installing to /opt/pursae and /var/lib/pursae"
if ! id pursae >/dev/null 2>&1; then
	nologin=$(command -v nologin || echo /usr/sbin/nologin)
	useradd --system --home-dir /var/lib/pursae --shell "$nologin" pursae
fi
install -d -o pursae -g pursae -m 0755 /opt/pursae /opt/pursae/bin
install -d -o pursae -g pursae -m 0750 /var/lib/pursae
# Copy next to the old binary, then rename over it: a running service keeps its file.
install -o pursae -g pursae -m 0755 "$work/$asset/pursae" /opt/pursae/bin/.pursae.new
mv -f /opt/pursae/bin/.pursae.new /opt/pursae/bin/pursae
ln -sf /opt/pursae/bin/pursae /usr/local/bin/pursae
install -d -m 0755 /usr/share/doc/pursae
cp -r "$work/$asset/LICENSE" "$work/$asset/NOTICE" "$work/$asset/LICENSES" /usr/share/doc/pursae/

# ─── Environment file (written once) ─────────────────────────────────────────────────────────────

env_file=/etc/pursae/pursae.env
install -d -m 0755 /etc/pursae
if [ -f "$env_file" ]; then
	say "Keeping the existing $env_file"
	# The service listens where the file says: Caddy must proxy to that port, not to --port's.
	cur_addr=$(sed -n 's/^[[:space:]]*PURSAE_ADDR=[[:space:]]*//p' "$env_file" | tail -n1 | tr -d '"'"'"' \r')
	cur_port="${cur_addr##*:}"
	case "$cur_port" in '' | *[!0-9]*) cur_port=8080 ;; esac
	if [ "$PORT_SET" -eq 1 ] && [ "$PORT" != "$cur_port" ]; then
		warn "--port $PORT is ignored: $env_file keeps PURSAE_ADDR=${cur_addr:-:8080}. Change it there and run this again to move the port."
	fi
	PORT="$cur_port"
	if [ -n "$DOMAIN" ]; then
		changed=""
		# Behind Caddy the plain-HTTP port must not stay open on every address.
		case "${cur_addr:-:8080}" in
		:* | 0.0.0.0:* | "[::]:"*)
			changed="PURSAE_ADDR=127.0.0.1:$PORT"
			;;
		esac
		if ! grep -q '^[[:space:]]*PURSAE_SITE_URL=' "$env_file"; then
			changed="$changed${changed:+ and }PURSAE_SITE_URL=https://$DOMAIN"
		fi
		if [ -n "$changed" ]; then
			say "Serving on https://$DOMAIN: setting $changed in $env_file (the old file is $env_file.bak)"
			cp -p "$env_file" "$env_file.bak"
			cp -p "$env_file" "$work/pursae.env"
			if grep -q '^[[:space:]]*PURSAE_ADDR=' "$work/pursae.env"; then
				case "$changed" in PURSAE_ADDR=*)
					sed -i "s|^[[:space:]]*PURSAE_ADDR=.*|PURSAE_ADDR=127.0.0.1:$PORT|" "$work/pursae.env" ;;
				esac
			else
				echo "PURSAE_ADDR=127.0.0.1:$PORT" >>"$work/pursae.env"
			fi
			if ! grep -q '^[[:space:]]*PURSAE_SITE_URL=' "$work/pursae.env"; then
				echo "PURSAE_SITE_URL=https://$DOMAIN" >>"$work/pursae.env"
			fi
			install -m 0640 -o root -g pursae "$work/pursae.env" "$env_file"
		fi
	fi
else
	say "Writing $env_file"
	secret=$(head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n')
	if [ -n "$DOMAIN" ]; then
		addr="127.0.0.1:$PORT"
	else
		addr=":$PORT"
	fi
	{
		echo "# Pursae settings (docs/developer/operations/configuration.md). Restart after a change:"
		echo "#   systemctl restart pursae"
		echo "DATABASE_URL=${DATABASE_URL_OPT:-sqlite:///var/lib/pursae/site.db}"
		echo "PURSAE_ADDR=$addr"
		echo "PURSAE_UPLOADS_DIR=/var/lib/pursae/uploads"
		echo "PURSAE_SECRET=$secret"
		if [ -n "$DOMAIN" ]; then
			echo "PURSAE_SITE_URL=https://$DOMAIN"
		else
			echo "# Without PURSAE_SITE_URL the installer keeps the address you open it at."
			echo "# PURSAE_SITE_URL=https://example.com"
		fi
		echo "# Outgoing mail (password resets, notifications); without it messages become .eml files."
		echo "# PURSAE_SMTP_HOST=smtp.example.com"
		echo "# PURSAE_SMTP_USER="
		echo "# PURSAE_SMTP_PASS="
		echo "# PURSAE_MAIL_FROM=site@example.com"
	} >"$work/pursae.env"
	install -m 0640 -o root -g pursae "$work/pursae.env" "$env_file"
fi

# ─── systemd unit ────────────────────────────────────────────────────────────────────────────────

if command -v systemctl >/dev/null 2>&1; then
	say "Installing the systemd unit"
	curl -fsSL -o "$work/pursae.service" "https://raw.githubusercontent.com/$REPO/v$VERSION/deploy/systemd/pursae.service" ||
		die "could not download deploy/systemd/pursae.service of v$VERSION"
	install -m 0644 "$work/pursae.service" /etc/systemd/system/pursae.service
	systemctl daemon-reload
fi

# ─── Caddy (with --domain) ───────────────────────────────────────────────────────────────────────

caddy_block() {
	echo "# Pursae (written by deploy/install.sh)"
	if [ -n "$EMAIL" ]; then
		printf '{\n\temail %s\n}\n\n' "$EMAIL"
	fi
	printf '%s {\n\tencode zstd gzip\n\treverse_proxy 127.0.0.1:%s\n}\n' "$DOMAIN" "$PORT"
}

if [ -n "$DOMAIN" ]; then
	if ! command -v caddy >/dev/null 2>&1; then
		if command -v apt-get >/dev/null 2>&1; then
			say "Installing Caddy (official apt repository)"
			export DEBIAN_FRONTEND=noninteractive
			apt-get update -qq
			apt-get install -y -qq debian-keyring debian-archive-keyring apt-transport-https gnupg >/dev/null
			curl -fsSL https://dl.cloudsmith.io/public/caddy/stable/gpg.key |
				gpg --dearmor --yes -o /usr/share/keyrings/caddy-stable-archive-keyring.gpg
			curl -fsSL https://dl.cloudsmith.io/public/caddy/stable/debian.deb.txt \
				>/etc/apt/sources.list.d/caddy-stable.list
			chmod o+r /usr/share/keyrings/caddy-stable-archive-keyring.gpg /etc/apt/sources.list.d/caddy-stable.list
			apt-get update -qq
			apt-get install -y -qq caddy >/dev/null
		else
			warn "Caddy is not installed and this is not an apt-based system: install Caddy (https://caddyserver.com/docs/install), then put this in /etc/caddy/Caddyfile:"
			caddy_block >&2
		fi
	fi
	if command -v caddy >/dev/null 2>&1; then
		cf=/etc/caddy/Caddyfile
		if [ ! -f "$cf" ] || grep -q "written by deploy/install.sh" "$cf" ||
			grep -q "The Caddyfile is an easy way to configure your Caddy web server" "$cf"; then
			say "Configuring Caddy for https://$DOMAIN"
			[ -f "$cf" ] && cp "$cf" "$cf.bak"
			install -d -m 0755 /etc/caddy
			caddy_block >"$cf"
			if [ "$START" -eq 1 ]; then
				systemctl enable caddy >/dev/null 2>&1 || true
				systemctl reload caddy 2>/dev/null || systemctl restart caddy
			fi
		else
			warn "$cf has your own configuration; add this site block to it and reload Caddy:"
			caddy_block >&2
		fi
	fi
fi

# ─── Start ───────────────────────────────────────────────────────────────────────────────────────

if [ "$START" -eq 0 ]; then
	say "Installed Pursae $VERSION (not started: --no-start). Start it with: systemctl enable --now pursae"
	exit 0
fi

say "Starting Pursae"
systemctl enable pursae >/dev/null 2>&1
systemctl restart pursae
ok=0
for _ in $(seq 1 60); do
	if systemd-run --pipe --wait --quiet -p User=pursae -p EnvironmentFile="$env_file" \
		/opt/pursae/bin/pursae healthcheck >/dev/null 2>&1; then
		ok=1
		break
	fi
	sleep 2
done
[ "$ok" -eq 1 ] || die "Pursae did not answer within two minutes; see: journalctl -u pursae -n 50"

as_pursae() { systemd-run --pipe --wait --quiet -p User=pursae -p EnvironmentFile="$env_file" /opt/pursae/bin/pursae "$@"; }
if [ -z "$(as_pursae option get siteurl 2>/dev/null || true)" ]; then
	link=$(as_pursae setup-token 2>/dev/null | head -n1 || true)
	echo
	say "Pursae $VERSION is running. Finish the installation in your browser:"
	if [ -n "$DOMAIN" ]; then
		echo "    $link"
	else
		here="http://<server-address>:$PORT"
		echo "    $(printf '%s' "$link" | sed "s|^http://localhost\(:[0-9]*\)\{0,1\}|$here|")"
		echo "  (open it on the address visitors will use: the installer keeps it as the site's address)"
	fi
	echo "  A new link: sudo systemd-run --pipe --wait --quiet -p User=pursae -p EnvironmentFile=$env_file /opt/pursae/bin/pursae setup-token"
else
	say "Pursae $VERSION is running (already installed)."
	# The address is stored once, by the installer. With --domain it moves to the domain: links in e-mails,
	# feeds and sitemaps come from it.
	if [ -n "$DOMAIN" ]; then
		new="https://$DOMAIN"
		for key in siteurl home; do
			old=$(as_pursae option get "$key" 2>/dev/null || true)
			[ "${old%/}" = "$new" ] && continue
			case "$old" in https://*) # another domain with TLS (www, a second name): the owner's choice
				warn "the site's address ($key) is $old, not $new: change it under Settings > General if visitors should use $new"
				continue
				;;
			esac
			if as_pursae option update "$key" "$new" >/dev/null; then
				say "The site's address ($key) was ${old:-empty}; it is $new now"
			else
				warn "could not change the site's address ($key) from $old to $new: do it under Settings > General"
			fi
		done
		echo "  Addresses inside posts stay as written; 'pursae search-replace <old address> $new' changes them too."
	fi
fi
echo "  Settings: $env_file · Data: /var/lib/pursae · Logs: journalctl -u pursae -f"
