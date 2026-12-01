package main

import "testing"

func TestGCFloorSize(t *testing.T) {
	for _, c := range []struct {
		env  string
		want int
	}{
		{"", gcFloorMB}, {"abc", gcFloorMB}, {"-1", gcFloorMB}, {"1025", gcFloorMB},
		{"0", 0}, {"24", 24}, {"1024", 1024},
	} {
		if got := gcFloorSize(c.env); got != c.want {
			t.Errorf("gcFloorSize(%q) = %d, want %d", c.env, got, c.want)
		}
	}
}
