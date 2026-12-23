package i18n

import (
	"html"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"wpgo/internal/wp"
)

// TranslateHTML translates a rendered admin page: text between tags and the user-facing
// attributes (title, placeholder, aria-label, alt, label, button values) whose text is a msgid
// of the catalog, or matches a msgid with printf placeholders ("%s items"). Scripts, styles,
// <textarea>, <pre>, <code>, comments and user content (post titles, names: elements marked
// translate="no" or data-l10n="no") are never touched.
func (c *Catalog) TranslateHTML(doc []byte) []byte { return c.TranslateHTMLKeep(doc, nil) }

// TranslateHTMLKeep is TranslateHTML for markup with names somebody typed: a text, or an attribute,
// for which keep returns true stays as it is. keep gets the plain text without outer space.
func (c *Catalog) TranslateHTMLKeep(doc []byte, keep func(text string) bool) []byte {
	if c.Empty() || len(doc) == 0 {
		return doc
	}
	src := string(doc)
	var out strings.Builder
	out.Grow(len(src) + len(src)/8)
	skipName, skipDepth := "", 0 // the element that opened a translate="no" region, and its nesting
	kept := func(t string) bool {
		if keep == nil {
			return false
		}
		t = strings.TrimSpace(t)
		return t != "" && keep(html.UnescapeString(collapseWS(t)))
	}
	i := 0
	for i < len(src) {
		lt := strings.IndexByte(src[i:], '<')
		if lt < 0 {
			out.WriteString(c.text(src[i:], skipDepth > 0 || kept(src[i:])))
			break
		}
		out.WriteString(c.text(src[i:i+lt], skipDepth > 0 || kept(src[i:i+lt])))
		i += lt
		// Comments.
		if strings.HasPrefix(src[i:], "<!--") {
			end := strings.Index(src[i+4:], "-->")
			if end < 0 {
				out.WriteString(src[i:])
				break
			}
			out.WriteString(src[i : i+4+end+3])
			i += 4 + end + 3
			continue
		}
		gt := tagEndAt(src, i)
		if gt < 0 {
			out.WriteString(src[i:])
			break
		}
		tag := src[i : gt+1]
		name, closing := tagName(tag)
		i = gt + 1
		if name == "" {
			out.WriteString(tag)
			continue
		}
		if closing {
			out.WriteString(tag)
			if skipDepth > 0 && name == skipName {
				skipDepth--
			}
			continue
		}
		selfClosing := strings.HasSuffix(tag, "/>") || voidElements[name]
		attrs := scanAttrs(tag)
		if skipDepth > 0 {
			if name == skipName && !selfClosing {
				skipDepth++
			}
			out.WriteString(tag)
		} else if userText(attrs) && !seedText(src, i) || name == "option" && !attrs.has("value") || quickEditData(attrs) {
			// userText marks user content; an <option> without a value submits its text;
			// the list tables' hidden quick-edit data (id="inline_N") holds raw values.
			out.WriteString(tag)
			if !selfClosing {
				skipName, skipDepth = name, 1
			}
		} else {
			out.WriteString(c.attrs(tag, name, attrs, kept))
			// <th data-l10n="woocommerce">Order</th>: a word that means something else there.
			if domain, ok := attrs.get("data-l10n"); ok && !selfClosing {
				if end := strings.IndexByte(src[i:], '<'); end >= 0 {
					if tr, ok := c.inDomain(domain, strings.TrimSpace(src[i:i+end])); ok {
						out.WriteString(tr)
						i += end
						continue
					}
				}
			}
			// The document title: "Page &lsaquo; Plugin &lsaquo; Site &#8212; Pursae" translates every
			// part but the site's ("Analytics &rsaquo; Orders" part by part).
			if name == "title" {
				if end := indexClose(src, i, "title"); end >= 0 {
					if tr, ok := c.translateTitle(src[i:end]); ok {
						out.WriteString(tr)
						i = end
						continue
					}
				}
			}
			// "<label><input type="checkbox"> Sentence with <code>markup</code></label>": the control
			// leads, the sentence after it is one message (not a fragment on each side of the markup).
			if name == "label" && !selfClosing {
				if ctl, after, ok := leadingControl(src, i); ok {
					if inner, end, ok := inlineContent(src, after, name); ok {
						if tr, ok := c.translateMarkup(inner, keep); ok {
							out.WriteString(src[i:ctl] + c.attrs(src[ctl:after], "input", scanAttrs(src[ctl:after]), kept) + tr)
							i = end
							continue
						}
						if MissHook != nil {
							MissHook(spaceRun.ReplaceAllString(strings.TrimSpace(inner), " "))
						}
					}
				}
			}
			// A sentence with inline markup ("… <a href="%s">…</a>.") is one message.
			if containers[name] && !selfClosing {
				if inner, end, ok := inlineContent(src, i, name); ok {
					if tr, ok := c.translateMarkup(inner, keep); ok {
						out.WriteString(tr)
						i = end
						continue
					}
					if MissHook != nil {
						MissHook(spaceRun.ReplaceAllString(strings.TrimSpace(inner), " "))
					}
				}
			}
		}
		// Raw-text elements: copy through to the closing tag untouched. WordPress' Underscore templates
		// (<script type="text/template" id="tmpl-…">) are HTML that PHP translated before printing them:
		// their text is translated like the page's ("New version available."); the template's code
		// (<# … #>, {{ data.… }}) never matches a message and is copied as it is.
		if t, _ := attrs.get("type"); name == "script" && strings.EqualFold(t, "text/template") && skipDepth == 0 {
			continue
		}
		if rawElements[name] && !selfClosing {
			end := indexClose(src, i, name)
			if end < 0 {
				out.WriteString(src[i:])
				break
			}
			out.WriteString(src[i:end])
			i = end
		}
	}
	return []byte(out.String())
}

