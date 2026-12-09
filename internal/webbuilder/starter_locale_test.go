package webbuilder

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A ready header made on the server speaks the site's language (patch 0027), and the runtime
// goes back to English afterwards.
func TestStarterLocale(t *testing.T) {
	bundle, err := os.ReadFile(filepath.Join("..", "..", "web", EmbedDir, RenderFile))
	if err != nil {
		t.Skip("no server render bundle (run make builder)")
	}
	r, err := NewServerRenderer(bundle, 1)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tr, err := r.Starter(ctx, TemplateHeader, "", "tr_TR")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(tr), "Bize ulaşın") {
		t.Errorf("Turkish header lacks its button text: %.400s", tr)
	}
	en, err := r.Starter(ctx, TemplateHeader, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(en), "Contact us") || strings.Contains(string(en), "Bize") {
		t.Errorf("English header after a Turkish one: %.400s", en)
	}
}
