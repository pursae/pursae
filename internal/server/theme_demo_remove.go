package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"wpgo/internal/store"
)

// Remove Demo Content. What the site's owner made of the demo is theirs: a page, product, image, menu …
// that was changed after the import stays (without the demo marks), and so does everything it needs. The
// rest of the pages, posts and products goes to the trash, like any other deleted content. A setting gets
// its previous value back only while it still has the value the demo gave it.
//
// "Changed" compares each item with the fingerprint the import stored in its record (demoRecord.Sums).
// Imports of 0.8.9 and earlier have no fingerprints: there an item counts as changed when it has a
// revision or was written after the import.

// demoKept is one page, post, product … that Remove Demo Content left on the site.
type demoKept struct {
	ID          int64
	Type, Title string
}

// demoRemoval says what Remove Demo Content did.
type demoRemoval struct {
	Trashed  int        // pages, posts and products in the trash
	Kept     []demoKept // changed since the import, still on the site
	Other    int        // images, categories, menus, widgets and coupons that are changed or in use
	Settings []string   // labels of the settings that were changed since and stay
}

var demoGalleryRe = regexp.MustCompile(`\[gallery[^\]]*\bids=["']?([0-9, ]+)`)

// demoSum is the fingerprint of an imported item.
func demoSum(parts ...any) string {
	b, _ := json.Marshal(parts)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:10])
}

