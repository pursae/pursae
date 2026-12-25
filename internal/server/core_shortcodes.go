package server

import (
	"context"
	"fmt"
	"html"
	"mime"
	"net"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"wpgo/internal/blocks"
	"wpgo/internal/store"
	"wpgo/internal/wp"
)

// The core's own shortcodes (wp-includes/media.php, class-wp-embed.php): [caption], [gallery],
// [playlist], [audio], [video] and [embed]. The classic editor writes [caption] and [gallery] itself,
// and posts from before the block editor are full of them. A YouTube, Vimeo, … address alone in a
// paragraph, and the Embed block, become the provider's player here too. Players are built from the
// address, without asking the provider: a page never waits for another server.

var coreShortcodeTags = []string{"audio", "caption", "embed", "gallery", "playlist", "video", "wp_caption"}

var coreShortcodeRe = regexp.MustCompile(`\[(?:audio|caption|embed|gallery|playlist|video|wp_caption)\b`)

// coreShortcodes expands the core's shortcodes in rendered content. A plugin that registers one of the
// tags replaces it, as add_shortcode() does.
func (s *Server) coreShortcodes(ctx context.Context, content string, pluginTags []string) string {
	content = s.autoEmbed(ctx, content)
	if !coreShortcodeRe.MatchString(content) {
		return content
	}
	tags := coreShortcodeTags
	if len(pluginTags) > 0 {
		tags = slices.DeleteFunc(slices.Clone(tags), func(t string) bool { return slices.Contains(pluginTags, t) })
	}
	return wp.DoShortcode(content, tags, func(tag string, a map[string]string, inner string) string {
		switch tag {
		case "caption", "wp_caption":
			return captionShortcode(a, inner)
		case "gallery":
			return s.galleryShortcode(ctx, a)
		case "playlist":
			return s.playlistShortcode(ctx, a)
		case "audio", "video":
			return s.mediaShortcode(ctx, tag, a, inner)
		}
		u := strings.TrimSpace(html.UnescapeString(wp.StripTags(inner)))
		if u == "" {
			u = shortcodeText(a, "src")
		}
		return s.embedOrLink(ctx, u, shortcodeInt(a, "width"), shortcodeInt(a, "height"))
	})
}

// restContent is content.rendered of the REST API: the blocks or the classic filters, then the
// shortcodes. Those of a visitor's cart, checkout and account stay as written: a REST client has no
// store session.
func (s *Server) restContent(ctx context.Context, rc *renderCtx, p *store.Post) string {
	ctx = withRender(ctx, rc)
	var out string
	if blocks.HasBlocks(p.Content) {
		out = blocks.Render(ctx, p.Content)
	} else {
		out = wp.Autop(s.embedOwnLines(ctx, p.Content))
	}
	prev := rc.postID
	rc.postID = p.ID // [gallery] shows the post's own images
	defer func() { rc.postID = prev }()
	out = s.doShortcodes(ctx, out)
	out = s.gontactShortcodes(ctx, out)
	out = s.flipbookContent(ctx, out)
	out = s.gooikeShortcodes(ctx, out)
	return s.gooCatalogShortcodes(ctx, out)
}

// allShortcodeTags are the shortcodes this server knows, those of built-in plugins that are off too.
func (s *Server) allShortcodeTags() []string {
	tags := slices.Concat(coreShortcodeTags, []string{"contact-form-7", "contact-form", flipbookTag,
		"gooike_preferences", "gooike_cookie_table", "gooike_do_not_sell", "gooike_consent_id", "goocommerce_wishlist", "goocommerce_compare"},
		gooShortcodeTags(), forumShortcodeTags, seogoBreadcrumbTags)
	if s.plugins != nil && s.plugins.rt != nil {
		tags = append(tags, s.plugins.rt.ShortcodeTags()...)
	}
	return tags
}

// excerptSource is the text an automatic excerpt is cut from (wp_trim_excerpt()): the content without the
// blocks and shortcodes whose output is no text (a video address, an accordion, a form, a product list).
func (s *Server) excerptSource(content string) string {
	return s.stripShortcodes(stripBlocks(excerptBlocks(gmemStripShortcodes(content))))
}

// The blocks an automatic excerpt reads (excerpt_remove_blocks()); a list item is read with its list.
var (
	excerptTextBlocks = map[string]bool{"": true, "core/freeform": true, "core/heading": true, "core/html": true, "core/list": true, "core/list-item": true,
		"core/media-text": true, "core/paragraph": true, "core/preformatted": true, "core/pullquote": true, "core/quote": true, "core/table": true, "core/verse": true}
	excerptWrapperBlocks = map[string]bool{"core/columns": true, "core/column": true, "core/group": true}
)

