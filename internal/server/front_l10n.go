package server

import (
	"context"
	"html"
	"strings"

	"wpgo/internal/i18n"
	"wpgo/internal/wp"
)

// Core's own front-end strings (post navigation, the comment form): WordPress prints them with
// __() in the "default" text domain, so they follow get_locale() — or the current language with
// Polylang. With Pursae Multi Language on and a request language, frontT goes through pllGettext:
// the Strings translations table first, then the language packs, and the string is recorded under
// the core source (Languages › Translations, group "Pursae") so it can be translated there when no
// pack has it. Without a request language it uses the site language's catalog.

const frontDomain = "default" // WordPress core's text domain

// frontT is __( msgid ) for a core front-end string, as plain text (not escaped).
func (s *Server) frontT(ctx context.Context, msgid string) string {
	if s.golylangOn() {
		if r := pllFrom(ctx); r != nil && r.Lang != nil {
			return s.pllGettext(ctx, msgid, "", 0, "", frontDomain, "core")
		}
	}
	if s.lang == nil {
		return msgid
	}
	return s.lang.Catalog(s.siteLocale()).T(msgid)
}

// frontX is _x( msgid, context ). A translation the site already made for the bare text under
// Languages › Translations (recorded as page text by earlier versions) still wins.
func (s *Server) frontX(ctx context.Context, msgid, context string) string {
	if s.golylangOn() {
		if r := pllFrom(ctx); r != nil && r.Lang != nil {
			if tr := s.pllStringMap(ctx, r.Lang.Slug)[msgid]; tr != "" {
				pllMarkKnown(ctx, tr, msgid)
				return tr
			}
		}
	}
	return s.pllGettext(ctx, msgid, "", 0, context, frontDomain, "core")
}

// frontN is _n( single, plural, n ), the placeholders still in it.
func (s *Server) frontN(ctx context.Context, single, plural string, n int) string {
	return s.pllGettext(ctx, single, plural, n, "", frontDomain, "core")
}

// frontE is esc_html__( msgid ).
func (s *Server) frontE(ctx context.Context, msgid string) string {
	return html.EscapeString(s.frontT(ctx, msgid))
}

// frontH is sprintf( __( format ), args… ) where the format holds HTML entities of its own
// ("&#8220;%s&#8221;"), as WordPress writes some of them. args are HTML already. Markup in a
// translation is not let through.
func (s *Server) frontH(ctx context.Context, format string, args ...string) string {
	tr := s.frontT(ctx, format)
	if strings.ContainsAny(tr, "<>") {
		tr = strings.NewReplacer("<", "&lt;", ">", "&gt;").Replace(tr)
	}
	out := i18n.Sprintf(tr, args...)
	if !strings.Contains(out, "<") {
		pllMarkKnown(ctx, html.UnescapeString(out), format)
	}
	return out
}

// frontM is sprintf( __( format ), args… ) for a format that holds markup of its own
// ("%1$s on %2$s</span>"), as some WordPress texts do. The format is cut down to post markup; args
// are HTML already.
func (s *Server) frontM(ctx context.Context, format string, args ...string) string {
	return i18n.Sprintf(wp.KsesPost(s.frontT(ctx, format)), args...)
}

// frontMN is frontM for a text with a plural.
func (s *Server) frontMN(ctx context.Context, single, plural string, n int, args ...string) string {
	return i18n.Sprintf(wp.KsesPost(s.frontN(ctx, single, plural, n)), args...)
}

// rcFrontT and rcFrontE are frontT and frontE for a block that has only the render context.
func rcFrontT(ctx context.Context, msgid string) string {
	if rc := renderFrom(ctx); rc != nil && rc.s != nil {
		return rc.s.frontT(ctx, msgid)
	}
	return msgid
}

func rcFrontE(ctx context.Context, msgid string) string {
	return html.EscapeString(rcFrontT(ctx, msgid))
}

// frontEf is sprintf( esc_html__( format ), args… ): the translated format is escaped, args are
// HTML already (escaped by the caller).
func (s *Server) frontEf(ctx context.Context, format string, args ...string) string {
	out := i18n.Sprintf(html.EscapeString(s.frontT(ctx, format)), args...)
	if !strings.Contains(out, "<") {
		// The whole sentence is a translated string: the page string pass does not record it as
		// page text (it holds a user's name).
		pllMarkKnown(ctx, html.UnescapeString(out), format)
	}
	return out
}
