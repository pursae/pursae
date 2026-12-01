package plugins

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"wpgo/internal/lazyre"

	"wpgo/internal/wp"
)

// ManifestFile is the name of the manifest inside a plugin package.
const ManifestFile = "plugin.json"

// Manifest is the parsed plugin.json of a plugin package.
//
//	{
//	  "slug": "hello-gopher",
//	  "name": "Hello Gopher",
//	  "version": "1.0.0",
//	  "description": "…",
//	  "author": "…",
//	  "author_uri": "https://…",
//	  "plugin_uri": "https://…",
//	  "requires": "0.1.0",
//	  "license": "GPL-2.0-or-later",
//	  "permissions": ["options:read", "content:filter"],
//	  "hooks": ["the_content"],
//	  "shortcodes": ["gopher"],
//	  "assets": {"style.css": "<sha256 hex>"}
//	}
type Manifest struct {
	// Slug uniquely identifies the plugin: lowercase letters, digits and
	// single dashes, 2–64 characters. It also owns the plugin's hooks.
	Slug string `json:"slug"`
	// Name is the human readable plugin name.
	Name string `json:"name"`
	// Version is the plugin version, semantic versioning (1.2.3[-pre]).
	Version string `json:"version"`
	// Description is a one paragraph summary.
	Description string `json:"description,omitempty"`
	// Author is the author's name.
	Author string `json:"author,omitempty"`
	// AuthorURI is the author's homepage (http or https).
	AuthorURI string `json:"author_uri,omitempty"`
	// PluginURI is the plugin's homepage (http or https).
	PluginURI string `json:"plugin_uri,omitempty"`
	// Requires is the minimum wpgo version the plugin needs (e.g. "0.1.0").
	Requires string `json:"requires,omitempty"`
	// ABI is the plugin ABI version the package is built for (docs/developer/plugins/abi.md): a
	// positive integer, 1 when absent (nil). A host that does not support it refuses to install or
	// activate the plugin (CheckCompatible). Releases before 0.5.0 reject a plugin.json with this
	// field, so a manifest that sets it must also set "requires" to 0.5.0 or later (Validate); while
	// the ABI is 1 a package leaves it out.
	ABI *int `json:"abi,omitempty"`
	// RequiresPlugins lists the slugs of plugins (Wasm packages or built-in
	// ones such as "contact-form-7" are matched by their Plugins screen slug)
	// that must be active before this plugin can be activated.
	RequiresPlugins []string `json:"requires_plugins,omitempty"`
	// License is an SPDX license identifier.
	License string `json:"license,omitempty"`
	// Permissions lists the capabilities the plugin asks for.
	Permissions []Permission `json:"permissions"`
	// Hooks lists every hook the plugin may subscribe to. Registrations for
	// hooks missing from this list are rejected at runtime.
	Hooks []string `json:"hooks"`
	// Shortcodes lists every shortcode tag the plugin may register
	// (register_shortcode); it needs the content:filter permission.
	Shortcodes []string `json:"shortcodes,omitempty"`
	// Assets maps every file under assets/ in the package to its SHA-256
	// (hex). wpgo-pkg fills it in when packing; since plugin.json is covered
	// by the package signature, the assets are too. A package may not carry
	// asset files that are missing here.
	Assets map[string]string `json:"assets,omitempty"`
	// Setup is the plugin's step-by-step setup guide. When it is set, the first
	// activation asks the admin whether to start with the guide or go straight
	// to the settings; the Plugins screen links the guide afterwards.
	Setup []SetupStep `json:"setup,omitempty"`
}

// SetupStep is one step of a plugin's setup guide.
type SetupStep struct {
	// Title names the step ("Connect your account").
	Title string `json:"title"`
	// Body explains what to do, in plain text.
	Body string `json:"body,omitempty"`
	// URL is the admin screen the step happens on: a path under /wp-admin/
	// (e.g. "/wp-admin/admin?page=my-plugin").
	URL string `json:"url,omitempty"`
}

// MaxSetupSteps bounds a setup guide.
const MaxSetupSteps = 12

// ValidSetupURL reports whether u is a same-site admin path a setup step may link to.
func ValidSetupURL(u string) bool {
	if !strings.HasPrefix(u, "/wp-admin/") || strings.ContainsAny(u, "\\\x00\r\n\t \"'<>") || strings.Contains(u, "//") {
		return false
	}
	p, err := url.Parse(u)
	return err == nil && p.Scheme == "" && p.Host == "" && !strings.Contains(p.Path, "..")
}

// maxManifestSize bounds plugin.json.
const maxManifestSize = 64 << 10