// demoSame reports whether two setting values are the same once stored as JSON.
func demoSame(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// demoFirstOf selects what the import of demo $1 created: the first item of each demo ref. Copies carry
// the marks too (a Multi Language translation copies the custom fields, a duplicated product its meta)
// and are the user's own content.
func demoFirstOf(table, kind string) string {
	same := ""
	if kind != "" {
		same = `o.` + kind + ` = x.` + kind + ` AND `
	}
	return `SELECT id FROM ` + table + ` x WHERE meta->>'` + demoMetaKey + `' = $1 AND NOT EXISTS (SELECT 1 FROM ` + table + ` o
		WHERE ` + same + `o.meta->>'` + demoMetaKey + `' = $1 AND o.meta->>'` + demoMetaRef + `' = x.meta->>'` + demoMetaRef + `'
		AND o.id < x.id) ORDER BY id DESC`
}

func (s *Server) demoIDs(ctx context.Context, q string, args ...any) ([]int64, error) {
	rows, err := s.store.Pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func demoSumKey(kind string, id int64) string { return kind + ":" + strconv.FormatInt(id, 10) }

func demoMoney(v *float64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatFloat(*v, 'f', 4, 64)
}

// demoSums fingerprints everything the import of slug created. Numbers visitors change (stock, sales,
// ratings, comments) are left out.
func (s *Server) demoSums(ctx context.Context, slug string, rec *demoRecord) (map[string]string, error) {
	out := map[string]string{}
	posts, err := s.demoIDs(ctx, demoFirstOf("posts", "type"), slug)
	if err != nil {
		return nil, err
	}
	for _, id := range posts {
		p, err := s.store.GetPost(ctx, id)
		if err != nil {
			return nil, err
		}
		parts := []any{p.Title, p.Content, p.Excerpt, p.Slug, p.Status, p.FeaturedMediaID, p.Format, fmt.Sprint(defaultAny(p.Meta["_wp_page_template"], ""))}
		if p.Type == "product" || p.Type == "product_variation" {
			if g, err := s.gooGetProduct(ctx, id); err == nil {
				parts = append(parts, g.Type, g.SKU, demoMoney(g.RegularPrice), demoMoney(g.SalePrice), g.SaleFrom, g.SaleTo, g.TaxStatus, g.TaxClass,
					g.ManageStock, g.Backorders, g.Weight, g.Length, g.Width, g.Height, g.Virtual, g.Downloadable, g.Downloads, g.PurchaseNote,
					g.Attributes, g.VariationAttrs, g.GalleryIDs, g.ImageID, g.Featured, g.CatalogVisibility, g.Description, g.ProductURL, g.ButtonText)
			}
		}
		out[demoSumKey("post", id)] = demoSum(parts...)
	}
	media, err := s.demoIDs(ctx, demoFirstOf("media", ""), slug)
	if err != nil {
		return nil, err
	}
	for _, id := range media {
		a, err := s.store.GetAttachment(ctx, id)
		if err != nil {
			return nil, err
		}
		out[demoSumKey("media", id)] = demoSum(a.Title, a.Alt, a.Caption, a.Description, a.FilePath)
	}
	terms, err := s.demoIDs(ctx, demoFirstOf("terms", "taxonomy"), slug)
	if err != nil {
		return nil, err
	}
	for _, id := range terms {
		tm, err := s.store.GetTerm(ctx, id)
		if err != nil {
			return nil, err
		}
		out[demoSumKey("term", id)] = demoSum(tm.Name, tm.Slug, tm.Description)
	}
	for _, id := range rec.Menus {
		items, err := s.store.MenuItems(ctx, id)
		if err != nil {
			return nil, err
		}
		parts := make([]any, 0, len(items))
		for _, it := range items {
			parts = append(parts, []any{it.ID, it.ParentID, it.TargetID, it.Kind, it.Object, it.URL, it.Label, it.Target, it.Classes, it.Order})
		}
		out[demoSumKey("menu", id)] = demoSum(parts...)
	}
	for _, id := range rec.Widgets {
		if w, err := s.store.GetAdminWidget(ctx, id); err == nil {
			out[demoSumKey("widget", id)] = demoSum(w.Type, w.Settings)
		}
	}
	if err := s.demoShippingSums(ctx, slug, out); err != nil {
		return nil, err
	}
	rows, err := s.store.Pool.Query(ctx, `SELECT id, code, description, discount_type, amount::float8, free_shipping, minimum_amount::float8, usage_limit
		FROM goo_coupons WHERE meta->>'`+demoMetaKey+`' = $1`, slug)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var code, desc, typ string
		var amount float64
		var free bool
		var minimum *float64
		var limit *int
		if err := rows.Scan(&id, &code, &desc, &typ, &amount, &free, &minimum, &limit); err != nil {
			return nil, err
		}
		out[demoSumKey("coupon", id)] = demoSum(code, desc, typ, demoMoney(&amount), free, demoMoney(minimum), limit)
	}
	return out, rows.Err()
}

func (s *Server) demoShippingSums(ctx context.Context, slug string, out map[string]string) error {
	rows, err := s.store.Pool.Query(ctx, `SELECT instance_id, zone_id, method_id, enabled, settings FROM goo_shipping_methods WHERE settings->>'`+demoMetaKey+`' = $1`, slug)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, zone int64
		var method string
		var on bool
		var raw []byte
		if err := rows.Scan(&id, &zone, &method, &on, &raw); err != nil {
			return err
		}
		var st map[string]any
		_ = json.Unmarshal(raw, &st)
		out[demoSumKey("shipping", id)] = demoSum(zone, method, on, st)
	}
	return rows.Err()
}

// demoChanges answers whether an imported item was changed after the import.
type demoChanges struct {
	was, now map[string]string
	late     map[string]bool // imports without fingerprints: items written after the import
}

func (d *demoChanges) changed(kind string, id int64) bool {
	k := demoSumKey(kind, id)
	if d.was != nil {
		w, ok := d.was[k]
		return ok && w != d.now[k]
	}
	return d.late[k]
}

