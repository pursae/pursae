package gocdn

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"wpgo/internal/gocdn/blobfake"
)

func TestNormalizeBlobStoreID(t *testing.T) {
	for in, want := range map[string]string{
		"store_AbC123": "abc123", "abc123": "abc123", " store_x9 ": "x9",
		"": "", "store_": "", "store_a-b": "", "a/b": "", strings.Repeat("a", 65): "",
	} {
		if got := NormalizeBlobStoreID(in); got != want {
			t.Errorf("NormalizeBlobStoreID(%q) = %q, want %q", in, got, want)
		}
	}
}

// oidcIssuer is a fake Vercel issuer: discovery document, JWKS and a signer.
type oidcIssuer struct {
	*httptest.Server
	key *rsa.PrivateKey
	kid string
}

func newOIDCIssuer(t *testing.T) *oidcIssuer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	is := &oidcIssuer{key: key, kid: "k1"}
	mux := http.NewServeMux()
	mux.HandleFunc("/team/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"issuer": is.URL + "/team", "jwks_uri": is.URL + "/team/.well-known/jwks"})
	})
	mux.HandleFunc("/team/.well-known/jwks", func(w http.ResponseWriter, r *http.Request) {
		e := big.NewInt(int64(key.E)).Bytes()
		json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "kid": is.kid, "use": "sig", "alg": "RS256",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(e),
		}}})
	})
	is.Server = httptest.NewServer(mux)
	t.Cleanup(is.Close)
	return is
}

