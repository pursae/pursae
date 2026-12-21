package server

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"wpgo/internal/webbuilder"
)

// The card parts of a products cell, in their order, and only those.
func TestWBShopCard(t *testing.T) {
	base, _, srv, f := wbShopStart(t)
	doc := wbShopLayout(`{"id":"c1","title":"shop-products","text":"","dyn":{"source":"ids","ids":"` + itoa64(f.mug.ID) + `","card":["title","stock","image","button"],"view":"list"}},` +
		`{"id":"c2","title":"shop-products","text":"","dyn":{"source":"ids","ids":"` + itoa64(f.mug.ID) + `"}}`)
	wbtfPage(t, srv, "page", "Cards", `<div class="a" data-wb-slot="shop.products" data-wb-item="c1"></div><div class="b" data-wb-slot="shop.products" data-wb-item="c2"></div>`, doc, `{"layout":"site"}`)
	_, out, _ := get(t, gooFrontClient(), base+"/cards/")
	i, j := strings.Index(out, `<div class="a"`), strings.Index(out, `<div class="b"`)
	if i < 0 || j < i {
		t.Fatal("no lists")
	}
	card, plain := out[i:j], out[j:]
	last := -1
	for _, want := range []string{`wb-card`, `woocommerce-loop-product__title`, `class="stock `, `wb-card-image`, `add_to_cart_button`} {
		at := strings.Index(card, want)
		if at < last || at < 0 {
			t.Errorf("%s at %d after %d in\n%s", want, at, last, card)
		}
		last = at
	}
	if strings.Contains(card, `class="price"`) {
		t.Error("a part that was not chosen is shown")
	}
	if strings.Contains(plain, "wb-card") || !strings.Contains(plain, `class="price"`) {
		t.Error("the card design leaked into the next list")
	}
}

func TestWBShopFilters(t *testing.T) {
	base, _, srv, f := wbShopStart(t)
	ctx := context.Background()
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE goo_products SET stock_status = 'outofstock' WHERE post_id = $1`, f.mug.ID); err != nil {
		t.Fatal(err)
	}
	doc := wbShopLayout(`{"id":"c1","title":"shop-filters","text":"","dyn":{"filters":["stock","active","price"]}},{"id":"c2","title":"shop-archive-products","text":"","dyn":{"card":["title","price"]}}`)
	wbtfPage(t, srv, "page", "Filters", `<div class="f" data-wb-slot="shop.filters" data-wb-item="c1"></div>`, doc, `{"layout":"site"}`)
	_, out, _ := get(t, gooFrontClient(), base+"/filters/")
	if !strings.Contains(out, `wb-stock-filter`) || !strings.Contains(out, `widget_price_filter`) || strings.Contains(out, `widget_rating_filter`) {
		t.Fatalf("boxes: %s", regexp.MustCompile(`(?s)<div class="f".*?</main>`).FindString(out))
	}
	// The status filters the catalog, and a made-up one does nothing.
	name := f.mug.Name
	for q, shown := range map[string]bool{"": true, "?stock_status=instock": false, "?stock_status=outofstock": true, "?stock_status=x": true} {
		code, out, _ := get(t, gooFrontClient(), base+"/shop/"+q)
		if code != http.StatusOK || strings.Contains(out, ">"+name+"</h2>") != shown {
			t.Errorf("shop%s: %d, %s shown: %v", q, code, name, !shown)
		}
	}
}

func TestWBShopAccountAndWishlist(t *testing.T) {
	base, admin, srv, _ := wbShopStart(t)
	doc := wbShopLayout(`{"id":"c1","title":"shop-account","text":""},{"id":"c2","title":"shop-wishlist","text":""},{"id":"c3","title":"shop-account-page","text":""}`)
	body := `<div class="acc" data-wb-slot="shop.account" data-wb-item="c1"></div><div class="wl" data-wb-slot="shop.wishlist" data-wb-item="c2"></div><div class="ap" data-wb-slot="shop.account-page" data-wb-item="c3"></div>`
	wbtfPage(t, srv, "page", "Mine", body, doc, `{"layout":"site"}`)
	_, out, _ := get(t, gooFrontClient(), base+"/mine/")
	if !strings.Contains(out, `wb-account-login`) || strings.Contains(out, "woocommerce-login-nonce") || strings.Contains(out, "customer-logout") {
		t.Error("guest: a link to the sign-in page and no form")
	}
	if strings.Contains(out, "wb-wishlist-link") {
		t.Error("the wishlist shows while its extension is off")
	}
	if !strings.Contains(out, `data-wb-item="c3"></div>`) {
		t.Error("the account page shows outside the account page")
	}
	_, out, _ = get(t, admin, base+"/mine/")
	if !strings.Contains(out, "woocommerce-MyAccount-navigation") || !strings.Contains(out, "wb-account-name") {
		t.Error("customer: no account menu")
	}
	if webbuilder.Slots[webbuilder.SlotShopAccountPage] != webbuilder.SlotHTML {
		t.Error("slot mode")
	}
}
