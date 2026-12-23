package server

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// Settings that used to be saved without effect: secure checkout, order attribution and the
// Accounts & Privacy erasure / retention options.

const gooAttrCookie = "goo_order_attribution"

// gooForceSSL redirects checkout and My account to https when "Force secure checkout" is on.
func (s *Server) gooForceSSL(c *gin.Context) bool {
	if !s.gooOptBool("force_ssl_checkout") || s.requestHTTPS(c.Request) {
		return false
	}
	if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
		return false
	}
	h := c.Request.Host
	if i := strings.LastIndex(h, ":"); i > 0 && !strings.Contains(h[i:], "]") {
		h = h[:i]
	}
	if h == "localhost" || h == "127.0.0.1" || h == "::1" || h == "[::1]" {
		return false
	}
	c.Redirect(http.StatusMovedPermanently, "https://"+c.Request.Host+c.Request.URL.RequestURI())
	return true
}

// Order attribution remembers the visit's marketing source (WC Order Attribution): utm_* parameters or
// the site a visitor came from. The browser does it (gooAttributionJS), because a page may come from
// the page cache or a CDN, where this server never sees the visit. The first source wins; a visit
// without one leaves no cookie.
//
// With Pursae Cookie active the cookie belongs to the marketing category: it is written only once that
// category is accepted, deleted when it is refused or withdrawn, and declared in the cookie list
// (gooikeAutoCookies). Without a consent plugin it is written at once, as WooCommerce does.

// gooAttrCategory is the consent category of the attribution cookie.
const gooAttrCategory = "marketing"

// gooAttrFields are the values an order takes from the cookie, which the browser could have changed.
var gooAttrFields = []string{"source_type", "utm_source", "utm_medium", "utm_campaign", "utm_content", "utm_term", "referrer"}

// gooAttributionJS runs in the page: n cookie name, g consent gate, c its category, s the visit's
// source may count (not on the checkout, where a payment provider sends the visitor back).
const gooAttributionJS = `(function(o){var d=document,w=window,l=location,a={},any=0,q=new URLSearchParams(l.search);` +
	`["utm_source","utm_medium","utm_campaign","utm_content","utm_term"].forEach(function(k){var v=(q.get(k)||"").trim().slice(0,200);if(v){a[k]=v;any=1}});` +
	`if(any)a.source_type="utm";else if(o.s)try{var r=new URL(d.referrer);if(/^https?:$/.test(r.protocol)&&r.host!=l.host){a={source_type:"referral",utm_source:r.hostname,referrer:(r.origin+r.pathname).slice(0,250)};any=1}}catch(e){}` +
	`function has(){return("; "+d.cookie).indexOf("; "+o.n+"=")>=0}` +
	`function set(v,age){d.cookie=o.n+"="+v+"; Max-Age="+age+"; Path=/; SameSite=Lax"+(l.protocol=="https:"?"; Secure":"")}` +
	`function run(){if(o.g&&!(w.Gooike&&w.Gooike.granted(o.c))){if(has())set("",0)}else if(any&&!has())set(encodeURIComponent(JSON.stringify(a)),15552000)}` +
	`if(o.g){d.addEventListener("gooike:ready",run);d.addEventListener("gooike:consent",run)}else run()` +
	`})(__CONFIG__);`

// gooAttributionOn reports whether orders remember their source.
func (s *Server) gooAttributionOn() bool {
	return s.gooOn() && s.gooOptBool("feature_order_attribution")
}

// gooAttributionScript is the capture script for wp_footer.
func (s *Server) gooAttributionScript(c *gin.Context) string {
	if !s.gooAttributionOn() {
		return ""
	}
	fv := gooViewFrom(c)
	cfg, _ := json.Marshal(map[string]any{"n": gooAttrCookie, "g": s.gooikeOn(), "c": gooAttrCategory, "s": fv == nil || fv.Kind != "checkout"})
	return `<script` + cspNonceAttr() + ` id="goo-order-attribution">` + strings.Replace(gooAttributionJS, "__CONFIG__", string(cfg), 1) + "</script>\n"
}

