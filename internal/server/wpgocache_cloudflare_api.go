package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"wpgo/internal/cache"
)

// The API mode of the Cloudflare tab: finding the zone, keeping Pursae's Cache Rule, purging by tag
// and reading how much Cloudflare answered.

// cfError is an answer of Cloudflare's API that is not a success.
type cfError struct {
	Status int
	Msg    string
}

func (e *cfError) Error() string { return "Cloudflare: " + e.Msg }

func cfStatusOf(err error) int {
	var ce *cfError
	if errors.As(err, &ce) {
		return ce.Status
	}
	return 0
}

// cfCall sends one API request and decodes "result" into out (the whole answer for GraphQL).
func cfCall(ctx context.Context, token, method, path string, in, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, gocdnCFBase+path, body)
	if err != nil {
		return err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := gocdnHTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	var env struct {
		Success bool            `json:"success"`
		Result  json.RawMessage `json:"result"`
		Data    json.RawMessage `json:"data"` // GraphQL
		Errors  []struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	_ = json.Unmarshal(data, &env)
	graphql := path == "/graphql"
	if resp.StatusCode/100 == 2 && len(env.Errors) == 0 && (env.Success || graphql) {
		res := env.Result
		if graphql {
			res = env.Data
		}
		if out == nil || len(res) == 0 {
			return nil
		}
		return json.Unmarshal(res, out)
	}
	var msgs []string
	for _, e := range env.Errors {
		if e.Code != 0 {
			msgs = append(msgs, fmt.Sprintf("%s (%d)", e.Message, e.Code))
		} else {
			msgs = append(msgs, e.Message)
		}
	}
	if len(msgs) == 0 {
		msgs = append(msgs, resp.Status)
	}
	return &cfError{Status: resp.StatusCode, Msg: strings.Join(msgs, "; ")}
}

type cfRule struct {
	ID          string         `json:"id,omitempty"`
	Ref         string         `json:"ref,omitempty"`
	Description string         `json:"description,omitempty"`
	Expression  string         `json:"expression,omitempty"`
	Action      string         `json:"action,omitempty"`
	Params      map[string]any `json:"action_parameters,omitempty"`
	Enabled     bool           `json:"enabled"`
}

type cfRuleset struct {
	ID    string   `json:"id"`
	Rules []cfRule `json:"rules"`
}

const cfRulePhase = "http_request_cache_settings"

func cfRuleRef(host string) string {
	return "pursae_" + strings.NewReplacer(".", "_", "-", "_").Replace(host)
}

// cfRuleFor is Pursae's rule. "bypass_by_default" keeps only what the server marked as cacheable: an
// answer without a Cache-Control is never kept.
func cfRuleFor(host, expr string) cfRule {
	return cfRule{Ref: cfRuleRef(host), Description: "Pursae: cache pages of " + host + " (managed by Pursae Cache)",
		Expression: expr, Action: "set_cache_settings", Enabled: true,
		Params: map[string]any{"cache": true, "edge_ttl": map[string]any{"mode": "bypass_by_default"},
			"browser_ttl": map[string]any{"mode": "respect_origin"}}}
}

// cfFindZone looks the host up from the full name to the registrable domain.
func cfFindZone(ctx context.Context, token, host string) (id, name string, err error) {
	labels := strings.Split(host, ".")
	for i := 0; i+1 < len(labels); i++ {
		var zones []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		if err := cfCall(ctx, token, http.MethodGet, "/zones?name="+url.QueryEscape(strings.Join(labels[i:], ".")), nil, &zones); err != nil {
			return "", "", err
		}
		if len(zones) > 0 {
			return zones[0].ID, zones[0].Name, nil
		}
	}
	return "", "", nil
}

// cfPutRule creates or updates Pursae's rule and leaves every other rule of the zone as it is.
func cfPutRule(ctx context.Context, token string, st *cfState, expr string) error {
	zone := "/zones/" + url.PathEscape(st.Zone)
	rule := cfRuleFor(st.Host, expr)
	var rs cfRuleset
	err := cfCall(ctx, token, http.MethodGet, zone+"/rulesets/phases/"+cfRulePhase+"/entrypoint", nil, &rs)
	switch {
	case cfStatusOf(err) == http.StatusNotFound: // the zone has no cache rule yet
		err = cfCall(ctx, token, http.MethodPost, zone+"/rulesets", map[string]any{"name": "Cache rules", "kind": "zone",
			"phase": cfRulePhase, "rules": []cfRule{rule}}, &rs)
	case err == nil:
		rules := zone + "/rulesets/" + url.PathEscape(rs.ID) + "/rules"
		method := http.MethodPost
		for _, r := range rs.Rules {
			if r.Ref == rule.Ref || (st.Rule != "" && r.ID == st.Rule) {
				method, rules = http.MethodPatch, rules+"/"+url.PathEscape(r.ID)
				break
			}
		}
		err = cfCall(ctx, token, method, rules, rule, &rs)
	}
	if err != nil {
		return err
	}
	st.Ruleset, st.Rule, st.Expr = rs.ID, "", expr
	for _, r := range rs.Rules {
		if r.Ref == rule.Ref {
			st.Rule = r.ID
		}
	}
	if st.Rule == "" {
		return errors.New("Cloudflare accepted the rule but did not list it")
	}
	return nil
}

// cfRemoveRule deletes Pursae's rule; one already gone is fine.
func cfRemoveRule(ctx context.Context, token string, st cfState) error {
	if st.Zone == "" || st.Ruleset == "" || st.Rule == "" {
		return nil
	}
	err := cfCall(ctx, token, http.MethodDelete, "/zones/"+url.PathEscape(st.Zone)+"/rulesets/"+url.PathEscape(st.Ruleset)+"/rules/"+url.PathEscape(st.Rule), nil, nil)
	if cfStatusOf(err) == http.StatusNotFound {
		return nil
	}
	return err
}

// cfConnect checks the token and sets the zone up. The purge is tried first: with a rule but without
// purges, visitors would see old pages for days.
func (s *Server) cfConnect(ctx context.Context, token string) (cfState, error) {
	st := s.cfLoadState()
	host := s.cfHost()
	if st.Host != host {
		st = cfState{Host: host}
	}
	expr := s.cfCurrentExpression()
	if len(expr) > cfRuleMax {
		return st, errors.New("the list of excluded cookies and browsers is too long for a Cloudflare rule: shorten it on the Cache tab")
	}
	id, name, err := cfFindZone(ctx, token, host)
	if err != nil {
		return st, fmt.Errorf("the token was not accepted (it needs Zone › Zone › Read): %w", err)
	}
	if id == "" {
		return st, fmt.Errorf("no Cloudflare site for %s is visible to this token: add the domain to Cloudflare, or include it under the token's Zone Resources", host)
	}
	if st.Zone != id {
		st = cfState{Host: host, Zone: id}
	}
	st.ZoneName = name
	if err := cfPurgeTags(ctx, token, st.Zone, []string{cache.EdgeAllTag(cfTagPrefix(host))}); err != nil {
		return st, fmt.Errorf("the token cannot purge (it needs Zone › Cache Purge › Purge): %w", err)
	}
	if err := cfPutRule(ctx, token, &st, expr); err != nil {
		return st, fmt.Errorf("the cache rule could not be created (the token needs Zone › Cache Rules › Edit): %w", err)
	}
	return st, nil
}

// cfLeave takes Pursae's rule and pages out of Cloudflare before the cache is switched off (automatic
// mode): afterwards nothing purges the zone, and its copies would be shown for up to a week. The zone is
// remembered without the rule, so switching the cache on again creates it anew (cfSyncRule).
func (s *Server) cfLeave(ctx context.Context) error {
	st := s.cfLoadState()
	if s.cfMode() != cfModeAPI || st.Zone == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	token := s.revealSecret(s.settings.String("wpgo_cf_token"))
	ruleErr := cfRemoveRule(ctx, token, st)
	if ruleErr == nil {
		st.Ruleset, st.Rule = "", ""
	}
	// The expression is forgotten either way: turning the cache on again writes the rule anew (cfSyncRule),
	// also when its removal failed and the user then deleted it by hand.
	st.Expr = ""
	ruleErr = errors.Join(ruleErr, s.cfSaveState(ctx, st))
	return errors.Join(ruleErr, cfPurgeTags(ctx, token, st.Zone, []string{cache.EdgeAllTag(cfTagPrefix(st.Host))}))
}

// cfSyncRule updates the rule in the background when the cache's exclusions changed.
func (s *Server) cfSyncRule() {
	s.cfRefreshRanges()
	if s.cfMode() != cfModeAPI {
		return
	}
	st, expr := s.cfLoadState(), s.cfCurrentExpression()
	if st.Zone == "" || st.Expr == expr || len(expr) > cfRuleMax {
		return
	}
	token := s.revealSecret(s.settings.String("wpgo_cf_token"))
	safeGo("wpgocache_cloudflare.rule", func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := cfPutRule(ctx, token, &st, expr); err != nil {
			slog.Warn("cloudflare: updating the cache rule", "err", err)
			s.rt.cf.note(err)
			return
		}
		if s.cfMode() == cfModeAPI && s.cfLoadState().Zone == st.Zone {
			if err := s.cfSaveState(ctx, st); err != nil {
				slog.Warn("cloudflare: recording the cache rule", "err", err)
			}
		}
	})
}

