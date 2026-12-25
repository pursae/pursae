package server

import (
	"context"
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"wpgo/internal/config"
	"wpgo/internal/settings"
	"wpgo/internal/store"
	"wpgo/internal/wp"
)

// The core's shortcodes on the site, in excerpts and in the REST API.
func TestCoreShortcodes(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	var ids []string
	for _, a := range []*store.Attachment{
		{Slug: "one", FilePath: "2026/12/one.png", Mime: "image/png", Width: 800, Height: 600, Alt: "One", Title: "One", Caption: `First <em>shot</em><script>alert(1)</script>`},
		{Slug: "two", FilePath: "2026/12/two.png", Mime: "image/png", Width: 600, Height: 800, Alt: "Two", Title: "Two"},
		{Slug: "song", FilePath: "2026/12/song.mp3", Mime: "audio/mpeg", Title: "Song"},
	} {
		if err := srv.store.InsertAttachment(ctx, a); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, itoa64(a.ID))
	}
	content := `Opening words of the post.

[caption id="attachment_1" align="aligncenter" width="300"]<img src="/a.png" alt="" width="300" height="200" /> A "quoted" <em>caption</em>[/caption]

[gallery ids="` + ids[1] + "," + ids[0] + `" columns="2"]

[audio mp3="/wp-content/uploads/2026/12/song.mp3"]

[video src="https://example.org/clip.mp4" width="400" height="300" poster="javascript:alert(1)"]

[playlist ids="` + ids[2] + `"]

[embed]https://vimeo.com/22439234[/embed]

https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=1m5s

See https://www.youtube.com/watch?v=aaaaaaaaaaa in a sentence.

[[gallery]] and [unknown_code x="1"] stay.`
	raw, _ := json.Marshal(map[string]any{"title": "Codes", "status": "publish", "content": content})
	code, body := restSend(t, c, ts.URL, http.MethodPost, "/wp-json/wp/v2/posts", string(raw))
	if code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, body)
	}
	var post struct {
		ID      int64
		Link    string
		Content struct{ Rendered string }
		Excerpt struct{ Rendered string }
	}
	if err := json.Unmarshal([]byte(body), &post); err != nil {
		t.Fatal(err)
	}
	_, page, _ := get(t, c, post.Link)
	want := []string{
		`<figure id="attachment_1" aria-describedby="caption-attachment-1" style="width: 300px; max-width: 100%" class="wp-caption aligncenter"><img `,
		`<figcaption id="caption-attachment-1" class="wp-caption-text">A &#34;quoted&#34; <em>caption</em></figcaption></figure>`,
		`gallery-columns-2 gallery-size-thumbnail">`, `First <em>shot</em>`, `<div class="gallery-icon portrait">`,
		`<audio class="wp-audio-shortcode"`, `<source type="audio/mpeg" src="/wp-content/uploads/2026/12/song.mp3" />`,
		`<video class="wp-video-shortcode"`, `width="400" height="300"`, `<source type="video/mp4" src="https://example.org/clip.mp4" />`,
		`<span class="wp-playlist-item-title">Song</span><audio `,
		`src="https://player.vimeo.com/video/22439234?dnt=1"`,
		`src="https://www.youtube.com/embed/dQw4w9WgXcQ?feature=oembed&amp;start=65"`,
		`See https://www.youtube.com/watch?v=aaaaaaaaaaa in a sentence.`,
		`[gallery] and [unknown_code x="1"] stay.`,
	}
	for where, got := range map[string]string{"page": page, "REST": post.Content.Rendered} {
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("%s lacks %s", where, w)
			}
		}
		for _, bad := range []string{"[caption", "[audio", "[video", "[playlist", "[embed]", "javascript:alert", "<script>alert(1)", "<p><figure", "<p><div"} {
			if strings.Contains(got, bad) {
				t.Errorf("%s holds %s", where, bad)
			}
		}
		if i, j := strings.Index(got, "two.png"), strings.Index(got, "one.png"); i < 0 || j < i {
			t.Errorf("%s: the gallery does not keep the order of its ids", where)
		}
		if t.Failed() {
			t.Logf("%s: %s", where, got)
		}
	}
	_, feed, _ := get(t, c, ts.URL+"/feed/")
	for where, got := range map[string]string{"REST excerpt": post.Excerpt.Rendered, "feed": feed[strings.Index(feed, "<description>"):strings.Index(feed, "<content:encoded>")]} {
		if !strings.Contains(got, "Opening words of the post.") {
			t.Errorf("%s: %s", where, got)
		}
		for _, bad := range []string{"[caption", "[gallery ", "[audio", "[playlist", "[embed"} {
			if strings.Contains(got, bad) {
				t.Errorf("%s holds %s: %s", where, bad, got)
			}
		}
	}
	// Shortcodes of the built-in plugins are no excerpt text either.
	if got := srv.excerptSource(`<p>Hello [contact-form-7 id="8" title="A"] [products limit="2"] [goocommerce_cart] [pursae_flipbook id="1"] [note] world</p>`); strings.Join(strings.Fields(got), " ") != "<p>Hello [note] world</p>" {
		t.Errorf("excerpt source: %q", got)
	}
}

