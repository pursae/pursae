package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
)

// Sample photos of the builder's ready-made sections (data.ts IMAGES, variants/photos.ts) come from
// Unsplash. Visitors get them from this site: publishing a page downloads each one once into
// uploads/web-builder/photos, like the library fonts (gfonts.go), and a page prints the local address of
// every photo that is there. A visitor's request never starts a download. The stored design keeps the
// original address, by which the editor knows a sample photo that was not replaced.

const (
	wbPhotosBase  = builderUploadsDir + "/photos" // under the uploads dir
	wbPhotosWait  = 12 * time.Second              // how long a publish waits; the downloads carry on
	wbPhotosPage  = 60                            // photos of one page
	wbPhotosHost  = "https://images.unsplash.com/photo-"
	wbPhotosRetry = 10 * time.Minute // a photo that could not be fetched is left alone this long
	// wbPhotosChecked is the time up to which wbPhotosJob found the photos of all published pages here.
	wbPhotosChecked = "web_builder_photos_checked"
)

// wbPhotoRE is a sample photo's address, exactly as the editor writes it (sized() changes w only).
var wbPhotoRE = regexp.MustCompile(`https://images\.unsplash\.com/photo-([0-9]{8,16}-[0-9a-f]{8,16})\?auto=format(?:&amp;|&)fit=crop(?:&amp;|&)w=([0-9]{2,4})(?:&amp;|&)q=80`)

// wbPhotoExts are the kinds a photo is stored as, by content type.
var wbPhotoExts = map[string]string{"image/webp": ".webp", "image/jpeg": ".jpg", "image/png": ".png"}

// wbPhotoGen changes when a photo arrived: compiled snapshots with its old address are compiled again.
var wbPhotoGen atomic.Int64

// errWBPhotoGone: Unsplash no longer has the photo; asking again changes nothing.
var errWBPhotoGone = errors.New("the photo is gone")

// wbPhotoFetch gets a photo of images.unsplash.com (a variable for the tests): no redirects, at most 8 MB.
var wbPhotoFetch = func(ctx context.Context, name, width string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, wbPhotosHost+name+"?auto=format&fit=crop&w="+width+"&q=80", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "image/webp,image/jpeg")
	client := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		return nil, errWBPhotoGone
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20+1))
	if err == nil && len(b) > 8<<20 {
		err = errors.New("the photo is too large")
	}
	return b, err
}

// wbPhotoFile is the photo's file below uploads, "" while it is not here.
func (s *Server) wbPhotoFile(name, width string) string {
	if s.cfg.UploadsDir == "" {
		return ""
	}
	for _, ext := range []string{".webp", ".jpg", ".png"} {
		rel := path.Join(wbPhotosBase, name+"-"+width+ext)
		if _, err := os.Stat(filepath.Join(s.cfg.UploadsDir, filepath.FromSlash(rel))); err == nil { //nolint:gosec // G703: name and width are digits, a dash and hex (wbPhotoRE)
			return rel
		}
	}
	return ""
}

// wbPhotosOf calls f for each sample photo address of src: its place, name and width.
func wbPhotosOf(src string, f func(start, end int, name, width string)) {
	if !strings.Contains(src, wbPhotosHost) {
		return
	}
	for _, m := range wbPhotoRE.FindAllStringSubmatchIndex(src, -1) {
		if m[1] < len(src) && (src[m[1]] == '&' || src[m[1]] >= '0' && src[m[1]] <= '9') {
			continue // another address of the same host: somebody's own choice
		}
		f(m[0], m[1], src[m[2]:m[3]], src[m[4]:m[5]])
	}
}

// wbLocalPhotos is src with the sample photos that are here served from this site; home is "" for
// addresses within a page, else the site's address ("https://example.com/").
func (s *Server) wbLocalPhotos(src, home string) string {
	var b strings.Builder
	at := 0
	wbPhotosOf(src, func(start, end int, name, width string) {
		if rel := s.wbPhotoFile(name, width); rel != "" {
			b.WriteString(src[at:start])
			b.WriteString(strings.TrimSuffix(home, "/") + "/wp-content/uploads/" + rel)
			at = end
		}
	})
	if at == 0 {
		return src
	}
	b.WriteString(src[at:])
	return b.String()
}

// wbPhotoJobs dedupes concurrent downloads per uploads dir and photo; wbPhotoFailures remembers the
// photos that could not be fetched.
var (
	wbPhotoJobs     sync.Map // string -> chan struct{} (closed when done)
	wbPhotoFailures sync.Map // string -> wbPhotoFailure
)

type wbPhotoFailure struct {
	at   time.Time
	gone bool
}

