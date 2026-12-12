package server

import (
	"bufio"
	"bytes"
	"net"
	"net/http"
	"strings"

	"wpgo/internal/cspnonce"
)

// CSP script nonces.
//
// Everything that emits a trusted <script> (templates, Go emitters, plugin script tags, the page
// cache's loaders) writes the per-process placeholder cspPH, via cspNonceAttr / the cspNonce
// template function. The outermost handler (Handler) swaps the placeholder for a fresh random
// nonce in every response, headers and text bodies alike, so:
//
//   - every response, a page-cache hit included, carries its own nonce: the cache stores the
//     placeholder, never a nonce (its entries remember which placeholder they hold, and entries of
//     another process are not served);
//   - the placeholder never leaves the server, so content cannot carry a <script nonce="…"> that
//     would be promoted to a valid nonce. A nonce is generated at the outermost layer, after all
//     content was rendered, and nothing that renders content knows it.
//
// The nonce is added only where a trusted script is written, never by rewriting the finished page:
// that would also bless a script injected through a request, a plugin or a bug. Scripts stored by an
// unfiltered_html administrator get it where the stored value is read (csp_trusted.go).

// cspPH is this process's placeholder (internal/cspnonce).
var cspPH = cspnonce.Placeholder

func newCSPNonce() string { return cspnonce.New() }

// cspNonceAttr is the nonce attribute for a trusted <script> (with its leading space).
func cspNonceAttr() string { return cspnonce.Attr() }

// cspNonceSource is the CSP source expression that matches the response's nonce.
func cspNonceSource() string { return "'nonce-" + cspPH + "'" }

// cspHeaders are the policy headers whose nonce must match the body.
var cspHeaders = []string{"Content-Security-Policy", "Content-Security-Policy-Report-Only"}

// nonceWriter swaps the placeholder for the response's nonce in the headers and in text bodies.
type nonceWriter struct {
	w           http.ResponseWriter
	ph, nonce   []byte
	wroteHeader bool
	hijacked    bool
	swap        bool
	tail        []byte // bytes held back because they may be the start of a placeholder
}

func newNonceWriter(w http.ResponseWriter) *nonceWriter {
	return &nonceWriter{w: w, ph: []byte(cspPH), nonce: []byte(newCSPNonce())}
}

func (nw *nonceWriter) Header() http.Header { return nw.w.Header() }

// CSPNonce is the nonce this response carries in place of the placeholder (cspnonce.Source): the
// page cache builds its precompressed nonced bodies with it.
func (nw *nonceWriter) CSPNonce() string { return string(nw.nonce) }

// Unwrap lets http.ResponseController reach the underlying writer.
func (nw *nonceWriter) Unwrap() http.ResponseWriter { return nw.w }

// Hijack hands the connection over (websocket upgrades); nothing is written through nw afterwards.
func (nw *nonceWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(nw.w).Hijack()
	if err == nil {
		nw.hijacked = true
	}
	return conn, rw, err
}

func (nw *nonceWriter) WriteHeader(code int) {
	if nw.wroteHeader {
		return
	}
	nw.wroteHeader = true
	h := nw.w.Header()
	ph, nonce := string(nw.ph), string(nw.nonce)
	for k, vs := range h {
		for i, v := range vs {
			if strings.Contains(v, ph) {
				vs[i] = strings.ReplaceAll(v, ph, nonce)
			}
		}
		h[k] = vs
	}
	if code == http.StatusNotModified {
		// The browser keeps the body it has, with the nonce it was sent; a 304's headers replace
		// the stored ones, so a new nonce here would no longer match that body.
		for _, k := range cspHeaders {
			h.Del(k)
		}
	}
	nw.swap = h.Get("Content-Encoding") == "" && nonceSwapType(h.Get("Content-Type"))
	nw.w.WriteHeader(code)
}