// inDomain translates a word the way one plugin's pack does. "Order" is a sort order in WordPress'
// pack and a purchase in WooCommerce's: an element says which with data-l10n="woocommerce". Our own
// strings hold such a word with the domain as its context.
func (c *Catalog) inDomain(domain, text string) (string, bool) {
	if domain == "" || strings.EqualFold(domain, "no") || text == "" {
		return "", false
	}
	msgid := html.UnescapeString(text)
	for _, l := range c.layers {
		if l.domain == domain {
			if e, ok := l.mo.entries[msgid]; ok && e[0] != msgid {
				return html.EscapeString(e[0]), true
			}
		}
	}
	if e, _ := c.find(domain + ctxSep + msgid); e != nil {
		return html.EscapeString(e[0]), true
	}
	return "", false
}

// userText reports whether an element is marked as user content: translate="no", or data-l10n="no" on
// the site's pages, which leaves the browser's own translation of the page to the visitor.
func userText(a attrList) bool {
	for _, k := range []string{"translate", "data-l10n"} {
		if v, ok := a.get(k); ok && strings.EqualFold(v, "no") {
			return true
		}
	}
	return false
}

// seedText reports whether the text at i is the name of a term the installer made, which WordPress'
// own catalogs translate and nobody typed.
func seedText(src string, i int) bool {
	end := strings.IndexByte(src[i:], '<')
	return end >= 0 && strings.TrimSpace(strings.ReplaceAll(src[i:i+end], "&nbsp;", " ")) == "Uncategorized"
}

var rawElements = map[string]bool{"script": true, "style": true, "textarea": true, "pre": true, "code": true}

var voidElements = map[string]bool{"area": true, "base": true, "br": true, "col": true, "embed": true, "hr": true, "img": true,
	"input": true, "link": true, "meta": true, "source": true, "track": true, "wbr": true}

// MissHook, when set, receives every text that had no translation (development: finding the
// strings WordPress Go needs translations of its own for).
var MissHook func(text string)

// text translates one text node, keeping its surrounding whitespace.
func (c *Catalog) text(t string, skip bool) string {
	if skip {
		return t
	}
	core := strings.TrimSpace(t)
	if core == "" || !hasLetter(core) {
		return t
	}
	tr, ok := c.translateText(core)
	if !ok {
		c.miss(core)
		return t
	}
	lead := t[:strings.Index(t, core)]
	return lead + tr + t[len(lead)+len(core):]
}

// Text translates plain text the way a text node of a page is translated (messages, printf
// patterns, dates): for strings a script shows, like a progress line.
func (c *Catalog) Text(plain string) string {
	if c.Empty() || strings.TrimSpace(plain) == "" {
		return plain
	}
	return html.UnescapeString(c.text(html.EscapeString(plain), false))
}

var spaceRun = regexp.MustCompile(`\s+`)

// miss reports escaped text without a translation to MissHook, unless the language writes the
// message as it is ("Peru" in Turkish).
func (c *Catalog) miss(core string) {
	if MissHook == nil {
		return
	}
	plain := html.UnescapeString(collapseWS(core))
	if !c.has(plain) && !c.has(core) {
		MissHook(plain)
	}
}

// translateText translates escaped HTML text; the result is escaped HTML too.
func (c *Catalog) translateText(core string) (string, bool) {
	norm := collapseWS(core)
	plain := html.UnescapeString(norm)
	// "First name&nbsp;" before the required marker, "&nbsp;&nbsp;Shoes" in a list of parents: the
	// no-break spaces stay around the message.
	if t := strings.TrimSpace(plain); t != plain && t != "" {
		if tr, ok := c.lookup(t); ok {
			i := strings.Index(plain, t)
			return strings.ReplaceAll(plain[:i]+escapeText(tr)+plain[i+len(t):], "\u00a0", "&nbsp;"), true
		}
	}
	// msgids keep entities as WordPress writes them ("&hellip;"), so try the raw text first.
	if tr, ok := c.lookup(norm); ok {
		return escapeText(tr), true
	}
	if tr, ok := c.lookup(plain); ok {
		return escapeText(tr), true
	}
	// "Settings:" and "Settings" are usually the same message.
	if strings.HasSuffix(plain, ":") {
		if tr, ok := c.lookup(strings.TrimSuffix(plain, ":")); ok {
			return escapeText(tr) + ":", true
		}
	}
	if tr, ok := c.matchPattern(plain); ok {
		return escapeText(tr), true
	}
	if tr, ok := c.translateDate(plain); ok {
		return escapeText(tr), true
	}
	if tr, ok := c.translateParts(plain, 0); ok {
		return escapeText(tr), true
	}
	return "", false
}

var (
	monthNames = []string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}
	dateRe     = regexp.MustCompile(`^([A-Z][a-z]+) (\d{1,2})(?:, (\d{4}))?(?:( at | @ |, | )(\d{1,2}):(\d{2})(?::(\d{2}))?(?: ?(am|pm|AM|PM))?)?$`)
)

