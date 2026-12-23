package server

import (
	"html/template"
	"net/http"
	"net/mail"
	"strings"

	"github.com/gin-gonic/gin"

	"wpgo/internal/auth"
	"wpgo/internal/store"
)

// The account page of front-end members (admin_access.go) on a site without Pursae Forum and Pursae
// Commerce: wp-login?action=account, in the login screens' layout. wp-admin stays closed to them; here they
// change their name, e-mail address and password, and log out.

type loginAccountView struct {
	loginView
	Display, Email, Nonce string
	Pending               string // the new address that waits for its confirmation
	LogoutURL             template.URL
}

func (s *Server) loginAccountURL() string { return s.loginPath() + "?action=account" }

// loginAccount shows the page and saves its form.
func (s *Server) loginAccount(c *gin.Context, v loginView) {
	u := currentUser(c)
	if u == nil {
		c.Redirect(http.StatusFound, s.loginPath())
		return
	}
	if !frontEndOnly(u) {
		c.Redirect(http.StatusFound, "/wp-admin/profile")
		return
	}
	if home := s.frontEndHome(c, u); home != s.loginAccountURL() { // the store's or the forum's own page
		c.Redirect(http.StatusFound, home)
		return
	}
	v.Title, v.Action = "Your account", "account"
	d := loginAccountView{loginView: v, Display: u.DisplayName, Email: u.Email, Pending: pendingEmail(u),
		Nonce: s.nonce(c, "account_"+itoa64(u.ID)), LogoutURL: template.URL(s.loginPath() + "?action=logout&_wpnonce=" + s.nonce(c, "log-out"))}
	if c.Request.Method == http.MethodPost {
		if s.crossSitePost(c) || !s.checkNonceValue(c, c.PostForm("_wpnonce"), "account_"+itoa64(u.ID)) {
			s.denyNonce(c)
			return
		}
		in := accountChange{Display: strings.TrimSpace(c.PostForm("display_name")), Email: strings.TrimSpace(c.PostForm("email")),
			Current: c.PostForm("password_current"), New: c.PostForm("pass1"), Again: c.PostForm("pass2")}
		if in.Display == "" {
			d.Error = "Please enter a display name."
		} else if in.Email == "" {
			d.Error = "Please provide a valid email address."
		} else if errs, _ := s.changeAccount(c, u, in, nil); len(errs) > 0 {
			d.Error = template.HTML(strings.Join(errs, "<br />"))
		} else {
			c.Redirect(http.StatusFound, s.loginAccountURL()+"&updated=1")
			return
		}
		d.Display, d.Email = in.Display, in.Email
	} else if c.Query("updated") == "1" {
		d.Message = "Account details changed successfully."
	}
	s.renderAdminTemplate(c, http.StatusOK, "admin/login-account", d)
}

// accountChange is what a member's own account form sends (My Account, the login screens' account page).
type accountChange struct {
	Display, Email      string
	Current, New, Again string // passwords
}

// changeAccount saves a member's own name, e-mail address and password, or returns what is wrong with
// them. errs are the problems the form found itself; nothing is saved while there is one. A new address or
// password needs the current password, within the login form's budget of attempts, and the address is
// applied only once confirmed from the new inbox (pending). u's other fields are saved as they are.
func (s *Server) changeAccount(c *gin.Context, u *store.User, in accountChange, errs []string) (_ []string, pending bool) {
	ctx := c.Request.Context()
	if strings.Contains(in.Display, "@") && in.Display != u.Email && in.Display != in.Email {
		errs = append(errs, "Display name cannot be changed to email address due to privacy concern.")
	}
	if in.Email != "" {
		if _, err := mail.ParseAddress(in.Email); err != nil {
			errs = append(errs, "Please provide a valid email address.")
		} else if other, err := s.store.UserByLoginOrEmail(ctx, in.Email); err == nil && other.ID != u.ID {
			errs = append(errs, "This email address is already registered.")
		}
	}
	emailChange := in.Email != "" && !strings.EqualFold(in.Email, u.Email)
	changePass := in.New != "" || in.Again != "" || (in.Current != "" && !emailChange)
	if changePass {
		switch {
		case in.Current == "":
			errs = append(errs, "Please enter your current password.")
		case in.New == "":
			errs = append(errs, "Please fill out all password fields.")
		case in.Again == "":
			errs = append(errs, "Please re-enter your password.")
		case in.New != in.Again:
			errs = append(errs, "New passwords do not match.")
		}
	} else if emailChange && in.Current == "" {
		errs = append(errs, "Please enter your current password to change your email address.")
	}
	if len(errs) == 0 && (changePass || emailChange) {
		// The same per-account budget as the login form: the current password is a guessable secret.
		id, key, throttled := s.coreBeginAttempt(c, u.Login)
		switch {
		case throttled:
			errs = append(errs, "Too many failed attempts. Please try again in 15 minutes.")
		case !s.checkUserPassword(ctx, u, in.Current):
			s.auth.AttemptFailed(c, id)
			errs = append(errs, "Your current password is incorrect.")
		default:
			s.auth.AttemptSucceeded(c, id, clientIP(c), key)
			if changePass {
				if msg := s.adminsecPasswordProblem(u.Roles, u.Login, u.Email, in.New); msg != "" { // Pursae Security password policy
					errs = append(errs, msg)
				}
			}
		}
	}
	if len(errs) > 0 {
		return errs, false
	}
	u.DisplayName = in.Display
	if !emailChange {
		u.Email = in.Email // a change of letter case only
	}
	if err := s.store.UpdateUserProfile(ctx, u); err != nil {
		return []string{"Could not save your account details."}, false
	}
	s.forumPurge(ctx) // Pursae Forum: display names show on cached forum pages (a no-op tag when the forum is off)
	if changePass {
		if hash, err := auth.HashPassword(in.New); err == nil {
			if s.store.SetUserPassword(ctx, u.ID, hash) == nil {
				s.adminsecPasswordChanged(c, u)
				s.endSessionsAfterPasswordChange(ctx, c, u.ID)
			}
		}
	}
	if emailChange {
		s.sendEmailChangeConfirmation(c, u, in.Email)
	}
	return nil, emailChange
}
