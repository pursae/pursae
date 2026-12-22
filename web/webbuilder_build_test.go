package web

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"wpgo/internal/webbuilder"
)

// TestWebBuilderDistIsCurrent catches a stale committed web-builder dist: BUILD.json must name
// the source commit (builder/UPSTREAM_SHA), the current hash of the editor sources
// (builder/editor/src + builder/host) and the contract versions; manifest.json must point at
// embedded files.
// Fix a failure with `make builder` and commit web/web-builder.
func TestWebBuilderDistIsCurrent(t *testing.T) {
	raw, err := fs.ReadFile(embedded, "web-builder/BUILD.json")
	if err != nil {
		t.Fatalf("embedded web-builder/BUILD.json: %v (run make builder)", err)
	}
	var info webbuilder.BuildInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		t.Fatalf("BUILD.json: %v", err)
	}

	shaFile, err := os.ReadFile(filepath.Join("..", "builder", "UPSTREAM_SHA"))
	if err != nil {
		t.Fatalf("builder/UPSTREAM_SHA: %v", err)
	}
	want := strings.TrimSpace(string(shaFile))
	if !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(want) {
		t.Fatalf("builder/UPSTREAM_SHA is not a commit SHA: %q", want)
	}
	if info.UpstreamSHA != want {
		t.Errorf("BUILD.json upstreamSha = %s, builder/UPSTREAM_SHA = %s: dist is stale, run make builder", info.UpstreamSHA, want)
	}

	if got, want := info.SourceSHA256, builderSourceHash(t); got != want {
		t.Errorf("BUILD.json sourceSha256 = %s, builder/editor/src + builder/host hash to %s: dist is stale, run make builder", got, want)
	}

	if info.APIVersion != webbuilder.APIVersion {
		t.Errorf("BUILD.json apiVersion = %d, webbuilder.APIVersion = %d", info.APIVersion, webbuilder.APIVersion)
	}
	if info.RendererVersion != webbuilder.RendererVersion {
		t.Errorf("BUILD.json rendererVersion = %d, webbuilder.RendererVersion = %d", info.RendererVersion, webbuilder.RendererVersion)
	}

	raw, err = fs.ReadFile(embedded, "web-builder/manifest.json")
	if err != nil {
		t.Fatalf("embedded web-builder/manifest.json: %v", err)
	}
	var m webbuilder.Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("manifest.json: %v", err)
	}
	mustEmbed := func(dir, name string) {
		t.Helper()
		if name == "" || strings.Contains(name, "..") {
			t.Errorf("manifest.json: bad %s file name %q", dir, name)
			return
		}
		if _, err := fs.Stat(embedded, "web-builder/"+dir+"/"+name); err != nil {
			t.Errorf("manifest.json names web-builder/%s/%s, which is not embedded: %v", dir, name, err)
		}
	}
	mustEmbed("editor", m.Editor.JS)
	if len(m.Editor.CSS) == 0 {
		t.Error("manifest.json: editor has no stylesheet")
	}
	for _, c := range m.Editor.CSS {
		mustEmbed("editor", c)
	}
	mustEmbed("site", m.Site.Runtime)
	if m.Site.CSS != "" {
		mustEmbed("site", m.Site.CSS)
	}
}

// builderSourceHash mirrors sourceHash in builder/scripts/build.mjs: for every file under
// builder/editor/src and builder/host, sorted by its path relative to builder/,
// "<path>\n<sha256 of the content, CRLF read as LF>\n", hashed with sha256.
func builderSourceHash(t *testing.T) string {
	t.Helper()
	root := filepath.Join("..", "builder")
	var files []string
	for _, dir := range []string{filepath.Join("editor", "src"), "host"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return err
			}
			rel, err := filepath.Rel(root, p)
			files = append(files, filepath.ToSlash(rel))
			return err
		})
		if err != nil {
			t.Fatalf("builder sources: %v", err)
		}
	}
	sort.Strings(files)
	h := sha256.New()
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f)))
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")))
		h.Write([]byte(f + "\n" + hex.EncodeToString(sum[:]) + "\n"))
	}
	return hex.EncodeToString(h.Sum(nil))
}
