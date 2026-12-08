package store

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"wpgo/internal/db"
)

func TestDateArchiveRange(t *testing.T) {
	ist := time.FixedZone("UTC+3:00", 3*3600)
	cases := []struct {
		y, m, d  int
		from, to string
		ok       bool
	}{
		{2026, 0, 0, "2026-01-01T00:00:00+03:00", "2027-01-01T00:00:00+03:00", true},
		{2026, 2, 0, "2026-02-01T00:00:00+03:00", "2026-03-01T00:00:00+03:00", true},
		{2026, 12, 0, "2026-12-01T00:00:00+03:00", "2027-01-01T00:00:00+03:00", true},
		{2026, 2, 28, "2026-02-28T00:00:00+03:00", "2026-03-01T00:00:00+03:00", true},
		{2026, 2, 31, "", "", false},
		{2026, 13, 0, "", "", false},
		{0, 1, 0, "", "", false},
	}
	for _, c := range cases {
		from, to, ok := DateArchiveRange(c.y, c.m, c.d, ist)
		if ok != c.ok || (ok && (from.Format(time.RFC3339) != c.from || to.Format(time.RFC3339) != c.to)) {
			t.Errorf("%d-%d-%d: %v %v %v", c.y, c.m, c.d, from, to, ok)
		}
	}
}

