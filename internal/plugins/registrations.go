package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// Registrations other than hooks: shortcodes, REST routes, the settings page
// and enqueued assets. They live in the plugin (guarded by p.state) and the
// core reads them through the Runtime lookups below. Like hooks they are
// re-sent by the guest after a re-instantiation, so registering the same
// thing twice is a no-op.

// RestRoute is a REST route a plugin registered.
type RestRoute struct {
	Namespace string   `json:"namespace"` // <slug> or <slug>/v1
	Route     string   `json:"route"`     // regexp path under the namespace, e.g. /items/(?P<id>\d+)
	Methods   []string `json:"methods"`
	Callback  string   `json:"callback"`
	Headers   []string `json:"headers,omitempty"` // extra request headers the handler wants to see (canonical names)
	re        *regexp.Regexp
}

// match matches a request path against the route. The namespace must be a whole path segment of
// the request: the route pattern is plugin-supplied, and a branch such as ".*" in "/x|.*" would
// otherwise continue the namespace ("va" matching /va-victim/v1/hook) and capture another plugin's
// or a reserved namespace's requests.
func (r RestRoute) match(path string) []string {
	if r.re == nil || !strings.HasPrefix(path, "/"+r.Namespace+"/") {
		return nil
	}
	return r.re.FindStringSubmatch(path)
}

// Path returns the full route path (namespace + route).
func (r RestRoute) Path() string { return "/" + r.Namespace + r.Route }

// Allows reports whether the route accepts method.
func (r RestRoute) Allows(method string) bool {
	for _, m := range r.Methods {
		if m == method {
			return true
		}
	}
	return false
}

// Request limits for the registrations.
const (
	maxRestRoute     = 256
	maxRestBody      = 1 << 20
	maxSettingsField = 50
	maxLabel         = 200
	maxDescription   = 2000
	maxAssetDeps     = 10
)

var (
	restMethods = map[string]bool{"GET": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true}
	handleRe    = regexp.MustCompile(`^[a-z0-9_-]{1,64}$`)
	fieldIDRe   = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)
	// fieldTypes are the declarative field types of settings pages, meta boxes, block attributes and
	// Web Builder widget controls. "image" (a media library picker) is rendered by the admin forms
	// only, so blocks and widgets refuse it (checkNoImage).
	fieldTypes = map[string]bool{"text": true, "textarea": true, "number": true, "checkbox": true, "select": true,
		"radio": true, "email": true, "url": true, "password": true, "color": true, "date": true, "image": true}
	assetWhere = map[string]bool{"front": true, "admin": true, "both": true, "widget": true}
)

func (p *Plugin) registerShortcode(tag, callback string) error {
	p.state.Lock()
	defer p.state.Unlock()
	if p.disabled.Load() {
		return ErrPluginDisabled
	}
	if p.shortcodes == nil {
		p.shortcodes = map[string]string{}
	}
	p.shortcodes[tag] = callback
	return nil
}

func (p *Plugin) registerRestRoute(r RestRoute) error {
	p.state.Lock()
	defer p.state.Unlock()
	if p.disabled.Load() {
		return ErrPluginDisabled
	}
	for i, old := range p.rest {
		if old.Namespace == r.Namespace && old.Route == r.Route {
			p.rest[i] = r // re-registration (or a changed callback / method list)
			return nil
		}
	}
	p.rest = append(p.rest, r)
	return nil
}

func (p *Plugin) setSettingsPage(page *SettingsPage) error {
	p.state.Lock()
	defer p.state.Unlock()
	if p.disabled.Load() {
		return ErrPluginDisabled
	}
	p.settings = page
	return nil
}

func (p *Plugin) enqueue(a Asset) error {
	p.state.Lock()
	defer p.state.Unlock()
	if p.disabled.Load() {
		return ErrPluginDisabled
	}
	key := a.Kind + ":" + a.Handle
	for i, old := range p.assets {
		if old.Kind+":"+old.Handle == key {
			p.assets[i] = a
			return nil
		}
	}
	p.assets = append(p.assets, a)
	return nil
}

// Shortcodes returns the plugin's shortcode tags.
func (p *Plugin) Shortcodes() []string {
	p.state.Lock()
	defer p.state.Unlock()
	out := make([]string, 0, len(p.shortcodes))
	for tag := range p.shortcodes {
		out = append(out, tag)
	}
	sort.Strings(out)
	return out
}

// RestRoutes returns the plugin's REST routes.
func (p *Plugin) RestRoutes() []RestRoute {
	p.state.Lock()
	defer p.state.Unlock()
	out := slices.Clone(p.rest)
	for i := range out {
		out[i].Methods = slices.Clone(out[i].Methods)
		out[i].Headers = slices.Clone(out[i].Headers)
	}
	return out
}