func TestAutoEmbed(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := &Server{settings: settings.New(nil), cfg: config.Config{SiteURL: "https://shop.example"}}
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	block := func(u string) string {
		return `<figure class="wp-block-embed is-type-video"><div class="wp-block-embed__wrapper">` + "\n" + u + "\n" + `</div></figure>`
	}
	for _, tc := range []struct{ in, want string }{
		{block("https://youtu.be/dQw4w9WgXcQ"), `src="https://www.youtube.com/embed/dQw4w9WgXcQ?feature=oembed"`},
		{block("https://www.youtube.com/watch?v=dQw4w9WgXcQ&amp;list=PL1234567890"), `embed/dQw4w9WgXcQ?feature=oembed&amp;list=PL1234567890"`},
		{block("https://www.youtube.com/shorts/dQw4w9WgXcQ"), `aspect-ratio: 9 / 16`},
		{block("https://vimeo.com/123456/abcdef1234"), `player.vimeo.com/video/123456?dnt=1&amp;h=abcdef1234"`},
		{block("https://www.dailymotion.com/video/x8abcde_a-title"), `player.html?video=x8abcde"`},
		{block("https://open.spotify.com/intl-tr/track/4uLU6hMCjMI75M1A2tKUQC?si=1"), `https://open.spotify.com/embed/track/4uLU6hMCjMI75M1A2tKUQC"`},
		{block("https://soundcloud.com/artist/song"), `w.soundcloud.com/player/`},
		{block("https://www.twitch.tv/videos/1234567890"), `https://player.twitch.tv/?autoplay=false&amp;video=v1234567890&amp;parent=shop.example&amp;parent=www.shop.example"`},
		{block("https://www.twitch.tv/some_channel"), `channel=some_channel&amp;parent=shop.example&amp;parent=www.shop.example"`},
		{block("https://m.twitch.tv/some_channel"), `channel=some_channel&amp;parent=`},
		{block("https://dev.twitch.tv/docs"), `<a href="https://dev.twitch.tv/docs">`},
		{block("https://clips.twitch.tv/BraveClip-abc_1"), `https://clips.twitch.tv/embed?autoplay=false&amp;clip=BraveClip-abc_1&amp;parent=shop.example&amp;`},
		{block("https://www.twitch.tv/some_channel/clip/BraveClip"), `clip=BraveClip&amp;parent=`},
		{block("https://www.instagram.com/reel/C1a2B3c4D5e/?igsh=x"), `width="480" src="https://www.instagram.com/reel/C1a2B3c4D5e/embed/" style="max-width: 100%; border: 0; height: 780px"`},
		{block("https://www.instagram.com/share/reel/BALf8Zq9xk"), `<a href="https://www.instagram.com/share/reel/BALf8Zq9xk">`},
		{block("https://www.instagram.com/share/p/BALf8Zq9xk/"), `<a href="https://www.instagram.com/share/p/BALf8Zq9xk/">`},
		{block("https://www.instagram.com/someone/p/C1a2B3c4D5e/"), `https://www.instagram.com/p/C1a2B3c4D5e/embed/"`},
		{block("https://x.com/someone/status/1234567890123456789"), `<a href="https://x.com/someone/status/1234567890123456789">`},
		{block("https://www.facebook.com/watch/?v=10153231379946729"), `plugins/video.php?show_text=false&amp;href=https%3A%2F%2Fwww.facebook.com%2Fwatch%2F%3Fv%3D10153231379946729"`},
		{block("https://www.facebook.com/somepage/posts/pfbid0abc?ref=x"), `plugins/post.php?show_text=true&amp;width=auto&amp;href=https%3A%2F%2Fwww.facebook.com%2Fsomepage%2Fposts%2Fpfbid0abc"`},
		{block("https://www.facebook.com/reel/123456"), `width="360" height="640"`},
		{block("https://example.org/an-article"), `<a href="https://example.org/an-article">https://example.org/an-article</a>`},
		{`<p>https://example.org/a.mp4</p>`, `<video class="wp-video-shortcode"`},
	} {
		if got := s.autoEmbed(ctx, tc.in); !strings.Contains(got, tc.want) {
			t.Errorf("%s\n got %s\nwant %s", tc.in, got, tc.want)
		}
	}
	for _, same := range []string{
		`<p>https://example.org/an-article</p>`,     // no player: the address stays text
		`<p>Watch https://youtu.be/dQw4w9WgXcQ</p>`, // part of a sentence
		`<p>https://www.twitch.tv/directory</p>`,
		`<p>https://www.instagram.com/someone/</p>`,
		`<p>https://www.facebook.com/somepage</p>`,
		`<p><a href="https://youtu.be/dQw4w9WgXcQ">https://youtu.be/dQw4w9WgXcQ</a></p>`,
		`<pre>https://youtu.be/dQw4w9WgXcQ</pre>`,
		`<p>https://youtube.com.evil.example/watch?v=dQw4w9WgXcQ</p>`,
		`<p>https://user@www.youtube.com/watch?v=dQw4w9WgXcQ</p>`,
		`<p>https://www.youtube.com/watch?v=&quot;onload=x</p>`,
	} {
		if got := s.autoEmbed(ctx, same); got != same {
			t.Errorf("changed %s\n into %s", same, got)
		}
	}
}