// excerptBlocks drops the blocks that hold no running text. The "Read more" and page break markers stay:
// the callers cut the text there.
func excerptBlocks(content string) string {
	if !strings.Contains(content, "<!-- wp:") {
		return content
	}
	var out strings.Builder
	var read func(list []*blocks.Block)
	text := func(b *blocks.Block) bool {
		for _, in := range b.InnerBlocks {
			if !excerptTextBlocks[in.Name()] {
				return false
			}
		}
		return true
	}
	read = func(list []*blocks.Block) {
		for _, b := range list {
			switch name := b.Name(); {
			case excerptWrapperBlocks[name]:
				read(b.InnerBlocks)
			case name == "core/more" || name == "core/nextpage" || excerptTextBlocks[name] && text(b):
				out.WriteString(blocks.Serialize([]*blocks.Block{b}))
				out.WriteByte('\n')
			}
		}
	}
	read(blocks.Parse(content))
	return out.String()
}

// stripShortcodes is strip_shortcodes().
func (s *Server) stripShortcodes(text string) string {
	if !strings.Contains(text, "[") {
		return text
	}
	return wp.DoShortcode(text, s.allShortcodeTags(), func(string, map[string]string, string) string { return "" })
}

// --- attributes ---------------------------------------------------------------------------------

func shortcodeText(a map[string]string, key string) string {
	return strings.TrimSpace(html.UnescapeString(a[key]))
}

func shortcodeInt(a map[string]string, key string) int {
	n, err := strconv.Atoi(strings.TrimSuffix(shortcodeText(a, key), "px"))
	if err != nil || n < 0 || n > 10000 {
		return 0
	}
	return n
}

func shortcodeOn(a map[string]string, key string) bool {
	switch strings.ToLower(shortcodeText(a, key)) {
	case "1", "true", "on", "yes", key:
		return true
	}
	return false
}

func shortcodeIDs(v string) []int64 {
	var out []int64
	for _, f := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' }) {
		if n, err := strconv.ParseInt(f, 10, 64); err == nil && n > 0 && !slices.Contains(out, n) && len(out) < 500 {
			out = append(out, n)
		}
	}
	return out
}

var shortcodeClassRe = regexp.MustCompile(`[^A-Za-z0-9_ -]+`)

func shortcodeClass(v string) string {
	return strings.Join(strings.Fields(shortcodeClassRe.ReplaceAllString(v, "")), " ")
}

// --- [caption] ----------------------------------------------------------------------------------

var captionImageRe = regexp.MustCompile(`(?is)^\s*((?:<a\s[^>]*>\s*)?<img\s[^>]*>(?:\s*</a>)?)(.*)$`)

// captionShortcode is img_caption_shortcode() with HTML5 markup.
func captionShortcode(a map[string]string, inner string) string {
	image, text := inner, a["caption"] // caption="…" is the form of WordPress before 3.4
	if text == "" {
		if m := captionImageRe.FindStringSubmatch(inner); m != nil {
			image, text = m[1], m[2]
		}
	}
	text = strings.TrimSpace(wp.KsesPost(text))
	width := shortcodeInt(a, "width")
	if width < 1 || text == "" {
		return inner
	}
	id, describedBy, captionID := shortcodeClass(shortcodeText(a, "id")), "", ""
	id = strings.ReplaceAll(id, " ", "")
	if id != "" {
		cid := "caption-" + strings.ReplaceAll(id, "_", "-")
		id, describedBy, captionID = ` id="`+id+`"`, ` aria-describedby="`+cid+`"`, ` id="`+cid+`"`
	}
	align := shortcodeClass(shortcodeText(a, "align"))
	if align == "" {
		align = "alignnone"
	}
	class := strings.TrimSpace("wp-caption " + align + " " + shortcodeClass(shortcodeText(a, "class")))
	return fmt.Sprintf(`<figure%s%s style="width: %dpx; max-width: 100%%" class="%s">%s<figcaption%s class="wp-caption-text">%s</figcaption></figure>`,
		id, describedBy, width, class, image, captionID, text)
}

// --- [gallery] and [playlist] ---------------------------------------------------------------------

