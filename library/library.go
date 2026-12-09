// Package library embeds the themes of the theme library that carry Pursae Web Builder parts
// (theme.json "web_builder"). The library itself comes from Pursae Manager; these copies keep the
// Web Builder's first-run choice and its Theme Library from being empty on a site whose Manager
// does not list them (yet), is unreachable or is switched off (internal/server/theme_library.go,
// builtinWBThemes).
//
// Only the five original builder themes are embedded (embed.go): the classic themes' Web Builder
// sites (theme.json "web_builder_site", tools/themesite) come with their packages from the library.
package library

import "io/fs"

// BuilderThemes is one theme package directory per slug (fernwood/theme.json, …).
func BuilderThemes() fs.FS {
	sub, err := fs.Sub(builderThemes, "themes")
	if err != nil {
		panic(err)
	}
	return sub
}