// SettingsPage returns the plugin's settings page, or nil.
func (p *Plugin) SettingsPage() *SettingsPage {
	p.state.Lock()
	defer p.state.Unlock()
	return cloneSettingsPage(p.settings)
}

func cloneSettingsPage(page *SettingsPage) *SettingsPage {
	if page == nil {
		return nil
	}
	out := *page
	out.Fields = slices.Clone(page.Fields)
	for i := range out.Fields {
		f := &out.Fields[i]
		f.Options = slices.Clone(f.Options)
		f.Default = cloneRegistrationJSON(f.Default)
		if f.Min != nil {
			v := *f.Min
			f.Min = &v
		}
		if f.Max != nil {
			v := *f.Max
			f.Max = &v
		}
	}
	return &out
}

// Registration data comes from JSON, whose containers are maps and slices of any.
func cloneRegistrationJSON(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, value := range x {
			out[k] = cloneRegistrationJSON(value)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, value := range x {
			out[i] = cloneRegistrationJSON(value)
		}
		return out
	default:
		return v
	}
}

// Assets returns the plugin's enqueued styles and scripts.
func (p *Plugin) Assets() []Asset {
	p.state.Lock()
	defer p.state.Unlock()
	out := slices.Clone(p.assets)
	for i := range out {
		out[i].Deps = slices.Clone(out[i].Deps)
		if out[i].Data != nil {
			out[i].Data = cloneRegistrationJSON(out[i].Data).(map[string]any)
		}
	}
	return out
}

// PackageAsset returns a file from the package's assets/ directory.
func (p *Plugin) PackageAsset(path string) ([]byte, bool) {
	data, ok := p.pkgAssets[path]
	return bytes.Clone(data), ok
}

// Version returns the plugin version from its manifest.
func (p *Plugin) Version() string { return p.manifest.Version }

// DoShortcode runs the plugin's callback for tag.
func (p *Plugin) DoShortcode(ctx context.Context, tag string, attrs map[string]string, content string) (string, error) {
	p.state.Lock()
	cb, ok := p.shortcodes[tag]
	p.state.Unlock()
	if !ok {
		return "", fmt.Errorf("shortcode %q is not registered by %s", tag, p.Slug())
	}
	if attrs == nil {
		attrs = map[string]string{}
	}
	raw, err := p.call(ctx, &handleRequest{Plugin: p.Slug(), Callback: cb, Hook: tag, Type: "shortcode", Args: []any{attrs, content}})
	if err != nil {
		return "", err
	}
	var out string
	if err := json.Unmarshal(raw, &out); err != nil {
		p.logs.add("warning", "runtime", fmt.Sprintf("shortcode %s returned a non-string value", tag))
		return "", errors.New("shortcode callback must return a string")
	}
	return p.sanitizeShortcode(out), nil
}

// ServeRest runs the route's callback for req and returns the response. The
// response status defaults to 200 and the body to null.
func (p *Plugin) ServeRest(ctx context.Context, route RestRoute, req RestRequest) (*RestResponse, error) {
	if req.Params == nil {
		req.Params = map[string]string{}
	}
	if req.Query == nil {
		req.Query = map[string]string{}
	}
	if req.Headers == nil {
		req.Headers = map[string]string{}
	}
	raw, err := p.call(ctx, &handleRequest{Plugin: p.Slug(), Callback: route.Callback, Hook: route.Path(), Type: "rest", Args: []any{req}})
	if err != nil {
		return nil, err
	}
	var resp RestResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("malformed REST response: %w", err)
	}
	if resp.Status == 0 {
		resp.Status = 200
	}
	if resp.Status < 100 || resp.Status > 599 {
		return nil, fmt.Errorf("REST response has an invalid status %d", resp.Status)
	}
	if len(resp.Body) > maxRestBody {
		return nil, fmt.Errorf("REST response body exceeds %d bytes", maxRestBody)
	}
	if resp.ContentType != "" {
		ct := strings.ToLower(strings.TrimSpace(strings.SplitN(resp.ContentType, ";", 2)[0]))
		var text string
		if !RestContentTypes[ct] || json.Unmarshal(resp.Body, &text) != nil {
			return nil, fmt.Errorf("REST response content_type %q is not allowed or its body is not a string", resp.ContentType)
		}
		resp.ContentType = ct
	}
	if len(resp.Body) == 0 {
		resp.Body = json.RawMessage("null")
	}
	return &resp, nil
}

// Runtime lookups used by the core -------------------------------------------------

