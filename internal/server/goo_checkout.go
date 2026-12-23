package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"math"
	"net/mail"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"wpgo/internal/auth"
	"wpgo/internal/store"
	"wpgo/internal/wp"
)

// The checkout (WC_Checkout): its fields, validation and process_checkout(): customer data into the
// session, an account when asked, the order created from the cart, then the gateway's payment.

// gooCheckoutField is a checkout form field (woocommerce_checkout_fields).
type gooCheckoutField struct {
	Key          string // billing_first_name …
	Label        string
	Type         string // text, email, tel, country, state, textarea, password, checkbox
	Required     bool
	Class        []string
	Autocomplete string
	Priority     int
	Placeholder  string

	Options []gooOpt // of a select
	Country string   // only with this billing country
	When    string   // only for this invoice type (goo_invoice_fields.go)
	Plugin  bool     // added by a plugin
}

// gooAddressFields is WC_Countries::get_address_fields() for a type (billing / shipping).
func (s *Server) gooAddressFields(ctx context.Context, typ string) []gooCheckoutField {
	modes := s.gooCheckoutBlockFieldModes(ctx) // the Checkout block's field settings win over the options
	opt := func(key string) (show, req bool) {
		mode, ok := modes[key]
		if !ok {
			mode = s.gooOptString(key)
		}
		switch mode {
		case "hidden":
			return false, false
		case "required":
			return true, true
		}
		return true, false
	}
	var out []gooCheckoutField
	add := func(f gooCheckoutField) {
		f.Key = typ + "_" + f.Key
		out = append(out, f)
	}
	add(gooCheckoutField{Key: "first_name", Label: "First name", Type: "text", Required: true, Class: []string{"form-row-first"}, Autocomplete: "given-name", Priority: 10})
	add(gooCheckoutField{Key: "last_name", Label: "Last name", Type: "text", Required: true, Class: []string{"form-row-last"}, Autocomplete: "family-name", Priority: 20})
	if show, req := opt("checkout_company_field"); show || typ == "billing" && s.gooInvoiceFieldsMode() != "no" {
		f := gooCheckoutField{Key: "company", Label: "Company name", Type: "text", Required: req, Class: []string{"form-row-wide"}, Autocomplete: "organization", Priority: 30}
		if !show { // hidden by the shop, but a company's invoice needs it
			f.Required, f.Country, f.When = true, gooInvoiceCountry, gooInvoiceCompany
		}
		add(f)
	}
	add(gooCheckoutField{Key: "country", Label: "Country / Region", Type: "country", Required: true, Class: []string{"form-row-wide", "address-field", "update_totals_on_change"}, Autocomplete: "country", Priority: 40})
	add(gooCheckoutField{Key: "address_1", Label: "Street address", Type: "text", Required: true, Class: []string{"form-row-wide", "address-field"}, Autocomplete: "address-line1", Placeholder: "House number and street name", Priority: 50})
	if show, req := opt("checkout_address_2_field"); show {
		add(gooCheckoutField{Key: "address_2", Label: "Apartment, suite, unit, etc.", Type: "text", Required: req, Class: []string{"form-row-wide", "address-field"}, Autocomplete: "address-line2", Placeholder: "Apartment, suite, unit, etc. (optional)", Priority: 60})
	}
	add(gooCheckoutField{Key: "city", Label: "Town / City", Type: "text", Required: true, Class: []string{"form-row-wide", "address-field"}, Autocomplete: "address-level2", Priority: 70})
	add(gooCheckoutField{Key: "state", Label: "State / County", Type: "state", Required: true, Class: []string{"form-row-wide", "address-field"}, Autocomplete: "address-level1", Priority: 80})
	add(gooCheckoutField{Key: "postcode", Label: "Postcode / ZIP", Type: "text", Required: true, Class: []string{"form-row-wide", "address-field"}, Autocomplete: "postal-code", Priority: 90})
	if typ == "billing" {
		if show, req := opt("checkout_phone_field"); show {
			add(gooCheckoutField{Key: "phone", Label: "Phone", Type: "tel", Required: req, Class: []string{"form-row-wide"}, Autocomplete: "tel", Priority: 100})
		}
		add(gooCheckoutField{Key: "email", Label: "Email address", Type: "email", Required: true, Class: []string{"form-row-wide"}, Autocomplete: "email username", Priority: 110})
		if extra := s.gooExtraBillingFields(ctx); len(extra) > 0 {
			out = append(out, extra...)
			sort.SliceStable(out, func(i, j int) bool { return out[i].Priority < out[j].Priority })
		}
	}
	return out
}

// gooStateRequired reports whether a country needs a state (it has a state list).
func gooStateRequired(country string) bool {
	_, ok := gooStates[country]
	return ok
}

// gooPostcodeOptional are countries without postcodes in WooCommerce's locale.
var gooPostcodeOptional = map[string]bool{"AE": true, "AO": true, "BS": true, "BZ": true, "HK": true, "IE": false, "QA": true, "SA": false, "TT": true}

var gooPhoneRe = regexp.MustCompile(`^[\s\#0-9_\-\+\/\(\)\.]*$`)

// gooCheckoutData is the posted checkout (WC_Checkout::get_posted_data()).
type gooCheckoutData struct {
	Fields          map[string]string
	ShipToDifferent bool
	CreateAccount   bool
	Terms           bool
	TermsField      bool // the form showed the terms checkbox (terms-field)
	PaymentMethod   string
	OrderComments   string
	ShippingMethods map[string]string
	Extra           []gooCheckoutField // the posted billing fields besides the address (gooReadExtraBilling)
}

// Checkout text field limits (runes). The form body may be megabytes, and these values go into the
// session on every update_order_review, the order and the customer's meta: an address line or a note
// is cut, not stored whole. Generous next to WooCommerce's fields (and to real addresses).
const (
	gooFieldMax   = 200
	gooCommentMax = 5000
)

// gooClip cuts s to at most n runes without converting the whole string.
func gooClip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	i := 0
	for k := range s {
		if i == n {
			return s[:k]
		}
		i++
	}
	return s
}