// Automatic excerpts read the text blocks, not the address of a video or the parts of an accordion.
func TestExcerptBlocks(t *testing.T) {
	p := func(text string) string { return "<!-- wp:paragraph -->\n<p>" + text + "</p>\n<!-- /wp:paragraph -->" }
	video := "<!-- wp:embed {\"url\":\"https://youtu.be/abc\"} --><figure class=\"wp-block-embed\"><div>https://youtu.be/abc</div></figure><!-- /wp:embed -->"
	list := "<!-- wp:list --><ul><!-- wp:list-item --><li>item</li><!-- /wp:list-item --></ul><!-- /wp:list -->"
	accordion := "<!-- wp:accordion --><div><!-- wp:accordion-item --><div>Question +</div><!-- /wp:accordion-item --></div><!-- /wp:accordion -->"
	for in, want := range map[string]string{
		"<p>classic</p> text":       "classic text",
		p("one") + video + p("two"): "one two",
		"<!-- wp:group --><div><!-- wp:columns --><div><!-- wp:column --><div>" + p("in") + video + "</div><!-- /wp:column --></div><!-- /wp:columns --></div><!-- /wp:group -->": "in",
		accordion + list + p("end"): "item end",
		"<!-- wp:cover --><div>" + p("on a picture") + "</div><!-- /wp:cover -->freeform": "freeform",
	} {
		if got := wp.TrimWords(stripBlocks(excerptBlocks(in)), 55, "…"); got != want {
			t.Errorf("excerpt of %q = %q, want %q", in, got, want)
		}
	}
	teaser, _, _, more := wp.SplitMore(stripBlocks(excerptBlocks(p("before") + "<!-- wp:more --><!--more--><!-- /wp:more -->" + p("after"))))
	if !more || !strings.Contains(teaser, "before") || strings.Contains(teaser, "after") {
		t.Errorf("the Read more marker is lost: %q", teaser)
	}
}

