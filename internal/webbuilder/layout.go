package webbuilder

import (
	"encoding/json"
	"strings"
)

// SplitLayout cuts a site layout's snapshot (TemplateLayout) at its slot (LayoutSlotMarkup) into
// the header region (the sections above the slot) and the footer region (those below it), each
// wrapped in the snapshot's own root element so both keep its tokens and classes. ok is false when
// the snapshot is not one div.wb-page root holding exactly one slot: the caller
// then uses the whole snapshot as the header region. A region with no section is "".
func SplitLayout(html string) (head, foot string, ok bool) {
	if !strings.HasPrefix(html, "<div") || !strings.HasSuffix(html, "</div>") || strings.Count(html, LayoutSlotMarkup) != 1 {
		return "", "", false
	}
	open := strings.IndexByte(html, '>')
	i := strings.Index(html, LayoutSlotMarkup)
	if open < 0 || i <= open {
		return "", "", false
	}
	root := html[:open+1]
	// The slot is a direct child of the root: the validator allows a slot section at the top level only.
	// What stands before it is not checked, because a code section prints its own markup there, which may
	// end in a script, a style or a comment.
	before := html[open+1 : i]
	after := html[i+len(LayoutSlotMarkup) : len(html)-len("</div>")]
	if strings.TrimSpace(before) != "" {
		head = root + before + "</div>"
	}
	if strings.TrimSpace(after) != "" {
		foot = root + after + "</div>"
	}
	return head, foot, true
}

// LayoutRegions are a site layout's region settings, read from its slot section's content
// (contract §11.13): "1" turns one on.
type LayoutRegions struct {
	Sticky  bool // the header region stays on top while the page scrolls
	Overlay bool // the header region lies over the page's first section, transparent
	Stretch bool // the footer region sits at the bottom of a page shorter than the window
}

// LayoutSettings reads the region settings of a site layout's doc (DocState JSON): the content
// of its first slot section; the zero value without one.
func LayoutSettings(doc []byte) LayoutRegions {
	var d struct {
		Sections []struct {
			Kind    string         `json:"kind"`
			Content map[string]any `json:"content"`
		} `json:"sections"`
	}
	if len(doc) == 0 || json.Unmarshal(doc, &d) != nil {
		return LayoutRegions{}
	}
	for _, s := range d.Sections {
		if s.Kind != KindSlot {
			continue
		}
		on := func(k string) bool { v, _ := s.Content[k].(string); return v == "1" }
		return LayoutRegions{Sticky: on("sticky"), Overlay: on("overlay"), Stretch: on("stretch")}
	}
	return LayoutRegions{}
}