// translateDate translates a date the way this language writes it: "December 22, 2026" is
// "22 Aralık 2026" in Turkish, "Dec 22, 2026 at 11:58 pm" is "22 Ara 2026, 23:58" and "Nov 24" on a
// chart "24 Kas". Order and clock come from the formats WordPress' own packs translate.
func (c *Catalog) translateDate(plain string) (string, bool) {
	m := dateRe.FindStringSubmatch(plain)
	if m == nil {
		return c.translateDateNames(plain)
	}
	names := c.DateNames()
	month := slices.Index(monthNames, m[1]) + 1
	date, own := c.T("F j, Y"), names.Months[max(month-1, 0)]
	if month == 0 {
		en := wp.EnglishDateNames()
		month = slices.Index(en.MonthsShort[:], m[1]) + 1
		date, own = c.T("M j, Y"), names.MonthsShort[max(month-1, 0)]
	}
	if month == 0 {
		return c.translateDateNames(plain) // "Friday 5"
	}
	if own == m[1] && !c.has(m[1]) {
		return "", false
	}
	day, _ := strconv.Atoi(m[2])
	year, _ := strconv.Atoi(m[3])
	if m[3] == "" {
		year, date = 2000, dayAndMonth(date) // a leap year: "Feb 29" stays that day
	}
	hour, _ := strconv.Atoi(m[5])
	minute, _ := strconv.Atoi(m[6])
	second, _ := strconv.Atoi(m[7])
	switch strings.ToLower(m[8]) {
	case "pm":
		hour = hour%12 + 12
	case "am":
		hour %= 12
	}
	t := time.Date(year, time.Month(month), day, hour, minute, second, 0, time.UTC)
	if t.Day() != day || t.Month() != time.Month(month) || hour > 23 || minute > 59 {
		return "", false
	}
	out := wp.FormatDateNames(t, date, names)
	if m[5] == "" {
		return out, true
	}
	clock := "H:i"
	if m[8] != "" {
		clock = c.T("g:i a")
	}
	if m[7] != "" {
		clock = strings.Replace(clock, "i", "i:s", 1)
	}
	at := wp.FormatDateNames(t, clock, names)
	if m[4] == " at " {
		return Sprintf(c.T("%1$s at %2$s"), out, at), true
	}
	return out + m[4] + at, true
}

// dateArg is an argument of a pattern: a full date ("added on December 22, 2026 at 11:58 pm") in the
// language's own form, anything else as it is.
func (c *Catalog) dateArg(a string) string {
	if m := dateRe.FindStringSubmatch(a); m != nil && m[3] != "" {
		if tr, ok := c.translateDate(a); ok {
			return tr
		}
	}
	if t, err := time.Parse("3:04 pm", a); err == nil { // "Last checked on %1$s at %2$s."
		return wp.FormatDateNames(t, c.T("g:i a"), c.DateNames())
	}
	return a
}

// dayAndMonth is a date format without its year: "j F Y" is "j F", "j. F Y" is "j. F", "F j, Y" is
// "F j".
func dayAndMonth(format string) string {
	first, last := -1, -1
	for i := 0; i < len(format); i++ {
		switch format[i] {
		case '\\':
			i++
		case 'j', 'd', 'S', 'F', 'M', 'm', 'n':
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return format
	}
	return format[first : last+1]
}

// partSeps join messages that are translated one by one: "Turkey — Adana" (a country and a
// state), "Shop · Minimal apparel boutique" (a category and a description), "Alaska, United
// States (US)". A comma only joins when every part is a message of its own.
var partSeps = []string{" — ", " · ", " | ", " – ", " › ", ", "}

// codePart is a part that stays as it is: a currency or country code, a number, a symbol.
var codePart = regexp.MustCompile(`^(?:[A-Z]{2,4}|[^\p{L}]*|\([^()]*\))$`)

// has reports whether msgid is a message of the catalog, even one translated as itself.
func (c *Catalog) has(msgid string) bool {
	e, _ := c.find(msgid)
	return e != nil
}

// nameLike reports whether a part reads as a proper name ("Adana", "Rio Grande do Sul",
// "Crumb & Crust"): a few words, the first capitalized, no sentence punctuation.
func nameLike(p string) bool {
	w := strings.Fields(p)
	if len(w) == 0 || len(w) > 4 || strings.ContainsAny(p, ".!?:;") {
		return false
	}
	r := []rune(w[0])
	return unicode.IsUpper(r[0])
}

var (
	namedID       = regexp.MustCompile(`\((?:ID: |#)\d+`)
	trailingParen = regexp.MustCompile(`^(.*\p{L}.*?)(\s*\([^()]*\))$`)
	edgePunct     = regexp.MustCompile(`^([^\p{L}\p{N}"'“‘(\[{]*)(.*?\p{L}.*?)([^\p{L}\p{N}"'”’)\]}%]*)$`)
)

// translateParts translates text made of messages that the page put together: separated
// parts, a trailing parenthesis ("Algerian dinar (د.ج)") or punctuation around a message ("> Add
// shipping zone"). "Shop (ID: 5)" and "Alex (#1 – …)" name a page or a person: not messages.
func (c *Catalog) translateParts(plain string, depth int) (string, bool) {
	if depth > 2 || namedID.MatchString(plain) {
		return "", false
	}
	one := func(p string) (string, bool) {
		if tr, ok := c.lookup(p); ok {
			return tr, true
		}
		return c.translateParts(p, depth+1)
	}
	for _, sep := range partSeps {
		if !strings.Contains(plain, sep) {
			continue
		}
		parts := strings.Split(plain, sep)
		if sep == ", " && (len(parts) != 2 || len(strings.Fields(plain)) > 6) {
			continue
		}
		translated := 0
		for i, p := range parts {
			p = strings.TrimSpace(p)
			if codePart.MatchString(p) {
				continue
			}
			tr, ok := one(p)
			if !ok && c.has(p) { // a message the language writes the same ("Türkiye" in Turkish)
				tr, ok = p, true
			}
			if !ok {
				if nameLike(p) { // "Adana" in "Turkey — Adana" is a place name, not a message
					continue
				}
				translated = -1
				break
			}
			parts[i] = tr
			translated++
		}
		if translated > 0 {
			return strings.Join(parts, sep), true
		}
	}
	if m := trailingParen.FindStringSubmatch(plain); m != nil {
		if tr, ok := one(strings.TrimSpace(m[1])); ok {
			return tr + m[2], true
		}
	}
	if m := edgePunct.FindStringSubmatch(plain); m != nil && (m[1] != "" || m[3] != "") && m[2] != plain {
		if tr, ok := c.lookup(m[2]); ok {
			return m[1] + tr + m[3], true
		}
	}
	return "", false
}

var entityRe = regexp.MustCompile(`^&(#[0-9]+|#[xX][0-9a-fA-F]+|[a-zA-Z][a-zA-Z0-9]*);`)

// escapeText escapes a translation for HTML text like esc_html(): existing entities
// ("&#8220;", "&hellip;") are kept, not double-encoded.
func escapeText(s string) string {
	if !strings.ContainsAny(s, "<>&\"") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch ch := s[i]; ch {
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '&':
			if entityRe.MatchString(s[i:]) {
				b.WriteByte('&')
			} else {
				b.WriteString("&amp;")
			}
		default:
			b.WriteByte(ch)
		}
	}
	return b.String()
}

func hasLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

var containers = map[string]bool{"p": true, "label": true, "td": true, "th": true, "li": true, "span": true, "div": true,
	"dd": true, "dt": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "legend": true,
	"figcaption": true, "button": true, "a": true, "strong": true, "em": true, "small": true, "caption": true}

var inlineTags = map[string]bool{"img": true, "a": true, "strong": true, "em": true, "b": true, "i": true, "code": true, "cite": true, "span": true,
	"abbr": true, "br": true, "kbd": true, "small": true, "sup": true, "sub": true}

// inlineContent returns the content of the element opened just before src[i] when it holds
// text with inline markup only (no block elements, no element of the same name), and the
// index of its closing tag. Inline elements marked translate="no" may be part of it: a message
// matches them with placeholders ("<span translate="no">%s</span> file(s) moved") and keeps
// their content as it is.
func inlineContent(src string, i int, name string) (string, int, bool) {
	limit := i + 2000
	if limit > len(src) {
		limit = len(src)
	}
	depth := 0 // nested elements of the same name ("Required fields are marked <span class="required">*</span>" in a span)
	for k := i; k < limit; k++ {
		if src[k] != '<' {
			continue
		}
		gt := tagEndAt(src, k)
		if gt < 0 || gt >= limit {
			return "", 0, false
		}
		tag := src[k : gt+1]
		n, closing := tagName(tag)
		if n == name && closing {
			if depth == 0 {
				inner := src[i:k]
				if !strings.Contains(inner, "<") || !hasLetter(inner) {
					return "", 0, false
				}
				return inner, k, true
			}
			depth--
		} else if !inlineTags[n] {
			return "", 0, false
		} else if n == name && !strings.HasSuffix(tag, "/>") && !voidElements[n] {
			depth++
		}
		k = gt
	}
	return "", 0, false
}

// translateTitle translates the parts of a document title before the site's name: "Settings ‹
// Pursae Security &lsaquo; Site &#8212; Pursae", "Analytics &rsaquo; Orders &lsaquo; …".
func (c *Catalog) translateTitle(t string) (string, bool) {
	cut := strings.LastIndex(t, " &lsaquo; ")
	if cut < 0 {
		return "", false
	}
	page, site := t[:cut], t[cut:]
	if tr, ok := c.translateText(strings.TrimSpace(page)); ok {
		return tr + site, true
	}
	seps := titleSep.FindAllStringIndex(page, -1)
	any, last := false, 0
	var b strings.Builder
	for i := 0; i <= len(seps); i++ {
		end := len(page)
		if i < len(seps) {
			end = seps[i][0]
		}
		part := page[last:end]
		if tr, ok := c.translateText(strings.TrimSpace(part)); ok {
			part, any = tr, true
		}
		b.WriteString(part)
		if i < len(seps) {
			b.WriteString(page[seps[i][0]:seps[i][1]])
			last = seps[i][1]
		}
	}
	return b.String() + site, any
}

var titleSep = regexp.MustCompile(`\s+(?:&lsaquo;|‹|&rsaquo;|›)\s+`)

// leadingControl finds an <input> that opens the content at src[i] (after whitespace): its
// start, and the index just past it.
func leadingControl(src string, i int) (int, int, bool) {
	k := i
	for k < len(src) && isSpace(src[k]) {
		k++
	}
	if k+6 >= len(src) || !strings.EqualFold(src[k:k+6], "<input") || !(isSpace(src[k+6]) || src[k+6] == '>' || src[k+6] == '/') {
		return 0, 0, false
	}
	gt := tagEndAt(src, k)
	if gt < 0 {
		return 0, 0, false
	}
	if userText(scanAttrs(src[k : gt+1])) {
		return 0, 0, false
	}
	return k, gt + 1, true
}

// translateMarkup translates inner HTML that WordPress writes as one message with markup.
func (c *Catalog) translateMarkup(inner string, keep func(string) bool) (string, bool) {
	core := strings.TrimSpace(inner)
	norm := collapseWS(core)
	tr, ok := c.lookup(norm)
	if !ok {
		tr, ok = c.matchMarkup(norm, keep)
	}
	if !ok { // "Howdy, %s" with the name's markup as the argument
		c.patOnce.Do(c.buildPatterns)
		tr, ok = c.matchIn(c.patterns, norm, true, keep)
	}
	if !ok {
		return "", false
	}
	lead := inner[:strings.Index(inner, core)]
	return lead + tr + inner[len(lead)+len(core):], true
}

// translatableAttrs are the attributes WordPress' own strings go into.
var translatableAttrs = map[string]bool{"title": true, "placeholder": true, "aria-label": true, "alt": true, "label": true,
	"data-title": true, "data-colname": true, "aria-description": true}

func (c *Catalog) attrs(tag, name string, a attrList, kept func(string) bool) string {
	var b strings.Builder
	last := 0
	button := false
	if name == "input" {
		typ, _ := a.get("type")
		switch strings.ToLower(typ) {
		case "submit", "button", "reset":
			button = true
		}
	}
	for _, at := range a {
		if at.valStart < 0 || !(translatableAttrs[at.name] || at.name == "value" && button) {
			continue
		}
		val := tag[at.valStart:at.valEnd]
		core := strings.TrimSpace(val)
		if core == "" || !hasLetter(core) || kept(core) {
			continue
		}
		domain, _ := a.get("data-l10n")
		tr, ok := c.inDomain(domain, core)
		if !ok {
			tr, ok = c.translateText(core)
		}
		if !ok {
			c.miss(core)
			continue
		}
		if at.quote != 0 {
			tr = strings.ReplaceAll(tr, string(at.quote), map[byte]string{'"': "&quot;", '\'': "&#039;"}[at.quote])
		} else {
			tr = `"` + strings.ReplaceAll(tr, `"`, "&quot;") + `"`
		}
		b.WriteString(tag[last:at.valStart])
		b.WriteString(tr)
		last = at.valEnd
	}
	if last == 0 {
		return tag
	}
	b.WriteString(tag[last:])
	return b.String()
}