// Purging ------------------------------------------------------------------------------------

// cfTagsPerCall is Cloudflare's limit; the Free plan allows five calls a minute (25 in a burst).
const cfTagsPerCall = 100

func cfPurgeTags(ctx context.Context, token, zone string, tags []string) error {
	for chunk := range slices.Chunk(tags, cfTagsPerCall) {
		if err := cfCall(ctx, token, http.MethodPost, "/zones/"+url.PathEscape(zone)+"/purge_cache", map[string]any{"tags": chunk}, nil); err != nil {
			return err
		}
	}
	return nil
}

// cfTagsOf translates a purge of the page cache.
func cfTagsOf(prefix string, p cache.Purge) []string {
	switch {
	case p.All:
		return []string{cache.EdgeAllTag(prefix)}
	case p.URL != "":
		if u, err := url.Parse(p.URL); err == nil {
			return []string{cache.EdgePathTag(prefix, u.EscapedPath())}
		}
		return []string{cache.EdgeAllTag(prefix)}
	}
	out := make([]string, 0, len(p.Tags))
	for _, t := range p.Tags {
		out = append(out, cache.EdgeTag(prefix, t))
	}
	return out
}

// cfPurgeQueue collects the purges of a moment into one call and repeats a failed one until it
// succeeds: a lost purge would leave an old page on Cloudflare for days.
type cfPurgeQueue struct {
	mu      sync.Mutex
	tags    map[string]bool
	timer   *time.Timer
	running bool
	fails   int
	lastAt  time.Time
	lastErr string
	wg      sync.WaitGroup
}