func TestDateArchiveRangeRejectsSkippedLocalDate(t *testing.T) {
	var b bytes.Buffer
	b.WriteString("TZif")
	b.WriteByte(0)
	b.Write(make([]byte, 15))
	for _, v := range []uint32{0, 0, 0, 1, 2, 8} {
		_ = binary.Write(&b, binary.BigEndian, v)
	}
	_ = binary.Write(&b, binary.BigEndian, int32(1325239200))
	b.WriteByte(1)
	_ = binary.Write(&b, binary.BigEndian, int32(-36000))
	b.Write([]byte{0, 0})
	_ = binary.Write(&b, binary.BigEndian, int32(50400))
	b.Write([]byte{0, 4})
	b.WriteString("OLD\x00NEW\x00")
	loc, err := time.LoadLocationFromTZData("synthetic-skip", b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := DateArchiveRange(2011, 12, 30, loc); ok {
		t.Fatal("skipped date was accepted")
	}
	if _, _, ok := DateArchiveRange(2011, 12, 31, loc); !ok {
		t.Fatal("valid following date was rejected")
	}
	from, to, ok := DateArchiveRange(2011, 12, 29, loc)
	if !ok || to.Sub(from) != 24*time.Hour {
		t.Fatalf("previous date: %v..%v ok=%v", from, to, ok)
	}
}

func TestDateArchiveRangeWithMidnightGap(t *testing.T) {
	var b bytes.Buffer
	b.WriteString("TZif")
	b.WriteByte(0)
	b.Write(make([]byte, 15))
	for _, v := range []uint32{0, 0, 0, 1, 2, 8} {
		_ = binary.Write(&b, binary.BigEndian, v)
	}
	_ = binary.Write(&b, binary.BigEndian, int32(1711854000))
	b.WriteByte(1)
	_ = binary.Write(&b, binary.BigEndian, int32(-10800))
	b.Write([]byte{0, 0})
	_ = binary.Write(&b, binary.BigEndian, int32(-7200))
	b.Write([]byte{1, 4})
	b.WriteString("OLD\x00NEW\x00")
	loc, err := time.LoadLocationFromTZData("synthetic-midnight", b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		day      int
		duration time.Duration
	}{{30, 24 * time.Hour}, {31, 23 * time.Hour}} {
		from, to, ok := DateArchiveRange(2024, 3, tc.day, loc)
		if !ok || to.Sub(from) != tc.duration {
			t.Errorf("day %d: %v..%v ok=%v", tc.day, from, to, ok)
		}
	}
}

func TestDateArchiveRangeWithSkippedFirstDay(t *testing.T) {
	var b bytes.Buffer
	b.WriteString("TZif")
	b.WriteByte(0)
	b.Write(make([]byte, 15))
	for _, v := range []uint32{0, 0, 0, 1, 2, 8} {
		_ = binary.Write(&b, binary.BigEndian, v)
	}
	_ = binary.Write(&b, binary.BigEndian, int32(time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC).Unix()))
	b.WriteByte(1)
	_ = binary.Write(&b, binary.BigEndian, int32(-36000))
	b.Write([]byte{0, 0})
	_ = binary.Write(&b, binary.BigEndian, int32(50400))
	b.Write([]byte{0, 4})
	b.WriteString("OLD\x00NEW\x00")
	loc, err := time.LoadLocationFromTZData("skip-new-year", b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	for _, month := range []int{0, 1} {
		from, _, ok := DateArchiveRange(2024, month, 0, loc)
		if !ok || from.Year() != 2024 || from.Month() != time.January || from.Day() != 2 {
			t.Errorf("month=%d from=%v ok=%v", month, from, ok)
		}
	}
}

// lo runs limitOffset after one existing argument and returns the clause and its bound numbers.
func lo(perPage, page int) (string, []any) {
	args := []any{"x"}
	sql := limitOffset(&args, perPage, page)
	return sql, args[1:]
}

func TestLimitOffsetClamp(t *testing.T) {
	// the numbers are parameters, so every page shares one statement text
	if sql, args := lo(10, 0); sql != " LIMIT $2 OFFSET $3" || fmt.Sprint(args) != "[10 0]" {
		t.Errorf("page 0: %q %v", sql, args)
	}
	if _, args := lo(10, 3); fmt.Sprint(args) != "[10 20]" {
		t.Errorf("page 3: %v", args)
	}
	// A page number near MaxInt used to overflow (page-1)*perPage into a negative OFFSET (a 500).
	if _, args := lo(100, int(^uint(0)>>1)); fmt.Sprint(args) != "[100 99999900]" {
		t.Errorf("huge page: %v", args)
	}
}

func TestLimitOffsetLargePageSizeDoesNotOverflow(t *testing.T) {
	if strconv.IntSize < 64 {
		t.Skip("requires 64-bit int")
	}
	if _, args := lo(math.MaxInt, 3); fmt.Sprint(args) != fmt.Sprint([]any{int64(math.MaxInt), int64(math.MaxInt64)}) {
		t.Fatalf("offset overflowed: %v", args)
	}
}

// TestPostListOrderAndIndexes: published posts always carry published_at (the trigger of migration
// 0032 fills raw inserts), lists order by it with the id as tie-breaker, date archives use the site
// time zone, huge pages are empty instead of failing, and the list query can use posts_list_date.
func TestPostListOrderAndIndexes(t *testing.T) {
	s, _, u1, _ := wbTestStore(t)
	ctx := context.Background()
	ist := time.FixedZone("UTC+3:00", 3*3600)
	// 2026-03-31 22:30 UTC is 1 April 01:30 in UTC+3.
	at := time.Date(2026, 3, 31, 22, 30, 0, 0, time.UTC)
	var ids []int64
	for i := 0; i < 3; i++ {
		p := &Post{Type: "post", AuthorID: u1, Title: "Same time " + string(rune('A'+i)), Status: "publish", PublishedAt: &at}
		if err := s.InsertPost(ctx, p); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, p.ID)
	}
	var raw int64
	if err := s.Pool.QueryRow(ctx, `INSERT INTO posts (type, slug, title, status, created_at) VALUES ('post', 'raw', 'Raw', 'publish', $1) RETURNING id`,
		at.Add(-3*time.Hour)).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var draft int64
	_ = s.Pool.QueryRow(ctx, `INSERT INTO posts (type, slug, title, status) VALUES ('post', 'd', 'D', 'draft') RETURNING id`).Scan(&draft)
	if _, err := s.Pool.Exec(ctx, `UPDATE posts SET status = 'publish' WHERE id = $1`, draft); err != nil {
		t.Fatal(err)
	}
	var missing int
	_ = s.Pool.QueryRow(ctx, `SELECT count(*) FROM posts WHERE status IN ('publish','private','future') AND published_at IS NULL`).Scan(&missing)
	if missing != 0 {
		t.Fatalf("%d published posts without published_at", missing)
	}

	got, total, err := s.QueryPosts(ctx, PostQuery{Types: []string{"post"}, Statuses: []string{"publish"}, PerPage: 10, Page: 1})
	if err != nil {
		t.Fatal(err)
	}
	var order []int64
	for _, p := range got {
		if p.PublishedAt != nil && p.PublishedAt.Equal(at) {
			order = append(order, p.ID)
		}
	}
	if total != len(got) || len(order) != 3 || order[0] != ids[2] || order[2] != ids[0] {
		t.Errorf("order of equal dates %v (want id DESC of %v), total %d", order, ids, total)
	}
	if got[len(got)-1].ID != raw {
		t.Errorf("the raw insert (oldest created_at) should come last, got %d", got[len(got)-1].ID)
	}

	april, _, _ := s.QueryPosts(ctx, PostQuery{Types: []string{"post"}, Statuses: []string{"publish"}, Year: 2026, Month: 4, Day: 1, Loc: ist, PerPage: 10})
	march, _, _ := s.QueryPosts(ctx, PostQuery{Types: []string{"post"}, Statuses: []string{"publish"}, Year: 2026, Month: 3, Loc: ist, PerPage: 10})
	if len(april) != 3 {
		t.Errorf("1 April in UTC+3 has %d posts, want 3", len(april))
	}
	for _, p := range march {
		if p.PublishedAt.Equal(at) {
			t.Error("March in UTC+3 lists a post of 1 April local time")
		}
	}
	if days, _ := s.PostDays(ctx, 2026, 4, ist); len(days) != 1 || days[0] != 1 {
		t.Errorf("April days %v", days)
	}

	if huge, total, err := s.QueryPosts(ctx, PostQuery{Types: []string{"post"}, Statuses: []string{"publish"}, PerPage: 100, Page: int(^uint(0) >> 1)}); err != nil || len(huge) != 0 || total == 0 {
		t.Errorf("huge page: %d posts, total %d, %v", len(huge), total, err)
	}

	// The planner may use the list index (on PostgreSQL with sequential scans disabled to make the
	// choice visible): it walks posts_list_date in order instead of sorting.
	plan := queryPlan(t, s.Pool, `SELECT id FROM posts WHERE type = 'post' AND status = 'publish' ORDER BY published_at DESC, id DESC LIMIT 10`)
	sorts := strings.Contains(plan, "Sort")
	if db.IsSQLite(s.Pool) {
		sorts = strings.Contains(plan, "TEMP B-TREE")
	}
	if !strings.Contains(plan, "posts_list_date") || sorts {
		t.Errorf("list query plan:\n%s", plan)
	}
	// Search: every branch of the match is an index lookup, no scan of posts. PostgreSQL: "search @@ … OR
	// title ILIKE …" are index scans (GIN tsvector, trigram). SQLite: the FTS5 table posts_fts answers the
	// match; the folded-title LIKE has no index there, so posts is scanned once (the FTS5 match is the
	// fast path; a title LIKE alone still needs the scan).
	var where []any
	q := PostQuery{Search: "meadow"}
	cond := q.where(&where)
	plan = queryPlan(t, s.Pool, `SELECT id FROM posts WHERE `+cond, where...)
	if db.IsSQLite(s.Pool) {
		if !strings.Contains(plan, "posts_fts") {
			t.Errorf("search plan does not use posts_fts:\n%s", plan)
		}
	} else if !strings.Contains(plan, "posts_title_trgm") || !strings.Contains(plan, "posts_search") {
		t.Errorf("search plan:\n%s", plan)
	}
	// posts_title_trgm (pg_trgm) has no SQLite counterpart.
	indexes := []string{"users_lower_email_key", "users_lower_login_key", "comments_parent", "posts_featured_media", "widgets_area", "posts_sticky"}
	if !db.IsSQLite(s.Pool) {
		indexes = append(indexes, "posts_title_trgm")
	}
	for _, idx := range indexes {
		if !indexExists(t, s.Pool, idx) {
			t.Errorf("index %s missing", idx)
		}
	}
}

