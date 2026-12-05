// Package fseref holds the WordPress reference output of the Site Editor (FSE) port: cases that pin what
// WordPress itself renders for the default block themes (global styles, block supports, block templates), and the
// normalizers that compare Pursae's output with it 1:1.
//
// A case is a directory under cases/ with a fixture.json (the site: options, posts, user global styles,
// user templates, the request) and the reference outputs that tools/fse-reference/reference.php writes from a
// real WordPress (want.html, want.styles.json, want.page.html). The Go side renders the same fixture and
// compares with CompareHTML / CompareCSS. See README.md for the fixture format and how to regenerate.
//
// The package is imported only by tests: the cases are embedded, but never reach the pursae binary.
package fseref

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
)

//go:embed cases
var casesFS embed.FS

// Case kinds.
const (
	KindStylesheet = "stylesheet" // global styles only (want.styles.json "global-styles")
	KindBlocks     = "blocks"     // Fixture.Markup through do_blocks (want.html + block supports CSS)
	KindTemplate   = "template"   // a whole block template page (want.html = the wp-site-blocks HTML)
)

// Fixture is a case's fixture.json.
type Fixture struct {
	Description string            `json:"description"`
	Kind        string            `json:"kind"`
	Theme       string            `json:"theme,omitempty"` // the active theme's directory; default twentytwentyfive
	Options     map[string]any    `json:"options,omitempty"`
	ThemeMods   map[string]any    `json:"theme_mods,omitempty"`
	UserStyles  json.RawMessage   `json:"user_styles,omitempty"` // theme.json user origin (settings, styles)
	Templates   map[string]string `json:"templates,omitempty"`   // "index", "parts/header", … → block markup
	Users       []User            `json:"users,omitempty"`
	Posts       []Post            `json:"posts,omitempty"`
	Request     Request           `json:"request,omitempty"`
	Markup      string            `json:"markup,omitempty"` // kind blocks
}

// User is a fixture user; user 1 "admin" exists when the fixture has none.
type User struct {
	ID          int64  `json:"ID"`
	UserLogin   string `json:"user_login"`
	DisplayName string `json:"display_name"`
}

// Post is a fixture post (WordPress' wp_posts columns; unset fields take WordPress' defaults).
type Post struct {
	ID          int64          `json:"ID"`
	PostType    string         `json:"post_type,omitempty"` // default "post"
	PostTitle   string         `json:"post_title,omitempty"`
	PostName    string         `json:"post_name,omitempty"`
	PostDate    string         `json:"post_date,omitempty"` // default "2026-12-05 10:00:00"
	PostContent string         `json:"post_content,omitempty"`
	PostExcerpt string         `json:"post_excerpt,omitempty"`
	PostStatus  string         `json:"post_status,omitempty"` // default "publish"
	PostAuthor  int64          `json:"post_author,omitempty"` // default 1
	PostParent  int64          `json:"post_parent,omitempty"`
	MenuOrder   int            `json:"menu_order,omitempty"`
	Meta        map[string]any `json:"meta,omitempty"`
}

// Request is the page a template case renders: WordPress query vars (p, page_id, s, cat, …) on Path.
type Request struct {
	Path  string            `json:"path,omitempty"` // default "/"
	Query map[string]string `json:"query,omitempty"`
}

// Case is one reference case.
type Case struct {
	Name    string
	Fixture Fixture
	// WantHTML is the rendered markup (kinds blocks and template); empty for stylesheet cases.
	WantHTML string
	// Styles are the inline styles WordPress enqueued, by handle: "global-styles",
	// "core-block-supports", "block-style-variation-styles", "wp-block-<name>", …
	Styles map[string]string
	// WordPress is the version that produced the case.
	WordPress string
	// Enqueued lists the style handles WordPress enqueued for the page (inline or linked), sorted.
	Enqueued []string
	// WantPage is the whole document (template cases; informational, the head differs in Pursae).
	WantPage string
}

// Style returns the inline style of a handle ("" when WordPress printed none).
func (c *Case) Style(handle string) string { return c.Styles[handle] }

// Cases returns every case, sorted by name.
func Cases() ([]*Case, error) {
	entries, err := fs.ReadDir(casesFS, "cases")
	if err != nil {
		return nil, err
	}
	var out []*Case
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		c, err := Load(e.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// CasesOf returns the cases of one kind.
func CasesOf(kind string) ([]*Case, error) {
	all, err := Cases()
	if err != nil {
		return nil, err
	}
	var out []*Case
	for _, c := range all {
		if c.Fixture.Kind == kind {
			out = append(out, c)
		}
	}
	return out, nil
}

// Load reads one case.
func Load(name string) (*Case, error) {
	dir := path.Join("cases", name)
	raw, err := casesFS.ReadFile(path.Join(dir, "fixture.json"))
	if err != nil {
		return nil, fmt.Errorf("fseref: case %s: %w", name, err)
	}
	c := &Case{Name: name}
	if err := json.Unmarshal(raw, &c.Fixture); err != nil {
		return nil, fmt.Errorf("fseref: case %s: fixture.json: %w", name, err)
	}
	switch c.Fixture.Kind {
	case KindStylesheet, KindBlocks, KindTemplate:
	default:
		return nil, fmt.Errorf("fseref: case %s: unknown kind %q", name, c.Fixture.Kind)
	}
	raw, err = casesFS.ReadFile(path.Join(dir, "want.styles.json"))
	if err != nil {
		return nil, fmt.Errorf("fseref: case %s has no reference output (run tools/fse-reference/reference.php): %w", name, err)
	}
	if err := json.Unmarshal(raw, &c.Styles); err != nil {
		return nil, fmt.Errorf("fseref: case %s: want.styles.json: %w", name, err)
	}
	c.WordPress = c.Styles["_wordpress"]
	c.Enqueued = strings.Fields(c.Styles["_enqueued"])
	delete(c.Styles, "_wordpress")
	delete(c.Styles, "_enqueued")
	if c.Fixture.Kind != KindStylesheet {
		b, err := casesFS.ReadFile(path.Join(dir, "want.html"))
		if err != nil {
			return nil, fmt.Errorf("fseref: case %s: %w", name, err)
		}
		c.WantHTML = string(b)
	}
	if c.Fixture.Kind == KindTemplate {
		b, err := casesFS.ReadFile(path.Join(dir, "want.page.html"))
		if err != nil {
			return nil, fmt.Errorf("fseref: case %s: %w", name, err)
		}
		c.WantPage = string(b)
	}
	return c, nil
}
