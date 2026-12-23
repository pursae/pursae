package webbuilder

import (
	"strings"
	"sync"
	"sync/atomic"

	"golang.org/x/net/html"
)

// ScopeMarkup limits the CSS of a design's head (or of its header's or footer's markup) to sc:
// <style> elements in place, and stylesheet links by the address link gives for them ("" = as it
// is). Everything else stays byte for byte. id names link in the cache.
func ScopeMarkup(src string, sc CSSScope, id string, link func(href string) string) string {
	if !strings.Contains(src, "<style") && !strings.Contains(src, "<link") && !strings.Contains(src, "<STYLE") && !strings.Contains(src, "<LINK") {
		return src
	}
	key := id + "\x00" + sc.guard() + "\x00" + src
	if v, ok := scopeMarkupCache.Load(key); ok {
		return v.(string)
	}
	out := scopeMarkup(src, sc, link)
	if scopeMarkupN.Add(1) > 128 { // a small cache: the same few heads come back on every request
		scopeMarkupCache.Clear()
		scopeMarkupN.Store(0)
	}
	scopeMarkupCache.Store(key, out)
	return out
}

var (
	scopeMarkupCache sync.Map
	scopeMarkupN     atomic.Int64
)

func scopeMarkup(src string, sc CSSScope, link func(href string) string) string {
	var b strings.Builder
	b.Grow(len(src) + len(src)/2)
	z := html.NewTokenizer(strings.NewReader(src))
	in := ""
	for {
		tt := z.Next()
		raw := string(z.Raw())
		switch tt {
		case html.ErrorToken:
			b.WriteString(raw)
			return b.String()
		case html.StartTagToken, html.SelfClosingTagToken:
			t := z.Token()
			in = t.Data
			if in == "link" {
				raw = scopeLink(raw, t, link)
			}
		case html.EndTagToken:
			in = ""
		case html.TextToken:
			switch in {
			case "style":
				raw = strings.ReplaceAll(ScopeCSS(raw, sc), "</", `<\/`)
			case "noscript":
				raw = scopeMarkup(raw, sc, link)
			}
		}
		b.WriteString(raw)
	}
}

func scopeLink(raw string, t html.Token, link func(href string) string) string {
	sheet := false
	for _, a := range t.Attr {
		v := " " + strings.ToLower(a.Val) + " "
		sheet = sheet || a.Key == "rel" && strings.Contains(v, " stylesheet ") || a.Key == "as" && v == " style "
	}
	if !sheet || link == nil {
		return raw
	}
	for i, a := range t.Attr {
		if a.Key == "href" {
			if to := link(a.Val); to != "" && to != a.Val {
				t.Attr[i].Val = to
				return t.String()
			}
		}
	}
	return raw
}

// HeadsShareStyle reports whether two heads have a <style> element in common: parts of one design
// whose CSS is written into its pages.
func HeadsShareStyle(a, b string) bool {
	styles := map[string]bool{}
	each := func(src string, fn func(css string) bool) bool {
		z := html.NewTokenizer(strings.NewReader(src))
		for in := false; ; {
			switch z.Next() {
			case html.ErrorToken:
				return false
			case html.StartTagToken:
				name, _ := z.TagName()
				in = string(name) == "style"
			case html.TextToken:
				if css := strings.TrimSpace(string(z.Raw())); in && css != "" && fn(css) {
					return true
				}
			case html.EndTagToken:
				in = false
			}
		}
	}
	each(a, func(css string) bool { styles[css] = true; return false })
	return len(styles) > 0 && each(b, func(css string) bool { return styles[css] })
}
