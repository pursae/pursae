package i18n

import (
	"encoding/json"
	"fmt"
	"html"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"wpgo/internal/wp"
)

// layer is one translation file of a catalog.
type layer struct {
	domain string // "default" for core, else the plugin slug, "wpgo" for WordPress Go's own strings
	mo     *moFile
}

// Catalog is every installed translation of one locale, searched core first, then the plugin
// packs, then WordPress Go's own strings.
type Catalog struct {
	Locale string
	layers []layer

	patOnce  sync.Once
	patterns map[string][]*pattern // by the first word of the pattern's longest literal
	markup   map[string][]*pattern // messages with HTML markup, matched against inner HTML

	dateOnce sync.Once
	dates    *wp.DateNames

	ctxOnce sync.Once
	anyCtx  map[string]string // msgid -> translation of its first contextual entry
	norm    map[string]string // msgid with entities decoded and whitespace collapsed -> translation
}

// Empty reports whether nothing is installed for the locale (English, or a missing pack).
func (c *Catalog) Empty() bool { return c == nil || len(c.layers) == 0 }

func (c *Catalog) find(key string) (entry, *pluralRule) {
	if c == nil {
		return nil, nil
	}
	var same entry
	var rule *pluralRule
	for _, l := range c.layers {
		e, ok := l.mo.entries[key]
		if !ok {
			continue
		}
		// A plugin's pack that left a message in English ("Sweden" in Polylang's Turkish) does not hide
		// the translation another one has. WordPress' own pack is taken at its word.
		if l.domain == "default" || e[0] != key {
			return e, l.mo.plural
		}
		if same == nil {
			same, rule = e, l.mo.plural
		}
	}
	return same, rule
}

// T translates msgid (WordPress' __()).
func (c *Catalog) T(msgid string) string {
	if e, _ := c.find(msgid); e != nil {
		return e[0]
	}
	return msgid
}

// X translates msgid in a context (_x()).
func (c *Catalog) X(msgid, ctx string) string {
	if e, _ := c.find(ctx + ctxSep + msgid); e != nil {
		return e[0]
	}
	return msgid
}

// N picks the singular or plural translation for n (_n()).
func (c *Catalog) N(single, plural string, n int) string {
	if c != nil {
		for _, l := range c.layers {
			if e, ok := l.mo.entries[single]; ok {
				if i := l.mo.plural.index(int64(n)); i >= 0 && i < len(e) && e[i] != "" {
					return e[i]
				}
			}
		}
	}
	if n == 1 {
		return single
	}
	return plural
}

// lookup is T without the fallback: ok is false when nothing translates msgid. Rendered text
// carries no context, so a msgid only known with one ("Add New Post" in "post") still matches.
func (c *Catalog) lookup(msgid string) (string, bool) {
	if c.Empty() { // English or a missing pack: every path below ends in ("", false)
		return "", false
	}
	if e, _ := c.find(msgid); e != nil && e[0] != msgid {
		return e[0], true
	}
	c.ctxOnce.Do(func() {
		c.anyCtx, c.norm = map[string]string{}, map[string]string{}
		for i := len(c.layers) - 1; i >= 0; i-- { // earlier layers win
			entries := c.layers[i].mo.entries
			// In a fixed order (the first context by name wins), or a page would read differently
			// after every start.
			for _, k := range slices.Backward(sortedKeys(entries)) {
				e, id := entries[k], k
				if _, after, ok := strings.Cut(k, ctxSep); ok {
					id = after
					// One or two letters are an abbreviation that only its context explains: "M" is
					// Monday's initial in a calendar and a size in a shop.
					if e[0] != id && utf8.RuneCountInString(id) > 2 {
						c.anyCtx[id] = e[0]
					}
				}
				if n := normalizeMsgid(id); n != id && e[0] != id {
					c.norm[n] = e[0]
				}
			}
		}
	})
	if tr, ok := c.anyCtx[msgid]; ok {
		return tr, true
	}
	normalized := normalizeMsgid(msgid)
	if normalized != msgid {
		if e, _ := c.find(normalized); e != nil && e[0] != normalized {
			return e[0], true
		}
		if tr, ok := c.anyCtx[normalized]; ok {
			return tr, true
		}
	}
	// "What&#8217;s new" in the catalog, "What’s new" on the page.
	if tr, ok := c.norm[normalized]; ok {
		return tr, true
	}
	return c.lookupUpstream(msgid)
}

