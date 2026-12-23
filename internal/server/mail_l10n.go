package server

import (
	"context"
	"strconv"
	"strings"

	"wpgo/internal/i18n"
	"wpgo/internal/store"
)

// Texts of the e-mails the site sends, in the reader's language (WordPress' switch_to_user_locale()):
// the language of the account the mail goes to, else the site's. The texts are WordPress' own where it
// has them, so its language packs translate them.

type mailText struct{ cat *i18n.Catalog }

// mailTextFor is the text of a mail to the account u (nil: someone without an account).
func (s *Server) mailTextFor(u *store.User) mailText {
	if s.lang == nil {
		return mailText{}
	}
	loc := s.siteLocale()
	if u != nil {
		if v, _ := u.Meta["locale"].(string); v != "" {
			loc = v
		}
	}
	return mailText{cat: s.lang.Catalog(loc)}
}

// mailTextTo is mailTextFor the account with the address addr, if there is one.
func (s *Server) mailTextTo(ctx context.Context, addr string) mailText {
	if addr = strings.TrimSpace(addr); addr != "" {
		if u, err := s.store.UserByLoginOrEmail(ctx, addr); err == nil && strings.EqualFold(u.Email, addr) {
			return s.mailTextFor(u)
		}
	}
	return s.mailTextFor(nil)
}

// T translates a whole message.
func (t mailText) T(msgid string) string {
	if t.cat == nil {
		return msgid
	}
	return t.cat.T(msgid)
}

// F translates a format with %s or %1$s placeholders and fills it.
func (t mailText) F(format string, args ...string) string {
	return i18n.Sprintf(t.T(format), args...)
}

// N translates a format with a number (%s) in the singular or plural.
func (t mailText) N(single, plural string, n int) string {
	if t.cat == nil {
		t.cat = &i18n.Catalog{}
	}
	return i18n.Sprintf(t.cat.N(single, plural, n), strconv.Itoa(n))
}

// Fill translates a message with ###NAME### placeholders and fills them (pairs of name and value).
func (t mailText) Fill(msg string, pairs ...string) string {
	return strings.NewReplacer(pairs...).Replace(t.T(msg))
}

// memberCtx is ctx in the language of a member (their profile language, else the site's default), for the
// links of a mail another visitor's request sends.
func (s *Server) memberCtx(ctx context.Context, u *store.User) context.Context {
	if !s.golylangOn() {
		return ctx
	}
	l := s.pllDefault(ctx)
	if v, _ := u.Meta["locale"].(string); v != "" {
		for _, x := range s.pllLanguages(ctx) {
			if x.Locale == v {
				l = x
				break
			}
		}
	}
	if l == nil {
		return ctx
	}
	return context.WithValue(ctx, pllCtxKey{}, &pllReq{srv: s, Lang: l, Front: true})
}

// signupLocale is the language to keep for an account made on the page of ctx: "" on a page in the
// site's own language, so the account follows the site if its language changes.
func (s *Server) signupLocale(ctx context.Context) string {
	l, def := s.pllCurrent(ctx), s.pllDefault(ctx)
	if l == nil || l.Locale == "" || (def != nil && l.Slug == def.Slug) || !validLanguage(l.Locale) {
		return ""
	}
	return l.Locale
}
