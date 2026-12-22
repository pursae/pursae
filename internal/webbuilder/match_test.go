package webbuilder

import (
	"strings"
	"testing"
)

func TestMatchValue(t *testing.T) {
	for _, c := range []struct {
		match, value string
		has, want    bool
	}{
		{"set", "x", true, true}, {"set", "", false, false}, {"empty", "", false, true},
		{"is:New", " new ", true, true}, {"not:new", "old", true, true}, {"not:new", "", false, true},
		{"has:gar", "With Garden", true, true}, {"has:", "x", true, false},
		{"gt:10", "12.5", true, true}, {"gt:10", "abc", true, false}, {"lt:10", "9", true, true}, {"lt:10", "", false, false},
		{"boom:1", "1", true, false},
	} {
		if got := MatchValue(c.match, c.value, c.has); got != c.want {
			t.Errorf("MatchValue(%q, %q) = %v", c.match, c.value, got)
		}
	}
}

func TestShowIfValidation(t *testing.T) {
	check := func(c ShowIf) int {
		v := &validator{}
		v.style(&SectionStyle{ShowIf: &c}, "/style")
		return len(v.errs)
	}
	if n := check(ShowIf{What: "field", Field: "price", Op: "gt", Value: "10"}); n != 0 {
		t.Errorf("a valid check has %d errors", n)
	}
	for name, c := range map[string]ShowIf{"what": {What: "user", Op: "set"}, "op": {What: "field", Op: "regex"}, "field": {What: "field", Field: "a b", Op: "set"},
		"value": {What: "field", Field: "a", Op: "is", Value: strings.Repeat("x", MaxMatchRunes+1)}} {
		if check(c) == 0 {
			t.Errorf("%s: an invalid check was accepted", name)
		}
	}
}