func (s *Server) demoChanges(ctx context.Context, slug string, rec *demoRecord) (*demoChanges, error) {
	d := &demoChanges{late: map[string]bool{}}
	if rec.Sums != nil {
		now, err := s.demoSums(ctx, slug, rec)
		d.was, d.now = rec.Sums, now
		return d, err
	}
	at, perr := time.Parse(time.RFC3339, rec.ImportedAt)
	if perr != nil { // the import never finished: count from the last item it wrote
		var last *time.Time
		if err := s.store.Pool.QueryRow(ctx, `SELECT max(created_at) FROM posts WHERE meta->>$2 = $1`, slug, demoMetaKey).Scan(&last); err != nil {
			return nil, err
		}
		if last != nil {
			at = *last
		}
	}
	at = at.Add(2 * time.Minute)
	for kind, q := range map[string]string{
		"post": `SELECT p.id FROM posts p WHERE p.meta->>'` + demoMetaKey + `' = $1
			AND (p.updated_at > $2 OR EXISTS (SELECT 1 FROM post_revisions r WHERE r.post_id = p.id))`,
		"media": `SELECT id FROM media WHERE meta->>'` + demoMetaKey + `' = $1 AND updated_at > $2`,
	} {
		ids, err := s.demoIDs(ctx, q, slug, at)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			d.late[demoSumKey(kind, id)] = true
		}
	}
	menus, err := s.demoIDs(ctx, `SELECT DISTINCT menu_id FROM menu_items WHERE menu_id = ANY($1) AND updated_at > $2`, rec.Menus, at)
	if err != nil {
		return nil, err
	}
	widgets, err := s.demoIDs(ctx, `SELECT id FROM widgets WHERE id = ANY($1) AND updated_at > $2`, rec.Widgets, at)
	if err != nil {
		return nil, err
	}
	for _, id := range menus {
		d.late[demoSumKey("menu", id)] = true
	}
	for _, id := range widgets {
		d.late[demoSumKey("widget", id)] = true
	}
	return d, nil
}

// demoUnmark makes an imported item the site's own: a later import or removal does not touch it.
func (s *Server) demoUnmark(ctx context.Context, table string, id int64) error {
	var err error
	switch table {
	case "posts":
		_, err = s.store.Pool.Exec(ctx, `UPDATE posts SET meta = meta - '`+demoMetaKey+`' - '`+demoMetaRef+`' WHERE id = $1`, id)
	case "media":
		_, err = s.store.Pool.Exec(ctx, `UPDATE media SET meta = meta - '`+demoMetaKey+`' - '`+demoMetaRef+`' WHERE id = $1`, id)
	case "terms":
		_, err = s.store.Pool.Exec(ctx, `UPDATE terms SET meta = meta - '`+demoMetaKey+`' - '`+demoMetaRef+`' WHERE id = $1`, id)
	default:
		err = fmt.Errorf("demo: no imported items in %q", table)
	}
	return err
}

// removeThemeDemo removes the demo content of slug, the demo's key: the theme slug, or <theme>-<set>
// for a bundled set.
func (s *Server) removeThemeDemo(ctx context.Context, slug string) error {
	_, err := s.removeDemo(ctx, slug)
	return err
}

func (s *Server) removeDemo(ctx context.Context, slug string) (*demoRemoval, error) {
	ctx, cancel := context.WithTimeout(ctx, demoTimeLimit)
	defer cancel()
	res := &demoRemoval{}
	rec := s.demoRecord(slug)
	if rec == nil {
		rec = &demoRecord{}
	}
	d, err := s.demoChanges(ctx, slug, rec)
	if err != nil {
		return nil, err
	}

	for _, id := range rec.Trashed { // the install samples it put in the trash, back as they were
		_, _ = s.store.Pool.Exec(ctx, `UPDATE posts SET status = coalesce(trashed_status, 'publish'), trashed_status = NULL, deleted_at = NULL
			WHERE id = $1 AND status = 'trash'`, id)
	}
	if err := s.demoRemoveMenus(ctx, rec, d, res); err != nil {
		return nil, err
	}
	s.gooRemoveDemo(ctx, slug, rec, d, res) // Pursae Commerce: coupons, shipping methods, reviews (goo_demo.go)
	s.forumRemoveDemo(ctx, slug, d, res)    // Pursae Forum: demo forum posts, then demo members (forum_demo.go)
	kept, err := s.demoTrashPosts(ctx, slug, d, res)
	if err != nil {
		return nil, err
	}
	// The settings before the images: a logo the demo set is out of use then.
	if err := s.demoRestoreSettings(ctx, slug, rec, kept, res); err != nil {
		return nil, err
	}
	if err := s.demoRemoveMedia(ctx, slug, d, res); err != nil {
		return nil, err
	}
	if err := s.demoRemoveTerms(ctx, slug, d, res); err != nil {
		return nil, err
	}
	if err := s.settings.Set(ctx, map[string]any{demoRecordKey(slug): nil}); err != nil {
		return nil, err
	}
	s.seogoLinkForget()
	s.purgeAll(ctx)
	return res, nil
}

