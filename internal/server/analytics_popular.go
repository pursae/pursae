package server

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// The most read posts of Pursae Analytics (analytics.go) for a theme's "Most read" list:
// GET /pursae/v1/analytics/popular?range=7d&limit=5&type=post. Off for visitors until the site's
// owner allows it (analyticsSettings.PublicPopular), and even then only the order is public: the
// number of views is in the answer for administrators only.

const (
	analyticsPopularMax   = 20              // the longest list
	analyticsPopularPaths = 200             // the most viewed addresses that are looked at to fill it
	analyticsPopularTTL   = 5 * time.Minute // how long a ranking is kept
)

// analyticsPopularPost is a post with its page views in the period.
type analyticsPopularPost struct {
	ID, Views int64
}

// analyticsPopularCache keeps the ranking per period and post type. Building one resolves up to
// analyticsPopularPaths addresses, so the lock is held meanwhile: visitors arriving together wait
// for one ranking instead of each building their own.
type analyticsPopularCache struct {
	sync.Mutex
	lists map[string]analyticsPopularList
}

type analyticsPopularList struct {
	posts []analyticsPopularPost
	until time.Time
}

// analyticsPopular is the ranking of a period: the most viewed addresses resolved to the posts they
// show to a visitor, the views of a post's addresses (its pages, for one) added up.
func (s *Server) analyticsPopular(c *gin.Context, rangeKey, typ string) ([]analyticsPopularPost, error) {
	now := time.Now()
	r := analyticsRangeFor(rangeKey, now, s.loc())
	key := r.Key + "|" + typ
	s.popularPosts.Lock()
	defer s.popularPosts.Unlock()
	if l, ok := s.popularPosts.lists[key]; ok && now.Before(l.until) {
		return l.posts, nil
	}
	paths, err := s.analyticsTopPaths(c.Request.Context(), r)
	if err != nil {
		return nil, err
	}
	home, err := url.Parse(s.links(c).Home)
	if err != nil {
		return nil, err
	}
	views := map[int64]int64{}
	for _, p := range paths {
		u := url.URL{Scheme: home.Scheme, Host: home.Host, Path: p.path}
		if post := s.oembedPost(c, u.String()); post != nil && post.Type == typ {
			views[post.ID] += p.views
		}
	}
	list := make([]analyticsPopularPost, 0, len(views))
	for id, n := range views {
		list = append(list, analyticsPopularPost{ID: id, Views: n})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Views != list[j].Views {
			return list[i].Views > list[j].Views
		}
		return list[i].ID > list[j].ID // the newer post first
	})
	if err := c.Request.Context().Err(); err != nil {
		return nil, err // cut short: not a ranking to keep
	}
	if s.popularPosts.lists == nil {
		s.popularPosts.lists = map[string]analyticsPopularList{}
	}
	s.popularPosts.lists[key] = analyticsPopularList{posts: list, until: now.Add(analyticsPopularTTL)}
	return list, nil
}

type analyticsPathViews struct {
	path  string
	views int64
}

// analyticsTopPaths are the most viewed addresses of a period.
func (s *Server) analyticsTopPaths(ctx context.Context, r analyticsRange) ([]analyticsPathViews, error) {
	rows, err := s.store.Pool.Query(ctx, `SELECT path, count(*) FROM analytics_events
		WHERE name = 'pageview' AND ts >= $1 AND ts < $2 GROUP BY 1 ORDER BY 2 DESC, 1 LIMIT $3`, r.From, r.To, analyticsPopularPaths)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []analyticsPathViews
	for rows.Next() {
		var p analyticsPathViews
		if err := rows.Scan(&p.path, &p.views); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// pursaeAnalyticsPopular is GET /pursae/v1/analytics/popular.
func (s *Server) pursaeAnalyticsPopular(c *gin.Context, _ *restRequest) {
	if !s.analyticsOn() {
		restErr(c, http.StatusNotFound, "rest_no_route", "Pursae Analytics is not active.")
		return
	}
	u := restCurrent(c)
	admin := u != nil && u.Can("manage_options", nil)
	if !admin && !s.analyticsLoad().PublicPopular {
		status := http.StatusUnauthorized
		if u != nil {
			status = http.StatusForbidden
		}
		restErr(c, status, "rest_forbidden", "The list of popular posts is not public on this site.")
		return
	}
	limit := 5
	if v := strings.TrimSpace(c.Query("limit")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > analyticsPopularMax {
			restErr(c, http.StatusBadRequest, "rest_invalid_param", "Invalid parameter(s): limit")
			return
		}
		limit = n
	}
	typ := c.DefaultQuery("type", "post")
	if !siteViewableType(typ) {
		restErr(c, http.StatusBadRequest, "rest_invalid_param", "Invalid parameter(s): type")
		return
	}
	list, err := s.analyticsPopular(c, c.Query("range"), typ)
	if err != nil {
		restErr(c, http.StatusInternalServerError, "pursae_analytics_error", err.Error())
		return
	}
	ids := make([]int64, len(list))
	for i, p := range list {
		ids[i] = p.ID
	}
	posts, err := s.store.PostsByIDsNoContent(c.Request.Context(), ids)
	if err != nil {
		restErr(c, http.StatusInternalServerError, "pursae_analytics_error", err.Error())
		return
	}
	// The ranking may be some minutes old: a post unpublished or restricted since is left out here.
	lb := s.links(c)
	out := make([]map[string]any, 0, limit)
	for _, p := range list {
		post := posts[p.ID]
		if post == nil || post.Status != "publish" || post.Type != typ || s.gooSingleAccess(c, post.ID, post.Type) != "" {
			continue
		}
		row := map[string]any{"id": post.ID, "type": post.Type, "link": lb.Permalink(post),
			"title": map[string]any{"rendered": s.theTitle(c, post)}}
		if admin {
			row["views"] = p.Views
		}
		if out = append(out, row); len(out) == limit {
			break
		}
	}
	restJSON(c, http.StatusOK, out)
}
