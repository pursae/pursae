package media

import (
	"os"
	"path/filepath"
	"testing"
)

// moveToFreeName never replaces a file that already holds the wanted name (D-18b).
func TestMoveToFreeNameKeepsExisting(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "photo.jpg")
	if err := os.WriteFile(src, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "photo.png"), []byte("other"), 0o644); err != nil {
		t.Fatal(err)
	}
	name, err := moveToFreeName(src, dir, "photo.png", nil)
	if err != nil || name == "photo.png" {
		t.Fatalf("moveToFreeName = %q, %v", name, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "photo.png")); string(b) != "other" {
		t.Errorf("the existing file was replaced: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, name)); string(b) != "new" {
		t.Errorf("moved file holds %q", b)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Errorf("source left behind: %v", err)
	}
}
