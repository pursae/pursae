#!/bin/sh
# Builds library/themes/<slug>/web-builder/site for library themes (crawl.mjs says how) and sets
# "web_builder_site" in their theme.json. Each theme gets a fresh SQLite site with the theme active
# and its demo content imported; posts get /<posts page>/<name>/ addresses so the site import can
# turn them into posts with a single template.
#
# usage: tools/themesite/build.sh <pursae binary> <slug>...   (from the repository root)
#        PORT (default 9150), KEEP=1 keeps the work folder.
set -eu
bin=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
shift
root=$(pwd)
lib=$root/library/themes
port=${PORT:-9150}
work=$(mktemp -d "${TMPDIR:-/tmp}/themesite.XXXXXX")
pid=
stop() { if [ -n "$pid" ]; then kill "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; pid=; fi; }
start() {
	"$bin" serve >>"$work/server.log" 2>&1 &
	pid=$!
	i=0
	until curl -sf "http://127.0.0.1:$port/healthz" >/dev/null; do
		i=$((i + 1))
		[ $i -lt 60 ] || { echo "server did not start" >&2; tail -20 "$work/server.log" >&2; exit 1; }
		sleep 0.5
	done
}
cleanup() { stop; [ "${KEEP:-}" = 1 ] || rm -rf "$work"; }
trap cleanup EXIT
trap 'exit 1' INT TERM

for slug in "$@"; do
	[ -f "$lib/$slug/theme.json" ] || { echo "$slug: no such library theme" >&2; exit 1; }
	echo "== $slug" >&2
	rm -rf "$work/site"
	mkdir -p "$work/site/uploads" "$work/site/themes"
	export DATABASE_URL="sqlite://$work/site/site.db" PURSAE_SITE_URL="http://127.0.0.1:$port" PURSAE_ADDR="127.0.0.1:$port" \
		PURSAE_UPLOADS_DIR="$work/site/uploads" PURSAE_THEMES_DIR="$work/site/themes" PURSAE_THEME_LIBRARY_DIR="$lib" \
		PURSAE_SECRET=$(openssl rand -hex 32)
	openssl rand -hex 18 >"$work/pw"
	"$bin" migrate >/dev/null
	"$bin" core install --url="$PURSAE_SITE_URL" --title="$(sed -n 's/^  "name": "\(.*\)",$/\1/p' "$lib/$slug/theme.json")" \
		--admin_user=themesite --admin_email=themesite@example.test --admin_password="$(cat "$work/pw")" >/dev/null
	"$bin" theme install "$slug" --activate >/dev/null
	start
	node "$root/tools/themesite/crawl.mjs" demo "$PURSAE_SITE_URL" themesite "$work/pw"
	stop
	blog=$("$bin" option get page_for_posts 2>/dev/null || echo 0)
	if [ "${blog:-0}" != 0 ]; then
		base=$("$bin" post get "$blog" --field=post_name)
		"$bin" rewrite structure "/$base/%postname%/" >/dev/null
	else
		"$bin" rewrite structure "/%postname%/" >/dev/null
	fi
	start
	node "$root/tools/themesite/crawl.mjs" save "$PURSAE_SITE_URL" "$slug" "$lib/$slug" "$lib/$slug/web-builder/site"
	stop
	# theme.json: "web_builder_site" after "demo" (or replacing the parts file of an earlier conversion).
	python3 - "$lib/$slug/theme.json" <<'EOF'
import json, sys, collections
p = sys.argv[1]
m = json.load(open(p), object_pairs_hook=collections.OrderedDict)
if "web_builder" not in m and "web_builder_site" not in m:  # a new release of the package
    a, b, c = (int(x) for x in m["version"].split("."))
    m["version"] = f"{a}.{b + 1}.0"
m.pop("web_builder", None)
out = collections.OrderedDict()
for k, v in m.items():
    if k == "web_builder_site":
        continue
    out[k] = v
    if k == "demo":
        out["web_builder_site"] = "web-builder/site"
if "web_builder_site" not in out:
    out["web_builder_site"] = "web-builder/site"
open(p, "w").write(json.dumps(out, indent=2, ensure_ascii=False) + "\n")
EOF
	rm -f "$lib/$slug/web-builder/parts.json"
done
