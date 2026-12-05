package server

// Twenty Twenty-Three 1.7, a bundled block theme with no Go-template port, rendered only through its
// block templates like Twenty Twenty-Four (theme_twentytwentyfour.go). It has no functions.php.

const tt3Version = "1.7"

func init() {
	registerTheme(&Theme{
		Slug: "twentytwentythree", Name: "Twenty Twenty-Three", Version: tt3Version,
		Description: "Twenty Twenty-Three is designed to take advantage of the new design tools introduced in WordPress 6.1. With a clean, blank base as a starting point, this default theme includes ten diverse style variations created by members of the WordPress community. Whether you want to build a complex or incredibly simple website, you can do it quickly and intuitively through the bundled styles or dive into creation and full customization yourself.",
		Author:      "the WordPress team", AuthorURI: "https://wordpress.org", ThemeURI: "https://wordpress.org/themes/twentytwentythree",
		Tags: []string{"One Column", "Custom Colors", "Custom Menu", "Custom Logo", "Editor Style", "Featured Images", "Full Site Editing",
			"Block Patterns", "RTL Language Support", "Sticky Post", "Threaded Comments", "Translation Ready", "Wide Blocks", "Block Styles",
			"Style Variations", "Accessibility Ready", "Blog", "Portfolio", "News"},
		Screenshot:         "screenshot.png",
		Supports:           blockThemeSupports(),
		Templates:          map[string]string{"blank": "Blank", "blog-alternative": "Blog (Alternative)", "404": "404"},
		Patterns:           "patterns.json",
		BlockStyles:        []string{},
		BlockTemplatesOnly: true,
		Head:               blockThemeHead(nil),
	})
}
