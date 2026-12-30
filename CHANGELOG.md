# Changelog

All notable changes to Pursae are recorded here, in the [Keep a Changelog](https://keepachangelog.com/en/1.1.0/)
format; versions follow [Semantic Versioning](https://semver.org/). Entries start with 0.3.0; for 0.2.x and
older, see the [GitHub releases](https://github.com/pursae/pursae/releases).

Every pull request that changes behavior adds a line under **Unreleased**. Releasing moves those lines
under a new `## [x.y.z] - YYYY-MM-DD` heading, which `tools/release.sh` publishes as the release notes
(see [Publishing a release](docs/developer/operations/releases.md)).

## [Unreleased]

### Added

- Pursae Analytics: themes and plugins can show the most read posts with `GET /pursae/v1/analytics/popular`
  (`range`, `limit` and `type`). It is off until "Let themes and plugins show the most read posts" is on in
  Analytics › Settings, and the number of views stays with administrators.
  ([#379](https://github.com/pursae/pursae/issues/379))

## [0.9.2] - 2026-12-25

### Added

- Languages: a Navigation block can show another menu in each language (Languages › Settings › Navigation menus).
- Embeds: the address of an Instagram post or reel, a public Facebook post or video, and a Twitch video, clip or
  channel becomes a player, on the page and in the editor. The consent banner holds them back like the others.

### Fixed

- Pursae SEO: the posts list no longer takes many seconds on a site with thousands of posts when the Link Counter is
  on. All posts are read once, in a fraction of the time, and after a save only the saved post is read again. The
  counts of the filter views come from one query instead of five.
  ([#372](https://github.com/pursae/pursae/issues/372))
- SQLite: after going back from 0.9.x to an older release (the automatic rollback, "Reinstall version …" or an older
  program), posts, pages and products can be saved again and an older backup can be restored. The search index of 0.9.0
  used a function the older releases do not have. PostgreSQL sites were not affected.
- Backups: a backup of a site with an empty (`null`) setting can be restored. Dismissing a pending change of the
  administration e-mail address or the Web Builder's update notice, or removing a theme's demo content, left such a
  setting, and the whole restore stopped at it. Backups made earlier restore too.
- Languages: with "Detect browser language" on, the home page opens for visitors whose language the static front page is
  not translated into, or only as a draft. They were sent back and forth without end.
- Synced patterns: a text with overrides that holds a capital "İ" no longer leaves pieces of the old text on the page,
  and unusual letters no longer make every page that shows the pattern fail. The same mistake is fixed in link
  addresses that end in ".php", in the open tracking of e-mails and in plugins that change the page's HTML.
- Pursae SEO: with a language chosen in the admin bar, incoming links from posts in other languages count too, and a
  page load that was cut short no longer leaves wrong link counts for five minutes.

## [0.9.1] - 2026-12-24

### Fixed

- Cash on delivery: the fee is not charged when nothing is left to collect at the door. A gift card that covered the
  whole order also paid the fee, and a free order cost the fee alone.
- Store API: the pre-information form and the sales contract in the answer to `PUT /checkout` have the invoice fields
  the customer just sent. (The order had them already.)
- Forum: a weekly digest run that was cut short (a restart) left out up to 200 members. It now goes on with the next
  member, and still never writes to one twice.
- Forum: the one-click unsubscribe button of mail programs also works when the site sends through SendLayer, Mailgun,
  SendGrid, Postmark, SparkPost, Elastic Email, Resend, SMTP2GO or Mandrill. With Brevo, MailerSend, Zoho Mail,
  SMTP.com and Mailjet the link in the e-mail stays the way out.
- Languages: an address typed by hand into a Navigation block leads to the published translation of the post, page,
  category or tag it belongs to. Only links picked from the list did.
- REST API: error messages follow the reader's language, so the block editor, the Web Builder and the shop's cart no
  longer show English errors on a Turkish site. Programs that sign in with an application password, OAuth or a store
  key still get English unless they add `?_locale=user`; error codes are the same for everyone.
- Web Builder on phones: the top bar has the page switcher and the edit history, and shows when a save failed. Between
  768 and 1023 pixels the page switcher is there too.
- Web Builder: the page switcher and the theme library name pages, posts and template types in the user's language, and
  a template made from "Site parts" gets a title in that language.
- Plugins: activating or updating a plugin no longer fails with "plugin is not loaded" on a slow server. The check that
  carries changes to other instances every 10 seconds could unload a plugin while it was still being compiled.

## [0.9.0] - 2026-12-23

### Added

- **Shipment tracking**: the order screen takes the carrier and the tracking number of each parcel, can e-mail them
  to the customer, and shows them on the customer's order page and in the order e-mails. The carrier list (Turkish
  and international) is a setting; check the tracking addresses you use with a real number.
- Cash on delivery can have an extra fee. The customer sees it in the total before the order is placed.
- Settings › Accounts & Privacy: how many orders guests can place from one network address in 10 minutes. The
  Orders screen shows a notice when guests were refused.
- Turkish invoice fields at the checkout and in My account › Addresses (Settings › Accounts & Privacy, off by
  default): individual or company, identity number, tax office and tax number, checked by their check digits. They
  are on the order screen, the PDF invoice, the order object plugins get, and in the privacy export and erasure.
  iyzico gets the customer's identity number instead of a placeholder.
- **Sales contracts**, a new Commerce module: a pre-information form and a distance sales contract filled with the
  order's data, a consent box of their own at the checkout, and the accepted copy stored in the order and attached
  to the order e-mails as a PDF. The sample texts must be checked by a lawyer; the module asks customers only after
  you turn it on.
- Plugins can add billing fields and refuse a checkout (`woocommerce_billing_fields`,
  `woocommerce_after_checkout_validation`).
- The text beside the terms and conditions box can be edited.
- **Form entries**: the Contact menu shows how many entries came in since you last looked, the Entries screen lists
  the fields in the order of the form with name, e-mail and message first, and notes that an uploaded file itself
  is not stored.
- Contact forms can be created and duplicated in another language. Under Pursae Multi Language the ready-made
  messages of a form follow the language of the page; texts you wrote yourself stay as they are.
- The links of the comment moderation e-mail open the comment with a confirmation page (approve, trash, spam);
  nothing changes before the click there.
- The authenticator app can be set up on a site without e-mail. Backup codes come first and one has to be typed in
  before the app is asked for at login.
- Forum members choose the language of their e-mails when Pursae Multi Language is on.
- **Updates › Translations** names a chosen language whose pack is not on the server and installs it. The server
  also downloads it by itself, for example after a restore on a new server.
- **Subscribers have an account page.** On a site without Pursae Forum and Pursae Commerce a subscriber was sent to
  the home page and could neither change the password nor log out. `wp-login?action=account` now offers name,
  email, password and "Log out"; the comment form links to it. wp-admin stays closed to them.
- WordPress' own shortcodes work on the site: `[caption]`, `[gallery]`, `[audio]`, `[video]`, `[playlist]` and
  `[embed]`, and an address on a line of its own becomes a YouTube, Vimeo, Dailymotion, TikTok, Spotify or
  SoundCloud player. They were shown as raw text.
- The Accordion and Tabs blocks and "Enlarge on click" work on the site, with the keyboard too.
- Search finds words typed without their accents: "cicek" finds "çiçek", "cafe" finds "café". The last word also
  matches as the beginning of a word, in the forum search as well. **Migration `0122` writes the search index of
  every post again** (about 9 seconds for 10,000 long posts on PostgreSQL); the posts table is locked meanwhile,
  so update a large site at a quiet hour.
- Pursae Multi Language: the Language switcher block shows the languages on one line, and there is one for the
  Navigation block, with an optional submenu; both are also in the Site Editor.
- Web Builder: the Posts widget is available on pages (newest posts, or a query of your own), and a widget search
  without a result says so.
- The link field of a button finds pages and posts by name, lists the published popups, and can open the link in a
  new tab. A typed `#anchor` no longer closes the field.
- A popup can be opened by any button or link, on pages its display conditions do not name too; the new place "Only
  from a button or link" shows it nowhere else.
- **The editor's search (Cmd / Ctrl + K) finds every widget, the builder menu and settings**, also by other names
  and without accents ("carousel", "revisions", "light mode").
- **The Web Builder editor works on a phone**: the page and the panel take turns with a switch at the bottom,
  Publish stays visible and nothing runs over the edge.
- The editor opens in the mode (Simple or Studio) you used last.
- **The preview of a Web Builder draft shows the draft.** A page that was never published showed only its title;
  now the server draws your own saved draft, with a line that says visitors do not see it yet.
- **After a theme import the finished screen lists the buttons and links that lead to pages the site does not
  have**, with a link to the editor for each.
- **An imported HTML design no longer loses its forms silently.** The import names the forms that send to an
  address the site does not have, and "Connect the forms to Pursae" (ticked) binds them; MCP: `bind_forms`.
- Pursae Custom Fields: the terms of your own taxonomies can be chosen in the block editor, the classic editor,
  Quick Edit and Bulk Edit, are shown (and filtered) in the lists, and are in the REST API.
- Pursae Custom Fields: hierarchical post types have a parent, in the classic editor and the REST API; other types
  no longer show an empty "Page Attributes" box.
- For translators: a line whose key starts with "!" in `web/languages/wpgo-<locale>.json` corrects a WordPress or
  plugin language pack. A test visits all of Pursae's own admin screens and fails on a sentence without a Turkish
  translation.
- Old links keep working when addresses change: after another permalink structure or category base is chosen, or a
  parent page is renamed, visitors of the old address are sent to the new one. Settings › Permalinks can switch it
  off.
- The redirects list has Activate, Deactivate and Delete below each redirect. "410 Content Deleted" shows the
  theme's "not found" page in the site's language.
- **Forum: the weekly digest members can ask for is really sent**: Monday morning, the best topics of the week, in
  the member's language, with a one-click way out. Nothing is sent when there is nothing to read or while the site
  cannot send e-mail. Forums › Settings › Notifications switches it off and hides the choice.
- **Forum: moderators hear about posts that wait for them**: a number in the Forums menu, reported posts on the
  overview, and one e-mail (at most one an hour, can be switched off) for held and reported posts.
- Forum: "Block and remove all posts" for a spammer on the Members screen, for one member or many. The posts go to
  the spam and can be brought back.
- Pursae Cookie declares the cookies of Pursae Pixel's platforms and of order attribution by itself and deletes
  them when consent is withdrawn. The built-in descriptions of cookies follow the site language.
- Pursae Pixel and Pursae Cookie warn when the same tracking ID is active in both, which counts every page view
  twice.
- Pursae CDN can purge Cloudflare with the connection already set up in Pursae Cache.
- Tools › Export also writes contact forms and custom fields that hold lists, and Import reads them back. The
  screen says what is not in the file.
- `pursae export` writes the export file from the command line.
- The admin search (Cmd/Ctrl+K) finds everyday tasks and settings by the words people use, such as logo, phone,
  home page, colour, clock or language, and suggests some when nothing matches.

### Changed

- **REST API: deleting a user asks what happens to the content.** `DELETE /wp/v2/users/{id}` now needs `reassign`,
  as in WordPress: a user ID, or `false` to delete the posts and pages too. Without it nothing is deleted and the
  answer is a 400. The MCP tool `delete_user` works the same way and says so in its description.
- Guests can place 30 orders in 10 minutes from one address (10 before); failed attempts are counted apart and stay
  limited to 10.
- The product importer reads WooCommerce files with Turkish column titles, finds the delimiter by itself, reads
  files saved in a Windows character set, and takes "1.249" as 1249 where the dot separates thousands.
- PDF invoices and packing slips are in the customer's language, show every letter (Turkish ones and the lira sign
  were lost), and list the tax by rate. A setting prints that the document is not a tax invoice.
- The site's own e-mails (password reset, comments, new users, e-mail changes, privacy requests, security alerts,
  plugin problems, subscribers, weekly store summary) are written in the language of the person who gets them.
- Forum reply e-mails and their links are in the language of the member who reads them, not in that of the visitor
  who replied.
- **Backup Manager: "Pursae Commerce", "Contact forms" and "Page builder" hold their products, forms and
  templates.** Until now those are rows of "Posts, pages & taxonomy", and a backup of only such a part left them
  out without a word. Restoring the part puts them next to the site's other content. Older partial archives still
  restore, and the restore screen says what they lack.
- **`pursae backup` and `pursae media` stop when they would work on another uploads folder than the server**
  (started without `PURSAE_UPLOADS_DIR` in another folder).
- **New pages start with comments closed,** as in WordPress, in the editor, the REST API and the CLI.
- Automatic excerpts (lists, search results, feeds, REST) leave out shortcodes and blocks that hold no text, such
  as videos and accordions.
- REST: `content.rendered` runs shortcodes and embeds; the visitor's own cart, checkout and account stay as
  written.
- Turning Pursae Web Builder on or off on the Plugins screen asks first and says what visitors will see. You can
  keep your theme when you turn it on.
- Imported HTML pages no longer load the theme's and the block editor's styles.
- Publishing names the buttons that have no link and asks once whether to publish anyway.
- Form errors appear under the field they belong to, in the site's language; a file field says which types and what
  size it takes.
- The titles of the Team, Icon box and Content carousel widgets are headings (h3, or the tag you choose), so they
  follow the site's heading style.
- **A click in the Web Builder's widget panel adds the element it names.** "Button" used to add a whole call to
  action, "Tabs" three steps and "Input" a complete contact form. Now a heading, text, button, image, video,
  divider, spacer, accordion or tabs container goes alone into the selected container cell (or a new container),
  form fields join the selected custom form, and the ready sections stay under Ready blocks. The panel says where
  the next element goes.
- **One brand color.** `--wb-color-primary` is the site style's brand color while Primary has no value of its own,
  and Site settings and Settings › Web Builder say that these are CSS variables which ready-made sections do not
  use.
- **Popup and "Page not found" are cards in Theme Builder › Add New** instead of being hidden under "More template
  types".
- The publish notice names what was taken out for safety; a button without a link is no longer reported as unsafe
  content.
- **A colour that is none is refused.** The design tokens took any word (`koyumavi`) as a colour and dropped other
  mistakes without a word; the editor, Settings › Web Builder and the REST route now say which value is wrong.
- **Published pages load nothing from Unsplash.** Publishing downloads the sample photos a page still uses once
  into `uploads/web-builder/photos/` and serves them from the site; the hourly job `wb_photos` does the same for
  pages published before.
- Pursae Custom Fields: after deactivation its post types and taxonomies leave the site at once instead of at the
  next restart, and the Plugins screen names them. Nothing is deleted.
- Installing in another language: `pursae core install --locale=…` writes the sample content, date and time formats
  in that language, like the browser installer, and both set the time zone (Turkish: Europe/Istanbul; otherwise the
  browser's). Existing sites keep their setting.
- Settings › General shows the date formats as the site prints them.
- The Turkish translation covers nearly every text: about 4,200 were added or corrected across the admin, Pursae
  Commerce with all its modules, the plugins, order notes, SEO hints, Site Health, privacy tools and error
  messages. One word is used for one thing throughout.
- Dates in the admin follow the user's language everywhere, with its month names and order.
- Pursae SEO: the default titles (archives, search results, page not found, breadcrumbs, the line under feed
  entries) and the hints of the SEO and readability analysis appear in the site's or the user's language. Templates
  you changed stay as you wrote them.
- The firewall explains in the site's language why it stopped a request, and an administrator may search their own
  posts for text such as "union select".
- Deleting a user names their forum topics and replies and moves them to the Trash with "Delete all content",
  unless you clear the box.
- Forum e-mails carry the unsubscribe address mail programs show as a button.
- **Order attribution** is captured in the browser, so orders keep their source when the landing page comes from
  the page cache or a CDN, and campaign links are cached like any page. With Pursae Cookie active the source is
  kept only after marketing consent and deleted when consent is refused or withdrawn. The referrer is stored
  without its query string.
- A **Lead** (Pursae Pixel) and a form submission (Pursae Analytics) count only when the form was accepted: a
  contact form or Web Builder form with errors, or refused as spam, no longer counts.
- Pursae Cache ignores `gbraid`, `wbraid`, `ttclid`, `srsltid` and `epik` in addresses, like the other click ids.
- When the stored site address differs from PURSAE_SITE_URL, the dashboard, Site Health and the server's log say
  so. `install.sh --domain` on an existing site changes the stored address too.
- Importing a theme's demo asks first: it shows what comes, and the site title and front page of a site with
  content change only when you tick them. The same holds for the store themes screen, the REST API and
  `install_theme` (`demo_title`, `demo_front_page`).
- Add Plugins groups the Pursae plugins by what they are for, starts with the ones most sites need, and says in one
  sentence what each does. Installed Plugins says how many are switched off and where they are.
- Every admin screen fits a phone: form fields take the width there is and wide tables scroll inside their own box.
- Settings › Security is now called **Script Security (Advanced)** and points to Pursae Security for sign-in
  protection.
- The command line and the REST API accept the plugins' visible names (`pursae plugin activate pursae-commerce`);
  the old names keep working. `pursae plugin list` shows the titles. Messages and the RSS generator say Pursae
  instead of wpgo.
- `pursae plugin new` writes the plugin SDK into the new plugin's folder, so a plugin builds with the released
  program and Go alone; before, it needed a copy of the Pursae repository. The commands on Plugins › Build Your Own
  Plugin work as shown.
- Docs: the first-plugin and first-theme guides work when copied as written (tests build them from the pages), the
  README and REST pages name what is really supported, and Connect AI is called by its name.
- For contributors: `tools/build-plugins.sh` runs on a fresh clone; the development key pair is made on each
  machine and no longer committed. CI builds the example packages, so 27 plugin, Manager and update tests that were
  skipped now run.
- NOTICE lists the module versions of this release.

### Fixed

- **The last administrator could be deleted.** The REST API, the WooCommerce customers endpoint and the MCP tools
  refused neither the last administrator nor one's own account. Now every way to delete or demote a user does.
- **REST API: customers endpoint.** `wc/v3/customers` no longer deletes administrators, nor the posts of an author
  or editor without being asked to.
- **Deleting users: a missing choice no longer deletes the content.** On the Users screen, "Attribute all content
  to" without a valid user deleted the posts instead.
- **REST API: term IDs sent as text** (`"categories": ["3"]`) are read as IDs. A list that cannot be read is a 400;
  it used to remove the post's categories and tags without a word.
- **REST API, closer to WordPress:** `wp/v2/search` knows `term` and `post-format` and refuses other types, a
  protected post opens with `?password=`, a page after the last one is a 400 for posts, pages and media, `Link` and
  avatar addresses are absolute, `_embed` works on comments and media, `batch/v1` honours `require-all-validate`,
  and two users created at once or an upload without a file name answer 400 instead of 500.
- **MCP: a misspelt field is named in the answer** instead of being skipped silently, and `?tools=content,media` on
  the endpoint shows a client only those groups of tools.
- **Site Health** recommends setting `PURSAE_TRUSTED_PROXIES` where `X-Forwarded-For` is believed from every
  private network; the start-up reminder no longer needs an `https://` address.
- **Commerce: shipping settings are saved again.** The forms of a shipping method, a zone and a new zone lost their
  zone and method on save.
- **Commerce: amounts are read in the store's number format everywhere.** Shipping costs, table rates, refunds,
  fees (`%10` and `10%`), product and variation prices, weights and dimensions, bookings, gift cards, add-ons,
  bundles, points, subscriptions and pricing rules accept `1.250,50` where the comma is the decimal separator. Text
  that is not a number is refused with a message and the stored value is kept; it used to become 0.
- **Commerce: changing the quantity of an order line changes its totals**, and "Recalculate" asks once.
- **Commerce: the "Add new category" link of the product screen opens its box.** A second handler closed it again.
- A shop whose country was stored without a province (every Turkish install) showed "Afghanistan" in the settings
  and stored it when anything else was saved.
- The Pre-orders tab of the product screen was empty.
- The Compare and Wishlist pages showed their short code instead of the list; they are now in the language of the
  site too, and products without a picture show the placeholder.
- Analytics no longer takes the refunded units of cancelled orders off the units sold.
- An order with an installment surcharge was refused until the checkout page was reloaded, although the surcharge
  was on the page.
- The product importer no longer reports success when no product was imported.
- Order e-mails have the shop's bank details for a bank transfer, the download links of digital products, and the
  tax included in the total.
- The tax note of the cart, the checkout and the order page is in the visitor's language.
- Without a mailer, messages that were only saved as a file no longer count as sent: the e-mail log, the reports,
  the form entries and Site Health say so, the test e-mail fails with a hint, and the Contact and Pursae SMTP
  screens show a notice.
- The comment moderation e-mail names the real number of waiting comments.
- Site Health no longer calls a SQLite site's database PostgreSQL.
- **Disaster recovery works as documented.** `pursae backup restore` on a server without a site stopped with "the
  site has no administrator", and the restored site would have asked to be installed again.
- **A restore that replaced the users left its page at "Safety snapshot 1%" for good.** The page now shows the
  progress to the end and offers the login.
- **Rows a restore has to leave out are reported,** on the screen and by the command line.
- **A backup without the site's media files says so** instead of "Success".
- **`cron event run wpgo_backup_scheduled` right after a backup makes another one;** it was reported as run.
- **The first-start message names the full path of the data folder it looked in.**
- **Classic Editor: autosave never worked and an expired session lost the text.** Both work, with the copy in the
  browser and the "Session expired" dialog.
- **Posts published from the block editor had no category,** so they were missing from every category archive. They
  get the default category; posts saved without one by earlier versions get it once at the next start.
- **Block editor: the Revisions panel was missing.**
- **Text that was autosaved but never saved is offered** when the post is opened again on another device, in both
  editors.
- **"Undo" after moving a post or product to the Trash** brings it back with its earlier status, not as a draft.
- **Comments: trashing or marking as spam showed "undefined".** The row now names the author and has an Undo link.
- **"Protected:" and "Private:"** stand before the titles of such posts in block themes too, in the site's
  language.
- **Older posts without blocks open as a Classic block** that can be edited or converted. They used to open with
  "Your site doesn't include support for the "" block".
- **The fonts of classic themes load in the block editor and on the Widgets screen.**
- Uploading a second file with a very long name, or one longer than 255 bytes, made the server loop for ever.
- The comment form lost its layout after "Reply" in block themes.
- Pages that mix builder parts with other content (posts, archives, forms, search and 404 pages under a builder
  header) keep readable headings, lists, buttons and spacing: the builder's reset now reaches only the builder's
  own markup.
- The header and footer of an imported HTML design no longer change the look of the site's other pages, and the CSS
  of an imported page no longer changes a header, footer or popup made in the builder.
- `pursae plugin activate` works for every built-in plugin. Pursae Web Builder no longer crashes from the command
  line, and an empty header or footer that 0.8.9 left behind is completed.
- A template changed from the command line or by another server shows at once instead of after up to five minutes.
- With Pursae Web Builder off, pictures of pages published from this version on fit the page, and a line stands
  where a form was.
- In the Web Builder's tablet and phone view, the Style tab changed the desktop too. Size, colour, spacing and
  alignment now apply to the device you are looking at; the panel marks a device's own values and can remove them.
  Large text sizes set on the desktop shrink on smaller screens by themselves.
- Text being typed on the canvas was lost when the page was reloaded or left. It is saved while you type.
- Four font set names were Turkish in the English editor; an announcement bar with a close button inside a
  container closed the whole section.
- The fields of the ready-made form designs ("Your name", "How can we help you?") and the thank-you text stayed
  English on a site in another language.
- **Web Builder forms lose no message.** A form sent within two seconds of opening the page (autofill) used to be
  thrown away with a thank-you. Messages that look like spam are now kept for 30 days under Settings › Web Builder
  › Form submissions › Suspicious with the reason; "Not spam" moves one to the messages and sends the e-mail that
  was held back. Missing fields are reported however fast the form was sent. (migration `0124`)
- A post type or taxonomy saved in Pursae Custom Fields had no admin menu, because the form switched "Show In UI"
  and "Show In Admin Menu" off. Types already saved that way get their menu back.
- The block editor published a post although a required custom field was empty. It now stays as it was, the message
  names the fields, and the first one opens.
- Tab fields repeated their name above their fields.
- `?taxonomy=…&term=…` redirects to the term's pretty address.
- Pursae Custom Fields: generated labels and validation messages are in the site's language.
- Names people type are never translated: products, attributes and their values (a size "M" was shown as "P" on a
  Turkish shop), categories, tags, pages, menus and menu items, customers, shipping zones and rates, forum topics.
  This holds on the site and in the admin; the words of Pursae itself are translated as before.
- A text with several translations reads the same after every start of the server.
- Short messages of the language packs no longer say more than the page: "Delete Hello" is "Sil: Hello" on every
  screen, not "delete the plugin Hello", and the rest of an English sentence is not taken for a name.
- Nested categories keep their indentation in translated lists.
- The site speaks one language: archive, search and 404 titles, "Reply", comment titles, the password form, feeds,
  post dates and the default themes' own texts (footer links, search fields, previous and next) follow the site's
  language, or the page's with Pursae Multi Language. Dates use the format usual in each language.
- The toolbar on the site is in the language you chose for the admin.
- Pursae Multi Language: the site title and logo lead to the home page of the page's language, and Navigation block
  items lead to the translated page or category and show its title. A language whose front page has no published
  translation yet redirects temporarily instead of for good, and is not announced with `hreflang`.
- The password strength meter on the install and reset password screens is translated; its script no longer ends at
  the login screen.
- Half-translated sentences and buttons ("backup oluştur", "Plan tasarruf et", "in one click değil"). A text whose
  words are only partly known now stays in one language until it is translated.
- A store switched on from the command line named its pages Shop, Cart, Checkout and My account on sites in other
  languages.
- Dates turned English when Pursae Multi Language was on but no language had been added yet.
- The cookie policy and KVKK notice that Pursae Cookie writes in Turkish were spelled without Turkish letters.
- Backup Manager counts correctly ("1 database row").
- Pursae SEO redirects dropped the query string, so campaign codes such as `utm_source` were lost. They are passed
  on; each redirect has a checkbox for it.
- Redirects that lead back to each other were saved without a word and gave visitors a browser error. They are
  refused when you save them, and never followed. Destinations such as `javascript:` are refused too.
- Changing a category's slug in Quick Edit or over the REST API left no redirect behind.
- A page set to noindex over the REST API or by an AI assistant stayed in the cached site map.
- The 404 Monitor counted only visits the page cache did not answer.
- The import of a redirects export switched inactive redirects on.
- A post called "2025" took the address of that year's archive.
- An admin address without a screen says so (404) instead of naming a "later Pursae milestone".
- Forum: the report form opens inside the post on a phone, and the round photos in the member lists are no longer
  stretched.
- Pursae Pixel's own attribution cookie is deleted when consent is refused or withdrawn, and its events also run
  where consent is implied (CCPA, countries without a consent law).
- Pursae Cache's number fields show the whole value and the screen shows the plugin's real version.
- Importing a WordPress export file moved the dates of posts by the difference between the two sites' time zones,
  and could publish a scheduled post early or take a new one offline. Dates now keep their moment; the report names
  both time zones when they differ.
- Commands warned that an uploaded theme was "not installed" although it was active.
- `pursae search-replace` keeps PHP-serialized values valid and says when the site's own address has to be changed
  as well.
- The setup link printed at the first start has the port the server listens on.
- A wrong database password or name is reported at the first try, and errors about DATABASE_URL and the SQLite path
  say what to write instead.
- `pursae db query` prints times with their time zone.
- **Remove Demo Content** deleted pages, posts, products and settings you had changed since the import. What you
  changed now stays, with the images and menus it uses; the rest goes to the Trash. A notice names what stayed.
- The Dashboard and Tools showed editors, authors and contributors links that answered "not allowed". They now see
  only what they may open; Tools is in the menu only for those who can use it.
- Theme names in Add Themes were cut to one letter on cards with two buttons. Themes whose pages open in Web
  Builder say so.
- The Dashboard called an older release "New" while the site already ran a newer one.

## [0.8.9] - 2026-12-22

### Added

- **Web Builder: eleven content widgets.** Dual-colour heading, dual button, team, counter, circle progress, star
  rating, social share, before / after photo, table of contents, flip box and data table, on any page.
- **Web Builder: custom field widget.** Shows a Pursae Custom Fields value as text, formatted text, an image, a
  link or a button, with text before, after, or for an empty field.
- **Web Builder: plugin widgets in the editor.** Widgets registered with `wpgo.RegisterBuilderWidget` are listed
  in the Widgets panel, edited there and rendered on published pages. They can set a category and a version.
- **Popups: layouts and animations.** A popup can be a window, a panel from the left or right, full screen or a
  notification that leaves the page usable, with a fade, slide or zoom. Existing popups look as before.
- **Web Builder: light mode.** The builder menu switches the editor's interface between dark and light. The page
  keeps its own colours, and the browser remembers the choice.
- **Web Builder: more design tokens.** Site settings has your own color palette, scales for text sizes, spacing,
  widths, corner radius and shadows, and global styles for headings, paragraphs, links and buttons. Color fields
  link to a site color; style fields suggest the matching tokens; the editor's canvas shows them.
- **Web Builder: site colors on blank-canvas pages.** A page without the theme's header and footer did not get the
  design tokens; it does now.
- **Web Builder: custom breakpoints.** Choose where tablet and mobile styles and device visibility begin. Published
  pages follow without publishing again.
- **Web Builder: product cards.** Product lists can choose the parts of their card and their order, and show as a
  grid, a list or a carousel.
- **Web Builder: product filters, account and wishlist widgets.** The filters include availability, which also
  works on the shop as `?stock_status=`.
- **Web Builder: custom forms.** A form design whose fields you choose: 13 field types, half-width fields,
  conditions, own error messages and file uploads that are attached to the notification email.
- **Web Builder forms: mailing lists and checkout.** A form can add its sender to Mailchimp, Brevo, MailerLite or
  HubSpot, and can continue to the checkout with a Pursae Commerce product.
- **Web Builder forms: webhooks.** Settings › Web Builder sends each submitted form as JSON to up to 10
  addresses, optionally signed.
- **Web Builder: ready-made pages.** The design library has twenty whole pages (About, Services, Pricing, Contact,
  FAQ, Careers, Coming soon and more), favorites, recently used designs, a tablet preview and a large preview.
- **Web Builder: save a page as a template.** Your own pages can be saved in the design library and used on any page.
- **Theme library: search, previews and parts.** Search and filter themes, mark favorites, preview every template and
  page on desktop, tablet and phone before importing, and choose which parts to import. A card says when a newer
  version of an imported theme is available.
- **Web Builder: optional setup steps.** Get Started can take you through the site's name, logo and style, a design,
  and the parts that are still missing. Existing content is not changed.
- **Web Builder: tabs with any content.** A container can show its cells as named tabs, and tabs can hold tabs.
- **Web Builder: show only when.** A section or container can depend on a custom field, the featured image, the
  categories or the archive description of the post being viewed.
- **Web Builder: more widgets and post list layouts.** Icon box with hover effects, toggle, logo carousel, content
  carousel and breadcrumbs; post lists as a list, carousel or timeline.
- **Custom taxonomy archives.** Terms of public Pursae Custom Fields taxonomies have addresses such as `/genre/jazz/`
  and use the Archive template. The old `?taxonomy=…&term=…` addresses keep working.
- **Plugins: assets of a Web Builder widget.** With `wpgo.Widget` a stylesheet or script loads only on pages that show
  the widget.

### Fixed

- **Web Builder: Studio panels no longer cut off their first row.** The top edge of the Typography cards was hidden.

## [0.8.8] - 2026-12-22

### Changed

- **Pursae Web Builder: the editor sources are in the repository.** They live in `builder/editor/src` and are
  edited in place; the `pursae/Builder` submodule and the 54 patches applied on every build are gone. The built
  editor is unchanged. `BUILD.json` records a hash of the sources instead of the patch hashes.
- **The server uses less memory:** in a 1,000-post benchmark on Linux, 22 to 34% less at peak and 30 to 38% less
  when idle, with the same pages. Block style variations no longer build the schema of every block on each
  request, the admin templates are parsed at the first admin or login request instead of at start, a SQLite
  connection keeps a 1 MB page cache (was 2 MB) and closes after five idle minutes, and memory left from a burst
  of traffic goes back to the system once the server is quiet.
- **Wasm plugins use far less memory:** with the six example plugins on Linux, 112 MB instead of 330 MB. The
  plugin SDK no longer links `net/http` and TLS into every plugin, a module's data segments are joined before it
  is compiled, plugin memory lives outside the Go heap, and what the compiler leaves behind is returned to the
  system after each load. On Linux the compiled code is paged from an unlinked file in the plugins directory, so
  only the parts in use stay in memory. Rebuild a plugin with the new SDK to get the full effect.
- **Headless REST API: a bad `page` is an error.** `GET /pursae/v1/headless/entries/{uid}` answers 400
  `rest_invalid_param` for a `page` that is empty, not a number or outside 1 to 1,000,000,000, as the delivery API
  does. It used to answer with page 1, so a client could read the first page again and again.

### Fixed

- **Web Builder: opening an existing post no longer loses its text.** The first publish keeps the post's original in
  its revisions (so does the first update of any imported post), blocks the server draws (latest posts, …) start as
  the HTML they show, and a user who may not store the page's pictures or tables is told so instead of publishing an
  empty page.
- **Web Builder: turning it on keeps a blog's home page.** A home page that lists published posts is no longer
  replaced by the "getting ready" page; the installer's sample post does not count.
- **Web Builder: an author's element styles are published.** Colours and sizes set on single elements were dropped
  when the publisher had no `unfiltered_html`; the page is now drawn on the server from the checked document.
- **Web Builder: two open editors no longer delete each other's global classes.** `PUT web-builder/v2/classes` takes
  `base` and applies only that editor's changes.
- **Web Builder: "Make a site layout"** works with a header that ends in a script, style or comment, and with a footer
  made as a copy of the header.
- **Web Builder: activation uses the site's own main menu** instead of adding a new one, and "Start from a blank
  design" opens your untouched blank draft again.
- **Payments: a paid order can no longer stay "pending"** when the connection drops while the payment is applied; the
  hourly check finishes it and asks about every open payment in turn.
- **Backups: a scheduled backup may take up to 12 hours** (it was stopped after 10 minutes) and its result is always
  recorded and mailed.
- **Pursae Cache: turning the plugin off removes its Cloudflare rule and purges the zone.**
- **Settings API: Tag Manager and self-hosted Matomo need `unfiltered_html`.** Adding, changing or enabling one
  through `/pursae/v1/options` (Cookie, Pixel) now asks for the same permission as custom script code.
- **Forum: similar topics follow the topic's access rules,** as the other topic lists do.
- **Stripe: a payment seen again no longer takes an order out of a dispute,** and the refund of a second payment is
  noted on the order instead of refunding it.
- **PostgreSQL: waiting for a lock no longer uses up the database connections.** Many requests for the same order
  or topic could stop the whole site. A request now waits at most 30 seconds and then asks to try again.
- **SQLite: a request cancelled while its transaction starts no longer leaves the database locked.**
- **Backup Manager: restore works when the plugins, themes or uploads folder is a mount,** such as the volumes of
  the Docker setup.
- **Backup Manager: the safety snapshot being restored is not deleted** when old snapshots are cleaned up.
- **Page cache: "Cache Logged-in Users" works again.** Nothing was stored for signed-in visitors. Their private
  copies are kept for at most 10 hours.
- **iyzico: a refund with an unreadable answer is no longer reported as failed.** iyzico may have processed it,
  so the order screen now says the outcome is unknown and asks to check the iyzico panel before trying again.
  A same-day cancel with such an answer is not followed by a refund.
- **VakıfBank: payments of customers who did not come back are settled.** The status check was implemented but
  not declared, so open payments were never asked about and the order screen did not offer **Check payment
  status**. VakıfBank is still in Beta and was not run against the real bank.
- **Hourly backups run every hour.** Every other run was skipped as a repeat. The number of backups kept is
  unchanged, so the same number now covers about half the time; raise it to keep the same history.
- **Cart: an empty quantity no longer removes the product.** A box that is blank or has no digits leaves the line
  as it is, and only 0 removes it. A minus sign is ignored, as in WooCommerce, so `-1` counts as 1.
- **Profile: a new password must be typed in both fields.** A form sent without the page's script could change
  the password from the first field alone.
- **Comments: the inline Reply checks the comment it answers.** A comment that was deleted or belongs to another
  post is refused, instead of showing a database error or storing the reply under the wrong post's comment.
- **REST API: `slug` when creating a user.** A taken slug gets `-2`, `-3` and so on instead of being dropped, and
  one with no usable characters keeps the slug made from the username instead of storing an empty one.
- **`pursae post empty-trash` fails when a post could not be deleted.** It printed a success line and exited 0.
- **Shortcodes: an empty quoted value is skipped,** as in WordPress, so `[tag "" foo]` has `foo` as its first value.
- **`PURSAE_SITE_URL` is read without spaces around it,** and a value of only spaces counts as not set.
- **`DATABASE_URL` in keyword form keeps its `pool_*` settings** when a value, such as the password, has a `?`.
- **Web Builder: validation errors and imported fonts come in a fixed order,** so the same page gives the same
  message every time.
- **A second-factor lookup that fails no longer lets a login through with the password alone.** When the
  database could not read a user's second factors (a restart, a lock, the connection limit), the login, the
  second step, the passkey sign-in and one-time links treated it as "no second factor" and signed the user in;
  an account action could also save the empty record over the factors. They now refuse with "try again", and
  factors that were not read are never saved.
- **The gift card code of the cart's Remove link no longer reaches the access log.** The `giftcard` query
  parameter is redacted like the other credentials.
- **Restoring a backup of chosen users no longer deletes every other account.** An archive made for chosen
  roles or users is merged: its accounts are added or replaced, the site's other accounts, the administrator
  running the restore, their roles and their content stay; an account that clashes with another login, e-mail
  or author slug stops the restore before anything changes.
- **Maintenance subscribers come back when a backup is restored on a new site.** Their table, which the
  Maintenance plugin makes for itself, is created before the restore; a chosen table the site still cannot
  hold ends the job with a warning.
- **Backups of sites with a few hundred thousand files can be restored again.** The manifest's read limit
  follows the archive's entries (it was a fixed 32 MiB), so such archives are listed, restored and pruned;
  a new backup is read back before it is kept.
- **An interrupted restore no longer leaves a full copy of the files on the disk for good.** Staging folders
  older than 12 hours are removed; folders of previous files are kept and named on the Backup Manager screen.
- **A restore keeps the scheduled backup's hour and e-mail choice.** They came from the archive while the
  queued job kept the old hour.
- **install.sh run again keeps Caddy on Pursae's port, and a domain added later closes the plain port.**
  Caddy follows the port in `pursae.env`; a new `--domain` moves `PURSAE_ADDR` to 127.0.0.1 and sets
  `PURSAE_SITE_URL` when it is missing.
- **On SQLite, lists sorted by a name follow the same order as on PostgreSQL.** Lower-case names no longer go
  behind every capital, and Ç, Ş, Ü, Ö and İ sort next to C, S, U, O and I instead of after Z.
- **Vercel Blob with OIDC: a network error no longer stops media uploads until a new token comes.** A token
  whose check could not reach Vercel's issuer is checked again 30 seconds later; without `VERCEL_PROJECT_ID`
  the project pinned by the first token is released when that token expires.
- **Cloudflare: the container has time to save its last writes when it stops.** The grace after SIGTERM is
  75 seconds (it was 30, shorter than Pursae's own shutdown plus Litestream's last sync), and a request that
  arrives during a stop waits for it and starts a new container.
- **`pursae user login-link` help no longer says no second factor is asked.** A user with a second factor is
  asked for it, as with a password login.
- **Stripe payments finish when the customer closes the tab.** The return from Stripe now completes the order (stock, coupons, e-mails) even if the browser leaves before the page loads.
- **Paying an order twice from "Pay for order" no longer charges the saved card twice.** The payment runs under the order lock with an idempotency key, the button cannot be submitted twice, and a second payment that still arrives is noted on the order for a refund.
- **Failed and abandoned payments give coupon uses back.** A failed order releases its coupon uses, and a pending checkout order left unpaid longer than the stock hold releases them too.
- **Editing an order adjusts stock and coupon usage.** Changing quantities, adding or removing lines, and adding or removing coupons on an order whose stock or coupon usage was already counted now updates stock and usage, in the order screen and in wc/v3.
- **Tax uses the billing address when nothing is shipped.** A shipping address entered for a cart that needs no shipping, or in a store that ships to billing addresses only, no longer decides the tax.
- **Orders keep their taxes when a product is deleted.** Updating an order through wc/v3 taxes a line whose product is gone with the line's own tax class.
- **Two partial refunds at once no longer restock too much.** Refund lines are read inside the refund lock.
- **Marking an order Refunded records the refund.** The remaining amount is recorded as a refund, so reports and the order total agree.
- **Pending gateway refunds are kept.** A refund the provider accepted but is still processing (PayPal PENDING) is no longer deleted and sent again.
- **Sales reports count refunded orders and shipping tax correctly.** Fully refunded orders are no longer negative, shipping tax is counted once, refunded tax and shipping are taken out of net sales, and the products report subtracts refunds.
- **Order recalculation reports discount tax without fee tax.**
- **Retain inactive accounts keeps active customers.** Customers who signed in or checked out within the period, or who have a running subscription or membership, are no longer deleted.
- **Products past the first 500 can be added to orders.** The product search of the order screen and reports searches the whole catalogue by name, SKU and id.
- **Resumed downloads count once.** The rest of a download fetched in parts does not use another download, and an order with two permissions for the same file can use both.
- **Moving an order to another customer moves its download permissions.**
- **Admin order edits deliver the order.updated webhook.**
- **The tax rates CSV import reads decimal commas.** Semicolon-separated files are recognised, and a rate that cannot be read stops the import with its line number instead of importing 0%.
- **Store API cart items show the regular price on the cart's tax basis.**
- **Hosted payment checks no longer stall behind a removed gateway.** Attempts of a gateway that is no longer set up move to the back of the queue.
- **Subscriptions renew on the right day of short months.** A subscription started on the 29th–31st renews on the last day of shorter months and returns to its day afterwards, and a fixed-length subscription is charged exactly its length.
- **A next payment date in the past is charged once.** A subscription whose payment date is long overdue is renewed once and moved into the future, instead of one charge per hour for every missed period.
- **Renewal orders move the schedule once.** Completing a paid early-renewal order no longer pushes the next payment again, paying the last period early ends the schedule, and completing an old renewal order no longer reactivates a subscription the customer suspended.
- **Interrupted automatic renewals are retried.** A renewal order that was created but never charged because the job was cut off is charged on a later run instead of putting the subscription on hold.
- **Late switch payments keep the renewal date.** Paying a plan switch late no longer moves the next payment into the past when a renewal has happened since checkout.
- **Subscription renewals charge add-ons and tax.** Product Add-Ons fees are part of the recurring price, a free trial no longer makes renewals tax-free, and resubscribing charges no sign-up fee and gives no new trial.
- **Cancelling subscriptions with an unpaid renewal ends them now.** The unpaid renewal order is cancelled instead of giving a free period; withdrawing a pending cancellation restores the next payment.
- **Subscription edit: "Never" and overdue on-hold subscriptions.** "Never" removes the end date, and an on-hold subscription whose payment date has passed can be edited again.
- **Subscription MRR on SQLite.** The subscriptions report no longer rounds monthly recurring revenue down with integer division.
- **Gift cards pay after discounts.** With points or a cart discount rule in the same order, the gift card covers only what is left and keeps the rest of its balance.
- **Fixed discounts in stores with prices including tax.** Points discounts and fixed cart discount rules take off the amount the customer sees, not that amount plus tax.
- **Points follow payments.** A partial refund takes back its share of earned points, the part paid with points earns none, and a cancelled order that is paid again gets its points back.
- **Gift card refunds and dates.** Refunding a line of an order partly paid by gift card returns at most the line's value, deleting a refund takes its gift card credit back, and gift card expiry and delivery dates are site calendar days in both PostgreSQL and SQLite.
- **Pricing rules leave bundled items alone.** Items priced as part of a bundle are skipped by pricing rules, no rule raises a price, and rule start and end dates use the site's time zone.
- **Charge-upon-release pre-orders are not cancelled as unpaid.** A released pre-order waits for the customer's payment instead of being cancelled an hour later; mixed carts use the latest release date and are paid now unless every line is charged upon release.
- **Membership repurchases.** Buying a plan again while its membership is pending cancellation makes it active again, and refunding one of two purchases takes back only that purchase's time.
- **Site time zone in invoices and booking calendars.** PDF invoice dates and the year/month number placeholders, and all-day bookings in .ics files, use the site's calendar instead of UTC.
- **Block editor post lock and take over.** The block editor shows who is editing a post and "Take over" works; a stale tab's autosave no longer overwrites the other editor's changes or a pending post.
- **Autosaves keep the revision history.** Autosaving a draft no longer writes a revision every minute, so manually saved revisions are no longer pruned away.
- **Revisions compare in bounded memory.** Comparing two large single-line revisions no longer exhausts the server's memory.
- **Query Loop matches the editor.** The Query Loop block on the site honours offset, requires every chosen taxonomy (category AND tag), and applies the parent and format filters.
- **Pattern overrides on the site.** Overridden texts, links and images of synced patterns now render on the published page instead of the pattern's original content.
- **Large menus save.** Menus with more than about 80 items no longer fail with 403; all categories and tags can be added and searched on the Menus screen.
- **Menu auto-add only for new pages.** "Automatically add new top-level pages" no longer re-adds an old page when it is edited; menu items of deleted categories and tags are removed.
- **Custom Fields in the block editor.** Required-field validation runs before the block editor saves, failed field saves show an error, and repeaters with many rows save completely.
- **Custom Fields keep sub fields.** Group and repeater sub fields that were not on the form are no longer deleted, and a taxonomy field with "save terms" sets the post's categories.
- **Custom Fields repeater row count is bounded.** A forged repeater row count can no longer make the edit screen allocate without limit.
- **WXR category tree and descriptions.** Export writes parent categories first; import rebuilds the tree with names and descriptions of categories, tags and custom terms.
- **WXR old slugs.** Every `_wp_old_slug` of an imported post redirects, and export writes each old slug as its own row.
- **WXR re-import without duplicates.** Importing the same file again no longer duplicates posts with non-Latin slugs or undated drafts; undated drafts get their date when published, trashed comments stay in the trash.
- **WXR image URLs.** Image-size links of `-scaled` originals now point at the imported files, URLs that only start like an imported file are left alone, and importing again with files fixes posts imported earlier without them.
- **WXR export authors on large sites.** Authors are no longer missing from exports of sites with more than 10,000 users.
- **Comment and page parent loops.** The REST API refuses a comment parent that is the comment itself or one of its replies, and a page parent loop no longer crashes the Page List block or comes from a WXR import.
- **Comments title.** The comments block title no longer double-escapes apostrophes and ampersands in the post title.
- **Admin lists.** Authors see their own private posts under All, and the Media Library's author link filters the list.
- **Maintenance mode no longer blocks payment callbacks.** `/wc-api/…` and `?wc-api=` notifications from payment providers pass through maintenance and Coming Soon mode, so orders paid during maintenance are recorded.
- **Maintenance bypass pages are never cached publicly.** A visitor let through maintenance (admin, allowed IP, secret link) gets a private, no-store response that neither the page cache nor Cloudflare keeps; a scheduled maintenance purges the cache once when it starts.
- **Maintenance subscribers are notified exactly once.** The "site is back" e-mail is sent once per subscriber, also when maintenance is turned off from its settings screen or the REST options; empty announcements are refused and a visitor who subscribes again is notified next time.
- **Built-in SMTP no longer sends the same e-mail five times.** A connection dropped after the server accepted the message (no answer to QUIT) counts as sent instead of being retried.
- **Contact form keeps messages past the e-mail limit.** Past the hourly e-mail cap a submission is stored as "Held back (e-mail limit)" or, without stored entries, the visitor is told it failed; entries show "skipped" when no e-mail was sent and stay queued while the SMTP rate limit holds them.
- **Contact form changes over REST and MCP refresh cached pages.** Updating or deleting a form through the API purges the page cache.
- **Failed mail jobs no longer stay forever.** Failed one-off jobs are deleted after 30 days, and the contact form's retention period also covers its failed e-mails.
- **Pursae SMTP failure alerts reach the admin.** When Pursae SMTP is the only mailer, the alert goes through the backup or another working connection.
- **Pursae SEO redirects can no longer loop.** A redirect or the "redirect all 404s" target that points to the requested address itself is skipped, new and imported redirects purge the page cache, an automatic slug redirect no longer hides a new post published at the old address, and parent categories whose posts are in child categories stay indexed and in the sitemap.
- **Multi Language pages follow media changes.** Editing or deleting an image purges the cached pages that show it on multilingual sites.
- **XLIFF import keeps existing translations.** A file that covers only part of a translated post updates those parts and keeps the rest of the published translation, with a revision saved first.
- **Pursae Pixel server events follow implied consent.** Under CCPA and in geo-targeted regions without a consent law, server-side events and the Purchase are sent like the browser tags (marketing withheld under CCPA when Global Privacy Control is on), and the hourly retry reaches every order of the last day.
- **Personal data erasure removes Pixel data from orders.** Erasing or anonymizing an order also removes the stored IP address, user agent, advertising cookies and attribution referrer.
- **Analytics keeps long non-ASCII paths and campaigns.** Values cut to their length limit stay valid UTF-8, so PostgreSQL no longer drops the visit.
- **Contact form defaults use the site language.** A new form, its messages and its e-mails are created in the site's language (Turkish included) with the site locale.
- **Wishlist and add-on uploads work on cached product pages.** A guest's same-site request is accepted after the cached page's nonce expired.
- **Phone, mail and file links with spaces stay on published pages.** A `tel:0532 123 45 67` button, a mailto subject or a file name with spaces was dropped from the published page; spaces are now made URL-safe, and `whatsapp:` and `sms:` links are allowed.
- **Section CSS ids written like anchors no longer block saving.** `#iletisim`, `bize ulaşın` or `1-bolum` made every save and publish fail; the id is tidied or accepted.
- **No false "html sections stripped" warning for authors.** Saving a page with an administrator's code section reported it as removed although nothing had changed.
- **Imported forms send every ticked value.** Checkboxes sharing a name and multiple selects kept only the first value, and an option without a value made the form refuse to send.
- **Reservation and consultation forms use your field labels in the notification mail.** The phone, guests and topic fields were named in English.
- **Regenerate pages keeps unpublished drafts.** Regenerating after an update deleted or hid the editors' unpublished changes.
- **AI (MCP) page edits keep the page's status and your draft.** A private page was published, an unpublished editor draft was replaced, and a page written in another editor could be emptied.
- **Importing a design or site as a draft no longer changes the live site.** Its header, footer, 404 and menu went live at once; they now wait for the pages to be published, and removing the import gives the primary menu back.
- **Site imports keep files with Turkish letters, spaces or brackets.** Such files were left out and their images were broken; template names starting with a Turkish letter are no longer garbled.
- **Importing a theme again keeps the pages you edited.** The demo text was written over pages changed since the first import.
- **A translation starts from what is on screen.** Translating a page with unpublished changes, or never published, opened an empty or outdated copy.
- **Make a site layout keeps where the footer shows.** A footer with its own display conditions or look is no longer merged silently; the layout is refused with a notice.
- **A header or footer you disabled stays disabled.** Turning Pursae Web Builder off and on again published a new one beside it.
- **"Use this one" is not offered for a header or footer hidden by a site layout.**
- **Duplicated popups keep their settings, and closing a popup stops its video.**
- **Publishing a draft through AI (MCP) no longer stores unpublished class edits in the page.**
- **Publish stays enabled after a settings-only change.** Changing only the page title, address, description, search visibility or header/footer choice, choosing a new schedule date or "publish now", or opening a page awaiting review as a user who may publish now enables Publish.
- **A failed revision restore no longer stops saving.** When restoring a revision fails, the editor goes on saving your work instead of silently dropping every later change.
- **Unpublished global class edits survive a reload.** Class edits (and "Class from these styles") are kept in your draft until you publish, merged with classes others saved meanwhile.
- **Design class and variable edits are retried after a connection drop.** They are saved again with backoff, a lasting notice shows while they are not saved, and the browser warns before closing the tab with unsaved edits.
- **A refused autosave says where the problem is.** The notice names the section holding the invalid CSS ID or link.
- **Links typed by hand work.** A button address like `www.site.com`, an e-mail address, a phone number (with spaces), `whatsapp://send` or `//host` becomes a working link; spaces in addresses no longer drop the link from the published page.
- **CSS IDs are always valid.** The CSS ID field turns `hakkımızda`, `#iletisim` or `1-bolum` into a valid id instead of blocking every save.
- **"Go to a section" links follow a section's CSS ID.** Buttons pointing at a section that later got a CSS ID now jump to it on the published page.
- **A malformed image address no longer blanks the editor.** An address with a stray `%` is shown as written, and each part of the element editor shows a notice instead of taking the whole editor down.
- **Character references show as characters.** `&copy;`, `&uuml;`, `&ndash;` and other named references in code sections are shown and kept as the characters they stand for.
- **Select options keep their text and attributes.** Editing a list's options no longer multiplies `&amp;`, keeps selected/disabled options and value-less options, and leaves grouped lists to the code editor.
- **Duplicating a dynamic cell keeps its settings.** The copy shows the same category, count and layout as the original.
- **The grid size slider no longer empties cells.** Sliding past a smaller size and back keeps the cells' content.
- **"Show this design there instead" works against more specific templates.** It now also takes over the other template's more specific rules where this design already shows, so it actually wins.

## [0.8.7] - 2026-12-17

### Added

- **Pursae SEO: `llms.txt` and `llms-full.txt`.** AI assistants get a Markdown list of the site's pages, posts,
  products and custom post types at `/llms.txt`, and the same list with each entry's text at `/llms-full.txt`.
  Both follow the sitemap's rules (noindexed, password-protected and excluded content is left out), show
  members-only content by title only, and work per language (`/tr/llms.txt`). The module is on by default while
  Pursae SEO is active; Sitemaps has an introduction, the number of entries and a switch for the full text, and
  the Dashboard turns the module off.

### Fixed

- **Releases: the CI check no longer misses a finished run.** `tools/release.sh` reads every CI run of the commit
  and checks the result itself, because GitHub's own "successful runs" list can be over an hour behind.

## [0.8.6] - 2026-12-16

### Added

- **Web Builder: device and state styles on every section.** In Studio mode, the Advanced tab styles one
  element for desktop, tablet or mobile and for hover, focus or pressed, and the canvas shows the state being
  edited. Pages without such styles render the same bytes as before.
- **Web Builder: global classes.** Named style sets are applied to elements and edited in one place; a change
  shows on every page that uses the class without publishing those pages again.
- **Web Builder: ready-made sections inside container cells.** A cell can hold a hero, features, steps,
  media, quote, FAQ, call to action, text, image or form section, with its own design; containers nest up to
  8 levels (was 4).
- **Web Builder: site layout template.** One template holds the header, a slot for the page and the footer.
  Theme Builder offers to turn a site-wide header and footer into one layout and keeps both as drafts. The
  slot sets a sticky or overlay header and keeps the footer at the bottom of short pages.
- **Web Builder: header and footer per page.** Page settings choose the site's, none, or one published
  template.
- **Web Builder: zoom and multi-select.** The canvas lays the page out at a real screen width (up to
  2560 x 1440) and scales it to fit. Cmd/Ctrl+A selects every section, Shift or Cmd/Ctrl click selects
  several; hide, duplicate and delete apply to all of them in one undo step.
- **Theme Builder opens on a site map.** The front page is on top, the other pages are below it, and
  alternatives sit side by side with live previews and "Use this one". The table is the List view.
- **Ten new library themes:** Olive & Ember, Morning Crumb, Harbor & Vale Law, Clearwater Dental,
  Northbound Studio, Still Frame, Summit Week, Quiet Mat, Atelier Line and Taskline.
- **MCP:** `web_builder_build_page` and `web_builder_edit_page` take `local` styles and classes (`cls`), and
  `web_builder_edit_page` can put a section in an empty container cell (`nest`).
- **Themes can bring their own admin panel.** `theme.json` takes an `admin` object: cards that open the
  screens the site's editors need, settings pages that edit the theme's Customizer settings in a plain
  form, and `simple_menu`, which makes the cards the start screen and shortens the sidebar to them until an
  administrator opens **Advanced settings**. It is declarative (no Wasm plugin, no theme code in the admin)
  and grants nothing: a card shows only when the user's role may open its screen. See
  [Admin panel](docs/theme-package.md#admin-panel).
- **Pursae Cache › Cloudflare.** A new tab, off by default, with three ways to put Cloudflare in front of a
  site: the orange cloud alone (files come from Cloudflare), the orange cloud with a cache rule you paste
  yourself (pages too, for a few minutes), or with an API token (Pursae creates the rule, keeps pages there
  for days and purges the changed ones by tag). A live picture shows who answered the last visit:
  Cloudflare, Pursae Cache or the page builder. While a mode is on, Pursae reads the visitor's address from
  Cloudflare, believing it only from Cloudflare's own addresses, and can refuse visitors who go around it.
  It is new and was tested against a simulated Cloudflare, not yet a live zone.
  See [Caching](docs/developer/operations/caching.md#cloudflare).

### Changed

- **Library themes with Theme Builder parts ship one site layout** instead of a header and a footer. Replacing
  the site's design with one also disables the published Header and Footer; the import dialog lists them first.
- Contrast, overflow and sample-copy problems are fixed in the 15 library themes with Theme Builder parts.

### Removed

- **The 1:1 Web Builder pages of the 62 classic library themes,** with `POST web-builder/v2/themes/{slug}/site`
  and the editor's "1:1" card. The classic themes themselves are unchanged, sites that imported such pages keep
  them, and an older package with `web_builder_site` installs as a plain theme. Importing your own HTML site
  works as before.

### Fixed

- A Web Builder template with its own navigation or footer no longer also gets the theme's minimal header and
  footer.
- **Post titles stay readable in the Classic posts list.** With Pursae SEO and several languages on, the other
  columns left the Title column no room on smaller windows. Author and Tags, then the SEO details, now make
  room for it.
- **Generic front proxy: pages older than *Front Server Lifetime* are cached again.** Without a purge URL an
  entry older than that lifetime was sent with its full `Age`, so a proxy saw it as expired on arrival and
  asked the server every time.
- **A page cut off while it rendered is no longer cached.** When a visitor left during a render, or a
  plugin callback timed out or failed, Pursae Cache could store the page without that plugin's output and
  serve the blank page to every later visitor until a purge. Such renders are now not stored.
- **A plugin that keeps failing no longer makes every visit render the page.** From the second failed
  render in a row, Pursae Cache keeps the page for 30 seconds (browsers and proxies are told not to keep
  it), so it is complete again within 30 seconds of the plugin recovering.
- **A shortcode, block or content hook that always fails now disables its plugin.** Its failures were
  forgotten whenever another callback of the plugin succeeded, so the limit of five was never reached.

## [0.8.5] - 2026-12-13

### Security

- **One-time sign-in links ask for the second factor.** With Pursae Security on, a link for a user who has
  an enabled second factor opens that challenge instead of a session (a remembered device counts as it
  does for a password login; a passkey the role requires is always asked). The link's answer keeps
  `Referrer-Policy: no-referrer`, which the security headers used to replace, so the token is not sent as
  `Referer` on the next request.
- **Theme restore refuses a different package.** When Pursae Manager no longer has the recorded version of
  a marketplace theme, its current package is installed only when its SHA-256 is the one recorded at
  install (rows from before the checksum was stored still take it), the same rule as plugins. Otherwise
  the theme shows as one that could not be loaded, with the reason.
- **Vercel Blob OIDC: a token from another project cannot replace this deployment's.** A longer-lived
  header token is kept only for the same project as the one already held, also when `VERCEL_PROJECT_ID`
  is not set.
- **Webhooks with no owner no longer deliver.** A row with `user_id` 0 (from before owner tracking) goes
  through the same owner check as every other row, so it is refused and disabled. Re-enabling it in
  WooCommerce › Settings › Advanced › Webhooks makes the admin who saves it the owner.

### Fixed

- **Hosted payments: a later matching confirmation is applied after an amount mismatch.** A verified
  payment that did not match the order still puts it on hold for review, but a later signed confirmation
  of the same attempt for the amount and currency it was started with now marks the order paid instead of
  being ignored.

## [0.8.4] - 2026-12-13

### Added

- **One-time sign-in links** (`pursae user login-link <user>`). The CLI prints a link that signs that user
  in once, within 2 minutes, without the password, so a hosting panel can open the site admin for a user
  it has already signed in. Only someone who can run the binary against the site's database can make one;
  only the token's SHA-256 is stored, a link works once, `--redirect` takes a local path only, and with
  Pursae Security on the sign-in is audited like any other. `PURSAE_LOGIN_LINKS=off` turns it off.

### Changed

- **Admin lists: a calmer Translations column.** The flags sit in a tight grid without frames, yellow
  grounds or corner badges: the post's own language has a light green ring, an outdated translation a
  short amber line, a missing one is faded. The SEO score badge keeps 8px from "Keyword:" (above the text
  in a narrow column), and at 1440px the Title column no longer collapses to 0px.

- **About Pursae: no team section; the Pursae Hosting card offers the beta.** In both admin themes (Classic
  and Pursae Modern) the "Our team" section is gone, with its photos (`web/admin/assets/images/team/`), its
  CSS and its strings. The Hosting card now reads "Managed Pursae sites with SSL. Join the beta: the first 6
  months are free.", translated in every language pack.
- **The sample comment on "Hello world!" comes from Pursae, with a gopher avatar.** New installs give
  "A Pursae Commenter" the address `hello@pursae.com` and the site `https://pursae.com/` (was
  `wapuu@wordpress.example` and `wordpress.org`), and its avatar is a gopher drawn for Pursae and shipped
  in `wp-includes/images/` (no Gravatar or other outside request). Existing sites keep their comment.

### Fixed

- **The Avatar block in a comment template shows the commenter.** Like WordPress, `core/avatar` inside
  the Comments block renders the comment author's avatar (alt "Name Avatar", linked to their website when
  `isLink` is on) instead of the post author's.
- **Vercel Blob stores connected with OIDC now work** ([#338](https://github.com/pursae/pursae/issues/338)).
  Since June 2026 Vercel connects a new Blob store with OIDC: the project gets `BLOB_STORE_ID` and no
  `BLOB_READ_WRITE_TOKEN`, so Pursae CDN stayed "Not configured" and uploads stayed on the container's disk,
  which Vercel throws away. Pursae now takes the store from `BLOB_STORE_ID` and signs in with Vercel's
  short-lived OIDC token (from `VERCEL_OIDC_TOKEN_FILE`, `VERCEL_OIDC_TOKEN`, or the `x-vercel-oidc-token`
  header Vercel adds to requests; a header token is used only once its signature checks against Vercel's
  keys). A read-write token, when set, still comes first. Media uploaded before the fix were lost with the
  instance that held them and must be uploaded again.
- **Themes and plugins from the marketplace no longer disappear on hosts without a lasting disk** (Vercel, containers whose data directory is not a volume; [#339](https://github.com/pursae/pursae/issues/339)). A Pursae Manager theme used to vanish a few minutes after it was installed, and the site went back to the default theme, because the next instance started without its files. Each theme install now records its source and the SHA-256 of the package in the database (`themes.source`, `themes.package_sha256`, migration 0121); an instance missing a recorded package downloads the same version from Pursae Manager again, checked against that checksum (plugins: against their signature and the recorded digest). The active theme and active plugins come back before the first request, other themes when Appearance › Themes is opened. When a package cannot be fetched (an uploaded package, a checksum that does not match, the Manager unreachable) the site keeps the chosen theme, logs it and shows why on the Themes screen and the dashboard instead of falling back without a word.

## [0.8.3] - 2026-12-12

### Added

- **Content Security Policy: ad and analytics scripts.** New option in Settings › Security, "Allow third-party ad and analytics scripts (AdSense, Tag Manager)" (`csp_ads_analytics`, off by default, Enforce mode only): adds `connect-src 'self' https:` and `font-src 'self' data: https:` so AdSense and Tag Manager can measure and verify ads from hosts that change over time. It grants no script; changes go to the server log and the activity log (`csp_policy_changed`).
- **Theme templates: `<script>` tags get the CSP nonce.** Scripts written in a theme package's template files (an AdSense or Tag Manager loader in `header.html`, inline snippets) carry the response's nonce, like the theme's `theme.json` scripts; content printed at run time does not. Templates can also write `nonce="{{.CSPNonce}}"`.

### Changed

- **Enforced CSP:** the front-end `script-src` is now `'nonce-…' 'strict-dynamic' https: 'self' 'unsafe-inline'` (the last three are fallbacks for old browsers only), so scripts loaded by a nonced loader run. Off and Report only send the same headers as before.
- **Multi Language:** past five languages the posts, products, terms and media lists show one Translations column of flag chips instead of one column per language.
- **Pursae Cookie:** the Banner design page fits the Classic admin (settings as stacked panels).
- Dependencies: Go modules (minor), Web Builder packages (motion 15, lucide-react, Fontsource), Docker base image Alpine 3.25.

## [0.8.2] - 2026-12-12

### Added

- **MCP and REST: install native themes by slug.** New `list_theme_library` tool (`GET /pursae/v1/theme-library`) lists the Pursae theme library and deleted bundled themes with categories, demo availability and updates; `install_theme` takes a `slug` (the site fetches the package itself, or puts a bundled theme back) and `demo: true` to activate the theme and import its demo content. Add Themes › Install uses the same code.
- Internal extension hooks for registering recurring core jobs (`registerCoreJob`) and Commerce admin order bulk actions (`gooRegisterOrderBulkAction`).
- **PDF Invoices & Packing Slips: 100×150 mm (4×6 in) thermal label paper size** (`thermal_100x150`) with a compact stacked layout for shipping labels and thermal printers.

### Fixed

- **CLI `option` input and float coercion:** `option` commands now strip a leading UTF-8 BOM from
  piped STDIN (fixing `--format=json` and auto-detected JSON on Windows), and `optionCoerce` rejects
  non-finite floats (`NaN`, `±Inf`) instead of storing them in `settings`.

## [0.8.1] - 2026-12-11

### Added

- **Deploy with Vercel adds a Vercel Blob store** ([#326](https://github.com/pursae/pursae/issues/326)).
  The button now creates a public Blob store next to the Neon database. When `BLOB_READ_WRITE_TOKEN` is
  set, `PURSAE_CDN_SETTINGS` is not, and no Pursae CDN settings are saved, Pursae CDN is on with Vercel
  Blob, so media go to the store from the first upload with no setup after the deploy. Nothing is locked:
  the settings stay changeable on Plugins › Pursae CDN, and settings saved earlier are kept.

### Security

- **Go 1.27.5 and golang.org/x/net 0.64.0**: fixes the standard library's reachable vulnerabilities
  in `net/http`, HTTP/2, `mime/multipart` and `encoding/json` (GO-2026-7037, -7038, -7039, -7049,
  -7051, -7052). Release images are built with the Go 1.27.5 base image.

## [0.8.0] - 2026-12-09

### Fixed

- **Classic admin in dark mode: no white boxes or unreadable text left.** A scan of every Classic admin
  screen in dark mode (the admin menu and the tabs inside each screen, every built-in plugin on) found
  pieces that kept a white or pale ground under the light text of dark mode. Settings forms, Menus,
  Updates and its release notes, Add Themes, Profile, Commerce (summaries, payment cards, shipping
  methods, store pages), Forum (stats, badges, member profile), Analytics, Cookie, Pixel, SEO, Custom
  Fields, Backup and Maintenance now use the dark surfaces; notices take dark tints and fixed dark grey
  labels are readable. Light mode is unchanged.

### Changed

- The GitHub repository's language statistics count only the Go code (`.gitattributes`); the theme
  library's pre-rendered pages had made it show as an HTML project.

## [0.7.9] - 2026-12-09

0.7.7 and 0.7.8 were not published; their changes are in this release.

### Added

- **Classic themes in Pursae Web Builder, 1:1.** Every classic theme of the theme library also shows in
  Web Builder › Theme Library (marked 1:1). Importing one goes through the HTML site import: its analysis
  page shows what will be created, then the theme's own pages, posts and 404 page become code sections
  with the theme's markup, CSS, fonts and scripts, the header and footer become Theme Builder templates,
  the header menu becomes a Pursae menu, and every text, image and link stays editable in place. Image
  sizes are made from the package's originals the way the classic theme's demo import makes them, and
  WordPress menu current-item classes become active-link rules, so the pages draw what the classic theme
  draws. The classic theme itself is not touched; one click removes the import. The package key is
  `web_builder_site` ([docs](docs/developer/web-builder-theme-library.md)); `tools/themesite/build.sh`
  makes the folder.
- **Web Builder first run.** Activating Web Builder sets up a header and footer template and a "Main
  menu" (the first six pages; new pages join it) in the site's language and publishes them. A Get
  Started screen offers building with AI or by hand, and until the site has a design the front page shows
  administrators how to start and visitors a "this site is being prepared" page (`noindex`).
- **Web Builder: new blocks and designs.** Photo gallery with a keyboard-accessible lightbox, spacer and
  divider, shape dividers (wave, curve, slant, triangle, zigzag, cloud) above and below a section, a
  carousel (scrolls without JavaScript; autoplay off by default), custom fonts (.woff2/.woff uploads,
  checked by signature; `@font-face` written by the server), 29 more section designs and a sector filter
  (restaurant, café, law, health, agency, portfolio, e-commerce, events, education) in the design library.
- **Pursae Hub is a choice at install.** The install screen asks whether to connect to Pursae Hub (on by
  default: security, plugin and theme updates) and whether to email the owner about updates (off by
  default). Off stops every request to the Manager, like `PURSAE_HUB=off`; Settings › License turns it
  back on.
- **Classic admin: search, notifications and a light/dark switch,** drawn the WordPress way in the admin
  bar, and Classic styles for Connect AI, plugin setup, Tools, Updates, Pursae SEO, Custom Fields,
  Analytics and the product editor (Pursae Modern keeps its design).

### Security

- **No raw errors in 500 responses.** 69 handlers (admin screens, Commerce exports, the wishlist)
  answered an unexpected failure with the error text, which can name tables, columns and values. The
  error now goes to the server log (path and error quoted) and the response says only that something
  went wrong, as the REST API already did.
- **Default `Permissions-Policy`:** `camera=(), microphone=(), geolocation=(), usb=()` on every response
  (`payment` stays allowed for payment providers). Pursae Security's own setting replaces it.

### Fixed

- **Web Builder:** new pages open empty instead of with sample sections
  ([#312](https://github.com/pursae/pursae/issues/312)); Publish is enabled after a restored draft; the
  "Add template" button, template part names and the site name follow the site's language; header and
  footer templates offer "change the design" instead of page tools; menu previews in the design library
  are cropped to the menu bar; the HTML site import keeps a page's `color-scheme` meta, so dark designs
  keep dark form controls.
- **Plugins:** Apply with no bulk action chosen, or with no plugin ticked, shows WordPress' notice instead
  of the "link you followed has expired" page.
- **Connect AI** uses the full width of the screen; the block editor's welcome guide reads plainly and
  links to the Pursae docs.
- A migration test no longer races (`-race`).

- **Admin stylesheets and scripts are versioned by their content.** Every admin page links its local CSS
  and JS with `?ver=<hash of the file>` instead of the release number, and the per-screen stylesheets
  (the Dashboard welcome panel and About Pursae among them) and `admin-overrides.css` now carry a version
  at all. A CDN in front of the site can no longer keep serving an older stylesheet after an update (after
  0.7.5 this showed the About and welcome hero as a white band with white text). Pursae Modern's unused,
  outdated copy of `pursae-brand.css` is removed.
- **The admin favicon stays the white Pursae mark on a black circle.** A logo announced by Pursae Hub
  replaced every file under `/wp-includes/images/brand/`, the admin favicons (`admin-icon*`) included, so
  the browser tab showed the Hub's dark logo instead. The favicons now always come from the release.
- **Short translation patterns no longer swallow English sentences.** With a language pack installed,
  "Select %s" matched the install screen's "Select a default language" and the heading came out half
  translated (Turkish: "a default language bloğunu seç"). A short pattern now refuses an argument that
  reads as the rest of a sentence (it opens with "a", "the", "your" …).

## [0.7.6] - 2026-12-08

### Added

- **Pursae CDN: Vercel Blob storage (Beta)** ([#296](https://github.com/pursae/pursae/issues/296)). Media
  can be offloaded to Vercel Blob natively, without an S3-compatible gateway: put, ranged get, head,
  delete, list, copy and multipart upload go to the Vercel Blob REST API. The read-write token is entered
  on the settings screen (sealed like the other secrets) or taken from Vercel's `BLOB_READ_WRITE_TOKEN`,
  which is never written to the database. Public stores serve media from the store's own host; private
  stores are served through the site. Blob has no server-side encryption, storage classes or presigned
  URLs (signed delivery falls back to proxy). Not yet tested against a real Vercel Blob store.

### Changed

- **Inactive built-in plugins move to Add Plugin › Pursae.** Installed Plugins lists a built-in plugin only
  while it is active; the others are offered as "By Pursae" cards with Activate on a new Pursae tab, the
  default tab while it has any. Plugins › Add Plugin and the button next to the Plugins heading show
  "Add Plugin (N)". Pursae CDN stays listed while its uploads fallback still serves removed files. REST,
  MCP `list_plugins` and the CLI still list every built-in; the old `tab=native` link leads to the new tab.

### Fixed

- **The Site Editor stays for block themes while the Web Builder is on**
  ([#317](https://github.com/pursae/pursae/issues/317)). Appearance › Editor, the screen, Customize, the
  toolbar's Edit Site link and the dashboard card no longer disappear when Pursae Web Builder is active; a
  classic theme with the builder on still goes to the Theme Builder.
- **Fallback mail files no longer overwrite each other.** On a site without SMTP, two messages saved
  in the same clock tick (Windows' clock is coarse) got the same `.eml` name and the second replaced the
  first. The file is now created exclusively, and a taken name gets a counter.

## [0.7.5] - 2026-12-08

### Security

- **Fixes from an external backend review** ([#313](https://github.com/pursae/pursae/pull/313)). Every
  finding was re-checked against the code first. Highlights: restricted and private content (Memberships,
  forum, ACF fields, synced patterns, og:image, translations) no longer leaks through excerpts, Query Loop,
  REST or SEO output; commerce refunds are serialised across instances and the payment callback claims the
  attempt first; the Headless engine fails closed on bad trusted proxies and gets the main middleware chain;
  maintenance-mode and firewall bypasses are closed; the setup token moved from the URL to a cookie; theme
  and plugin assets are stricter (SVG sandbox CSP, theme.json smuggling refused); background goroutines
  recover and are awaited on shutdown. New migration `0120_missing_indexes` (PostgreSQL and SQLite).
- **A made-up credential no longer lifts the visitor body limit (H-12)**
  ([#315](https://github.com/pursae/pursae/pull/315)). A `Bearer` or `Basic` header keeps the 32 MB visitor
  bound until it authenticates; a valid API token, user token or application password still sends a larger
  body. The Cloudflare deployment pins its Litestream image by digest.

### Added

- **Pursae Modern admin theme (preview).** A new admin design, chosen per user under Users › Profile ›
  Admin Theme; Classic stays the default and nothing changes for users who do not pick it. It brings a
  panel-style dashboard, Analytics, Plugins, Users, About, Updates and theme screens, card layouts for the
  core and built-in plugin screens (Commerce reports, Backup Manager, Pursae Security, Custom Fields, SMTP
  and more), a light and dark mode, tablet and phone layouts (the menu folds, toolbar items turn into
  icons), labels for unlabelled form fields, and marketplace-style icons for the built-in plugins. The login
  screen follows the theme last used in the browser.
- **Pursae Security: long session lists.** Users › Profile shows the five most recent active sessions and
  a "See all" dialog with the rest.
- **Turn comments off on the whole site** ([#308](https://github.com/pursae/pursae/issues/308)). Settings ›
  Discussion has a new switch (`pursae_disable_comments`). While it is on, every post and page hides its
  comment form and existing comments, themes and blocks drop comment links and counts, the comment feeds
  answer 404, the public REST API lists no comments, and new comments are refused (form and REST).
  Moderators still manage comments in the admin. Each post keeps its own comment setting, so switching it
  back off restores the site as it was.

### Changed

- **Admin and editor branding.** The admin favicon is the white Pursae mark on a black circle, and the
  block editor's publish panel and welcome guide show the Pursae mark and link to the Pursae docs instead
  of WordPress. Sites without a Site Icon no longer get a default front-end favicon.

### Fixed

- **WordPress imports show `&` and quotes as text** ([#309](https://github.com/pursae/pursae/issues/309)).
  Post titles, term names, comment and user names, the site title and tagline came in with their HTML
  entities and were escaped again, so pages showed `History &amp; Religion`. The WXR importer and WP to
  Pursae now decode these plain-text fields; content and excerpts stay HTML. Sites imported earlier keep
  the stored entities.
- **An open GraphQL WebSocket re-checks a preview token before every operation.** A preview token
  (`Authorization: Bearer hgp_…`, `X-Preview-Token` or `?previewToken=`) reads its document's draft
  through the same connection, but once the token expires or the preview secret is regenerated the
  socket used to keep reading the draft for up to 30 minutes while the REST API already answered 401.
  The connection now closes with 4403 and the operation is neither run nor answered.
- **A deleted user's active webhooks are disabled with the account.** Deleting a user now sets the
  `status` of the active `goo_webhooks` rows it owns to `disabled` in the same transaction, so
  Settings › Advanced › Webhooks shows the deletion at once instead of keeping the rows `active` until
  the next event. A paused row keeps the status the admin chose, and no row or delivery-log entry is
  removed.
- **Theme templates' `CommentsOpen` follows "Automatically close comments on old posts".** It read the
  post's own comment status only, so a template could offer the form on a post that refused the comment.

## [0.7.0] - 2026-12-07

### Added

- **Cloudflare Containers (experimental).** [`deploy/cloudflare`](deploy/cloudflare) runs Pursae on Cloudflare
  with `npx wrangler deploy` (Workers Paid): a Worker starts one container, the SQLite database is replicated
  to an R2 bucket with Litestream and restored at every start, uploads go to the same bucket through Pursae
  CDN, and the container stops after `SLEEP_AFTER_MINUTES` without a request (SIGTERM first, so the last
  writes reach R2) and starts again on the next visit. A `DATABASE_URL` secret uses PostgreSQL instead.
  Guide and limits: [deploy](docs/developer/getting-started/deploy.md#cloudflare-experimental) (#291).
- **`PURSAE_CDN_SETTINGS` can turn Pursae CDN on**: `"active": true` keeps the plugin on without activating
  it on the Plugins screen, and it cannot be deactivated there, so a platform without a disk offloads every
  upload from the first one.

### Fixed

- **Block attribute JSON escaping in block serialization and classic menu conversion.** Exporting and
  reusing `blocks.SerializeAttrs` preserves escaped trailing backslashes before closing quotes and
  properly escapes `--`, `<`, `>`, `&`, and `\"` when converting classic menus to navigation blocks,
  preventing malformed JSON and broken HTML block comment delimiters.

- **Commerce Gift Cards and extension number helpers refuse non-finite and unbounded amounts.** `gxNum` and `gxAtof` now normalize `NaN` and `±Inf` to `0`, gift card custom amounts and manual admin inputs are capped at `1e12` even when no product max is set, and `POST /wc/v3/gift-cards/{id}/adjust` returns `400` for non-finite or out-of-range deltas.

- **SQLite `EXTRACT(EPOCH FROM ...)` on negative intervals and non-UTC date arithmetic.** `pursae_extract` now parses negative intervals (such as `now() - run_at` when `run_at` is in the future or `interval '-5 minutes'`) instead of misclassifying strings containing `-` as timestamps, and `pursae_date_add` / `pursae_date_diff` now read UTC calendar dates so negative local UTC offsets do not shift dates by a day.

## [0.6.9] - 2026-12-06

### Security

- **Visitor cookies are `Secure` on an https site.** The pending-comment, language and wishlist cookies now
  follow the session cookie's rule (`cookieSecure`): `Secure` when the request is https or the site's `home`
  is `https://`, also behind a TLS proxy that is not among the trusted proxies.
- **Open registration never hands out a privileged role.** wp-login registration and the Headless sign-up
  give the site's default role only when it cannot publish, moderate or manage anything (subscriber, or a
  contributor-like role); a default role of administrator, editor or author falls back to subscriber.
  Accounts an administrator adds still get the chosen default role.
- **oEmbed lookups refuse private addresses on redirects.** The editor's oEmbed proxy uses the same
  public-only HTTP client as the other outbound requests, so a provider redirect cannot reach the internal
  network and an environment proxy cannot hide the destination.

### Fixed

- **Scheduled posts always get their save side effects.** Publishing due posts runs their hooks, SEO,
  builder and cache work even if the scheduler stops mid-pass (shutdown); before, such posts could stay
  published without them. A backlog is published 50 posts per pass, oldest first.
- **Checkout and shipping calculator fields are length-limited.** Address fields keep 200 characters and
  the order note 5000, so a huge form value is not copied into the session, the order and the customer's
  meta.

### Changed

- **Faster pages and admin, with the same output.** The sitemap loads page ancestors and the structure's
  categories in batches; Pursae SEO reads a page's categories and tags from the request memo and parses
  the body only when it holds FAQ/HowTo blocks, and its options are no longer re-encoded on every read;
  the Posts and Pages lists no longer load post bodies; the editor heartbeat keeps a fresh lock instead of
  rewriting the post row every 15 seconds; a held or spam comment no longer recounts the post's comments;
  shop prices read each tax class's rates once per page; WooCommerce REST `offset` reads one page in SQL
  (orders, products, all refunds) instead of loading the skipped rows; permalink, pagination and
  navigation patterns are compiled once.

## [0.6.8] - 2026-12-06

### Added

- **One-container Docker setup on SQLite (beta).** `docker compose -f docker-compose.sqlite.yml up -d --build`
  runs the production binary with its database in a SQLite file, `/data/site.db`, and keeps everything the
  site stores in one volume mounted at `/data`. No database server, no password and no `.env` are needed
  first. [Install with Docker](docs/developer/getting-started/install-docker.md) also shows the same with
  plain `docker run`.

- **Deploy to a server or a platform.** `deploy/install.sh` installs Pursae on a Linux server with systemd
  in one command (`curl … | sudo bash -s -- --domain example.com`). It downloads the release, checks it
  against `SHA256SUMS`, uses SQLite unless `--database-url` names PostgreSQL, sets up the hardened unit
  and, with `--domain`, Caddy for HTTPS, then prints the install link. Running it again upgrades the binary
  and keeps the settings. Ready-made configurations: `render.yaml` (a Deploy to Render button, SQLite on a
  disk), `fly.toml` (`fly launch --from …`, SQLite on a volume) and an experimental Vercel button
  (`Dockerfile.vercel`, `vercel.json`: the published image on Neon PostgreSQL, with media going to S3/R2
  through Pursae CDN). Guides for these and for Railway and DigitalOcean are in
  [Deploy](docs/developer/getting-started/deploy.md); the README links them.
- **Neon's direct connection and the platform's `PORT` are picked up.** Without `PURSAE_ADDR`, Pursae listens
  on `:$PORT` when the platform sets `PORT`. `DATABASE_URL_UNPOOLED` (Neon's direct connection, which its
  Vercel integration sets) wins over `DATABASE_URL` (Neon's pool), which cannot carry `LISTEN`, session
  locks or prepared statements.
- **Container image on GitHub Container Registry.** Every release is also published as
  `ghcr.io/pursae/pursae` for linux/amd64 and linux/arm64, tagged with the version (`0.6.8`), its minor
  line (`0.6`) and `latest` (a beta gets only its own tag), so a server can `docker pull` the
  production build instead of compiling it. The image is built from `docker/Dockerfile` by
  `.github/workflows/image.yml` when the release tag is pushed, and checked before it is pushed.

### Changed

- **Twenty Twenty-Five renders from its block templates.** The default theme is now a block theme like
  Twenty Twenty-Four and Twenty Twenty-Three: its pages come from `web/themes/twentytwentyfive/block-templates`
  (or your copies from the Site Editor), the Go-template version and the `pursae_block_templates` setting are
  gone, and the Site Editor edits what the visitor sees. Markup is compared with WordPress' own for the home,
  single and page templates. The theme's text follows the site language, pages without a post of their own
  (cart, checkout, payment) still render inside the theme, the first images of the main query are not
  lazy-loaded, and the Query Title and Term Description blocks are supported. The Customizer's Color scheme is
  the style variation of the same name; its live preview in the Customizer is gone (the published value
  applies).

- **A container started as root runs the server as `wpgo`.** Platforms such as Render and Railway mount
  their volumes owned by root, where the image's `wpgo` user could not write. Such a container now starts
  as root, either from an image built with `--build-arg PURSAE_USER=root` or with the platform's own switch
  (Railway's `RAILWAY_RUN_UID=0`). `pursae launch` gives the data directory to `wpgo` without following
  symbolic links, then switches to `wpgo` before the server starts. Every other command in the container
  (`docker exec … pursae …`, the healthcheck) switches too. Before, the default image started with
  `--user root` ran the server as root.

- **The installer takes the site address from the browser when `PURSAE_SITE_URL` is not set.** Without the
  variable the site used to be installed on `http://localhost:8080`, so a server or hosting platform started
  without it got links to localhost. The installer now stores the address it is opened at: the scheme and
  `Host` of the install request, `https` when the request came over TLS or from a trusted proxy sending
  `X-Forwarded-Proto: https`. A set `PURSAE_SITE_URL` still wins. The request has already passed the setup
  token, so only the owner picks it, and a `Host` that is not a plain host and port is ignored. Because of
  this, `PURSAE_SITE_URL` is now optional in `docker-compose.yml` (`docker/compose.prod.yaml` still requires it).

### Fixed

- **Webhook deliveries follow the account that created the webhook.** Every attempt now checks that the
  owner account still exists, is not a front-end-only account and holds `manage_woocommerce` or the read
  capability of the topic's resource (`edit_shop_orders`, `edit_shop_coupons`, `edit_products`,
  `list_users`); rows without an owner keep delivering. A refused attempt makes no request, records the
  reason in the delivery log and sets the webhook to `disabled` without counting a failure; the reason
  appears in the Result column of the webhook edit screen and as `success` false with `error` in
  `GET /wc/v3/webhooks/{id}/deliveries`, and a test delivery answers with it as well.
- **Translation links respect the editor's permissions:** a wp/v2 post save whose `translations` map
  would move a post the caller cannot edit into or out of a translation group is refused with 403 and
  writes nothing, for updates and for creates. Entries that name no post of that language are still
  skipped, a map written back unchanged (as a read returns it) is accepted, and users who may edit every
  post the map moves see no change.

## [0.6.7] - 2026-12-04

### Fixed

- **Theme texts follow the site language.** A theme's own strings ("Skip to content", "Page not found",
  the empty search and archive messages) are translated into the site language, as `__()` follows
  `get_locale()` in WordPress; before, they stayed English unless Pursae Multi Language was on and showed
  another language than its default. With Multi Language on, its default language is translated the same
  way. The Turkish catalog carries these strings, so a Turkish site shows them without the WordPress
  language pack.

- **Web Builder: a publish whose request ended stores nothing.** The publish checks the request context
  after sanitizing the snapshot and again immediately before its transaction commits, so a client that went
  away no longer stores a revision, a snapshot or a publish; it is answered 499 `wb_publish_cancelled`. A
  page that keeps stored privileged sections and needs a server render for it now stops when the renderer
  is busy (422 `wb_server_render_failed`, the answer a server-render publish gives for a failed render) or
  when the request ended while it
  waited, instead of storing a snapshot without those sections' frames and custom CSS.

- Product add-on uploads are bounded before they are read: an anonymous `POST` to the add-on upload URL is
  limited to the store's own upload size (`max_upload_mb` plus multipart room, 8 MB at least) from the
  start of the request. A request that declares a length above the limit is answered `413` without its body
  being read; a request that declares no length is cut at the limit while it is read. The store's own limit
  is unchanged for smaller uploads and for signed-in users, and a stored upload size does not raise an
  anonymous request above the visitor limit while the product add-on extension is off.

- **Pursae SEO settings import keeps feed texts the file does not change.** The import now filters
  `rss_before`/`rss_after` with KSES only when the settings file changes them (a key left out, sent as
  `null`, or sent back unchanged keeps the stored text byte for byte), so importing an unrelated file no
  longer rewrites the feed header and footer for an administrator without `unfiltered_html`. The form,
  the Role Manager block and the rest of the merge are unchanged.

- **Pursae Custom Fields:** the Add New Term and Add User forms save their fields only when that request
  created the term or user; a Screen Options save, a refused add and a same-named term under another parent
  leave existing records alone.

- **Pursae Commerce subscriptions:** a copy of a subscription read before someone else changed its status
  can no longer write the old status back, so the hourly renewal job cannot undo a cancellation and charge
  the card. The job re-reads each due subscription before renewing it.
- **Deleted customers are never charged:** deleting a user removes their saved payment methods and
  memberships and cancels their subscriptions; a renewal of an older subscription whose customer is gone
  cancels it instead of charging.
- **Stock is not oversold by product saves:** the scheduled-sale job writes only the price columns, and a
  product save (REST, imports, jobs) that leaves the quantity as it was read keeps the units orders took
  meanwhile.
- A refund paid back through the payment provider can no longer be deleted (REST answers 409), so the order
  cannot be refunded through the provider a second time.
- Payment provider notifications are marked handled only after they were processed; one whose handling never
  finished (the process stopped) is handled again by the provider's retry.
- Switching subscription plans during a free trial or an unpaid period no longer earns proration credit (a
  downgrade could push the next payment out for months nobody paid for).
- Front-end requests that fail inside Pursae show WordPress's generic critical-error page instead of the
  database error text.
- An install that fails half way can be submitted again: the administrator it created is removed.
- Timer callbacks (CDN purges, webhook retries, cache preload, telemetry) recover from a panic instead of
  stopping the server.
- `update_shipping_method` checks its nonce, as WooCommerce does; the Subscriptions, Pre-Orders and Points and
  Rewards screens answer 404 while their module is off.
- WooCommerce REST: `PUT shipping/zones/{id}/locations` accepts the documented bare JSON array.

### Changed

- **A site installed in another language starts in that language:** the default post, page, comment,
  category, store pages and date/time formats are written in it, and front-end dates use its month names.
  A Turkish store starts with Turkish lira, Türkiye as its country, Turkish number format and a Türkiye
  shipping zone with a free flat rate, so the first order has a shipping method.

- Pursae Contact Form: duplicating a form now filters the copied template with the capabilities of the user
  who copies it, so a user without `unfiltered_html` cannot keep markup in the new form that the same user
  could not save itself. The source form keeps its template, and an account holding `unfiltered_html` still
  copies templates byte for byte.

- **XLIFF import skips an over-sized file as a whole.** A `<file>` that nests translation units more than
  16 groups deep, or that holds more than 100000 translation units, used to be imported only in part while
  the screen reported a successful import. It is now skipped whole and listed with the limit it is past in
  the import's "Skipped" notice; the other files of the upload import as before.

- Pursae Cookie: the banner, the cookie preferences dialog, the saved notice and the floating button
  are resolved from the elements the server prints, so a post that carries an element with one of the
  same ids no longer takes their place on that page.

- Product attribute term screens show the attribute's stored name in their title, notices and labels instead
  of its slug, and a `pa_*` name without an attribute row is refused like any other unregistered taxonomy.

- **Web Builder server render follows the lifetime of the MCP builder request.** The builder tools now pass
  the request's context to the renderer's catalog, section and design calls, so an agent request that ends
  stops waiting for a shared render runtime instead of holding a queue slot for up to 30 seconds. A catalog
  answer that was refused or cut short is no longer kept, so the next call asks again instead of repeating
  the same error until the process restarts.

## [0.6.6] - 2026-12-02

### Removed

- **The Pursae Modern admin theme.** The admin is WordPress Classic for everyone; an account that had picked
  Pursae Modern gets Classic on its next page without any action. With it go the parts only that theme had:
  its dashboard, the Analytics country map, drag-and-drop ordering on the category and tag lists, the dark
  mode switch, the command palette and the plugin cards. Orders already set by hand on categories and tags are kept.

### Changed

- **Sign-in bursts use far less memory.** Pursae runs at most one password check per two usable CPU cores at
  a time (it was two per host core), and it now counts the CPU limit of a container instead of the host's
  cores. Each check needs 64 MiB, so a burst of 48 sign-ins on a 2-CPU server peaks at about 335 MB instead
  of about 800 MB; sign-ins finish just as fast. Password strength is unchanged.

### Fixed

- Pursae Contact Form: a form template saved by a user without `unfiltered_html` keeps its `<label>`,
  `<legend>` and `<fieldset>` elements again (0.6.4 filtered templates like post content, which dropped
  them, so published forms lost their field labels).
- The price formatter is plain text again: e-mails, PDFs, order notes and CSV exports show the store's
  separators as typed (an apostrophe thousand separator prints `1'234.50` instead of `1&#39;234.50`), which
  also leaves the admin products list with a single escape. The storefront sale and range texts and the coupon
  spend messages keep the price exactly as they showed it before.
- Price separators are checked when they are saved: the wc/v3 settings routes, the settings form and a theme
  demo accept only up to three grouping characters for the thousand separator (or a space written as an HTML
  entity such as `&nbsp;`) and a non-empty decimal separator, and the settings form stores a space-like
  separator as the character the store owner typed. A separator that is already stored is accepted unchanged,
  so a site with a legacy value can still save its settings.
- The wc/v3 product and variation writes refuse an empty or null `stock_status` with `rest_invalid_param`
  instead of storing it and turning it into `instock` on save; a client that wants to keep the value omits the
  field. Batch items carry the same error for the affected product.

## [0.6.5] - 2026-12-01

### Fixed

- The GeoIP update test no longer depends on the calendar month, so CI stays green after the month its test
  database was built in (0.6.4's release commit failed only this test on 1 December). No change for sites.
- Credits for 0.6.4's security fixes: reported by [@TalhaAksoy](https://github.com/TalhaAksoy) and
  [@davut3d](https://github.com/davut3d).

## [0.6.4] - 2026-12-01

### Security

Fixes for the issues in GHSA-pgg7-mfmr-c89v, GHSA-x427-mg23-8r2h, GHSA-ppmp-246w-386q, GHSA-459h-vgc9-9g7j,
GHSA-rjxv-86wp-8p4j and GHSA-37gw-p263-5mqj. Upgrade every site. Reported by
[@TalhaAksoy](https://github.com/TalhaAksoy) (the five audit reports) and [@davut3d](https://github.com/davut3d)
(the MCP `rest_request` issue); thank you.

- Stored and reflected script: store text settings and price separators, product stock status, attribute taxonomy
  names in wp-admin, Contact Form templates (without `unfiltered_html`), the cookie policy URL on every save path
  and the SEO RSS footer are validated or escaped; the cookie, pixel and forum scripts read only their own
  configuration element.
- The MCP `rest_request` tool refuses raw spaces, control characters and `#` in the path.
- Permissions: GraphQL `create` cannot publish without update rights; saving a Headless type without draft &
  publish needs `publish_posts`; webhooks stop when their owner loses `manage_woocommerce`; a revoked token ends
  open GraphQL WebSockets; translations, string deletion, SEO settings import and flipbook embeds check the
  caller's rights; a user manager without `manage_options` cannot change, delete or mint passwords for a
  higher-ranked user.
- Sign-in: the store, forum and second-factor sign-in forms refuse cross-site `POST`s; adding a second factor
  needs the current password; a remembered device does not replace a required passkey; logins and e-mail
  addresses share one namespace; forum e-mail confirmation is bound to the mailed address; an unknown store guest
  session cookie gets a fresh key, re-keyed when the order is placed; a Stripe Checkout return must match the
  order key.
- Visibility: Memberships restrictions apply to forum topics, Quick View, Web Builder excerpts, raw content slots
  and forms; draft products' variations, non-public post types in the Query Loop block, held comments in the
  Comments block, other users' private/draft posts in SEO screens and Headless user relation filters are no longer
  exposed; CDN image variants and detached storage rows stop serving after delete or make-private; sitemaps,
  `/embed/` pages and post lists are purged from the page cache when a post changes.
- Trust boundaries: backup restore decides tables itself and keeps its option keep-list; WP to Pursae refuses
  sparse tar entries and a token whose issuer can no longer import; the demo store import no longer turns on the
  Test payments gateway; a revoked Manager key list is compiled in; core self-update installs only the approved
  version; Wasm plugin routes stay in their namespace, non-text responses get the CSP sandbox, and transients and
  options count toward the plugin quota; ownerless scheduled jobs run only core callbacks; `pursae mcp login`
  needs OAuth endpoints on the site's own origin and cleans site text before printing it.
- Limits: the anonymous 32 MB body cap cannot be skipped with a junk `Authorization` header or query parameter;
  multipart temp files are removed after each request; GraphQL validation, XLIFF import, the image editor, Web
  Builder server rendering and `batch/v1` items (which now pass the firewall and drop method overrides) are
  bounded; access logs redact `k=`, bare query keys and feed tokens.

### Changed

- Adding an authenticator app on the Security screen asks for the current password.
- `pursae mcp login` refuses a site whose OAuth metadata names another origin (for example `www.` vs the bare
  domain): log in with the URL the site itself uses.
- Members-only forum topics answer 404 to non-members.
- Sites that imported a theme's demo store before 0.6.4 keep the Test payments gateway on until it is switched off
  in Pursae Commerce › Settings › Payments.

## [0.6.3] - 2026-11-28

### Security

Hardening from the internal review. Upgrade every site.

- Backups leave out the site's encryption key unless *Include the site's encryption key* (`--include-key`) is
  ticked; restores stage files, quarantine plugin/theme files the archive lacks, and respect
  `PURSAE_BACKUP_MAX_UNPACKED`.
- Admin-set SMTP hosts and the cache purge URL reach private networks only with `PURSAE_ALLOW_PRIVATE_ENDPOINTS=1`.
- Cross-site `POST`s to the login page and signed-in comment posts are refused (403).
- `POST /wp/v2/users` without `roles` checks that the caller may give the default role.
- Password-protected products keep their text hidden in the `[product_page]` shortcode and Web Builder product slots;
  an unpaid renewal no longer reactivates a cancelled-renewal subscription.
- A role or capability change by another administrator, a forum block or forum role change ends that user's sessions.
- Lost-password requests: 3 per 15 minutes per network and per account, counted in the database.
- Updating an active plugin from the web needs `activate_plugins`; overwriting a theme needs `update_themes`.
- `PURSAE_PLUGIN_KEYS_LOCKED` lets the host fix the trusted plugin keys.
- Headless webhook secrets and header values are stored encrypted; Headless upload tokens read only public files
  and their own uploads; `create` alone cannot publish.
- Memberships restricted content stays out of ACF fields, footnotes, Web Builder slots, the Latest Posts block,
  SEO images and sitemaps, GraphQL and the media API; non-members cannot comment on restricted posts.
- `/readyz` names no versions; the `/metrics` listener without a token starts only on loopback.

### Changed

- Uploaded JPEGs lose their location and camera data by default (Settings › Media; `PURSAE_KEEP_EXIF=1` keeps it).
- Visitor-triggered notification e-mails (comments, contact form) are capped; the entries are still saved.
- REST: `page`/`per_page`/`order`/`orderby` are validated (400 `rest_invalid_param`; `per_page=-1` still
  works, capped at 100); unknown `author`/`featured_media`/`parent` are 400; deleting a term needs `force=true`;
  `GET /wp-json/<namespace>` lists a namespace's routes; NUL or invalid UTF-8 in JSON is 400; searches use at
  most 200 characters / 32 words, support `-word`, and stop after 5 s.
- Pursae Commerce: My Account lost-password form; password-protected products; coupon uses claimed at checkout
  (released when an unpaid order is cancelled); guest checkout and gift card code limits; state names turned into
  codes before totals; `wc/v3` batch delete needs the delete capability.
- Pursae Analytics ignores beacons from other sites and counts at most 60 page views a minute per address.
- Menus leave out items whose target is not published, on the front end and in Headless `/wp/menus`.
- Pursae SMTP's Email Test shows a fixed error category.

## [0.6.2] - 2026-11-28

### Changed

- **Pursae Flipbook has a new viewer.** Pages now fold and turn like paper: click, drag a page across, or lift and
  peel a corner, with light and shade along the fold. New in the toolbar: a page slider with previews, a thumbnail
  strip, single/two-page view, auto flip, page-turn sound, pinch and double-tap zoom, and a share panel (link from
  the start or from the page showing, optionally opening full screen, a QR code to download as PNG or SVG, social
  targets). The viewer is Pursae's own code; StPageFlip is no longer bundled.
- **A flipbook has no public address of its own any more.** `/flipbook/N` is the preview of the people who may edit
  the book (always `noindex`); visitors get 404 there and see the book only where its shortcode is placed, so
  search engines index your page, not a bare copy of the catalog. Links shared from the book point at that page.
  If you handed out `/flipbook/N` links before, share the page that holds the book instead.
- **Flipbook memory use is bounded:** a book loads when it comes near the screen, fetches the PDF in ranges
  instead of whole, keeps at most 12 drawn pages, and releases everything when it leaves the page.
- **Wasm plugins are faster at host calls:** `wpgo.GetOption` (and `Setting*`, `OptionBool`) and `wpgo.T`/`X` are about 7–9× faster inside a plugin
  (about 106 µs → 12 µs per call on an M2 Pro), because the SDK no longer runs `encoding/json` for the common response.
  Plugins get this when they are rebuilt with this SDK. The host also reuses the guest's `wpgo_alloc`/`wpgo_free`/`wpgo_handle`
  instead of building a new call engine per call, which cuts host memory churn per host call from about 13 KB to 1 KB.

### Fixed

- **Pursae Commerce installments:** a payment started on the Pay for order page before the customer chose another
  installment count is accepted on the count it was paid with (the order's surcharge line follows it) instead of
  putting the order on hold, as long as the plan still offers that count and nothing else in the order changed.
- **Plugin color fields:** on plugin settings pages and meta boxes an untouched `color` field is saved as empty instead of `#000000`. The field
  is now a hex text input with a colour swatch and a Clear link.

## [0.6.1] - 2026-11-27

### Security

More fixes from the internal review. Upgrade every site.

- **Stored secrets:** Contact Form CAPTCHA secret keys, Pursae Pixel tokens, payment gateway secrets (Stripe secret
  keys and webhook signing secrets), the Forum Google client secret and the license key are stored encrypted with
  the site secret, like the SMTP, CDN and backup secrets already were. Values stored in clear by earlier versions
  are encrypted at start-up. The payment gateways REST API no longer returns saved secrets, and Settings › License
  shows the key masked.
- **Admin-set endpoints:** Pursae CDN storage endpoints on loopback or private networks are refused, when saved and
  on every connection, unless `PURSAE_ALLOW_PRIVATE_ENDPOINTS=1` is set or the endpoint comes from
  `PURSAE_CDN_SETTINGS`. The page cache purge URL may still point at a local proxy, but not at link-local or cloud
  metadata addresses, and purge requests no longer follow redirects. `PURSAE_ALLOW_PRIVATE_ENDPOINTS` also covers
  backup storage (`PURSAE_BACKUP_S3_ALLOW_PRIVATE` still works).
- **Accounts:** changing the e-mail address on My Account needs the current password, that check is throttled, and
  the new address applies only after the confirmation link mailed to it is followed. A browser session changing its
  own e-mail through `/wp/v2/users/me` gets the same confirmation. Changing the administration e-mail through
  `/wp/v2/settings` needs a full-access credential.
- **Backups:** restoring a backup verifies the restored plugins with this site's trusted keys (which a restore no
  longer replaces) and asks again for dangerous plugin permissions this site had not granted.
- **Pursae Headless:** update and unpublish answers show callers without draft access only what they wrote;
  entry form saves check the user's rights on inverse relations and media; publishing locks the entry while it
  checks the approval; `/auth/local/register` asks for the CAPTCHA when one is configured and is limited per
  network; GraphQL introspection shows each caller only the types it may use.
- **Requests:** requests without a signed-in user or credentials are limited to 32 MB, and forms are no longer
  parsed before the session is known.
- **Hardening:** Pursae Security refuses sign-in attempts that arrive in parallel with the one that locks a network
  out; plugins cannot edit existing posts from init or activation hooks without a user; the options API asks for the
  machine-translation key again when its provider or endpoint changes; SEO RSS before/after markup needs
  `unfiltered_html`; Web Builder form recipients set by authors are limited to the site's own addresses, and CSS
  sanitizing no longer lets an escaped quote hide a `url()`; OAuth client registration and contact form CAPTCHA
  refills are limited per network.

### Added

- **Pursae Commerce hosted payments (Beta):** PayTR, iyzico, Sipay, the EST / Nestpay banks (İş Bankası, Ziraat
  Bankası, Halkbank, TEB, Şekerbank), Akbank, GarantiPay, QNB, VakıfBank and PayPal. The card is typed on the
  provider's page and never reaches the site. Settings › Payments groups the methods by Türkiye / Worldwide /
  Offline with logos and status; bank POS methods take a merchant-set installment plan, chosen on the checkout or
  the Pay for order page, with the surcharge as a fee line. Every provider is marked Beta until it has been run
  against a real test merchant.

### Changed

- **Memberships:** comments on restricted content are hidden from non-members on the page, in comment feeds, in the
  Latest Comments and Comments blocks and in `wp/v2/comments`.
- **Forum:** likes, reports, tag pages and reply mail ignore unpublished forums.
- **Stripe:** cancelling an order closes every Checkout page opened for it, not only the last one.
- **Pursae Headless:** the "Let visitors register" setting says that it opens sign-ups even when Membership is
  closed; the Publish button needs `publish_posts` on reviewed types too.

### Fixed

- Theme installs, release notes and the Hub client: fixes from pull request #229.
- The options API judges raw-markup changes (maintenance custom HTML/CSS, SEO RSS text, cookie consent scripts) by
  the Application Password or OAuth token that made the request, so full-access and `themes`-scoped tokens, MCP
  included, can change them again.

## [0.6.0] - 2026-11-26

### Security

More fixes from the internal review. Upgrade every site; sites that run Pursae Commerce should upgrade right away.

- **Pursae Commerce:** a cancelled order's Stripe Checkout page is closed, and points and gift card balances
  returned by a cancellation are taken back if the order is paid after all. Booking person counts are limited.
  REST `meta_data` no longer writes account, security or Web Builder keys.
- **Scoped Application Passwords and OAuth tokens:** writing the CDN, SMTP, Security and Headless option groups
  needs full access; through `wc/v3/customers` they change or delete only customer and subscriber accounts.
- **Themes:** theme templates get public copies of authors and posts, without e-mail addresses, password data
  or user meta.
- **Pursae SEO:** head tags and sitemaps follow Memberships restrictions.
- **Hardening:** the "account under attack" CAPTCHA covers the Commerce, Forum and Headless sign-ins; the contact
  form CAPTCHA table cannot be filled; the firewall rate limit counts dynamic requests with a file extension;
  the maintenance gate stays closed on unrouted paths; maintenance custom CSS is escaped.

### Changed

- **Theme templates:** `.Q.Author` no longer carries the e-mail address, password hash, user meta, roles or
  capabilities, and post passwords are empty (`.HasPassword` still tells). `AuthorEmail` is always empty; use the
  new `AuthorAvatar`. ACF `get_field` on users and comments returns registered fields only.
- **Stripe:** the Checkout page stays open for the store's hold-stock time (31 minutes to just under a day; one
  hour when hold stock is off) instead of 24 hours. A cancelled order that is paid late and can no longer take
  back its returned points or gift card balance is put on hold for review.
- **Scoped credentials:** changing the maintenance page's custom CSS needs the Themes scope, as custom HTML does.
  `wc/v3` `meta_data` ignores Web Builder keys and `_wp_page_template` for every caller.
- **Headless:** `POST /auth/local` answers 403 `captcha_required` when CAPTCHA keys are set and the login CAPTCHA
  is on or the account is under attack; send the token as `captchaToken`.
- **Bookings:** more than 10,000 persons per type or in total (or more than the product's maximum) is refused.

## [0.5.9] - 2026-11-26

### Security

This release fixes security issues found in an internal review of 0.5.8. GitHub security advisories with
the details will follow. Upgrade every site; sites that run Pursae Commerce should upgrade right away.

- **Pursae Commerce:** cart lines are checked again before an order is placed. Order keys are compared in
  constant time, and a failed database read in a Stripe webhook is retried instead of ignored.
- **Themes:** theme templates read only public settings, theme scripts load only from the theme itself, and
  Live Preview runs the previewed theme in a sandbox.
- **REST API:** callers who are not signed in can send smaller request bodies, and responses no longer show
  database errors.
- **Sign-in limits:** failed attempts are counted per client network, so failures from one network no longer
  lock an account out everywhere.
- **Roles and credentials:** authors and editors get stricter checks for private media, products and other
  content types. Scoped Application Passwords and OAuth tokens get stricter checks too.
- **Hardening:**
  - admin and signed-in responses are not cached;
  - password-reset requests take the same time whether or not the account exists;
  - an OAuth error before consent shows a local page instead of redirecting;
  - the maintenance password set over REST is stored hashed;
  - background tasks recover from panics;
  - a release build no longer trusts a Pursae Manager on a local address.

### Changed

These fixes change what some sites do. Check the ones that apply to you:

- **Editors and products:** editors can no longer edit products or open the product category and tag screens.
  Shop managers and administrators can. A custom role that should edit products needs the `*_products`
  capabilities.
- **Content of disabled plugins:** while Pursae Commerce is off, the generic edit endpoints no longer open
  products, for administrators too. Forum types behave the same way while the forum is off, and so do
  disabled Custom Fields types.
- **Contact forms:** on the generic endpoints, contact forms (`wpcf7_contact_form`) need `manage_options`. The
  contact form screens themselves are unchanged.
- **Content-scoped credentials:** Application Passwords and OAuth tokens that hold only the **content** scope
  (the MCP default included) save HTML filtered at the Author level. Saving raw HTML or script needs the
  **themes** scope. The scope picker marks the themes, plugins and users scopes as equal to full access.
- **Users-scoped credentials:** credentials with the **users** scope can no longer change other accounts'
  e-mail address, password or role.
- **Plugin permissions:** activating a plugin over REST, MCP or `pursae plugin activate` grants only its
  non-dangerous permissions unless you name more. `--grant=all` now means every non-dangerous permission.
  Grant `content:html` and `admin:scripts` by name.
- **Theme package scripts:** a theme package whose manifest loads a script from a remote URL is refused. The
  site falls back to the default theme and the admin shows a notice. No bundled or library theme does this.
- **Sign-in limits (core and Pursae Security):**
  - Failures are counted per client network: an IPv4 address, or an IPv6 /64.
  - Pursae Security's "Per username" lockout locks the account only for the network that failed. A
    remembered device of the account is exempt.
  - An account with many recent failures from all networks counts as under attack. A network that has not
    signed in to it within a day then waits up to 3 seconds before its password is checked, gets two
    failures, and sees the CAPTCHA on `/wp-login` when keys are set.
  - Application Passwords have a budget of their own per network.
  - Per-account lockouts made by earlier versions are no longer enforced.
- **Request body size:** REST JSON bodies are limited to 1 MiB for visitors and front-end members
  (subscribers, customers, forum members), and to 32 MiB for signed-in staff and API credentials. Larger
  bodies get 413 `rest_request_too_large`.

## [0.5.8] - 2026-11-26

### Changed

- **Faster pages with fewer database queries.** A page with child-page and child-category menu links and the
  Latest Posts / Latest Comments blocks went from 65 to 22 queries: ancestors and category paths are resolved
  once per request, menus and the privacy-policy link no longer load post content, previous/next links read
  only what they show, and lists that throw the total away skip `count(*)`. A new partial index
  (`posts_sticky`, migration 0115, built concurrently) finds sticky posts without scanning every post.
- **Pursae Commerce:** a variable product's page and gallery load their images in one query instead of about six
  per variation; the cart page, mini-cart and Store API batch item images, reuse loaded products for
  cross-sells and tax rates within a request, and skip a repeated cart recalculation.
- **Less memory and CPU per request.** The Pursae Security and Maintenance settings caches now actually hit
  (they re-read settings on every request), Cookie consent, Multi Language and CSP settings are memoised the
  same way, the page cache reuses its gzip writers (about 1 MB less garbage per stored page) and stores
  compressed copies at their exact size, three whole-page scans (block styles, upload URLs, image tags) are
  10–130× faster, the forum's URL patterns no longer hold about 8 MB of memory in every process, and
  non-English admin pages translate with less work.
- **Bounded resource use.** On-the-fly CDN image transformations run at most `min(4, CPUs/2)` at a time; a
  multipart request keeps at most 8 MB in memory (1 MB for the store's form check) and spools the rest to the
  temp directory; the backup screen keeps the 20 most recent finished jobs in memory (archives are untouched).

### Fixed

- Theme previews that were evicted or rebuilt no longer leak their whole sandbox site in memory.
- English admin pages no longer grow the admin script-strings cache by one entry per request.
- **Release notes on the Dashboard** keep literal trailing `#`s, blank lines at the start of code blocks and
  shorter backtick fences inside a code block; code spans close only on a backtick run of the same length, and
  excerpts keep a whole word at the limit without running past it.
- **Pursae Manager catalogs:** releases sort by full SemVer (large numeric parts too); a catalog that exceeds its
  page limit, stops short or answers `null` is reported and the last complete cached catalog is kept.
- **Core updates:** an invalid rollback backup (for example a directory at the backup path) is refused before the
  running binary or the update state is touched, and retention never removes a directory.
- **Forum:** whitespace-padded sorts and the search `/page/1/` alias redirect to their canonical URL; only local
  images use attachment metadata for the social image.
- **Web Builder site import:** mixed-case index files belong to their folder, imported folders get valid UTF-8
  placeholder titles, and head elements are shared only when every source page has them complete.
- Packaged theme assets named `index.html` are served at their explicit URLs, and plugins removed after a load
  failure no longer keep a retry delay.

## [0.5.7] - 2026-11-25

### Added

- **Build your own plugin / theme.** Plugins has a **Build your own plugin** button next to Add Plugin and
  Themes a **Build your own theme** button next to Add Theme. The pages explain both kinds (Wasm or native
  plugins; theme packages or Web Builder themes), how to share one with everyone (email hello@pursae.com and
  open a forum topic; after review it is signed and listed) and how to keep one for your own site. New
  developer docs: native plugins, themes with Pursae Web Builder, sharing your theme, and "Your own plugins
  and themes" in Upgrading.

### Changed

- **Core updates no longer hide what they break.** An active plugin that cannot load (after an update: a
  newer `requires`, an unsupported ABI, an untrusted signer, a missing package) stays active, says why on the
  Plugins screen and emails the administrator once, instead of only logging every 10 seconds. A theme package
  that fails to load is named on Themes and the Dashboard (with the default theme shown meanwhile and the
  theme choice kept). Edited files of a bundled theme that Pursae changed since are listed in the Theme File
  Editor with the new original and Restore. Updating an uploaded theme keeps the files edited on the server
  in `themes/.backup/`.
- **A manual core update takes a backup first**, like the automatic one, and pre-update backups now hold the
  plugin packages and theme files besides the database. A failed backup stops the update.

### Fixed

- **The admin bar showed the Hub's dark logo on the dark bar.** With only a light-mode logo set on the Hub,
  the admin bar's mark now keeps the shipped light mark instead of the light-mode logo.

## [0.5.6] - 2026-11-25

### Added

- **Forum: a social image setting.** Forums › Settings has a **Social image** field (a site path or an http(s)
  address). Public forum pages use it for `og:image` and `twitter:image`; empty keeps the Pursae SEO default image.

## [0.5.5] - 2026-11-25

### Added

- **Plugin settings: an `image` field type with the media library picker.** A Wasm plugin's settings page or
  meta box can declare `Type: "image"`: the field shows the image's address, a **Select image** button that
  opens the media library (upload a file or pick one), a preview and Remove. The value is the image URL (an
  http(s) URL or a site-relative path; anything else is refused on save). Blocks and Web Builder widgets
  refuse the type for now. Plugins using it should require 0.5.5.

### Changed

- **The catalog follows Pursae Manager's order.** The theme library and Add Plugins list the Manager's
  listings in the order its operator set on the Manager's Plugins/Themes screens instead of by name; a
  directory theme library and local packages stay sorted by name.
- **Add Plugins reads the Manager catalog live.** A plugin published on the Manager shows at once instead of
  after the 12-hour cache expires; the cached copy is the fallback when the Manager cannot be reached.
- **Release notes as cards.** On Dashboard › Updates every section of the release notes has its colour
  (Added green, Changed blue, Fixed purple, Security red) and each item is a card that shows its title;
  a click opens the details.
- **Installer wording.** The setup token step is headed "Pursae Install" and names the command
  `pursae setup-token`.

### Security

- **Front-end members get no wp-admin and no API credentials.** Accounts whose only capabilities are
  `read`, `level_0` or `forum_participate` (subscribers, forum members, store customers) are sent from
  wp-admin to the forum account page or the home page, cannot create Application Passwords, and their
  existing Application Passwords, OAuth tokens and Goocommerce `ck_` keys no longer sign in. `ck_` keys also
  stop for an account Pursae Security holds for a password change or two-step setup. Authors, editors,
  moderators, shop managers and custom roles keep wp-admin and their credentials.

### Fixed

- **GoCDN S3 client and media metadata.** Copy and multipart results, `Content-Range` totals, listing
  names and continuation tokens are checked; MP3 (Xing, ID3v2.3), MP4 and WAV durations and bitrates are
  read correctly.
- **Settings and CLI.** Cached settings stay consistent with the database and keep their autoload
  visibility; CLI write failures are reported, YAML output quotes numeric-looking strings, the last of a
  repeated flag wins, `--` is kept and malformed global flags are reported.
- **Hello Pursae only with Pursae Web Builder.** The builder's blank-canvas theme is no longer listed,
  previewed or activated while the plugin is off (Themes screen, REST, MCP and CLI); a site that still
  runs it keeps it.
- **Theme cards keep the WordPress layout.** On Appearance › Themes every card has the same footer height:
  the active card shows Customize only (demo content stays in Theme Details), and Activate / Live Preview
  sit beside the name instead of covering it. On Add Themes the category line under the name no longer
  runs out of the card. In the theme preview the close, previous and next icons are centered.

## [0.5.4] - 2026-11-24

### Changed

- **Go plugin SDK: the `wpgotest` fake host behaves like a real site.** `query_posts` defaults to the `post`
  type, accepts `per_page` 0–100 and orders by date by default (also `title`, `modified`, `id`); transients
  expire; nested test hosts restore in order. A plugin test that queried pages without a type, passed
  `per_page` -1 or relied on ID order may need updating.

### Fixed

- **Custom post types keep their own admin list.** The list of a type created in Pursae Custom Fields
  highlights that type's menu instead of Posts, and its status views (All, Published, Drafts …), Mine, the
  author filter, **Add New** and Screen Options stay on that type instead of opening the Posts list.
- **Media and GoCDN: deletions no longer lose files.** A rejected or failed media delete keeps the
  attachment and its files; local files whose delete failed are retried later, and objects of detached
  attachments are removed from the bucket by the daily housekeeping. Linking or cleaning up remote media no
  longer takes over or deletes an object another attachment still uses, and a database error now keeps the
  object instead of deleting it.
- **Dates and feeds.** WordPress date formats accept signed and longer years, a site timezone written as an
  offset (`+05:45`) is honoured, and imported RSS/Atom items dated with US zone abbreviations (EST, PDT …) get
  their real time instead of UTC. Atom `xml:base` links and RSS `guid` permalinks resolve correctly.
- **Links, mail and blocks.** Plain `?p=` links of custom post types, comment feed links of a static front page
  and paged URLs keep their path and fragment. SparkPost and Mandrill sends count as delivered when any
  recipient was accepted, so a retry no longer sends duplicates; an OAuth token reply that is not JSON is
  rejected.
- **Translations.** Lookups match normalized strings, a plural form in a lower language-pack layer is found,
  a standalone `<locale>.mo` counts as installed, and a plugin language pack that cannot be extracted is
  reported.
- **Metrics and core updates.** `/wp-login` requests are grouped correctly, `Flush`, `Hijack` and `ReadFrom`
  keep their errors, and the slow-query limiter is safe under concurrency. A core update stages its backup and
  state with atomic renames and puts the previous backup back if saving the state fails.
- **Translations: JSON language packs pick the right plural form without the core language pack.**
  One-form languages (Japanese, Chinese and the others) no longer fall back to English for counts such as
  "%s seconds", and languages with three or more forms (Russian, Arabic, Polish and the others) no longer
  show the wrong form.
- **Metrics: a negative request duration no longer corrupts the duration histogram.** When the clock stepped
  backwards, the Prometheus duration sum wrapped into a multi-year value; such a duration now counts as zero.
- **Closing a request body while it is still being read no longer races on the idle-timeout flag.**
- **The access log no longer records credential query values.** OAuth codes, preview tokens, nonces,
  password-reset and API keys, `consumer_secret`, `password`, `token` and the same kind of parameter are
  written as `redacted`, even when the query string is malformed.
- **Pursae Security: the options API accepts a passkey requirement.** `POST /pursae/v1/options/security` (and
  the MCP `update_options` tool) only knew the `mfa` and `2fa` requirements, so on a site where a role must use
  a passkey (Two-Factor › Requirement per role) every security update was refused, whatever it changed.
  `passkey` is now accepted, as on the settings screen, while passkeys are allowed.
- **Commerce: cart, coupons, tax rounding, stock holds.** Logging in adds a guest line's quantity to the same
  line already in the account cart (sold individually stays at one). Recalculating an order no longer changes a
  fixed-cart coupon's total by a cent. With prices entered including tax and rounding at subtotal, the order
  lines add up to the charged total. A checkout of a different product no longer drops the stock hold of an
  order still awaiting payment, and taking that hold over cannot leave the units free in between. A payment
  blocked by another order's hold reports the units that are actually free. Coupon e-mail restrictions honour
  every `*` (`*@*.edu`), not only the first.
- **Backup Manager: remote retention, sealed secrets, restore paths.** A remote backup uploaded in the
  same second as another is no longer deleted in its place when their names sort the other way. A secret
  or passphrase that begins with `bkr:v1:` is stored sealed, and sealing fails closed if the system has
  no entropy. Endpoints that embed a metadata or loopback address in NAT64 or 6to4, and Azure's
  WireServer address, are refused even when `PURSAE_BACKUP_S3_ALLOW_PRIVATE=1` (that setting still
  allows loopback, private and carrier-grade NAT addresses). Restoring files no longer follows a symlink
  out of the destination directory, and a database row larger than 64 MB fails the restore instead of
  buffering without a limit.

## [0.5.3] - 2026-11-23

### Fixed

- **Pursae SEO: the front page and the posts page are analyzed as visitors see them.** A Pursae Multi
  Language translation of the front page (served at /tr/, for example) is now analyzed, titled and given
  breadcrumbs and schema as the front page, so it scores like the original; the posts page and its
  translations are scored on the blog listing a visitor sees there, not only their intro text; and the front
  page, whose address is the site root, no longer fails "Keyphrase in slug" (the check is left out of its score).
- **Pursae SEO: a keyphrase with accented letters is found in its slug.** "Keyphrase in slug" compared
  "özgeçmiş" with the slug `ozgecmis` letter by letter and failed; both are now compared without Latin
  accents, as WordPress drops them from slugs.

## [0.5.2] - 2026-11-23

The editor canvas is now the published page: an imported design runs its own scripts in the editor once you
trust it (Live mode), with Interact mode, edits without a reload, Basic mode blocks instead of HTML and Studio's
Edit code. Large WordPress sites and media over 64 MB move with WP to Pursae. Script trust given before this
release is asked once more.

### Added

- **Web Builder: the editor canvas is the published page (Live mode).** A design imported 1:1 as code
  sections now runs its own scripts in the editor, so three.js / WebGL scenes, theme toggles, sliders,
  counters and content a script draws look and work as on the site: the canvas is the page's own document
  at its own address, with the site's shell, header and footer, and each device button is that device's
  viewport (1440 × 900, 768 × 1024, 390 × 844) so `100vh` and media queries match. Live and Safe mode are
  two buttons in the bottom bar; Safe mode is the earlier static canvas. Details and what still differs:
  [code sections](docs/developer/web-builder-code-sections.md#editing).
- **Web Builder: trust is asked once per design, remembered per user, and revocable.** The first time a
  page of an untrusted design with scripts opens, the editor asks to run them with your admin access:
  **Always for this design**, **This session only** or **Not now (safe mode)**. "Always" is stored on the
  server in your own user meta, bound to that installation of the design kit and the hash of its `.js`,
  `.mjs`, `.wasm` and `.svg` files, together with the hashes of the page's inline code you approved; a
  button in the bottom bar stops it. "This session only" covers what the page ran when you answered. A
  kit deleted and uploaded again, a commit that changes the kit's scripts (for every user, the committer
  too; stylesheets, images and fonts keep the trust), and new or changed inline code or another kit on
  the page (an insert, a paste, Edit code, an undo) stop the scripts before the change reaches a frame
  that runs them and ask again. Only users with `unfiltered_html` can run or trust scripts.
- **Web Builder: Interact mode.** The **Interact** button, or holding Alt (⌥ on a Mac), sends clicks and
  keys to the design so a theme toggle, menu, tab or slider can be tried. What the interaction changes
  (`html.dark`, a stored theme) is kept when you go back to editing and is never written into the page.
- **Web Builder: edits without a reload.** In Live mode a text, style, class, attribute, move, duplicate,
  delete or insert is patched into the running page, so animations, the WebGL scene and script state keep
  running. The canvas reloads only when it must (a script changed, a section added or removed), and then
  keeps the scroll position and the theme state.
- **Web Builder: Basic mode shows blocks, not HTML.** A code section is a named block (Hero, Features,
  Pricing, FAQ …) with a small thumbnail (drawn without the design's scripts) and its headings, texts,
  button and link labels and addresses, images, form placeholders and repeated cards as fields. The
  HTML and Head code fields and the palette's HTML / Embed element are Studio only; background,
  decoration and motion settings, which have no effect on a code section, are not offered for one; on a
  mixed page a code section points to Studio. New elements seam patch `0024-basic-seam`.
- **Web Builder: live typing.** Text, label, alt and attribute fields of the Content tab and the Basic
  panel update the canvas while you type (debounced, patched into the running page in Live mode), as
  one history entry per typing session; Escape takes it back.
- **Web Builder: readable element names.** The navigator, canvas outline and Basic panel name elements by
  what they are and say (Menu, Slider, 3D / Canvas, Cards · 6, Hero, Form, Table, Map …) instead of
  "Code", taken from the tag, role, label, text, id or class.
- **Web Builder: Studio "Edit code".** The selected element's own markup (**Whole element**) or its
  **HTML inside** can be edited in a small code editor, checked for unclosed and mismatched tags, applied
  as one undo step, with the editor's ids preserved and unapplied drafts kept.
- **New Web Builder REST routes.** `PUT web-builder/v2/kits/{slug}/trust` stores the calling user's script
  trust of a design kit, and `POST web-builder/v2/documents/{id}/live-frame` renders the Live canvas frame.
  The trust route takes `{trust, code?}` (at most 512 SHA-256 hashes) and answers `{trust, scriptTrust,
  scriptCode}`. `Boot` gains `scriptTrust`, `scriptCode` and `canRunScripts` (additive). See the
  [contract](docs/developer/web-builder-contract.md#3-rest-namespace-web-builderv2).
- Test harnesses for the editor: `builder/test/editor-parity` (editor canvas against the published page,
  pixels and behaviour) and `builder/test/live` (the live frame), both run with Playwright; `PW_CHROMIUM`
  names the browser. See [Testing the editor](docs/developer/web-builder-code-sections.md#testing-the-editor).

### Changed

- **WP to Pursae: very large sites.** The WXR of a package (and of an uploaded WXR file) is read token by token,
  one item at a time, instead of being loaded whole, so the memory an import needs no longer grows with the
  size of the site. A first pass reads the authors and terms and checks the whole file is well formed (a damaged
  file still imports nothing); the second pass imports the items. Packages, resume, re-import and the id map
  behave as before. `PURSAE_WP2P_MAX_CONTENT_MB` and the "content.xml is more than this site imports in one
  go" error are gone.
- **WP to Pursae: media over 64 MB.** Media files of a package are no longer held to the 64 MB upload limit.
  They are streamed from the package to the uploads directory, up to `PURSAE_WP2P_MAX_MEDIA_MB` (default
  4096); the plugin packs files up to 4 GB (filter `wp2p_max_media_bytes`, never above 8 GiB) and gives a big
  file a request of its own. Only one request builds a package at a time, and the package checksum is made over
  several requests on PHP 8.1 and later, so a very large package no longer risks a killed request that repeats
  forever. Update Pursae before sending files over 64 MB: 0.5.0 and 0.5.1 skip them. The upload limit still applies to
  uploads. A WXR element larger than 256 MB (or a CDATA section never closed) fails the import cleanly.
- **Web Builder: "Live edit" is now Live mode, on by default for trusted designs.** The per-session
  "Run this design's scripts" confirmation is replaced by the per-design prompt above; mixed pages
  (code and builder sections) keep their Safe-mode frames and a Preview that runs scripts for a trusted
  design or after the per-session confirmation.
- **Web Builder: the editor's Content Security Policy allows only what its frames need.** A page of code
  sections only gets the style and font origins of its markup, head and kits and `blob:` images and
  media; a mixed page, whose Preview runs the design in frames of the editor's page, also gets the script,
  connect and frame origins the published page allows. The kits' script origins are no longer added to
  every editor page.
- **Pursae SEO: content analysis scores what visitors see.** Pages are rendered like the front end
  (theme template or Pursae Web Builder canvas) and the analysis reads their `<main>`, without navigation,
  sidebars, comments, the title heading or Pursae SEO's table of contents; posts read their rendered content
  (dynamic blocks expanded). A page whose text and images come from its template or a dynamic block no
  longer scores as nearly empty. The editor's live analysis renders the unsaved content the same way.

### Fixed

- **Pursae SEO: a post that passes every check now scores 100.** The *Single title* and *Competing links*
  checks gave 8 points for a pass instead of 9, so a fully green post stopped at 99/100. Both now give 9.
- **Login: the key icon on Log in with a passkey sits on the text line.** WordPress's button icon line height
  pushed it about 10 px below the label.
- **Login: the login page is never shown from the browser's cache.** It now sends `no-store` (as wp-login.php
  does), so going back to it or restoring a tab no longer shows a stale copy, such as the passkey button after
  Pursae Security was switched off.
- **WP to Pursae: killed `pursae import wordpress` runs.** A running import now touches its row every 30
  seconds, so a command that was killed (SIGKILL, a crash, a lost terminal) is recognised after 30 minutes
  instead of 6 hours (still 6 hours for an import started with 0.5.0, which does not heartbeat). Its import is
  closed as failed and the files it extracted (users and orders) are deleted, by the hourly cleanup or at once
  when `pursae import wordpress` is run again. A run whose row was closed meanwhile stops instead of going on,
  and cannot mark the row done afterwards. Failed command-line imports are closed after 7 days like the others.
- **Web Builder: Basic fields and block names keep the gaps between parts of a text.** A heading or label whose
  parts are laid out as blocks (`<br>`, block/flex spans, a flex link with an icon) no longer reads glued
  together ("ENERJİ OSGBSakarya"); the stored markup is unchanged.
- **Web Builder: no "unpublished changes restored" after an undo.** A draft equal to the stored page is not
  offered back when the editor opens.
- **Pursae Web Builder: removing a site import restores the right homepage.** Publishing an import a
  second time (after its report failed to save) recorded the imported page as the site's previous
  homepage, so *Remove this import* set the homepage to a page it had just deleted. Removal also left
  the homepage or posts page pointing at a deleted page when it had been moved to another page of the
  same import. The original homepage is now kept from the first change, and removal resets the
  reading settings whenever they point at a page it deletes.
- **Pursae SEO: the Table of Contents title follows the page language.** With Pursae Multi Language on, the
  default title (General Settings › Table of Contents) is a registered string under *Pursae SEO* on
  Languages › Translations, and each language shows its translation, so the automatic table of contents no
  longer reads "Table of Contents" on Turkish posts. A block's own title is shown as written.
- **Pursae SEO: the Table of Contents no longer touches scripts, styles or comments.** A heading-looking
  string inside a `<script>`, `<style>`, `<textarea>`, `<template>`, `<noscript>` or an HTML comment was
  listed and given an `id`, which broke the page's JavaScript or CSS; those are now skipped. The editor's
  Table of Contents block also reads heading text with an inert `DOMParser`, so markup in another
  author's heading (an `<img onerror>`) no longer runs in your editor.
- **Pursae Security: a required passkey/2FA or a forced password change now also closes the REST API.**
  Past the grace period these only kept the HTML admin on the fix-it screen; the same cookie still got a
  REST nonce from the heartbeat and full REST access, enough to mint an Application Password and skip the
  requirement for good. Cookie-authenticated REST now answers 403 `adminsec_account_action_required` and
  the heartbeat hands out no REST nonce until the account is fixed.

### Security

- **Web Builder: users without `unfiltered_html` get Safe mode only.** They cannot run a design's scripts
  or trust a kit (both routes answer 403), and the canvas's element operations, Basic fields, Edit code
  and Section code are read-only for them (the server already ignored such edits).
- **The Live frame is served only to its creator.** `?wb-live-frame=<token>` is answered at the page's own
  path only to the user who made it, only while they have `unfiltered_html`, only as a same-origin frame,
  for 15 minutes, from memory, with the front end's CSP and nonce, `no-store` and `noindex`. It is never
  given `allow-top-navigation`. Safe mode keeps the static, neutralised copy and the sandbox without
  `allow-scripts`.
- **The Live frame's address is the server's.** Its path is the post's permalink; a `url` in the request
  is ignored, and admin, REST, `wp-content` and `.php` paths are refused. Frames are kept in memory up to
  64 MB in all and 24 MB / 6 frames per user (413 for a larger page), and are served with
  `Referrer-Policy: no-referrer`. When the frame cannot be loaded the canvas stays in Safe mode with a
  notice: the design's scripts never run in a `srcdoc` frame under the editor's own policy.
- **Live text edits are not saved when the design changes the text meanwhile.** A script that rewrites
  the element being edited in place (a counter, a re-render) aborts the edit with a notice.
- **Existing script trust is asked again once.** Trust stored before code hashes (a bare kit
  installation id) is not trust any more.

## [0.5.1] - 2026-11-23

The first 0.5.x update: Cart and Checkout blocks, stock reservation, passkeys, remote backups, metrics, Web
Builder site style and drop-down menus, and completed translations. Releases continue as 0.5.2, 0.5.3…

### Added

- **Cart and Checkout blocks.** The block editor inserts `woocommerce/cart` and `woocommerce/checkout` and edits
  their sections (cross-sells, coupon form, returning customer login, order notes, return to cart link),
  headings, the empty cart message and the checkout's company, apartment and phone fields. The front end
  renders them on the server with the cart and checkout pages of `[goocommerce_cart]` /
  `[goocommerce_checkout]`. Pages imported from WordPress keep WooCommerce's Cart and Checkout blocks and work
  as they were set up there: removed inner blocks hide their sections, the Empty cart block's content shows,
  unknown blocks are ignored.

- **Backup Manager: remote storage.** A new Remote storage tab copies backups to an S3-compatible bucket
  (AWS S3, Cloudflare R2, Backblaze B2, Wasabi, MinIO …), encrypted on the server with a passphrase first
  (AES-256-GCM, scrypt), streamed as a multipart upload so large backups are never held in memory. Optional
  automatic upload of every new manual and scheduled backup, retention of the newest *N* in the bucket,
  *Download and restore* from the bucket, and a connection test. The secret key and passphrase are stored
  sealed and never shown again; `PURSAE_BACKUP_S3_*` and `PURSAE_BACKUP_PASSPHRASE` keep them out of the
  database. The endpoint must be https on a public address, checked after DNS resolution
  (`PURSAE_BACKUP_S3_ALLOW_PRIVATE=1` for a MinIO on your own network). CLI: `pursae backup remote
  status|set|test|list|push|pull|delete` and `pursae backup decrypt`; REST: `/pursae/v1/backups/remote`.
  Without a bucket nothing changes.
- The documented `pg_dump` / `pg_restore` database backup is now tested in CI against PostgreSQL 16 and 17.
- **Passkeys in Pursae Security.** Users add any number of named passkeys under Users › Security and log in
  with them from the login form, by the button or the browser's passkey autofill, without typing a username.
  After a password, a passkey also works as the second step. Settings › Two-Factor switches passkeys off,
  decides whether a passkey sign-in counts as two-step login (default) or only replaces the password, and can
  require a passkey per role. Challenges are single use and expire after 5 minutes; a passkey whose signature
  counter goes backwards is refused as a possible copy.
- **Commerce: stock is reserved during checkout.** Placing an order holds its stock for *Hold stock
  (minutes)* while the customer pays (WooCommerce's `wc_reserve_stock_for_order`, new table
  `goo_reserved_stock`, expand-only migration `0113`), so the last unit can no longer be sold to two
  customers paying at the same time: the second checkout is told it is out of stock before paying. The hold
  ends when the order is paid, put on hold, cancelled or failed, or when the time runs out.
- **Prometheus metrics and slow query log.** `PURSAE_METRICS=1` with `PURSAE_METRICS_ADDR` (own listener) or
  `PURSAE_METRICS_TOKEN` (bearer token, `/metrics` on the site port) exposes request counts and duration
  histograms by route group and status class, requests in flight, the database pool, the Go runtime and build
  info, written by a small built-in text-format writer: no new dependency, fixed memory (about 12 KB of heap, no
  allocation per request), no URL or user labels. Off by default and not installed at all while off.
  `PURSAE_SLOW_QUERY=250ms` logs (SQL text only, never arguments) and counts slow database queries. See
  [metrics](docs/developer/operations/metrics.md).

- **Pursae SEO: SEO Details column and Table of Contents.** The posts and pages lists show one SEO Details
  column: the score as "84 / 100", the focus keyword, the schema type, readability and internal, external and
  incoming link counts. A new Table of Contents block (Pursae SEO category) lists the post's headings with
  jump links and gives headings without an id one; SEO › General Settings › Table of Contents sets its
  defaults (title, heading levels, numbered, collapsible) and can insert it automatically before the first
  heading of chosen post types.
- **Block theme sites point to Web Builder.** Importing a WordPress site that uses a block theme turns its
  navigation menus (`wp_navigation`) into ordinary menus (links to imported posts and terms kept, submenus
  as sub-items, the first one on the Primary Menu location when it is free). Its templates, template parts,
  global styles and fonts are counted in one report line with a link to the Theme Builder instead of one
  "Invalid post type" line each. New guide: [coming from the Site Editor](docs/developer/web-builder-site-editor.md).
- **Web Builder site style.** One brand colour, font pair, fonts and corners for the whole site (the Site
  Editor's global styles): **Items › Globals › Site style** saves a design's look as the site style, and
  pages and templates that follow it share it. New pages and templates start with it; after a change,
  Settings › Web Builder › Regenerate pages publishes the designs that follow it again. Contract: additive
  `Boot.siteStyle`, `doc.site.global`, site-settings `site_style` / `site_style_outdated`.
- **Web Builder drop-down menus.** Navigation sections bound to a menu location and the Menu widget open
  sub-menus as drop-downs on hover and keyboard focus (the third level indented inside); in the mobile
  menu they sit indented under their parent. Pages published earlier keep the flat list until they are
  published again. New `data-wb-menu-tree="dropdown"` placeholder (contract §11.5).

### Changed

- **Translations completed.** The 567 admin strings added since the language packs were last updated (Pursae
  product updates, forum, remote storage, import recovery, setup wizard and more) are now translated in every
  `web/languages/wpgo-*.json` pack except the English variants; regional variants share their base language.

### Fixed

- **Web Builder design import recovers from interruptions.** Retrying an import skips pages it already
  finished and keeps their later changes; scheduled results show as pending publication; the homepage and
  its rollback record are written together, and undo restores the previous homepage without deleting a
  reused page. Retries keep the original removal record and kit, kit files are restored when saving
  settings fails, and the wizard stops before publishing if an old staging folder cannot be cleared.
- **Interrupted media transfers in design imports.** A retry reuses the attachments it already created
  (same IDs and URLs), files of a rejected attachment are cleaned up, zero-byte multipart uploads are
  rejected like empty raw uploads, and the removal confirmation lists the remaining Media Library items.

### Database

- Migration 0112: `adminsec_passkey_users`, `adminsec_passkeys`, `adminsec_passkey_ceremonies`.
- Migration 0113: `goo_reserved_stock`.
- Both only add, so 0.5.0 still runs on the new schema.

### Internal

- Dependency updates (Dependabot), including TypeScript 7 and vitest 5 for the Web Builder.

## [0.5.0] - 2026-11-22

0.5.0, the stable beta: the contract is frozen (see [compatibility](docs/developer/compatibility.md)),
environment variables are renamed to `PURSAE_*`, and a whole WordPress site, WooCommerce store included, can
move to Pursae with users keeping their passwords. Same code as 0.5.0-rc.1; this section repeats its notes.
Later releases are 0.5.1, 0.5.2…

### Added

- **Move a WordPress site to Pursae (WP to Pursae).** Tools › Import › From WordPress imports a whole site
  from the WP to Pursae plugin's package. Users keep their WordPress passwords; content, media, menus and
  settings move, and so does the WooCommerce store: products, tax rates, coupons, orders with refunds and
  notes, and customers. Upload a package with its key, or generate a one-time migration token and let the
  plugin send it. `pursae import wordpress <package> --key=…` and `pursae import wordpress-token` do the
  same from the command line. Importing the same site again, or resuming one that stopped, adds only what
  is new. Accounts are merged only when the e-mail address matches; imported orders keep their WordPress
  order numbers. Packages and extracted files of imports that stopped are deleted after 7 days, and import
  reports keep no e-mail addresses or logins.
- **WP to Pursae WordPress plugin** (`integrations/wordpress/wp-to-pursae`). Install it on a WordPress
  site, open Tools › Move to Pursae, and move the whole site in one go. The package is built in short,
  resumable requests; on multisite only a super admin can use it. Download an encrypted package, or send
  it straight to Pursae with a one-time migration token, resuming if the connection drops. Works with
  WooCommerce's HPOS and the older order storage. WP-CLI: `wp pursae export`, `wp pursae push`. Turkish
  translation included. Docs: [Migrate from WordPress](docs/developer/operations/migrate-from-wordpress.md).
- `docs/developer/compatibility.md`: what is stable across 0.5.x (REST `wp/v2` and `pursae/v1`, CLI,
  `PURSAE_*` variables, plugin ABI v1, theme package, schema rules, MCP tool names), what is not, the
  deprecation process and versioning.
- Plugin manifest field `abi` (plugin ABI version, default 1; set it only for ABI 2 and later, together
  with `requires` 0.5.0 or later). Pursae refuses to install or activate a plugin built for an ABI it does
  not support (this release supports 1).
- Release archives `pursae-<os>-<arch>.tar.gz` (`.zip` on Windows) with the binary, LICENSE, NOTICE,
  LICENSES/ and a README, next to the bare binaries; SHA256SUMS covers both.
- A hardened systemd unit (`deploy/systemd/pursae.service`) that keeps Dashboard › Updates working, and a
  guide to installing a release binary as a service, updating and uninstalling.
- GitHub issue forms (bug report, feature request) and a pull request template.

### Changed

- Environment variables are now named `PURSAE_*` (`PURSAE_SITE_URL`, `PURSAE_SECRET`, …). Compose files,
  `.env.example`, the Docker image and the docs use the new names; compose still reads an existing `.env`
  with `WPGO_*` names.
- `pursae` is the binary's primary name in `make build` output and the docs.
- PostgreSQL 16 and 17 are the supported versions; CI runs the test suite on both.
- Backup Manager's Page builder part backs up the Web Builder's `web_builder_*` tables.
- Docs: the REST API endpoint reference matches the code, and a test keeps it in sync; feature docs for
  Custom Fields, Web Builder, Maintenance and Multi Language are corrected; README lists what is not
  supported; the install guide's build command and systemd example are corrected.

### Deprecated

- `WPGO_*` environment variables: still read when the `PURSAE_*` name is unset or empty, with a start-up
  warning naming the replacement. Docker users update the compose files before renaming `.env`. Removed no
  earlier than 1.0.
- The `wpgo` binary name (`bin/wpgo`, `/usr/local/bin/wpgo`): use `pursae`. Removed no earlier than 1.0.

### Fixed

- Personal data export and erasure: Contact Form entries, Web Builder form submissions and contact form
  webhook jobs match on the form's e-mail fields and on the account that sent them while signed in; an
  address typed into another field no longer makes the message that person's. Messages stored before this
  release match fields named `email`, `e-mail`, `your-email`, `eposta` or `email-NNN` and, for Contact Form
  entries, the e-mail fields of their form as it is now.
- Users › Delete: deleting two accounts that liked the same forum post no longer fails. The likes a deleted
  account gave stay as anonymous likes, so posts keep their like counts and authors keep their points.

### Removed

- Unused plugin logo images from the admin assets.

### Database

- Migration 0110: `gontact_entries` and `web_builder_form_submissions` get `email_fields` and `user_id`.
- Migration 0111: `wp2p_migrations` and `wp2p_map` for WordPress imports.
- Both only add, so 0.4.x still runs on the new schema.

### Internal

- CI smoke-tests the Linux and macOS release binaries, builds and checks the Docker image, and runs a
  wp-admin browser smoke test (`make e2e`); `make smoke` smoke-tests a local build.
- Docker base images are pinned by digest and govulncheck to a fixed version; Dependabot proposes weekly
  updates.

## [0.5.0-rc.1] - 2026-11-22

Release candidate for 0.5.0, the stable beta: the contract is frozen (see
[compatibility](docs/developer/compatibility.md)), environment variables are renamed to `PURSAE_*`, and a
whole WordPress site, WooCommerce store included, can move to Pursae with users keeping their passwords.
Published on the beta channel; 0.5.0 follows after at least a week on real sites.

### Added

- **Move a WordPress site to Pursae (WP to Pursae).** Tools › Import › From WordPress imports a whole site
  from the WP to Pursae plugin's package. Users keep their WordPress passwords; content, media, menus and
  settings move, and so does the WooCommerce store: products, tax rates, coupons, orders with refunds and
  notes, and customers. Upload a package with its key, or generate a one-time migration token and let the
  plugin send it. `pursae import wordpress <package> --key=…` and `pursae import wordpress-token` do the
  same from the command line. Importing the same site again, or resuming one that stopped, adds only what
  is new. Accounts are merged only when the e-mail address matches; imported orders keep their WordPress
  order numbers. Packages and extracted files of imports that stopped are deleted after 7 days, and import
  reports keep no e-mail addresses or logins.
- **WP to Pursae WordPress plugin** (`integrations/wordpress/wp-to-pursae`). Install it on a WordPress
  site, open Tools › Move to Pursae, and move the whole site in one go. The package is built in short,
  resumable requests; on multisite only a super admin can use it. Download an encrypted package, or send
  it straight to Pursae with a one-time migration token, resuming if the connection drops. Works with
  WooCommerce's HPOS and the older order storage. WP-CLI: `wp pursae export`, `wp pursae push`. Turkish
  translation included. Docs: [Migrate from WordPress](docs/developer/operations/migrate-from-wordpress.md).
- `docs/developer/compatibility.md`: what is stable across 0.5.x (REST `wp/v2` and `pursae/v1`, CLI,
  `PURSAE_*` variables, plugin ABI v1, theme package, schema rules, MCP tool names), what is not, the
  deprecation process and versioning.
- Plugin manifest field `abi` (plugin ABI version, default 1; set it only for ABI 2 and later, together
  with `requires` 0.5.0 or later). Pursae refuses to install or activate a plugin built for an ABI it does
  not support (this release supports 1).
- Release archives `pursae-<os>-<arch>.tar.gz` (`.zip` on Windows) with the binary, LICENSE, NOTICE,
  LICENSES/ and a README, next to the bare binaries; SHA256SUMS covers both.
- A hardened systemd unit (`deploy/systemd/pursae.service`) that keeps Dashboard › Updates working, and a
  guide to installing a release binary as a service, updating and uninstalling.
- GitHub issue forms (bug report, feature request) and a pull request template.

### Changed

- Environment variables are now named `PURSAE_*` (`PURSAE_SITE_URL`, `PURSAE_SECRET`, …). Compose files,
  `.env.example`, the Docker image and the docs use the new names; compose still reads an existing `.env`
  with `WPGO_*` names.
- `pursae` is the binary's primary name in `make build` output and the docs.
- PostgreSQL 16 and 17 are the supported versions; CI runs the test suite on both.
- Backup Manager's Page builder part backs up the Web Builder's `web_builder_*` tables.
- Docs: the REST API endpoint reference matches the code, and a test keeps it in sync; feature docs for
  Custom Fields, Web Builder, Maintenance and Multi Language are corrected; README lists what is not
  supported; the install guide's build command and systemd example are corrected.

### Deprecated

- `WPGO_*` environment variables: still read when the `PURSAE_*` name is unset or empty, with a start-up
  warning naming the replacement. Docker users update the compose files before renaming `.env`. Removed no
  earlier than 1.0.
- The `wpgo` binary name (`bin/wpgo`, `/usr/local/bin/wpgo`): use `pursae`. Removed no earlier than 1.0.

### Fixed

- Personal data export and erasure: Contact Form entries, Web Builder form submissions and contact form
  webhook jobs match on the form's e-mail fields and on the account that sent them while signed in; an
  address typed into another field no longer makes the message that person's. Messages stored before this
  release match fields named `email`, `e-mail`, `your-email`, `eposta` or `email-NNN` and, for Contact Form
  entries, the e-mail fields of their form as it is now.
- Users › Delete: deleting two accounts that liked the same forum post no longer fails. The likes a deleted
  account gave stay as anonymous likes, so posts keep their like counts and authors keep their points.

### Removed

- Unused plugin logo images from the admin assets.

### Database

- Migration 0110: `gontact_entries` and `web_builder_form_submissions` get `email_fields` and `user_id`.
- Migration 0111: `wp2p_migrations` and `wp2p_map` for WordPress imports.
- Both only add, so 0.4.x still runs on the new schema.

### Internal

- CI smoke-tests the Linux and macOS release binaries, builds and checks the Docker image, and runs a
  wp-admin browser smoke test (`make e2e`); `make smoke` smoke-tests a local build.
- Docker base images are pinned by digest and govulncheck to a fixed version; Dependabot proposes weekly
  updates.

## [0.4.1] - 2026-11-22

A livelier login screen, a readable Pursae News box, the team on About Pursae, forum data anonymized on
erasure, WordPress-matching pattern permissions, and the last Elementor-derived parts removed (the
project is GPL-2.0-or-later throughout).

### Added

- Login screens: the Pursae mascot comes alive. Its eyes follow the pointer, it glances around and
  blinks, and it looks away while you type a hidden password (and peeks when you show it).
  Reduced-motion users get a static mark. Sites with a custom Hub logo are unchanged.
- About Pursae: an "Our team" section with photo cards and social links (photos bundled with the admin,
  light and dark modes, Turkish translation).

### Changed

- Pursae Forum: Tools › Erase Personal Data anonymizes a member's forum data. Their topics and replies
  stay published as "Deleted user", with author, IP and revision authorship removed. Likes they gave stay
  as anonymous likes, so no other member's points change. Their points, subscriptions and forum profile
  (bio, uploaded photo, badges, settings, draft) are deleted. Reports they filed stay without reporter or
  note. The account and its forum sign-in are kept.
- Pursae Forum: posts without an author (erased or deleted accounts) show "Deleted user" across the
  front end, replacing "Former member" and the missing name in lists.
- The admin footer's Pursae link goes to pursae.com instead of GitHub.
- The plugin activation screen ("How would you like to set it up?") is left-aligned like the setup guide.

### Fixed

- Dashboard › Pursae News shows the release notes readably: rendered Markdown (no raw `###`, `-` or
  backticks, no double-escaped `&#39;`), a localized release date with relative age, an Update available /
  New badge, a short digest with colour-coded Added / Changed / Fixed / Security labels, and links to the
  full notes, Updates and Update now. Dashboard › Updates shows the full release notes.
- Patterns: creating a pattern requires `publish_posts`, as in WordPress. Contributors can still read and
  use patterns but no longer see Add Pattern, Import from JSON or the editor's Create pattern item, and
  `POST /wp/v2/blocks` returns 403 `rest_cannot_create` for them.
- Geist, Geist Mono, Google Sans and Google Sans Code from the Web Builder's font library are served
  locally like the other library fonts.

### Removed

- The last Elementor-derived parts: migrations 0005–0007 are empty steps (existing databases keep their
  history; 0028 already dropped the tables), the Google Fonts list generated from Elementor is replaced by
  the Web Builder's own font library, and Elementor's unused plugin icon is deleted. NOTICE no longer lists
  Elementor, and `LICENSES/GPL-3.0.txt` is gone.

### Database

- Migration 0109: `forum_likes.user_id` is nullable (anonymous likes); one like per member and post is
  enforced by a partial unique index. It only adds, so 0.4.0 still runs on the new schema.

## [0.4.0] - 2026-11-21

Editor gaps, complete personal-data tools, licensing notices and a security policy, plus WordPress
migration of passwords and WooCommerce products.

### Added

- REST `POST /wp/v2/media/{id}/edit`: the block editor's image crop, rotate and flip save a new
  "-edited" attachment, as in WordPress.
- Link previews in the block editor: `/wp-block-editor/v1/url-details` returns the page title,
  description, icon and image (cached for an hour).
- Patterns screen (`edit.php?post_type=wp_block`, Appearance › Patterns) with sync status, author,
  pattern categories and date; edit, trash, Export as JSON and Import from JSON. Patterns open in the
  block editor.
- `wp_pattern_category` taxonomy: REST CRUD, assignment through `/wp/v2/blocks`, the editor's category
  picker, an admin screen, and WXR export and import.
- Users moved from WordPress keep their passwords: WordPress 6.8+ bcrypt, phpass, plain bcrypt, legacy
  MD5 and PHP argon2i/argon2id hashes are verified and rehashed to argon2id at the first sign-in.
  `pursae user create --user_pass_hash` imports such a hash as-is.
- WordPress import: WooCommerce products and variations from a WXR file go into Pursae Commerce, with
  prices, stock, attributes, images, categories, tags, shipping classes, upsells, cross-sells, grouped
  products and reviews. Orders, refunds and coupons are counted in the report, not imported.
- `SECURITY.md`: supported versions, private vulnerability reporting through GitHub security advisories,
  response targets and disclosure policy.
- Security docs: every outbound connection of the core and the built-in plugins and how to turn each
  off, the core firewall (`WPGO_FIREWALL`), the setup token and the Web Builder trust model.
- `LICENSES/` with the full texts of every license used by bundled components; the Docker image ships
  `LICENSE`, `NOTICE` and `LICENSES/` in `/usr/share/doc/pursae/`. The Web Builder build writes
  `web/web-builder/THIRD_PARTY_LICENSES.txt`.

### Changed

- `NOTICE` lists every bundled third-party component (WordPress libraries, block editor packages,
  fonts, Web Builder, Flipbook, map and geolocation data, Go modules, Docker base image) with version,
  license, copyright holder and source.
- Web Builder (breaking): a code binding's custom field whose name no Pursae Custom Fields field group
  defines (other than a site import's `design_<n>` / `list<n>_<k>`) now renders empty instead of the
  post's plain meta; define a field group for it. `web_builder_bind` warns about such names.

### Fixed

- Personal data export and erasure now cover Pursae Contact Form entries, Web Builder form
  submissions, maintenance page subscribers, Pursae Forum data (posts, profile, likes, points,
  subscriptions, reports), Commerce billing/shipping fields, saved payment methods and gift cards,
  contact form notifications with the person as Reply-To, finished mail jobs and contact form webhook
  jobs; security logs are exported and reported as retained.
- `/wp-admin/edit.php?post_type=wp_block` no longer answers "Invalid post type."
- Patterns created as "Not synced" keep their sync status (`meta.wp_pattern_sync_status`).

### Security

- URL details are fetched only from public addresses (checked at connect time and on every redirect),
  on ports 80/443/8080, with a 10 s timeout and a 150 KB cap.
- Work factors of imported password hashes are capped, and a wrong password against a legacy hash takes
  as long as the unknown-user path, so response times do not reveal which accounts exist.
- Web Builder: a code binding no longer prints arbitrary non-underscore post meta of the posts a loop
  shows.

## [0.3.0] - 2026-11-21

Safe upgrades: every release is now gated on green CI, every pull request proves that upgrading from
older releases keeps the data, and an older binary no longer runs silently on a newer schema.

### Added

- Release gate: `tools/release.sh` refuses to publish a commit without a successful CI run on GitHub
  (every job green), a stable release from a branch other than `main`, or a stable version without a
  CHANGELOG section. `RELEASE_SKIP_CI_CHECK=1` overrides the CI check in an emergency, with a warning.
- Release notes come from this file's section for the version (`NOTES_FILE` still overrides them).
- golangci-lint runs in CI (new issues only) and as `make lint`.
- Upgrade-path test (`make upgrade-test`, CI job `upgrade`): installs v0.2.0 and the last three releases,
  seeds users, content, media, menus, settings and a Web Builder page through each release's own paths,
  then migrates to the current code and checks that every seeded value, login and file survived.
- Migration lint: new migrations need a unique `NNNN_name.sql` number, and destructive statements
  (DROP TABLE/COLUMN, ALTER … TYPE, RENAME) need a `-- pursae:contract` marker.
- Schema guard: the database records the oldest release that may run on it (`schema_meta`, floor
  0.2.4). A binary below the floor that finds migrations it does not know refuses to start with an
  actionable message; `WPGO_ALLOW_OLDER_BINARY=1` overrides it. `/readyz` reports the condition.
- Automatic core updates write a database backup (`pre-update-*.zip`, newest 3 kept) first and skip
  the update, with a notice in Dashboard › Updates, when the backup fails.

### Changed

- A core update is confirmed when `/readyz` answers 200 (database reachable, no pending migration,
  schema guard satisfied) instead of when `/wp-login` answers below 500.
- Automatic updates stay within the installed minor version; 0.3.x → 0.4.0 needs a click in
  Dashboard › Updates.
- Reinstall refuses to go back to a release below the schema's floor.
- Docs: `upgrading.md` describes the expand/contract policy for schema changes instead of claiming that
  releases only add schema (0028, 0038 and 0105 drop tables or columns).
