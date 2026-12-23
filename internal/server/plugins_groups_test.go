package server

import (
	"html"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Every built-in plugin sits in a group of Add Plugins with one plain sentence, and has a visible name
// the command line accepts.
func TestPursaePluginGroups(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	for _, r := range srv.nativePluginRows() {
		p, ok := pluginPurposes[r.Slug]
		if !ok || p.Brief == "" || !slices.Contains(pluginGroups, p.Group) {
			t.Errorf("%s has no group or sentence: %+v", r.Slug, p)
		}
		if name := "pursae-" + strings.ReplaceAll(strings.ToLower(strings.TrimPrefix(r.Name, "Pursae ")), " ", "-"); strings.HasPrefix(r.Name, "Pursae ") {
			if got, ok := pluginNamed([]pluginRow{r}, name); !ok || got.Slug != r.Slug {
				t.Errorf("%s does not answer to %s", r.Slug, name)
			}
		}
	}
	_, body, _ := get(t, c, ts.URL+"/wp-admin/plugin-install")
	for _, want := range []string{`<h3 class="wpgo-plugin-group">Recommended to start with</h3>`, `<p class="wpgo-plugin-brief">Let visitors write to you: put a contact form on any page.</p>`} {
		if !strings.Contains(body, want) {
			t.Errorf("Add Plugins lacks %s", want)
		}
	}
	if strings.Index(body, "plugin-card-"+gontactSlug+" ") > strings.Index(body, "plugin-card-"+hgSlug+" ") {
		t.Error("the recommended plugins do not come first")
	}
	// The Installed Plugins screen says where the switched-off ones are.
	for q, want := range map[string]bool{"": true, "?plugin_status=inactive": true, "?plugin_status=active": false} {
		if _, body, _ := get(t, c, ts.URL+"/wp-admin/plugins"+q); strings.Contains(body, "wait under Add Plugin.") != want {
			t.Errorf("plugins%s: note about switched-off plugins %v", q, !want)
		}
	}
	// A library search still lists the cards without groups.
	if _, body, _ := get(t, c, ts.URL+"/wp-admin/plugin-install?tab=search&s=forum"); !strings.Contains(body, "plugin-card-"+forumSlug+" ") || strings.Contains(body, "wpgo-plugin-group") {
		t.Error("the plugin search lost its cards")
	}
}

// The everyday tasks of the admin search lead to screens that exist, and only those in the user's menu are there.
func TestAdminSearchTasks(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	on := func(slug string) {
		if err := srv.cliPluginAction(t.Context(), mustUser(t, srv, 1), "activate", slug, nil); err != nil {
			t.Fatalf("activate %s: %v", slug, err)
		}
	}
	for _, slug := range []string{gontactSlug, bmgrSlug, msSlug, maintSlug, gooSlug} {
		on(slug)
	}
	_, body, _ := get(t, c, ts.URL+"/wp-admin/")
	tasks := regexp.MustCompile(`<li data-in="([^"]+)"><a href="([^"]+)">([^<]+)</a><span>([^<]+)</span></li>`).FindAllStringSubmatch(body, -1)
	if len(tasks) < 25 {
		t.Fatalf("%d tasks in the admin search", len(tasks))
	}
	for _, m := range tasks {
		path, anchor, _ := strings.Cut(html.UnescapeString(m[2]), "#")
		code, page, _ := get(t, c, ts.URL+path)
		if code != http.StatusOK {
			t.Errorf("%s: %s answers %d", m[3], path, code)
		} else if anchor == "locale" {
			continue // the profile offers a language only when more than one is installed
		} else if anchor != "" && !strings.Contains(page, `id="`+anchor+`"`) {
			t.Errorf("%s: %s has no #%s", m[3], path, anchor)
		}
	}
}
