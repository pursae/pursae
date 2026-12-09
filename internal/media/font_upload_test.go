package media

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Uploaded fonts (Web Builder custom fonts): .woff2 / .woff are allowed, but only with the real
// signature; a renamed HTML, SVG or image file is refused and nothing is left on disk.
func TestUploadFontsNeedTheirSignature(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	if MimeFor("Brand.WOFF2") != "font/woff2" || MimeFor("brand.woff") != "font/woff" {
		t.Fatal("MIME table lacks woff2/woff")
	}
	st, err := Save(dir, true, now, "Brand Sans.woff2", bytes.NewReader(append([]byte("wOF2\x00\x01\x00\x00"), make([]byte, 64)...)))
	if err != nil || st.Mime != "font/woff2" || st.RelPath != "2026/12/Brand-Sans.woff2" {
		t.Fatalf("woff2: %v %+v", err, st)
	}
	if st, err = Save(dir, true, now, "brand.woff", bytes.NewReader(append([]byte("wOFF\x00\x01\x00\x00"), make([]byte, 64)...))); err != nil || st.Mime != "font/woff" {
		t.Fatalf("woff: %v %+v", err, st)
	}
	for name, body := range map[string][]byte{
		"evil.woff2":  []byte("<html><script>alert(1)</script></html>"),
		"swap.woff2":  []byte("wOFF\x00\x01\x00\x00 woff named woff2"),
		"swap.woff":   []byte("wOF2\x00\x01\x00\x00 woff2 named woff"),
		"png.woff2":   []byte("\x89PNG\r\n\x1a\n...."),
		"empty.woff2": {},
	} {
		if _, err := Save(dir, true, now, name, bytes.NewReader(body)); !errors.Is(err, ErrType) {
			t.Errorf("%s: err=%v, want ErrType", name, err)
		}
		if _, err := os.Stat(filepath.Join(dir, "2026/12", name)); err == nil {
			t.Errorf("%s was left on disk", name)
		}
	}
	if _, ok := SniffUpload("x.woff2", []byte("wOF2....")); !ok {
		t.Error("SniffUpload refused a woff2")
	}
	if _, ok := SniffUpload("x.woff2", []byte("<svg")); ok {
		t.Error("SniffUpload took a fake woff2")
	}
}
