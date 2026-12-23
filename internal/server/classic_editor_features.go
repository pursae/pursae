package server

import (
	"context"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"wpgo/internal/store"
	"wpgo/internal/webbuilder"
	"wpgo/internal/wp"
)

// Classic Editor (built-in plugin): switching, per-user default editor, Heartbeat autosave and post locks.

// classicSwitchAllowed reports whether users may switch editors: the Classic Editor plugin must be
// active and "Allow users to switch editors" set. Every switch link and setting goes through it.
func (s *Server) classicSwitchAllowed() bool {
	return s.settings.Bool("native_classic_editor") && s.settings.String("classic-editor-allow-users") == "allow"
}

// userDefaultEditor is the "Default Editor" of a user: their own choice, else the site default.
func (s *Server) userDefaultEditor(u *store.User) string {
	if u != nil {
		if v, ok := u.Meta["classic-editor-settings"].(string); ok && (v == "classic" || v == "block") {
			return v
		}
	}
	if s.settings.String("classic-editor-replace") == "classic" {
		return "classic"
	}
	return "block"
}

// autosaveInterval is AUTOSAVE_INTERVAL: how often the editors save by themselves, in seconds.
const autosaveInterval = 60

// autosaveL10n is the data autosave.js reads when the page loads. Without it the script stops at its first
// timer: one save is sent, its answer is never handled and no backup is kept in the browser.
var autosaveL10n = fmt.Sprintf(`var autosaveL10n = {"autosaveInterval":"%d","blog_id":"1"};`, autosaveInterval)

// classicAutosave loads what keeps an open classic editor safe: autosave.js (heartbeat autosave, the lock
// refresh and the copy in the browser) and the "Session expired" dialog of wp_auth_check_html(). The dialog
// links to the login page in a new tab: after logging in there the next heartbeat closes it and brings
// new nonces (heartbeatPostNonces), so the text on the page can still be saved.
func (s *Server) classicAutosave(c *gin.Context) {
	s.pageAssets(c).AddBefore("autosave", autosaveL10n).Script("autosave", "wp-auth-check")
	addBodyHTML(c, template.HTML(`<div id="wp-auth-check-wrap" class="hidden fallback"><div id="wp-auth-check-bg"></div><div id="wp-auth-check">`+
		`<button type="button" class="wp-auth-check-close button-link"><span class="screen-reader-text">Close dialog</span></button>`+
		`<div class="wp-auth-fallback"><p><b class="wp-auth-fallback-expired" tabindex="0">Session expired</b></p>`+
		`<p><a href="`+template.HTMLEscapeString(s.loginPath())+`" target="_blank">Please log in again.</a> `+
		`The login page will open in a new tab. After logging in you can close it and return to this page.</p></div></div></div>`))
}

// heartbeatPostNonces is wp_refresh_post_nonces(): an editor that stays open for long, or whose user logged
// in again, gets new nonces for its form (post.js puts them in the fields named here).
func (s *Server) heartbeatPostNonces(c *gin.Context, out gin.H) {
	id, _ := strconv.ParseInt(c.PostForm("data[wp-refresh-post-nonces][post_id]"), 10, 64)
	u := currentUser(c)
	if u == nil || id <= 0 {
		return
	}
	out["wp-refresh-post-nonces"] = gin.H{"check": 1}
	if p, err := s.store.GetPostNoContent(c, id); err != nil || !u.Can("edit_post", p) {
		return
	}
	out["wp-refresh-post-nonces"] = gin.H{"replace": gin.H{
		"_wpnonce":             s.nonce(c, "update-post_"+itoa64(id)),
		"samplepermalinknonce": s.nonce(c, "samplepermalink"),
		"closedpostboxesnonce": s.nonce(c, "closedpostboxes"),
		"meta-box-order-nonce": s.nonce(c, "meta-box-order"),
		"_ajax_linking_nonce":  s.nonce(c, "internal-linking"),
	}}
}

// savedClassicPost answers the cookie autosave.js sets when the form is submitted: "saved" lets it drop
// its copy of the text instead of offering it as a newer version (post.php, 'editpost').
func (s *Server) savedClassicPost(c *gin.Context, postID int64) {
	if v, err := c.Cookie("wp-saving-post"); err == nil && v == itoa64(postID)+"-check" {
		http.SetCookie(c.Writer, &http.Cookie{Name: "wp-saving-post", Value: itoa64(postID) + "-saved", Path: "/wp-admin", MaxAge: 24 * 3600, //nolint:gosec // G124: the script reads it; Secure on https requests
			Secure: s.requestHTTPS(c.Request), SameSite: http.SameSiteLaxMode})
	}
}

