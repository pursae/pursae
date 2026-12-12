package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"wpgo/internal/gocdn"
	"wpgo/internal/gocdn/blobfake"
)

func gocdnTestJWT(claims map[string]any) string {
	c, _ := json.Marshal(claims)
	return base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256"}`)) + "." + base64.RawURLEncoding.EncodeToString(c) + ".c2ln"
}

// A Blob store connected with OIDC (the default on Vercel since June 2026, #338): the project has
// BLOB_STORE_ID and no BLOB_READ_WRITE_TOKEN. Pursae CDN must still be on with the store, and
// sign in with Vercel's OIDC token.
func TestGoCDNVercelBlobOIDC(t *testing.T) {
	gocdnOffloadInline = true
	gocdnAllowPrivate.Store(true)
	t.Cleanup(func() {
		gocdnOffloadInline = false
		gocdnAllowPrivate.Store(false)
	})
	f := blobfake.New("teststore", true)
	t.Cleanup(f.Close)
	f.OIDCToken = gocdnTestJWT(map[string]any{"exp": time.Now().Add(time.Hour).Unix()})
	gocdnBlobAPI, gocdnBlobContent = f.API(), f.ContentBase()
	t.Cleanup(func() { gocdnBlobAPI, gocdnBlobContent = "", "" })
	t.Setenv(gocdnEnv, "")
	t.Setenv(gocdnBlobTokenEnv, "")
	t.Setenv(gocdnBlobStoreEnv, "store_TestStore")
	t.Setenv("VERCEL_OIDC_TOKEN_FILE", "")
	t.Setenv("VERCEL_OIDC_TOKEN", f.OIDCToken)

	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	s := &gocdnTestSite{t: t, ts: ts, c: c, srv: srv}
	_, s.rest, _ = get(t, c, ts.URL+"/wp-admin/admin-ajax?action=rest-nonce")

	if !srv.gocdnOn() {
		t.Fatal("Pursae CDN is off although a Blob store is connected with OIDC")
	}
	st := srv.gocdnLoad()
	if st.Provider != gocdnBlobProvider || !st.RemoveLocal || st.Bucket != "teststore" || !srv.gocdnConfigured(st) {
		t.Fatalf("settings: provider %q remove-local %v bucket %q configured %v", st.Provider, st.RemoveLocal, st.Bucket, srv.gocdnConfigured(st))
	}
	att := s.upload("Oidc Blob.jpg", gocdnTestImage(300, 200, "jpeg"))
	src := att["source_url"].(string)
	rel := src[strings.Index(src, "/wp-content/uploads/")+len("/wp-content/uploads/"):]
	if f.Object("wp-content/uploads/"+rel) == nil {
		t.Fatalf("%s not in the store (have %v)", rel, f.Keys())
	}
	if _, err := os.Stat(filepath.Join(srv.cfg.UploadsDir, filepath.FromSlash(rel))); !os.IsNotExist(err) {
		t.Errorf("local copy kept: %v", err)
	}
	_, page, _ := get(t, c, ts.URL+"/wp-admin/gocdn")
	for _, want := range []string{"BLOB_STORE_ID", "Configured", "Vercel OIDC"} {
		if !strings.Contains(page, want) {
			t.Errorf("the Storage screen lacks %q", want)
		}
	}
	if strings.Contains(page, f.OIDCToken) {
		t.Error("the Storage screen shows the OIDC token")
	}

	// The user of #338 had saved the Storage screen with Vercel Blob before: the saved settings
	// keep working with the store of BLOB_STORE_ID.
	if code, _ := s.configureBlob(nil); code != http.StatusFound {
		t.Fatalf("save: %d", code)
	}
	if st := srv.gocdnLoad(); st.Bucket != "teststore" || !srv.gocdnConfigured(st) {
		t.Fatalf("after a save: bucket %q configured %v", st.Bucket, srv.gocdnConfigured(st))
	}
	s.upload("After Save.jpg", gocdnTestImage(200, 100, "jpeg"))

	// No token at all: the calls fail with the reason instead of reaching the store.
	t.Setenv("VERCEL_OIDC_TOKEN", "")
	cl, err := srv.gocdnClient(srv.gocdnLoad())
	if err != nil {
		t.Fatal(err)
	}
	if err := cl.Put(context.Background(), "x.txt", []byte("x"), gocdn.PutOptions{}); err == nil || !strings.Contains(err.Error(), "no Vercel OIDC token") {
		t.Fatalf("put without a token: %v", err)
	}
	if len(f.Errors) != 0 {
		t.Fatalf("protocol problems: %v", f.Errors)
	}
}

// The OIDC token Vercel adds to each request reaches the token source only while a store is
// connected with OIDC, and only a token that verifies is used.
func TestGoCDNVercelOIDCHeader(t *testing.T) {
	prev := gocdnVercelOIDC
	t.Cleanup(func() { gocdnVercelOIDC = prev })
	var offered, issuerHits atomic.Int32
	gocdnVercelOIDC = &gocdn.VercelOIDC{
		Getenv: func(string) string { return "" },
		HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			issuerHits.Add(1)
			return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody, Request: r}, nil
		})},
		IssuerOK: func(u *url.URL) bool { offered.Add(1); return u.Host == "oidc.vercel.com" },
	}
	ts, c, _ := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	tok := gocdnTestJWT(map[string]any{"iss": "https://oidc.vercel.com/team", "exp": time.Now().Add(time.Hour).Unix()})
	send := func() {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/", nil)
		req.Header.Set(gocdn.OIDCHeader, tok)
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	t.Setenv(gocdnBlobTokenEnv, "")
	t.Setenv(gocdnBlobStoreEnv, "")
	send()
	time.Sleep(100 * time.Millisecond)
	if offered.Load() != 0 {
		t.Fatal("the header is checked without a store connected with OIDC")
	}
	t.Setenv(gocdnBlobStoreEnv, "store_abc")
	send()
	deadline := time.Now().Add(3 * time.Second)
	for gocdnVercelOIDC.Wants(tok) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if offered.Load() == 0 || issuerHits.Load() == 0 {
		t.Fatal("the header token was not checked")
	}
	if _, err := gocdnVercelOIDC.Token(); err == nil {
		t.Fatal("a token whose keys could not be fetched is used")
	}
}
