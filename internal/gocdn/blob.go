package gocdn

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Vercel Blob (https://vercel.com/docs/vercel-blob) is not S3-compatible: a REST API on
// vercel.com/api/blob with a bearer token (BLOB_READ_WRITE_TOKEN), and the objects ("blobs") read
// from https://<store id>.<public|private>.blob.vercel-storage.com/<pathname>. A Client with Kind
// KindVercelBlob speaks that API behind the same methods as S3, so the callers (offload, jobs,
// moving between buckets, the image service, remote browsing) do not change. Mapping:
//
//	Bucket     the store id (the fourth "_" field of the token: vercel_blob_rw_<store id>_<secret>)
//	SecretKey  the read-write token, or "" with BlobOIDC (a store connected with OIDC, oidc.go)
//	Endpoint   the API base (BlobAPIBase)
//	key        the blob's pathname
//
// The calls follow @vercel/blob 2.9.0 (API version 13): PUT ?pathname= (x-vercel-blob-access,
// x-add-random-suffix: 0, x-allow-overwrite: 1, x-content-type, x-cache-control-max-age),
// GET ?url= (metadata), POST /delete {"urls": […]}, GET ?prefix=&cursor=&limit=&mode=, PUT
// ?pathname=&fromUrl= (copy) and POST /mpu (x-mpu-action create / upload / complete).
// Errors are {"error": {"code", "message"}}. Vercel Blob has no presigned GET, no server-side
// encryption options and no way to abort a multipart upload (unfinished parts expire).

// KindVercelBlob is Client.Kind for a Vercel Blob store.
const KindVercelBlob = "vercel-blob"

// BlobAPIBase is Vercel Blob's API.
const BlobAPIBase = "https://vercel.com/api/blob"

// blobAPIVersion is the x-api-version the calls were written against.
const blobAPIVersion = "13"

// blobMaxPathname is the SDK's limit on a pathname.
const blobMaxPathname = 950

// BlobStoreID is the store id inside a read-write token ("" when the token has none).
func BlobStoreID(token string) string {
	f := strings.Split(strings.TrimSpace(token), "_")
	if len(f) < 5 || f[0] != "vercel" || f[1] != "blob" || f[3] == "" {
		return ""
	}
	id := strings.ToLower(f[3])
	for _, r := range id {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return ""
		}
	}
	return id
}

// BlobPublicBase is the URL the blobs of a store are read from.
func BlobPublicBase(storeID string, public bool) string {
	access := "private"
	if public {
		access = "public"
	}
	return "https://" + storeID + "." + access + ".blob.vercel-storage.com"
}

func (c *Client) isBlob() bool { return c.Kind == KindVercelBlob }

func (c *Client) blobAccess() string {
	if c.BlobPublic {
		return "public"
	}
	return "private"
}

func (c *Client) blobValidate() error {
	switch {
	case c.SecretKey == "" && c.BlobOIDC == nil:
		return errors.New("no Vercel Blob read-write token (BLOB_READ_WRITE_TOKEN) or store id (BLOB_STORE_ID)")
	case c.Bucket == "":
		return errors.New("no Vercel Blob store id: the token should look like vercel_blob_rw_<store id>_…")
	}
	for _, base := range []string{c.blobAPI(), c.blobContentBase()} {
		u, err := url.Parse(base)
		if err != nil || u.Host == "" || (u.Scheme != "https" && !(u.Scheme == "http" && isLoopback(u.Hostname()))) {
			return errors.New("the Vercel Blob API must be an https URL")
		}
	}
	return nil
}

// blobBearer is the token to send: the read-write token, else the current OIDC token.
func (c *Client) blobBearer() (string, error) {
	if c.SecretKey != "" || c.BlobOIDC == nil {
		return c.SecretKey, nil
	}
	return c.BlobOIDC()
}

func (c *Client) blobAPI() string {
	if c.Endpoint != "" {
		return strings.TrimRight(c.Endpoint, "/")
	}
	return BlobAPIBase
}

func (c *Client) blobContentBase() string {
	if c.BlobContentBase != "" {
		return strings.TrimRight(c.BlobContentBase, "/")
	}
	return BlobPublicBase(c.Bucket, c.BlobPublic)
}