// heartbeatAutosave is wp_autosave() on the heartbeat: the classic editor sends title, content and
// excerpt every minute; they go through the same autosave as Preview (saveAutosave).
func (s *Server) heartbeatAutosave(c *gin.Context, out gin.H) {
	data := c.PostFormMap("data[wp_autosave]")
	if len(data) == 0 {
		return
	}
	u := currentUser(c)
	id, _ := strconv.ParseInt(data["post_id"], 10, 64)
	if u == nil || id <= 0 {
		return
	}
	fail := func() { out["wp_autosave"] = gin.H{"success": false, "message": s.__(c, "Error while saving.")} }
	p, err := s.store.GetPost(c, id)
	if err != nil || !genericEditType(p.Type) || !u.Can("edit_post", p) {
		fail()
		return
	}
	if !s.checkNonceValue(c, data["_wpnonce"], "update-post_"+itoa64(p.ID)) {
		// This beat brings the editor new nonces: without an answer here it sends the text again with them,
		// while a refused text would only be sent once it changes.
		if _, renewed := out["wp-refresh-post-nonces"]; !renewed {
			fail()
		}
		return
	}
	excerpt := p.Excerpt
	if v, ok := data["excerpt"]; ok {
		excerpt = v
	}
	title := strings.TrimSpace(data["post_title"])
	content := strings.ReplaceAll(data["content"], "\r\n", "\n")
	if _, _, err := s.saveAutosave(c, p, u, title, content, excerpt); err != nil {
		fail()
		return
	}
	at := wp.FormatDateNames(time.Now().In(s.loc()), s.__(c, "g:i:s a"), s.catalog(c).DateNames())
	out["wp_autosave"] = gin.H{"success": true, "message": strings.Replace(s.__(c, "Draft saved at %s."), "%s", at, 1)}
}

// heartbeatPostLock is wp_refresh_post_lock(): another user's live lock becomes a lock_error (the
// editor then shows the "is currently editing" dialog), otherwise the lock is renewed.
func (s *Server) heartbeatPostLock(c *gin.Context, out gin.H) {
	data := c.PostFormMap("data[wp-refresh-post-lock]")
	u := currentUser(c)
	id, _ := strconv.ParseInt(data["post_id"], 10, 64)
	if u == nil || id <= 0 {
		return
	}
	p, err := s.store.GetPostNoContent(c, id) // the lock lives in meta; the body is not needed
	if err != nil || !u.Can("edit_post", p) {
		return
	}
	if wbLockedByOther(p, u.ID) {
		uid, _, _ := wbParseLock(p.Meta[webbuilder.EditLockMeta])
		name := "Someone"
		lockErr := gin.H{}
		if lu, err := s.store.UserByID(c, uid); err == nil {
			name = wbUserName(lu)
			lockErr["name"] = name // the block editor's lock dialog reads name
			lockErr["avatar_src"] = s.avatarURL(c, lu.Email, 64)
			lockErr["avatar_src_2x"] = s.avatarURL(c, lu.Email, 128)
		}
		lockErr["text"] = name + " is currently editing"
		out["wp-refresh-post-lock"] = gin.H{"lock_error": lockErr}
		return
	}
	// The editor beats every 15 seconds: a lock of ours younger than half its lifetime is kept as it is
	// rather than rewriting the post row (a large row with a stored search column) on every beat.
	if v, _ := p.Meta[webbuilder.EditLockMeta].(string); v != "" {
		if uid, at, ok := wbParseLock(v); ok && uid == u.ID && time.Since(at) >= 0 && time.Since(at) < webbuilder.LockTTLSeconds*time.Second/2 {
			out["wp-refresh-post-lock"] = gin.H{"new_lock": v}
			return
		}
	}
	if ok, err := s.wbTakeLock(c, p.ID, u.ID, false); err == nil && ok {
		out["wp-refresh-post-lock"] = gin.H{"new_lock": s.currentLockValue(c, p.ID)}
	}
}

// currentLockValue reads back the "<unix>:<uid>" just written.
func (s *Server) currentLockValue(ctx context.Context, postID int64) string {
	var v string
	_ = s.store.Pool.QueryRow(ctx, `SELECT coalesce(meta->>$2, '') FROM posts WHERE id = $1`, postID, webbuilder.EditLockMeta).Scan(&v)
	return v
}

