package server

import (
	"context"
	"strings"

	"wpgo/internal/wp"
)

// Per-language date and time formats. Date Format and Time Format are registered as strings on
// Languages > Translations: a translation (for example "j F Y" for German) reformats every date
// the site printed with the Settings > General format, with the language's month and weekday names.
// Without a translation a site that keeps the usual format of its own language gets the usual format
// of each language (its language pack's: "j F Y" in Turkish, "j. F Y" in German); a format the owner
// chose otherwise ("Y-m-d") is the same in every language.

// pllDateString is the Translations screen row of a date or time format setting.
func (s *Server) pllDateStrings() []pllRegistered {
	var out []pllRegistered
	for _, o := range []struct{ name, opt string }{{"Date Format", "date_format"}, {"Time Format", "time_format"}} {
		if f := s.settings.String(o.opt); f != "" {
			out = append(out, pllRegistered{Name: o.name, String: f, Group: "WordPress"})
		}
	}
	return out
}

// pllDateFormat is format as dates in language l are printed: see the top of this file.
func (s *Server) pllDateFormat(ctx context.Context, l *pllLanguage, format string) string {
	if tr := strings.TrimSpace(s.pllStringMap(ctx, l.Slug)[format]); tr != "" {
		return tr
	}
	for _, usual := range []string{"F j, Y", "g:i a"} {
		if format == usual || format == s.usualFormat(s.siteLocale(), usual) {
			return s.usualFormat(l.Locale, usual)
		}
	}
	return format
}

// usualFormat is the English date or time format as the language pack of locale has it.
func (s *Server) usualFormat(locale, english string) string {
	if s.lang == nil || locale == "" || locale == "en_US" {
		return english
	}
	return s.lang.Catalog(locale).T(english)
}

// pllReformatDate rewrites text when it is a date or a time in the site formats and the language
// translates that format; ok is false for any other text.
func (s *Server) pllReformatDate(t *pllFrontTable, text string, l *pllLanguage) (string, bool) {
	if t == nil || (t.dateDst == "" && t.timeDst == "") || len(text) > 48 {
		return "", false
	}
	var names *wp.DateNames
	if s.lang != nil {
		if cat := s.lang.Catalog(l.Locale); !cat.Empty() {
			names = cat.DateNames()
		}
	}
	for _, f := range [][2]string{{t.dateSrc, t.dateDst}, {t.timeSrc, t.timeDst}} {
		if f[1] == "" || strings.TrimSpace(text) == "" {
			continue
		}
		if d, ok := wp.ParseDate(text, f[0]); ok {
			return wp.FormatDateNames(d, f[1], names), true
		}
	}
	return "", false
}