// demoRemoveMenus removes the menus and widgets of the import, gives the menu locations back and moves the
// widgets it had put aside to their areas again.
func (s *Server) demoRemoveMenus(ctx context.Context, rec *demoRecord, d *demoChanges, res *demoRemoval) error {
	at := map[string]int64{} // location -> the menu assigned now
	for l := range rec.Locations {
		at[l], _ = s.store.MenuAtLocation(ctx, l)
	}
	gone := map[int64]bool{0: true}
	for _, id := range rec.Menus {
		if d.changed("menu", id) {
			res.Other++
			continue
		}
		if err := s.store.DeleteMenu(ctx, id); err != nil {
			return err
		}
		gone[id] = true
	}
	if len(rec.Locations) > 0 {
		menus, _ := s.store.Menus(ctx)
		exists := map[int64]bool{}
		for _, m := range menus {
			exists[m.ID] = true
		}
		locs := map[string]int64{}
		for l, id := range rec.Locations {
			if id > 0 && exists[id] && gone[at[l]] { // a menu assigned since stays
				locs[l] = id
			}
		}
		if len(locs) > 0 {
			if err := s.store.SetMenuLocations(ctx, locs); err != nil {
				return err
			}
		}
	}
	for _, id := range rec.Widgets {
		if d.changed("widget", id) {
			res.Other++
			continue
		}
		if err := s.store.DeleteWidget(ctx, id); err != nil {
			return err
		}
	}
	for key, area := range rec.Moved {
		id, _ := strconv.ParseInt(key, 10, 64)
		if w, err := s.store.GetAdminWidget(ctx, id); err == nil && w.AreaSlug == "" {
			if err := s.store.MoveWidget(ctx, id, &area); err != nil {
				return err
			}
		}
	}
	return nil
}

// demoTrashPosts puts the untouched pages, posts and products in the trash and returns the ids of those
// that stay. A product stays with its variations.
func (s *Server) demoTrashPosts(ctx context.Context, slug string, d *demoChanges, res *demoRemoval) (map[int64]bool, error) {
	ids, err := s.demoIDs(ctx, demoFirstOf("posts", "type"), slug)
	if err != nil {
		return nil, err
	}
	posts := make([]*store.Post, 0, len(ids))
	kept := map[int64]bool{}
	for _, id := range ids {
		p, err := s.store.GetPost(ctx, id)
		if err != nil {
			return nil, err
		}
		posts = append(posts, p)
		if p.Status != "trash" && d.changed("post", id) {
			kept[id] = true
			if p.Type == "product_variation" {
				kept[p.ParentID] = true
			}
		}
	}
	parent := map[int64]int64{} // the pages that go -> their parent
	for _, p := range posts {
		if p.Type == "product_variation" && kept[p.ParentID] {
			kept[p.ID] = true
		}
		if !kept[p.ID] {
			parent[p.ID] = p.ParentID
		}
	}
	for i := len(posts) - 1; i >= 0; i-- { // in the order they were imported
		p := posts[i]
		if kept[p.ID] {
			if p.Type != "product_variation" {
				res.Kept = append(res.Kept, demoKept{ID: p.ID, Type: p.Type, Title: p.Title})
			}
		} else {
			if err := s.store.TrashPost(ctx, p.ID); err != nil {
				return nil, err
			}
			if p.Type != "product_variation" {
				res.Trashed++
			}
		}
		if err := s.demoUnmark(ctx, "posts", p.ID); err != nil {
			return nil, err
		}
	}
	// A page that stays moves up when its parent went, as if the parent had been deleted.
	children, err := s.demoIDs(ctx, `SELECT c.id FROM posts c JOIN posts p ON p.id = c.parent_id
		WHERE c.type = 'page' AND c.status <> 'trash' AND p.type = 'page' AND p.status = 'trash'`)
	if err != nil {
		return nil, err
	}
	for _, id := range children {
		c, err := s.store.GetPost(ctx, id)
		if err != nil {
			continue
		}
		up, ours := c.ParentID, false
		for n := 0; n < 50; n++ {
			next, ok := parent[up]
			if !ok {
				break
			}
			up, ours = next, true
		}
		if ours {
			if _, err := s.store.Pool.Exec(ctx, `UPDATE posts SET parent_id = nullif($2::bigint, 0) WHERE id = $1`, id, up); err != nil {
				return nil, err
			}
		}
	}
	return kept, nil
}

