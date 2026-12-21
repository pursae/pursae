package gocdn

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Vercel Blob stores connected since June 2026 authenticate with Vercel's OIDC token instead of a
// read-write token: the project gets BLOB_STORE_ID (and no BLOB_READ_WRITE_TOKEN), and every API
// call carries "Authorization: Bearer <OIDC JWT>" with the store in x-vercel-blob-store-id, as
// @vercel/blob 2.9.0 does (resolveBlobAuth / requestApi). The token is short-lived (hours) and
// reaches a deployment in one of three ways, tried in this order:
//
//	VERCEL_OIDC_TOKEN_FILE  a file Vercel refreshes (read again on every call)
//	VERCEL_OIDC_TOKEN       the variable (build time, `vercel env pull`, some runtimes)
//	x-vercel-oidc-token     the header Vercel adds to each request a function receives
//
// The two first come from the platform and are taken as they are (while not expired). The header
// arrives with a request, so a visitor could send one of their own: it is kept only when its RS256
// signature checks against the JWKS of Vercel's issuer (https://oidc.vercel.com), it has not
// expired, and it was issued to this project. VERCEL_PROJECT_ID names the project when it is set;
// otherwise the first header token that verifies pins the project, and a token for another project
// cannot replace it while the pinned one is valid (once it has expired, the next token that verifies
// pins again, so a stranger's token sent first stops uploads for its lifetime at most). Work that runs
// without a request (housekeeping) uses the last good header token while it is valid. A check that
// could not reach the issuer (network, a rotated key) does not count against the token: it is tried
// again after oidcRetryAfter.

// BlobStoreIDEnv is the variable Vercel sets when a Blob store is connected with OIDC.
const BlobStoreIDEnv = "BLOB_STORE_ID"

// NormalizeBlobStoreID turns BLOB_STORE_ID ("store_<id>" or "<id>") into the store id the API and
// the blob host use; "" when it is not one.
func NormalizeBlobStoreID(id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	id = strings.TrimPrefix(id, "store_")
	if id == "" || len(id) > 64 {
		return ""
	}
	for _, r := range id {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return ""
		}
	}
	return id
}

// OIDCHeader is the request header Vercel puts the OIDC token in.
const OIDCHeader = "X-Vercel-Oidc-Token"

// oidcIssuerHost is the only host a header token's issuer (and its keys) may live on.
const oidcIssuerHost = "oidc.vercel.com"

// oidcExpiryMargin: a token that expires sooner is not used (an upload may take a while).
const oidcExpiryMargin = time.Minute

// oidcRetryAfter is how long after a check that could not finish (the issuer unreachable, a key not
// published yet) no header token is checked.
const oidcRetryAfter = 30 * time.Second

// oidcRetryable marks a check that failed for a reason outside the token: it is not rejected for it.
type oidcRetryable struct{ error }

func (e oidcRetryable) Unwrap() error { return e.error }

// VercelOIDC hands out the current Vercel OIDC token. The zero value reads the real environment
// and Vercel's issuer; tests set the fields.
type VercelOIDC struct {
	// Getenv replaces os.Getenv; ReadFile replaces os.ReadFile.
	Getenv   func(string) string
	ReadFile func(string) ([]byte, error)
	// HTTP fetches the issuer's discovery document and keys (default: a client with a timeout).
	HTTP *http.Client
	Now  func() time.Time
	// IssuerOK replaces the check that the issuer is https://oidc.vercel.com[/<team>] (tests).
	IssuerOK func(*url.URL) bool

	mu       sync.Mutex
	header   string    // the last header token that verified
	headerTo time.Time // its expiry
	rejected string    // the last header token that did not (not tried again)
	retryAt  time.Time // no header token is checked before (oidcRetryAfter)
	keys     map[string]oidcKeySet
	busy     atomic.Bool
}

type oidcKeySet struct {
	keys    map[string]*rsa.PublicKey
	fetched time.Time
}

func (v *VercelOIDC) getenv(k string) string {
	if v.Getenv != nil {
		return v.Getenv(k)
	}
	return os.Getenv(k)
}

func (v *VercelOIDC) now() time.Time {
	if v.Now != nil {
		return v.Now()
	}
	return time.Now()
}

func (v *VercelOIDC) http() *http.Client {
	if v.HTTP != nil {
		return v.HTTP
	}
	return &http.Client{Timeout: 10 * time.Second}
}

// usable reports whether a token's exp (when it has one) leaves the margin.
func (v *VercelOIDC) usable(tok string) bool {
	if tok == "" {
		return false
	}
	c, err := oidcClaimsOf(tok)
	if err != nil || c.Exp == 0 {
		return err == nil // a platform token without exp: let the API decide
	}
	return v.now().Add(oidcExpiryMargin).Before(time.Unix(c.Exp, 0))
}

