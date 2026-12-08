package server

import (
	"net/http"
	"testing"
)

// The legacy media-upload.php iframe is not ported: a direct visit goes to Upload Media, not a placeholder.
func TestMediaUploadRedirects(t *testing.T) {
	base, c, _ := gooSite(t)
	code, _, loc := get(t, c, base+"/wp-admin/media-upload?post_id=1&type=image&TB_iframe=1")
	if code != http.StatusFound || loc != "/wp-admin/media-new" {
		t.Fatalf("media-upload: %d %q", code, loc)
	}
}
