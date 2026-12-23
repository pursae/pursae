package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"wpgo/internal/store"
)

func mustInt64(t *testing.T, v string) int64 {
	t.Helper()
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPostsAlwaysGetACategory(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installUsersSite(t, c, ts.URL)
	ctx := context.Background()
	rest := newRESTClient(t, c, ts.URL)
	def := int64(srv.settings.Int("default_category"))
	cats := func(id int64) []int64 {
		var out []int64
		terms, _ := srv.store.TermsForPosts(ctx, []int64{id}, "category")
		for _, x := range terms[id] {
			out = append(out, x.ID)
		}
		return out
	}
	// The block editor: an auto-draft, then a save that does not mention the category.
	_, page, _ := get(t, c, ts.URL+"/wp-admin/post-new")
	id := regexp.MustCompile(`initializeEditor\( 'editor', "post", (\d+)`).FindStringSubmatch(page)
	if id == nil {
		t.Fatal("no block editor")
	}
	pid := mustInt64(t, id[1])
	if got := cats(pid); len(got) != 0 {
		t.Errorf("an auto-draft already has %v", got)
	}
	rest.do("POST", "/wp/v2/posts/"+id[1], map[string]any{"title": "Hello", "content": "x", "status": "publish"})
	if got := cats(pid); len(got) != 1 || got[0] != def {
		t.Errorf("published post has the categories %v, want the default %d", got, def)
	}
	_, term, _, _ := rest.do("POST", "/wp/v2/categories", map[string]any{"name": "News"})
	news := int64(term["id"].(float64))
	rest.do("POST", "/wp/v2/posts/"+id[1], map[string]any{"categories": []int64{news}})
	if got := cats(pid); len(got) != 1 || got[0] != news {
		t.Errorf("chosen category: %v", got)
	}
	// Posts older versions saved without one get it at the next start, once.
	old := &store.Post{Type: "post", AuthorID: 1, Status: "publish", Title: "Old"}
	if err := srv.store.InsertPost(ctx, old); err != nil {
		t.Fatal(err)
	}
	_ = srv.settings.Set(ctx, map[string]any{postsCategorizedOption: false})
	srv.categorizeOldPosts(ctx)
	if got := cats(old.ID); len(got) != 1 || got[0] != def {
		t.Errorf("old post: %v", got)
	}
	if got := cats(pid); len(got) != 1 || got[0] != news {
		t.Errorf("a post with a category changed: %v", got)
	}
}

func TestNewPagesStartWithCommentsClosed(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installUsersSite(t, c, ts.URL)
	rest := newRESTClient(t, c, ts.URL)
	_, page, _, _ := rest.do("POST", "/wp/v2/pages", map[string]any{"title": "About"})
	_, post, _, _ := rest.do("POST", "/wp/v2/posts", map[string]any{"title": "News"})
	_, open, _, _ := rest.do("POST", "/wp/v2/pages", map[string]any{"title": "Talk", "comment_status": "open"})
	if page["comment_status"] != "closed" || page["ping_status"] != "closed" || post["comment_status"] != "open" || open["comment_status"] != "open" {
		t.Errorf("page %v/%v, post %v, page asked for open %v", page["comment_status"], page["ping_status"], post["comment_status"], open["comment_status"])
	}
	_, html, _ := get(t, c, ts.URL+"/wp-admin/post-new?post_type=page")
	id := regexp.MustCompile(`initializeEditor\( 'editor', "page", (\d+)`).FindStringSubmatch(html)
	if p, _ := srv.store.GetPost(context.Background(), mustInt64(t, id[1])); p == nil || p.CommentStatus != "closed" {
		t.Errorf("the editor's new page: %+v", p)
	}
}

// The Revisions panel needs predecessor-version; both editors tell about a newer autosave.
func TestRevisionLinkAndAutosaveNotice(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installUsersSite(t, c, ts.URL)
	ctx := context.Background()
	rest := newRESTClient(t, c, ts.URL)
	_, obj, _, _ := rest.do("POST", "/wp/v2/posts", map[string]any{"title": "One", "content": "a", "status": "publish"})
	path := "/wp/v2/posts/" + itoa64(int64(obj["id"].(float64)))
	for _, v := range []string{"b", "c"} {
		_, obj, _, _ = rest.do("POST", path, map[string]any{"content": v})
	}
	_, _, revs, _ := rest.do("GET", path+"/revisions", nil)
	link := func(o map[string]any) float64 {
		l, _ := o["_links"].(map[string]any)["predecessor-version"].([]any)
		if len(l) == 0 {
			return 0
		}
		return l[0].(map[string]any)["id"].(float64)
	}
	_, _, list, _ := rest.do("GET", "/wp/v2/posts?per_page=1", nil)
	if len(revs) == 0 || link(obj) != revs[0].(map[string]any)["id"].(float64) || link(list[0].(map[string]any)) != link(obj) {
		t.Errorf("predecessor-version %v / %v, newest revision %v", link(obj), link(list[0].(map[string]any)), revs)
	}
	edit := ts.URL + "/wp-admin/post?post=" + itoa64(int64(obj["id"].(float64))) + "&action=edit"
	if _, body, _ := get(t, c, edit); strings.Contains(body, `"autosave":{"editLink"`) {
		t.Error("autosave notice without an autosave")
	}
	time.Sleep(20 * time.Millisecond)
	if code, o, _, _ := rest.do("POST", path+"/autosaves", map[string]any{"title": "One", "content": "typed, never saved"}); code != http.StatusOK && code != http.StatusCreated {
		t.Fatalf("autosave: %d %v", code, o)
	}
	_, body, _ := get(t, c, edit)
	m := regexp.MustCompile(`"autosave":\{"editLink":"([^"]+)"`).FindStringSubmatch(body)
	if m == nil {
		t.Fatal("no autosave notice in the block editor")
	}
	if _, screen, _ := get(t, c, ts.URL+m[1]); !strings.Contains(screen, "typed, never saved") {
		t.Errorf("%s does not show the autosave", m[1])
	}
	// The block editor shows it from the revisions routes.
	aid := m[1][strings.LastIndex(m[1], "=")+1:]
	if code, o, _, _ := rest.do("GET", path+"/revisions/"+aid+"?context=edit", nil); code != http.StatusOK || !strings.Contains(jsonText(o), "typed, never saved") {
		t.Errorf("/revisions/%s: %d", aid, code)
	}
	if _, _, all, _ := rest.do("GET", path+"/revisions", nil); len(all) != len(revs)+1 || all[0].(map[string]any)["id"] != float64(mustInt64(t, aid)) {
		t.Errorf("the autosave is not the newest entry of /revisions: %d entries, had %d", len(all), len(revs))
	}
	_ = srv.settings.Set(ctx, map[string]any{"native_classic_editor": true, "classic-editor-allow-users": "allow"})
	if _, body, _ := get(t, c, edit+"&classic-editor"); !strings.Contains(body, "There is an autosave of this post that is more recent") {
		t.Error("no autosave notice in the Classic Editor")
	}
	// heartbeat.js comes before post.js: the other way round the first beat saves the untouched text at once.
	_, body, _ = get(t, c, edit+"&classic-editor")
	if h, p := strings.Index(body, "/heartbeat.min.js"), strings.Index(body, "/wp-admin/js/post.min.js"); h < 0 || p < h {
		t.Errorf("script order: heartbeat at %d, post at %d", h, p)
	}
	// The untouched post does not replace the autosave, a newer text does, under the same ID.
	if _, o, _, _ := rest.do("POST", path+"/autosaves", map[string]any{"title": "One", "content": "c"}); !strings.Contains(jsonText(o), "typed, never saved") {
		t.Errorf("the unchanged post replaced the autosave: %v", o["content"])
	}
	if _, o, _, _ := rest.do("POST", path+"/autosaves", map[string]any{"title": "One", "content": "typed more"}); o["id"] != float64(mustInt64(t, aid)) || !strings.Contains(jsonText(o), "typed more") {
		t.Errorf("second autosave: %v (first was %s)", o["id"], aid)
	}
	rest.do("POST", path, map[string]any{"content": "saved again"})
	if _, body, _ := get(t, c, edit); strings.Contains(body, `"autosave":{"editLink"`) {
		t.Error("the notice stays after a save")
	}
}

func TestTrashUndoKeepsTheStatus(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installUsersSite(t, c, ts.URL)
	ctx := context.Background()
	rest := newRESTClient(t, c, ts.URL)
	_, obj, _, _ := rest.do("POST", "/wp/v2/posts", map[string]any{"title": "Live", "status": "publish"})
	id := itoa64(int64(obj["id"].(float64)))
	status := func() string { p, _ := srv.store.GetPost(ctx, mustInt64(t, id)); return p.Status }
	_, list, _ := get(t, c, ts.URL+"/wp-admin/edit")
	trash := regexp.MustCompile(`href="(/wp-admin/post\?post=` + id + `&amp;action=trash[^"]*)"`).FindStringSubmatch(list)
	_, _, loc := get(t, c, ts.URL+strings.ReplaceAll(trash[1], "&amp;", "&"))
	_, after, _ := get(t, c, ts.URL+loc)
	undo := undoRe.FindStringSubmatch(after)
	if undo == nil || status() != "trash" {
		t.Fatalf("trash: %s", status())
	}
	get(t, c, ts.URL+strings.ReplaceAll(undo[1], "&amp;", "&"))
	if status() != "publish" {
		t.Errorf("after Undo the post is %q, want publish", status())
	}
	if code, _, _ := get(t, &http.Client{}, strAny(obj["link"])); code != http.StatusOK {
		t.Errorf("its address answers %d", code)
	}
	// Restore on the Trash screen stays a draft, as in WordPress.
	_ = srv.store.TrashPost(ctx, mustInt64(t, id))
	_, list, _ = get(t, c, ts.URL+"/wp-admin/edit?post_status=trash")
	restore := regexp.MustCompile(`href="(/wp-admin/post\?post=` + id + `&amp;action=untrash[^"]*)"`).FindStringSubmatch(list)
	get(t, c, ts.URL+strings.ReplaceAll(restore[1], "&amp;", "&"))
	if status() != "draft" {
		t.Errorf("Restore: %q, want draft", status())
	}
	// Someone who may not publish does not publish with it.
	p, _ := srv.store.GetPost(ctx, mustInt64(t, id))
	p.TrashedStatus = "publish"
	_ = srv.store.TrashPost(ctx, p.ID)
	if err := srv.untrash(ctx, &store.User{ID: 9, Caps: map[string]bool{"delete_posts": true}}, p, true); err != nil || status() != "draft" {
		t.Errorf("without publish_posts: %q %v", status(), err)
	}
}

func TestTitlePrefixes(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installUsersSite(t, c, ts.URL)
	rest := newRESTClient(t, c, ts.URL)
	_, a, _, _ := rest.do("POST", "/wp/v2/posts", map[string]any{"title": "Locked", "status": "publish", "password": "x"})
	_, b, _, _ := rest.do("POST", "/wp/v2/posts", map[string]any{"title": "Mine", "status": "private"})
	if _, body, _ := get(t, c, strAny(a["link"])); !strings.Contains(body, ">Protected: Locked</h1>") {
		t.Errorf("no prefix on the protected post")
	}
	if _, body, _ := get(t, c, strAny(b["link"])); !strings.Contains(body, ">Private: Mine</h1>") {
		t.Errorf("no prefix on the private post")
	}
	if _, body, _ := get(t, &http.Client{}, ts.URL+"/"); !strings.Contains(body, "Protected: Locked") {
		t.Errorf("no prefix in the list")
	}
	_ = srv
}

// Every editor style sheet comes with its own address, so the relative font URLs in it are found.
func TestEditorStyleAddresses(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installUsersSite(t, c, ts.URL)
	ctx := context.Background()
	checked := 0
	for _, th := range allThemes() {
		slug := th.Slug
		if th.BlockTemplatesOnly || len(th.EditorStyles) == 0 {
			continue
		}
		if err := srv.settings.Set(ctx, map[string]any{"template": slug, "stylesheet": slug}); err != nil {
			t.Fatal(err)
		}
		_, body, _ := get(t, c, ts.URL+"/wp-admin/post-new")
		m := regexp.MustCompile(`"styles":(\[\{.*?\}\])`).FindStringSubmatch(body)
		if m == nil {
			t.Errorf("%s: no styles", slug)
			continue
		}
		var styles []struct{ CSS, BaseURL string }
		if err := json.Unmarshal([]byte(m[1]), &styles); err != nil {
			t.Errorf("%s: %v", slug, err)
			continue
		}
		for _, st := range styles {
			if st.BaseURL == "" {
				continue
			}
			checked++
			if code, _, _ := get(t, c, st.BaseURL); code != http.StatusOK || !strings.HasSuffix(st.BaseURL, ".css") {
				t.Errorf("%s: %s is not the style sheet (%d)", slug, st.BaseURL, code)
			}
			base, _ := url.Parse(st.BaseURL)
			for _, u := range regexp.MustCompile(`url\(["']?([^)"']+)["']?\)`).FindAllStringSubmatch(st.CSS, -1) {
				if strings.HasPrefix(u[1], "data:") {
					continue
				}
				ref, err := base.Parse(u[1])
				if err != nil {
					continue
				}
				if code, _, _ := get(t, c, ref.String()); code != http.StatusOK {
					t.Errorf("%s: %s answers %d", slug, ref, code)
				}
			}
		}
	}
	if checked == 0 {
		t.Error("no editor style checked")
	}
}

// Subscribers keep out of wp-admin, but have a page for their own account and a way to log out.
func TestSubscriberAccountPage(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installUsersSite(t, c, ts.URL)
	ctx := context.Background()
	rest := newRESTClient(t, c, ts.URL)
	const pass = "Sub-Scriber-Pass-42!"
	rest.do("POST", "/wp/v2/users", map[string]any{"username": "reader", "email": "reader@example.test", "password": pass, "roles": []string{"subscriber"}})
	rc := newClient()
	rc.CheckRedirect = nil
	resp, err := rc.PostForm(ts.URL+"/wp-login", url.Values{"log": {"reader"}, "pwd": {pass}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.Request.URL.RawQuery != "action=account" && !strings.Contains(resp.Header.Get("Location"), "action=account") {
		t.Errorf("a subscriber lands on %s", resp.Request.URL)
	}
	_, body, _ := get(t, rc, ts.URL+"/wp-admin/profile")
	if !strings.Contains(body, "Your account") || !strings.Contains(body, "action=logout") || strings.Contains(body, "adminmenu") {
		t.Fatalf("/wp-admin/profile does not lead to the account page: %.300s", body)
	}
	save := func(v url.Values) string {
		t.Helper()
		_, page, _ := get(t, rc, ts.URL+"/wp-login?action=account")
		v.Set("_wpnonce", gooHidden(t, page, "_wpnonce"))
		resp, err := rc.PostForm(ts.URL+"/wp-login?action=account", v)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	if b := save(url.Values{"display_name": {"Reader R."}, "email": {"reader@example.test"}}); !strings.Contains(b, "Account details changed successfully.") {
		t.Errorf("name: %.400s", b)
	}
	u, _ := srv.store.UserByLoginOrEmail(ctx, "reader")
	if u.DisplayName != "Reader R." {
		t.Errorf("name saved as %q", u.DisplayName)
	}
	if b := save(url.Values{"display_name": {"Reader R."}, "email": {"reader@example.test"}, "pass1": {"An-other-Pass-43!"}, "pass2": {"An-other-Pass-43!"}, "password_current": {"wrong"}}); !strings.Contains(b, "Your current password is incorrect.") {
		t.Error("a wrong current password is accepted")
	}
	if b := save(url.Values{"display_name": {"Reader R."}, "email": {"new@example.test"}}); !strings.Contains(b, "Please enter your current password to change your email address.") {
		t.Error("the address changes without the password")
	}
	if b := save(url.Values{"display_name": {"Reader R."}, "email": {"new@example.test"}, "password_current": {pass}}); !strings.Contains(b, "Please check your inbox") {
		t.Error("no word about the confirmation e-mail")
	}
	if u, _ = srv.store.UserByLoginOrEmail(ctx, "reader"); u.Email != "reader@example.test" {
		t.Errorf("the address changed before it was confirmed: %s", u.Email)
	}
	if b := save(url.Values{"display_name": {"Reader R."}, "email": {"reader@example.test"}, "pass1": {"An-other-Pass-43!"}, "pass2": {"An-other-Pass-43!"}, "password_current": {pass}}); !strings.Contains(b, "Account details changed successfully.") {
		t.Errorf("password: %.300s", b)
	}
	u, _ = srv.store.UserByLoginOrEmail(ctx, "reader")
	if !srv.checkUserPassword(ctx, u, "An-other-Pass-43!") {
		t.Error("the new password does not work")
	}
	resp, _ = rc.PostForm(ts.URL+"/wp-login?action=account", url.Values{"display_name": {"Hacked"}, "email": {"reader@example.test"}})
	resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		t.Error("saved without a nonce")
	}
}