// shortcodeMedia loads the media of a [gallery] or [playlist]: the ids in their order, or what is
// attached to the post.
func (s *Server) shortcodeMedia(ctx context.Context, a map[string]string, kind string) []*store.Attachment {
	rc := renderFrom(ctx)
	ids := shortcodeIDs(shortcodeText(a, "ids"))
	if len(ids) == 0 {
		ids = shortcodeIDs(shortcodeText(a, "include"))
	}
	var list []*store.Attachment
	if len(ids) > 0 {
		m, err := s.store.GetAttachments(ctx, ids)
		if err != nil {
			return nil
		}
		for _, id := range ids {
			if at := m[id]; at != nil {
				list = append(list, at)
			}
		}
	} else {
		post := int64(shortcodeInt(a, "id"))
		if post == 0 && rc != nil {
			post = rc.postID
		}
		if post == 0 {
			return nil
		}
		order, by := "asc", "menuOrder"
		if strings.EqualFold(shortcodeText(a, "order"), "desc") {
			order = "desc"
		}
		switch f, _, _ := strings.Cut(strings.ToLower(shortcodeText(a, "orderby")), " "); f {
		case "title":
			by = "title"
		case "post_date", "date":
			by = "date"
		case "id":
			by = "id"
		}
		got, _, err := s.store.QueryAttachments(ctx, store.AttachmentQuery{PostID: &post, MimePrefix: []string{kind}, OrderBy: by, Order: order, PerPage: 500, Page: 1,
			Exclude: shortcodeIDs(shortcodeText(a, "exclude"))})
		if err != nil {
			return nil
		}
		list = got
	}
	list = slices.DeleteFunc(list, func(at *store.Attachment) bool {
		return !strings.HasPrefix(at.Mime, kind+"/") || !s.acfgoAttachmentReadable(ctx, at)
	})
	if strings.EqualFold(shortcodeText(a, "orderby"), "rand") && len(list) > 1 { // the same order for a page until its content changes: pages are cached
		n := len(list)
		slices.SortStableFunc(list, func(x, y *store.Attachment) int { return int(x.ID*7919%int64(n*31)) - int(y.ID*7919%int64(n*31)) })
	}
	return list
}

// galleryShortcode is gallery_shortcode() with HTML5 markup and a grid of its own: themes made for the
// block editor have no styles for it.
func (s *Server) galleryShortcode(ctx context.Context, a map[string]string) string {
	list := s.shortcodeMedia(ctx, a, "image")
	rc := renderFrom(ctx)
	if len(list) == 0 || rc == nil {
		return ""
	}
	size := shortcodeClass(shortcodeText(a, "size"))
	if size == "" {
		size = "thumbnail"
	}
	var sb strings.Builder
	link := strings.ToLower(shortcodeText(a, "link"))
	wrap := func(at *store.Attachment, img string) string {
		if link == "none" {
			return img
		}
		return `<a href="` + html.EscapeString(s.uploadURL(ctx, at.FilePath)) + `">` + img + `</a>`
	}
	if rc.feed {
		sb.WriteString("\n")
		for _, at := range list {
			sb.WriteString(wrap(at, string(s.attachmentImage(ctx, at, size, "attachment-"+size+" size-"+size))) + "\n")
		}
		return sb.String()
	}
	columns := shortcodeInt(a, "columns")
	if columns < 1 || columns > 9 {
		columns = 3
	}
	id := rc.uniqueID("gallery-")
	fmt.Fprintf(&sb, "<style>#%s{display:grid;grid-template-columns:repeat(%d,minmax(0,1fr));gap:1em}#%s .gallery-item{margin:0;width:auto;max-width:none;float:none}#%s img{max-width:100%%;height:auto}</style>\n",
		id, columns, id, id)
	fmt.Fprintf(&sb, `<div id="%s" class="gallery galleryid-%d gallery-columns-%d gallery-size-%s">`, id, rc.postID, columns, size)
	for _, at := range list {
		orientation := "landscape"
		if at.Height > at.Width {
			orientation = "portrait"
		}
		caption, described := strings.TrimSpace(wp.KsesPost(at.Caption)), ""
		cid := id + "-" + itoa64(at.ID)
		if caption != "" {
			described = cid
		}
		img := string(s.attachmentImage(ctx, at, size, "attachment-"+size+" size-"+size))
		if described != "" {
			img = strings.Replace(img, "<img ", `<img aria-describedby="`+described+`" `, 1)
		}
		fmt.Fprintf(&sb, `<figure class="gallery-item"><div class="gallery-icon %s">%s</div>`, orientation, wrap(at, img))
		if caption != "" {
			fmt.Fprintf(&sb, `<figcaption class="wp-caption-text gallery-caption" id="%s">%s</figcaption>`, cid, caption)
		}
		sb.WriteString(`</figure>`)
	}
	sb.WriteString("</div>\n")
	return sb.String()
}

