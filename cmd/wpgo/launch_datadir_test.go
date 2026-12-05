package main

import (
	"path/filepath"
	"testing"
)

// The launcher's data directory is the parent of the uploads directory, absolute.
func TestLaunchDataDir(t *testing.T) {
	t.Setenv("PURSAE_UPLOADS_DIR", "/data/uploads/")
	t.Setenv("WPGO_UPLOADS_DIR", "")
	if got := launchDataDir(); got != filepath.FromSlash("/data") && got != filepath.Join(filepath.VolumeName(got), `\data`) {
		t.Errorf("launchDataDir() = %q, want /data", got)
	}
	t.Setenv("PURSAE_UPLOADS_DIR", "")
	want, _ := filepath.Abs("data")
	if got := launchDataDir(); got != want {
		t.Errorf("launchDataDir() default = %q, want %q", got, want)
	}
}
