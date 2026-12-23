package server

import (
	"context"
	"html"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"wpgo/internal/store"
)

// What people type (titles, names, sizes, menu labels) is never translated, although a language pack
// may have the same word ("Home", "M", "Events"). The pack of this test has a translation for every
// name it gives, so a screen that translates one shows "XLATED".
var userTextNames = []string{"Qpage", "Qpost", "Qcat", "Qtag", "Qmenu", "Qmenuitem", "Qproduct", "Qprodcat", "Qprodtag", "Qattr", "Qvalue", "Qownattr", "Qownvalue", "M", "Quser", "Qcommenter", "Qcomment",
	"Qforum", "Qtopic", "Qfile", "Qzone", "Qclass", "Qcity", "Qfirst", "Qlast", "Qsite", "Qtagline", "Qcoupon", "Qrate", "Qfirst Qlast", "Qproduct - M, Qownvalue"}

func userTextSetup(t *testing.T) (base string, c *http.Client, srv *Server) {
	base, c, srv = gooSite(t)
	ctx := context.Background()
	_, body, _ := get(t, c, base+"/wp-admin/plugin-install?tab=pursae")
	for _, m := range regexp.MustCompile(`href="(/wp-admin/plugins\?action=activate&amp;plugin=([a-z0-9_-]+)[^"]*)"`).FindAllStringSubmatch(body, -1) {
		switch m[2] {
		case "maintenance-go", "adminsecgo", "wp2p", "headlessgo", "gocdn", "gooike":
			continue
		}
		get(t, c, base+html.UnescapeString(m[1]))
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := srv.store.Pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	term := func(tax, name string, parent int64) int64 {
		t.Helper()
		tm := &store.Term{Taxonomy: tax, Name: name, Slug: strings.ToLower(name), ParentID: parent}
		if err := srv.store.InsertTerm(ctx, tm); err != nil {
			t.Fatal(err)
		}
		return tm.ID
	}
	post := func(typ, title string) int64 {
		t.Helper()
		p := &store.Post{Type: typ, Title: title, Slug: strings.ToLower(title), Status: "publish", AuthorID: 1, Content: "<!-- wp:paragraph --><p>Text</p><!-- /wp:paragraph -->"}
		if err := srv.store.InsertPost(ctx, p); err != nil {
			t.Fatal(err)
		}
		return p.ID
	}
	setTerms := func(id int64, tax string, terms ...int64) {
		t.Helper()
		if err := srv.store.SetPostTerms(ctx, id, tax, terms); err != nil {
			t.Fatal(err)
		}
	}
	cat, tag := term("category", "Qcat", 0), term("post_tag", "Qtag", 0)
	page, pid := post("page", "Qpage"), post("post", "Qpost")
	setTerms(pid, "category", cat)
	setTerms(pid, "post_tag", tag)
	exec(`INSERT INTO comments (post_id, author_name, author_email, content, status) VALUES ($1, 'Qcommenter', 'q@example.test', 'Qcomment', 'approved')`, pid)
	exec(`UPDATE users SET display_name = 'Quser' WHERE id = 1`)
	if err := srv.settings.Set(ctx, map[string]any{"blogname": "Qsite", "blogdescription": "Qtagline", "show_on_front": "page", "page_on_front": page, "page_for_posts": post("page", "Qpage")}); err != nil {
		t.Fatal(err)
	}
	// The shop: a variable product with a shared and an own attribute, a zone, a class, a coupon, an order.
	attr := &gooAttribute{Name: "Qattr", Slug: "qattr"}
	if err := srv.gooSaveAttribute(ctx, attr); err != nil {
		t.Fatal(err)
	}
	term("pa_qattr", "Qvalue", 0)
	term("pa_qattr", "M", 0)
	pc, pt := term("product_cat", "Qprodcat", 0), term("product_tag", "Qprodtag", 0)
	prod := gooNewProduct(gooTypeVariable)
	prod.Name = "Qproduct"
	prod.Attributes = []gooProductAttr{{ID: attr.ID, Name: "Qattr", Taxonomy: "pa_qattr", Options: []string{"qvalue", "m"}, Visible: true, Variation: true},
		{Name: "Qownattr", Options: []string{"Qownvalue", "M"}, Visible: true, Variation: true}}
	if err := srv.gooSaveProduct(ctx, prod, 1); err != nil {
		t.Fatal(err)
	}
	setTerms(prod.ID, "product_cat", pc)
	setTerms(prod.ID, "product_tag", pt)
	v := gooNewProduct(gooTypeVariation)
	v.ParentID, v.RegularPrice = prod.ID, gooFloatPtr(10)
	v.VariationAttrs = map[string]string{"pa_qattr": "m", "qownattr": "Qownvalue"}
	if err := srv.gooSaveProduct(ctx, v, 1); err != nil {
		t.Fatal(err)
	}
	z := &gooZone{Name: "Qzone", Locations: []gooZoneLocation{{Code: "US", Type: "country"}}}
	if err := srv.gooSaveZone(ctx, z); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.gooAddMethod(ctx, z.ID, "flat_rate", map[string]any{"cost": "5", "title": "Qrate"}); err != nil {
		t.Fatal(err)
	}
	term("product_shipping_class", "Qclass", 0)
	if err := srv.gooSaveCoupon(ctx, &gooCoupon{Code: "Qcoupon", Status: "publish", DiscountType: "percent", Amount: 5}); err != nil {
		t.Fatal(err)
	}
	forum, err := srv.forumSaveForum(ctx, forumForumInput{Title: "Qforum", Kind: "forum"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srv.forumCreateTopic(ctx, forumNewTopic{ForumID: forum, AuthorID: 1, Title: "Qtopic", Content: "Text", Tags: "Qtag"}); err != nil {
		t.Fatal(err)
	}
	menu, err := srv.store.CreateMenu(ctx, "Qmenu")
	if err != nil {
		t.Fatal(err)
	}
	for i, it := range []*store.EditItem{{Kind: "custom", URL: "/x", Label: "Qmenuitem"}, {Kind: "post_type", Object: "page", TargetID: page}, {Kind: "taxonomy", Object: "category", TargetID: cat}} {
		it.MenuID, it.Order = menu, i+1
		if err := srv.store.AddMenuItem(ctx, it); err != nil {
			t.Fatal(err)
		}
	}
	if err := srv.store.SetMenuLocations(ctx, map[string]int64{"primary": menu}); err != nil {
		t.Fatal(err)
	}
	_ = srv.gooSetOpts(ctx, map[string]any{"goo_test_settings": map[string]any{"enabled": "yes"}})

	entries := map[string]string{"": "Plural-Forms: nplurals=2; plural=(n > 1);\n"}
	for _, n := range userTextNames {
		entries[n] = "XLATED-" + n
	}
	if err := os.MkdirAll(filepath.Join(srv.lang.Dir, "plugins"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srv.lang.Dir, "admin-tr_TR.mo"), i18nMO(entries), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := srv.settings.Set(ctx, map[string]any{"WPLANG": "tr_TR"}); err != nil {
		t.Fatal(err)
	}
	srv.lang.Reset()
	return base, c, srv
}

var userTextHit = regexp.MustCompile(`(?s).{0,90}XLATED.{0,60}`)

func TestUserTextIsNotTranslated(t *testing.T) {
	base, c, _ := userTextSetup(t)
	found := map[string][]string{}
	check := func(where, body string) {
		for _, m := range userTextHit.FindAllString(body, -1) {
			m = strings.Join(strings.Fields(m), " ")
			if len(found[m]) < 2 {
				found[m] = append(found[m], where)
			}
		}
	}
	// The visitor's way through the shop.
	v := gooFrontClient()
	_, body, _ := get(t, v, base+"/product/qproduct/")
	check("product", body)
	form := url.Values{"add-to-cart": {gooHidden(t, body, "product_id")}, "product_id": {gooHidden(t, body, "product_id")}, "variation_id": {}, "quantity": {"1"}, "attribute_pa_qattr": {"m"}, "attribute_qownattr": {"Qownvalue"}}
	post(t, v, base+"/product/qproduct/", form)
	pages := []string{"/", "/shop/", "/cart/", "/checkout/", "/product-category/qprodcat/", "/product-tag/qprodtag/", "/category/qcat/", "/tag/qtag/", "/?s=Qpost", "/author/admin/", "/forums/"}
	siteLink := regexp.MustCompile(`href="` + regexp.QuoteMeta(base) + `(/[^"#?]*)"`)
	for i := 0; i < len(pages); i++ {
		p := pages[i]
		code, body, _ := get(t, v, base+p)
		if code != http.StatusOK {
			t.Errorf("%s answers %d", p, code)
		}
		if p == "/cart/" && !strings.Contains(body, "Qproduct") {
			t.Error("the cart is empty")
		}
		check(p, body)
		for _, m := range siteLink.FindAllStringSubmatch(body, -1) {
			if strings.HasSuffix(m[1], "/") && !strings.Contains(m[1], "feed") && !strings.HasPrefix(m[1], "/wp-") && !slices.Contains(pages, m[1]) && len(pages) < 80 {
				pages = append(pages, m[1])
			}
		}
		if p == "/checkout/" {
			f := gooFrontCheckoutForm(gooHidden(t, body, "woocommerce-process-checkout-nonce"))
			f.Set("billing_first_name", "Qfirst")
			f.Set("billing_last_name", "Qlast")
			f.Set("billing_city", "Qcity")
			res := gooFrontAjax(t, v, base, "checkout", f)
			if res["result"] != "success" {
				t.Fatalf("order: %v", res)
			}
			u, _ := url.Parse(gooStr(res["redirect"]))
			_, body, _ = get(t, v, base+u.RequestURI())
			check("order received", body)
		}
	}
	// Every admin screen the menu and the screens link to.
	seen := map[string]bool{"/wp-admin/": true}
	queue := []string{"/wp-admin/"}
	link := regexp.MustCompile(`href="(/wp-admin/[^"#]*)`)
	perPath := map[string]int{}
	for len(queue) > 0 && len(seen) < 900 {
		p := queue[0]
		queue = queue[1:]
		code, body, _ := get(t, c, base+p)
		if code != http.StatusOK || !strings.Contains(body, "<html") {
			continue
		}
		check(p, body)
		for _, m := range link.FindAllStringSubmatch(body, -1) {
			l := html.UnescapeString(m[1])
			u, err := url.Parse(l)
			if err != nil || seen[l] {
				continue
			}
			q := u.Query()
			if a := q.Get("action"); q.Has("_wpnonce") || q.Has("goo_do") || a != "" && a != "edit" || strings.Contains(l, "logout") || strings.Contains(l, "export") || strings.Contains(l, "download") || q.Has("orderby") || q.Has("paged") {
				continue
			}
			key := u.Path + "?" + q.Get("page") + q.Get("tab") + q.Get("section") + q.Get("post_type") + q.Get("taxonomy")
			if perPath[key]++; perPath[key] > 4 {
				continue
			}
			seen[l] = true
			queue = append(queue, l)
		}
	}
	t.Logf("%d pages, %d admin screens: %s", len(pages), len(seen), strings.Join(pages, " "))
	list := make([]string, 0, len(found))
	for m, where := range found {
		list = append(list, strings.Join(where, " , ")+"\n      "+m)
	}
	sort.Strings(list)
	for _, l := range list {
		t.Error(l)
	}
}
