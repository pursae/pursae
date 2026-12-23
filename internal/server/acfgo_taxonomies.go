package server

import (
	"context"
	"html/template"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"wpgo/internal/store"
)

// The taxonomies of Custom Fields on the screens that edit posts: their boxes in the classic
// editor, their fields in Quick Edit and Bulk Edit, their columns in the lists, and what the posts'
// REST routes (so the block editor's panels) need. A post type is connected to a taxonomy from
// either side: the taxonomy's Post Types or the post type's Taxonomies.

// acfgoCoreTaxes are Categories and Tags for a post type of Custom Fields that ticks them. Posts have
// their own boxes for them.
var acfgoCoreTaxes = map[string]*acfgoTaxonomyDef{
	"category": {Name: "category", Hierarchical: true, Public: true, ShowUI: true, ShowInMenu: true, ShowInREST: true, ShowInQuickEdit: true, ShowAdminColumn: true, RestBase: "categories",
		Labels: map[string]string{"name": "Categories", "singular_name": "Category", "add_new_item": "Add Category", "separate_items_with_commas": ""}},
	"post_tag": {Name: "post_tag", Public: true, ShowUI: true, ShowInMenu: true, ShowInREST: true, ShowInQuickEdit: true, ShowAdminColumn: true, RestBase: "tags",
		Labels: map[string]string{"name": "Tags", "singular_name": "Tag", "add_new_item": "Add Tag", "separate_items_with_commas": "Separate tags with commas"}},
}

