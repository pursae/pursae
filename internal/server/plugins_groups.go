package server

import (
	"strings"

	"github.com/gin-gonic/gin"

	"wpgo/internal/webbuilder"
)

// pluginPurpose says what a built-in plugin is for in one plain sentence, and which group of the
// Add Plugins screen it sits in. The full description stays on the card under "Details".
type pluginPurpose struct{ Group, Brief string }

// The groups of Add Plugins › Pursae, in this order. The first holds what most new sites switch on.
var pluginGroups = []string{
	"Recommended to start with",
	"Pages and content",
	"Selling and community",
	"Visitors and advertising",
	"Speed, security and e-mail",
	"For developers",
}

var pluginPurposes = map[string]pluginPurpose{
	webbuilder.PluginSlug: {pluginGroups[0], "Build your pages by dragging and dropping ready-made sections."},
	gontactSlug:           {pluginGroups[0], "Let visitors write to you: put a contact form on any page."},
	seogoSlug:             {pluginGroups[0], "Help people find your site on Google and other search engines."},
	bmgrSlug:              {pluginGroups[0], "Keep a copy of the whole site, bring it back or move it to another address."},
	golylangSlug:          {pluginGroups[1], "Offer the site in more than one language."},
	flipbookSlug:          {pluginGroups[1], "Show a PDF as a booklet whose pages turn."},
	maintSlug:             {pluginGroups[1], "Show visitors a “coming soon” or “under maintenance” page while you work on the site."},
	"classic-editor":      {pluginGroups[1], "Write with the older editor, which looks like a word processor."},
	acfgoSlug:             {pluginGroups[1], "Add your own fields to posts and pages, such as a price, a date or a map."},
	gooSlug:               {pluginGroups[2], "Sell products: cart, checkout, orders, payments and shipping."},
	forumSlug:             {pluginGroups[2], "Give your visitors a place to ask, answer and discuss."},
	analyticsSlug:         {pluginGroups[3], "See how many people visit, where they come from and what they read."},
	gooikeSlug:            {pluginGroups[3], "Ask visitors for consent before cookies are used (GDPR, KVKK)."},
	pixelSlug:             {pluginGroups[3], "Connect ad accounts such as Meta, Google and TikTok to measure your ads."},
	"wpgo-cache":          {pluginGroups[4], "Make the pages of your site open faster."},
	asSlug:                {pluginGroups[4], "Protect the sign-in with one-time codes and stop password guessing."},
	msSlug:                {pluginGroups[4], "Make sure the e-mails your site sends arrive."},
	gocdnSlug:             {pluginGroups[4], "Keep images and files on a cloud storage service instead of your server."},
	hgSlug:                {pluginGroups[5], "Manage the content here and show it in your own app or website."},
}

// marketGroup is a titled run of cards on the Add Plugins screen.
type marketGroup struct {
	Title string
	Items []marketItem
}

// groupPursaePlugins puts the Pursae tab's cards under what they are for and gives each its one
// sentence. A language that has no translation of the sentence yet keeps the translated description.
func (s *Server) groupPursaePlugins(c *gin.Context, items []marketItem) []marketGroup {
	english := strings.HasPrefix(s.userLocale(c), "en") || s.userLocale(c) == ""
	by := map[string][]marketItem{}
	for _, it := range items {
		p, ok := pluginPurposes[it.Slug]
		if !ok {
			p.Group = pluginGroups[1]
		}
		if p.Brief != "" && (english || s.__(c, p.Brief) != p.Brief) {
			it.Brief = p.Brief
		}
		by[p.Group] = append(by[p.Group], it)
	}
	var out []marketGroup
	for _, g := range pluginGroups {
		if len(by[g]) > 0 {
			out = append(out, marketGroup{Title: g, Items: by[g]})
		}
	}
	return out
}