func blobCheckKey(key string) error {
	switch {
	case key == "" || strings.HasSuffix(key, "/"):
		return errors.New("a Vercel Blob pathname must name a file")
	case len(key) > blobMaxPathname:
		return fmt.Errorf("a Vercel Blob pathname is at most %d bytes", blobMaxPathname)
	case strings.Contains(key, "//"):
		return errors.New(`a Vercel Blob pathname must not contain "//"`)
	}
	for _, r := range key {
		if r < 0x20 || r == 0x7f {
			return errors.New("a Vercel Blob pathname must not contain control characters")
		}
	}
	return nil
}

// blobDo sends an API request; a non-2xx answer becomes an *Error.
func (c *Client) blobDo(ctx context.Context, method, path string, query url.Values, body []byte, hdr http.Header) (*http.Response, error) {
	if err := c.blobValidate(); err != nil {
		return nil, err
	}
	bearer, err := c.blobBearer()
	if err != nil {
		return nil, err
	}
	u := c.blobAPI() + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, err
	}
	for k, vs := range hdr {
		req.Header[k] = vs
	}
	if body != nil {
		req.ContentLength = int64(len(body))
	}
	var rid [8]byte
	_, _ = rand.Read(rid[:])
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("X-Api-Version", blobAPIVersion)
	req.Header.Set("X-Vercel-Blob-Store-Id", c.Bucket)
	req.Header.Set("X-Api-Blob-Request-Id", c.Bucket+":"+strconv.FormatInt(c.now().UnixMilli(), 10)+":"+hex.EncodeToString(rid[:]))
	req.Header.Set("X-Api-Blob-Request-Attempt", "0")
	resp, err := c.http().Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		defer resp.Body.Close()
		return nil, blobError(resp)
	}
	return resp, nil
}

func blobError(resp *http.Response) error {
	e := &Error{Service: "Vercel Blob", Status: resp.StatusCode, RequestID: resp.Header.Get("X-Vercel-Id")}
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var x struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if len(data) > 0 && json.Unmarshal(data, &x) == nil {
		e.Code, e.Message = x.Error.Code, x.Error.Message
	}
	if e.Code == "not_found" {
		e.Status = http.StatusNotFound
	}
	if e.Code == "" {
		switch resp.StatusCode {
		case http.StatusNotFound:
			e.Code = "not_found"
		case http.StatusForbidden:
			e.Code = "forbidden"
		}
	}
	return e
}

// blobJSON decodes a small JSON answer and closes the body.
func blobJSON(resp *http.Response, v any) error {
	defer resp.Body.Close()
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(v); err != nil {
		return fmt.Errorf("Vercel Blob: decoding the answer: %w", err)
	}
	return nil
}

// blobPutHeaders are the options of a put, copy or multipart upload. An object always keeps its
// pathname (no random suffix) and may be written again (GoCDN re-uploads under the same key).
func (c *Client) blobPutHeaders(o PutOptions) http.Header {
	h := http.Header{}
	h.Set("X-Vercel-Blob-Access", c.blobAccess())
	h.Set("X-Add-Random-Suffix", "0")
	h.Set("X-Allow-Overwrite", "1")
	if o.ContentType != "" {
		h.Set("X-Content-Type", o.ContentType)
	}
	if age, ok := blobMaxAge(o.CacheControl); ok {
		h.Set("X-Cache-Control-Max-Age", strconv.Itoa(age))
	}
	return h
}

// blobMaxAge reads max-age from a Cache-Control value; "no-store" / "no-cache" become Vercel's
// minimum (60 s). Vercel Blob sets the Cache-Control of a blob from this number only.
func blobMaxAge(cc string) (int, bool) {
	cc = strings.ToLower(cc)
	if cc == "" {
		return 0, false
	}
	for _, d := range strings.Split(cc, ",") {
		d = strings.TrimSpace(d)
		if v, ok := strings.CutPrefix(d, "max-age="); ok {
			if n, err := strconv.Atoi(v); err == nil {
				return max(n, 60), true
			}
		}
	}
	if strings.Contains(cc, "no-store") || strings.Contains(cc, "no-cache") {
		return 60, true
	}
	return 0, false
}