// playlistShortcode is wp_playlist_shortcode() without its script: every track has its own player.
func (s *Server) playlistShortcode(ctx context.Context, a map[string]string) string {
	kind := "audio"
	if shortcodeText(a, "type") == "video" {
		kind = "video"
	}
	list := s.shortcodeMedia(ctx, a, kind)
	if len(list) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(`<div class="wp-playlist wp-` + kind + `-playlist wp-playlist-light"><ol class="wp-playlist-tracks">`)
	for _, at := range list {
		title := html.EscapeString(at.Title)
		sb.WriteString(`<li class="wp-playlist-item"><span class="wp-playlist-item-title">` + title + `</span>` +
			s.mediaPlayer(ctx, kind, playerOptions{sources: []string{s.uploadURL(ctx, at.FilePath)}, mimes: []string{at.Mime}, label: at.Title, preload: "none"}) + `</li>`)
	}
	sb.WriteString(`</ol></div>`)
	return sb.String()
}

// --- [audio] and [video] ----------------------------------------------------------------------------

var (
	shortcodeAudioExts = []string{"mp3", "ogg", "oga", "flac", "m4a", "wav", "aac"}
	shortcodeVideoExts = []string{"mp4", "m4v", "webm", "ogv", "mov"}
)

type playerOptions struct {
	sources, mimes         []string
	poster, label, preload string
	class                  string
	width, height          int
	loop, autoplay, muted  bool
}

// mediaShortcode is wp_audio_shortcode() / wp_video_shortcode() with the browser's own player.
func (s *Server) mediaShortcode(ctx context.Context, kind string, a map[string]string, inner string) string {
	exts := shortcodeAudioExts
	if kind == "video" {
		exts = shortcodeVideoExts
	}
	o := playerOptions{poster: shortcodeText(a, "poster"), class: shortcodeClass(shortcodeText(a, "class")), width: shortcodeInt(a, "width"), height: shortcodeInt(a, "height"),
		loop: shortcodeOn(a, "loop"), autoplay: shortcodeOn(a, "autoplay"), muted: shortcodeOn(a, "muted"), preload: strings.ToLower(shortcodeText(a, "preload"))}
	for _, key := range append([]string{"src"}, exts...) {
		if v := shortcodeText(a, key); v != "" {
			o.sources = append(o.sources, v)
		}
	}
	if len(o.sources) == 0 { // [audio https://…/a.mp3]
		if v := shortcodeText(a, "0"); strings.HasPrefix(v, "http") || strings.HasPrefix(v, "/") {
			o.sources = append(o.sources, v)
		}
	}
	if len(o.sources) == 0 { // the first file attached to the post
		if list := s.shortcodeMedia(ctx, map[string]string{}, kind); len(list) > 0 {
			o.sources, o.mimes, o.label = []string{s.uploadURL(ctx, list[0].FilePath)}, []string{list[0].Mime}, list[0].Title
		}
	}
	if len(o.sources) == 0 {
		return ""
	}
	if p := s.embedPlayer(ctx, o.sources[0], o.width, o.height); p != "" { // [video src="https://youtu.be/…"]
		return p
	}
	return s.mediaPlayer(ctx, kind, o) + strings.TrimSpace(wp.KsesPost(mediaTrackNote(inner)))
}

// mediaTrackNote drops the <track> and <source> lines a shortcode may enclose; the rest is text.
func mediaTrackNote(inner string) string {
	return mediaTrackRe.ReplaceAllString(inner, "")
}

var mediaTrackRe = regexp.MustCompile(`(?is)</?(?:track|source)\b[^>]*>`)

