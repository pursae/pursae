package server

// One-time sign-in links: "pursae user login-link <user>" prints an address that signs that user in once,
// within loginLinkTTL, without the password. A hosting panel runs it when its user, already signed in to
// the panel, opens the site's admin (Howe's "Admin panel" button). Only someone who can run the binary
// against the site's database can make one, so the link is as strong as server access.
//
// The token is 32 random bytes; only its SHA-256 is stored (a transient), and the request that uses it
// deletes the row first, so a link works once even when two requests race. The link goes to the login
// address (the hidden one when Pursae Security hides it; /wp-login then stays closed, so a link never
// opens a way around the gate). A bad or used link is a normal request for the login page. With Pursae
// Security on, the sign-in is audited and its gates apply. A user who has a second factor is sent to
// that challenge instead of a session (a remembered device is honoured the same way as a password
// login). The answer asks for Referrer-Policy: no-referrer so the token in the address is not sent
// on the next request.
//
// PURSAE_LOGIN_LINKS=off (config.LoginLinksOff) switches the feature off: no link is made, and a link made
// before does not sign in (it is not even looked up).

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"wpgo/internal/auth"
	"wpgo/internal/store"
)

const (
	loginLinkTTL    = 2 * time.Minute
	loginLinkAction = "onetime"
)

var errLoginLinksOff = errors.New("one-time sign-in links are switched off on this site (PURSAE_LOGIN_LINKS=off)")

var loginLinkTokenRe = regexp.MustCompile(`^[A-Za-z0-9_-]{40,64}$`)

type loginLinkGrant struct {
	UserID     int64  `json:"user_id"`
	RedirectTo string `json:"redirect_to,omitempty"`
}

func loginLinkKey(token string) string {
	h := sha256.Sum256([]byte(token))
	return "login_link_" + hex.EncodeToString(h[:])
}

// createLoginLink stores a one-time sign-in for u and returns its address. redirect is a local path
// (default /wp-admin/).
func (s *Server) createLoginLink(c context.Context, u *store.User, redirect string) (string, error) {
	if s.cfg.LoginLinksOff {
		return "", errLoginLinksOff
	}
	token := auth.RandomToken(32)
	if err := s.store.SetTransient(c, loginLinkKey(token), loginLinkGrant{UserID: u.ID, RedirectTo: safeRedirect(redirect, "")}, loginLinkTTL); err != nil {
		return "", err
	}
	base := strings.TrimRight(s.settings.String("siteurl"), "/")
	return base + s.loginPath() + "?action=" + loginLinkAction + "&token=" + token, nil
}

// claimLoginLink takes the grant of token, once: nil when it is malformed, unknown, expired or used.
func (s *Server) claimLoginLink(c *gin.Context, token string) *loginLinkGrant {
	if !loginLinkTokenRe.MatchString(token) {
		return nil
	}
	key := loginLinkKey(token)
	var g loginLinkGrant
	if ok, err := s.store.GetTransient(c, key, &g); err != nil || !ok || g.UserID <= 0 {
		return nil
	}
	tag, err := s.store.Pool.Exec(c, `DELETE FROM transients WHERE key = $1 AND expires_at > now()`, key)
	if err != nil || tag.RowsAffected() != 1 {
		return nil // used by a parallel request, or expired in between
	}
	return &g
}

// loginWithLink signs the visitor in with a one-time link (GET /wp-login?action=onetime&token=…) and
// reports whether it answered the request. false: the link is not valid, the caller shows the login page.
func (s *Server) loginWithLink(c *gin.Context) bool {
	if s.cfg.LoginLinksOff || c.Request.Method != http.MethodGet {
		return false
	}
	// The token is in the address: never send it on as a referrer, never keep the answer in a cache.
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("Cache-Control", "no-store, private")
	g := s.claimLoginLink(c, c.Query("token"))
	if g == nil {
		return false
	}
	u, err := s.store.UserByID(c, g.UserID)
	if err != nil {
		return false
	}
	if s.adminsecOn() { // audit, new-IP alert, forced password change and enrolment gates
		f := s.asFactors(c, u.ID)
		if f.Err != nil { // fail closed; the link is spent, a new one can be asked for
			return false
		}
		// Same gate as a password login: an enabled second factor is asked, unless a remembered
		// device may stand in for it. A passkey the role requires is never skipped that way.
		passkeyRequired := f.Passkeys > 0 && strings.Contains(s.asLoad().required(u), "passkey")
		if !f.any() || (!passkeyRequired && s.asRememberedDevice(c, u)) {
			s.asFinishLogin(c, u, false, g.RedirectTo, "a one-time sign-in link")
			return true
		}
		v := loginView{
			Title: "Log In", Action: "login", SiteName: s.settings.String("blogname"),
			HomeURL: s.links(c).HomeURL("/"), Login: u.Login, RedirectTo: g.RedirectTo,
			CanRegister: s.settings.Bool("users_can_register"),
		}
		s.asStartChallenge(c, v, u, f, "login")
		return true
	}
	ip := clientIP(c)
	s.auth.RecordAttempt(c, ip, strings.ToLower(u.Login), true)
	sess, err := s.auth.Create(c, u.ID, false, ip, c.Request.UserAgent())
	if err != nil {
		return false
	}
	s.setLoginCookie(c, sess.Token, false, int(auth.SessionRemember.Seconds()))
	s.pluginUserAction(c, "wp_login", u)
	target := safeRedirect(g.RedirectTo, "/wp-admin/")
	if frontEndOnly(u) {
		if p := strings.SplitN(target, "?", 2)[0]; p == "/wp-admin" || strings.HasPrefix(p, "/wp-admin/") {
			target = s.frontEndHome(c, u)
		}
	} else if (target == "/wp-admin/" || target == "/wp-admin") && !u.Can("edit_posts", nil) {
		target = "/wp-admin/profile"
	}
	c.Redirect(http.StatusFound, target)
	return true
}