// demoRestoreSettings gives the options, the reading settings and the theme's Customizer values the import
// changed their previous values back, unless they were changed again since.
func (s *Server) demoRestoreSettings(ctx context.Context, slug string, rec *demoRecord, kept map[int64]bool, res *demoRemoval) error {
	set := rec.Set
	if len(set) == 0 { // an import of 0.8.9 or earlier: what the theme's demo sets today
		set = map[string]any{}
		if src := s.demoSourceOf(slug, defaultStr(rec.Theme, slug)); src != nil {
			for k, v := range src.Options {
				set[k] = v
			}
		}
	}
	values := map[string]any{}
	reading := map[string]bool{"show_on_front": true, "page_on_front": true, "page_for_posts": true}
	labels := map[string]string{"blogname": "Site Title", "blogdescription": "Tagline", "posts_per_page": "Blog pages show at most", "date_format": "Date Format"}
	for _, k := range []string{"blogname", "blogdescription", "posts_per_page", "date_format"} {
		prev, ok := rec.Options[k]
		if !ok {
			continue
		}
		cur := s.settings.Get(k)
		if v, known := set[k]; known && !demoSame(cur, v) {
			if !demoSame(cur, prev) {
				res.Settings = append(res.Settings, labels[k])
			}
			continue
		}
		values[k] = prev
	}
	for k, v := range rec.Options {
		if _, done := labels[k]; !done && !reading[k] {
			values[k] = v
		}
	}
	// Settings › Reading as one: the front page stays when it is a page of the owner's, or a demo page
	// the owner has made theirs.
	if _, ok := rec.Options["show_on_front"]; ok {
		onSite := func(id int64) bool {
			p, err := s.store.GetPost(ctx, id)
			return id > 0 && err == nil && p.Status == "publish"
		}
		front, blog := int64(s.settings.Int("page_on_front")), int64(s.settings.Int("page_for_posts"))
		show := s.settings.String("show_on_front")
		switched := set["show_on_front"] != nil && !demoSame(show, set["show_on_front"])
		if switched || (show == "page" && onSite(front) && !demoSame(front, rec.Options["page_on_front"])) {
			res.Settings = append(res.Settings, "Your homepage displays")
			if !onSite(blog) {
				values["page_for_posts"] = 0
			}
		} else {
			num := func(k string) int64 {
				n, _ := strconv.ParseInt(fmt.Sprint(rec.Options[k]), 10, 64)
				if f, ok := rec.Options[k].(float64); ok {
					n = int64(f)
				}
				if !onSite(n) {
					n = 0
				}
				return n
			}
			f, b := num("page_on_front"), num("page_for_posts")
			values["show_on_front"], values["page_on_front"], values["page_for_posts"] = rec.Options["show_on_front"], f, b
			if f == 0 && b == 0 {
				values["show_on_front"] = "posts"
			}
			if onSite(blog) && kept[blog] {
				values["page_for_posts"] = blog
			}
		}
	}
	if len(rec.Mods) > 0 || len(rec.UnsetMods) > 0 {
		theme := defaultStr(rec.Theme, slug)
		mods := map[string]any{}
		if m, ok := s.settings.Get("theme_mods_" + theme).(map[string]any); ok {
			for k, v := range m {
				mods[k] = v
			}
		}
		own := false
		mine := func(k string) bool { // changed since the import
			if rec.SetMods != nil {
				return !demoSame(mods[k], rec.SetMods[k])
			}
			if k != "custom_logo" {
				return false
			}
			id, _ := strconv.ParseInt(fmt.Sprint(mods[k]), 10, 64)
			if f, ok := mods[k].(float64); ok {
				id = int64(f)
			}
			a, err := s.store.GetAttachment(ctx, id)
			return err == nil && a.Meta[demoMetaKey] == nil
		}
		for k, v := range rec.Mods {
			if mine(k) {
				own = own || !demoSame(mods[k], v)
				continue
			}
			mods[k] = v
		}
		for _, k := range rec.UnsetMods {
			if mine(k) {
				_, has := mods[k]
				own = own || has
				continue
			}
			delete(mods, k)
		}
		if own {
			res.Settings = append(res.Settings, "Customizer")
		}
		values["theme_mods_"+theme] = mods
	}
	if len(values) == 0 {
		return nil
	}
	return s.settings.Set(ctx, values)
}

