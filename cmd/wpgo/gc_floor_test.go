package main

import (
	"os"
	"testing"
)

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

// init runs before the tests, so the default floor is allocated unless PURSAE_GC_FLOOR_MB turned it off.
func TestGCFloorAllocated(t *testing.T) {
	if want := gcFloorSize(os.Getenv("PURSAE_GC_FLOOR_MB")) << 20; gcFloorBytes() != want {
		t.Errorf("floor is %d bytes, want %d", gcFloorBytes(), want)
	}
}
