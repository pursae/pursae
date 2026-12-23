package server

import (
	"context"
	"strings"
	"sync"
)

// userNames are the names people typed that a request put into store markup: products, attributes
// and their values, categories, shipping rates, addresses. gooL10n translates the finished markup, where
// a size "M" or a product called "Orders" reads like a message of the store; a text that is one of
// these names stays as it was typed.
type userNames struct {
	mu  sync.Mutex
	set map[string]bool
}

type userNamesKey struct{}

// withUserNames starts the collection for one request (requestOrigin).
func withUserNames(ctx context.Context) context.Context {
	return context.WithValue(ctx, userNamesKey{}, &userNames{})
}

// noteUserNames records names. The names Pursae gives itself (a new "Flat rate", the
// "Uncategorized" category) are the store's words and stay translatable.
func noteUserNames(ctx context.Context, names ...string) {
	u, _ := ctx.Value(userNamesKey{}).(*userNames)
	if u == nil {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	for _, n := range names {
		if n = userNameTrim(n); n == "" || n == "Uncategorized" || gooStockShippingTitle(n) {
			continue
		}
		if u.set == nil {
			u.set = map[string]bool{}
		}
		u.set[n] = true
	}
}

// userNameTrim drops what the markup puts around a name: "Size:", "/ Shirts".
func userNameTrim(s string) string {
	return strings.Trim(s, " \u00a0\t\r\n:/›»")
}

func gooStockShippingTitle(n string) bool {
	for _, d := range gooShippingMethods {
		if d != nil && d.Title == n {
			return true
		}
	}
	return false
}

// keep reports whether a text of the page is a recorded name, or a list of them ("Red, M").
func (u *userNames) keep(text string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.set) == 0 {
		return false
	}
	text = userNameTrim(text)
	if u.set[text] {
		return true
	}
	parts := strings.Split(text, ", ")
	for _, p := range parts {
		if !u.set[userNameTrim(p)] {
			return false
		}
	}
	return true
}

// userNamesKeep is the request's keep function for i18n.TranslateHTMLKeep (nil without names).
func userNamesKeep(ctx context.Context) func(string) bool {
	if u, _ := ctx.Value(userNamesKey{}).(*userNames); u != nil {
		return u.keep
	}
	return nil
}
