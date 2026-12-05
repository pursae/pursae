package server

import (
	"math"
	"testing"
)

func TestGooFiniteNonNeg(t *testing.T) {
	for _, c := range []struct {
		v    float64
		want bool
	}{
		{0, true},
		{12.5, true},
		{1e12 * gooMaxLineQty, true},
		{-0.01, false},
		{math.NaN(), false},
		{math.Inf(1), false},
		{math.Inf(-1), false},
	} {
		if got := gooFiniteNonNeg(c.v); got != c.want {
			t.Errorf("gooFiniteNonNeg(%v) = %v, want %v", c.v, got, c.want)
		}
	}
}

// A customer-entered amount at the cap, times the largest quantity, stays finite: no line total
// built from a custom_price add-on can overflow to +Inf (and Inf-Inf to NaN) any more.
func TestPaoMaxCustomPriceCannotOverflow(t *testing.T) {
	if v := paoMaxCustomPrice * float64(gooMaxLineQty) * 100; math.IsInf(v, 0) || math.IsNaN(v) {
		t.Fatalf("paoMaxCustomPrice*gooMaxLineQty overflows: %v", v)
	}
}