type blobMeta struct {
	URL         string `json:"url"`
	Pathname    string `json:"pathname"`
	Size        int64  `json:"size"`
	ContentType string `json:"contentType"`
	UploadedAt  string `json:"uploadedAt"`
	ETag        string `json:"etag"`
}

func (m blobMeta) object() Object {
	o := Object{Key: m.Pathname, Size: m.Size, ETag: strings.Trim(m.ETag, `"`), ContentType: m.ContentType}
	if t, err := time.Parse(time.RFC3339, m.UploadedAt); err == nil {
		o.LastModified = t
	}
	return o
}

func (c *Client) blobPut(ctx context.Context, key string, body []byte, o PutOptions) error {
	if err := blobCheckKey(key); err != nil {
		return err
	}
	resp, err := c.blobDo(ctx, http.MethodPut, "/", url.Values{"pathname": {key}}, body, c.blobPutHeaders(o))
	if err != nil {
		return err
	}
	var m blobMeta
	return blobJSON(resp, &m)
}

// blobGet reads a blob from the store's host; a private store needs the token. h carries Range.
func (c *Client) blobGet(ctx context.Context, key string, h http.Header) (*http.Response, error) {
	if err := c.blobValidate(); err != nil {
		return nil, err
	}
	if err := blobCheckKey(key); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.blobContentBase()+EscapePath("/"+key), nil)
	if err != nil {
		return nil, err
	}
	for k, vs := range h {
		req.Header[k] = vs
	}
	if !c.BlobPublic {
		bearer, err := c.blobBearer()
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+bearer)
		q := req.URL.Query()
		q.Set("cache", "0") // the private host caches answers; reads after a write must see it
		req.URL.RawQuery = q.Encode()
	}
	resp, err := c.http().Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		defer resp.Body.Close()
		return nil, blobError(resp)
	}
	return resp, nil
}

func (c *Client) blobHead(ctx context.Context, key string) (Object, error) {
	if err := blobCheckKey(key); err != nil {
		return Object{}, err
	}
	resp, err := c.blobDo(ctx, http.MethodGet, "", url.Values{"url": {key}}, nil, nil)
	if err != nil {
		return Object{}, err
	}
	var m blobMeta
	if err := blobJSON(resp, &m); err != nil {
		return Object{}, err
	}
	o := m.object()
	if o.Key == "" {
		o.Key = key
	}
	return o, nil
}

func (c *Client) blobDelete(ctx context.Context, key string) error {
	if err := blobCheckKey(key); err != nil {
		return err
	}
	body, _ := json.Marshal(map[string][]string{"urls": {key}})
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	resp, err := c.blobDo(ctx, http.MethodPost, "/delete", nil, body, h)
	if err != nil {
		if IsNotFound(err) {
			return nil
		}
		return err
	}
	io.Copy(io.Discard, resp.Body)
	return resp.Body.Close()
}

// blobList is one page of a listing. Vercel Blob knows only "/" as a folder separator (mode
// folded); any other delimiter is refused.
func (c *Client) blobList(ctx context.Context, prefix, delimiter, token string, limit int) (*ListResult, error) {
	q := url.Values{}
	if prefix != "" {
		q.Set("prefix", prefix)
	}
	if token != "" {
		q.Set("cursor", token)
	}
	if limit <= 0 || limit > 1000 {
		limit = 1000
	}
	q.Set("limit", strconv.Itoa(limit))
	switch delimiter {
	case "":
	case "/":
		q.Set("mode", "folded")
	default:
		return nil, errors.New("Vercel Blob lists folders by \"/\" only")
	}
	resp, err := c.blobDo(ctx, http.MethodGet, "", q, nil, nil)
	if err != nil {
		return nil, err
	}
	var x struct {
		Blobs   []blobMeta `json:"blobs"`
		Folders []string   `json:"folders"`
		Cursor  string     `json:"cursor"`
		HasMore bool       `json:"hasMore"`
	}
	if err := blobJSON(resp, &x); err != nil {
		return nil, err
	}
	if x.HasMore && (x.Cursor == "" || x.Cursor == token) {
		return nil, errors.New("Vercel Blob: the listing cursor did not advance")
	}
	out := &ListResult{Truncated: x.HasMore, Prefixes: x.Folders}
	if x.HasMore {
		out.NextToken = x.Cursor
	}
	for _, b := range x.Blobs {
		out.Objects = append(out.Objects, b.object())
	}
	return out, nil
}

