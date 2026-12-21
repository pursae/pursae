package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// bmgrActAsMounts makes the folders behave as mounts of their own: none can be renamed, and no file can
// be renamed into or out of one.
func bmgrActAsMounts(t *testing.T, mounts ...string) {
	t.Helper()
	for i, m := range mounts {
		if r, err := filepath.EvalSymlinks(m); err == nil {
			mounts[i] = r
		}
	}
	of := func(p string) string {
		for _, m := range mounts {
			if strings.HasPrefix(p, m+string(filepath.Separator)) {
				return m
			}
		}
		return ""
	}
	bmgrRename = func(from, to string) error {
		if contains(mounts, from) || contains(mounts, to) || of(from) != of(to) {
			return errors.New("invalid cross-device link")
		}
		return os.Rename(from, to)
	}
	t.Cleanup(func() { bmgrRename = os.Rename })
}

func bmgrLeftovers(t *testing.T, dir string) (out []string) {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), bmgrStagePrefix) {
			out = append(out, e.Name())
		}
	}
	return out
}

// With the plugins, themes and uploads folders as mounts (Docker volumes) a restore works as it does on
// plain folders, and a backup leaves out what an interrupted restore left behind.
func TestBmgrRestoreIntoMountedFolders(t *testing.T) {
	_, _, srv := testServerBuilderOff(t)
	ctx := context.Background()
	t.Setenv("PURSAE_BACKUPS_DIR", t.TempDir())
	roots := srv.bmgrFileRoots()
	groups := []string{"plugins", "themes", "uploads"}
	writeFileT(t, filepath.Join(roots["plugins"], "good", "main.wasm"), "original plugin")
	writeFileT(t, filepath.Join(roots["themes"], "basho", "style.css"), "original theme")
	writeFileT(t, filepath.Join(roots["uploads"], "2026", "a.txt"), "photo")
	stale := filepath.Join(roots["plugins"], bmgrStagePrefix+"plugins-cut", "x.wasm")
	writeFileT(t, stale, "left by a restore that was cut off")
	var archive string
	bmgrRun(t, srv, "backup", func(j *bmgrJob) (err error) {
		archive, err = srv.bmgrRunBackup(ctx, j, bmgrSelection{Categories: []string{"plugins", "themes", "media"}, UserMode: "all"})
		return err
	})
	if err := os.RemoveAll(filepath.Dir(stale)); err != nil {
		t.Fatal(err)
	}
	writeFileT(t, filepath.Join(roots["plugins"], "good", "main.wasm"), "changed")
	writeFileT(t, filepath.Join(roots["plugins"], "extra", "x.wasm"), "extra")
	writeFileT(t, filepath.Join(roots["uploads"], "2026", "a.txt"), "changed")
	bmgrActAsMounts(t, roots["plugins"], roots["themes"], roots["uploads"])
	bmgrRun(t, srv, "restore", func(j *bmgrJob) error {
		return srv.bmgrRunRestore(ctx, j, bmgrRestoreReq{File: archive, Categories: []string{"plugins", "themes", "media"}, Me: 1})
	})
	for p, want := range map[string]string{
		filepath.Join(roots["plugins"], "good", "main.wasm"): "original plugin",
		filepath.Join(roots["themes"], "basho", "style.css"): "original theme",
		filepath.Join(roots["uploads"], "2026", "a.txt"):     "photo",
	} {
		if got := readFileT(p); got != want {
			t.Errorf("%s = %q, want %q", p, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(roots["plugins"], "extra")); err == nil {
		t.Error("a plugin that is not in the archive stayed")
	}
	if m, _ := filepath.Glob(filepath.Join(srv.bmgrQuarantineDir(), "*", "plugins", "extra", "x.wasm")); len(m) != 1 {
		t.Errorf("the extra plugin was not set aside: %v", m)
	}
	for _, g := range groups {
		if l := bmgrLeftovers(t, roots[g]); len(l) > 0 {
			t.Errorf("%s: left behind %v", g, l)
		}
	}
}

// A swap inside a mount is undone completely.
func TestBmgrSwapRollsBackInsideAMount(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	plugins, uploads := filepath.Join(base, "plugins"), filepath.Join(base, "uploads")
	writeFileT(t, filepath.Join(plugins, "p", "old.wasm"), "old plugin")
	writeFileT(t, filepath.Join(uploads, "a.txt"), "old a")
	bmgrActAsMounts(t, plugins, uploads)
	roots, staged := map[string]string{}, map[string]string{}
	for g, r := range map[string]string{"plugins": plugins, "uploads": uploads} {
		res, stage, err := bmgrStageDir(r, g)
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Dir(stage) != res {
			t.Fatalf("%s is staged in %s", g, stage)
		}
		roots[g], staged[g] = res, stage
	}
	writeFileT(t, filepath.Join(staged["plugins"], "p", "new.wasm"), "new plugin")
	writeFileT(t, filepath.Join(staged["uploads"], "a.txt"), "new a")
	w, err := (&Server{}).bmgrSwapIn(context.Background(), &bmgrJob{}, []string{"plugins", "uploads"}, staged, roots)
	if err != nil {
		t.Fatal(err)
	}
	if readFileT(filepath.Join(plugins, "p", "new.wasm")) != "new plugin" || readFileT(filepath.Join(uploads, "a.txt")) != "new a" {
		t.Fatal("the swap did not put the files in place")
	}
	if w.placed["plugins"] != 1 {
		t.Errorf("placed %d plugin files, want 1", w.placed["plugins"])
	}
	if err := w.rollback(); err != nil {
		t.Fatal(err)
	}
	if readFileT(filepath.Join(plugins, "p", "old.wasm")) != "old plugin" || readFileT(filepath.Join(uploads, "a.txt")) != "old a" {
		t.Error("the old files did not come back")
	}
	if _, err := os.Stat(filepath.Join(plugins, "p", "new.wasm")); err == nil {
		t.Error("the restored plugin stayed after the rollback")
	}
	if _, _, err := w.finish(filepath.Join(base, "q"), time.Unix(0, 0)); err != nil {
		t.Errorf("finish after a rollback: %v", err)
	}
}