// acfgoTaxesFor are the taxonomies of a post type that Custom Fields connects to it, by name.
// Posts and pages get the ones that name them; Categories and Tags of posts are not in the list.
func acfgoTaxesFor(typ string) []*acfgoTaxonomyDef {
	acfgoRegistry.RLock()
	defer acfgoRegistry.RUnlock()
	var own []string
	pt := acfgoRegistry.types[typ]
	if pt != nil {
		own = pt.Taxonomies
	}
	var out []*acfgoTaxonomyDef
	for _, tx := range acfgoRegistry.taxes {
		if tx.forType(typ) || slices.Contains(own, tx.Name) {
			out = append(out, tx)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	if pt != nil {
		for _, name := range []string{"post_tag", "category"} {
			if slices.Contains(own, name) {
				out = append([]*acfgoTaxonomyDef{acfgoCoreTaxes[name]}, out...)
			}
		}
	}
	return out
}

// acfgoRESTTaxesFor are the ones of a post type that have REST routes.
func (api *restAPI) acfgoRESTTaxesFor(typ string) []*acfgoTaxonomyDef {
	var out []*acfgoTaxonomyDef
	for _, tx := range acfgoTaxesFor(typ) {
		if tx.ShowInREST && (acfgoCoreTaxes[tx.Name] != nil || api.acfgoRESTTaxServed(tx)) {
			out = append(out, tx)
		}
	}
	return out
}

// acfgoRESTPostFields are the fields of a post over REST: a taxonomy with one of them as its REST base
// would put its terms in the place of the post's own value.
var acfgoRESTPostFields = []string{"id", "date", "date_gmt", "guid", "modified", "modified_gmt", "slug", "status", "type", "link", "title", "content",
	"excerpt", "author", "featured_media", "comment_status", "ping_status", "template", "meta", "class_list", "sticky", "format", "parent", "menu_order",
	"password", "permalink_template", "generated_slug", "acf", "lang", "translations", "_links", "_embedded",
	// and the parameters of the lists
	"context", "page", "per_page", "search", "after", "before", "modified_after", "modified_before", "exclude", "include", "offset", "order", "orderby",
	"search_columns", "tax_relation"}

// acfgoRESTTaxServed: the core's own routes, the post types' routes and the fields of a post win over a
// taxonomy with the same REST base.
func (api *restAPI) acfgoRESTTaxServed(tx *acfgoTaxonomyDef) bool {
	return tx.ShowInREST && tx.RestBase != "" && !slices.Contains(acfgoRESTPostFields, tx.RestBase) &&
		acfgoRESTTypeFor(tx.RestBase) == "" && !api.acfgoRESTReserved(tx.RestBase)
}

// acfgoRESTTypesOf are the post types with REST routes that a taxonomy is connected to.
func (api *restAPI) acfgoRESTTypesOf(tax string) []string {
	acfgoRegistry.RLock()
	names := []string{}
	for name, pt := range acfgoRegistry.types {
		if pt.ShowInREST {
			names = append(names, name)
		}
	}
	acfgoRegistry.RUnlock()
	sort.Strings(names)
	var out []string
	for _, typ := range append([]string{"post", "page"}, names...) {
		if slices.ContainsFunc(acfgoTaxesFor(typ), func(tx *acfgoTaxonomyDef) bool { return tx.Name == tax }) {
			out = append(out, typ)
		}
	}
	return out
}

// acfgoTaxDef is a taxonomy registered in Custom Fields (nil for the others).
func acfgoTaxDef(tax string) *acfgoTaxonomyDef {
	acfgoRegistry.RLock()
	defer acfgoRegistry.RUnlock()
	return acfgoRegistry.taxes[tax]
}

// restHierarchicalTax reports whether the terms of a taxonomy have parents over REST.
func restHierarchicalTax(tax string) bool {
	if tax == "category" {
		return true
	}
	tx := acfgoTaxDef(tax)
	return tx != nil && tx.Hierarchical
}

// acfgoTaxField is a taxonomy on an edit screen: the box of the classic editor, or the field of Quick
// Edit and Bulk Edit.
type acfgoTaxField struct {
	Tax, Label   string
	Own          bool // a name somebody typed, not a word of Pursae's: not translated
	Hierarchical bool
	Terms        []*store.Term // the check list of a hierarchical taxonomy
	Checked      map[int64]bool
	Names        string // the comma list of a flat one
	Help         string // "Separate moods with commas"
	AddLabel     string // "Add New Genre", the link to the terms screen
	AddURL       string
	BoxID        string // metabox id: genrediv or tagsdiv-mood
}

// acfgoTaxFields are the taxonomies of a type to show on an edit screen; p's terms are ticked when given.
func (s *Server) acfgoTaxFields(ctx context.Context, typ string, p *store.Post, quick bool) []acfgoTaxField {
	var out []acfgoTaxField
	for _, tx := range acfgoTaxesFor(typ) {
		if !tx.ShowUI || quick && !tx.ShowInQuickEdit {
			continue
		}
		f := acfgoTaxField{Tax: tx.Name, Label: tx.label("name"), Own: acfgoCoreTaxes[tx.Name] == nil, Hierarchical: tx.Hierarchical, Help: tx.Labels["separate_items_with_commas"],
			AddLabel: tx.label("add_new_item"), AddURL: "/wp-admin/edit-tags?taxonomy=" + url.QueryEscape(tx.Name) + "&post_type=" + url.QueryEscape(typ), BoxID: acfgoTaxBoxID(tx)}
		if tx.Hierarchical {
			f.Terms, _ = s.store.HierarchicalTerms(ctx, tx.Name, false)
		} else if f.Help == "" {
			f.Help = "Separate tags with commas"
		}
		if p != nil {
			terms, _ := s.store.TermsForPosts(ctx, []int64{p.ID}, tx.Name)
			f.Checked = map[int64]bool{}
			names := make([]string, 0, len(terms[p.ID]))
			for _, t := range terms[p.ID] {
				f.Checked[t.ID] = true
				names = append(names, t.Name)
			}
			f.Names = strings.Join(names, ", ")
		}
		out = append(out, f)
	}
	return out
}

// acfgoTaxBoxID is the metabox id WordPress gives a taxonomy: <tax>div, or tagsdiv-<tax> for a flat one.
func acfgoTaxBoxID(tx *acfgoTaxonomyDef) string {
	if tx.Hierarchical {
		return tx.Name + "div"
	}
	return "tagsdiv-" + tx.Name
}

// acfgoTaxBoxes are the boxes of a type for the editor's Screen Options.
func acfgoTaxBoxes(typ string) []screenColumn {
	var out []screenColumn
	for _, tx := range acfgoTaxesFor(typ) {
		if tx.ShowUI {
			out = append(out, screenColumn{acfgoTaxBoxID(tx), tx.label("name")})
		}
	}
	return out
}

// acfgoTaxColumns are the list columns of a type's taxonomies with Show Admin Column, under the ids
// WordPress gives them.
func acfgoTaxColumns(typ string) []screenColumn {
	var out []screenColumn
	for _, tx := range acfgoTaxesFor(typ) {
		if tx.ShowAdminColumn {
			out = append(out, screenColumn{acfgoTaxColumnID(tx.Name), tx.label("name")})
		}
	}
	return out
}

// acfgoTaxHeads are the headers of those columns.
func acfgoTaxHeads(typ string, hidden map[string]bool) []taxColumn {
	var out []taxColumn
	for _, tx := range acfgoTaxesFor(typ) {
		if tx.ShowAdminColumn {
			id := acfgoTaxColumnID(tx.Name)
			out = append(out, taxColumn{ID: id, Label: tx.label("name"), Own: acfgoCoreTaxes[tx.Name] == nil, Hidden: hidden[id]})
		}
	}
	return out
}

func acfgoTaxColumnID(tax string) string {
	switch tax {
	case "category":
		return "categories"
	case "post_tag":
		return "tags"
	}
	return "taxonomy-" + tax
}

// acfgoSaveTaxInput stores the taxonomy fields a classic edit form, Quick Edit or Bulk Edit sent
// (tax_input[genre][] with term ids, tax_input[mood] with names between commas). A taxonomy that is
// not on the form keeps its terms. With add, Bulk Edit's rule: what was picked joins the post's terms.
func (s *Server) acfgoSaveTaxInput(c *gin.Context, p *store.Post, form url.Values, add bool) {
	ctx := c.Request.Context()
	u := currentUser(c)
	if u == nil || !u.Can("edit_posts", nil) && !u.Can("edit_"+restCapPlural(p.Type), nil) { // assign_terms
		return
	}
	for _, tx := range acfgoTaxesFor(p.Type) {
		if !tx.ShowUI {
			continue
		}
		var ids []int64
		if tx.Hierarchical {
			raw, sent := form["tax_input["+tx.Name+"][]"]
			if !sent {
				continue
			}
			for _, v := range raw {
				if id, _ := strconv.ParseInt(v, 10, 64); id > 0 && !slices.Contains(ids, id) {
					ids = append(ids, id)
				}
			}
		} else {
			raw, sent := form["tax_input["+tx.Name+"]"]
			if !sent {
				continue
			}
			ids = s.postTermIDsByNames(ctx, p, tx.Name, strings.Split(strings.Join(raw, ","), ","))
		}
		if add {
			if len(ids) == 0 {
				continue
			}
			terms, _ := s.store.TermsForPosts(ctx, []int64{p.ID}, tx.Name)
			have := termIDs(terms[p.ID])
			for _, id := range ids {
				if !slices.Contains(have, id) {
					have = append(have, id)
				}
			}
			ids = have
		}
		_ = s.store.SetPostTerms(ctx, p.ID, tx.Name, ids)
	}
}

// acfgoTaxInline is a taxonomy in the hidden values of a list row that Quick Edit reads
// (get_inline_data()): term ids, or the names of a flat taxonomy.
type acfgoTaxInline struct {
	Tax, Value   string
	Hierarchical bool
}

// acfgoTaxRow fills a list row's taxonomy columns and Quick Edit values.
func acfgoTaxRow(r *postRow, typ string, taxes []*acfgoTaxonomyDef, terms []*store.Term, hidden map[string]bool) {
	for _, tx := range taxes {
		var own []*store.Term
		for _, t := range terms {
			if t.Taxonomy == tx.Name {
				own = append(own, t)
			}
		}
		if tx.ShowAdminColumn {
			param := tx.Name
			switch tx.Name {
			case "category":
				param = "category_name"
			case "post_tag":
				param = "tag"
			}
			base := "/wp-admin/edit?" + param + "="
			if typ != "post" {
				base = "/wp-admin/edit?post_type=" + url.QueryEscape(typ) + "&" + param + "="
			}
			r.TaxCols = append(r.TaxCols, taxColumn{ID: acfgoTaxColumnID(tx.Name), Label: tx.label("name"), Own: acfgoCoreTaxes[tx.Name] == nil, Terms: termLinksHTML(own, base),
				None: defaultStr(tx.Labels["no_terms"], "No terms"), Hidden: hidden[acfgoTaxColumnID(tx.Name)]})
		}
		if tx.ShowUI && tx.ShowInQuickEdit {
			in := acfgoTaxInline{Tax: tx.Name, Hierarchical: tx.Hierarchical}
			vals := make([]string, 0, len(own))
			for _, t := range own {
				if tx.Hierarchical {
					vals = append(vals, itoa64(t.ID))
				} else {
					vals = append(vals, t.Name)
				}
			}
			in.Value = strings.Join(vals, map[bool]string{true: ",", false: ", "}[tx.Hierarchical])
			r.Inline.Taxes = append(r.Inline.Taxes, in)
		}
	}
}

// taxColumn is one taxonomy cell of a list row.
type taxColumn struct {
	ID, Label, None string
	Own             bool // the label is a name somebody typed
	Terms           template.HTML
	Hidden          bool
}

// acfgoListFilter reads ?genre=jazz of a posts list (the links of the terms screen and of the columns).
func (s *Server) acfgoListFilter(c *gin.Context, typ string, q *store.PostQuery) {
	for _, tx := range acfgoTaxesFor(typ) {
		slug := c.Query(tx.Name)
		if slug == "" || acfgoCoreTaxes[tx.Name] != nil {
			continue
		}
		id := int64(-1)
		if t, err := s.store.TermBySlug(c.Request.Context(), tx.Name, slug); err == nil {
			id = t.ID
		}
		q.TermClauses = append(q.TermClauses, store.TermClause{IDs: []int64{id}})
	}
}

// acfgoRESTTaxObjects adds the Show in REST taxonomies to /wp/v2/taxonomies.
func (api *restAPI) acfgoRESTTaxObjects(home string, edit bool, all map[string]map[string]any) {
	acfgoRegistry.RLock()
	taxes := make([]*acfgoTaxonomyDef, 0, len(acfgoRegistry.taxes))
	types := make([]string, 0, len(acfgoRegistry.types))
	for _, tx := range acfgoRegistry.taxes {
		taxes = append(taxes, tx)
	}
	for name := range acfgoRegistry.types {
		types = append(types, name)
	}
	acfgoRegistry.RUnlock()
	sort.Strings(types)
	on := map[string][]string{}
	for _, typ := range append([]string{"post", "page"}, types...) {
		for _, tx := range acfgoTaxesFor(typ) {
			on[tx.Name] = append(on[tx.Name], typ)
		}
	}
	// A custom type may use Categories and Tags too: the editor shows their panels by this list.
	for name := range acfgoCoreTaxes {
		if o := all[name]; o != nil && len(on[name]) > 0 {
			o["types"] = append(slices.Clone(o["types"].([]string)), on[name]...)
		}
	}
	for _, tx := range taxes {
		if all[tx.Name] != nil || !api.acfgoRESTTaxServed(tx) {
			continue
		}
		name, singular := tx.label("name"), tx.label("singular_name")
		types := on[tx.Name]
		if types == nil {
			types = []string{}
		}
		o := map[string]any{"name": name, "slug": tx.Name, "description": "", "types": types, "hierarchical": tx.Hierarchical,
			"rest_base": tx.RestBase, "rest_namespace": "wp/v2",
			"_links": map[string]any{"collection": []map[string]string{{"href": home + "/wp-json/wp/v2/taxonomies"}},
				"wp:items": []map[string]string{{"href": home + "/wp-json/wp/v2/" + tx.RestBase}}}}
		if edit {
			o["show_cloud"] = tx.Public
			o["visibility"] = map[string]bool{"public": tx.Public, "publicly_queryable": tx.Public, "show_admin_column": tx.ShowAdminColumn,
				"show_in_nav_menus": tx.Public, "show_in_quick_edit": tx.ShowInQuickEdit, "show_ui": tx.ShowUI}
			o["capabilities"] = map[string]string{"manage_terms": "manage_categories", "edit_terms": "manage_categories", "delete_terms": "manage_categories", "assign_terms": "edit_posts"}
			labels := map[string]string{}
			for k, v := range acfgoGenerateLabels(true, singular, name) {
				labels[k] = acfgoStr(v)
			}
			for k, v := range tx.Labels {
				if v != "" {
					labels[k] = v
				}
			}
			labels["name_admin_bar"], labels["most_used"] = singular, "Most Used"
			o["labels"] = labels
		}
		all[tx.Name] = o
	}
}