// Printf patterns ------------------------------------------------------------------------

type pattern struct {
	re    *regexp.Regexp
	lit   int   // letters of literal text: the most specific of several matching messages wins
	args  []int // argument number of each capture group (1-based)
	forms entry // the translation; several forms for a plural message
	rule  *pluralRule
	// verb: one word and a name ("Select %s"). plain, when set, is the wording for a name when the
	// translation says more than the message ("Delete %s" is "%s eklentisini sil", delete the plugin
	// %s, in WordPress' Turkish): "Sil: %s".
	verb  bool
	plain string
	// small: only words like "is", "of" and "not" between two names.
	small  bool
	markup bool // the message itself holds HTML
	// count: a plural message that opens with its number ("%s pages"): "Entry pages" is not one.
	count bool
}

var placeholderRe = regexp.MustCompile(`%(?:(\d+)\$)?[-+ 0#']*\d*(?:\.\d+)?([sdfuFxXeEgGc%])`)

func (c *Catalog) buildPatterns() {
	c.patterns, c.markup = map[string][]*pattern{}, map[string][]*pattern{}
	seen := map[string]bool{}
	narrow := map[string]*pattern{} // verb messages whose translations so far say more than the message
	narrowKey := map[string]string{}
	add := func(msgid string, e entry, rule *pluralRule, plural bool) {
		if _, id, ok := strings.Cut(msgid, ctxSep); ok {
			msgid = id
		}
		if seen[msgid] {
			return
		}
		markup := strings.Contains(msgid, "<")
		if !strings.Contains(msgid, "%") && !markup {
			return
		}
		p, key := compilePattern(msgid, markup)
		if p != nil {
			p.markup = markup
			p.count = plural && !markup && len(p.args) == 1 && strings.HasPrefix(msgid, "%")
		}
		if p != nil && p.verb && litWords(e[0]) > 1 {
			// Another package may translate the same words without the noun ("%s seç").
			if narrow[msgid] == nil {
				p.forms, p.rule = e, rule
				narrow[msgid], narrowKey[msgid] = p, key
			}
			return
		}
		seen[msgid] = true
		if p != nil {
			p.forms, p.rule = e, rule
			if markup {
				c.markup[key] = append(c.markup[key], p)
			} else {
				c.patterns[key] = append(c.patterns[key], p)
			}
		}
	}
	for _, l := range c.layers {
		counted := map[string]bool{} // the singulars of plural messages
		for _, one := range l.mo.plurals {
			counted[one] = true
		}
		for _, msgid := range sortedKeys(l.mo.entries) { // a fixed order: equally specific patterns are tried in it
			add(msgid, l.mo.entries[msgid], l.mo.plural, counted[msgid] || len(l.mo.entries[msgid]) > 1)
		}
		for _, pl := range sortedKeys(l.mo.plurals) {
			add(pl, l.mo.entries[l.mo.plurals[pl]], l.mo.plural, true)
		}
	}
	for _, msgid := range sortedKeys(narrow) {
		if seen[msgid] {
			continue
		}
		p := narrow[msgid]
		if tr, ok := c.lookup(strings.Fields(msgid)[0]); ok {
			p.plain = tr + ": %1$s"
		}
		c.patterns[narrowKey[msgid]] = append(c.patterns[narrowKey[msgid]], p)
	}
}

// litWords counts the words of a message besides its placeholders.
func litWords(msg string) int {
	n := 0
	for _, w := range strings.Fields(placeholderRe.ReplaceAllString(stripTags(msg), " ")) {
		if hasLetter(w) {
			n++
		}
	}
	return n
}

var (
	verbMsg    = regexp.MustCompile(`^\p{L}+ %(?:1\$)?s$`)
	smallWords = map[string]bool{"is": true, "not": true, "in": true, "on": true, "of": true, "by": true, "and": true, "or": true,
		"to": true, "with": true, "for": true, "at": true, "from": true, "via": true, "a": true, "the": true}
)

// smallOnly reports whether a message with two or more names has only words like "is" between them.
func smallOnly(msgid string, args int) bool {
	if args < 2 {
		return false
	}
	for _, w := range strings.FieldsFunc(placeholderRe.ReplaceAllString(stripTags(msgid), " "), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if !smallWords[strings.ToLower(w)] {
			return false
		}
	}
	return true
}

