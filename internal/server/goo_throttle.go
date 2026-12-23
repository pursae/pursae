package server

import (
	"context"
	"html/template"
	"log/slog"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// gooThrottle counts failed attempts per key inside a sliding window (coupon guessing, order tracking).
type gooThrottle struct {
	mu    sync.Mutex
	max   int
	win   time.Duration
	fails map[string][]time.Time
}

func newGooThrottle(max int, win time.Duration) *gooThrottle {
	return &gooThrottle{max: max, win: win, fails: map[string][]time.Time{}}
}

func (t *gooThrottle) setMax(n int) {
	t.mu.Lock()
	t.max = n
	t.mu.Unlock()
}

func (t *gooThrottle) prune(key string, now time.Time) []time.Time {
	list := t.fails[key]
	i := 0
	for i < len(list) && now.Sub(list[i]) > t.win {
		i++
	}
	list = list[i:]
	if len(list) == 0 {
		delete(t.fails, key)
	} else {
		t.fails[key] = list
	}
	return list
}

// Blocked reports whether the key already used up its failed attempts.
func (t *gooThrottle) Blocked(key string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.prune(key, time.Now())) >= t.max
}

// Take records an attempt unless key has used up its attempts, in one step (parallel requests cannot
// all pass), and returns the function that takes it back.
func (t *gooThrottle) Take(key string) (undo func(), ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	list := t.prune(key, now)
	if len(list) >= t.max {
		return nil, false
	}
	t.fails[key] = append(list, now)
	t.bound(now)
	return func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		if l := t.fails[key]; len(l) > 0 {
			t.fails[key] = l[:len(l)-1]
		}
	}, true
}

// Fail records a failed attempt.
func (t *gooThrottle) Fail(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	t.prune(key, now)
	t.fails[key] = append(t.fails[key], now)
	t.bound(now)
}

// bound limits the memory: it drops idle keys.
func (t *gooThrottle) bound(now time.Time) {
	if len(t.fails) > 10000 {
		for k := range t.fails {
			t.prune(k, now)
		}
	}
}

var (
	gooCouponThrottle   = newGooThrottle(10, 10*time.Minute)
	gooTrackingThrottle = newGooThrottle(5, 10*time.Minute)
	gooOrderGetThrottle = newGooThrottle(20, 10*time.Minute)
)

const gooThrottledMsg = "Too many attempts. Please try again in a few minutes."

// gooGuestCheckoutThrottles holds each server's per-IP limits on the checkouts of guests: a guest needs
// no account, so without them one client can flood the orders table and the stock holds or try out
// stolen cards. Orders that went through and failed attempts (payment refused, sold out, coupon used up)
// are counted apart: customers behind one address (a mobile network, an office) do not use up each
// other's orders, and trying cards stays as limited as before. Kept per server so one test's checkouts
// do not use up another's.
var gooGuestCheckoutThrottles sync.Map // *Server -> *gooGuestLimits

const (
	gooGuestWindow   = 10 * time.Minute
	gooGuestFailures = 10
	// gooGuestLimitOption is when a guest was last refused: the Orders screen shows it for a day.
	gooGuestLimitOption = "guest_limit_hit"
)

type gooGuestLimits struct {
	placed, failed *gooThrottle
	fixed          bool // the limit is not read from the settings (tests)
	reported       time.Time
	mu             sync.Mutex
}

func (s *Server) gooGuestCheckoutLimits() *gooGuestLimits {
	v, ok := gooGuestCheckoutThrottles.Load(s)
	if !ok {
		v, _ = gooGuestCheckoutThrottles.LoadOrStore(s, &gooGuestLimits{placed: newGooThrottle(30, gooGuestWindow), failed: newGooThrottle(gooGuestFailures, gooGuestWindow)})
	}
	l := v.(*gooGuestLimits)
	if !l.fixed {
		n := int(gooNum(s.gooOpt("guest_checkout_limit")))
		l.placed.setMax(min(max(n, 1), 1000))
	}
	return l
}

// gooGuestCheckoutStart counts a guest's checkout; ok is false when the limit is reached. done tells
// whether the order went through. Until then the attempt counts as an order and as a failure, so
// checkouts sent at the same time stay within both limits.
func (s *Server) gooGuestCheckoutStart(ctx context.Context, ip string) (done func(placed bool), ok bool) {
	l := s.gooGuestCheckoutLimits()
	undoFailed, ok := l.failed.Take(ip)
	var undoPlaced func()
	if ok {
		if undoPlaced, ok = l.placed.Take(ip); !ok {
			undoFailed()
		}
	}
	if !ok {
		l.mu.Lock()
		report := time.Since(l.reported) > gooGuestWindow
		if report {
			l.reported = time.Now()
		}
		l.mu.Unlock()
		if report {
			slog.Warn("goo: guest checkout limit reached", "ip", ip)
			_ = s.gooSetOpts(context.WithoutCancel(ctx), map[string]any{gooGuestLimitOption: time.Now().Unix()})
		}
		return nil, false
	}
	return func(placed bool) {
		if placed {
			undoFailed()
		} else {
			undoPlaced()
		}
	}, true
}

// gooGuestLimitNotice tells the shop manager for a day that guests were refused.
func (s *Server) gooGuestLimitNotice() []notice {
	at := time.Unix(gooInt(s.gooOpt(gooGuestLimitOption)), 0)
	if time.Since(at) > 24*time.Hour {
		return nil
	}
	return []notice{{Type: "warning", Message: template.HTML(`<strong>Guest checkouts were refused because too many came from one network address.</strong> <span>If your customers share an address, raise the limit under <a href="/wp-admin/goocommerce?page=settings&amp;tab=account">Accounts &amp; Privacy</a>.</span>`)}}
}

// gooGiftCardThrottles is the per-IP limit on gift card codes that did not match (balance checks
// and applying one), so codes cannot be enumerated.
var gooGiftCardThrottles sync.Map // *Server -> *gooThrottle

func (s *Server) gooGiftCardThrottle() *gooThrottle {
	if t, ok := gooGiftCardThrottles.Load(s); ok {
		return t.(*gooThrottle)
	}
	t, _ := gooGiftCardThrottles.LoadOrStore(s, newGooThrottle(10, 10*time.Minute))
	return t.(*gooThrottle)
}

// gooApplyCouponLimited is cart.ApplyCoupon with a per-IP limit on failed attempts, so coupon codes
// cannot be guessed (classic form, AJAX and Store API all come through here).
func (s *Server) gooApplyCouponLimited(c *gin.Context, cart *gooCart, code string) error {
	ip := clientIP(c)
	if gooCouponThrottle.Blocked(ip) {
		return errGooThrottled
	}
	err := cart.ApplyCoupon(c.Request.Context(), code)
	if err != nil {
		gooCouponThrottle.Fail(ip)
	}
	return err
}

type gooThrottledError struct{}

func (gooThrottledError) Error() string { return gooThrottledMsg }

var errGooThrottled error = gooThrottledError{}

// gooDefaultCountry is the default customer country: the visitor's own (CDN geo header or the IP database) for the
// "Geolocate" options, the shop base country otherwise.
func (s *Server) gooDefaultCountry(c *gin.Context) string {
	if c != nil && c.Request != nil {
		if def := s.gooOptString("default_customer_address"); def == "geolocation" || def == "geolocation_ajax" {
			if cc := s.gooikeCountry(c); cc != "" {
				return cc
			}
		}
	}
	return s.gooBaseCountry()
}