// gooPostedCheckout reads the checkout form.
func gooPostedCheckout(form map[string][]string) *gooCheckoutData {
	get := func(k string) string {
		if v := form[k]; len(v) > 0 {
			return gooClip(strings.TrimSpace(v[0]), gooFieldMax)
		}
		return ""
	}
	d := &gooCheckoutData{Fields: map[string]string{}, ShippingMethods: map[string]string{}}
	for _, t := range []string{"billing", "shipping"} {
		for _, k := range gooAddressKeys {
			d.Fields[t+"_"+k] = get(t + "_" + k)
		}
	}
	d.Fields["account_username"] = get("account_username")
	if v := form["account_password"]; len(v) > 0 { // a password is not trimmed or cut silently; the policy rejects one too long
		d.Fields["account_password"] = gooClip(strings.TrimSpace(v[0]), 1000)
	}
	d.ShipToDifferent = get("ship_to_different_address") != ""
	d.CreateAccount = get("createaccount") != ""
	d.Terms = get("terms") != ""
	d.TermsField = get("terms-field") != ""
	d.PaymentMethod = get("payment_method")
	if v := form["order_comments"]; len(v) > 0 {
		d.OrderComments = gooClip(strings.TrimSpace(v[0]), gooCommentMax)
	}
	for k, v := range form {
		if idx, ok := gooPostedShippingIndex(k); ok && len(v) > 0 {
			d.ShippingMethods[strconv.Itoa(idx)] = gooClip(v[0], gooFieldMax)
		}
	}
	return d
}

// gooUpdateCustomerFromCheckout copies posted addresses into the session (update_order_review).
func (s *Server) gooUpdateCustomerFromCheckout(c *gin.Context, d *gooCheckoutData) {
	sess := s.gooSessionFor(c)
	cu := &sess.Data.Customer
	// A separate shipping address is taken only when the order is shipped to it (WC_Checkout's
	// maybe_skip_fieldset): not for a cart that needs no shipping, nor when the store ships to the
	// billing address only.
	if d.ShipToDifferent && (s.gooOptString("ship_to_destination") == "billing_only" || !s.gooCartFor(c).NeedsShipping()) {
		d.ShipToDifferent = false
	}
	for _, k := range gooAddressKeys {
		if v, ok := d.Fields["billing_"+k]; ok {
			cu.Billing[k] = v
		}
		if k != "email" && k != "phone" {
			if v, ok := d.Fields["shipping_"+k]; ok && d.ShipToDifferent {
				cu.Shipping[k] = v
			}
		}
	}
	for _, f := range d.Extra {
		cu.Billing[strings.TrimPrefix(f.Key, "billing_")] = d.Fields[f.Key]
	}
	if !d.ShipToDifferent {
		for _, k := range []string{"first_name", "last_name", "company", "address_1", "address_2", "city", "state", "postcode", "country"} {
			cu.Shipping[k] = cu.Billing[k]
		}
	}
	cu.ShipToDifferent = d.ShipToDifferent
	cu.CalculatedShip = true
	// Only the cart's packages: the rates themselves are checked when the cart is recalculated with the
	// posted address, but an unbounded set of indexes must not be stored in the session.
	packages := len(s.gooCartFor(c).Packages)
	for k, v := range d.ShippingMethods {
		if idx, err := strconv.Atoi(k); err == nil && idx < packages {
			sess.Data.ChosenShipping[k] = v
		}
	}
	if d.PaymentMethod != "" {
		sess.Data.ChosenPayment = d.PaymentMethod
	}
	sess.touch()
}