// nonceSwapType reports whether a body of this type may hold a placeholder: markup, scripts and
// JSON (rendered fragments). Media and archives are passed through untouched.
func nonceSwapType(ct string) bool {
	if ct == "" {
		return true // sniffed later: assume text
	}
	// Event streams too (MCP over SSE carries rendered content): an event ends in "\n", never part of
	// a placeholder, so nothing of it is held back.
	return compressibleType(ct) || strings.HasPrefix(strings.ToLower(strings.TrimSpace(ct)), "text/event-stream")
}

func (nw *nonceWriter) Write(b []byte) (int, error) {
	if !nw.wroteHeader {
		nw.WriteHeader(http.StatusOK)
	}
	if !nw.swap {
		return nw.w.Write(b)
	}
	data := b
	if len(nw.tail) > 0 {
		data = append(nw.tail, b...)
		nw.tail = nil
	}
	if bytes.Contains(data, nw.ph) {
		data = bytes.ReplaceAll(data, nw.ph, nw.nonce)
	}
	keep := partialSuffix(data, nw.ph)
	if keep > 0 {
		nw.tail = append([]byte(nil), data[len(data)-keep:]...)
		data = data[:len(data)-keep]
	}
	if len(data) > 0 {
		if _, err := nw.w.Write(data); err != nil { //nolint:gosec // G705: passes the handler's own response through
			return 0, err
		}
	}
	return len(b), nil
}

// partialSuffix is the length of the longest proper prefix of ph that data ends with.
func partialSuffix(data, ph []byte) int {
	n := len(ph) - 1
	if n > len(data) {
		n = len(data)
	}
	for ; n > 0; n-- {
		if bytes.HasSuffix(data, ph[:n]) {
			return n
		}
	}
	return 0
}

// Flush sends what was written so far. Up to len(placeholder)-1 trailing bytes stay held back
// when they could be the start of a placeholder.
func (nw *nonceWriter) Flush() {
	if !nw.wroteHeader {
		nw.WriteHeader(http.StatusOK)
	}
	if f, ok := nw.w.(http.Flusher); ok {
		f.Flush()
	}
}

// close writes the held-back bytes at the end of the response.
func (nw *nonceWriter) close() {
	if nw.hijacked {
		return
	}
	if !nw.wroteHeader { // a handler that wrote nothing: its headers still need the swap
		nw.WriteHeader(http.StatusOK)
	}
	if len(nw.tail) > 0 {
		_, _ = nw.w.Write(nw.tail)
		nw.tail = nil
	}
}

// CSP modes (the csp_mode option).
const (
	cspModeOff     = "off"     // the old policy only: 'self' 'unsafe-inline'
	cspModeReport  = "report"  // the old policy, plus the nonce policy as Content-Security-Policy-Report-Only
	cspModeEnforce = "enforce" // the nonce policy is enforced
)

// cspReportPath receives the browsers' violation reports (csp_report.go).
const cspReportPath = "/wpgo-csp-report"

// cspMode is the csp_mode option (the page cache stores it with each entry: cache.Options.CSPMode).
func (s *Server) cspMode() string {
	switch m := s.settings.String("csp_mode"); m {
	case cspModeOff, cspModeEnforce:
		return m
	}
	return cspModeReport
}

// cspCacheState is what the page cache stores with each entry (cache.Options.CSPMode): the mode,
// whether stored administrator scripts carry the nonce (csp_trusted.go), and a hash of the allowed
// external sources (csp_extra.go).
func (s *Server) cspCacheState() string {
	st := s.cspMode()
	if s.cspTrustOn() {
		st += ":admin-scripts"
	}
	if _, h := s.cspExtraState(); h != "" {
		st += ":extra-" + h // the allowed external sources (csp_extra.go) are part of the stored header
	}
	if s.cspAdsOn() {
		st += ":ads" // connect-src and font-src open to https: (cspFrontPolicy)
	}
	return st
}

// cspAdsOption is the "Allow third-party ad and analytics scripts" setting (off by default). It
// takes effect only under the enforced nonce policy: there the scripts AdSense or Tag Manager load
// run through 'strict-dynamic', and this opens what they need besides scripts, whose hosts change
// over time: connect-src (measurement, ad verification) and font-src. Images and frames already
// allow https:. It grants no script: what runs is still decided by the nonce.
const cspAdsOption = "csp_ads_analytics"