func (s *Server) mediaPlayer(ctx context.Context, kind string, o playerOptions) string {
	var src strings.Builder
	first := ""
	for i, u := range o.sources {
		u = wp.CleanURL(u, "http", "https")
		if u == "" {
			continue
		}
		if first == "" {
			first = u
		}
		typ := ""
		if i < len(o.mimes) {
			typ = o.mimes[i]
		} else if pu, err := url.Parse(u); err == nil {
			typ, _, _ = strings.Cut(mime.TypeByExtension(strings.ToLower(path.Ext(pu.Path))), ";")
		}
		if typ != "" && !strings.HasPrefix(typ, kind+"/") && typ != "application/ogg" {
			typ = ""
		}
		if typ != "" {
			typ = ` type="` + html.EscapeString(typ) + `"`
		}
		src.WriteString(`<source` + typ + ` src="` + html.EscapeString(u) + `" />`)
	}
	if first == "" {
		return ""
	}
	attrs := ` controls="controls"`
	preloads := map[string]string{"audio": "none", "video": "metadata"}
	if o.preload != "none" && o.preload != "metadata" && o.preload != "auto" {
		o.preload = preloads[kind]
	}
	attrs += ` preload="` + o.preload + `"`
	for _, f := range []struct {
		on   bool
		name string
	}{{o.loop, "loop"}, {o.autoplay, "autoplay"}, {o.muted, "muted"}} {
		if f.on {
			attrs += ` ` + f.name + `="1"`
		}
	}
	if o.label != "" {
		attrs += ` aria-label="` + html.EscapeString(o.label) + `"`
	}
	class := strings.TrimSpace("wp-" + kind + "-shortcode " + o.class)
	link := `<a href="` + html.EscapeString(first) + `">` + html.EscapeString(first) + `</a>`
	id := ""
	if rc := renderFrom(ctx); rc != nil {
		id = ` id="` + rc.uniqueID(kind+"-"+itoa64(rc.postID)+"-") + `"`
	}
	if kind == "audio" {
		return `<audio class="` + class + `"` + id + ` style="display: block; width: 100%"` + attrs + `>` + src.String() + link + `</audio>`
	}
	if o.width == 0 {
		o.width = 640
		if o.height > 0 {
			o.width = o.height * 16 / 9
		}
	}
	if o.height == 0 {
		o.height = o.width * 9 / 16
	}
	poster := ""
	if p := wp.EscURL(o.poster, "http", "https"); p != "" {
		poster = ` poster="` + p + `"`
	}
	return fmt.Sprintf(`<div style="width: %dpx; max-width: 100%%" class="wp-video"><video class="%s"%s width="%d" height="%d" style="max-width: 100%%; height: auto"%s%s>%s%s</video></div>`,
		o.width, class, id, o.width, o.height, poster, attrs, src.String(), link)
}

// --- embeds ---------------------------------------------------------------------------------------

type embedProvider struct {
	name  string
	hosts []string
	// player returns the address of the provider's player for u, "" when u is no single item.
	player func(u *url.URL) string
	ratio  float64 // height / width; 0 = the fixed height
	height int
	width  int  // a post of a social network: the player is no wider; 0 = the content's width
	parent bool // the player wants to know the site it is on (Twitch's parent parameter)
}

var (
	embedIDRe   = regexp.MustCompile(`^[A-Za-z0-9_-]{6,64}$`)
	embedDigits = regexp.MustCompile(`^\d{4,20}$`)
	embedHexRe  = regexp.MustCompile(`^[0-9a-f]{6,20}$`)
	// A clip's and a channel's name on Twitch, and the addresses of Twitch that look like a channel.
	embedClipRe   = regexp.MustCompile(`^[A-Za-z0-9_-]{6,100}$`)
	embedTwitchRe = regexp.MustCompile(`^[A-Za-z0-9_]{3,25}$`)
	// Words Instagram has where an account's name can stand; /share/p/… holds no post's ID but a redirect's.
	embedInstagramPages = []string{"share", "stories", "explore", "accounts", "direct", "reels"}
	embedTwitchPages    = []string{"directory", "downloads", "jobs", "login", "prime", "search", "settings", "signup", "store", "subscriptions", "turbo", "videos", "wallet"}
	embedStartRe        = regexp.MustCompile(`^(?:(\d+)h)?(?:(\d+)m)?(?:(\d+)s?)?$`)
)

func embedPath(u *url.URL) []string {
	return strings.FieldsFunc(u.Path, func(r rune) bool { return r == '/' })
}

func embedYouTube(u *url.URL) string {
	p, q := embedPath(u), u.Query()
	id := ""
	switch {
	case strings.HasSuffix(u.Hostname(), "youtu.be") && len(p) == 1:
		id = p[0]
	case len(p) == 1 && p[0] == "watch":
		id = q.Get("v")
	case len(p) == 2 && slices.Contains([]string{"shorts", "live", "embed", "v"}, p[0]):
		id = p[1]
	}
	out := url.Values{"feature": {"oembed"}}
	list := q.Get("list")
	if !embedIDRe.MatchString(list) {
		list = ""
	}
	if !embedIDRe.MatchString(id) {
		if list == "" || len(p) != 1 || p[0] != "playlist" {
			return ""
		}
		id = "videoseries"
	}
	if list != "" {
		out.Set("list", list)
	}
	start := q.Get("start")
	if start == "" {
		start = q.Get("t")
	}
	if m := embedStartRe.FindStringSubmatch(start); m != nil {
		h, _ := strconv.Atoi(m[1])
		mi, _ := strconv.Atoi(m[2])
		sec, _ := strconv.Atoi(m[3])
		if sec += h*3600 + mi*60; sec > 0 && sec < 1e6 {
			out.Set("start", strconv.Itoa(sec))
		}
	}
	return "https://www.youtube.com/embed/" + id + "?" + out.Encode()
}

