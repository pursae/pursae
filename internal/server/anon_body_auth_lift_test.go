package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// H-12: an Authorization header lifts the visitor body bound only once it authenticated; until then
// the body reads as a visitor's, so a made-up credential cannot send more even to a handler that
// reads the body before checking it.
func TestAnonBodyCredentialBoundUntilAuthenticated(t *testing.T) {
	old := anonMaxBody
	anonMaxBody = 1 << 10
	t.Cleanup(func() { anonMaxBody = old })
	s := &Server{}
	read := func(lift bool) error {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/wp-json/wp/v2/media", strings.NewReader(strings.Repeat("x", 4<<10)))
		c.Request.Header.Set("Authorization", "Bearer made-up")
		if !s.anonBoundBody(c) {
			t.Fatal("a credential-carrying request was refused before its credential was checked")
		}
		if lift {
			liftBodyLimit(c)
		}
		_, err := io.ReadAll(c.Request.Body)
		return err
	}
	var mbe *http.MaxBytesError
	if err := read(false); !errors.As(err, &mbe) {
		t.Errorf("unauthenticated credential read past the visitor bound: %v", err)
	}
	if err := read(true); err != nil {
		t.Errorf("authenticated credential still bounded: %v", err)
	}
}

// A valid application password still sends a body larger than a visitor's.
func TestAnonBodyValidAppPasswordLifted(t *testing.T) {
	ts, c, _ := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	base := ts.URL
	_, body, _ := get(t, c, base+"/wp-admin/profile")
	_, body, _ = post(t, c, base+"/wp-admin/profile", url.Values{"_wpnonce": {formNonce(t, body)}, "do_new_application_password": {"1"}, "new_application_password_name": {"Big"}})
	shown := regexp.MustCompile(`id="new-application-password-value" type="text" class="code" readonly="readonly" value="([^"]+)"`).FindStringSubmatch(body)
	if shown == nil {
		t.Fatal("no application password")
	}
	old := anonMaxBody
	anonMaxBody = 64 << 10
	t.Cleanup(func() { anonMaxBody = old })
	send := func(pass string) int {
		payload, _ := json.Marshal(map[string]string{"title": "Big", "content": strings.Repeat("a", 256<<10), "status": "draft"})
		req, _ := http.NewRequest(http.MethodPost, base+"/wp-json/wp/v2/posts", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.SetBasicAuth("admin", pass)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := send(shown[1]); code != http.StatusCreated {
		t.Errorf("256 KB post with a valid application password: %d, want 201", code)
	}
	if code := send("wrong pass word here"); code != http.StatusUnauthorized {
		t.Errorf("wrong application password: %d, want 401", code)
	}
}