// gooValidateCheckout is WC_Checkout::validate_checkout(); returns the error notices.
func (s *Server) gooValidateCheckout(c *gin.Context, cart *gooCart, d *gooCheckoutData) []string {
	var errs []string
	u := currentUser(c)
	check := func(typ string) {
		prefix := map[string]string{"billing": "Billing", "shipping": "Shipping"}[typ]
		country := d.Fields[typ+"_country"]
		posted := func(k string) string { return d.Fields[k] }
		for _, f := range s.gooAddressFields(c.Request.Context(), typ) {
			if !gooFieldApplies(f, posted) {
				continue
			}
			v := d.Fields[f.Key]
			required := f.Required || f.Key == "billing_company" && s.gooCompanyInvoice(posted)
			if strings.HasSuffix(f.Key, "_state") {
				required = gooStateRequired(country)
			}
			if strings.HasSuffix(f.Key, "_postcode") && gooPostcodeOptional[country] {
				required = false
			}
			if required && v == "" {
				errs = append(errs, fmt.Sprintf("<strong>%s</strong> is a required field.", s.gooFieldName(c, prefix, f.Label)))
				continue
			}
			if v == "" {
				continue
			}
			if msg := gooCheckExtraField(f, s.gooL10nText(c.Request.Context(), f.Label), v); msg != "" {
				errs = append(errs, msg)
				continue
			}
			switch {
			case strings.HasSuffix(f.Key, "_email"):
				if _, err := mail.ParseAddress(v); err != nil || !strings.Contains(v, "@") {
					errs = append(errs, fmt.Sprintf("<strong>%s</strong> is not a valid email address.", s.gooFieldName(c, prefix, f.Label)))
				}
			case strings.HasSuffix(f.Key, "_phone"):
				if !gooPhoneRe.MatchString(v) {
					errs = append(errs, fmt.Sprintf("<strong>%s %s</strong> is not a valid phone number.", prefix, f.Label))
				}
			case strings.HasSuffix(f.Key, "_country"):
				ok := false
				list := s.gooAllowedCountries()
				if typ == "shipping" {
					list = s.gooShippingCountries()
				}
				for _, cc := range list {
					if cc.Code == v {
						ok = true
					}
				}
				if !ok {
					errs = append(errs, fmt.Sprintf("&quot;%s&quot; is not a valid country code.", html.EscapeString(v)))
				}
			case strings.HasSuffix(f.Key, "_state"):
				if states, ok := gooStates[country]; ok {
					found := false
					for _, st := range states {
						if strings.EqualFold(st.Code, v) || strings.EqualFold(st.Name, v) {
							d.Fields[f.Key] = st.Code
							found = true
						}
					}
					if !found {
						errs = append(errs, fmt.Sprintf("%s %s is not valid. Please enter one of the following: %s", prefix, f.Label, html.EscapeString(gooStateNames(country))))
					}
				}
			}
		}
	}
	check("billing")
	if cart.NeedsShipping() && d.ShipToDifferent && s.gooOptString("ship_to_destination") != "billing_only" {
		check("shipping")
	}
	if cart.IsEmpty() {
		errs = append(errs, fmt.Sprintf(`Sorry, your session has expired. <a href="%s" class="wc-backward">Return to shop</a>`, html.EscapeString(s.gooShopURL(c.Request.Context()))))
	}
	if cart.NeedsShipping() {
		if len(cart.Packages) == 0 || cart.Packages[0].Chosen == nil {
			if cart.Packages != nil && len(cart.Packages[0].Rates) == 0 {
				errs = append(errs, "No shipping method has been selected. Please double check your address, or contact us if you need any help.")
			} else {
				errs = append(errs, "No shipping method has been selected. Please double check your address, or contact us if you need any help.")
			}
		}
	}
	if cart.NeedsPayment() {
		gw := s.gooGateway(d.PaymentMethod)
		ok := false
		for _, a := range s.gooAvailableGateways(c, cart) {
			if a.ID() == d.PaymentMethod {
				ok = true
			}
		}
		if gw == nil || !ok {
			errs = append(errs, "Invalid payment method.")
		} else if err := gw.Validate(s, c); err != nil {
			errs = append(errs, err.Error())
		}
	}
	// WC_Checkout::validate_checkout(): the box is required when the form showed it (terms-field) and
	// the terms page is still published, so an unpublished page does not block every checkout.
	if d.TermsField && !d.Terms && s.gooTermsPage(c.Request.Context()) != nil {
		errs = append(errs, "Please read and accept the terms and conditions to proceed with your order.")
	}
	if u == nil {
		if d.CreateAccount && s.gooOptBool("enable_signup_and_login_from_checkout") || !s.gooOptBool("enable_guest_checkout") {
			if !s.gooOptBool("enable_signup_and_login_from_checkout") {
				errs = append(errs, "You must be logged in to checkout.")
			} else {
				if !s.gooOptBool("registration_generate_username") && d.Fields["account_username"] == "" {
					errs = append(errs, "Please enter a valid account username.")
				}
				if !s.gooOptBool("registration_generate_password") && d.Fields["account_password"] == "" {
					errs = append(errs, "Please enter an account password.")
				}
				if email := d.Fields["billing_email"]; email != "" {
					if _, err := s.store.UserByLoginOrEmail(c.Request.Context(), email); err == nil {
						errs = append(errs, `An account is already registered with your email address. <a href="#" class="showlogin">Please log in.</a>`)
					}
				}
			}
		}
	}
	// Coupons restricted to e-mails are checked against the billing e-mail now.
	for _, cp := range cart.Coupons() {
		if len(cp.EmailRestrictions) > 0 {
			emails := []string{d.Fields["billing_email"]}
			if u != nil {
				emails = append(emails, u.Email)
			}
			allowed := false
			for _, e := range emails {
				if e != "" && gooEmailAllowed(e, cp.EmailRestrictions) {
					allowed = true
				}
			}
			if !allowed {
				cart.RemoveCoupon(cp.Code)
				errs = append(errs, fmt.Sprintf(`Sorry, it seems the coupon "%s" is not yours - it has now been removed from your order.`, html.EscapeString(cp.Code)))
			}
		}
		if cp.UsageLimitPerUser != nil && *cp.UsageLimitPerUser > 0 {
			if err := s.gooValidateCoupon(c.Request.Context(), cp, cart); err != nil {
				cart.RemoveCoupon(cp.Code)
				errs = append(errs, err.Error())
			}
		}
	}
	for _, h := range gooCheckoutValidateHooks {
		errs = append(errs, h(s, c, cart, d)...)
	}
	errs = append(errs, s.gooPluginCheckoutErrors(c.Request.Context(), d)...)
	// Stock may have changed since the items were added (WC_Cart::check_cart_item_stock()): the
	// quantities are summed per stock owner (get_cart_item_quantities() keyed by get_stock_managed_by_id()).
	need := map[int64]int{}
	for _, it := range cart.Items {
		if it.product != nil {
			need[s.gooStockOwner(c.Request.Context(), it.product).ID] += it.Quantity
		}
	}
	checked := map[int64]bool{}
	var customer int64
	if u := currentUser(c); u != nil {
		customer = u.ID
	}
	mine := gooVisitorOrders(cart.sess, customer)
	for _, it := range cart.Items {
		if it.product == nil {
			continue
		}
		owner := s.gooStockOwner(c.Request.Context(), it.product).ID
		if checked[owner] {
			continue
		}
		checked[owner] = true
		// Units other unpaid orders hold are not available (wc_get_held_stock_quantity(), excluding
		// the visitor's own orders: a retry after leaving the payment page takes their hold over).
		held := 0
		if s.gooManagingStock(c.Request.Context(), it.product) && !s.gooBackordersAllowed(c.Request.Context(), it.product) {
			held = s.gooHeldStock(c.Request.Context(), it.product, mine)
		}
		if !s.gooHasEnoughStock(c.Request.Context(), it.product, need[owner]+held) {
			errs = append(errs, fmt.Sprintf("Sorry, we do not have enough &quot;%s&quot; in stock to fulfill your order (%d available). We apologize for any inconvenience caused.",
				html.EscapeString(s.gooProductTitle(c.Request.Context(), it.product)), max(s.gooStockQty(c.Request.Context(), it.product)-held, 0)))
		}
	}
	return errs
}