// gooAttributionAllowed reports whether the visitor's source may be kept: always without a consent
// plugin, else when the marketing category is accepted (or runs until the visitor opts out).
func (s *Server) gooAttributionAllowed(c *gin.Context) bool {
	if !s.gooikeOn() {
		return true
	}
	cats, decided := s.pixelConsentCategories(c)
	if !decided {
		cats = s.gooikeImpliedCategories(c)
	}
	return gooikeContains(cats, gooAttrCategory)
}

// gooDropAttribution deletes the cookie of a visitor who has not allowed it. The page's script does
// the same, except for the cookies up to version 0.8.9, which scripts cannot touch (HttpOnly).
func (s *Server) gooDropAttribution(c *gin.Context) {
	if _, err := c.Request.Cookie(gooAttrCookie); err != nil || s.gooAttributionAllowed(c) {
		return
	}
	s.gooExpireAttribution(c)
}

func (s *Server) gooExpireAttribution(c *gin.Context) {
	http.SetCookie(c.Writer, &http.Cookie{Name: gooAttrCookie, Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: s.requestHTTPS(c.Request)}) //nolint:gosec // G124: deletes the cookie; Secure on https requests
}

// gooApplyAttribution copies the remembered source to the order meta (_wc_order_attribution_*).
func (s *Server) gooApplyAttribution(c *gin.Context, o *gooOrder) {
	if !s.gooOptBool("feature_order_attribution") {
		return
	}
	ck, err := c.Request.Cookie(gooAttrCookie)
	if err != nil || !s.gooAttributionAllowed(c) {
		return
	}
	raw, _ := url.QueryUnescape(ck.Value)
	var a map[string]string
	if json.Unmarshal([]byte(raw), &a) != nil {
		return
	}
	for _, k := range gooAttrFields {
		if v := strings.TrimSpace(strings.ToValidUTF8(a[k], "")); v != "" {
			if r := []rune(v); len(r) > 255 {
				v = string(r[:255])
			}
			o.Meta["_wc_order_attribution_"+k] = v
		}
	}
}

// gooAttributionRows is the order screen's "Order attribution" box (WC's order-attribution metabox):
// origin first, then the recorded source fields. Empty when the order has no attribution.
func gooAttributionRows(o *gooOrder) []gooOpt {
	get := func(k string) string { v, _ := o.Meta["_wc_order_attribution_"+k].(string); return v }
	typ, src := get("source_type"), get("utm_source")
	if typ == "" && src == "" {
		return nil
	}
	origin := "Unknown"
	switch typ {
	case "utm":
		origin = "Source: " + src
	case "referral":
		origin = "Referral: " + src
	case "typein":
		origin = "Direct"
	case "admin":
		origin = "Web admin"
	}
	rows := []gooOpt{{"Origin", origin}}
	for _, f := range []struct{ key, label string }{{"source_type", "Source type"}, {"utm_campaign", "UTM campaign"}, {"utm_source", "UTM source"},
		{"utm_medium", "UTM medium"}, {"utm_content", "UTM content"}, {"utm_term", "UTM term"}, {"referrer", "Referral"}} {
		if v := get(f.key); v != "" {
			rows = append(rows, gooOpt{f.label, v})
		}
	}
	return rows
}

// gooOrderPersonalMetaDrop removes the personal data an order keeps in its meta besides the billing
// and shipping columns: Pursae Pixel's checkout snapshot (IP address, user agent, advertising cookies)
// and the order attribution's referrer URL, the invoice fields (goo_invoice_fields.go) and
// the accepted contracts, which have the customer's name and address. What was sent where (_pixelgo_sent) and the campaign
// values stay. Used as "meta <this>" in an UPDATE.
const gooOrderPersonalMetaDrop = `- '` + pixelOrderMeta + `' - '_wc_order_attribution_referrer'
	- '_billing_invoice_type' - '_billing_identity_number' - '_billing_tax_office' - '_billing_tax_number' - '` + gooExtraBillingMeta + `' - '` + gooContractsMeta + `'`