// compilePattern turns "%1$s of %2$s" into ^(.+?) of (.+?)$ and returns it with the first word
// of its longest literal (the lookup key). Patterns with too little literal text are skipped:
// "%s" alone would match everything.
func compilePattern(msgid string, raw bool) (*pattern, string) {
	unesc := html.UnescapeString
	if raw { // markup messages match the escaped HTML as written
		unesc = func(v string) string { return v }
	}
	quote := func(lit string) string {
		return strings.ReplaceAll(regexp.QuoteMeta(spaceRun.ReplaceAllString(unesc(lit), " ")), " ", `\s+`)
	}
	var re strings.Builder
	re.WriteString("^")
	var args []int
	last, seq := 0, 0
	for _, m := range placeholderRe.FindAllStringSubmatchIndex(msgid, -1) {
		re.WriteString(quote(msgid[last:m[0]]))
		last = m[1]
		if msgid[m[4]:m[5]] == "%" {
			re.WriteString("%")
			continue
		}
		var n int
		if m[2] >= 0 {
			n, _ = strconv.Atoi(msgid[m[2]:m[3]])
		} else {
			seq++
			n = seq
		}
		args = append(args, n)
		verb := msgid[m[4]:m[5]]
		if strings.ContainsAny(verb, "dfuF") {
			re.WriteByte('(')
			if verb != "u" {
				re.WriteString(`[+-]?`)
			}
			re.WriteString(`[\d.,\s\x{00a0}]+?)`)
		} else if !raw && strings.HasSuffix(msgid[:m[0]], "#") { // a number: "Order #%s" is not "Order #12 details"
			re.WriteString(`(\S+?)`)
		} else {
			re.WriteString("(.+?)")
		}
	}
	if len(args) == 0 {
		return nil, ""
	}
	re.WriteString(quote(msgid[last:]))
	re.WriteString("$")
	// The lookup key comes from the text between the placeholders with whole tags removed: a
	// literal like `? <a href="` (a placeholder in an attribute) must not give "href", which the
	// page's text never contains.
	literals := strings.Split(stripTags(placeholderRe.ReplaceAllString(msgid, "\x00")), "\x00")
	longest := ""
	letters := 0
	for _, l := range literals {
		l = html.UnescapeString(stripTags(l))
		for _, r := range l {
			if unicode.IsLetter(r) {
				letters++
			}
		}
		if len(strings.TrimSpace(l)) > len(strings.TrimSpace(longest)) {
			longest = l
		}
	}
	key := firstWord(longest)
	if letters < 4 || key == "" {
		return nil, ""
	}
	r, err := regexp.Compile(re.String())
	if err != nil {
		return nil, ""
	}
	return &pattern{re: r, lit: letters, args: args, verb: !raw && verbMsg.MatchString(msgid), small: !raw && smallOnly(msgid, len(args))}, key
}

func firstWord(s string) string {
	f := strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for _, w := range f {
		if len(w) >= 2 {
			return strings.ToLower(w)
		}
	}
	return ""
}

func stripTags(s string) string {
	return tagRe.ReplaceAllString(s, " ")
}

var tagRe = regexp.MustCompile(`<[^>]*>`)

func (c *Catalog) matchPattern(text string) (string, bool) {
	c.patOnce.Do(c.buildPatterns)
	return c.matchIn(c.patterns, text, false, nil)
}

// matchMarkup matches inner HTML against the messages that contain markup.
func (c *Catalog) matchMarkup(inner string, keep func(string) bool) (string, bool) {
	c.patOnce.Do(c.buildPatterns)
	return c.matchIn(c.markup, inner, true, keep)
}

func (c *Catalog) matchIn(index map[string][]*pattern, text string, raw bool, keep func(string) bool) (string, bool) {
	words := text
	if raw {
		words = stripTags(text)
	}
	seen := map[string]bool{}
	var best *pattern
	var bestM []string
	// Every message keyed by a word of the text is tried; "Search results: “%s”" beats "Search %s".
	for _, w := range strings.FieldsFunc(words, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		w = strings.ToLower(w)
		if seen[w] {
			continue
		}
		seen[w] = true
		for _, p := range index[w] {
			if best != nil && p.lit <= best.lit {
				continue
			}
			m := p.re.FindStringSubmatch(text)
			if m == nil {
				continue
			}
			if !raw && (sentenceArg(m[1:]) || phraseArg(p, m[1:]) || !p.takes(m[1:])) {
				continue
			}
			if raw && !p.markup && (halfMarkup(m[1:]) || phraseArg(p, m[1:]) || p.count && !p.takes(m[1:])) {
				continue
			}
			best, bestM = p, m
		}
	}
	if best == nil {
		return "", false
	}
	p, m := best, bestM
	vals := map[int]string{}
	count := int64(-1)
	for i, n := range p.args {
		vals[n] = c.dateArg(m[i+1])
		if raw {
			// "Status: <span>Not active</span>", and the bubble in "Comments <span>3 Comments in
			// moderation</span>": the texts in the markup are texts of the page too.
			if strings.Contains(vals[n], "<") {
				vals[n] = string(c.TranslateHTMLKeep([]byte(vals[n]), keep))
			}
		}
		if count < 0 {
			if v, err := strconv.ParseInt(strings.NewReplacer(",", "", ".", "", " ", "", "\u00a0", "").Replace(m[i+1]), 10, 64); err == nil {
				count = v
			}
		}
	}
	msgstr := p.forms[0]
	if len(p.forms) > 1 && count >= 0 {
		if k := p.rule.index(count); k >= 0 && k < len(p.forms) && p.forms[k] != "" {
			msgstr = p.forms[k]
		}
	}
	if p.plain != "" && !strings.ContainsFunc(m[1], unicode.IsDigit) { // "Save 20%" keeps its own wording
		msgstr = p.plain
	}
	return fillPlaceholders(msgstr, vals, raw), true
}

// takes reports whether the captured texts can be the names of a short message. "Select %s" takes
// "Blue shirt", not the rest of "Select all items"; "%s is not %s." takes two names, not "Sending"
// and "working".
func (p *pattern) takes(args []string) bool {
	if p.count && !strings.ContainsFunc(args[0], unicode.IsDigit) {
		return false
	}
	if p.verb {
		if p.plain == "" && litWords(p.forms[0]) > 1 && !strings.ContainsFunc(args[0], unicode.IsDigit) {
			return false // it says more than the message, and the verb alone has no translation
		}
		f := strings.Fields(args[0])
		if len(f) > 0 && labelNouns[f[0]] {
			return false // "Create backup" is a label of its own, "Select order #12" is not a name
		}
		return len(f) < 2 || !englishWord(f[0]) || !englishWord(f[1])
	}
	if p.small {
		for _, a := range args {
			if hasLetter(a) && !nameLike(a) {
				return false
			}
		}
	}
	return true
}

