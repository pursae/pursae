---
title: Your first plugin
description: Write, build, pack and install a Pursae plugin in Go, step by step.
weight: 20
section: plugins
---

You need [Go 1.27 or newer](https://go.dev/dl/) and the `pursae` program (a
[release](../getting-started/install-binary.md) is enough; no copy of the repository). The plugin
itself is an ordinary Go `main` package. Run all commands from one folder.

## 1. Create the module

```bash
pursae plugin new hello-reader
```

writes the folder `hello-reader` with `plugin.json`, `main.go`, a unit test that uses `wpgotest`,
`readme.md`, `go.mod` and `pursae-sdk`, the plugin SDK of your Pursae version. The module `wpgo` is not
published separately yet, so `go.mod` points to that folder; commit it with your plugin. To take a newer
SDK later, delete `pursae-sdk` and copy the one a newer `pursae plugin new` writes.

With a checkout of the Pursae repository, `-sdk /path/to/pursae` points `go.mod` to it instead.

## 2. Write the code

Replace `hello-reader/main.go` with the code below, and delete `main_test.go`, which tests the sample
code it replaces:

```go
// Command hello-reader greets readers at the end of every post.
package main

import (
	"html"

	"wpgo/sdk/go/wpgo"
)

func init() {
	// Filters receive the current value and the extra arguments the core passed.
	wpgo.AddFilter("the_content", wpgo.DefaultPriority, func(_ wpgo.Context, content string, args []any) string {
		post, _ := args[0].(map[string]any)
		if single, _ := post["is_single"].(bool); !single {
			return content
		}
		name := "reader"
		if u, _ := wpgo.CurrentUser(); u != nil { // needs users:read
			name = u.DisplayName
		}
		return content + "<p class=\"hello-reader\">Thanks for reading, " + html.EscapeString(name) + "!</p>"
	})
}

func main() {} // never called: the host drives the plugin through its exports
```

Hooks registered in `init` are queued and sent to the host when the plugin is initialised;
callbacks registered with `wpgo.OnInit` run right after that and may already call host functions.

## 3. Describe it: plugin.json

```json
{
  "slug": "hello-reader",
  "name": "Hello Reader",
  "version": "1.0.0",
  "description": "Greets readers at the end of every post.",
  "author": "You",
  "requires": "0.1.0",
  "license": "GPL-2.0-or-later",
  "permissions": ["content:filter", "users:read"],
  "hooks": ["the_content"]
}
```

Every hook the plugin subscribes to must be listed in `hooks`, and every permission a hook or
host function needs must be in `permissions` — the manifest is validated on pack and on install.
All fields are described on the [manifest](manifest.md) page.

## 4. Build and sign

```bash
pursae plugin keygen -out mykey      # once: writes mykey.pub and mykey.key (keep .key private)
pursae plugin build -dir hello-reader -key mykey.key -out hello-reader-1.0.0.zip
pursae plugin verify -pub mykey.pub hello-reader-1.0.0.zip
```

`build` compiles the plugin to WebAssembly and packs it with its `plugin.json`, `readme.md`, `icon.svg`
and `assets/` folder. The package is signed when you name a key.

The two halves of `build` can also run on their own, for example when your own build adds steps:

```bash
cd hello-reader
GOOS=wasip1 GOARCH=wasm CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -buildmode=c-shared -o plugin.wasm .
cd ..
pursae plugin pack -dir hello-reader -wasm hello-reader/plugin.wasm -key mykey.key -out hello-reader-1.0.0.zip
```

`-buildmode=c-shared` matters: it produces a WASI *reactor* whose exports can be called after
initialisation. The default build mode produces a command whose runtime exits when `main`
returns, and the loader rejects it with a message telling you to use `c-shared`.

## 5. Install

Tell the site to trust your key, then upload the zip:

- `PURSAE_PLUGIN_KEYS='<contents of mykey.pub>'` in the environment, or paste the key into the
  `plugin_trusted_keys` option. For local hacking you can instead set `plugin_allow_unsigned`.
- Plugins › Add Plugin › **Upload Plugin**, choose the zip, then **Activate**. The activation
  screen lists the permissions from the manifest; tick the ones you grant.

Open a post: the greeting is there. The plugin's log (the last lines are shown on the Plugins
screen) tells you when a call was refused or failed.

## 6. Iterate

Rebuild, upload again (the same slug replaces the package), deactivate and activate.
During development run the site with `plugin_allow_unsigned` and skip the key. Unit-test your
callbacks on a normal Go toolchain with `wpgo.Dispatch` ([testing](testing.md)).

Next: the [shortcode-demo](https://github.com/pursae/pursae/tree/main/examples/plugins/shortcode-demo)
example uses shortcodes, REST routes, a settings page, assets, transients and a scheduled event
in about 150 lines.
