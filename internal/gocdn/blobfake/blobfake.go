// Package blobfake is an in-process Vercel Blob store for tests: the API calls GoCDN makes
// (put, head, list, delete, copy and multipart upload under /api/blob) and the store's content
// host (under /content). Every API request's bearer token, x-api-version and store id header are
// checked, and the access header of a write must match the store's access; private content is
// served only with the token. Errors come back as {"error": {"code", "message"}}.
package blobfake

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Object is a stored blob.
type Object struct {
	Body        []byte
	ContentType string
	MaxAge      int // x-cache-control-max-age
	Uploaded    time.Time
	Parts       int // >0 when assembled from a multipart upload
}

type upload struct {
	pathname string
	obj      Object
	parts    map[int][]byte
}

// Server is the fake.
type Server struct {
	*httptest.Server
	Token, Store string
	Public       bool
	// OIDCToken, when set, is accepted as the bearer as well (a store connected with OIDC).
	OIDCToken string

	mu      sync.Mutex
	objects map[string]*Object
	uploads map[string]*upload
	seq     int
	// Errors lists requests that broke the protocol (bad headers, wrong access).
	Errors []string
	// Requests counts API calls by action ("put", "head", "list", "delete", "copy", "mpu-create" …).
	Requests map[string]int
}

// New starts a store; token must look like vercel_blob_rw_<store>_<secret>.
func New(store string, public bool) *Server {
	s := &Server{Token: "vercel_blob_rw_" + store + "_S3cretValue", Store: store, Public: public,
		objects: map[string]*Object{}, uploads: map[string]*upload{}, Requests: map[string]int{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/blob", s.api)
	mux.HandleFunc("/api/blob/", s.api)
	mux.HandleFunc("/content/", s.content)
	s.Server = httptest.NewServer(mux)
	return s
}

// authorized: the read-write token, or the OIDC token when one is set.
func (s *Server) authorized(r *http.Request) bool {
	a := r.Header.Get("Authorization")
	return a == "Bearer "+s.Token || (s.OIDCToken != "" && a == "Bearer "+s.OIDCToken)
}

// API is the API base to give the client.
func (s *Server) API() string { return s.URL + "/api/blob" }

// ContentBase is the content host to give the client.
func (s *Server) ContentBase() string { return s.URL + "/content" }

// Object returns a copy of a blob, or nil.
func (s *Server) Object(pathname string) *Object {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.objects[pathname]
	if o == nil {
		return nil
	}
	c := *o
	c.Body = append([]byte(nil), o.Body...)
	return &c
}

// Keys lists the stored pathnames.
func (s *Server) Keys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for k := range s.objects {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Put stores a blob directly.
func (s *Server) Put(pathname string, body []byte, contentType string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.objects[pathname] = &Object{Body: body, ContentType: contentType, Uploaded: time.Now().UTC()}
}

func (s *Server) fail(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": msg}})
}

func (s *Server) protocol(format string, args ...any) {
	s.Errors = append(s.Errors, fmt.Sprintf(format, args...))
}

func (s *Server) blobURL(pathname string) string {
	return s.ContentBase() + "/" + pathname
}

func (s *Server) meta(pathname string, o *Object) map[string]any {
	return map[string]any{"url": s.blobURL(pathname), "downloadUrl": s.blobURL(pathname) + "?download=1", "pathname": pathname,
		"size": len(o.Body), "contentType": o.ContentType, "uploadedAt": o.Uploaded.Format(time.RFC3339Nano),
		"etag":         `"` + strconv.Itoa(len(o.Body)) + "-" + strconv.FormatInt(o.Uploaded.UnixNano(), 36) + `"`,
		"cacheControl": "public, max-age=" + strconv.Itoa(o.MaxAge)}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// pathnameOf accepts a pathname or a blob URL of this store.
func (s *Server) pathnameOf(v string) string {
	if p, ok := strings.CutPrefix(v, s.ContentBase()+"/"); ok {
		if u, err := url.PathUnescape(p); err == nil {
			return u
		}
		return p
	}
	return v
}

func (s *Server) access() string {
	if s.Public {
		return "public"
	}
	return "private"
}

func (s *Server) api(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.authorized(r) {
		s.fail(w, http.StatusForbidden, "forbidden", "Access denied, please provide a valid token for this resource.")
		return
	}
	if r.Header.Get("X-Api-Version") == "" {
		s.protocol("%s %s: no x-api-version", r.Method, r.URL)
	}
	if r.Header.Get("X-Vercel-Blob-Store-Id") != s.Store {
		s.protocol("%s %s: x-vercel-blob-store-id %q", r.Method, r.URL, r.Header.Get("X-Vercel-Blob-Store-Id"))
	}
	q := r.URL.Query()
	action := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/api/blob"), "/")
	body, _ := io.ReadAll(r.Body)
	checkWrite := func() bool {
		if a := r.Header.Get("X-Vercel-Blob-Access"); a != s.access() {
			s.fail(w, http.StatusBadRequest, "bad_request", "access must be "+s.access())
			return false
		}
		if r.Header.Get("X-Add-Random-Suffix") != "0" {
			s.protocol("%s %s: random suffix not turned off", r.Method, r.URL)
		}
		p := q.Get("pathname")
		if p == "" || strings.Contains(p, "//") || len(p) > 950 {
			s.fail(w, http.StatusBadRequest, "bad_request", "bad pathname")
			return false
		}
		if _, exists := s.objects[p]; exists && r.Header.Get("X-Allow-Overwrite") != "1" {
			s.fail(w, http.StatusBadRequest, "bad_request", "This blob already exists")
			return false
		}
		return true
	}
	newObj := func() Object {
		o := Object{ContentType: r.Header.Get("X-Content-Type"), Uploaded: time.Now().UTC()}
		o.MaxAge, _ = strconv.Atoi(r.Header.Get("X-Cache-Control-Max-Age"))
		if o.ContentType == "" {
			o.ContentType = "application/octet-stream"
		}
		return o
	}
	switch {
	case action == "" && r.Method == http.MethodPut && q.Get("fromUrl") != "":
		s.Requests["copy"]++
		if !checkWrite() {
			return
		}
		src := s.objects[s.pathnameOf(q.Get("fromUrl"))]
		if src == nil {
			s.fail(w, http.StatusNotFound, "not_found", "The requested blob does not exist")
			return
		}
		o := newObj()
		o.Body = append([]byte(nil), src.Body...)
		s.objects[q.Get("pathname")] = &o
		writeJSON(w, s.meta(q.Get("pathname"), &o))
	case action == "" && r.Method == http.MethodPut:
		s.Requests["put"]++
		if !checkWrite() {
			return
		}
		o := newObj()
		o.Body = body
		s.objects[q.Get("pathname")] = &o
		writeJSON(w, s.meta(q.Get("pathname"), &o))
	case action == "" && r.Method == http.MethodGet && q.Has("url"):
		s.Requests["head"]++
		p := s.pathnameOf(q.Get("url"))
		o := s.objects[p]
		if o == nil {
			s.fail(w, http.StatusNotFound, "not_found", "The requested blob does not exist")
			return
		}
		writeJSON(w, s.meta(p, o))
	case action == "" && r.Method == http.MethodGet:
		s.Requests["list"]++
		s.list(w, q)
	case action == "delete" && r.Method == http.MethodPost:
		s.Requests["delete"]++
		var x struct {
			URLs []string `json:"urls"`
		}
		if json.Unmarshal(body, &x) != nil || len(x.URLs) == 0 {
			s.fail(w, http.StatusBadRequest, "bad_request", "urls")
			return
		}
		for _, u := range x.URLs {
			delete(s.objects, s.pathnameOf(u))
		}
		writeJSON(w, map[string]any{})
	case action == "mpu" && r.Method == http.MethodPost:
		s.mpu(w, r, q, body, checkWrite, newObj)
	default:
		s.fail(w, http.StatusBadRequest, "bad_request", "unknown call "+r.Method+" "+r.URL.String())
	}
}

func (s *Server) list(w http.ResponseWriter, q url.Values) {
	prefix := q.Get("prefix")
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = 1000
	}
	folded := q.Get("mode") == "folded"
	var keys []string
	folders := map[string]bool{}
	for k := range s.objects {
		if !strings.HasPrefix(k, prefix) {
			continue
		}
		if folded {
			if i := strings.Index(k[len(prefix):], "/"); i >= 0 {
				folders[k[:len(prefix)+i+1]] = true
				continue
			}
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	start := 0
	if c := q.Get("cursor"); c != "" {
		start, _ = strconv.Atoi(c)
	}
	end := min(start+limit, len(keys))
	if start > len(keys) {
		start = len(keys)
	}
	blobs := []map[string]any{}
	for _, k := range keys[start:end] {
		blobs = append(blobs, s.meta(k, s.objects[k]))
	}
	out := map[string]any{"blobs": blobs, "hasMore": end < len(keys)}
	if end < len(keys) {
		out["cursor"] = strconv.Itoa(end)
	}
	if folded {
		var fs []string
		for f := range folders {
			fs = append(fs, f)
		}
		sort.Strings(fs)
		out["folders"] = fs
	}
	writeJSON(w, out)
}

func (s *Server) mpu(w http.ResponseWriter, r *http.Request, q url.Values, body []byte, checkWrite func() bool, newObj func() Object) {
	switch r.Header.Get("X-Mpu-Action") {
	case "create":
		s.Requests["mpu-create"]++
		if !checkWrite() {
			return
		}
		s.seq++
		id := "up" + strconv.Itoa(s.seq)
		key := "k/" + strconv.Itoa(s.seq) // keys contain characters that must be encoded in a header
		s.uploads[key+"|"+id] = &upload{pathname: q.Get("pathname"), obj: newObj(), parts: map[int][]byte{}}
		writeJSON(w, map[string]string{"key": key, "uploadId": id})
	case "upload":
		s.Requests["mpu-upload"]++
		key, _ := url.PathUnescape(r.Header.Get("X-Mpu-Key"))
		u := s.uploads[key+"|"+r.Header.Get("X-Mpu-Upload-Id")]
		n, err := strconv.Atoi(r.Header.Get("X-Mpu-Part-Number"))
		if u == nil || err != nil || n < 1 || u.pathname != q.Get("pathname") {
			s.fail(w, http.StatusBadRequest, "bad_request", "unknown upload or part")
			return
		}
		u.parts[n] = body
		writeJSON(w, map[string]string{"etag": fmt.Sprintf("etag-%d-%d", n, len(body))})
	case "complete":
		s.Requests["mpu-complete"]++
		key, _ := url.PathUnescape(r.Header.Get("X-Mpu-Key"))
		id := key + "|" + r.Header.Get("X-Mpu-Upload-Id")
		u := s.uploads[id]
		var parts []struct {
			PartNumber int    `json:"partNumber"`
			ETag       string `json:"etag"`
		}
		if u == nil || json.Unmarshal(body, &parts) != nil || len(parts) == 0 {
			s.fail(w, http.StatusBadRequest, "bad_request", "unknown upload or bad part list")
			return
		}
		var b bytes.Buffer
		for i, p := range parts {
			data, ok := u.parts[p.PartNumber]
			if !ok || p.PartNumber != i+1 || p.ETag != fmt.Sprintf("etag-%d-%d", p.PartNumber, len(data)) {
				s.fail(w, http.StatusBadRequest, "bad_request", "part list does not match")
				return
			}
			if i < len(parts)-1 && len(data) < 5<<20 {
				s.fail(w, http.StatusBadRequest, "bad_request", "parts other than the last must be at least 5 MB")
				return
			}
			b.Write(data)
		}
		o := u.obj
		o.Body, o.Parts = b.Bytes(), len(parts)
		s.objects[u.pathname] = &o
		delete(s.uploads, id)
		writeJSON(w, s.meta(u.pathname, &o))
	default:
		s.fail(w, http.StatusBadRequest, "bad_request", "x-mpu-action")
	}
}

// content serves /content/<pathname> like the store's host: ranges, ETag, and the token for a
// private store.
func (s *Server) content(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	p := strings.TrimPrefix(r.URL.Path, "/content/")
	o := s.objects[p]
	var c Object
	if o != nil {
		c = *o
	}
	s.mu.Unlock()
	if !s.Public && !s.authorized(r) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	if o == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", c.ContentType)
	w.Header().Set("Cache-Control", "public, max-age="+strconv.Itoa(c.MaxAge))
	http.ServeContent(w, r, "", c.Uploaded, bytes.NewReader(c.Body))
}