func embedVimeo(u *url.URL) string {
	p := embedPath(u)
	for i, part := range p {
		if embedDigits.MatchString(part) {
			out := "https://player.vimeo.com/video/" + part + "?dnt=1"
			if i+1 < len(p) && embedHexRe.MatchString(p[i+1]) { // an unlisted video
				out += "&h=" + p[i+1]
			}
			return out
		}
	}
	return ""
}

// embedTwitch plays a video, a clip or a channel's live stream.
func embedTwitch(u *url.URL) string {
	p := embedPath(u)
	clip := ""
	host := strings.ToLower(u.Hostname())
	switch {
	case host == "clips.twitch.tv" && len(p) == 1:
		clip = p[0]
	case host != "twitch.tv" && host != "www.twitch.tv" && host != "m.twitch.tv": // dev., status., help. …
		return ""
	case len(p) == 3 && p[1] == "clip":
		clip = p[2]
	case len(p) == 2 && p[0] == "videos" && embedDigits.MatchString(p[1]):
		return "https://player.twitch.tv/?autoplay=false&video=v" + p[1]
	case len(p) == 1 && embedTwitchRe.MatchString(p[0]) && !slices.Contains(embedTwitchPages, strings.ToLower(p[0])):
		return "https://player.twitch.tv/?autoplay=false&channel=" + p[0]
	}
	if !embedClipRe.MatchString(clip) {
		return ""
	}
	return "https://clips.twitch.tv/embed?autoplay=false&clip=" + clip
}

// embedInstagram shows a post, a reel or a video, with or without the account in its address.
func embedInstagram(u *url.URL) string {
	p := embedPath(u)
	if len(p) == 3 && !slices.Contains(embedInstagramPages, strings.ToLower(p[0])) {
		p = p[1:]
	}
	if len(p) != 2 || !slices.Contains([]string{"p", "reel", "tv"}, p[0]) || !embedIDRe.MatchString(p[1]) {
		return ""
	}
	return "https://www.instagram.com/" + p[0] + "/" + p[1] + "/embed/"
}

// embedFacebookVideo plays a video or reel; embedFacebookPost shows a post. Facebook answers with an
// error in the frame for what is not public.
func embedFacebookVideo(u *url.URL) string {
	p := embedPath(u)
	clean := url.URL{Scheme: "https", Host: "www.facebook.com", Path: u.Path}
	switch {
	case len(p) >= 3 && p[1] == "videos" && embedDigits.MatchString(p[len(p)-1]), len(p) == 2 && p[0] == "reel" && embedDigits.MatchString(p[1]):
	case len(p) == 1 && p[0] == "watch" && embedDigits.MatchString(u.Query().Get("v")):
		clean.RawQuery = "v=" + u.Query().Get("v")
	default:
		return ""
	}
	return "https://www.facebook.com/plugins/video.php?show_text=false&href=" + url.QueryEscape(clean.String())
}

func embedFacebookPost(u *url.URL) string {
	if p := embedPath(u); len(p) != 3 || p[1] != "posts" {
		return ""
	}
	clean := url.URL{Scheme: "https", Host: "www.facebook.com", Path: u.Path}
	return "https://www.facebook.com/plugins/post.php?show_text=true&width=auto&href=" + url.QueryEscape(clean.String())
}

