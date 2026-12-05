package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

type fontTestFile struct{ field, name, content string }

// fontMultipart posts a multipart REST request (what the Fonts modal sends) with the session's nonce.
func fontMultipart(t *testing.T, c *http.Client, base, path string, fields map[string]string, files ...fontTestFile) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	for _, f := range files {
		w, _ := mw.CreateFormFile(f.field, f.name)
		_, _ = w.Write([]byte(f.content))
	}
	_ = mw.Close()
	_, nonce, _ := get(t, c, base+"/wp-admin/admin-ajax?action=rest-nonce")
	req, _ := http.NewRequest(http.MethodPost, base+path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-WP-Nonce", nonce)
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func fontJSON(t *testing.T, body string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	return m
}

const fontWoff2 = "wOF2\x00\x01\x00\x00fake font data"

func TestFontLibraryREST(t *testing.T) {
	ts, c, srv := restTemplatesSite(t)
	base := ts.URL
	fam := map[string]string{"font_family_settings": `{"name":"Open <b>Sans</b>","slug":"Open Sans","fontFamily":"Open Sans, sans-serif","preview":""}`}
	code, out := fontMultipart(t, c, base, "/wp-json/wp/v2/font-families", fam)
	if code != http.StatusCreated {
		t.Fatalf("create family: %d %v", code, out)
	}
	fid := int64(out["id"].(float64))
	st := out["font_family_settings"].(map[string]any)
	if st["name"] != "Open Sans" || st["slug"] != "open-sans" || st["fontFamily"] != `"Open Sans", sans-serif` || out["theme_json_version"].(float64) != 3 {
		t.Errorf("settings not sanitized like WordPress: %v", out)
	}
	if code, out = fontMultipart(t, c, base, "/wp-json/wp/v2/font-families", fam); code != http.StatusBadRequest || out["code"] != "rest_duplicate_font_family" {
		t.Errorf("duplicate slug: %d %v", code, out)
	}
	for _, bad := range []map[string]string{
		{},
		{"font_family_settings": `not json`},
		{"font_family_settings": `{"name":"X","slug":"x","fontFamily":"X","color":"red"}`},
		{"font_family_settings": `{"name":"X","slug":"x"}`},
		{"font_family_settings": `{"name":"","slug":"y","fontFamily":"Y"}`},
	} {
		if code, out = fontMultipart(t, c, base, "/wp-json/wp/v2/font-families", bad); code != http.StatusBadRequest {
			t.Errorf("invalid family %v accepted: %d %v", bad, code, out)
		}
	}
	famPath := "/wp-json/wp/v2/font-families/" + itoa64(fid)
	if code, out = fontMultipart(t, c, base, famPath, map[string]string{"font_family_settings": `{"slug":"new"}`}); code != http.StatusBadRequest {
		t.Errorf("slug update accepted: %d %v", code, out)
	}
	if code, out = fontMultipart(t, c, base, famPath, map[string]string{"font_family_settings": `{"name":"Open Sans 2"}`}); code != http.StatusOK ||
		out["font_family_settings"].(map[string]any)["name"] != "Open Sans 2" || out["font_family_settings"].(map[string]any)["slug"] != "open-sans" {
		t.Errorf("update: %d %v", code, out)
	}

	// Faces: an uploaded file and a URL.
	faces := famPath + "/font-faces"
	code, out = fontMultipart(t, c, base, faces, map[string]string{"font_face_settings": `{"fontFamily":"Open Sans","fontWeight":400,"fontStyle":"normal","src":"file-0-0"}`},
		fontTestFile{"file-0-0", "Open Sans Regular.woff2", fontWoff2})
	if code != http.StatusCreated {
		t.Fatalf("create face: %d %v", code, out)
	}
	faceID := int64(out["id"].(float64))
	fs := out["font_face_settings"].(map[string]any)
	src, _ := fs["src"].(string)
	if !strings.HasPrefix(src, base+"/wp-content/uploads/fonts/") || !strings.HasSuffix(src, ".woff2") || fs["fontWeight"] != "400" || out["parent"].(float64) != float64(fid) {
		t.Fatalf("face: %v", out)
	}
	file := filepath.Join(srv.cfg.UploadsDir, "fonts", filepath.Base(src))
	if b, err := os.ReadFile(file); err != nil || string(b) != fontWoff2 {
		t.Fatalf("font file not stored: %v", err)
	}
	if code, _, _ := get(t, c, src); code != http.StatusOK {
		t.Errorf("font file not served: %d", code)
	}
	if code, out = fontMultipart(t, c, base, faces, map[string]string{"font_face_settings": `{"fontFamily":"Open Sans","fontWeight":"400","fontStyle":"normal","src":"https://example.com/a.woff2"}`}); code != http.StatusBadRequest || out["code"] != "rest_duplicate_font_face" {
		t.Errorf("duplicate face: %d %v", code, out)
	}
	code, out = fontMultipart(t, c, base, faces, map[string]string{"font_face_settings": `{"fontFamily":"Open Sans","fontWeight":"700","src":["https://example.com/b.woff2"]}`})
	if code != http.StatusCreated || out["font_face_settings"].(map[string]any)["src"] != "https://example.com/b.woff2" {
		t.Errorf("URL face: %d %v", code, out)
	}

	// Upload validation.
	for _, tc := range []struct {
		settings string
		file     fontTestFile
		code     string
	}{
		{`{"fontFamily":"Open Sans","fontWeight":"100","src":"f"}`, fontTestFile{"f", "evil.php", fontWoff2}, "rest_font_upload_invalid_file_type"},
		{`{"fontFamily":"Open Sans","fontWeight":"101","src":"f"}`, fontTestFile{"f", "evil.svg", "<svg/>"}, "rest_font_upload_invalid_file_type"},
		{`{"fontFamily":"Open Sans","fontWeight":"102","src":"f"}`, fontTestFile{"f", "fake.woff2", "<?php echo 1; ?>"}, "rest_font_upload_invalid_file_type"},
		{`{"fontFamily":"Open Sans","fontWeight":"103","src":"f"}`, fontTestFile{"f", "fake.ttf", "wOF2xxxx"}, "rest_font_upload_invalid_file_type"},
		{`{"fontFamily":"Open Sans","fontWeight":"104","src":"other"}`, fontTestFile{"f", "a.woff2", fontWoff2}, "rest_invalid_param"},
		{`{"fontFamily":"Open Sans","fontWeight":"105","src":"javascript:alert(1)"}`, fontTestFile{}, "rest_invalid_param"},
		{`{"fontFamily":"Open Sans","fontDisplay":"bogus","src":"https://example.com/c.woff2"}`, fontTestFile{}, "rest_invalid_param"},
		{`{"fontFamily":"","src":"https://example.com/c.woff2"}`, fontTestFile{}, "rest_invalid_param"},
	} {
		var files []fontTestFile
		if tc.file.field != "" {
			files = append(files, tc.file)
		}
		if code, out = fontMultipart(t, c, base, faces, map[string]string{"font_face_settings": tc.settings}, files...); code != http.StatusBadRequest || out["code"] != tc.code {
			t.Errorf("%s %s: %d %v", tc.settings, tc.file.name, code, out)
		}
	}
	// A traversal in the file name stays inside the fonts directory.
	code, out = fontMultipart(t, c, base, faces, map[string]string{"font_face_settings": `{"fontFamily":"Open Sans","fontWeight":"300","src":"f"}`},
		fontTestFile{"f", "../../../escape.woff2", fontWoff2})
	if code != http.StatusCreated {
		t.Fatalf("traversal name: %d %v", code, out)
	}
	if s, _ := out["font_face_settings"].(map[string]any)["src"].(string); !strings.HasSuffix(s, "/wp-content/uploads/fonts/escape.woff2") {
		t.Errorf("traversal src: %s", s)
	}
	if _, err := os.Stat(filepath.Join(srv.cfg.UploadsDir, "..", "escape.woff2")); !errors.Is(err, os.ErrNotExist) {
		t.Error("file written outside the fonts dir")
	}

	// Lists, _embed, parent checks.
	code, body := restGet(t, c, base, "/wp-json/wp/v2/font-families?slug=open-sans&_embed=true&per_page=1")
	var list []map[string]any
	_ = json.Unmarshal([]byte(body), &list)
	if code != http.StatusOK || len(list) != 1 || len(list[0]["font_faces"].([]any)) != 3 {
		t.Fatalf("list: %d %s", code, body)
	}
	if emb, _ := list[0]["_embedded"].(map[string]any); emb == nil || len(emb["font_faces"].([]any)) != 3 {
		t.Errorf("faces not embedded: %v", list[0])
	}
	if code, body = restGet(t, c, base, faces); code != http.StatusOK || strings.Count(body, `"font_face_settings"`) != 3 {
		t.Errorf("faces list: %d %s", code, body)
	}
	if code, _ = restGet(t, c, base, "/wp-json/wp/v2/font-families/999999/font-faces"); code != http.StatusNotFound {
		t.Errorf("faces of a missing family: %d", code)
	}

	// Delete: force only; the face's file goes with it.
	facePath := faces + "/" + itoa64(faceID)
	if code, body = restDo(t, c, base, http.MethodDelete, facePath, "", false); code != http.StatusNotImplemented {
		t.Errorf("delete without force: %d %s", code, body)
	}
	if code, body = restDo(t, c, base, http.MethodDelete, facePath+"?force=true", "", false); code != http.StatusOK || fontJSON(t, body)["deleted"] != true {
		t.Fatalf("delete face: %d %s", code, body)
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Error("font file outlives its face")
	}
	if code, body = restDo(t, c, base, http.MethodDelete, famPath+"?force=true", "", false); code != http.StatusOK {
		t.Fatalf("delete family: %d %s", code, body)
	}
	if _, err := os.Stat(filepath.Join(srv.cfg.UploadsDir, "fonts", "escape.woff2")); !errors.Is(err, os.ErrNotExist) {
		t.Error("deleting the family left its faces' files")
	}
	if p, _ := srv.store.GetPost(context.Background(), faceID+1); p != nil && p.Type == fontFaceType {
		t.Error("deleting the family left its faces")
	}
}

func TestFontLibraryPermissions(t *testing.T) {
	ts, c, srv := restTemplatesSite(t)
	base := ts.URL
	code, out := fontMultipart(t, c, base, "/wp-json/wp/v2/font-families", map[string]string{"font_family_settings": `{"name":"A","slug":"a","fontFamily":"A"}`})
	if code != http.StatusCreated {
		t.Fatalf("create: %d %v", code, out)
	}
	fid := itoa64(int64(out["id"].(float64)))
	editor := hgSecondUser(t, srv, base, "fonteditor", "editor")
	for _, p := range []string{"/wp-json/wp/v2/font-families", "/wp-json/wp/v2/font-families/" + fid, "/wp-json/wp/v2/font-families/" + fid + "/font-faces", "/wp-json/wp/v2/font-collections"} {
		if code, body := restGet(t, editor, base, p); code != http.StatusForbidden {
			t.Errorf("editor GET %s: %d %s", p, code, body)
		}
		if code, body, _ := get(t, &http.Client{}, base+p); code != http.StatusUnauthorized {
			t.Errorf("visitor GET %s: %d %s", p, code, body)
		}
	}
	if code, out = fontMultipart(t, editor, base, "/wp-json/wp/v2/font-families", map[string]string{"font_family_settings": `{"name":"B","slug":"b","fontFamily":"B"}`}); code != http.StatusForbidden {
		t.Errorf("editor create: %d %v", code, out)
	}
	if code, out = fontMultipart(t, editor, base, "/wp-json/wp/v2/font-families/"+fid+"/font-faces", map[string]string{"font_face_settings": `{"fontFamily":"A","src":"f"}`},
		fontTestFile{"f", "a.woff2", fontWoff2}); code != http.StatusForbidden {
		t.Errorf("editor upload: %d %v", code, out)
	}
	if code, body := restDo(t, editor, base, http.MethodDelete, "/wp-json/wp/v2/font-families/"+fid+"?force=true", "", false); code != http.StatusForbidden {
		t.Errorf("editor delete: %d %s", code, body)
	}
}

func TestFontCollections(t *testing.T) {
	ts, c, _ := restTemplatesSite(t)
	calls := 0
	fail := false
	old := fontCollectionFetch
	fontCollectionFetch = func(_ context.Context, u string) ([]byte, error) {
		calls++
		if fail {
			return nil, errors.New("offline")
		}
		if !strings.HasPrefix(u, "https://s.w.org/images/fonts/wp-7.1/collections/") {
			t.Errorf("fetched %s", u)
		}
		return []byte(`{"font_families":[{"font_family_settings":{"name":"Roboto<script>x</script>","slug":"Roboto Flex","fontFamily":"Roboto Flex, sans-serif","bogus":1,
			"fontFace":[{"fontFamily":"Roboto","fontWeight":"400","src":["https://fonts.gstatic.com/a.woff2"],"evil":"x"}]},"categories":["Sans Serif"]}]}`), nil
	}
	resetCache := func() {
		fontCollectionCache.Lock()
		fontCollectionCache.m = map[string]fontCollectionEntry{}
		fontCollectionCache.Unlock()
	}
	resetCache()
	t.Cleanup(func() { fontCollectionFetch = old; resetCache() })

	code, body := restGet(t, c, ts.URL, "/wp-json/wp/v2/font-collections?_fields=slug,name,description")
	var list []map[string]any
	_ = json.Unmarshal([]byte(body), &list)
	if code != http.StatusOK || len(list) != 1 || list[0]["slug"] != "google-fonts" || list[0]["name"] != "Google Fonts" {
		t.Fatalf("collections: %d %s", code, body)
	}
	code, body = restGet(t, c, ts.URL, "/wp-json/wp/v2/font-collections/google-fonts")
	if code != http.StatusOK {
		t.Fatalf("collection: %d %s", code, body)
	}
	got := fontJSON(t, body)
	fams := got["font_families"].([]any)
	fs := fams[0].(map[string]any)["font_family_settings"].(map[string]any)
	if fs["name"] != "Roboto" || fs["slug"] != "roboto-flex" || fs["fontFamily"] != `"Roboto Flex", sans-serif` || fs["bogus"] != nil {
		t.Errorf("collection not sanitized: %v", fs)
	}
	face := fs["fontFace"].([]any)[0].(map[string]any)
	if face["evil"] != nil || face["src"].([]any)[0] != "https://fonts.gstatic.com/a.woff2" {
		t.Errorf("face not sanitized: %v", face)
	}
	if cats := got["categories"].([]any); len(cats) != 5 {
		t.Errorf("categories: %v", cats)
	}
	if calls != 1 {
		t.Errorf("collection fetched %d times, want 1 (cached)", calls)
	}
	if code, _ = restGet(t, c, ts.URL, "/wp-json/wp/v2/font-collections/nope"); code != http.StatusNotFound {
		t.Errorf("unknown collection: %d", code)
	}
	resetCache()
	fail = true
	if code, body = restGet(t, c, ts.URL, "/wp-json/wp/v2/font-collections/google-fonts"); code != http.StatusInternalServerError || fontJSON(t, body)["code"] != "font_collection_request_error" {
		t.Errorf("fetch error: %d %s", code, body)
	}
	if code, body = restGet(t, c, ts.URL, "/wp-json/wp/v2/font-collections"); code != http.StatusOK || strings.TrimSpace(body) != "[]" {
		t.Errorf("list with a failing collection: %d %s", code, body)
	}
}

func TestFontFacesCSS(t *testing.T) {
	tree := `{"version":3,"isGlobalStylesUserThemeJSON":true,"settings":{"typography":{"fontFamilies":{"custom":[
		{"name":"Open Sans","slug":"open-sans","fontFamily":"\"Open Sans\", sans-serif","fontFace":[
			{"fontFamily":"Open Sans","fontWeight":"400","fontStyle":"normal","src":"https://site.test/wp-content/uploads/fonts/open.woff2"},
			{"fontFamily":"Open Sans","fontWeight":"700","fontStyle":"italic;}body{color:red","fontDisplay":"swap","src":["/x.ttf","/x.woff2"]},
			{"fontFamily":"Open Sans","src":"javascript:alert(1)//.woff2"},
			{"fontFamily":"Open Sans","fontWeight":"300","src":"https://e.test/a').woff2?</style>"}
		]}]}}}}`
	ts, _, srv := restTemplatesSite(t)
	ctx := context.Background()
	if err := srv.switchTheme(ctx, "twentytwentythree"); err != nil {
		t.Fatal(err)
	}
	p, err := srv.userGlobalStylesPost(ctx, "twentytwentythree", true)
	if err != nil {
		t.Fatal(err)
	}
	p.Content = tree
	if err := srv.store.UpdatePost(ctx, p, 0); err != nil {
		t.Fatal(err)
	}
	srv.globalStylesChanged("twentytwentythree")
	th := srv.themeFor("twentytwentythree")
	css := srv.userFontFacesCSS(th)
	want := "@font-face{font-family:\"Open Sans\";font-style:normal;font-weight:400;font-display:fallback;src:url('https://site.test/wp-content/uploads/fonts/open.woff2') format('woff2');}\n" +
		"@font-face{font-family:\"Open Sans\";font-style:italicbodycolor:red;font-weight:700;font-display:swap;src:url('/x.woff2') format('woff2'), url('/x.ttf') format('truetype');}\n" +
		"@font-face{font-family:\"Open Sans\";font-style:normal;font-weight:300;font-display:fallback;src:url('https://e.test/a%27%29.woff2?%3C/style%3E') format('woff2');}"
	if css != want {
		t.Errorf("font faces:\n%s\nwant\n%s", css, want)
	}
	_, body, _ := get(t, &http.Client{}, ts.URL+"/")
	i := strings.Index(body, "<style class='wp-fonts-local'>")
	if i < 0 || !strings.Contains(body[i:], "open.woff2") || strings.Count(body, "wp-fonts-local") != 1 {
		t.Errorf("front page lacks the user's font faces in the wp-fonts-local style")
	} else if j := strings.Index(body[i:], "</style>"); !strings.Contains(body[i:i+j], "@font-face{font-family:\"Open Sans\"") {
		t.Errorf("user faces outside the style element")
	}
	gin.SetMode(gin.TestMode)
	gc, _ := gin.CreateTestContext(httptest.NewRecorder())
	gc.Request = httptest.NewRequest(http.MethodGet, ts.URL+"/wp-admin/site-editor", nil)
	if canvas := srv.blockThemeCanvasStyles(gc, th); !strings.Contains(canvas, "open.woff2") {
		t.Errorf("editor canvas lacks the user's font faces")
	}
}