// gooErasePersonalData applies the erasure options to an erasure request for email.
// Orders are matched on billing_email and, when the address belongs to an account, customer_id.
// Download permissions are matched on user_email and user_id. A database error is returned
// so the privacy request is not marked completed.
func (s *Server) gooErasePersonalData(ctx context.Context, email string) error {
	uid, orderMatch := gooPrivacySubject(ctx, s, email)
	if s.gooOptBool("erasure_request_removes_order_data") {
		if _, err := s.store.Pool.Exec(ctx, `UPDATE goo_orders SET billing = '{}', shipping = '{}', billing_email = '', customer_ip = '', user_agent = '',
			customer_note = '', customer_id = 0, meta = (meta `+gooOrderPersonalMetaDrop+`) || '{"_anonymized":true}'
			WHERE type = 'shop_order' AND `+orderMatch+` AND status IN ('completed','cancelled','refunded','failed')`, email, uid); err != nil {
			return err
		}
	}
	if s.gooOptBool("erasure_request_removes_download_data") {
		if _, err := s.store.Pool.Exec(ctx, `DELETE FROM goo_download_permissions WHERE lower(user_email) = lower($1) OR ($2 <> 0 AND user_id = $2)`, email, uid); err != nil {
			return err
		}
	}
	return nil
}

// gooDeleteInactiveCustomers deletes customers with no order for N months (Retain inactive accounts).
// As in WooCommerce (wc_get_inactive_users, which reads wc_last_active) a customer who has signed in
// or been active within the period is kept, and so is one with a running subscription or membership:
// they are customers whose orders come from renewals, not from the shop.
func (s *Server) gooDeleteInactiveCustomers(ctx context.Context) {
	months := s.gooOptInt("delete_inactive_accounts")
	if months <= 0 {
		return
	}
	cutoff := time.Now().AddDate(0, -months, 0)
	rows, err := s.store.Pool.Query(ctx, `SELECT u.id, u.meta FROM users u WHERE u.registered_at < $1
		AND (u.last_login_at IS NULL OR u.last_login_at < $1)
		AND EXISTS (SELECT 1 FROM user_roles r JOIN roles ro ON ro.id = r.role_id WHERE r.user_id = u.id AND ro.slug = 'customer')
		AND NOT EXISTS (SELECT 1 FROM user_roles r JOIN roles ro ON ro.id = r.role_id WHERE r.user_id = u.id AND ro.slug <> 'customer')
		AND NOT EXISTS (SELECT 1 FROM goo_orders o WHERE o.customer_id = u.id AND o.date_created >= $1)
		AND NOT EXISTS (SELECT 1 FROM sessions se WHERE se.user_id = u.id AND se.last_seen_at >= $1)
		AND NOT EXISTS (SELECT 1 FROM goo_subscriptions gs WHERE gs.customer_id = u.id AND gs.status IN ('active','on-hold','pending-cancel'))
		AND NOT EXISTS (SELECT 1 FROM goo_user_memberships m WHERE m.user_id = u.id AND m.status IN ('active','complimentary','delayed','paused','pending-cancel'))`, cutoff)
	if err != nil {
		log.Printf("goocommerce: inactive accounts: %v", err)
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		var raw []byte
		if rows.Scan(&id, &raw) != nil {
			continue
		}
		meta := map[string]any{}
		_ = json.Unmarshal(raw, &meta)
		if f, ok := meta["_goo_last_active"].(float64); ok && f >= float64(cutoff.Unix()) {
			continue // active at checkout within the period
		}
		ids = append(ids, id)
	}
	rows.Close()
	deleted := 0
	for _, id := range ids {
		if err := s.store.DeleteUser(ctx, id, 0); err != nil {
			log.Printf("goocommerce: inactive accounts: deleting user %d: %v", id, err)
			continue
		}
		deleted++
	}
	if deleted > 0 {
		log.Printf("goocommerce: inactive accounts: deleted %d customer accounts with no activity for %d months", deleted, months)
	}
}