// upstreamNames maps WordPress Go's product names to the upstream ones its strings were written
// after: "You have the latest version of WordPress Go." is WordPress' message with the name changed.
var upstreamNames = []struct{ ours, theirs string }{
	{"Pursae Contact Form", "Contact Form 7"},
	{"Pursae SEO", "Yoast SEO"}, {"Pursae SEO", "Rank Math"}, {"Pursae Multi Language", "Polylang"}, {"Pursae Cache", "LiteSpeed Cache"},
	{"Pursae SMTP", "WP Mail SMTP"}, {"Pursae Custom Fields", "ACF"}, {"Pursae Custom Fields", "Advanced Custom Fields"}, {"Pursae Commerce", "WooCommerce"}, {"Pursae Editor", "Gutenberg"},
	{"Pursae", "WordPress"}, // last: every product name above starts with it
}

func (c *Catalog) lookupUpstream(msgid string) (string, bool) {
	for _, n := range upstreamNames {
		if !strings.Contains(msgid, n.ours) {
			continue
		}
		up := strings.ReplaceAll(msgid, n.ours, n.theirs)
		if n.ours == "Pursae" && strings.Contains(msgid, "Pursae") {
			up = strings.ReplaceAll(msgid, "Pursae", "WordPress")
		}
		tr, ok := c.lookupDirect(up)
		if !ok {
			continue
		}
		if n.ours == "Pursae" {
			return swapName(tr, "WordPress", "Pursae", c.Locale), true
		}
		return swapName(rebrandString(tr, c.Locale), n.theirs, n.ours, c.Locale), true
	}
	return "", false
}

// lookupDirect is lookup without the upstream-name fallback.
func (c *Catalog) lookupDirect(msgid string) (string, bool) {
	if e, _ := c.find(msgid); e != nil && e[0] != msgid {
		return e[0], true
	}
	if tr, ok := c.anyCtx[msgid]; ok {
		return tr, true
	}
	if tr, ok := c.norm[normalizeMsgid(msgid)]; ok {
		return tr, true
	}
	return "", false
}

// Lookup returns the translation of msgid (in any context) and whether one exists.
func (c *Catalog) Lookup(msgid string) (string, bool) { return c.lookup(msgid) }

var wsRun = regexp.MustCompile(`\s+`)

func normalizeMsgid(s string) string {
	return strings.TrimSpace(collapseWS(html.UnescapeString(s)))
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// collapseWS is spaceRun/wsRun.ReplaceAllString(s, " ") without the regexp: every run of RE2 \s
// ([\t\n\f\r ]) becomes one space. A string with neither a doubled space nor a non-space
// whitespace byte is returned as it is (no allocation), which is almost every msgid and text node.
func collapseWS(s string) string {
	need := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\t' || c == '\n' || c == '\f' || c == '\r' || (c == ' ' && i+1 < len(s) && s[i+1] == ' ') {
			need = true
			break
		}
	}
	if !need {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	inRun := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == ' ' || c == '\t' || c == '\n' || c == '\f' || c == '\r' {
			if !inRun {
				b.WriteByte(' ')
				inRun = true
			}
			continue
		}
		inRun = false
		b.WriteByte(c)
	}
	return b.String()
}

// Manager loads catalogs from a WordPress-style languages directory (WP_LANG_DIR): core files
// at the top, plugin packs in plugins/. Extra holds WordPress Go's own translations
// (wpgo-<locale>.mo), shipped inside the binary.
type Manager struct {
	Dir   string
	Extra fs.FS

	mu   sync.Mutex
	cats map[string]*catalogLoad

	scriptMu sync.Mutex
	scripts  map[string][]byte // ScriptTranslations results (nil = none) by locale|rel|plugin; cleared by Reset
}

