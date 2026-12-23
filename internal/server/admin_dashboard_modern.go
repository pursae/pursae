package server

import (
	"context"
	"html/template"
	"strconv"
	"strings"
	"time"

	"wpgo/internal/store"
)

// modernHome is the Pursae Modern dashboard (pages/dashboard-modern.html): a greeting, an update
// notice, an overview of the site's numbers, what needs a look, published posts per month, the latest
// posts and Quick Draft. It reads what dashboard() already counted; only the monthly counts are new.
type modernHome struct {
	Greeting, FirstName string
	Overview            []homeStat
	Attention           []homeIssue
	Months              []homeMonth
	MonthsMax           int // the tallest bar
	MonthsTotal         int
}

type homeStat struct {
	Label, URL, Icon string
	Value            int
	Unit             string // after the number ("published")
	Note             string
	Dot              string // "", down or warn: the note's status dot
	Text             string // a word in place of the number (Site Health: "Good")
}

type homeIssue struct {
	Title, Detail, URL, Action string
	Level                      string // down or warn
}

type homeMonth struct {
	Label string // "Jul"
	Count int
	Pct   int // height of the bar, % of MonthsMax
	URL   string
}

// greetingFor is "Good morning / afternoon / evening" for the hour in the site's time zone.
func greetingFor(t time.Time) string {
	switch h := t.Hour(); {
	case h >= 5 && h < 12:
		return "Good morning"
	case h >= 12 && h < 18:
		return "Good afternoon"
	}
	return "Good evening"
}

func (s *Server) modernHome(ctx context.Context, u *store.User, d *dashboardData, drafts int) *modernHome {
	loc := s.loc()
	now := time.Now().In(loc)
	h := &modernHome{Greeting: greetingFor(now), FirstName: firstName(u)}

	h.Overview = []homeStat{
		{Label: "Posts", URL: "/wp-admin/edit", Icon: "dashicons-admin-post", Value: d.Posts, Unit: "published", Note: homePlural(drafts, "%s draft", "%s drafts")},
		{Label: "Pages", URL: "/wp-admin/edit?post_type=page", Icon: "dashicons-admin-page", Value: d.Pages, Unit: "published"},
		{Label: "Comments", URL: "/wp-admin/edit-comments", Icon: "dashicons-admin-comments", Value: d.Comments, Unit: "approved", Note: homePlural(d.Pending, "%s waiting for approval", "%s waiting for approval")},
	}
	if !d.Can["edit_pages"] {
		h.Overview[1].URL = ""
	}
	if d.Pending > 0 {
		h.Overview[2].Dot = "warn"
	} else {
		h.Overview[2].Note = "None waiting"
	}
	if d.Health.Class != "loading" {
		st := homeStat{Label: "Site Health", URL: "/wp-admin/site-health", Icon: "dashicons-heart", Text: d.Health.Label}
		switch {
		case d.Health.Critical > 0:
			st.Note, st.Dot = homePlural(d.Health.Critical, "%s critical issue", "%s critical issues"), "down"
		case d.Health.Recommended > 0:
			st.Note, st.Dot = homePlural(d.Health.Recommended, "%s recommended improvement", "%s recommended improvements"), "warn"
		default:
			st.Note = "All checks passed"
		}
		h.Overview = append(h.Overview, st)
	}

	if d.Health.Critical > 0 {
		h.Attention = append(h.Attention, homeIssue{Title: homePlural(d.Health.Critical, "%s critical Site Health issue", "%s critical Site Health issues"), Detail: "Site Health found problems that need fixing.", URL: "/wp-admin/site-health", Action: "Review", Level: "down"})
	}
	if d.Pending > 0 && d.Can["moderate"] {
		h.Attention = append(h.Attention, homeIssue{Title: homePlural(d.Pending, "%s comment is waiting for approval", "%s comments are waiting for approval"), Detail: "Approve, reply to or remove them.", URL: "/wp-admin/edit-comments?comment_status=moderated", Action: "Moderate", Level: "warn"})
	}
	if d.Discouraged && d.Can["manage_options"] {
		h.Attention = append(h.Attention, homeIssue{Title: "Search engines are asked not to index this site", Detail: "Settings › Reading › Search engine visibility.", URL: "/wp-admin/options-reading", Action: "Open", Level: "warn"})
	}
	if d.Health.Recommended > 0 {
		h.Attention = append(h.Attention, homeIssue{Title: homePlural(d.Health.Recommended, "%s recommended Site Health improvement", "%s recommended Site Health improvements"), Detail: "Not urgent, but worth a look.", URL: "/wp-admin/site-health", Action: "Open", Level: "warn"})
	}

	// Published posts per month, the last six months (one count query each).
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)
	for i := 5; i >= 0; i-- {
		m := first.AddDate(0, -i, 0)
		_, total, _ := s.store.QueryPosts(ctx, store.PostQuery{Types: []string{"post"}, Statuses: []string{"publish"}, Year: m.Year(), Month: int(m.Month()), Loc: loc, PerPage: 1, NoContent: true})
		h.Months = append(h.Months, homeMonth{Label: m.Format("Jan"), Count: total, URL: "/wp-admin/edit?m=" + m.Format("200601")})
		h.MonthsMax = max(h.MonthsMax, total)
		h.MonthsTotal += total
	}
	for i := range h.Months {
		if h.MonthsMax > 0 {
			h.Months[i].Pct = max(2, h.Months[i].Count*100/h.MonthsMax)
		}
	}
	return h
}

// firstName is the user's first name, else the first word of their display name, else the login.
func firstName(u *store.User) string {
	if v, ok := u.Meta["first_name"].(string); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	if f := strings.Fields(u.DisplayName); len(f) > 0 {
		return f[0]
	}
	return u.Login
}

// homePlural picks the singular or plural format and puts n in its %s (the page translator matches
// the result against the "%s …" msgids).
func homePlural(n int, one, many string) string {
	if n == 1 {
		return strings.Replace(one, "%s", "1", 1)
	}
	return strings.Replace(many, "%s", strconv.Itoa(n), 1)
}

// modernHomeScreenOptions is the Screen Options tab of the Pursae Modern dashboard: one checkbox per
// box (data-pm-box in dashboard-modern.html). The page's script keeps the choice in localStorage.
const modernHomeScreenOptions = template.HTML(`<div id="screen-options-wrap" class="hidden" tabindex="-1" aria-label="Screen Options Tab">
<form id="adv-settings" method="post"><fieldset class="metabox-prefs"><legend>Screen elements</legend>
<p>Show or hide the boxes of the dashboard.</p><div class="metabox-prefs-container">
<label for="pm-home-overview-hide"><input type="checkbox" id="pm-home-overview-hide" data-pm-home-box="overview" checked>Overview</label>
<label for="pm-home-attention-hide"><input type="checkbox" id="pm-home-attention-hide" data-pm-home-box="attention" checked>Needs a look</label>
<label for="pm-home-months-hide"><input type="checkbox" id="pm-home-months-hide" data-pm-home-box="months" checked>Posts by month</label>
<label for="pm-home-recent-hide"><input type="checkbox" id="pm-home-recent-hide" data-pm-home-box="recent" checked>Recently published</label>
<label for="pm-home-draft-hide"><input type="checkbox" id="pm-home-draft-hide" data-pm-home-box="draft" checked>Quick Draft</label>
</div></fieldset></form></div>`)
