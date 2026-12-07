package server

import (
	"net/url"
	"testing"
)

// The language switcher of an archive keeps only the archive's own query variables: other request
// parameters (tokens, tracking ids) are not reflected into every language link.
func TestPllArchiveQuery(t *testing.T) {
	q, _ := url.ParseQuery("s=hello+world&token=SECRET&utm_source=x&paged=2")
	if got := pllArchiveQuery(q); got != "paged=2&s=hello+world" {
		t.Errorf("pllArchiveQuery = %q", got)
	}
	if got := pllArchiveQuery(url.Values{"key": {"v"}}); got != "" {
		t.Errorf("unknown parameter kept: %q", got)
	}
}