// demoSourceOf is the demo of theme (or of its set) whose key is slug, nil when it cannot be read.
func (s *Server) demoSourceOf(slug, theme string) *themeDemo {
	t := themeBySlug(theme)
	if t == nil {
		return nil
	}
	for i := range t.Demos {
		if t.Demos[i].demoKey(t) == slug {
			if src, err := s.bundledDemoSource(t, &t.Demos[i]); err == nil {
				return src.Demo
			}
			return nil
		}
	}
	d, _ := themeDemoOf(t)
	return d
}

// demoRemoveMedia deletes the untouched demo images nothing on the site shows any more. Images have no
// trash, so whatever the owner's content still needs stays.
func (s *Server) demoRemoveMedia(ctx context.Context, slug string, d *demoChanges, res *demoRemoval) error {
	media, err := s.demoIDs(ctx, demoFirstOf("media", ""), slug)
	if err != nil || len(media) == 0 {
		return err
	}
	used, err := s.demoUsedMediaIDs(ctx)
	if err != nil {
		return err
	}
	for _, id := range media {
		a, err := s.store.GetAttachment(ctx, id)
		if err != nil {
			return err
		}
		keep := used[id] || d.changed("media", id)
		if !keep {
			if keep, err = s.demoMediaShown(ctx, slug, a); err != nil {
				return err
			}
		}
		if keep {
			res.Other++
			if err := s.demoUnmark(ctx, "media", id); err != nil {
				return err
			}
			continue
		}
		s.deleteAttachmentFiles(a)
		if err := s.store.DeleteAttachment(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// demoMediaShown looks for the file (in any size) in content, builder pages, widgets, terms and settings.
func (s *Server) demoMediaShown(ctx context.Context, slug string, a *store.Attachment) (bool, error) {
	if a.FilePath == "" {
		return false, nil
	}
	file := strings.TrimSuffix(a.FilePath, path.Ext(a.FilePath))
	var shown bool
	err := s.store.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM posts WHERE status NOT IN ('trash', 'auto-draft') AND (strpos(content, $1) > 0 OR strpos(excerpt, $1) > 0 OR strpos(meta::text, $1) > 0))
		OR EXISTS (SELECT 1 FROM web_builder_docs b JOIN posts p ON p.id = b.post_id WHERE p.status <> 'trash' AND strpos(b.doc::text, $1) > 0)
		OR EXISTS (SELECT 1 FROM web_builder_drafts b JOIN posts p ON p.id = b.post_id WHERE p.status <> 'trash' AND strpos(b.doc::text, $1) > 0)
		OR EXISTS (SELECT 1 FROM widgets WHERE strpos(settings::text, $1) > 0)
		OR EXISTS (SELECT 1 FROM terms WHERE strpos(description, $1) > 0 OR strpos(meta::text, $1) > 0)
		OR EXISTS (SELECT 1 FROM settings WHERE key <> $2 AND strpos(value::text, $1) > 0)`, file, demoRecordKey(slug)).Scan(&shown)
	return shown, err
}

// demoUsedMediaIDs collects the attachments used by their id: featured images, product galleries, gallery
// shortcodes, custom fields, term images, the site icon and logos.
func (s *Server) demoUsedMediaIDs(ctx context.Context) (map[int64]bool, error) {
	used := map[int64]bool{}
	var note func(v any)
	note = func(v any) {
		switch v := v.(type) {
		case float64:
			used[int64(v)] = true
		case string:
			for _, f := range strings.Split(v, ",") {
				if n, err := strconv.ParseInt(strings.TrimSpace(f), 10, 64); err == nil {
					used[n] = true
				}
			}
		case []any:
			for _, e := range v {
				note(e)
			}
		case map[string]any:
			for k, e := range v {
				if !strings.HasPrefix(k, "_") {
					note(e)
				}
			}
		}
	}
	ids, err := s.demoIDs(ctx, `SELECT featured_media_id FROM posts WHERE featured_media_id IS NOT NULL AND status <> 'trash'
		UNION SELECT g.image_id FROM goo_products g JOIN posts p ON p.id = g.post_id WHERE g.image_id > 0 AND p.status <> 'trash'`)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		used[id] = true
	}
	galleries, err := s.store.Pool.Query(ctx, `SELECT g.gallery_ids FROM goo_products g JOIN posts p ON p.id = g.post_id
		WHERE p.status <> 'trash' AND cardinality(g.gallery_ids) > 0`)
	if err != nil {
		return nil, err
	}
	defer galleries.Close()
	for galleries.Next() {
		var list []int64
		if err := galleries.Scan(&list); err != nil {
			return nil, err
		}
		for _, id := range list {
			used[id] = true
		}
	}
	if err := galleries.Err(); err != nil {
		return nil, err
	}
	galleries.Close()
	rows, err := s.store.Pool.Query(ctx, `SELECT meta::text, CASE WHEN strpos(content, '[gallery') > 0 THEN content ELSE '' END FROM posts
		WHERE status NOT IN ('trash', 'auto-draft') AND (meta::text <> '{}' OR strpos(content, '[gallery') > 0)
		UNION ALL SELECT meta::text, '' FROM terms WHERE meta::text <> '{}'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var meta, content string
		if err := rows.Scan(&meta, &content); err != nil {
			return nil, err
		}
		var m map[string]any
		if json.Unmarshal([]byte(meta), &m) == nil {
			note(m)
		}
		for _, g := range demoGalleryRe.FindAllStringSubmatch(content, -1) {
			note(g[1])
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, k := range []string{"site_icon", "site_logo"} {
		note(fmt.Sprint(s.settings.Get(k)))
	}
	for _, t := range s.installedThemes() {
		note(fmt.Sprint(s.themeMods(t.Slug)["custom_logo"]))
	}
	return used, nil
}

// demoRemoveTerms deletes the categories and tags of the demo that nothing on the site is in.
func (s *Server) demoRemoveTerms(ctx context.Context, slug string, d *demoChanges, res *demoRemoval) error {
	terms, err := s.demoIDs(ctx, demoFirstOf("terms", "taxonomy"), slug)
	if err != nil {
		return err
	}
	def := int64(s.settings.Int("default_category"))
	keep := map[int64]bool{}
	for _, id := range terms {
		var used bool
		if err := s.store.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM post_terms pt JOIN posts p ON p.id = pt.post_id
			WHERE pt.term_id = $1 AND p.status NOT IN ('trash', 'auto-draft'))`, id).Scan(&used); err != nil {
			return err
		}
		if used || id == def || d.changed("term", id) {
			for up, n := id, 0; up > 0 && n < 50; n++ { // with the categories above it
				keep[up] = true
				tm, err := s.store.GetTerm(ctx, up)
				if err != nil {
					break
				}
				up = tm.ParentID
			}
		}
	}
	for _, id := range terms {
		if keep[id] {
			if id != def {
				res.Other++
			}
			if err := s.demoUnmark(ctx, "terms", id); err != nil {
				return err
			}
			continue
		}
		if tm, err := s.store.GetTerm(ctx, id); err == nil {
			if err := s.store.DeleteTerm(ctx, tm, def); err != nil {
				return err
			}
		}
	}
	_ = s.store.RecountTerms(ctx, []int64{def})
	return nil
}