// Token is the token to send now.
func (v *VercelOIDC) Token() (string, error) {
	if f := strings.TrimSpace(v.getenv("VERCEL_OIDC_TOKEN_FILE")); f != "" {
		read := v.ReadFile
		if read == nil {
			read = os.ReadFile
		}
		if b, err := read(f); err == nil {
			if t := strings.TrimSpace(string(b)); v.usable(t) {
				return t, nil
			}
		}
	}
	if t := strings.TrimSpace(v.getenv("VERCEL_OIDC_TOKEN")); v.usable(t) {
		return t, nil
	}
	v.mu.Lock()
	t, to := v.header, v.headerTo
	v.mu.Unlock()
	if t != "" && v.now().Add(oidcExpiryMargin).Before(to) {
		return t, nil
	}
	return "", errors.New("no Vercel OIDC token yet: Vercel passes it with each request (x-vercel-oidc-token) or in VERCEL_OIDC_TOKEN; " +
		"open the site once, or add a read-write token (BLOB_READ_WRITE_TOKEN) to the store's connection")
}

// Wants reports whether a header token should be checked: none is kept, or the kept one expires
// within ten minutes, and this one is new.
func (v *VercelOIDC) Wants(tok string) bool {
	if tok == "" || len(tok) > 8<<10 {
		return false
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if tok == v.header || tok == v.rejected || v.now().Before(v.retryAt) {
		return false
	}
	return v.header == "" || v.now().Add(10*time.Minute).After(v.headerTo)
}

// Offer checks a token taken from a request header in the background and keeps it when it
// verifies. Only one check runs at a time; the request does not wait.
func (v *VercelOIDC) Offer(tok string) {
	if !v.Wants(tok) || !v.busy.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer v.busy.Store(false)
		_ = v.Accept(context.Background(), tok)
	}()
}

// Accept verifies a header token and keeps it when it expires later than the one already kept, and
// only when it is for the same project (or the kept one is no longer usable). Errors are returned for
// tests; Offer drops them.
func (v *VercelOIDC) Accept(ctx context.Context, tok string) error {
	exp, err := v.verify(ctx, tok)
	v.mu.Lock()
	defer v.mu.Unlock()
	if err != nil {
		var retry oidcRetryable
		if errors.As(err, &retry) {
			v.retryAt = v.now().Add(oidcRetryAfter)
		} else {
			v.rejected = tok
		}
		return err
	}
	if v.header != "" && v.now().Add(oidcExpiryMargin).Before(v.headerTo) {
		kept, kerr := oidcClaimsOf(v.header)
		next, nerr := oidcClaimsOf(tok)
		if kerr != nil || nerr != nil || next.ProjectID != kept.ProjectID {
			v.rejected = tok
			return errors.New("OIDC token: issued to another project")
		}
	}
	if exp.After(v.headerTo) {
		v.header, v.headerTo = tok, exp
	}
	return nil
}

type oidcClaims struct {
	Iss       string `json:"iss"`
	Exp       int64  `json:"exp"`
	Nbf       int64  `json:"nbf"`
	ProjectID string `json:"project_id"`
}

func oidcClaimsOf(tok string) (oidcClaims, error) {
	var c oidcClaims
	p := strings.Split(tok, ".")
	if len(p) != 3 {
		return c, errors.New("not a JWT")
	}
	b, err := base64.RawURLEncoding.DecodeString(p[1])
	if err != nil {
		return c, errors.New("not a JWT")
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, errors.New("not a JWT")
	}
	return c, nil
}

