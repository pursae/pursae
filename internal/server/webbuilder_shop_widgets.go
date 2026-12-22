package server

import (
	"slices"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"wpgo/internal/webbuilder"
	"wpgo/internal/wp"
)

// The product card, filter, account and wishlist widgets of the Web Builder (contract §11.16).

// ctxWBCard holds the card parts (webbuilder.ShopCardParts) of the products list being rendered.
const ctxWBCard = "wb.shop.card"

// wbWithCard renders fn with the cell's own card design; a cell without one keeps the store's card.
func wbWithCard(c *gin.Context, parts []string, fn func() string) string {
	var known []string
	for _, p := range parts {
		if slices.Contains(webbuilder.ShopCardParts, p) && !slices.Contains(known, p) {
			known = append(known, p)
		}
	}
	if len(known) == 0 {
		return fn()
	}
	c.Set(ctxWBCard, known)
	defer c.Set(ctxWBCard, []string(nil))
	return fn()
}

// wbLoopCard is one product of a list with its own card design: the chosen parts in their order.
func (s *Server) wbLoopCard(c *gin.Context, p *gooProduct, pos string, parts []string) string {
	link := gooEsc(s.gooPermalink(c.Request.Context(), p))
	name := s.pllUC(c, gooEsc(p.Name), 0)
	badge := ""
	if slices.Contains(parts, "badge") && s.gooOnSale(c, p) {
		badge = `<span class="onsale">Sale!</span>`
	}
	hasImage := slices.Contains(parts, "image")
	var b strings.Builder
	b.WriteString(`<li class="` + s.gooProductClasses(c, p, strings.TrimSpace(pos+" wb-card")) + `">`)
	for _, part := range parts {
		switch part {
		case "image": // the badge sits on the photo
			b.WriteString(`<a href="` + link + `" class="wb-card-image">` + badge + s.gooLoopImageHTML(c, p.ImageID, "medium", "attachment-woocommerce_thumbnail size-woocommerce_thumbnail") + `</a>`)
		case "badge":
			if !hasImage {
				b.WriteString(badge)
			}
		case "title":
			b.WriteString(`<h2 class="woocommerce-loop-product__title"><a href="` + link + `">` + name + `</a></h2>`)
		case "category":
			terms, _ := s.gooProductTerms(c, p.ID)
			for _, t := range terms {
				if t.Taxonomy == "product_cat" {
					b.WriteString(`<a class="wb-card-category" href="` + gooEsc(s.gooTermLink(c.Request.Context(), t)) + `">` + gooEsc(t.Name) + `</a>`)
					break
				}
			}
		case "rating":
			if s.gooOptBool("enable_review_rating") {
				b.WriteString(gooRatingHTML(p.AverageRating, 0))
			}
		case "price":
			if h := s.gooPriceHTML(c, p); h != "" {
				b.WriteString(`<span class="price">` + string(h) + `</span>`)
			}
		case "stock":
			text, class := s.gooAvailability(c, p)
			if text == "" {
				text = "In stock"
			}
			b.WriteString(`<p class="stock ` + class + `">` + gooEsc(text) + `</p>`)
		case "excerpt":
			if p.Post != nil && p.Post.Password == "" {
				if v := wp.TrimWords(p.Post.Excerpt, 20, "…"); v != "" {
					b.WriteString(`<p class="wb-card-excerpt">` + s.gooKeep(c, gooEsc(v)) + `</p>`)
				}
			}
		case "button":
			b.WriteString(s.gooLoopAddToCart(c, p, ""))
		case "extras": // wishlist, compare and quick view, as their extensions are set up
			b.WriteString(string(s.gooHTML(c, "loop_after_item", p)))
		}
	}
	b.WriteString(`</li>`)
	return b.String()
}

// gooStockStatuses are the values of the ?stock_status= catalog filter.
var gooStockStatuses = []string{"instock", "onbackorder", "outofstock"}

