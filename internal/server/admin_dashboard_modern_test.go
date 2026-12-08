package server

import (
	"context"
	"strings"
	"testing"
)

// The Pursae Modern dashboard has the Screen Options (one checkbox per box) and Help tabs of every screen.
func TestModernDashboardScreenMeta(t *testing.T) {
	base, c, srv := gooSite(t)
	ctx := context.Background()
	u, err := srv.store.UserByLoginOrEmail(ctx, "admin")
	if err != nil || u == nil {
		t.Fatalf("admin user: %v", err)
	}
	if err := srv.forumSetUserMeta(ctx, u.ID, map[string]any{"pursae_admin_theme": "pursae-modern"}); err != nil {
		t.Fatal(err)
	}
	_, body, _ := get(t, c, base+"/wp-admin/")
	if !strings.Contains(body, `class="wrap pm-home"`) {
		t.Fatal("not the Pursae Modern dashboard")
	}
	for _, want := range []string{`id="show-settings-link"`, `id="contextual-help-link"`, `data-pm-home-box="attention"`, `data-pm-box="attention"`, "The Dashboard is the first screen"} {
		if !strings.Contains(body, want) {
			t.Errorf("dashboard lacks %q", want)
		}
	}
}
