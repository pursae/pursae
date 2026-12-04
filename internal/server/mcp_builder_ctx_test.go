package server

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"

	"wpgo/internal/webbuilder"
	"wpgo/web"
)

// The builder tools stop with their request: once it has ended, the site settings and the sections
// are not built (so nothing is saved without them), and the same renderer keeps working for live
// requests afterwards.
func TestMCPBuilderStopsWithTheRequest(t *testing.T) {
	bundle, err := fs.ReadFile(web.FS(""), webbuilder.EmbedDir+"/"+webbuilder.RenderFile)
	if err != nil {
		t.Skip("this build has no server render bundle")
	}
	r, err := webbuilder.NewServerRenderer(bundle, 1) // a fresh renderer: nothing cached yet
	if err != nil {
		t.Fatal(err)
	}
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	if site, err := mcpSite(ended, r, nil, nil); !errors.Is(err, context.Canceled) || site != nil {
		t.Fatalf("site settings for an ended request: %v %v", site, err)
	}
	specs := []any{map[string]any{"kind": "hero"}}
	if secs, _, _, err := mcpCreateSections(ended, r, specs, ""); err == nil || !strings.Contains(err.Error(), context.Canceled.Error()) || secs != nil {
		t.Fatalf("sections for an ended request: %v %v", secs, err)
	}
	live := context.Background()
	site, err := mcpSite(live, r, nil, nil)
	if err != nil || len(site) == 0 {
		t.Fatalf("site settings for a live request after an ended one: %v %v", site, err)
	}
	secs, _, _, err := mcpCreateSections(live, r, specs, "")
	if err != nil || len(secs) != 1 || secs[0]["kind"] != "hero" {
		t.Fatalf("sections for a live request after an ended one: %v %v", secs, err)
	}
}