func (is *oidcIssuer) sign(t *testing.T, key *rsa.PrivateKey, alg string, claims map[string]any) string {
	t.Helper()
	h, _ := json.Marshal(map[string]string{"alg": alg, "kid": is.kid, "typ": "JWT"})
	c, _ := json.Marshal(claims)
	in := base64.RawURLEncoding.EncodeToString(h) + "." + base64.RawURLEncoding.EncodeToString(c)
	sum := sha256.Sum256([]byte(in))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return in + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func unsignedJWT(claims map[string]any) string {
	c, _ := json.Marshal(claims)
	return base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256"}`)) + "." + base64.RawURLEncoding.EncodeToString(c) + ".c2ln"
}

func TestVercelOIDCSources(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	env := map[string]string{}
	files := map[string]string{}
	v := &VercelOIDC{
		Getenv: func(k string) string { return env[k] },
		ReadFile: func(p string) ([]byte, error) {
			if s, ok := files[p]; ok {
				return []byte(s), nil
			}
			return nil, errors.New("no file")
		},
		Now: func() time.Time { return now },
	}
	if _, err := v.Token(); err == nil || !strings.Contains(err.Error(), "no Vercel OIDC token") {
		t.Fatalf("no source: %v", err)
	}
	fresh := unsignedJWT(map[string]any{"exp": now.Add(time.Hour).Unix(), "n": "env"})
	stale := unsignedJWT(map[string]any{"exp": now.Add(30 * time.Second).Unix()})
	env["VERCEL_OIDC_TOKEN"] = stale
	if _, err := v.Token(); err == nil {
		t.Fatal("a token about to expire was used")
	}
	env["VERCEL_OIDC_TOKEN"] = fresh
	if tok, err := v.Token(); err != nil || tok != fresh {
		t.Fatalf("env: %q %v", tok, err)
	}
	fromFile := unsignedJWT(map[string]any{"exp": now.Add(time.Hour).Unix(), "n": "file"})
	env["VERCEL_OIDC_TOKEN_FILE"] = "/run/token"
	files["/run/token"] = fromFile + "\n"
	if tok, _ := v.Token(); tok != fromFile {
		t.Fatalf("the file does not come first: %q", tok)
	}
	files["/run/token"] = stale // refreshed late: fall back to the variable
	if tok, _ := v.Token(); tok != fresh {
		t.Fatalf("an expired file token was used: %q", tok)
	}
}

func TestVercelOIDCHeaderToken(t *testing.T) {
	is := newOIDCIssuer(t)
	now := time.Now()
	env := map[string]string{"VERCEL_PROJECT_ID": "prj_1"}
	newV := func() *VercelOIDC {
		return &VercelOIDC{
			Getenv:   func(k string) string { return env[k] },
			HTTP:     is.Client(),
			Now:      func() time.Time { return now },
			IssuerOK: func(u *url.URL) bool { return u.Scheme+"://"+u.Host == is.URL },
		}
	}
	claims := func(m map[string]any) map[string]any {
		c := map[string]any{"iss": is.URL + "/team", "exp": now.Add(time.Hour).Unix(), "project_id": "prj_1"}
		for k, v := range m {
			c[k] = v
		}
		return c
	}
	ctx := context.Background()
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	for name, tok := range map[string]string{
		"forged signature": is.sign(t, other, "RS256", claims(nil)),
		"alg none":         is.sign(t, is.key, "none", claims(nil)),
		"alg HS256":        is.sign(t, is.key, "HS256", claims(nil)),
		"expired":          is.sign(t, is.key, "RS256", claims(map[string]any{"exp": now.Add(-time.Minute).Unix()})),
		"other project":    is.sign(t, is.key, "RS256", claims(map[string]any{"project_id": "prj_2"})),
		"other issuer":     is.sign(t, is.key, "RS256", claims(map[string]any{"iss": "https://evil.example/team"})),
		"not a JWT":        "abc",
	} {
		v := newV()
		if err := v.Accept(ctx, tok); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if _, err := v.Token(); err == nil {
			t.Errorf("%s: kept", name)
		}
	}

	v := newV()
	good := is.sign(t, is.key, "RS256", claims(nil))
	if !v.Wants(good) {
		t.Fatal("a new token is not wanted")
	}
	if err := v.Accept(ctx, good); err != nil {
		t.Fatalf("good token: %v", err)
	}
	if tok, err := v.Token(); err != nil || tok != good {
		t.Fatalf("Token = %q, %v", tok, err)
	}
	if v.Wants(good) {
		t.Error("the kept token is checked again")
	}
	if v.Wants(is.sign(t, is.key, "RS256", claims(map[string]any{"n": 2}))) {
		t.Error("another token is checked while the kept one has long to live")
	}
	// A shorter-lived token does not replace a longer-lived one.
	short := is.sign(t, is.key, "RS256", claims(map[string]any{"exp": now.Add(20 * time.Minute).Unix()}))
	if err := v.Accept(ctx, short); err != nil {
		t.Fatal(err)
	}
	if tok, _ := v.Token(); tok != good {
		t.Error("a shorter-lived token replaced the kept one")
	}
	// The platform's own token comes before a header token.
	envTok := unsignedJWT(map[string]any{"exp": now.Add(time.Hour).Unix()})
	env["VERCEL_OIDC_TOKEN"] = envTok
	if tok, _ := v.Token(); tok != envTok {
		t.Error("VERCEL_OIDC_TOKEN does not come before the header token")
	}
}

// With VERCEL_PROJECT_ID unset, the first header token that verifies is this deployment's
// credential. A longer-lived token for another project must not replace it; a longer-lived token
// for the same project still does.
func TestVercelOIDCForeignProjectWithoutEnv(t *testing.T) {
	is := newOIDCIssuer(t)
	now := time.Now()
	v := &VercelOIDC{
		Getenv:   func(string) string { return "" },
		HTTP:     is.Client(),
		Now:      func() time.Time { return now },
		IssuerOK: func(u *url.URL) bool { return u.Scheme+"://"+u.Host == is.URL },
	}
	claims := func(project string, exp time.Time) map[string]any {
		return map[string]any{"iss": is.URL + "/team", "exp": exp.Unix(), "project_id": project}
	}
	ctx := context.Background()
	ours := is.sign(t, is.key, "RS256", claims("prj_1", now.Add(time.Hour)))
	if err := v.Accept(ctx, ours); err != nil {
		t.Fatalf("deployment token: %v", err)
	}
	foreign := is.sign(t, is.key, "RS256", claims("prj_2", now.Add(3*time.Hour)))
	if err := v.Accept(ctx, foreign); err == nil {
		t.Fatal("a token from another project was accepted")
	}
	if tok, err := v.Token(); err != nil || tok != ours {
		t.Fatalf("Token = %q, %v; a foreign project replaced the deployment credential", tok, err)
	}
	later := is.sign(t, is.key, "RS256", claims("prj_1", now.Add(2*time.Hour)))
	if err := v.Accept(ctx, later); err != nil {
		t.Fatalf("same project: %v", err)
	}
	if tok, _ := v.Token(); tok != later {
		t.Fatal("a longer-lived token for the same project was not kept")
	}
	// Once the pinned token has expired, the next one that verifies pins the project again: a stranger's
	// token sent first stops the uploads for its lifetime at most, not until a restart.
	now = now.Add(2 * time.Hour)
	next := is.sign(t, is.key, "RS256", claims("prj_3", now.Add(time.Hour)))
	if err := v.Accept(ctx, next); err != nil {
		t.Fatalf("after the pinned token expired: %v", err)
	}
	if tok, err := v.Token(); err != nil || tok != next {
		t.Fatalf("Token = %q, %v", tok, err)
	}
}

type oidcRoundTrip func(*http.Request) (*http.Response, error)

func (f oidcRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// A check that cannot reach the issuer does not reject the token: once the network is back, the same
// token is checked again and kept.
func TestVercelOIDCTransientFailure(t *testing.T) {
	is := newOIDCIssuer(t)
	now := time.Now()
	var down atomic.Bool
	down.Store(true)
	base := is.Client().Transport
	v := &VercelOIDC{
		Getenv: func(string) string { return "" },
		HTTP: &http.Client{Transport: oidcRoundTrip(func(r *http.Request) (*http.Response, error) {
			if down.Load() {
				return nil, errors.New("dial tcp: i/o timeout")
			}
			return base.RoundTrip(r)
		})},
		Now:      func() time.Time { return now },
		IssuerOK: func(u *url.URL) bool { return u.Scheme+"://"+u.Host == is.URL },
	}
	tok := is.sign(t, is.key, "RS256", map[string]any{"iss": is.URL + "/team", "exp": now.Add(time.Hour).Unix(), "project_id": "prj_1"})
	if !v.Wants(tok) {
		t.Fatal("a new token is not wanted")
	}
	if err := v.Accept(context.Background(), tok); err == nil {
		t.Fatal("accepted without the issuer's keys")
	}
	if v.Wants(tok) {
		t.Error("checked again at once: the issuer is not given a pause")
	}
	down.Store(false)
	now = now.Add(oidcRetryAfter + time.Second)
	if !v.Wants(tok) {
		t.Fatal("the token is rejected for good after a network error")
	}
	if err := v.Accept(context.Background(), tok); err != nil {
		t.Fatal(err)
	}
	if got, err := v.Token(); err != nil || got != tok {
		t.Fatalf("Token = %q, %v", got, err)
	}
}

func TestVercelOIDCIssuerCheck(t *testing.T) {
	v := &VercelOIDC{}
	for iss, ok := range map[string]bool{
		"https://oidc.vercel.com":               true,
		"https://oidc.vercel.com/my-team":       true,
		"http://oidc.vercel.com/my-team":        false,
		"https://oidc.vercel.com.evil.com/team": false,
		"https://user@oidc.vercel.com/team":     false,
		"https://oidc.vercel.com/a/../b":        false,
		"https://oidc.vercel.com/team?x=1":      false,
		"https://127.0.0.1/team":                false,
	} {
		u, err := url.Parse(iss)
		if err != nil {
			t.Fatal(err)
		}
		if got := v.issuerOK(u); got != ok {
			t.Errorf("issuerOK(%s) = %v, want %v", iss, got, ok)
		}
	}
}

// A client of a store connected with OIDC sends the current OIDC token, and the store id in its
// header, on every call; without a token it fails with the reason.
func TestBlobClientOIDC(t *testing.T) {
	f := blobfake.New("oidcstore", true)
	t.Cleanup(f.Close)
	f.OIDCToken = "eyJ.oidc.token"
	tok, tokErr := f.OIDCToken, error(nil)
	c := &Client{Kind: KindVercelBlob, Endpoint: f.API(), BlobContentBase: f.ContentBase(), Bucket: "oidcstore", BlobPublic: true,
		BlobOIDC: func() (string, error) { return tok, tokErr }}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := c.Put(ctx, "a/b.txt", []byte("hi"), PutOptions{ContentType: "text/plain"}); err != nil {
		t.Fatalf("put: %v", err)
	}
	if _, err := c.Head(ctx, "a/b.txt"); err != nil {
		t.Fatalf("head: %v", err)
	}
	if len(f.Errors) > 0 {
		t.Fatalf("protocol errors: %v", f.Errors)
	}
	tok, tokErr = "", errors.New("no Vercel OIDC token yet")
	if err := c.Put(ctx, "a/c.txt", []byte("x"), PutOptions{}); err == nil || !strings.Contains(err.Error(), "no Vercel OIDC token") {
		t.Fatalf("put without a token: %v", err)
	}
	if err := (&Client{Kind: KindVercelBlob, Bucket: "x"}).Validate(); err == nil || !strings.Contains(err.Error(), "BLOB_STORE_ID") {
		t.Fatalf("validate without token or OIDC: %v", err)
	}
}