// catalogLoad is one locale's catalog, loaded once: the first caller parses the .mo files outside
// the manager's lock, callers for the same locale wait for it, other locales are not held up.
type catalogLoad struct {
	done chan struct{}
	c    *Catalog
}

func NewManager(dir string, extra fs.FS) *Manager {
	return &Manager{Dir: dir, Extra: extra, cats: map[string]*catalogLoad{}}
}

// Catalog returns the (cached) catalog of locale; English has an empty one.
func (m *Manager) Catalog(locale string) *Catalog {
	if locale == "" || locale == "en_US" || !validLocale(locale) {
		return &Catalog{Locale: "en_US"}
	}
	m.mu.Lock()
	if m.cats == nil {
		m.cats = map[string]*catalogLoad{}
	}
	if l, ok := m.cats[locale]; ok {
		m.mu.Unlock()
		<-l.done
		return l.c
	}
	l := &catalogLoad{done: make(chan struct{})}
	m.cats[locale] = l
	m.mu.Unlock()
	defer close(l.done)
	l.c = &Catalog{Locale: locale} // what waiters get should load panic
	l.c = m.load(locale)
	return l.c
}

// Reset drops cached catalogs (after a language pack was installed or updated). A load still in
// progress finishes for its callers but is not kept.
func (m *Manager) Reset() {
	m.mu.Lock()
	m.cats = map[string]*catalogLoad{}
	m.mu.Unlock()
	m.scriptMu.Lock()
	m.scripts = nil
	m.scriptMu.Unlock()
}

var localeRe = regexp.MustCompile(`^[a-z]{2,3}(_[A-Za-z0-9]{2,8}){0,2}$`)

func validLocale(l string) bool { return localeRe.MatchString(l) }

func (m *Manager) load(locale string) *Catalog {
	c := &Catalog{Locale: locale}
	add := func(domain string, b []byte, err error) {
		if err != nil {
			return
		}
		f, err := parseMO(b)
		if err != nil {
			return
		}
		if domain != "default" && domain != "wpgo" {
			rebrand(f, locale)
		}
		c.layers = append(c.layers, layer{domain: domain, mo: f})
	}
	if m.Dir != "" {
		for _, name := range []string{"admin-" + locale + ".mo", locale + ".mo", "admin-network-" + locale + ".mo", "continents-cities-" + locale + ".mo"} {
			b, err := os.ReadFile(filepath.Join(m.Dir, name))
			add("default", b, err)
		}
		files, _ := filepath.Glob(filepath.Join(m.Dir, "plugins", "*-"+locale+".mo"))
		sort.Strings(files)
		for _, p := range files {
			slug := strings.TrimSuffix(filepath.Base(p), "-"+locale+".mo")
			b, err := os.ReadFile(p)
			add(slug, b, err)
		}
	}
	if m.Extra != nil {
		b, err := fs.ReadFile(m.Extra, "wpgo-"+locale+".mo")
		add("wpgo", b, err)
		// WordPress Go's own strings can also ship as JSON: {"msgid": "translation"} (a list for
		// plural forms, "context\u0004msgid" keys for a context).
		if b, err := fs.ReadFile(m.Extra, "wpgo-"+locale+".json"); err == nil {
			if f := parseJSONCatalog(b); f != nil {
				// JSON catalogs have no Plural-Forms header. Prefer the core pack's rule when
				// that pack is installed; otherwise the locale's own rule, so a site that has
				// only the embedded JSON still picks the right form (one form, or three or more).
				for _, l := range c.layers {
					if l.domain == "default" && l.mo.plural != nil {
						f.plural = l.mo.plural
						break
					}
				}
				if f.plural == nil {
					if expr := jsonPluralExpr(locale); expr != "" {
						if r, err := compilePlural(expr); err == nil {
							f.plural = r
						}
					}
				}
				c.layers = append(c.layers, layer{domain: "wpgo", mo: f})
				if first := takeFirst(f); first != nil {
					c.layers = slices.Insert(c.layers, 0, layer{domain: "default", mo: first})
				}
			}
		}
	}
	return c
}

