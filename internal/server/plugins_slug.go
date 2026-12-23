package server

import (
	"strings"

	"wpgo/internal/webbuilder"
)

// Plugins screen links show a few built-in plugins under their visible name; the stored slug
// (active plugins, settings, option keys) keeps the old one.

// pluginURLSlugs maps a stored slug to the slug its Plugins screen links show.
var pluginURLSlugs = map[string]string{webbuilder.PluginSlug: "web-builder"}

// pluginAliases are the names the built-in plugins carry on the screens, accepted by the command line
// and the REST API (so the MCP tools too) next to the stored slugs.
var pluginAliases = map[string]string{
	"pursae-web-builder":    webbuilder.PluginSlug,
	"pursae-cache":          "wpgo-cache",
	"pursae-smtp":           msSlug,
	"pursae-contact-form":   gontactSlug,
	"pursae-custom-fields":  acfgoSlug,
	"pursae-multi-language": golylangSlug,
	"pursae-maintenance":    maintSlug,
	"pursae-backup-manager": bmgrSlug,
	"pursae-seo":            seogoSlug,
	"pursae-cookie":         gooikeSlug,
	"pursae-pixel":          pixelSlug,
	"pursae-commerce":       gooSlug,
	"pursae-security":       asSlug,
	"pursae-cdn":            gocdnSlug,
	"pursae-headless":       hgSlug,
}

// pluginAlias is the visible name of a built-in plugin ("" when it has none).
func pluginAlias(slug string) string {
	for name, stored := range pluginAliases {
		if stored == slug {
			return name
		}
	}
	return ""
}

// pluginNamed finds the row a name stands for: a stored slug first (an installed package may carry
// one of the names below), then the slug of a Plugins screen link or a visible name.
func pluginNamed(rows []pluginRow, name string) (pluginRow, bool) {
	name = strings.TrimSpace(name)
	for _, slug := range []string{name, pluginSlugFromURL(name), pluginAliases[name]} {
		for _, r := range rows {
			if slug != "" && r.Slug == slug {
				return r, true
			}
		}
	}
	return pluginRow{}, false
}

// pluginURLSlug is a plugin's slug as Plugins screen links show it.
func pluginURLSlug(slug string) string {
	if u, ok := pluginURLSlugs[slug]; ok {
		return u
	}
	return slug
}

// pluginSlugFromURL maps a slug from a Plugins screen link back to the stored one.
func pluginSlugFromURL(slug string) string {
	for stored, u := range pluginURLSlugs {
		if slug == u {
			return stored
		}
	}
	return slug
}