// removePostLock is wp_ajax_wp-remove-post-lock: the editor leaves, so the lock it holds is dropped.
func (s *Server) removePostLock(c *gin.Context) {
	u := currentUser(c)
	id, _ := strconv.ParseInt(c.PostForm("post_ID"), 10, 64)
	if u == nil || id <= 0 || !s.checkNonceValue(c, c.PostForm("_wpnonce"), "update-post_"+itoa64(id)) {
		c.String(http.StatusOK, "1")
		return
	}
	if p, err := s.store.GetPost(c, id); err == nil && u.Can("edit_post", p) {
		// Only the holder's own lock is removed, and only the one the page that closes held: on a reload the
		// new page has taken a newer one by the time this request arrives.
		held, _ := p.Meta[webbuilder.EditLockMeta].(string)
		if lock := c.PostForm("active_post_lock"); lock != "" && lock != held {
			c.String(http.StatusOK, "1")
			return
		}
		_, _ = s.store.Pool.Exec(c, `UPDATE posts SET meta = meta - $2::text WHERE id = $1 AND coalesce(meta->>$2, '') = $3 AND split_part(coalesce(meta->>$2, ''), ':', 2) = $4`,
			id, webbuilder.EditLockMeta, held, strconv.FormatInt(u.ID, 10))
	}
	c.String(http.StatusOK, "1")
}

// classicPostLock takes the edit lock when the classic editor opens a post (wp_set_post_lock) or, when
// another user holds a live one, queues the "currently editing" dialog (_admin_notice_post_locked).
// It returns the lock value this editor holds ("" when someone else has it).
func (s *Server) classicPostLock(c *gin.Context, p *store.Post, u *store.User) string {
	nonce := s.nonce(c, "lock-post_"+itoa64(p.ID))
	_, takeover := c.GetQuery("get-post-lock")
	if takeover && !s.checkNonceValue(c, c.Query("_wpnonce"), "lock-post_"+itoa64(p.ID)) {
		takeover = false
	}
	if ok, err := s.wbTakeLock(c, p.ID, u.ID, takeover); err == nil && ok {
		addBodyHTML(c, s.postLockDialog(c, p, nil, nonce))
		return s.currentLockValue(c, p.ID)
	}
	uid, _, _ := wbParseLock(p.Meta[webbuilder.EditLockMeta])
	holder, _ := s.store.UserByID(c, uid)
	addBodyHTML(c, s.postLockDialog(c, p, holder, nonce))
	return ""
}

// postLockDialog is the #post-lock-dialog markup (hidden while nobody else edits the post).
func (s *Server) postLockDialog(c *gin.Context, p *store.Post, holder *store.User, nonce string) template.HTML {
	lab := labelsFor(p.Type)
	all := "/wp-admin/edit"
	if p.Type != "post" {
		all += "?post_type=" + url.QueryEscape(p.Type)
	}
	var b strings.Builder
	cls := "notification-dialog-wrap hidden"
	if holder != nil {
		cls = "notification-dialog-wrap"
	}
	b.WriteString(`<div id="post-lock-dialog" class="` + cls + `"><div class="notification-dialog-background"></div><div class="notification-dialog">`)
	b.WriteString(`<div class="post-locked-message"><div class="post-locked-avatar">`)
	if holder != nil {
		b.WriteString(`<img alt="" src="` + template.HTMLEscapeString(s.avatarURL(c, holder.Email, 64)) + `" class="avatar avatar-64 photo" height="64" width="64" />`)
	}
	b.WriteString(`</div><p class="currently-editing wp-tab-first" tabindex="0">`)
	if holder != nil {
		b.WriteString(template.HTMLEscapeString(wbUserName(holder)) + " is currently editing this " + strings.ToLower(lab.Singular) + ". Do you want to take over?")
	}
	b.WriteString(`<br /><span class="locked-saving hidden">Saving revision&hellip;</span> <span class="locked-saved hidden">Your latest changes were saved as a revision.</span></p>`)
	b.WriteString(`<p><a class="button" href="` + all + `">` + template.HTMLEscapeString("All "+lab.Name) + `</a> `)
	// The take-over link is always in the markup: the dialog is also shown by the heartbeat when
	// someone else opens the post later.
	b.WriteString(`<a class="button button-primary wp-tab-last" href="` + fmt.Sprintf("/wp-admin/post?post=%d&amp;action=edit&amp;get-post-lock=1&amp;_wpnonce=%s", p.ID, nonce) + `">Take over</a>`)
	b.WriteString(`</p></div></div></div>`)
	return template.HTML(b.String())
}
