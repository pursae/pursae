package webbuilder

import (
	"slices"
	"sort"
	"strings"

	"golang.org/x/net/html"
)

// Forms of an imported design that lead nowhere: a static design's form posts to an address of its own
// host ("/send", "contact.php") or to none at all. This site has no such page, so what a visitor writes
// is lost. The import names them (CodeImport.DeadForms) and, when asked (CodeImportOptions.BindForms),
// binds them to Pursae: the form keeps its markup, its messages are mailed and kept like a builder form's.

// NoFormAction stands for an empty address in DeadForms.
const NoFormAction = "(no address)"

// codeDeadForm is one form of a page that leads nowhere.
type codeDeadForm struct {
	id   string // its data-wbc
	bind bool   // it has a field a message can hold
}

// deadFormAction reports whether form n, with the action as the design wrote it, leads nowhere on this
// site: action is what to show for it. old: the action was on the design's original site.
func deadFormAction(n *html.Node, old bool) (action string, dead bool) {
	action = strings.TrimSpace(attr(n, "action"))
	low := strings.ToLower(action)
	switch {
	case old || strings.HasPrefix(low, "javascript:"):
	case strings.HasPrefix(low, "//") || codeSchemeRE.MatchString(low): // another service, or mailto:
		return "", false
	case strings.Contains(low, "/wp-json/") || strings.Contains(low, "wp-comments-post") || strings.Contains(low, "wp-login"):
		return "", false
	}
	fields, search := 0, false
	var walk func(p *html.Node)
	walk = func(p *html.Node) {
		for k := p.FirstChild; k != nil; k = k.NextSibling {
			if k.Type != html.ElementNode {
				continue
			}
			switch k.Data {
			case "textarea", "select":
				fields++
			case "input":
				if !slices.Contains([]string{"submit", "button", "reset", "image", "hidden"}, strings.ToLower(attr(k, "type"))) {
					fields++
				}
				search = search || attr(k, "name") == "s"
			}
			walk(k)
		}
	}
	walk(n)
	get := !strings.EqualFold(strings.TrimSpace(attr(n, "method")), "post")
	if fields == 0 || get && search { // nothing to send; the site's own search
		return "", false
	}
	if action == "" || strings.HasPrefix(action, "#") || strings.HasPrefix(low, "javascript:") {
		action = NoFormAction
	}
	return action, true
}

// noteDeadForm remembers form n (called before its attributes are rewritten; its id comes later).
func (cv *codeConv) noteDeadForm(n *html.Node) *codeDeadForm {
	_, old := cv.oldLocal(attr(n, "action"))
	action, dead := deadFormAction(n, old)
	if !dead {
		return nil
	}
	if !old { // those are reported with the original site
		cv.out.DeadForms = append(cv.out.DeadForms, action)
	}
	f := &codeDeadForm{bind: len(CodeFormSchema(n, "f", &CodeBind{Kind: BindForm}, nil).Fields) > 0}
	cv.deadForms = append(cv.deadForms, f)
	return f
}

// bindDeadForms binds the page's forms that lead nowhere in the parts that hold them.
func (cv *codeConv) bindDeadForms() {
	sort.Strings(cv.out.DeadForms)
	if !cv.o.BindForms {
		return
	}
	bind := func(p *CodePart) {
		if p == nil {
			return
		}
		all := ParseCodeBinds(p.Binds)
		for _, f := range cv.deadForms {
			if !f.bind || f.id == "" || !strings.Contains(p.HTML, " "+AttrCodeID+`="`+f.id+`"`) {
				continue
			}
			if all == nil {
				all = CodeBinds{}
			}
			if all[f.id] == nil && len(all) < MaxCodeBinds {
				all[f.id] = &CodeBind{Kind: BindForm}
				cv.out.BoundForms++
			}
		}
		p.Binds = all.String()
	}
	bind(cv.out.Header)
	bind(cv.out.Footer)
	for _, list := range [][]CodePart{cv.out.HeaderBefore, cv.out.FooterAfter, cv.out.Sections} {
		for i := range list {
			bind(&list[i])
		}
	}
}