// embedProviders are the sites whose addresses become a player, first match wins. Each must be one of
// gooikeEmbeds, so the consent banner can hold it back. A post on X stays a link: its frame is empty
// without X's own script.
var embedProviders = []embedProvider{
	{"YouTube", []string{"youtube.com", "youtu.be", "youtube-nocookie.com"}, embedYouTube, 9.0 / 16, 0, 0, false},
	{"Vimeo", []string{"vimeo.com"}, embedVimeo, 9.0 / 16, 0, 0, false},
	{"Dailymotion", []string{"dailymotion.com", "dai.ly"}, func(u *url.URL) string {
		p := embedPath(u)
		id := ""
		if strings.HasSuffix(u.Hostname(), "dai.ly") && len(p) == 1 {
			id = p[0]
		} else if len(p) >= 2 && p[0] == "video" {
			id, _, _ = strings.Cut(p[1], "_")
		}
		if !embedIDRe.MatchString(id) {
			return ""
		}
		return "https://geo.dailymotion.com/player.html?video=" + id
	}, 9.0 / 16, 0, 0, false},
	{"TikTok", []string{"tiktok.com"}, func(u *url.URL) string {
		if p := embedPath(u); len(p) == 3 && p[1] == "video" && embedDigits.MatchString(p[2]) {
			return "https://www.tiktok.com/embed/v2/" + p[2]
		}
		return ""
	}, 0, 740, 0, false},
	{"Spotify", []string{"open.spotify.com"}, func(u *url.URL) string {
		p := embedPath(u)
		if len(p) == 3 && strings.HasPrefix(p[0], "intl-") {
			p = p[1:]
		}
		if len(p) != 2 || !slices.Contains([]string{"track", "album", "playlist", "episode", "show", "artist"}, p[0]) || !embedIDRe.MatchString(p[1]) {
			return ""
		}
		return "https://open.spotify.com/embed/" + p[0] + "/" + p[1]
	}, 0, 352, 0, false},
	{"SoundCloud", []string{"soundcloud.com"}, func(u *url.URL) string {
		if p := embedPath(u); len(p) < 2 {
			return ""
		}
		clean := url.URL{Scheme: "https", Host: "soundcloud.com", Path: u.Path}
		return "https://w.soundcloud.com/player/?visual=false&show_artwork=true&url=" + url.QueryEscape(clean.String())
	}, 0, 166, 0, false},
	{"Twitch", []string{"twitch.tv"}, embedTwitch, 9.0 / 16, 0, 0, true},
	{"Instagram", []string{"instagram.com"}, embedInstagram, 0, 780, 480, false},
	{"Facebook", []string{"facebook.com"}, embedFacebookVideo, 9.0 / 16, 0, 0, false},
	{"Facebook", []string{"facebook.com"}, embedFacebookPost, 0, 600, 500, false},
}

// embedPlayer is the player of a provider's address, "" for an address without one.
func (s *Server) embedPlayer(ctx context.Context, raw string, width, height int) string {
	out, _ := s.embedPlayerOf(ctx, raw, width, height)
	return out
}

// embedPlayerOf is embedPlayer with the provider's name.
func (s *Server) embedPlayerOf(ctx context.Context, raw string, width, height int) (player, provider string) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return "", ""
	}
	host := strings.ToLower(u.Hostname())
	for _, p := range embedProviders {
		if !slices.ContainsFunc(p.hosts, func(h string) bool { return host == h || strings.HasSuffix(host, "."+h) }) {
			continue
		}
		src := p.player(u)
		if src == "" {
			continue
		}
		if p.parent {
			hosts := s.siteHosts(ctx)
			if len(hosts) == 0 {
				return "", ""
			}
			for _, h := range hosts {
				src += "&parent=" + url.QueryEscape(h)
			}
		}
		if width <= 0 {
			width = 640
		}
		if p.width > 0 {
			width = min(width, p.width)
		}
		style := "max-width: 100%; border: 0"
		if p.ratio > 0 {
			if height <= 0 {
				height = int(float64(width)*p.ratio + 0.5)
			}
			style += fmt.Sprintf("; aspect-ratio: %d / %d", width, height)
			if strings.Contains(raw, "/shorts/") || (p.name == "Facebook" && strings.HasPrefix(u.Path, "/reel/")) {
				width, height = 360, 640
				style = "max-width: 100%; border: 0; aspect-ratio: 9 / 16"
			}
		} else if height <= 0 {
			height = p.height
		}
		size := fmt.Sprintf(`width="%d" height="%d"`, width, height)
		if p.width > 0 {
			// Not as an attribute: from both the block editor works out an aspect ratio and stretches the post to it.
			size = fmt.Sprintf(`width="%d"`, width)
			style += fmt.Sprintf("; height: %dpx", height)
		}
		return fmt.Sprintf(`<iframe title="%s" %s src="%s" style="%s" loading="lazy" allow="accelerometer; autoplay; clipboard-write; encrypted-media; gyroscope; picture-in-picture; web-share" referrerpolicy="strict-origin-when-cross-origin" allowfullscreen></iframe>`,
			s.frontEf(ctx, "Embedded content from %s", p.name), size, html.EscapeString(src), style), p.name
	}
	return "", ""
}

// siteHosts are the host names the site's pages can be on: the home address, the domain or subdomain of
// every language, and each of them with and without www. They come from the settings, never from the
// request, so a cached page is right on all of them.
func (s *Server) siteHosts(ctx context.Context) []string {
	homes := []string{s.links(ctx).Home}
	if s.golylangOn() {
		for _, l := range s.pllLanguages(ctx) {
			homes = append(homes, s.pllHomeURL(ctx, l))
		}
	}
	var hosts []string
	for _, home := range homes {
		u, err := url.Parse(home)
		if err != nil || u.Hostname() == "" {
			continue
		}
		host := strings.ToLower(u.Hostname())
		if ascii, err := cspIDNA.ToASCII(host); err == nil {
			host = ascii // müller.example is xn--mller-kva.example to other sites
		}
		twin, www := strings.CutPrefix(host, "www.")
		if !www {
			twin = "www." + host
		}
		if !strings.Contains(host, ".") || net.ParseIP(host) != nil {
			twin = host
		}
		for _, h := range []string{host, twin} {
			if !slices.Contains(hosts, h) {
				hosts = append(hosts, h)
			}
		}
	}
	return hosts
}