// labelNouns are the things buttons name: after a verb they are the rest of an English label, not a
// name to put into a message.
var labelNouns = map[string]bool{"account": true, "backup": true, "backups": true, "category": true, "comment": true, "coupon": true,
	"customer": true, "entry": true, "file": true, "files": true, "form": true, "image": true, "item": true, "items": true, "log": true,
	"logs": true, "menu": true, "note": true, "notes": true, "order": true, "orders": true, "page": true, "pages": true, "plugin": true,
	"post": true, "posts": true, "product": true, "products": true, "report": true, "settings": true, "site": true, "store": true,
	"template": true, "theme": true, "topic": true, "user": true, "users": true}

// englishWord reports whether w looks like a plain lower-case English word.
func englishWord(w string) bool {
	return w != "" && !strings.ContainsFunc(w, func(r rune) bool { return r < 'a' || r > 'z' })
}

var sentenceEnd = regexp.MustCompile(`[.!?]\s+\p{Lu}|[.!?]$`)

// sentenceArg reports whether a captured argument is prose rather than a name or number:
// "Customize %s" must not take "Customize WordPress with powerful, professional and intuitive
// fields: … PRO." apart, leaving a translated fragment around English text.
func sentenceArg(args []string) bool {
	for _, a := range args {
		if len(strings.Fields(a)) >= 6 && sentenceEnd.MatchString(strings.TrimSpace(a)) {
			return true
		}
	}
	return false
}

// phraseArg reports whether a short pattern ("Select %s": a few letters of literal text) caught the
// rest of an English sentence as its argument: "Select a default language" is its own message, not
// "Select" + "a default language" (Turkish rendered it "a default language bloğunu seç"). An argument
// that opens with an article or determiner and runs on is prose, not a name or value.
func phraseArg(p *pattern, args []string) bool {
	if p.lit >= 12 {
		return false
	}
	for _, a := range args {
		f := strings.Fields(a)
		if len(f) == 0 {
			continue
		}
		// "All users" is not "%s users" with somebody called All, and "Duplicate “Cart” as a new draft" is
		// not a draft of something: half a sentence in each language is worse than an English one.
		if len(f) >= 2 && phraseOpeners[f[0]] || phraseStarts[f[0]] || quotedAndMore(a) || joinedParts(a) || slices.ContainsFunc(f[1:], func(w string) bool { return proseWords[w] }) {
			return true
		}
	}
	return false
}

// halfMarkup reports whether an argument is markup and loose text together. "Howdy, %s" takes
// "<span>admin</span>"; "Page %s" is not "Page number <code>%page%</code>", and an icon before a label
// is not a name.
func halfMarkup(args []string) bool {
	for _, a := range args {
		a = strings.TrimSpace(a)
		if strings.Contains(a, "<") && !(strings.HasPrefix(a, "<") && strings.HasSuffix(a, ">")) {
			return true
		}
	}
	return false
}

// joinedParts reports whether a runs over the separators of a title: "Product %s" is not the title
// "Product Feed ‹ Pursae Pixel".
func joinedParts(a string) bool {
	return strings.Contains(a, " ‹ ") || strings.Contains(a, " › ")
}

// quotedAndMore reports whether a is a quoted name with more words after it: "“Cart” with Web Builder".
func quotedAndMore(a string) bool {
	i := strings.Index(a, "”")
	return i > 0 && hasLetter(a[i:])
}

// phraseStarts open an English label, not a name; proseWords stand inside a sentence. Only words that
// other languages do not write, so a title somebody typed is still taken for a name.
var (
	phraseStarts = map[string]bool{"All": true, "Add": true, "Allow": true, "Create": true, "Default": true, "Every": true,
		"Last": true, "Next": true, "Not": true, "Other": true, "Per": true, "Pick": true, "Previous": true, "Show": true,
		"Installed": true, "Native": true, "Publishing": true, "Sandboxed": true, "Your": true}
	proseWords = map[string]bool{"and": true, "from": true, "the": true, "this": true, "when": true, "which": true, "with": true, "your": true}
)

var phraseOpeners = map[string]bool{"a": true, "an": true, "the": true, "your": true, "this": true, "these": true,
	"those": true, "my": true, "our": true, "its": true, "their": true, "any": true, "some": true, "each": true}

// Sprintf fills a WordPress-style format ("via %s", "%2$s of %1$s") with args, as written:
// sprintf() of a translated message.
func Sprintf(format string, args ...string) string {
	vals := map[int]string{}
	for i, a := range args {
		vals[i+1] = a
	}
	return fillPlaceholders(format, vals, true)
}

// fillPlaceholders writes the captured arguments into a translation's placeholders.
func fillPlaceholders(msgstr string, vals map[int]string, raw bool) string {
	seq := 0
	return placeholderRe.ReplaceAllStringFunc(msgstr, func(ph string) string {
		m := placeholderRe.FindStringSubmatch(ph)
		if m[2] == "%" {
			return "%"
		}
		var n int
		if m[1] != "" {
			n, _ = strconv.Atoi(m[1])
		} else {
			seq++
			n = seq
		}
		if v, ok := vals[n]; ok {
			if raw {
				return v
			}
			return html.UnescapeString(v)
		}
		return ph
	})
}

// Tag scanning --------------------------------------------------------------------------

type attr struct {
	name             string
	valStart, valEnd int // byte offsets of the value inside the tag, -1 without a value
	quote            byte
	value            string
}

type attrList []attr

func (a attrList) get(name string) (string, bool) {
	for _, at := range a {
		if at.name == name {
			return at.value, true
		}
	}
	return "", false
}

func quickEditData(a attrList) bool {
	id, _ := a.get("id")
	return strings.HasPrefix(id, "inline_")
}

func (a attrList) has(name string) bool {
	_, ok := a.get(name)
	return ok
}