const (
	cfPurgeDelay    = 2 * time.Second // also lets the other instances empty their own cache first
	cfPurgeMaxTags  = 400
	cfPurgeMaxDelay = 5 * time.Minute
)

// cfRetryDelay grows from ten seconds to five minutes.
func cfRetryDelay(fails int) time.Duration {
	return min(10*time.Second<<min(max(fails-1, 0), 6), cfPurgeMaxDelay)
}

func (s *Server) cfQueuePurge(p cache.Purge) {
	if s.cfMode() != cfModeAPI || s.cfLoadState().Zone == "" {
		return
	}
	s.cfRefreshRanges()
	s.rt.cf.add(s, cfTagsOf(cfTagPrefix(s.cfHost()), p), cfPurgeDelay)
}

// cfStartClean empties Cloudflare of pages when the process starts (API mode).
func (s *Server) cfStartClean() { s.cfQueuePurge(cache.Purge{All: true}) }

func (q *cfPurgeQueue) add(s *Server, tags []string, delay time.Duration) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.tags == nil {
		q.tags = map[string]bool{}
	}
	for _, t := range tags {
		q.tags[t] = true
	}
	if q.timer == nil && !q.running {
		q.timer = safeAfterFunc("cloudflare purge", delay, func() { q.drain(s) })
	}
}

func (q *cfPurgeQueue) note(err error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.lastErr = ""
	if err != nil {
		q.lastErr = err.Error()
	}
}

// drain sends what is queued once; what arrived meanwhile, or failed, gets a new timer.
func (q *cfPurgeQueue) drain(s *Server) {
	q.mu.Lock()
	q.timer = nil
	if q.running || len(q.tags) == 0 {
		q.mu.Unlock()
		return
	}
	batch := q.tags
	q.tags, q.running = nil, true
	q.wg.Add(1)
	defer q.wg.Done()
	q.mu.Unlock()

	tags := make([]string, 0, len(batch))
	for t := range batch {
		tags = append(tags, t)
	}
	all := cache.EdgeAllTag(cfTagPrefix(s.cfHost()))
	if batch[all] || len(tags) > cfPurgeMaxTags {
		tags = []string{all}
	}
	slices.Sort(tags)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	err := s.cfPurgeTagsNow(ctx, tags)

	q.mu.Lock()
	defer q.mu.Unlock()
	q.running = false
	delay := cfPurgeDelay
	if err != nil {
		slog.Warn("cloudflare: purging changed pages, will retry", "err", err)
		q.fails++
		q.lastErr, delay = err.Error(), cfRetryDelay(q.fails)
		if q.tags == nil {
			q.tags = map[string]bool{}
		}
		for _, t := range tags {
			q.tags[t] = true
		}
	} else {
		q.fails, q.lastErr, q.lastAt = 0, "", time.Now()
	}
	if s.cfMode() != cfModeAPI { // switched off meanwhile, which emptied Cloudflare
		q.tags, q.fails = nil, 0
	}
	if len(q.tags) > 0 && q.timer == nil {
		q.timer = safeAfterFunc("cloudflare purge", delay, func() { q.drain(s) })
	}
}

