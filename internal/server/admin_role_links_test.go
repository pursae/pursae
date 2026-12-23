package server

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"wpgo/internal/store"
)

// The Dashboard and Tools link only to screens the user may open.
func TestDashboardLinksFollowTheRole(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	draftless := &store.Post{Type: "post", AuthorID: 1, Title: "Admin post", Content: "<p>x</p>", Status: "publish", CommentStatus: "open", PingStatus: "closed", Format: "standard", Meta: map[string]any{}}
	if err := srv.store.InsertPost(ctx, draftless); err != nil {
		t.Fatal(err)
	}
	if err := srv.store.InsertComment(ctx, &store.Comment{PostID: draftless.ID, AuthorName: "Reader", AuthorEmail: "r@example.test", Content: "Nice", Type: "comment", Status: "approved"}); err != nil {
		t.Fatal(err)
	}
	link := regexp.MustCompile(`href="(/wp-admin/[^"#]*)"`)
	for _, theme := range []string{"classic", "modern"} {
		for _, role := range []string{"administrator", "editor", "author", "contributor"} {
			rc := hgSecondUser(t, srv, ts.URL, role+"-"+theme, role)
			if u, err := srv.store.UserByLoginOrEmail(ctx, role+"-"+theme); err != nil {
				t.Fatal(err)
			} else if _, err := srv.store.Pool.Exec(ctx, `UPDATE users SET meta = meta || jsonb_build_object('pursae_admin_theme', $2::text) WHERE id = $1`, u.ID, theme); err != nil {
				t.Fatal(err)
			}
			for _, page := range []string{"/wp-admin/", "/wp-admin/tools"} {
				code, body, _ := get(t, rc, ts.URL+page)
				if code != http.StatusOK {
					t.Errorf("%s %s: %d", role, page, code)
					continue
				}
				if role != "administrator" && strings.Contains(body, "Site Health Status") {
					t.Errorf("%s sees the Site Health box", role)
				}
				if menu := strings.Contains(body, `id="menu-tools"`); menu != (role == "administrator") {
					t.Errorf("%s (%s): Tools menu %v", role, theme, menu)
				}
				for _, m := range link.FindAllStringSubmatch(body, -1) {
					to := strings.ReplaceAll(m[1], "&amp;", "&")
					if strings.Contains(to, "_wpnonce") || strings.Contains(to, "action=logout") || strings.Contains(to, "welcome=") {
						continue
					}
					if code, _, _ := get(t, rc, ts.URL+to); code == http.StatusForbidden {
						t.Errorf("%s (%s) %s links to %s: 403", role, theme, page, to)
					}
				}
			}
		}
	}
}
