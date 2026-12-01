package server

import (
	"testing"

	"wpgo/internal/lazyre"
)

// Package-level regexps compile on first use (internal/lazyre), so a bad pattern would no longer stop
// start-up. This compiles every pattern declared by any package the server links in, so a typo still
// fails CI.
func TestAllLazyRegexpsCompile(t *testing.T) {
	all := lazyre.All()
	if len(all) < 300 {
		t.Fatalf("only %d lazy patterns registered; the package-level regexps moved to internal/lazyre", len(all))
	}
	for _, re := range all {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("pattern %q does not compile: %v", re.Expr(), r)
				}
			}()
			_ = re.Regexp()
		}()
	}
}
