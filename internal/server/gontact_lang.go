package server

import (
	"context"
	"slices"
	"strings"

	"wpgo/internal/i18n"
)

// Languages of Pursae Contact Form: a form has one language (its locale), chosen when it is made or
// duplicated. What nobody changed (the ready-made messages, an untouched standard form) is shown in the
// language of the page it is on; a text the owner wrote stays as written.

// gontactTr translates the ready-made texts into a locale.
func (s *Server) gontactTr(loc string) func(string) string {
	if s.lang != nil && loc != "" && loc != "en_US" {
		if cat := s.lang.Catalog(loc); !cat.Empty() {
			return cat.T
		}
	}
	return func(v string) string { return v }
}

type gfLanguage struct {
	Locale, Name string
	Selected     bool
}

// gontactLanguages are the languages a form can be made in: the site's, English and every other installed
// language or language of Pursae Multi Language.
func (s *Server) gontactLanguages(ctx context.Context, selected string) []gfLanguage {
	locs := []string{s.siteLocale(), "en_US"}
	if s.golylangOn() {
		for _, l := range s.pllLanguages(ctx) {
			locs = append(locs, l.Locale)
		}
	}
	if s.lang != nil {
		locs = append(locs, s.lang.Installed()...)
	}
	var out []gfLanguage
	for _, loc := range locs {
		if loc == "" || slices.ContainsFunc(out, func(x gfLanguage) bool { return x.Locale == loc }) {
			continue
		}
		l := gfLanguage{Locale: loc, Name: loc, Selected: loc == selected}
		if loc == "en_US" {
			l.Name = "English (United States)"
		} else if x, ok := i18n.LanguageByLocale(loc); ok {
			l.Name = x.Native
		}
		out = append(out, l)
	}
	return out
}

// gontactLocale is a posted form language: loc when the screen offers it, else the site's.
func (s *Server) gontactLocale(ctx context.Context, loc string) string {
	if slices.ContainsFunc(s.gontactLanguages(ctx, ""), func(x gfLanguage) bool { return x.Locale == loc }) {
		return loc
	}
	return s.siteLocale()
}

// gontactInLocale puts the ready-made texts of f into the language loc; with mails, the e-mails too.
func (s *Server) gontactInLocale(f *gfForm, loc string, mails bool) *gfForm {
	if loc == "" || loc == f.Locale {
		return f
	}
	out := *f
	out.Locale = loc
	from, to := s.gontactTr(f.Locale), s.gontactTr(loc)
	out.Messages = map[string]string{}
	for k, v := range f.Messages {
		out.Messages[k] = v
	}
	for _, m := range gfMessageDefs {
		if v := f.message(m.Key); v == m.Default || v == from(m.Default) {
			out.Messages[m.Key] = to(m.Default)
		}
	}
	same := func(a, b string) bool { return strings.TrimSpace(a) == strings.TrimSpace(b) }
	was, now := s.gontactDefaultFormIn(f.Locale), s.gontactDefaultFormIn(loc)
	if same(f.Form, was.Form) || same(f.Form, gfDefaultFormTemplate) {
		out.Form = now.Form
	}
	if mails {
		if same(f.Mail.Body, was.Mail.Body) {
			out.Mail.Body = now.Mail.Body
		}
		if same(f.Mail2.Body, was.Mail2.Body) {
			out.Mail2.Body = now.Mail2.Body
		}
	}
	return &out
}

// gontactForPage is f as the page of ctx shows it: in the page's language under Pursae Multi Language.
func (s *Server) gontactForPage(ctx context.Context, f *gfForm) *gfForm {
	if l := s.pllCurrent(ctx); f != nil && l != nil && l.Locale != "" {
		return s.gontactInLocale(f, l.Locale, false)
	}
	return f
}
