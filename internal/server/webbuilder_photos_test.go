package server

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Tests never ask Unsplash: a photo is out of reach unless the test brings its own fetch.
func init() {
	wbPhotoFetch = func(context.Context, string, string) ([]byte, error) { return nil, errors.New("offline") }
}

func wbPhotoStub(t *testing.T, f func(name, width string) ([]byte, error)) {
	t.Helper()
	prev := wbPhotoFetch
	wbPhotoFetch = func(_ context.Context, name, width string) ([]byte, error) { return f(name, width) }
	wbPhotoFailures.Clear()
	t.Cleanup(func() { wbPhotoFetch = prev; wbPhotoFailures.Clear() })
}

const (
	wbPhotoWebP = "RIFF\x24\x00\x00\x00WEBPVP8 " + "photo"
	wbPhotoA    = "https://images.unsplash.com/photo-1414235077428-338989a2e8c0?auto=format&fit=crop&w=1400&q=80"
	wbPhotoAHTM = "https://images.unsplash.com/photo-1414235077428-338989a2e8c0?auto=format&amp;fit=crop&amp;w=1400&amp;q=80"
)

// Publishing brings the sample photos here once; visitors never get an address of another host.
func TestWBPhotosPublish(t *testing.T) {
	srv, base, admin := wbrStart(t)
	var asked atomic.Int64
	wbPhotoStub(t, func(string, string) ([]byte, error) { asked.Add(1); return []byte(wbPhotoWebP), nil })
	pg := wbrPost(t, srv, "page", "Landing", "draft", 1)
	doc, render := wbrFixture(t, "initial")
	if code, v, _ := admin.do(http.MethodPost, wbrDocPath(pg.ID, "/publish"), wbrPublishBody(doc, render, 0, "publish", nil), nil); code != http.StatusOK {
		t.Fatalf("publish: %d %v", code, v)
	}
	first := asked.Load()
	if first == 0 {
		t.Fatal("no photo was asked for: the fixture has none?")
	}
	res := anonGet(t, base+"/landing/")
	body := bodyOf(res)
	if res.StatusCode != http.StatusOK || strings.Contains(body, "images.unsplash.com") || !strings.Contains(body, `src="/wp-content/uploads/`+wbPhotosBase+`/`) {
		t.Fatalf("the page sends visitors to another host: %d", res.StatusCode)
	}
	i := strings.Index(body, "/wp-content/uploads/"+wbPhotosBase)
	src := body[i : i+strings.IndexByte(body[i:], '"')]
	if res := anonGet(t, base+src); res.StatusCode != http.StatusOK || bodyOf(res) != wbPhotoWebP {
		t.Errorf("%s: %d", src, res.StatusCode)
	}
	stored, err := srv.store.WebBuilder().Doc(t.Context(), pg.ID)
	if err != nil || !strings.Contains(string(stored.HTML), "images.unsplash.com") {
		t.Error("the stored snapshot must keep the original address")
	}
	if p, err := srv.store.GetPost(t.Context(), pg.ID); err != nil || strings.Contains(p.Content, "images.unsplash.com") {
		t.Errorf("the plain content (feeds, other themes) names Unsplash: %v", err)
	}
	if code, v, _ := admin.do(http.MethodPost, wbrDocPath(pg.ID, "/publish"), wbrPublishBody(doc, render, 1, "publish", nil), nil); code != http.StatusOK {
		t.Fatalf("second publish: %d %v", code, v)
	}
	if asked.Load() != first {
		t.Error("a photo that is here was downloaded again")
	}
}

// A page published while Unsplash was out of reach still publishes; the hourly job gets the photos later.
func TestWBPhotosJob(t *testing.T) {
	srv, base, admin := wbrStart(t)
	pg := wbrPost(t, srv, "page", "Landing", "draft", 1)
	doc, render := wbrFixture(t, "initial")
	wbPhotoFailures.Clear()
	if code, v, _ := admin.do(http.MethodPost, wbrDocPath(pg.ID, "/publish"), wbrPublishBody(doc, render, 0, "publish", nil), nil); code != http.StatusOK {
		t.Fatalf("publish offline: %d %v", code, v)
	}
	if body := bodyOf(anonGet(t, base+"/landing/")); !strings.Contains(body, "images.unsplash.com") {
		t.Fatal("offline: the page has neither the photo nor its original address")
	}
	if err := srv.wbPhotosJob(t.Context()); err != nil || srv.settings.String(wbPhotosChecked) != "" {
		t.Fatalf("a failed round counts as done: %v", err)
	}
	wbPhotoStub(t, func(string, string) ([]byte, error) { return []byte(wbPhotoWebP), nil })
	if err := srv.wbPhotosJob(t.Context()); err != nil || srv.settings.String(wbPhotosChecked) == "" {
		t.Fatalf("job: %v", err)
	}
	if body := bodyOf(anonGet(t, base+"/landing/")); strings.Contains(body, "images.unsplash.com") {
		t.Error("the page still sends visitors to Unsplash after the job")
	}
}

func TestWBLocalPhotos(t *testing.T) {
	srv := &Server{}
	srv.cfg.UploadsDir = t.TempDir()
	wbPhotoStub(t, func(name, _ string) ([]byte, error) {
		switch name {
		case "1414235077428-338989a2e8c0":
			return []byte(wbPhotoWebP), nil
		case "1517248135467-4c7edcad34c4":
			return nil, errWBPhotoGone
		}
		return []byte("<html>no photo</html>"), nil
	})
	own := `<img src="https://images.unsplash.com/photo-1414235077428-338989a2e8c0?w=900">` // somebody's own choice
	src := `<img src="` + wbPhotoAHTM + `"><i style="background:url(` + wbPhotoA + `)"></i>` + own
	if got := srv.wbLocalPhotos(src, ""); got != src {
		t.Errorf("changed before the photo is here: %s", got)
	}
	if !srv.wbLocalizePhotos(t.Context(), src, 5*time.Second) {
		t.Fatal("not downloaded")
	}
	local := "/wp-content/uploads/web-builder/photos/1414235077428-338989a2e8c0-1400.webp"
	if got := srv.wbLocalPhotos(src, ""); got != `<img src="`+local+`"><i style="background:url(`+local+`)"></i>`+own {
		t.Errorf("local: %s", got)
	}
	if got := srv.wbLocalPhotos(wbPhotoA, "https://example.com/"); got != "https://example.com"+local {
		t.Errorf("absolute: %s", got)
	}
	if b, err := os.ReadFile(filepath.Join(srv.cfg.UploadsDir, "web-builder", "photos", "LICENSE.txt")); err != nil || !strings.Contains(string(b), "unsplash.com/license") {
		t.Errorf("licence note: %v", err)
	}
	if !srv.wbLocalizePhotos(t.Context(), strings.ReplaceAll(wbPhotoA, "1414235077428-338989a2e8c0", "1517248135467-4c7edcad34c4"), 5*time.Second) {
		t.Error("a photo that is gone for good must not keep the job going")
	}
	if srv.wbLocalizePhotos(t.Context(), strings.ReplaceAll(wbPhotoA, "1414235077428-338989a2e8c0", "1559339352-11d035aa65de"), 5*time.Second) {
		t.Error("an answer that is no photo was accepted")
	}
}