// enabledPlugins returns the loaded plugins that are not disabled.
func (rt *Runtime) enabledPlugins() []*Plugin {
	var out []*Plugin
	for _, p := range rt.Plugins() {
		if !p.disabled.Load() {
			out = append(out, p)
		}
	}
	return out
}

// ShortcodeTags returns every shortcode tag registered by an enabled plugin.
func (rt *Runtime) ShortcodeTags() []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range rt.enabledPlugins() {
		for _, tag := range p.Shortcodes() {
			if !seen[tag] {
				seen[tag] = true
				out = append(out, tag)
			}
		}
	}
	sort.Strings(out)
	return out
}

// DoShortcode expands one shortcode through the plugin that registered its
// tag. It returns ok=false when no enabled plugin owns the tag; on a callback
// failure it returns "" and ok=true (the shortcode is dropped, like a
// WordPress callback that returned nothing).
func (rt *Runtime) DoShortcode(ctx context.Context, tag string, attrs map[string]string, content string) (string, bool) {
	for _, p := range rt.enabledPlugins() {
		p.state.Lock()
		_, owns := p.shortcodes[tag]
		p.state.Unlock()
		if !owns {
			continue
		}
		out, err := p.DoShortcode(ctx, tag, attrs, content)
		if err != nil {
			return "", true
		}
		return out, true
	}
	return "", false
}

// FindRestRoute matches a request path (e.g. /my-plugin/v1/items/7) against
// the enabled plugins' routes and returns the owning plugin, the route and the
// named path parameters.
func (rt *Runtime) FindRestRoute(path string) (*Plugin, *RestRoute, map[string]string, bool) {
	path = "/" + strings.Trim(path, "/")
	for _, p := range rt.enabledPlugins() {
		for _, r := range p.RestRoutes() {
			m := r.match(path)
			if m == nil {
				continue
			}
			params := map[string]string{}
			for i, name := range r.re.SubexpNames() {
				if name != "" && i < len(m) {
					params[name] = m[i]
				}
			}
			route := r
			return p, &route, params, true
		}
	}
	return nil, nil, nil, false
}

// RestNamespaces returns the namespaces of all registered plugin routes.
func (rt *Runtime) RestNamespaces() []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range rt.enabledPlugins() {
		for _, r := range p.RestRoutes() {
			if !seen[r.Namespace] {
				seen[r.Namespace] = true
				out = append(out, r.Namespace)
			}
		}
	}
	sort.Strings(out)
	return out
}

// PluginSettings pairs a settings page with its plugin.
type PluginSettings struct {
	Plugin string
	Page   *SettingsPage
}

// SettingsPages returns the settings pages of the enabled plugins, by slug.
func (rt *Runtime) SettingsPages() []PluginSettings {
	var out []PluginSettings
	for _, p := range rt.enabledPlugins() {
		if page := p.SettingsPage(); page != nil {
			out = append(out, PluginSettings{Plugin: p.Slug(), Page: page})
		}
	}
	return out
}

// PluginAsset pairs an enqueued asset with its plugin.
type PluginAsset struct {
	Plugin  string
	Version string
	Asset   Asset
}

// EnqueuedAssets returns the assets enabled plugins enqueued for where ("front"
// or "admin"), styles and scripts of the given kind, in dependency order
// within each plugin.
func (rt *Runtime) EnqueuedAssets(where, kind string) []PluginAsset {
	var out []PluginAsset
	for _, p := range rt.enabledPlugins() {
		assets := p.Assets()
		var mine []Asset
		for _, a := range assets {
			if a.Kind == kind && (a.Where == where || a.Where == "both") {
				mine = append(mine, a)
			}
		}
		for _, a := range sortByDeps(mine) {
			out = append(out, PluginAsset{Plugin: p.Slug(), Version: p.Version(), Asset: a})
		}
	}
	return out
}

// WidgetAssets returns the assets of one kind enqueued with where "widget" that a Web Builder widget
// (type <plugin slug>/<id>) names, with their dependencies first.
func (rt *Runtime) WidgetAssets(typ, kind string) []PluginAsset {
	slug, id, _ := strings.Cut(typ, "/")
	for _, p := range rt.enabledPlugins() {
		if p.Slug() != slug {
			continue
		}
		for _, w := range p.BuilderWidgets() {
			if w.ID != id {
				continue
			}
			need := map[string]bool{}
			names := w.Styles
			if kind == "script" {
				names = w.Scripts
			}
			byHandle := map[string]Asset{}
			for _, a := range p.Assets() {
				if a.Kind == kind && a.Where == "widget" {
					byHandle[a.Handle] = a
				}
			}
			var add func(h string)
			add = func(h string) {
				if a, ok := byHandle[h]; ok && !need[h] {
					need[h] = true
					for _, d := range a.Deps {
						add(d)
					}
				}
			}
			for _, h := range names {
				add(h)
			}
			var mine []Asset
			for _, a := range p.Assets() {
				if a.Kind == kind && a.Where == "widget" && need[a.Handle] {
					mine = append(mine, a)
				}
			}
			var out []PluginAsset
			for _, a := range sortByDeps(mine) {
				out = append(out, PluginAsset{Plugin: slug, Version: p.Version(), Asset: a})
			}
			return out
		}
	}
	return nil
}