var (
	slugRe    = lazyre.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	versionRe = lazyre.MustCompile(`^\d+\.\d+(\.\d+)?(-[0-9A-Za-z.-]+)?$`)
	hookRe    = lazyre.MustCompile(`^[A-Za-z0-9_.:/-]+$`)
)

// ManifestError lists every problem found while validating a manifest.
type ManifestError struct {
	Problems []string
}

func (e *ManifestError) Error() string {
	if len(e.Problems) == 1 {
		return "plugin.json: " + e.Problems[0]
	}
	return "plugin.json has " + strconv.Itoa(len(e.Problems)) + " problems:\n  - " + strings.Join(e.Problems, "\n  - ")
}

// ParseManifest decodes and validates plugin.json. Unknown fields are rejected
// so that typos (e.g. "permision") do not silently drop data.
func ParseManifest(data []byte) (*Manifest, error) {
	if len(data) > maxManifestSize {
		return nil, fmt.Errorf("plugin.json: %d bytes exceeds the %d byte limit", len(data), maxManifestSize)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var m Manifest
	if err := dec.Decode(&m); err != nil {
		var se *json.SyntaxError
		if errors.As(err, &se) {
			return nil, fmt.Errorf("plugin.json: invalid JSON at byte %d: %w", se.Offset, err)
		}
		return nil, fmt.Errorf("plugin.json: %w", err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return nil, errors.New("plugin.json: unexpected data after the JSON object")
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

// Validate checks the manifest and returns a *ManifestError describing every
// problem, or nil.
// ValidSlug reports whether s has the shape of a plugin slug: 2-64 characters of lowercase letters, digits and
// single dashes.
func ValidSlug(s string) bool { return len(s) >= 2 && len(s) <= 64 && slugRe.MatchString(s) }

// reservedSlugs are slugs no package may use: the first segment of the core's and the built-in
// plugins' REST namespaces (a plugin's routes live under its slug, so a package slugged "wp" could
// answer /wp-json/wp/v2/<anything the core does not implement> as trusted core data), and the
// names of the core's own directories and owners.
var reservedSlugs = map[string]bool{
	CoreOwner: true, "admin": true, "wp": true, "wp-admin": true, "wp-json": true, "wp-content": true, "wp-includes": true,
	"wp-site-health": true, "wp-block-editor": true, "wp-abilities": true, "oembed": true, "batch": true,
	"pursae": true, "wpgo": true, "wc": true, "wc-admin": true, "wc-analytics": true, "wc-store": true, "wc-telemetry": true,
	"pll": true, "contact-form-7": true, "web-builder": true, "elementor": true, "gooike": true, "headlessgo": true,
	"pixelgo": true, "seogo": true, "rankmath": true, "yoast": true, "pursae-forum": true, "forum": true,
}

// ReservedSlug reports whether slug is reserved for the core and the built-in plugins.
func ReservedSlug(slug string) bool { return reservedSlugs[slug] }

func (m *Manifest) Validate() error {
	var p []string
	add := func(format string, args ...any) { p = append(p, fmt.Sprintf(format, args...)) }

	switch {
	case m.Slug == "":
		add(`"slug" is required`)
	case len(m.Slug) < 2 || len(m.Slug) > 64 || !slugRe.MatchString(m.Slug):
		add(`"slug" %q must be 2-64 characters of lowercase letters, digits and single dashes (e.g. "my-plugin")`, m.Slug)
	case ReservedSlug(m.Slug):
		add(`"slug" %q is reserved for the core or a built-in plugin`, m.Slug)
	}
	if strings.TrimSpace(m.Name) == "" {
		add(`"name" is required`)
	} else if len(m.Name) > 100 {
		add(`"name" is longer than 100 characters`)
	}
	if m.Version == "" {
		add(`"version" is required (e.g. "1.0.0")`)
	} else if !versionRe.MatchString(m.Version) {
		add(`"version" %q is not a version number like "1.0.0"`, m.Version)
	}
	if m.ABI != nil {
		switch {
		case *m.ABI <= 0:
			add(`"abi" %d must be a positive integer (the plugin ABI version); leave it out for ABI 1`, *m.ABI)
		case m.Requires == "" || (versionRe.MatchString(m.Requires) && compareVersions(m.Requires, MinABIFieldVersion) < 0):
			add(`"abi" needs "requires" %q or later: Pursae releases before %s reject a plugin.json with "abi" (leave it out for ABI 1)`, MinABIFieldVersion, MinABIFieldVersion)
		}
	}
	if m.Requires != "" && !versionRe.MatchString(m.Requires) {
		add(`"requires" %q is not a version number like "0.1.0"`, m.Requires)
	}
	reqSeen := map[string]bool{}
	for _, r := range m.RequiresPlugins {
		switch {
		case !ValidSlug(r):
			add(`"requires_plugins" entry %q is not a plugin slug`, r)
		case r == m.Slug:
			add(`"requires_plugins" lists the plugin itself`)
		case reqSeen[r]:
			add(`"requires_plugins" lists %q twice`, r)
		}
		reqSeen[r] = true
	}
	if len(m.Description) > 2000 {
		add(`"description" is longer than 2000 characters`)
	}
	if len(m.Setup) > MaxSetupSteps {
		add(`"setup" has %d steps; at most %d are allowed`, len(m.Setup), MaxSetupSteps)
	}
	for i, st := range m.Setup {
		switch {
		case strings.TrimSpace(st.Title) == "":
			add(`"setup" step %d needs a "title"`, i+1)
		case len(st.Title) > 120:
			add(`"setup" step %d: "title" is longer than 120 characters`, i+1)
		}
		if len(st.Body) > 1000 {
			add(`"setup" step %d: "body" is longer than 1000 characters`, i+1)
		}
		if st.URL != "" && !ValidSetupURL(st.URL) {
			add(`"setup" step %d: "url" %q must be a path under /wp-admin/`, i+1, st.URL)
		}
	}
	for _, f := range [...][2]string{{"author_uri", m.AuthorURI}, {"plugin_uri", m.PluginURI}} {
		field, v := f[0], f[1]
		if v == "" {
			continue
		}
		if u, err := url.Parse(v); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			add(`%q %q must be an absolute http(s) URL`, field, v)
		}
	}

	declared := PermissionSet{}
	for _, perm := range m.Permissions {
		switch {
		case !perm.Valid():
			add(`unknown permission %q (known: %s)`, perm, joinPermissions(AllPermissions()))
		case declared[perm]:
			add(`permission %q is listed twice`, perm)
		}
		declared[perm] = true
	}

	seen := map[string]bool{}
	for _, hook := range m.Hooks {
		switch {
		case hook == "" || len(hook) > 128 || !hookRe.MatchString(hook):
			add(`hook name %q is invalid (use letters, digits and _ . : / -, max 128 characters)`, hook)
			continue
		case seen[hook]:
			add(`hook %q is listed twice`, hook)
			continue
		}
		seen[hook] = true
		if need := HookPermission(hook); need != "" && !declared[need] {
			add(`hook %q requires the %q permission; add it to "permissions"`, hook, need)
		}
	}

	seenTag := map[string]bool{}
	for _, tag := range m.Shortcodes {
		switch {
		case !wp.ValidShortcodeTag(tag):
			add(`shortcode %q is invalid (use lowercase letters, digits, _ and -, max 64 characters)`, tag)
			continue
		case seenTag[tag]:
			add(`shortcode %q is listed twice`, tag)
			continue
		}
		seenTag[tag] = true
	}
	if len(m.Shortcodes) > 0 && !declared[PermContentFilter] {
		add(`shortcodes require the %q permission; add it to "permissions"`, PermContentFilter)
	}

	var assetTotal int64
	for name, sum := range m.Assets {
		if err := CheckAssetPath(name); err != nil {
			add(`asset %q: %v`, name, err)
		}
		if !sha256HexRe.MatchString(sum) {
			add(`asset %q: digest must be the hex SHA-256 of the file`, name)
		}
		assetTotal++
	}
	if assetTotal > MaxAssetFiles {
		add(`too many assets: %d, limit is %d`, assetTotal, MaxAssetFiles)
	}

	if len(p) > 0 {
		return &ManifestError{Problems: p}
	}
	return nil
}

// Asset limits: files under assets/ in a package.
const (
	MaxAssetFile  = 2 << 20  // per file
	MaxAssetTotal = 16 << 20 // per package
	MaxAssetFiles = 256
	maxAssetPath  = 200
)

var (
	sha256HexRe   = lazyre.MustCompile(`^[0-9a-f]{64}$`)
	assetPathRe   = lazyre.MustCompile(`^[A-Za-z0-9._-]+(/[A-Za-z0-9._-]+)*$`)
	assetTypes    = map[string]string{".css": "text/css; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".svg": "image/svg+xml", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".webp": "image/webp", ".woff2": "font/woff2"}
	assetExtOrder = []string{".css", ".js", ".svg", ".png", ".jpg", ".jpeg", ".webp", ".woff2"}
)

// CheckAssetPath validates a path relative to the package's assets/ directory:
// plain segments (letters, digits, dot, dash, underscore), no "." or ".."
// segments, at most 200 characters, and one of the allowed extensions.
func CheckAssetPath(name string) error {
	if name == "" || len(name) > maxAssetPath || !assetPathRe.MatchString(name) {
		return fmt.Errorf("path must be relative segments of letters, digits, '.', '-' and '_' (max %d characters)", maxAssetPath)
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == "." || seg == ".." || strings.HasPrefix(seg, ".") {
			return errors.New("path segments may not start with a dot")
		}
	}
	if AssetContentType(name) == "" {
		return fmt.Errorf("extension must be one of %s", strings.Join(assetExtOrder, ", "))
	}
	return nil
}

// AssetContentType returns the Content-Type for an asset path, or "" when the
// extension is not allowed.
func AssetContentType(name string) string {
	i := strings.LastIndex(name, ".")
	if i < 0 {
		return ""
	}
	return assetTypes[strings.ToLower(name[i:])]
}

// DeclaresShortcode reports whether tag is listed in the manifest.
func (m *Manifest) DeclaresShortcode(tag string) bool {
	for _, t := range m.Shortcodes {
		if t == tag {
			return true
		}
	}
	return false
}

// PermissionSet returns the declared permissions as a set.
func (m *Manifest) PermissionSet() PermissionSet { return NewPermissionSet(m.Permissions...) }

// DeclaresHook reports whether hook is listed in the manifest.
func (m *Manifest) DeclaresHook(hook string) bool {
	for _, h := range m.Hooks {
		if h == hook {
			return true
		}
	}
	return false
}

// ABIVersion is the plugin ABI version this host implements; SupportedABIs lists every version it
// can run. Additive changes (a new host import, a new optional request or result field, a new hook
// type) keep the version; removing or changing an import, export or envelope bumps it
// (docs/developer/plugins/abi.md#abi-versions).
const ABIVersion = 1

// SupportedABIs are the plugin ABI versions this host runs.
var SupportedABIs = []int{ABIVersion}

// MinABIFieldVersion is the first Pursae release that reads the manifest field "abi"; older ones
// reject a plugin.json that has it, so a manifest with "abi" must require at least this version.
const MinABIFieldVersion = "0.5.0"

// EffectiveABI is the ABI version the plugin is built for: ABI, or 1 when the manifest has none.
func (m *Manifest) EffectiveABI() int {
	if m.ABI == nil || *m.ABI <= 0 {
		return 1
	}
	return *m.ABI
}

// SupportsABI reports whether this host runs plugins built for ABI version v.
func SupportsABI(v int) bool {
	for _, s := range SupportedABIs {
		if s == v {
			return true
		}
	}
	return false
}

// CheckABI returns an error when the plugin is built for an ABI version this host does not run.
func (m *Manifest) CheckABI() error {
	if v := m.EffectiveABI(); !SupportsABI(v) {
		supported := make([]string, len(SupportedABIs))
		for i, s := range SupportedABIs {
			supported[i] = strconv.Itoa(s)
		}
		return fmt.Errorf("plugin %s is built for plugin ABI version %d, but this Pursae supports ABI version %s; install a release of the plugin built for a supported ABI, or a Pursae release that supports ABI %d",
			m.Slug, v, strings.Join(supported, ", "), v)
	}
	return nil
}

// CheckCompatible returns an error when the plugin is built for an unsupported plugin ABI
// (CheckABI) or requires a newer Pursae version than coreVersion. An empty Requires or coreVersion
// skips the version check.
func (m *Manifest) CheckCompatible(coreVersion string) error {
	if err := m.CheckABI(); err != nil {
		return err
	}
	if m.Requires == "" || coreVersion == "" {
		return nil
	}
	if compareVersions(coreVersion, m.Requires) < 0 {
		return fmt.Errorf("plugin %s requires wpgo %s or newer (running %s)", m.Slug, m.Requires, coreVersion)
	}
	return nil
}

// compareVersions compares the numeric major.minor.patch parts of two
// versions, ignoring pre-release suffixes. It returns -1, 0 or 1.
func compareVersions(a, b string) int {
	pa, pb := versionParts(a), versionParts(b)
	for i := range pa {
		if len(pa[i]) != len(pb[i]) {
			if len(pa[i]) < len(pb[i]) {
				return -1
			}
			return 1
		}
		if pa[i] < pb[i] {
			return -1
		}
		if pa[i] > pb[i] {
			return 1
		}
	}
	return 0
}

func versionParts(v string) [3]string {
	v = strings.TrimPrefix(v, "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	out := [3]string{"0", "0", "0"}
	for i, s := range strings.SplitN(v, ".", 3) {
		if s == "" || strings.Trim(s, "0123456789") != "" {
			continue
		}
		s = strings.TrimLeft(s, "0")
		if s != "" {
			out[i] = s
		}
	}
	return out
}

func joinPermissions(ps []Permission) string {
	s := make([]string, len(ps))
	for i, p := range ps {
		s[i] = string(p)
	}
	return strings.Join(s, ", ")
}