// gooNormalizeCheckoutStates rewrites a posted state name ("California") to its code ("CA") before
// the totals are calculated: shipping zones and tax rates match codes, so a name would price the
// order as if it had no state while validation later stores the code.
func gooNormalizeCheckoutStates(d *gooCheckoutData) {
	for _, typ := range []string{"billing", "shipping"} {
		v := strings.TrimSpace(d.Fields[typ+"_state"])
		if v == "" {
			continue
		}
		for _, st := range gooStates[d.Fields[typ+"_country"]] {
			if strings.EqualFold(st.Code, v) || strings.EqualFold(st.Name, v) {
				d.Fields[typ+"_state"] = st.Code
				break
			}
		}
	}
}

func gooStateNames(country string) string {
	var names []string
	for _, st := range gooStates[country] {
		names = append(names, st.Name)
	}
	return strings.Join(names, ", ")
}

// gooProcessCheckout is WC_Checkout::process_checkout(). It returns the payment result (redirect)
// or the error notices.
func (s *Server) gooProcessCheckout(c *gin.Context, form map[string][]string) (result *gooPaymentResult, order *gooOrder, problems []string) {
	ctx := c.Request.Context()
	cart := s.gooCartFor(c)
	d := gooPostedCheckout(form)
	s.gooReadExtraBilling(ctx, form, d)
	gooNormalizeCheckoutStates(d)
	s.gooUpdateCustomerFromCheckout(c, d)
	cart.Calculate()
	// woocommerce_check_cart_items: a coupon, item or gift card dropped while the cart was
	// reloaded changes the total the customer saw, so stop and show why (the session already
	// lost the dropped entry, so the next attempt places the order at the new total).
	if ce := cart.Errors(); len(ce) > 0 {
		return nil, nil, ce
	}
	if err := s.gooCheckOrderLines(cart); err != nil {
		return nil, nil, []string{err.Error()}
	}
	errs := s.gooValidateCheckout(c, cart, d)
	if len(errs) > 0 {
		return nil, nil, errs
	}
	u := currentUser(c)
	if u == nil {
		// Guests: limits per IP on orders and on failed attempts (an account created below counts too).
		done, ok := s.gooGuestCheckoutStart(ctx, clientIP(c))
		if !ok {
			return nil, nil, []string{gooThrottledMsg}
		}
		defer func() { done(len(problems) == 0) }()
	}
	customerID := int64(0)
	if u != nil {
		customerID = u.ID
	} else if d.CreateAccount && s.gooOptBool("enable_signup_and_login_from_checkout") || !s.gooOptBool("enable_guest_checkout") {
		// The createaccount box counts only while the store lets customers sign up at checkout
		// (WC_Checkout::get_posted_data()): a posted createaccount=1 must not open accounts otherwise.
		id, err := s.gooCreateCustomer(ctx, d.Fields["billing_email"], d.Fields["account_username"], d.Fields["account_password"], d.Fields)
		if err != nil {
			return nil, nil, []string{err.Error()}
		}
		customerID = id
		if err := s.gooLoginCustomer(c, id); err != nil {
			return nil, nil, []string{err.Error()}
		}
	}
	o, err := s.gooCreateOrderFromCart(c, cart, d, customerID)
	if err != nil {
		return nil, nil, []string{err.Error()}
	}
	// Save the addresses to the customer's account.
	if customerID != 0 {
		s.gooSaveCustomerAddresses(ctx, customerID, o)
		if len(d.Extra) > 0 {
			meta := map[string]any{}
			for _, f := range d.Extra {
				if gooFieldApplies(f, func(k string) string { return d.Fields[k] }) {
					meta[f.Key] = d.Fields[f.Key]
				}
			}
			_ = s.gooSetUserMeta(ctx, customerID, meta)
		}
	}
	sess := s.gooSessionFor(c)
	sess.Data.OrderAwaitingPayment = o.ID
	if customerID == 0 {
		gooRememberGuestOrder(sess, o.ID)
	}
	sess.touch()
	// The session now holds the billing data and the order awaiting payment: a guest cookie key someone
	// else may know (one planted in this browser) must not keep naming it.
	sess.gooRekeyGuest()
	if !cart.NeedsPayment() {
		// A free order (a coupon covering the whole cart) claims its coupons strictly too, as the paid
		// path below does: two concurrent checkouts with a single-use coupon must not both complete.
		if len(o.ItemsOf("coupon")) > 0 {
			if err := s.gooRecordCouponUsage(ctx, o, true, true); err != nil {
				return nil, o, []string{err.Error() + " Please remove the coupon and try again."}
			}
		}
		if err := s.gooPaymentComplete(ctx, o, ""); err != nil {
			if cur, gerr := s.gooGetOrder(ctx, o.ID); gerr == nil && (cur.Status == "pending" || cur.Status == "failed") {
				_ = s.gooRecordCouponUsage(ctx, cur, false, false)
			}
			return nil, o, []string{err.Error()}
		}
		cart.Empty()
		return &gooPaymentResult{Result: "success", Redirect: s.gooOrderReceivedURL(ctx, o)}, o, nil
	}
	// wc_reserve_stock_for_order(): the order's stock is held while the customer pays, so another
	// checkout cannot sell the same last unit meanwhile. The order stays pending (a retry reuses it).
	// Holds this visitor already has on these same products pass to this order inside the reservation
	// (one transaction, so the units are never free in between). Holds on other products stay, so
	// buying something else does not give away the stock of an order still awaiting payment.
	if err := s.gooReserveStockMine(ctx, o, gooVisitorOrders(sess, customerID)); err != nil {
		return nil, o, []string{err.Error()}
	}
	// The coupon's uses are claimed now, in one conditional UPDATE, rather than when the order is
	// paid: concurrent checkouts with a single-use coupon would otherwise all be placed with the
	// discount and the losers held on-hold still carrying it. The losing checkout stops here, before
	// any payment, and the claim is released when the payment fails or the unpaid order is cancelled.
	if len(o.ItemsOf("coupon")) > 0 {
		if err := s.gooRecordCouponUsage(ctx, o, true, true); err != nil {
			return nil, o, []string{err.Error() + " Please remove the coupon and try again."}
		}
	}
	gw := s.gooGateway(d.PaymentMethod)
	res, err := gw.ProcessPayment(s, c, o)
	if err != nil || res.Result != "success" {
		if cur, gerr := s.gooGetOrder(ctx, o.ID); gerr == nil && (cur.Status == "pending" || cur.Status == "failed") {
			_ = s.gooRecordCouponUsage(ctx, cur, false, false)
		}
		msg := "There was an error processing your order. Please check for any charges in your payment method and review your order history before placing the order again."
		if err != nil {
			msg = err.Error()
		} else if res.Message != "" {
			msg = res.Message
		}
		return nil, o, []string{msg}
	}
	sess.Data.OrderAwaitingPayment = 0
	sess.touch()
	return &res, o, nil
}