// blobCopy copies within the store. Another store cannot be read with this token: callers fall
// back to downloading and uploading.
func (c *Client) blobCopy(ctx context.Context, srcBucket, srcKey, key string, o PutOptions) error {
	if srcBucket != "" && srcBucket != c.Bucket {
		return errors.New("Vercel Blob copies only inside one store")
	}
	if err := blobCheckKey(key); err != nil {
		return err
	}
	if err := blobCheckKey(srcKey); err != nil {
		return err
	}
	resp, err := c.blobDo(ctx, http.MethodPut, "", url.Values{"pathname": {key}, "fromUrl": {srcKey}}, nil, c.blobPutHeaders(o))
	if err != nil {
		return err
	}
	var m blobMeta
	return blobJSON(resp, &m)
}

// The multipart upload id handed to Upload carries both values Vercel returns on create: the
// part calls need the upload's key as well as its id.
func blobUploadID(key, id string) string { return url.Values{"k": {key}, "u": {id}}.Encode() }

func blobParseUploadID(s string) (key, id string, err error) {
	v, err := url.ParseQuery(s)
	if err != nil || v.Get("k") == "" || v.Get("u") == "" {
		return "", "", errors.New("Vercel Blob: bad multipart upload id")
	}
	return v.Get("k"), v.Get("u"), nil
}

func (c *Client) blobMPUCreate(ctx context.Context, key string, o PutOptions) (string, error) {
	if err := blobCheckKey(key); err != nil {
		return "", err
	}
	h := c.blobPutHeaders(o)
	h.Set("X-Mpu-Action", "create")
	resp, err := c.blobDo(ctx, http.MethodPost, "/mpu", url.Values{"pathname": {key}}, nil, h)
	if err != nil {
		return "", err
	}
	var x struct {
		Key      string `json:"key"`
		UploadID string `json:"uploadId"`
	}
	if err := blobJSON(resp, &x); err != nil {
		return "", err
	}
	if x.Key == "" || x.UploadID == "" {
		return "", errors.New("Vercel Blob: multipart create returned no key or upload id")
	}
	return blobUploadID(x.Key, x.UploadID), nil
}

func (c *Client) blobMPUPart(ctx context.Context, key, uploadID string, n int, data []byte) (string, error) {
	mk, id, err := blobParseUploadID(uploadID)
	if err != nil {
		return "", err
	}
	h := c.blobPutHeaders(PutOptions{})
	h.Set("X-Mpu-Action", "upload")
	h.Set("X-Mpu-Key", url.PathEscape(mk))
	h.Set("X-Mpu-Upload-Id", id)
	h.Set("X-Mpu-Part-Number", strconv.Itoa(n))
	resp, err := c.blobDo(ctx, http.MethodPost, "/mpu", url.Values{"pathname": {key}}, data, h)
	if err != nil {
		return "", err
	}
	var x struct {
		ETag string `json:"etag"`
	}
	if err := blobJSON(resp, &x); err != nil {
		return "", err
	}
	if x.ETag == "" {
		return "", errors.New("Vercel Blob: no etag for the part")
	}
	return x.ETag, nil
}

func (c *Client) blobMPUComplete(ctx context.Context, key, uploadID string, parts []Part, o PutOptions) error {
	mk, id, err := blobParseUploadID(uploadID)
	if err != nil {
		return err
	}
	type part struct {
		PartNumber int    `json:"partNumber"`
		ETag       string `json:"etag"`
	}
	list := make([]part, 0, len(parts))
	for _, p := range parts {
		list = append(list, part{p.Number, p.ETag})
	}
	body, _ := json.Marshal(list)
	h := c.blobPutHeaders(o)
	h.Set("X-Mpu-Action", "complete")
	h.Set("X-Mpu-Key", url.PathEscape(mk))
	h.Set("X-Mpu-Upload-Id", id)
	h.Set("Content-Type", "application/json")
	resp, err := c.blobDo(ctx, http.MethodPost, "/mpu", url.Values{"pathname": {key}}, body, h)
	if err != nil {
		return err
	}
	var m blobMeta
	return blobJSON(resp, &m)
}
