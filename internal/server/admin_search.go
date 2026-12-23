package server

// adminTask is an everyday task or setting the admin search (Cmd/Ctrl+K, partials/admin-menu.html)
// finds under the words people use for it, beside the menu pages it lists by name.
type adminTask struct {
	Label string
	Slug  string // the screen, with the field's id behind #
	In    string // the menu page it belongs to: the task is offered only while that page is in the menu
	Words string // more words that find it, translated as one list like every other text
}

// adminTasks are offered by what the menu holds, so the user's role, the theme and the active plugins
// decide; of two entries with one label the first whose page is there counts.
var adminTasks = []adminTask{
	{"Site title and tagline", "options-general#blogname", "options-general", "site name, heading, slogan, brand"},
	{"Site language", "options-general#WPLANG", "options-general", "language, translation, Turkish, English"},
	{"Time zone, date and time format", "options-general#timezone_string", "options-general", "clock, hour, time, date, calendar"},
	{"Administration e-mail address", "options-general#new_admin_email", "options-general", "e-mail, mail, contact, notification"},
	{"Logo and site icon", "customize", "customize", "logo, favicon, icon, brand"},
	{"Logo and site icon", "site-editor", "site-editor", "logo, favicon, icon, brand"},
	{"Logo and site icon", "themes?page=web-builder-templates", "themes?page=web-builder-templates", "logo, favicon, icon, brand"},
	{"Header and footer", "themes?page=web-builder-templates", "themes?page=web-builder-templates", "header, footer, top bar, phone number, telephone, social media"},
	{"Header and footer", "site-editor", "site-editor", "header, footer, top bar, phone number, telephone, social media"},
	{"Header and footer", "customize", "customize", "header, footer, top bar, phone number, telephone, social media"},
	{"Colours and fonts", "options-general?page=web-builder", "options-general?page=web-builder", "colour, color, font, typeface, design, style, background"},
	{"Colours and fonts", "site-editor", "site-editor", "colour, color, font, typeface, design, style, background"},
	{"Colours and fonts", "customize", "customize", "colour, color, font, typeface, design, style, background"},
	{"Choose the home page", "options-reading#page_on_front", "options-reading", "home page, front page, start page, blog page, main page"},
	{"Menu links", "nav-menus", "nav-menus", "navigation, menu, links, header menu"},
	{"Contact details, about and other pages", "edit?post_type=page", "edit?post_type=page", "phone, telephone, address, map, opening hours, about us, contact"},
	{"Write a post", "post-new", "post-new", "blog, news, article, new post"},
	{"Add a page", "post-new?post_type=page", "post-new?post_type=page", "new page, create a page"},
	{"Upload pictures", "media-new", "media-new", "image, photo, picture, video, file, upload"},
	{"Contact form", "admin?page=wpcf7", "admin?page=wpcf7", "form, message, contact, enquiry"},
	{"Change my password", "profile#password", "profile", "password, login, sign in, security"},
	{"Language of my admin screens", "profile#locale", "profile", "language, admin language, my language"},
	{"Add a user", "user-new", "user-new", "user, member, author, editor, role, permission"},
	{"Show or hide the site in search engines", "options-reading#blog_public", "options-reading", "Google, search engine, SEO, index"},
	{"Links of posts and pages", "options-permalink", "options-permalink", "URL, link, slug, address, permalink"},
	{"Allow or close comments", "options-discussion#default_comment_status", "options-discussion", "comment, spam, moderation, approve"},
	{"Turn a feature on (plugins)", "plugins", "plugins", "plugin, extension, feature, shop, forum, form"},
	{"Change the theme", "themes", "themes", "theme, design, look, template"},
	{"Back up the site", "admin?page=backup-manager", "admin?page=backup-manager", "backup, restore, copy, move the site"},
	{"Update Pursae", "update-core", "update-core", "update, version, new release"},
	{"E-mail delivery", "admin?page=wp-mail-smtp", "admin?page=wp-mail-smtp", "SMTP, mail server, e-mails do not arrive"},
	{"Maintenance page", "admin?page=maintenance", "admin?page=maintenance", "under construction, coming soon, maintenance, close the site"},
	{"Privacy policy page", "options-privacy", "options-privacy", "privacy, cookie, personal data, GDPR"},
	{"Shop address and currency", "goocommerce?page=settings", "goocommerce?page=settings", "currency, lira, dollar, euro, store address, shop"},
	{"Payment methods", "goocommerce?page=settings&tab=checkout", "goocommerce?page=settings", "payment, credit card, bank transfer, cash on delivery"},
	{"Shipping prices", "goocommerce?page=settings&tab=shipping", "goocommerce?page=settings", "shipping, delivery, courier, cargo"},
	{"Tax rates", "goocommerce?page=settings&tab=tax", "goocommerce?page=settings", "tax, VAT"},
	{"Add a product", "post-new?post_type=product", "post-new?post_type=product", "product, item, price, stock"},
}

// Tasks are the admin search's tasks for this user's menu.
func (v adminView) Tasks() []adminTask {
	in := map[string]bool{}
	for _, top := range v.Menu {
		if top.Separator {
			continue
		}
		in[top.Slug] = true
		for _, sub := range top.Sub {
			in[sub.Slug] = true
		}
	}
	var out []adminTask
	taken := map[string]bool{}
	for _, t := range adminTasks {
		if in[t.In] && !taken[t.Label] {
			taken[t.Label] = true
			out = append(out, t)
		}
	}
	return out
}