// issuerOK: https://oidc.vercel.com or https://oidc.vercel.com/<team slug>, nothing else.
func (v *VercelOIDC) issuerOK(u *url.URL) bool {
	if v.IssuerOK != nil {
		return v.IssuerOK(u)
	}
	if u.Scheme != "https" || u.Host != oidcIssuerHost || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	path := strings.Trim(u.Path, "/")
	if path == "" {
		return true
	}
	for _, r := range path {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

func (v *VercelOIDC) verify(ctx context.Context, tok string) (time.Time, error) {
	p := strings.Split(tok, ".")
	if len(p) != 3 {
		return time.Time{}, errors.New("not a JWT")
	}
	var h struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	hb, err := base64.RawURLEncoding.DecodeString(p[0])
	if err != nil || json.Unmarshal(hb, &h) != nil {
		return time.Time{}, errors.New("not a JWT")
	}
	if h.Alg != "RS256" {
		return time.Time{}, fmt.Errorf("OIDC token: alg %q not accepted", h.Alg)
	}
	c, err := oidcClaimsOf(tok)
	if err != nil {
		return time.Time{}, err
	}
	now := v.now()
	exp := time.Unix(c.Exp, 0)
	switch {
	case c.Exp == 0 || !now.Add(oidcExpiryMargin).Before(exp):
		return time.Time{}, errors.New("OIDC token: expired or no exp")
	case c.Nbf != 0 && now.Add(time.Minute).Before(time.Unix(c.Nbf, 0)):
		return time.Time{}, errors.New("OIDC token: not valid yet")
	}
	if pid := strings.TrimSpace(v.getenv("VERCEL_PROJECT_ID")); pid != "" && c.ProjectID != pid {
		return time.Time{}, errors.New("OIDC token: issued to another project")
	}
	iss, err := url.Parse(c.Iss)
	if err != nil || !v.issuerOK(iss) {
		return time.Time{}, fmt.Errorf("OIDC token: issuer %q not accepted", c.Iss)
	}
	sig, err := base64.RawURLEncoding.DecodeString(p[2])
	if err != nil {
		return time.Time{}, errors.New("not a JWT")
	}
	key, err := v.key(ctx, iss, h.Kid)
	if err != nil {
		return time.Time{}, err
	}
	sum := sha256.Sum256([]byte(p[0] + "." + p[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, sum[:], sig); err != nil {
		return time.Time{}, errors.New("OIDC token: bad signature")
	}
	return exp, nil
}

// key finds the issuer's signing key: the keys are kept an hour, and fetched again (at most once a
// minute) when a token names a key not among them (rotation).
func (v *VercelOIDC) key(ctx context.Context, iss *url.URL, kid string) (*rsa.PublicKey, error) {
	is := strings.TrimRight(iss.String(), "/")
	now := v.now()
	v.mu.Lock()
	set, ok := v.keys[is]
	v.mu.Unlock()
	if k := set.keys[kid]; ok && k != nil && now.Sub(set.fetched) < time.Hour {
		return k, nil
	}
	if ok && now.Sub(set.fetched) < time.Minute {
		return nil, oidcRetryable{errors.New("OIDC token: unknown signing key")}
	}
	keys, err := v.fetchKeys(ctx, iss)
	if err != nil {
		return nil, oidcRetryable{err}
	}
	v.mu.Lock()
	if v.keys == nil {
		v.keys = map[string]oidcKeySet{}
	}
	v.keys[is] = oidcKeySet{keys: keys, fetched: now}
	v.mu.Unlock()
	if k := keys[kid]; k != nil {
		return k, nil
	}
	return nil, oidcRetryable{errors.New("OIDC token: unknown signing key")} // published a little later after a rotation
}

func (v *VercelOIDC) getJSON(ctx context.Context, u string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	resp, err := v.http().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("OIDC: %s answered %d", u, resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
}

// fetchKeys reads the issuer's discovery document and the RSA keys of its jwks_uri, which must be
// on the issuer's host.
func (v *VercelOIDC) fetchKeys(ctx context.Context, iss *url.URL) (map[string]*rsa.PublicKey, error) {
	var disc struct {
		Issuer  string `json:"issuer"`
		JWKSURI string `json:"jwks_uri"`
	}
	if err := v.getJSON(ctx, strings.TrimRight(iss.String(), "/")+"/.well-known/openid-configuration", &disc); err != nil {
		return nil, err
	}
	ju, err := url.Parse(disc.JWKSURI)
	if err != nil || ju.Scheme != iss.Scheme || ju.Host != iss.Host {
		return nil, errors.New("OIDC: the issuer's jwks_uri is not on its host")
	}
	if strings.TrimRight(disc.Issuer, "/") != strings.TrimRight(iss.String(), "/") {
		return nil, errors.New("OIDC: the discovery document names another issuer")
	}
	var set struct {
		Keys []struct {
			Kty, Kid, Use, Alg, N, E string
		} `json:"keys"`
	}
	if err := v.getJSON(ctx, ju.String(), &set); err != nil {
		return nil, err
	}
	out := map[string]*rsa.PublicKey{}
	for _, k := range set.Keys {
		if k.Kty != "RSA" || (k.Use != "" && k.Use != "sig") || (k.Alg != "" && k.Alg != "RS256") {
			continue
		}
		nb, err1 := base64.RawURLEncoding.DecodeString(k.N)
		eb, err2 := base64.RawURLEncoding.DecodeString(k.E)
		if err1 != nil || err2 != nil || len(eb) == 0 || len(eb) > 4 || len(nb) < 256 {
			continue
		}
		e := 0
		for _, b := range eb {
			e = e<<8 | int(b)
		}
		out[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(nb), E: e}
	}
	if len(out) == 0 {
		return nil, errors.New("OIDC: the issuer publishes no RSA signing key")
	}
	return out, nil
}
