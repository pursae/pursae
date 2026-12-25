package server

import (
	"html"
	"regexp"
	"strings"

	"wpgo/internal/blocks"
	"wpgo/internal/wp"
)

// Pattern overrides (block bindings with the core/pattern-overrides source). A synced pattern block
// (core/block) carries the per-instance values in its "content" attribute, keyed by the inner
// block's metadata.name; render_block_core_block() passes them as the pattern/overrides context and
// WP_Block::process_block_bindings() writes them into the bound attributes' HTML. The supported
// blocks and attributes are get_block_bindings_supported_attributes().

// patternOverrideTargets maps a block and attribute to where the value goes in the saved HTML:
// the inner HTML of the first of tags, or (attr set) an attribute of the first such tag.
var patternOverrideTargets = map[string]map[string]struct {
	tags []string
	attr string
}{
	"core/paragraph": {"content": {tags: []string{"p"}}},
	"core/heading":   {"content": {tags: []string{"h1", "h2", "h3", "h4", "h5", "h6"}}},
	"core/image": {
		"url":   {tags: []string{"img"}, attr: "src"},
		"alt":   {tags: []string{"img"}, attr: "alt"},
		"title": {tags: []string{"img"}, attr: "title"},
	},
	"core/button": {
		"text":       {tags: []string{"a", "button"}},
		"url":        {tags: []string{"a"}, attr: "href"},
		"linkTarget": {tags: []string{"a"}, attr: "target"},
		"rel":        {tags: []string{"a"}, attr: "rel"},
	},
}

// applyPatternOverrides returns the pattern's content with the instance's overrides written into
// the blocks bound to core/pattern-overrides. Content without such blocks comes back unchanged.
func applyPatternOverrides(content string, overrides map[string]any) string {
	if len(overrides) == 0 || !strings.Contains(content, "core/pattern-overrides") {
		return content
	}
	tree := blocks.Parse(content)
	changed := false
	var walk func(list []*blocks.Block)
	walk = func(list []*blocks.Block) {
		for _, b := range list {
			if len(b.InnerBlocks) > 0 {
				walk(b.InnerBlocks)
				continue
			}
			if patternOverrideBlock(b, overrides) {
				changed = true
			}
		}
	}
	walk(tree)
	if !changed {
		return content
	}
	return blocks.Serialize(tree)
}

// patternOverrideBlock writes the overrides of one leaf block and reports whether it changed.
func patternOverrideBlock(b *blocks.Block, overrides map[string]any) bool {
	targets := patternOverrideTargets[b.Name()]
	if targets == nil {
		return false
	}
	meta, _ := b.Attrs["metadata"].(map[string]any)
	name, _ := meta["name"].(string)
	bindings, _ := meta["bindings"].(map[string]any)
	values, _ := overrides[name].(map[string]any)
	if name == "" || bindings == nil || values == nil {
		return false
	}
	bound := map[string]bool{}
	isPO := func(v any) bool {
		m, _ := v.(map[string]any)
		return m != nil && m["source"] == "core/pattern-overrides"
	}
	if isPO(bindings["__default"]) {
		for attr := range targets {
			bound[attr] = true
		}
	}
	for attr, v := range bindings {
		if _, ok := targets[attr]; ok && isPO(v) {
			bound[attr] = true
		}
	}
	out := b.InnerHTML
	for attr := range bound {
		raw, ok := values[attr]
		if !ok || raw == nil {
			continue // no override: the pattern's own value stays
		}
		v, ok := raw.(string)
		if !ok {
			continue
		}
		t := targets[attr]
		if t.attr == "" {
			out = setFirstTagInner(out, t.tags, wp.KsesPost(v))
		} else {
			if t.attr == "href" || t.attr == "src" {
				v = wp.CleanURL(v) // escaped with the other attribute values below
			}
			out = setFirstTagAttr(out, t.tags[0], t.attr, v)
		}
	}
	if out == b.InnerHTML {
		return false
	}
	b.InnerHTML = out
	b.InnerContent = []*string{&out}
	return true
}

var (
	tagOpenRe  = map[string]*regexp.Regexp{}
	tagCloseRe = map[string]*regexp.Regexp{}
	attrRe     = map[string]*regexp.Regexp{}
)

func tagOpen(tag string) *regexp.Regexp { return tagOpenRe[tag] }

func init() {
	for _, m := range patternOverrideTargets {
		for _, t := range m {
			for _, tag := range t.tags {
				tagOpenRe[tag] = regexp.MustCompile(`(?i)<` + tag + `(?:\s[^>]*)?>`)
				tagCloseRe[tag] = regexp.MustCompile(`(?i)</` + tag + `\s*>`)
			}
			if t.attr != "" {
				attrRe[t.attr] = regexp.MustCompile(`(?i)(\s)` + t.attr + `\s*=\s*("[^"]*"|'[^']*'|[^\s"'>]+)`)
			}
		}
	}
}

// setFirstTagInner replaces the inner HTML of the first element among tags (the earliest one in s).
func setFirstTagInner(s string, tags []string, inner string) string {
	best, tag := []int(nil), ""
	for _, t := range tags {
		if loc := tagOpen(t).FindStringIndex(s); loc != nil && (best == nil || loc[0] < best[0]) {
			best, tag = loc, t
		}
	}
	if best == nil {
		return s
	}
	// Searched in s itself: a lower-cased copy has other offsets ("İ" gets shorter, "Ⱥ" longer).
	end := tagCloseRe[tag].FindStringIndex(s[best[1]:])
	if end == nil {
		return s
	}
	return s[:best[1]] + inner + s[best[1]+end[0]:]
}

// setFirstTagAttr sets attribute attr of the first tag element in s to value (escaped).
func setFirstTagAttr(s, tag, attr, value string) string {
	loc := tagOpen(tag).FindStringIndex(s)
	if loc == nil {
		return s
	}
	open := s[loc[0]:loc[1]]
	quoted := `"` + html.EscapeString(value) + `"`
	re := attrRe[attr]
	var updated string
	if m := re.FindStringSubmatchIndex(open); m != nil {
		updated = open[:m[0]] + open[m[2]:m[3]] + attr + "=" + quoted + open[m[1]:]
	} else {
		end := len(open) - 1
		if strings.HasSuffix(open, "/>") {
			end = len(open) - 2
		}
		updated = strings.TrimRight(open[:end], " ") + " " + attr + "=" + quoted + open[end:]
	}
	return s[:loc[0]] + updated + s[loc[1]:]
}