func tagName(tag string) (string, bool) {
	j := 1
	closing := false
	if j < len(tag) && tag[j] == '/' {
		closing = true
		j++
	}
	s := j
	for j < len(tag) && (tag[j] >= 'a' && tag[j] <= 'z' || tag[j] >= 'A' && tag[j] <= 'Z' || tag[j] >= '0' && tag[j] <= '9' || tag[j] == '-') {
		j++
	}
	return strings.ToLower(tag[s:j]), closing
}

// scanAttrs returns the attributes of an opening tag with the positions of their values.
func scanAttrs(tag string) attrList {
	var out attrList
	j := 1
	for j < len(tag) && !isSpace(tag[j]) && tag[j] != '>' && tag[j] != '/' {
		j++
	}
	for j < len(tag) {
		for j < len(tag) && (isSpace(tag[j]) || tag[j] == '/') {
			j++
		}
		if j >= len(tag) || tag[j] == '>' {
			break
		}
		ns := j
		for j < len(tag) && !isSpace(tag[j]) && tag[j] != '=' && tag[j] != '>' {
			j++
		}
		a := attr{name: strings.ToLower(tag[ns:j]), valStart: -1, valEnd: -1}
		for j < len(tag) && isSpace(tag[j]) {
			j++
		}
		if j < len(tag) && tag[j] == '=' {
			j++
			for j < len(tag) && isSpace(tag[j]) {
				j++
			}
			if j < len(tag) && (tag[j] == '"' || tag[j] == '\'') {
				q := tag[j]
				k := strings.IndexByte(tag[j+1:], q)
				if k < 0 {
					break
				}
				a.quote, a.valStart, a.valEnd, a.value = q, j+1, j+1+k, tag[j+1:j+1+k]
				j += k + 2
			} else {
				vs := j
				for j < len(tag) && !isSpace(tag[j]) && tag[j] != '>' {
					j++
				}
				a.valStart, a.valEnd, a.value = vs, j, tag[vs:j]
			}
		}
		if a.name != "" {
			out = append(out, a)
		}
	}
	return out
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' }

// tagEndAt returns the index of the '>' closing the tag at s[i] (quotes skipped), or -1.
func tagEndAt(s string, i int) int {
	inQ := byte(0)
	for j := i + 1; j < len(s); j++ {
		ch := s[j]
		switch {
		case inQ != 0:
			if ch == inQ {
				inQ = 0
			}
		case ch == '"' || ch == '\'':
			// Quotes only open inside an attribute value (after '=').
			k := j - 1
			for k > i && isSpace(s[k]) {
				k--
			}
			if s[k] == '=' {
				inQ = ch
			}
		case ch == '>':
			return j
		}
	}
	return -1
}

// indexClose finds the closing tag of a raw-text element from position i.
func indexClose(s string, i int, name string) int {
	rest := s[i:]
	k := 0
	for {
		m := strings.Index(rest[k:], "</")
		if m < 0 {
			return -1
		}
		k += m
		after := k + 2 + len(name)
		if after <= len(rest) && strings.EqualFold(rest[k+2:after], name) && (after == len(rest) || rest[after] == '>' || rest[after] == '/' || isSpace(rest[after])) {
			return i + k
		}
		k += 2
	}
}

// dateWordRe splits a date into words and the separators between them.
var dateWordRe = regexp.MustCompile(`[A-Za-z]+|\d+|[^A-Za-z\d]+`)

// dateNames are the English month and weekday names (full and abbreviated) date_i18n() writes.
var dateNames = func() map[string]bool {
	m := map[string]bool{}
	en := wp.EnglishDateNames()
	for _, l := range [][]string{en.Months[:], en.MonthsShort[:], en.Weekdays[:], en.WeekdaysShort[:]} {
		for _, n := range l {
			m[n] = true
		}
	}
	return m
}()

// translateDateNames translates the month and weekday names of a date written in any format
// ("5 October 2026", "Monday, October 5", "Oct 5, 2026 3:04 pm"). Only text made of date words
// qualifies, so "May I help" or "March" in a sentence stay untouched.
func (c *Catalog) translateDateNames(plain string) (string, bool) {
	if len(plain) > 48 || !strings.ContainsAny(plain, "0123456789") {
		return "", false
	}
	var out strings.Builder
	named := false
	for _, w := range dateWordRe.FindAllString(plain, -1) {
		switch {
		case dateNames[w]:
			tr, ok := c.lookup(w)
			if !ok {
				return "", false
			}
			named = true
			out.WriteString(tr)
		case w[0] >= '0' && w[0] <= '9', !isLetterByte(w[0]):
			out.WriteString(w)
		case w == "st" || w == "nd" || w == "rd" || w == "th" || w == "am" || w == "pm" || w == "AM" || w == "PM" || w == "at":
			out.WriteString(w)
		default:
			return "", false
		}
	}
	if !named {
		return "", false
	}
	return out.String(), true
}

func isLetterByte(b byte) bool { return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' }

// DateNames are the month, weekday and am/pm names of the catalog's language, for wp.FormatDateNames;
// a name the catalog does not translate stays English.
func (c *Catalog) DateNames() *wp.DateNames {
	if c == nil {
		return wp.EnglishDateNames()
	}
	c.dateOnce.Do(func() { c.dates = c.dateNames() })
	return c.dates
}

func (c *Catalog) dateNames() *wp.DateNames {
	en := wp.EnglishDateNames()
	tr := func(v string) string {
		if t, ok := c.lookup(v); ok {
			return t
		}
		return v
	}
	d := &wp.DateNames{AM: tr(en.AM), PM: tr(en.PM)}
	for i := range en.Months {
		d.Months[i], d.MonthsShort[i] = tr(en.Months[i]), tr(en.MonthsShort[i])
	}
	for i := range en.Weekdays {
		d.Weekdays[i], d.WeekdaysShort[i] = tr(en.Weekdays[i]), tr(en.WeekdaysShort[i])
	}
	return d
}
