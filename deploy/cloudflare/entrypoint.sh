#!/bin/sh
# Starts Pursae in a Cloudflare container. The disk is empty at every start, so everything that must
# last is in R2 (one bucket, two prefixes):
#   db/     the SQLite database, replicated continuously by Litestream and restored here at start;
#   media/  uploads, through Pursae CDN (PURSAE_CDN_SETTINGS below, served back by the site itself).
# With DATABASE_URL set (a PostgreSQL server, e.g. Neon) the database is there and Litestream is not used.
set -eu

need() {
	for v in "$@"; do
		eval "val=\${$v:-}"
		if [ -z "$val" ]; then
			echo "pursae-cloudflare: $v is not set (npx wrangler secret put $v)" >&2
			exit 1
		fi
	done
}
need R2_BUCKET R2_ACCESS_KEY_ID R2_SECRET_ACCESS_KEY
# R2_ENDPOINT: the bucket's S3 endpoint; by default the account's (R2_ACCOUNT_ID). A bucket in a
# jurisdiction has its own (https://<ACCOUNT_ID>.eu.r2.cloudflarestorage.com).
if [ -z "${R2_ENDPOINT:-}" ]; then
	need R2_ACCOUNT_ID
	R2_ENDPOINT="https://$R2_ACCOUNT_ID.r2.cloudflarestorage.com"
fi
export R2_ENDPOINT

# json_str quotes a value for the JSON below.
json_str() { printf '"%s"' "$(printf '%s' "$1" | sed 's/\\/\\\\/g; s/"/\\"/g')"; }

if [ -z "${PURSAE_CDN_SETTINGS:-}" ]; then
	PURSAE_CDN_SETTINGS=$(printf '{"active":true,"provider":"r2","endpoint":%s,"region":"auto","bucket":%s,"access-key-id":%s,"secret-access-key":%s,"use-path-style":true,"object-prefix":%s,"copy-to-s3":true,"remove-local-file":true,"local-delivery":"proxy"}' \
		"$(json_str "$R2_ENDPOINT")" "$(json_str "$R2_BUCKET")" \
		"$(json_str "$R2_ACCESS_KEY_ID")" "$(json_str "$R2_SECRET_ACCESS_KEY")" "$(json_str "${PURSAE_R2_MEDIA_PREFIX:-media/}")")
	export PURSAE_CDN_SETTINGS
fi

pursae=/usr/local/lib/pursae/wpgo
if [ -n "${DATABASE_URL:-}" ]; then
	exec "$pursae" launch serve
fi

export DATABASE_URL=sqlite:///data/site.db PURSAE_R2_DB_PATH="${PURSAE_R2_DB_PATH:-db/site.db}"
litestream restore -if-db-not-exists -if-replica-exists /data/site.db
# Litestream runs Pursae as its child, passes SIGTERM on and syncs the last writes before it exits.
exec litestream replicate -exec "$pursae launch serve"
