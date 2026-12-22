package memtrim

import (
	"testing"
	"time"
)

func TestWorth(t *testing.T) {
	const mb = 1 << 20
	for _, c := range []struct {
		name      string
		prev, cur usage
		want      bool
	}{
		{"quiet with garbage", usage{allocated: 100 * mb}, usage{101 * mb, 20 * mb, 60 * mb}, true},
		{"busy", usage{allocated: 100 * mb}, usage{900 * mb, 20 * mb, 60 * mb}, false},
		{"nothing to gain", usage{allocated: 100 * mb}, usage{101 * mb, 20 * mb, 30 * mb}, false},
	} {
		if got := worth(c.prev, c.cur, 20*time.Second); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	if u := read(); u.allocated == 0 || u.held == 0 {
		t.Errorf("the runtime metrics are gone: %+v", u)
	}
}