// Installed lists the locales with a core pack in the languages directory.
func (m *Manager) Installed() []string {
	if m.Dir == "" {
		return nil
	}
	files, _ := os.ReadDir(m.Dir)
	seen := make(map[string]bool)
	var out []string
	for _, file := range files {
		if file.IsDir() || !strings.HasSuffix(file.Name(), ".mo") {
			continue
		}
		locale := strings.TrimPrefix(strings.TrimSuffix(file.Name(), ".mo"), "admin-")
		if !seen[locale] && validLocale(locale) && m.IsInstalled(locale) {
			seen[locale] = true
			out = append(out, locale)
		}
	}
	sort.Strings(out)
	return out
}

// IsInstalled reports whether the core pack of locale is present (English always is).
func (m *Manager) IsInstalled(locale string) bool {
	if locale == "" || locale == "en_US" {
		return true
	}
	if m.Dir == "" || !validLocale(locale) {
		return false
	}
	for _, name := range []string{"admin-" + locale + ".mo", locale + ".mo"} {
		if info, err := os.Stat(filepath.Join(m.Dir, name)); err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	return false
}

// brands maps the upstream product names in plugin translations to WordPress Go's own. Longer
// names first, so "Yoast SEO" wins over "Yoast".
var brands = []struct{ from, to string }{
	{"Contact Form 7", "Pursae Contact Form"}, {"Yoast SEO Premium", "Pursae SEO"}, {"Yoast SEO", "Pursae SEO"}, {"Yoast", "Pursae SEO"},
	{"Rank Math SEO", "Pursae SEO"}, {"Rank Math", "Pursae SEO"}, {"Polylang Pro", "Pursae Multi Language"}, {"Polylang", "Pursae Multi Language"},
	{"LiteSpeed Cache", "Pursae Cache"}, {"WP Mail SMTP", "Pursae SMTP"}, {"Advanced Custom Fields PRO", "Pursae Custom Fields"},
	{"Advanced Custom Fields", "Pursae Custom Fields"}, {"WooCommerce", "Pursae Commerce"}, {"CookieYes", "Pursae Cookie"}, {"Cookie Notice", "Pursae Cookie"}, {"WPS Hide Login", "Pursae Security"},
}

func rebrand(f *moFile, locale string) {
	for k, e := range f.entries {
		changed := false
		for i, s := range e {
			n := rebrandString(s, locale)
			if n != s {
				if !changed {
					e = append(entry(nil), e...)
					changed = true
				}
				e[i] = n
			}
		}
		if changed {
			f.entries[k] = e
		}
	}
}

func rebrandString(s, locale string) string {
	for _, b := range brands {
		if !strings.Contains(s, b.from) {
			continue
		}
		var out strings.Builder
		rest := s
		for {
			i := strings.Index(rest, b.from)
			if i < 0 {
				out.WriteString(rest)
				break
			}
			// Leave names that already carry WordPress Go's "Go"/"G" prefix.
			if i > 0 && (strings.HasSuffix(rest[:i], "Go") || strings.HasSuffix(rest[:i], "G")) {
				out.WriteString(rest[:i+len(b.from)])
			} else {
				out.WriteString(rest[:i] + b.to)
				rest = nameSuffix(b.to, rest[i+len(b.from):], locale)
				continue
			}
			rest = rest[i+len(b.from):]
		}
		s = out.String()
	}
	return s
}

// swapName writes the name to for from, with the case ending the new name takes.
func swapName(s, from, to, locale string) string {
	parts := strings.Split(s, from)
	for i := 1; i < len(parts); i++ {
		parts[i] = nameSuffix(to, parts[i], locale)
	}
	return strings.Join(parts, to)
}

// trNameCases are the Turkish endings of our product names (genitive, accusative, dative, locative,
// ablative): a pack writes "WordPress'in", and "Pursae'in" is wrong.
var trNameCases = map[string][5]string{
	"Pursae":                {"nin", "yi", "ye", "de", "den"},
	"Pursae Cache":          {"in", "i", "e", "te", "ten"},
	"Pursae Commerce":       {"in", "i", "e", "te", "ten"},
	"Pursae Contact Form":   {"un", "u", "a", "da", "dan"},
	"Pursae Cookie":         {"nin", "yi", "ye", "de", "den"},
	"Pursae Custom Fields":  {"in", "i", "e", "de", "den"},
	"Pursae Editor":         {"ün", "ü", "e", "de", "den"},
	"Pursae Multi Language": {"in", "i", "e", "de", "den"},
	"Pursae SEO":            {"nun", "yu", "ya", "da", "dan"},
	"Pursae SMTP":           {"nin", "yi", "ye", "de", "den"},
	"Pursae Security":       {"nin", "yi", "ye", "de", "den"},
}

var (
	trNameEnding = regexp.MustCompile(`^('|’|&#8217;|&#039;)(n?[ıiuü]n|y?[ıiuü]|y?[ae]|[dt][ae](ki)?|[dt][ae]n)([^\p{L}]|$)`)
	trCaseOf     = []*regexp.Regexp{regexp.MustCompile(`^n?[ıiuü]n$`), regexp.MustCompile(`^y?[ıiuü]$`), regexp.MustCompile(`^y?[ae]$`),
		regexp.MustCompile(`^[dt][ae](ki)?$`), regexp.MustCompile(`^[dt][ae]n$`)}
)

// nameSuffix is rest, the text after a product name, with its case ending changed to the one name
// takes (Turkish only: other languages do not bend a name this way).
func nameSuffix(name, rest, locale string) string {
	cases, ok := trNameCases[name]
	if !ok || locale != "tr_TR" {
		return rest
	}
	m := trNameEnding.FindStringSubmatch(rest)
	if m == nil {
		return rest
	}
	for i, re := range trCaseOf {
		if re.MatchString(m[2]) { // "'deki" keeps its "ki"
			return m[1] + cases[i] + m[3] + rest[len(m[1])+len(m[2]):]
		}
	}
	return rest
}

func (c *Catalog) String() string {
	return fmt.Sprintf("Catalog(%s, %d files)", c.Locale, len(c.layers))
}

// takeFirst takes the messages marked with a leading "!" out of our own strings: they win over every
// pack. Our own strings otherwise only fill what WordPress' translators left open; the mark is for a
// pack's mistakes ("Rename" is "Yenile", refresh, in WordPress' Turkish).
func takeFirst(f *moFile) *moFile {
	first := &moFile{entries: map[string]entry{}, plurals: map[string]string{}, plural: f.plural}
	for k, e := range f.entries {
		if id, ok := strings.CutPrefix(k, "!"); ok && id != "" {
			first.entries[id] = e
			delete(f.entries, k)
		}
	}
	if len(first.entries) == 0 {
		return nil
	}
	return first
}

func parseJSONCatalog(b []byte) *moFile {
	var raw map[string]json.RawMessage
	if json.Unmarshal(b, &raw) != nil {
		return nil
	}
	f := &moFile{entries: make(map[string]entry, len(raw)), plurals: map[string]string{}}
	for k, v := range raw {
		if k == "" || strings.HasPrefix(k, "_") {
			continue
		}
		var one string
		if json.Unmarshal(v, &one) == nil {
			if one != "" {
				f.entries[k] = entry{one}
			}
			continue
		}
		var forms []string
		if json.Unmarshal(v, &forms) == nil && len(forms) > 0 && forms[0] != "" {
			f.entries[k] = forms
		}
	}
	return f
}
