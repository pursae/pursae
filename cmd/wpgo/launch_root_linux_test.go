package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func ownerOf(t *testing.T, path string) (int, int) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	st := info.Sys().(*syscall.Stat_t)
	return int(st.Uid), int(st.Gid)
}

// chownTree hands the data directory to the image user and never follows a link out of it.
func TestChownTreeStaysInTheVolume(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root (chown to another user)")
	}
	dir, outside := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "uploads", "2026"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "uploads", "2026", "a.jpg"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(outside, "secret")
	if err := os.WriteFile(secret, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(dir, "link-file")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link-dir")); err != nil {
		t.Fatal(err)
	}
	if err := chownTree(dir, 10001, 10001); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{dir, filepath.Join(dir, "uploads", "2026", "a.jpg"), filepath.Join(dir, "link-file"), filepath.Join(dir, "link-dir")} {
		if u, g := ownerOf(t, p); u != 10001 || g != 10001 {
			t.Errorf("%s: %d:%d, want 10001:10001", p, u, g)
		}
	}
	for _, p := range []string{outside, secret} {
		if u, _ := ownerOf(t, p); u != 0 {
			t.Errorf("%s outside the volume was changed to uid %d", p, u)
		}
	}
}