// cspAdsOn reports whether the front-end policy opens connect-src and font-src to https:.
func (s *Server) cspAdsOn() bool {
	return s.settings != nil && s.settings.Bool(cspAdsOption) && s.cspMode() == cspModeEnforce
}

// cspFrontPolicy is the enforced policy of site pages for mode. Off and report mode send the old
// policy, unchanged since before the nonce policy; enforce sends one script rule, the nonce one
// (cspScriptSrc), with nothing host-based beside it that would block what 'strict-dynamic' allows.
func (s *Server) cspFrontPolicy(mode string) string {
	font, connect := "'self' data:", ""
	if mode == cspModeEnforce && s.cspAdsOn() {
		font, connect = "'self' data: https:", "connect-src 'self' https:; "
	}
	return "default-src 'self'; img-src 'self' data: https:; media-src 'self' https:; " +
		"style-src 'self' 'unsafe-inline'; font-src " + font + "; script-src " + cspScriptSrc(mode, false) + "; " +
		connect + "frame-src 'self' https:; object-src 'none'; base-uri 'self'; frame-ancestors 'self'; form-action 'self'"
}

// cspNonceScriptSrc is the nonce policy's script-src: only scripts carrying the response's nonce, and
// what they load ('strict-dynamic' makes browsers ignore 'self' and host lists; 'self' stays for
// browsers without it). wp-admin's underscore templates still need 'unsafe-eval', and the block
// editor's canvas iframe (a blob: document, which inherits this policy) starts with one fixed inline
// script, allowed by its hash (cspEditorIframeHash).
func cspNonceScriptSrc(admin bool) string {
	src := cspNonceSource() + " 'strict-dynamic' 'self'"
	if admin {
		src += " 'unsafe-eval' " + cspEditorIframeHash
	}
	return src
}

// cspEditorIframeHash is the hash of the inline script that the block editor (block-editor.min.js,
// the React 18 branch of its iframe document) writes into its canvas iframe:
// <script>document.currentScript.parentElement.remove()</script>. It cannot carry a nonce.
const cspEditorIframeHash = "'sha256-ehBD9wGNfnN0flaZIjbVClW1//FJFsATigcdVB4VdMQ='"

// cspStrictScriptSrc is the enforced script-src of site pages: the nonce and 'strict-dynamic', so a
// nonced loader (adsbygoogle.js, gtm.js) may load scripts from hosts nobody can list in advance.
// Browsers that support 'strict-dynamic' ignore https:, 'self' and 'unsafe-inline' (and 'unsafe-inline'
// is ignored by every browser that knows nonces); they are the fallback for older browsers only.
func cspStrictScriptSrc() string {
	return cspNonceSource() + " 'strict-dynamic' https: 'self' 'unsafe-inline'"
}

// cspScriptSrc is the enforced policy's script-src for mode.
func cspScriptSrc(mode string, admin bool) string {
	if mode == cspModeEnforce {
		if !admin {
			return cspStrictScriptSrc()
		}
		return cspNonceScriptSrc(admin)
	}
	if admin {
		return "'self' 'unsafe-inline' 'unsafe-eval'"
	}
	return "'self' 'unsafe-inline'"
}

// cspReportOnly adds the nonce policy as Content-Security-Policy-Report-Only in report mode, and the
// report endpoint to either nonce policy.
func cspReportOnly(h http.Header, mode string, admin bool) {
	switch mode {
	case cspModeReport:
		h.Set("Content-Security-Policy-Report-Only", "script-src "+cspNonceScriptSrc(admin)+"; object-src 'none'; base-uri 'self'; report-uri "+cspReportPath)
	case cspModeEnforce:
		if p := h.Get("Content-Security-Policy"); p != "" {
			h.Set("Content-Security-Policy", p+"; report-uri "+cspReportPath)
		}
	}
}