// The consent banner can hold back every player an address becomes.
func TestEmbedProvidersHaveConsent(t *testing.T) {
	s := &Server{settings: settings.New(nil), cfg: config.Config{SiteURL: "https://shop.example"}}
	st := gooikeDefaults()
	src := regexp.MustCompile(` src="([^"]+)"`)
	seen := map[string]bool{}
	for _, u := range []string{"https://youtu.be/dQw4w9WgXcQ", "https://vimeo.com/123456", "https://dai.ly/x8abcde", "https://www.tiktok.com/@a/video/123456789",
		"https://open.spotify.com/track/4uLU6hMCjMI75M1A2tKUQC", "https://soundcloud.com/artist/song", "https://www.twitch.tv/some_channel",
		"https://clips.twitch.tv/BraveClip", "https://www.instagram.com/p/C1a2B3c4D5e/", "https://www.facebook.com/reel/123456",
		"https://www.facebook.com/a/posts/b"} {
		player, name := s.embedPlayerOf(context.Background(), u, 0, 0)
		m := src.FindStringSubmatch(player)
		if m == nil {
			t.Errorf("no player for %s", u)
			continue
		}
		seen[name] = true
		if key, _ := gooikeEmbedFor(&st, html.UnescapeString(m[1])); key == "" {
			t.Errorf("%s loads %s without asking for consent", name, m[1])
		}
	}
	for _, p := range embedProviders {
		if !seen[p.name] {
			t.Errorf("%s is not checked here", p.name)
		}
	}
}

// The cookie scanner finds the players the core makes itself.
func TestGooikeScanFindsPlayers(t *testing.T) {
	_, _, srv := gooikeSite(t)
	ctx := context.Background()
	p := &store.Post{Type: "post", AuthorID: 1, Slug: "players", Title: "Players", Status: "publish", Meta: map[string]any{}}
	for _, u := range []string{"https://www.instagram.com/p/C1a2B3c4D5e/", "https://www.facebook.com/a/posts/b", "https://www.twitch.tv/some_channel"} {
		p.Content += `<!-- wp:embed {"url":"` + u + `"} --><figure class="wp-block-embed"><div class="wp-block-embed__wrapper">` + "\n" + u + "\n" + `</div></figure><!-- /wp:embed -->`
	}
	if err := srv.store.InsertPost(ctx, p); err != nil {
		t.Fatal(err)
	}
	st := srv.gooikeLoad()
	res := srv.gooikeScan(ctx, &st, []string{"/?p=" + itoa64(p.ID), srv.links(ctx).Permalink(p)})
	found := strings.Join(res.Services, "\n")
	for _, name := range []string{"Instagram", "Facebook", "Twitch"} {
		if !strings.Contains(found, name+" embed") {
			t.Errorf("no %s among %q", name, res.Services)
		}
	}
}

func TestSiteHosts(t *testing.T) {
	for home, want := range map[string]string{
		"https://shop.example":        "shop.example www.shop.example",
		"https://www.Shop.example/a":  "www.shop.example shop.example",
		"https://müller-shop.example": "xn--mller-shop-9db.example www.xn--mller-shop-9db.example",
		"http://localhost:8080":       "localhost",
		"http://192.168.1.5:8080":     "192.168.1.5",
	} {
		s := &Server{settings: settings.New(nil), cfg: config.Config{SiteURL: home}}
		if got := strings.Join(s.siteHosts(context.Background()), " "); got != want {
			t.Errorf("%s: %q, want %q", home, got, want)
		}
	}
}