// wbLocalizePhotos downloads the sample photos of src that are not here, waiting at most wait; it reports
// whether all are here now (or gone for good). A slow or failed one never fails a publish: the page shows the original until
// the photo arrives (then the page cache is emptied) or the hourly job gets it.
func (s *Server) wbLocalizePhotos(ctx context.Context, src string, wait time.Duration) bool {
	if s.cfg.UploadsDir == "" {
		return false
	}
	type photo struct{ name, width string }
	var todo []photo
	seen := map[photo]bool{}
	wbPhotosOf(src, func(_, _ int, name, width string) {
		p := photo{name, width}
		if !seen[p] && len(seen) < wbPhotosPage {
			seen[p] = true
			if s.wbPhotoFile(name, width) == "" {
				todo = append(todo, p)
			}
		}
	})
	var jobs []chan struct{}
	var late atomic.Bool // the caller stopped waiting
	jobKey := func(p photo) string { return s.cfg.UploadsDir + "\x00" + p.name + "-" + p.width }
	for _, p := range todo {
		key := jobKey(p)
		if f, ok := wbPhotoFailures.Load(key); ok && (f.(wbPhotoFailure).gone || time.Since(f.(wbPhotoFailure).at) < wbPhotosRetry) {
			continue
		}
		ch := make(chan struct{})
		if prev, running := wbPhotoJobs.LoadOrStore(key, ch); running {
			jobs = append(jobs, prev.(chan struct{}))
			continue
		}
		jobs = append(jobs, ch)
		safeGo("webbuilder_photos.wbLocalizePhotos", func() {
			defer func() {
				wbPhotoJobs.Delete(key)
				close(ch)
			}()
			dl, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
			defer cancel()
			if err := s.wbPhotoStore(dl, p.name, p.width); err != nil {
				wbPhotoFailures.Store(key, wbPhotoFailure{time.Now(), errors.Is(err, errWBPhotoGone)})
				log.Printf("web builder: sample photo %s: %v", p.name, err)
			} else if late.Load() {
				s.purgeAll(context.WithoutCancel(ctx))
			}
		})
	}
	timeout := time.After(wait)
	for _, ch := range jobs {
		select {
		case <-ch:
		case <-timeout:
			late.Store(true)
			return false
		}
	}
	for _, p := range todo {
		if s.wbPhotoFile(p.name, p.width) == "" {
			if f, ok := wbPhotoFailures.Load(jobKey(p)); !ok || !f.(wbPhotoFailure).gone {
				return false
			}
		}
	}
	return true
}

func (s *Server) wbPhotoStore(ctx context.Context, name, width string) error {
	b, err := wbPhotoFetch(ctx, name, width)
	if err != nil {
		return err
	}
	ext := wbPhotoExts[http.DetectContentType(b[:min(len(b), 512)])]
	if ext == "" {
		return errors.New("not a photo")
	}
	dir := filepath.Join(s.cfg.UploadsDir, filepath.FromSlash(wbPhotosBase))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	note := filepath.Join(dir, "LICENSE.txt")
	if _, err := os.Stat(note); err != nil {
		_ = os.WriteFile(note, []byte("Sample photos of Pursae Web Builder, from Unsplash (https://unsplash.com/license): free to use,\nno permission needed. Each file is named after its photo id: https://images.unsplash.com/photo-<id>\n"), 0o644)
	}
	if err := gfontWriteFileAtomic(filepath.Join(dir, name+"-"+width+ext), bytes.Clone(b)); err != nil {
		return err
	}
	wbPhotoGen.Add(1)
	return nil
}

// wbPhotosJob gets the sample photos of the pages published since its last full round: those from before
// photos came here, those of an import, and those that could not be fetched while the page was published.
func (s *Server) wbPhotosJob(ctx context.Context) error {
	if !s.wbOn() || s.cfg.UploadsDir == "" {
		return nil
	}
	since, _ := time.Parse(time.RFC3339, s.settings.String(wbPhotosChecked))
	start, all, before, found := time.Now().Add(-time.Minute), true, wbPhotoGen.Load(), false
	for after := int64(0); ; {
		var id int64
		var html string
		err := s.store.Pool.QueryRow(ctx, `SELECT post_id, html FROM web_builder_docs WHERE post_id > $1 AND updated_at > $2 AND html LIKE $3 ORDER BY post_id LIMIT 1`,
			after, since, "%"+wbPhotosHost+"%").Scan(&id, &html)
		if errors.Is(err, pgx.ErrNoRows) {
			break
		}
		if err != nil {
			return err
		}
		all = s.wbLocalizePhotos(ctx, html, time.Minute) && all
		after, found = id, true
	}
	if wbPhotoGen.Load() != before {
		s.purgeAll(ctx)
	}
	if !all || (!found && time.Since(since) < 24*time.Hour) {
		return nil // the next run tries again, or there is nothing worth a write
	}
	return s.settings.Set(ctx, map[string]any{wbPhotosChecked: start.UTC().Format(time.RFC3339)})
}