// TestPublishDuePostsRecountsOwnTerms: the scheduler publishes due posts only, recounts the terms of the
// posts it published (not every term of the site), and finds them through the posts_future index.
func TestPublishDuePostsRecountsOwnTerms(t *testing.T) {
	s, _, u1, _ := wbTestStore(t)
	ctx := context.Background()
	past, later := time.Now().Add(-time.Minute), time.Now().Add(time.Hour)
	due := &Post{Type: "post", AuthorID: u1, Title: "Due", Status: "future", PublishedAt: &past}
	notYet := &Post{Type: "post", AuthorID: u1, Title: "Later", Status: "future", PublishedAt: &later}
	other := &Post{Type: "post", AuthorID: u1, Title: "Other", Status: "publish"}
	for _, p := range []*Post{due, notYet, other} {
		if err := s.InsertPost(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	mine := &Term{Taxonomy: "category", Slug: "due-cat", Name: "Due cat"}
	theirs := &Term{Taxonomy: "category", Slug: "other-cat", Name: "Other cat"}
	for _, tm := range []*Term{mine, theirs} {
		if err := s.InsertTerm(ctx, tm); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetPostTerms(ctx, due.ID, "category", []int64{mine.ID}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPostTerms(ctx, other.ID, "category", []int64{theirs.ID}); err != nil {
		t.Fatal(err)
	}
	// A scheduled post whose time has come (inserting one with a past date publishes it at once).
	if _, err := s.Pool.Exec(ctx, `UPDATE posts SET status = 'future', published_at = now() - interval '1 minute' WHERE id = $1`, due.ID); err != nil {
		t.Fatal(err)
	}
	// A count the scheduler has no business touching.
	if _, err := s.Pool.Exec(ctx, `UPDATE terms SET post_count = 7 WHERE id = $1`, theirs.ID); err != nil {
		t.Fatal(err)
	}
	n, err := s.PublishDuePosts(ctx)
	if err != nil || n != 1 {
		t.Fatalf("PublishDuePosts = %d, %v; want 1", n, err)
	}
	if p, _ := s.GetPost(ctx, due.ID); p.Status != "publish" {
		t.Errorf("due post: %s", p.Status)
	}
	if p, _ := s.GetPost(ctx, notYet.ID); p.Status != "future" {
		t.Errorf("later post: %s", p.Status)
	}
	var mineN, theirsN int
	_ = s.Pool.QueryRow(ctx, `SELECT post_count FROM terms WHERE id = $1`, mine.ID).Scan(&mineN)
	_ = s.Pool.QueryRow(ctx, `SELECT post_count FROM terms WHERE id = $1`, theirs.ID).Scan(&theirsN)
	if mineN != 1 || theirsN != 7 {
		t.Errorf("post_count: due-cat %d (want 1), other-cat %d (want untouched 7)", mineN, theirsN)
	}
	if n, err := s.PublishDuePosts(ctx); err != nil || n != 0 {
		t.Errorf("second run = %d, %v", n, err)
	}
	if plan := queryPlan(t, s.Pool, `SELECT id FROM posts WHERE status = 'future' AND published_at <= now()`); !strings.Contains(plan, "posts_future") {
		t.Errorf("due posts do not use posts_future:\n%s", plan)
	}
}

// TestQueryPostsNoTotalAndLeanLookups: NoTotal (and an unlimited query) report len(posts) without the
// count query, the totals of limited queries stay exact, and the no-content lookups (adjacent posts,
// PostsByIDsNoContent, GetPostNoContent) keep everything but the excerpt and body, ties included.
func TestQueryPostsNoTotalAndLeanLookups(t *testing.T) {
	s, _, u1, _ := wbTestStore(t)
	ctx := context.Background()
	at := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	if _, err := s.Pool.Exec(ctx, `INSERT INTO content_types (slug, name) VALUES ('lean', 'Lean') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	var posts []*Post
	for i, d := range []time.Duration{0, time.Hour, time.Hour, 2 * time.Hour} { // two posts share a date
		pub := at.Add(d)
		p := &Post{Type: "lean", AuthorID: u1, Title: "Lean " + strconv.Itoa(i), Excerpt: "ex", Content: "body", Status: "publish", PublishedAt: &pub,
			Meta: map[string]any{"k": "v"}}
		if err := s.InsertPost(ctx, p); err != nil {
			t.Fatal(err)
		}
		posts = append(posts, p)
	}
	q := PostQuery{Types: []string{"lean"}, Statuses: []string{"publish"}, PerPage: 2, Page: 1}
	if got, total, err := s.QueryPosts(ctx, q); err != nil || len(got) != 2 || total != 4 {
		t.Errorf("limited query: %d posts, total %d, %v", len(got), total, err)
	}
	q.NoTotal = true
	if got, total, err := s.QueryPosts(ctx, q); err != nil || len(got) != 2 || total != 2 {
		t.Errorf("NoTotal: %d posts, total %d, %v", len(got), total, err)
	}
	if got, total, err := s.QueryPosts(ctx, PostQuery{Types: []string{"lean"}, Statuses: []string{"publish"}, PerPage: -1}); err != nil || len(got) != 4 || total != 4 {
		t.Errorf("unlimited query: %d posts, total %d, %v", len(got), total, err)
	}
	off := 1
	if got, total, err := s.QueryPosts(ctx, PostQuery{Types: []string{"lean"}, Statuses: []string{"publish"}, Offset: &off}); err != nil || len(got) != 3 || total != 4 {
		t.Errorf("offset query: %d posts, total %d, %v", len(got), total, err)
	}

	// Adjacent walks date then id, both ways, across the tie between posts[1] and posts[2].
	for i, p := range posts {
		next, err := s.Adjacent(ctx, p, false)
		if i == len(posts)-1 {
			if !errors.Is(err, ErrNotFound) {
				t.Errorf("next of the newest: %v %v", next, err)
			}
		} else if err != nil || next.ID != posts[i+1].ID {
			t.Errorf("next of %d: %v %v", p.ID, next, err)
		} else if next.Content != "" || next.Excerpt != "" || next.Title == "" || next.Meta["k"] != "v" || next.PublishedAt == nil {
			t.Errorf("adjacent post carries %+v", next)
		}
		prev, err := s.Adjacent(ctx, p, true)
		if i == 0 {
			if !errors.Is(err, ErrNotFound) {
				t.Errorf("previous of the oldest: %v %v", prev, err)
			}
		} else if err != nil || prev.ID != posts[i-1].ID {
			t.Errorf("previous of %d: %v %v", p.ID, prev, err)
		}
	}

	byID, err := s.PostsByIDsNoContent(ctx, []int64{posts[0].ID, posts[3].ID, -1})
	if err != nil || len(byID) != 2 || byID[posts[0].ID].Content != "" || byID[posts[3].ID].Title != "Lean 3" || byID[posts[3].ID].Meta["k"] != "v" {
		t.Errorf("PostsByIDsNoContent: %v %v", byID, err)
	}
	if p, err := s.GetPostNoContent(ctx, posts[2].ID); err != nil || p.Content != "" || p.Excerpt != "" || p.Title != "Lean 2" {
		t.Errorf("GetPostNoContent: %+v %v", p, err)
	}
	if _, err := s.GetPostNoContent(ctx, -1); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetPostNoContent of a missing post: %v", err)
	}
}

// TestPublishDuePostsBatch: a backlog of due posts is published PublishDueBatch at a time, oldest first,
// so one scheduler pass does not hold every post's save hooks.
func TestPublishDuePostsBatch(t *testing.T) {
	s, _, u1, _ := wbTestStore(t)
	ctx := context.Background()
	total := PublishDueBatch + 3
	var ids []int64
	for i := 0; i < total; i++ {
		p := &Post{Type: "post", AuthorID: u1, Title: "Backlog", Status: "draft"}
		if err := s.InsertPost(ctx, p); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, p.ID)
	}
	// Due posts, the first inserted the oldest.
	for i, id := range ids {
		if _, err := s.Pool.Exec(ctx, `UPDATE posts SET status = 'future', published_at = now() - make_interval(mins => $2) WHERE id = $1`, id, total-i+1); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.PublishDuePostIDs(ctx)
	if err != nil || len(got) != PublishDueBatch {
		t.Fatalf("first call published %d, %v; want %d", len(got), err, PublishDueBatch)
	}
	var futureLeft int
	_ = s.Pool.QueryRow(ctx, `SELECT count(*) FROM posts WHERE status = 'future'`).Scan(&futureLeft)
	if futureLeft != 3 {
		t.Errorf("left scheduled after the first call: %d, want 3", futureLeft)
	}
	var newestStillFuture string
	_ = s.Pool.QueryRow(ctx, `SELECT status FROM posts WHERE id = $1`, ids[total-1]).Scan(&newestStillFuture)
	if newestStillFuture != "future" {
		t.Errorf("newest due post status %q after the first call, want future (oldest go first)", newestStillFuture)
	}
	if got, err := s.PublishDuePostIDs(ctx); err != nil || len(got) != 3 {
		t.Errorf("second call published %d, %v; want 3", len(got), err)
	}
}