// sortByDeps orders assets so that dependencies (handles of the same plugin
// and kind) come first; unknown dependencies are ignored.
func sortByDeps(list []Asset) []Asset {
	byHandle := map[string]Asset{}
	for _, a := range list {
		byHandle[a.Handle] = a
	}
	var out []Asset
	seen := map[string]bool{}
	type frame struct {
		asset Asset
		next  int
	}
	var stack []frame
	for _, root := range list {
		if seen[root.Handle] {
			continue
		}
		seen[root.Handle] = true
		stack = append(stack, frame{asset: root})
		for len(stack) > 0 {
			top := &stack[len(stack)-1]
			if top.next == len(top.asset.Deps) {
				out = append(out, top.asset)
				stack = stack[:len(stack)-1]
				continue
			}
			handle := top.asset.Deps[top.next]
			top.next++
			if dep, ok := byHandle[handle]; ok && !seen[handle] {
				seen[handle] = true
				stack = append(stack, frame{asset: dep})
			}
		}
	}
	return out
}

// resetRegistrations forgets every hook, shortcode, route, settings page and
// asset the plugin registered (before a fresh instance registers them again).
func (p *Plugin) resetRegistrations() {
	p.state.Lock()
	// A replacement may already have registered hooks under the same slug.
	for _, id := range p.regs {
		p.rt.hooks.Remove(id)
	}
	p.regs = map[RegisteredHook]HookID{}
	p.shortcodes = nil
	p.rest = nil
	p.settings = nil
	p.assets = nil
	p.adminPages, p.dashWidgets, p.metaBoxes, p.blocks, p.builderWidgets = nil, nil, nil, nil, nil
	p.state.Unlock()
}

// registrationSnapshot is a copy of a plugin's registrations, taken before a
// re-instantiation so a failed one can put them back (registrations.go).
type registrationSnapshot struct {
	hooks      []RegisteredHook
	shortcodes map[string]string
	rest       []RestRoute
	settings   *SettingsPage
	assets     []Asset

	adminPages     []AdminPage
	dashWidgets    []DashboardWidget
	metaBoxes      []MetaBox
	blocks         []BlockType
	builderWidgets []BuilderWidget
}

// snapshotRegistrations copies the current registrations.
func (p *Plugin) snapshotRegistrations() registrationSnapshot {
	p.state.Lock()
	defer p.state.Unlock()
	snap := registrationSnapshot{
		shortcodes: make(map[string]string, len(p.shortcodes)),
		rest:       append([]RestRoute(nil), p.rest...),
		settings:   p.settings,
		assets:     append([]Asset(nil), p.assets...),

		adminPages:     append([]AdminPage(nil), p.adminPages...),
		dashWidgets:    append([]DashboardWidget(nil), p.dashWidgets...),
		metaBoxes:      append([]MetaBox(nil), p.metaBoxes...),
		blocks:         append([]BlockType(nil), p.blocks...),
		builderWidgets: append([]BuilderWidget(nil), p.builderWidgets...),
	}
	for h := range p.regs {
		snap.hooks = append(snap.hooks, h)
	}
	for k, v := range p.shortcodes {
		snap.shortcodes[k] = v
	}
	return snap
}

// restoreRegistrations drops whatever a failed instantiation registered and
// puts snap back, so the plugin stays reachable and the next call retries the
// instantiation instead of the plugin silently losing every hook.
func (p *Plugin) restoreRegistrations(snap registrationSnapshot) {
	p.resetRegistrations()
	p.state.Lock()
	if len(snap.shortcodes) > 0 {
		p.shortcodes = snap.shortcodes
	}
	p.rest = snap.rest
	p.settings = snap.settings
	p.assets = snap.assets
	p.adminPages, p.dashWidgets, p.metaBoxes = snap.adminPages, snap.dashWidgets, snap.metaBoxes
	p.blocks, p.builderWidgets = snap.blocks, snap.builderWidgets
	p.state.Unlock()
	for _, h := range snap.hooks {
		_ = p.registerHook(h)
	}
}
