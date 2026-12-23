package media

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// An upload whose name is as long as the file system takes, or longer: every copy gets a name of its
// own at once. The search for a free name used to run forever, at full load, when the name could not
// exist at all.
func TestLongFileNames(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for what, name := range map[string]string{
		"just fits":         strings.Repeat("a", 251) + ".png",
		"too long":          strings.Repeat("b", 300) + ".png",
		"accents":           strings.Repeat("ş", 200) + ".PNG",
		"dashes at the cut": strings.Repeat("c", 199) + strings.Repeat("-d", 40) + ".png",
		"short":             "e.png",
	} {
		seen := map[string]bool{}
		for range 3 {
			done := make(chan struct{})
			var st *Stored
			var err error
			go func() {
				defer close(done)
				st, err = Save(dir, false, time.Now(), name, bytes.NewReader(buf.Bytes()))
			}()
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Fatalf("%s: the upload does not end", what)
			}
			if err != nil {
				t.Fatalf("%s: %v", what, err)
			}
			if seen[st.RelPath] || filepath.Ext(st.RelPath) != ".png" || len(st.RelPath) > 215 {
				t.Errorf("%s: stored as %q (%d bytes)", what, st.RelPath, len(st.RelPath))
			}
			seen[st.RelPath] = true
			if _, err := os.Stat(filepath.Join(dir, st.RelPath)); err != nil {
				t.Errorf("%s: %v", what, err)
			}
			if info, err := ProcessImage(dir, st.RelPath, []Size{{Name: "tiny", Width: 2, Height: 2, Crop: true}}); err != nil || len(info.Variants) != 1 {
				t.Errorf("%s: sizes: %+v %v", what, info, err)
			}
		}
	}

	// A name from elsewhere (an import) may hold any character: it is cut between two of them.
	got := uniqueName(dir, strings.Repeat("ğ", 150)+".jpg")
	if !utf8.ValidString(got) || !strings.HasSuffix(got, ".jpg") || len(got) > 255 {
		t.Errorf("uniqueName: %q", got)
	}
	// A folder that cannot be read ends the search too.
	if got := uniqueName(filepath.Join(dir, "e.png"), "x.png"); got != "x.png" {
		t.Errorf("uniqueName in a file: %q", got)
	}
}

func TestSanitizeFileNameKeepsShortNames(t *testing.T) {
	for in, want := range map[string]string{
		"Fotoğraf 1.JPG":                  "Fotograf-1.jpg",
		strings.Repeat("a", 200) + ".png": strings.Repeat("a", 200) + ".png",
		strings.Repeat("a", 201) + ".png": strings.Repeat("a", 200) + ".png",
	} {
		if got := SanitizeFileName(in); got != want {
			t.Errorf("SanitizeFileName(%q) = %q, want %q", in, got, want)
		}
	}
}