// gooCreateOrderFromCart is WC_Checkout::create_order(): line items, fees, shipping, tax and coupon
// lines copied from the calculated cart. The order starts pending.
func (s *Server) gooCreateOrderFromCart(c *gin.Context, cart *gooCart, d *gooCheckoutData, customerID int64) (*gooOrder, error) {
	ctx := c.Request.Context()
	if err := s.gooCheckOrderLines(cart); err != nil {
		return nil, err
	}
	o := &gooOrder{Status: "pending", Currency: s.gooCurrency(), PricesIncludeTax: s.gooPricesIncludeTax(), CustomerID: customerID,
		Billing: map[string]string{}, Shipping: map[string]string{}, PaymentMethod: d.PaymentMethod, CustomerIP: clientIP(c),
		UserAgent: c.Request.UserAgent(), CustomerNote: d.OrderComments, CreatedVia: "checkout", Meta: map[string]any{}}
	for _, k := range gooAddressKeys {
		if v := d.Fields["billing_"+k]; v != "" {
			o.Billing[k] = v
		}
	}
	gooExtraBillingToOrder(o, d)
	if cart.NeedsShipping() {
		src := "billing_"
		if d.ShipToDifferent && s.gooOptString("ship_to_destination") != "billing_only" {
			src = "shipping_"
		}
		for _, k := range []string{"first_name", "last_name", "company", "address_1", "address_2", "city", "state", "postcode", "country"} {
			if v := d.Fields[src+k]; v != "" {
				o.Shipping[k] = v
			}
		}
		if src == "billing_" && o.Billing["phone"] != "" {
			o.Shipping["phone"] = o.Billing["phone"]
		}
	}
	if gw := s.gooGateway(d.PaymentMethod); gw != nil {
		o.PaymentMethodTitle = gw.Title()
	}
	if !cart.NeedsPayment() {
		o.PaymentMethod, o.PaymentMethodTitle = "", ""
	}
	o.Items, o.CartHash = s.gooOrderItemsFromCart(ctx, cart), gooCartHash(cart.sess.Data.Cart)
	s.gooApplyAttribution(c, o)
	o.DiscountTotal, o.DiscountTax = cart.DiscountTotal, cart.DiscountTax
	o.ShippingTotal, o.ShippingTax = cart.ShippingTotal, cart.ShippingTax
	o.CartTax = gooRound(gooSumTaxes(cart.Taxes), s.gooDecimals())
	o.TotalTax, o.Total = cart.TotalTax, cart.Total
	for _, h := range gooCheckoutHooks {
		if err := h(s, ctx, cart, o); err != nil {
			return nil, err
		}
	}
	var releases []func()
	undo := func() {
		for _, r := range releases {
			r()
		}
	}
	for _, h := range gooCheckoutReserveHooks {
		release, err := h(s, ctx, cart, o)
		if err != nil {
			undo()
			return nil, err
		}
		if release != nil {
			releases = append(releases, release)
		}
	}
	if s.gooContractsOn() { // accepted: gooValidateCheckout
		s.gooContractsAccept(ctx, o)
	}
	// The Store API's checkout-draft order becomes this order (it keeps its id and creation date). Its
	// items are replaced by the cart's: the cart may have changed since the draft was saved, and the
	// totals above come from the cart.
	// A draft that is no longer one was placed by another checkout of this session. Just placed (a
	// double submit read the session before the first one cleared the key): that is the order being
	// placed, not a reason to place a second one from the same cart. Placed a while ago and still unpaid
	// with the same cart (a declined card, a cancelled payment page; a concurrent request can have
	// written the old key back into the session): a retry, which reuses it like the awaiting order
	// below. A draft that is gone (the daily cleanup) is simply replaced by a new order.
	fromDraft := false
	if sess := cart.sess; sess != nil && sess.Data.Extra[gooDraftKey] != nil {
		d, err := s.gooGetOrder(ctx, gooInt(sess.Data.Extra[gooDraftKey]))
		delete(sess.Data.Extra, gooDraftKey)
		sess.touch()
		if err == nil && d.Status != "checkout-draft" {
			retry := (d.Status == "failed" || (d.Status == "pending" && time.Since(d.DateModified) > gooDraftRetryAfter)) && gooReusableOrder(d, o)
			if !retry {
				undo()
				return nil, errGooOrderInProgress
			}
			sess.Data.OrderAwaitingPayment = d.ID
			err = errGooDraftPlaced // not adopted as a draft: the awaiting-order reuse below takes it
		}
		if err == nil {
			o.ID, o.OrderKey, o.DateCreated = d.ID, d.OrderKey, d.DateCreated
			fromDraft = true
		}
	}
	// WC_Checkout::create_order(): an unpaid order from the previous attempt with the same cart is
	// reused, so a declined card does not leave one order per retry.
	reused := false
	var prevModified time.Time
	if o.ID == 0 && cart.sess != nil && cart.sess.Data.OrderAwaitingPayment != 0 {
		if prev, err := s.gooGetOrder(ctx, cart.sess.Data.OrderAwaitingPayment); err == nil && gooReusableOrder(prev, o) {
			o.ID, o.OrderKey, o.DateCreated = prev.ID, prev.OrderKey, prev.DateCreated
			prevModified = prev.DateModified
			reused = true
		}
	}
	// The reads above are not a claim: sessions are not locked, so a double submit (or a retried
	// request) runs this twice for the same draft or awaiting order, each with its own reserved gift
	// card and points. The claim is made in the save's transaction, so only one request adopts the
	// order; the other undoes its reservations instead of saving over the winner's order.
	err := pgx.BeginFunc(ctx, s.store.Pool, func(tx pgx.Tx) error {
		switch {
		case fromDraft:
			ok, err := s.gooClaimDraftTx(ctx, tx, o.ID)
			if err != nil {
				return err
			}
			if !ok {
				var exists bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM goo_orders WHERE id = $1)`, o.ID).Scan(&exists); err != nil {
					return err
				}
				if exists {
					return errGooOrderInProgress
				}
				// Deleted by the daily cleanup between the read and the claim: a new order replaces it.
				o.ID, o.OrderKey, o.DateCreated = 0, "", time.Time{}
			}
		case reused:
			ok, err := s.gooClaimAwaitingOrderTx(ctx, tx, o.ID, prevModified)
			if err != nil {
				return err
			}
			if !ok {
				return errGooOrderInProgress
			}
		}
		return s.gooSaveOrderTx(ctx, tx, o, o.ID == 0 || reused || fromDraft)
	})
	if err != nil {
		undo()
		return nil, err
	}
	if reused {
		_ = s.gooAddOrderNote(ctx, o, "Order updated for a new payment attempt.", false, "")
		return o, nil
	}
	_ = s.gooAddOrderNote(ctx, o, "Order created.", false, "")
	s.gooFire(ctx, "order_created", o)
	return o, nil
}

// errGooInvalidCartLine refuses an order with a line no cart operation should have produced.
var errGooInvalidCartLine = errors.New("Sorry, an item in your cart is not valid. Please review your cart and try again.")

// gooCheckOrderLines is the last check before a calculated cart becomes an order: every line has a
// quantity within 1…gooMaxLineQty and a subtotal and total that are finite and not negative, and
// the cart total is finite and not negative. Calculate already drops such lines; an order is never
// placed with one (a negative line lowers the total, down to a free order that skips payment, and a
// NaN or infinite amount would reach the gateway or the free-order branch as a number no one charged).
func (s *Server) gooCheckOrderLines(cart *gooCart) error {
	dp := s.gooDecimals()
	for _, it := range cart.Items {
		if it.product == nil || it.Quantity < 1 || it.Quantity > gooMaxLineQty ||
			!gooFiniteNonNeg(gooRound(it.LineSubtotal, dp)) || !gooFiniteNonNeg(gooRound(it.LineTotal, dp)) {
			return errGooInvalidCartLine
		}
	}
	if !gooFiniteNonNeg(cart.Total) {
		return errGooInvalidCartLine
	}
	if cart.Total > gooMaxOrderTotal {
		return errGooOrderTooLarge
	}
	return nil
}

// gooMaxOrderTotal caps an order total (in major units). Line quantities (gooMaxLineQty) times
// custom prices (paoMaxCustomPrice) could otherwise reach ~1e18, beyond what minor units carry
// exactly (gooMinorUnits) and beyond any real basket.
const gooMaxOrderTotal = 1e12

// errGooOrderTooLarge refuses a cart whose total exceeds gooMaxOrderTotal.
var errGooOrderTooLarge = errors.New("Sorry, the order total is too large. Please reduce the quantities in your cart and try again.")

// gooFiniteNonNeg reports whether v is a usable money amount: not NaN, not ±Inf, not negative.
func gooFiniteNonNeg(v float64) bool {
	return v >= 0 && !math.IsInf(v, 1)
}

// gooOrderItemsFromCart turns the calculated cart into order items.
func (s *Server) gooOrderItemsFromCart(ctx context.Context, cart *gooCart) []*gooOrderItem {
	var items []*gooOrderItem
	key := func(m map[int64]float64) map[string]float64 {
		out := map[string]float64{}
		for k, v := range m {
			out[itoa64(k)] = v
		}
		return out
	}
	for _, it := range cart.Items {
		meta := map[string]any{}
		for k, v := range it.Variation {
			meta[strings.TrimPrefix(k, "attribute_")] = v
		}
		for k, v := range it.Data {
			meta["_goo_"+k] = v
		}
		var display []any
		itemData := s.gooItemData(ctx, it)
		for _, kv := range itemData {
			display = append(display, map[string]any{"key": kv.Key, "value": kv.Value})
		}
		if len(display) > 0 {
			meta["_display"] = display
		}
		name := s.gooProductTitle(ctx, it.product)
		if it.product.Type == gooTypeVariation {
			if sum := s.gooVariationSummary(ctx, it.product); sum != "" {
				name += " - " + strings.Join(func() []string {
					var vals []string
					for _, kv := range itemData[:min(len(itemData), 3)] {
						vals = append(vals, kv.Value)
					}
					return vals
				}(), ", ")
			}
		}
		items = append(items, &gooOrderItem{Type: "line_item", Name: name, ProductID: it.ProductID, VariationID: it.VariationID,
			Quantity: float64(it.Quantity), TaxClass: it.TaxClass, Subtotal: gooRound(it.LineSubtotal, s.gooDecimals()), SubtotalTax: it.LineSubtotalTax,
			Total: gooRound(it.LineTotal, s.gooDecimals()), TotalTax: it.LineTax, Taxes: gooItemTaxes{Total: key(it.LineTaxes), Subtotal: key(it.LineSubtotalTaxes)}, Meta: meta})
	}
	for _, f := range cart.Fees {
		items = append(items, &gooOrderItem{Type: "fee", Name: f.Name, TaxClass: f.TaxClass, Total: f.Total, TotalTax: f.Tax,
			Taxes: gooItemTaxes{Total: key(f.Taxes)}, Meta: map[string]any{"_fee_id": f.ID}})
	}
	for i, pr := range cart.Packages {
		if pr.Chosen == nil {
			continue
		}
		r := pr.Chosen
		var names []string
		for _, it := range pr.Package.Items {
			names = append(names, fmt.Sprintf("%s &times; %d", s.gooProductTitle(ctx, it.product), it.Quantity))
		}
		meta := map[string]any{"method_id": r.MethodID, "instance_id": itoa64(r.InstanceID), "Items": strings.Join(names, ", "), "_package": float64(i)}
		for k, v := range r.Meta {
			meta[k] = v
		}
		items = append(items, &gooOrderItem{Type: "shipping", Name: r.Label, Total: r.Cost, TotalTax: gooSumTaxes(r.Taxes),
			Taxes: gooItemTaxes{Total: key(r.Taxes)}, Meta: meta})
	}
	for _, tt := range cart.TaxTotals() {
		r := s.gooTaxRateByID(ctx, tt.RateID)
		pct := 0.0
		if r != nil {
			pct = r.Rate
		}
		items = append(items, &gooOrderItem{Type: "tax", Name: tt.Code, Meta: map[string]any{"rate_id": float64(tt.RateID), "label": tt.Label,
			"compound": tt.Compound, "tax_amount": gooRound(cart.Taxes[tt.RateID], s.gooDecimals()), "shipping_tax_amount": gooRound(cart.ShippingTaxes[tt.RateID], s.gooDecimals()),
			"rate_percent": pct}})
	}
	for _, cp := range cart.Coupons() {
		items = append(items, &gooOrderItem{Type: "coupon", Name: cp.Code, Total: cart.CouponExTax[cp.Code], TotalTax: cart.CouponTax[cp.Code],
			Meta: map[string]any{"discount_amount": cart.CouponExTax[cp.Code], "discount_amount_tax": cart.CouponTax[cp.Code], "coupon_id": float64(cp.ID)}})
	}
	// Rounding each line (or leaving taxes unrounded when rounding at subtotal) can leave the lines a
	// cent away from the cart total the customer is charged. The difference goes on the last line.
	dp := s.gooDecimals()
	var lines, ships []*gooOrderItem
	for _, it := range items {
		switch it.Type {
		case "line_item":
			lines = append(lines, it)
		case "shipping":
			ships = append(ships, it)
		}
	}
	gooReconcileItemMoney(lines, cart.CartContentsTotal, cart.CartContentsTax, cart.Subtotal, cart.SubtotalTax, dp)
	gooReconcileItemMoney(ships, cart.ShippingTotal, cart.ShippingTax, 0, 0, dp)
	return items
}

// gooReconcileItemMoney rounds item amounts to dp and moves the leftover cents onto the last item so
// the lines add up to the cart totals (wantTotal / wantTax, and the pre-discount subtotals).
func gooReconcileItemMoney(items []*gooOrderItem, wantTotal, wantTax, wantSub, wantSubTax float64, dp int) {
	if len(items) == 0 {
		return
	}
	var sumT, sumTax, sumS, sumSTax float64
	for _, it := range items {
		it.Total = gooRound(it.Total, dp)
		it.Subtotal = gooRound(it.Subtotal, dp)
		gooRoundTaxMap(it.Taxes.Total, dp)
		gooRoundTaxMap(it.Taxes.Subtotal, dp)
		if len(it.Taxes.Total) > 0 {
			it.TotalTax = gooRound(gooSumStringMap(it.Taxes.Total), dp)
		} else {
			it.TotalTax = gooRound(it.TotalTax, dp)
		}
		if len(it.Taxes.Subtotal) > 0 {
			it.SubtotalTax = gooRound(gooSumStringMap(it.Taxes.Subtotal), dp)
		} else {
			it.SubtotalTax = gooRound(it.SubtotalTax, dp)
		}
		sumT += it.Total
		sumTax += it.TotalTax
		sumS += it.Subtotal
		sumSTax += it.SubtotalTax
	}
	last := items[len(items)-1]
	taxed := last
	for i := len(items) - 1; i >= 0; i-- {
		if len(items[i].Taxes.Total) > 0 {
			taxed = items[i]
			break
		}
	}
	dT := gooRound(wantTotal-sumT, dp)
	dTax := gooRound(wantTax-sumTax, dp)
	dS := gooRound(wantSub-sumS, dp)
	dSTax := gooRound(wantSubTax-sumSTax, dp)
	if dT == 0 && dTax == 0 && dS == 0 && dSTax == 0 {
		return
	}
	last.Total = gooRound(last.Total+dT, dp)
	last.Subtotal = gooRound(last.Subtotal+dS, dp)
	taxed.TotalTax = gooRound(taxed.TotalTax+dTax, dp)
	taxed.SubtotalTax = gooRound(taxed.SubtotalTax+dSTax, dp)
	gooAdjustTaxMap(taxed.Taxes.Total, dTax, dp)
	gooAdjustTaxMap(taxed.Taxes.Subtotal, dSTax, dp)
}

func gooRoundTaxMap(m map[string]float64, dp int) {
	for k, v := range m {
		m[k] = gooRound(v, dp)
	}
}

func gooSumStringMap(m map[string]float64) float64 {
	var sum float64
	for _, v := range m {
		sum += v
	}
	return sum
}

func gooAdjustTaxMap(m map[string]float64, delta float64, dp int) {
	if len(m) == 0 || delta == 0 {
		return
	}
	key := ""
	for k := range m {
		if key == "" || k < key {
			key = k
		}
	}
	m[key] = gooRound(m[key]+delta, dp)
}

// gooOrderReceivedURL is WC_Order::get_checkout_order_received_url().
func (s *Server) gooOrderReceivedURL(ctx context.Context, o *gooOrder) string {
	return s.gooEndpointURL(ctx, "checkout", s.gooOptString("checkout_order_received_endpoint"), itoa64(o.ID)) + "?key=" + o.OrderKey
}

// gooOrderPayURL is WC_Order::get_checkout_payment_url().
func (s *Server) gooOrderPayURL(ctx context.Context, o *gooOrder) string {
	return s.gooEndpointURL(ctx, "checkout", s.gooOptString("checkout_pay_endpoint"), itoa64(o.ID)) + "?pay_for_order=true&key=" + o.OrderKey
}

// Customers -------------------------------------------------------------------------------------------

// gooCreateCustomer is wc_create_new_customer(): a user with the customer role.
func (s *Server) gooCreateCustomer(ctx context.Context, email, username, password string, fields map[string]string) (int64, error) {
	email = strings.TrimSpace(email)
	if _, err := mail.ParseAddress(email); err != nil || email == "" {
		return 0, fmt.Errorf("Please provide a valid email address.")
	}
	if _, err := s.store.UserByLoginOrEmail(ctx, email); err == nil {
		return 0, fmt.Errorf(`An account is already registered with your email address. <a href="#" class="showlogin">Please log in.</a>`)
	}
	username = strings.TrimSpace(username)
	if username == "" {
		username = s.gooGenerateUsername(ctx, email, fields["billing_first_name"], fields["billing_last_name"])
	}
	// validate_username(): the same rule as the core's registration and REST users.
	if !validUsername.MatchString(username) || len(username) > 60 {
		return 0, fmt.Errorf("Please enter a valid account username.")
	}
	if loginTaken, emailTaken, err := s.store.LoginOrEmailTaken(ctx, username, username); err != nil {
		return 0, err
	} else if loginTaken || (strings.Contains(username, "@") && emailTaken) {
		return 0, fmt.Errorf("An account is already registered with that username. Please choose another.")
	}
	generated := false
	if password == "" {
		password, generated = gooRandomKey(24), true
	} else if msg := s.adminsecPasswordProblem([]string{"customer"}, username, email, password); msg != "" { // Pursae Security password policy
		return 0, fmt.Errorf("%s", msg)
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return 0, err
	}
	display := strings.TrimSpace(fields["billing_first_name"] + " " + fields["billing_last_name"])
	if display == "" {
		display = username
	}
	id, err := s.store.CreateUser(ctx, store.NewUser{Login: username, Email: email, PasswordHash: hash, DisplayName: display, Role: "customer"})
	if err != nil {
		return 0, err
	}
	if u, err := s.store.UserByID(ctx, id); err == nil {
		s.pluginUserAction(ctx, "user_register", u)
		if u.Profile == nil {
			u.Profile = map[string]string{}
		}
		u.Profile["first_name"], u.Profile["last_name"] = fields["billing_first_name"], fields["billing_last_name"]
		_ = s.store.UpdateUserProfile(ctx, u)
	}
	s.gooFire(ctx, "customer_created", &gooNewCustomer{UserID: id, Email: email, Login: username, PasswordGenerated: generated})
	return id, nil
}

// gooNewCustomer is the argument of customer_created (the "new account" e-mail).
type gooNewCustomer struct {
	UserID            int64
	Email, Login      string
	PasswordGenerated bool
}

// gooGenerateUsername is wc_create_new_customer_username().
func (s *Server) gooGenerateUsername(ctx context.Context, email, first, last string) string {
	base := wp.SanitizeTitle(strings.TrimSpace(first + last))
	if base == "" {
		base, _, _ = strings.Cut(email, "@")
		base = wp.SanitizeTitle(base)
	}
	// sanitize_user( $username, true ): logins stay ASCII even when the slug keeps other scripts.
	base = strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			return r
		}
		return -1
	}, base)
	if base == "" {
		base = "customer"
	}
	name := base
	for i := 1; i < 1000; i++ {
		if _, err := s.store.UserByLoginOrEmail(ctx, name); err != nil {
			return name
		}
		name = fmt.Sprintf("%s%d", base, i)
	}
	return base + gooRandomKey(6)
}

// gooLoginCustomer logs a new customer in (wc_set_customer_auth_cookie()).
func (s *Server) gooLoginCustomer(c *gin.Context, userID int64) error {
	return s.loginUserCookie(c, userID, false)
}

// gooSaveCustomerAddresses stores the order's addresses as the customer's (billing_* / shipping_* meta).
func (s *Server) gooSaveCustomerAddresses(ctx context.Context, userID int64, o *gooOrder) {
	meta := map[string]any{"_goo_last_order": float64(o.ID), "_goo_last_active": float64(time.Now().Unix())}
	for _, k := range gooAddressKeys {
		if v := o.Billing[k]; v != "" {
			meta["billing_"+k] = v
		}
		if v := o.Shipping[k]; v != "" {
			meta["shipping_"+k] = v
		}
	}
	_ = s.gooSetUserMeta(ctx, userID, meta)
}

// gooSetUserMeta merges keys into a user's meta (update_user_meta for several keys).
func (s *Server) gooSetUserMeta(ctx context.Context, userID int64, meta map[string]any) error {
	raw, _ := json.Marshal(meta)
	_, err := s.store.Pool.Exec(ctx, `UPDATE users SET meta = coalesce(meta, '{}'::jsonb) || $2::jsonb WHERE id = $1`, userID, raw)
	return err
}

// gooLoginCustomer logs a customer in (wc_set_customer_auth_cookie()).
func (s *Server) loginUserCookie(c *gin.Context, userID int64, remember bool) error {
	sess, err := s.auth.Create(c, userID, remember, clientIP(c), c.Request.UserAgent())
	if err != nil {
		return err
	}
	s.setLoginCookie(c, sess.Token, remember, int(auth.SessionRemember.Seconds()))
	return nil
}

// gooReusableOrder reports whether prev (the session's order awaiting payment) can take the new
// attempt: still unpaid, same cart contents and same customer.
func gooReusableOrder(prev, next *gooOrder) bool {
	return (prev.Status == "pending" || prev.Status == "failed") && prev.CartHash != "" &&
		prev.CartHash == next.CartHash && prev.CustomerID == next.CustomerID
}