// flush sends a purge still waiting for its timer (shutdown).
func (q *cfPurgeQueue) flush(ctx context.Context, s *Server) {
	q.mu.Lock()
	if q.timer != nil && q.timer.Stop() {
		q.timer = nil
	}
	q.mu.Unlock()
	done := make(chan struct{})
	safeGo("wpgocache_cloudflare.flush", func() {
		q.wg.Wait()
		q.drain(s)
		q.mu.Lock()
		if q.timer != nil && q.timer.Stop() { // do not retry in a process that is ending
			q.timer = nil
		}
		q.mu.Unlock()
		close(done)
	})
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func (s *Server) cfPurgeTagsNow(ctx context.Context, tags []string) error {
	st := s.cfLoadState()
	if s.cfMode() != cfModeAPI || st.Zone == "" {
		return nil
	}
	return cfPurgeTags(ctx, s.revealSecret(s.settings.String("wpgo_cf_token")), st.Zone, tags)
}

// cfPurgeNow purges without the queue, for a command that ends right after (cli.go).
func (s *Server) cfPurgeNow(ctx context.Context, p cache.Purge) error {
	return s.cfPurgeTagsNow(ctx, cfTagsOf(cfTagPrefix(s.cfHost()), p))
}

// How much Cloudflare answered -----------------------------------------------------------------

// cfEdgeStats are Cloudflare's own counts of the last day.
type cfEdgeStats struct {
	Requests int64 `json:"requests"`
	Cached   int64 `json:"cached"`
	Bytes    int64 `json:"bytes"`
	SavedB   int64 `json:"saved_bytes"`
}

type cfStatsCache struct {
	mu    sync.Mutex
	at    time.Time
	stats *cfEdgeStats
}

// cfCachedStates are the cacheStatus values answered from Cloudflare's copy.
var cfCachedStates = map[string]bool{"hit": true, "stale": true, "updating": true, "revalidated": true}

const cfStatsQuery = `query($zone: string!, $host: string!, $from: Time!, $to: Time!) { viewer { zones(filter: {zoneTag: $zone}) {
 groups: httpRequestsAdaptiveGroups(filter: {datetime_geq: $from, datetime_leq: $to, clientRequestHTTPHost: $host}, limit: 50) {
  count sum { edgeResponseBytes } dimensions { cacheStatus } } } } }`

// cfEdge returns the counts, asked at most every two minutes; nil when the token may not read them.
func (s *Server) cfEdge(ctx context.Context) *cfEdgeStats {
	st := s.cfLoadState()
	if s.cfMode() != cfModeAPI || st.Zone == "" {
		return nil
	}
	s.cfStats.mu.Lock()
	defer s.cfStats.mu.Unlock()
	now := time.Now()
	if now.Sub(s.cfStats.at) < 2*time.Minute {
		return s.cfStats.stats
	}
	s.cfStats.at, s.cfStats.stats = now, nil
	var res struct {
		Viewer struct {
			Zones []struct {
				Groups []struct {
					Count int64 `json:"count"`
					Sum   struct {
						Bytes int64 `json:"edgeResponseBytes"`
					} `json:"sum"`
					Dimensions struct {
						Status string `json:"cacheStatus"`
					} `json:"dimensions"`
				} `json:"groups"`
			} `json:"zones"`
		} `json:"viewer"`
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	err := cfCall(ctx, s.revealSecret(s.settings.String("wpgo_cf_token")), http.MethodPost, "/graphql", map[string]any{"query": cfStatsQuery,
		"variables": map[string]any{"zone": st.Zone, "host": st.Host, "from": now.Add(-23 * time.Hour).UTC().Format(time.RFC3339), "to": now.UTC().Format(time.RFC3339)}}, &res)
	if err != nil {
		slog.Debug("cloudflare analytics", "err", err)
		return nil
	}
	if len(res.Viewer.Zones) == 0 {
		return nil
	}
	out := &cfEdgeStats{}
	for _, g := range res.Viewer.Zones[0].Groups {
		out.Requests += g.Count
		out.Bytes += g.Sum.Bytes
		if cfCachedStates[strings.ToLower(g.Dimensions.Status)] {
			out.Cached += g.Count
			out.SavedB += g.Sum.Bytes
		}
	}
	s.cfStats.stats = out
	return out
}