// embedOrLink is a player for u: the provider's, the browser's for a media file, else a link.
func (s *Server) embedOrLink(ctx context.Context, u string, width, height int) string {
	if out := s.embedAny(ctx, u, width, height); out != "" {
		return out
	}
	esc := wp.EscURL(u, "http", "https")
	if esc == "" {
		return html.EscapeString(u)
	}
	return `<a href="` + esc + `">` + html.EscapeString(u) + `</a>`
}

func (s *Server) embedAny(ctx context.Context, u string, width, height int) string {
	if out := s.embedPlayer(ctx, u, width, height); out != "" {
		return out
	}
	pu, err := url.Parse(u)
	if err != nil || (pu.Scheme != "http" && pu.Scheme != "https") {
		return ""
	}
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(pu.Path)), ".")
	for kind, exts := range map[string][]string{"audio": shortcodeAudioExts, "video": shortcodeVideoExts} {
		if slices.Contains(exts, ext) {
			return s.mediaPlayer(ctx, kind, playerOptions{sources: []string{u}, width: width, height: height})
		}
	}
	return ""
}

// autoEmbed is WP_Embed::autoembed() on rendered content: an address alone in a paragraph becomes the
// player when there is one, and the address in an Embed block a player or a link.
func (s *Server) autoEmbed(ctx context.Context, content string) string {
	if !strings.Contains(content, "http") {
		return content
	}
	var sb strings.Builder
	last := 0
	for from := 0; ; {
		i := strings.Index(content[from:], "http")
		if i < 0 {
			break
		}
		i += from
		end := len(content)
		if n := strings.IndexAny(content[i:], " \t\r\n<>\"'"); n >= 0 {
			end = i + n
		}
		from = max(end, i+4)
		if !strings.HasPrefix(content[i:end], "http://") && !strings.HasPrefix(content[i:end], "https://") {
			continue
		}
		before := strings.TrimRight(content[last:i], " \t\r\n")
		if !strings.HasSuffix(before, ">") {
			continue
		}
		open := strings.LastIndexByte(before, '<')
		if open < 0 {
			continue
		}
		tag, after := before[open:], strings.TrimLeft(content[end:], " \t\r\n")
		out := ""
		u := html.UnescapeString(content[i:end])
		switch {
		case strings.HasPrefix(tag, "<div") && strings.Contains(tag, "wp-block-embed__wrapper") && strings.HasPrefix(after, "</div>"):
			out = s.embedOrLink(ctx, u, 0, 0)
		case (tag == "<p>" || strings.HasPrefix(tag, "<p ")) && strings.HasPrefix(after, "</p>"):
			out = s.embedAny(ctx, u, 0, 0)
		}
		if out == "" {
			continue
		}
		sb.WriteString(content[last:i])
		sb.WriteString(out)
		last = end
	}
	if last == 0 {
		return content
	}
	sb.WriteString(content[last:])
	return sb.String()
}

// embedOwnLines puts every address that has a line of its own in classic content in its own paragraph,
// so autoEmbed finds it (WordPress embeds those before wpautop()).
func (s *Server) embedOwnLines(ctx context.Context, content string) string {
	if !strings.Contains(content, "http") {
		return content
	}
	lines, changed := strings.Split(content, "\n"), false
	inPre := false
	for i, line := range lines {
		low := strings.ToLower(line)
		if strings.Contains(low, "<pre") || strings.Contains(low, "<code") || strings.Contains(low, "<script") {
			inPre = true
		}
		if inPre {
			if strings.Contains(low, "</pre>") || strings.Contains(low, "</code>") || strings.Contains(low, "</script>") {
				inPre = false
			}
			continue
		}
		u := strings.TrimSpace(line)
		if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") || strings.ContainsAny(u, " \t<>\"'[]") {
			continue
		}
		if s.embedAny(ctx, html.UnescapeString(u), 0, 0) == "" {
			continue
		}
		lines[i], changed = "\n"+u+"\n", true
	}
	if !changed {
		return content
	}
	return strings.Join(lines, "\n")
}
