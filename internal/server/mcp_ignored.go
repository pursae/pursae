package server

import (
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
)

// The REST API skips a field it does not know, as WordPress does. An agent that misspells one is then told
// that all went well. The tools that take more fields than their schema lists (Open) name the ones that
// had no effect in the answer.

// mcpListFilters are the query parameters the list routes read, besides mcpListCommon.
var mcpListFilters = map[string][]string{
	"/wp/v2/posts": {"status", "after", "before", "modified_after", "modified_before", "author", "author_exclude", "categories", "categories_exclude",
		"tags", "tags_exclude", "tax_relation", "parent", "parent_exclude", "sticky"},
	"/wp/v2/pages":      {"status", "after", "before", "modified_after", "modified_before", "author", "author_exclude", "parent", "parent_exclude"},
	"/wp/v2/media":      {"media_type", "mime_type", "parent"},
	"/wp/v2/comments":   {"status", "post", "author", "author_email", "author_exclude", "parent", "parent_exclude", "type", "password"},
	"/wp/v2/x":          {"hide_empty", "parent", "post"},
	"/wp/v2/users":      {"roles", "capabilities", "who"},
	"/wp/v2/menus":      {"menu_items"},
	"/wp/v2/menu-items": {"menus", "menu_order", "status"},
}

var mcpListCommon = []string{"page", "per_page", "offset", "search", "order", "orderby", "include", "exclude", "slug", "context", "lang"}

// mcpWriteOnly are fields that writes take and answers do not repeat.
var mcpWriteOnly = []string{"context", "force", "lang", "translations", "password", "acf", "meta", "reassign", "date_gmt", "auto_add", "locations"}

// mcpIgnored lists the arguments of a call that had no effect. sent are the arguments without those of
// the path, answer is the decoded response. A write answers with the object it changed, so a field that
// the answer does not have was not one of its fields. What is empty is never listed: an answer may leave
// empty fields out.
func mcpIgnored(t *mcpTool, sent map[string]any, answer any) []string {
	var out []string
	skip := func(k string) bool { return strings.HasPrefix(k, "_") || t.Props[k] != nil }
	if t.Method == http.MethodGet {
		known, listed := mcpListFilters[mcpToolRoute(t)]
		if !listed || !t.Open {
			return nil
		}
		for k := range sent {
			if !skip(k) && !slices.Contains(known, k) && !slices.Contains(mcpListCommon, k) {
				out = append(out, k)
			}
		}
		slices.Sort(out)
		return out
	}
	obj, ok := answer.(map[string]any)
	if !ok {
		return nil
	}
	known := maps.Clone(obj)
	for _, wrap := range []string{"settings", "properties", "fields"} { // option groups, contact forms, SEO fields
		if m, ok := obj[wrap].(map[string]any); ok {
			maps.Copy(known, m)
		}
	}
	check := func(m map[string]any, prefix string) {
		for k, v := range m {
			if _, has := known[k]; !has && !mcpEmpty(v) && !slices.Contains(mcpWriteOnly, k) && (prefix != "" || !skip(k)) {
				out = append(out, prefix+k)
			}
		}
	}
	if t.Open {
		check(sent, "")
	}
	if m, ok := sent["settings"].(map[string]any); ok && obj["settings"] != nil {
		check(m, "settings.")
	}
	slices.Sort(out)
	return out
}

func mcpEmpty(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == ""
	case bool:
		return !x
	case float64:
		return x == 0
	case []any:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	}
	return false
}

// mcpIgnoredNote is the sentence that names them.
func mcpIgnoredNote(names []string) string {
	return "Ignored, not a field of this tool: " + strings.Join(names, ", ") + ". Check the spelling; nothing was changed or filtered by it."
}

// mcpInGroups reports whether the endpoint's ?tools=content,media keeps a tool: the scopes' names pick
// which groups tools/list shows. It only narrows what the credential's scopes allow.
func mcpInGroups(c *gin.Context, route string) bool {
	if c == nil || c.Request == nil {
		return true
	}
	groups := normalizeAppScopes(strings.Split(c.Query("tools"), ","))
	if len(groups) == 0 {
		return true
	}
	scope := appScopeForRoute(route)
	return scope == "*" || slices.Contains(groups, scope)
}