// gooWidgetStockFilter lists the stock statuses, one at a time.
func (s *Server) gooWidgetStockFilter(c *gin.Context) string {
	cur := c.Query("stock_status")
	var b strings.Builder
	b.WriteString(`<ul class="woocommerce-widget-layered-nav-list">`)
	for _, st := range gooStockStatuses {
		if st == "outofstock" && s.gooOptBool("hide_out_of_stock_items") {
			continue
		}
		cls, next := "woocommerce-widget-layered-nav-list__item wc-layered-nav-term", st
		if cur == st {
			cls, next = cls+" woocommerce-widget-layered-nav-list__item--chosen chosen", ""
		}
		b.WriteString(`<li class="` + cls + `"><a rel="nofollow" href="` + gooEsc(s.gooFilterLink(c, map[string]string{"stock_status": next})) + `">` + gooStockLabels[st] + `</a></li>`)
	}
	return gooWidgetWrap("woocommerce-widget-layered-nav wb-stock-filter", "Availability", b.String()+`</ul>`)
}

// wbShopFilters is the shop-filters widget: the store's own filter widgets, in the cell's order.
func (s *Server) wbShopFilters(c *gin.Context, d webbuilder.DynSettings) string {
	list := d.Filters
	if len(list) == 0 {
		list = webbuilder.ShopFilters
	}
	var b strings.Builder
	seen := map[string]bool{}
	for _, f := range list {
		if seen[f] {
			continue
		}
		seen[f] = true
		switch f {
		case "active":
			b.WriteString(s.gooWidgetActiveFilters(c, ""))
		case "search":
			b.WriteString(gooWidgetWrap("widget_product_search", "", s.gooProductSearchForm(c)))
		case "categories":
			b.WriteString(s.gooWidgetCategories(c, "", true, true))
		case "price":
			b.WriteString(s.gooWidgetPriceFilter(c, ""))
		case "attributes":
			attrs, _ := s.gooAttributes(c.Request.Context())
			for i, a := range attrs {
				if i == gooMaxFilterKeys {
					break
				}
				b.WriteString(s.gooWidgetLayeredNav(c, a.Slug, "", "or"))
			}
		case "rating":
			b.WriteString(s.gooWidgetRatingFilter(c, ""))
		case "stock":
			b.WriteString(s.gooWidgetStockFilter(c))
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return `<div class="woocommerce wb-shop-filters">` + b.String() + `</div>`
}

// wbShopAccount is the shop-account widget: the account menu of a signed-in customer, else a link to
// the sign-in page. It holds no form, so a guest's page stays cacheable.
func (s *Server) wbShopAccount(c *gin.Context) string {
	u := currentUser(c)
	if u == nil {
		text := "Log in"
		if s.gooOptBool("enable_myaccount_registration") {
			text = "Login / Register"
		}
		return `<a class="wb-account-login" href="` + gooEsc(s.gooPageURL(c.Request.Context(), "myaccount")) + `">` + text + `</a>`
	}
	return `<p class="wb-account-name">` + s.gooKeep(c, gooEsc(defaultStr(u.DisplayName, u.Login))) + `</p>` + s.gooAccountNav(c, "-")
}

// wbShopWishlist is the shop-wishlist widget: the visitor's list, or a link to it with the number of
// products. Guests with a list bypass the page cache (gooCacheExcludes).
func (s *Server) wbShopWishlist(c *gin.Context, full bool) string {
	if !s.gooExtOn(gooWLKey) {
		return ""
	}
	if full {
		return `<div class="woocommerce goo-wishlist">` + string(s.gooWLView(c, "")) + `</div>`
	}
	n := len(s.gooWLListed(c))
	count := ""
	if n > 0 {
		count = ` <span class="wb-wishlist-count">` + strconv.Itoa(n) + `</span>`
	}
	return `<a class="wb-wishlist-link" href="` + gooEsc(s.gooWLPageURL(c.Request.Context())) + `"><span class="goo-wishlist-heart" aria-hidden="true">&#9825;</span> <span class="wb-wishlist-text">Wishlist</span>` + count + `</a>`
}
