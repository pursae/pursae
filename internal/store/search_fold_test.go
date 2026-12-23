package store

import (
	"context"
	"slices"
	"testing"
	"time"
)

// TestSearchDottedDotlessI: Turkish words are found whatever i the title or the term is written with,
// through the title, the 'simple' vector and the stemmed one; English upper case keeps working.
func TestSearchDottedDotlessI(t *testing.T) {
	s, _, u1, _ := wbTestStore(t)
	ctx := context.Background()
	if _, err := s.SyncSearchStem(ctx, "tr_TR"); err != nil {
		t.Fatal(err)
	}
	lower := &Post{Type: "post", AuthorID: u1, Title: "ışık", Status: "publish"}
	upper := &Post{Type: "post", AuthorID: u1, Title: "Işık Testi", Status: "publish"}
	body := &Post{Type: "post", AuthorID: u1, Title: "Gece", Content: "<p>Sokakta IŞIK yok.</p>", Status: "publish"}
	city := &Post{Type: "post", AuthorID: u1, Title: "İstanbul", Status: "publish"}
	info := &Post{Type: "post", AuthorID: u1, Title: "Info", Status: "publish"}
	for _, p := range []*Post{lower, upper, body, city, info} {
		if err := s.InsertPost(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	find := func(term string) []int64 {
		t.Helper()
		posts, _, err := s.QueryPosts(ctx, PostQuery{Types: []string{"post"}, Statuses: []string{"publish"}, Search: term, OrderBy: "relevance", PerPage: 20})
		if err != nil {
			t.Fatalf("search %q: %v", term, err)
		}
		var ids []int64
		for _, p := range posts {
			ids = append(ids, p.ID)
		}
		slices.Sort(ids)
		return ids
	}
	want := []int64{lower.ID, upper.ID, body.ID}
	slices.Sort(want)
	for _, term := range []string{"IŞIK", "ışık", "Işık", "işik"} {
		if got := find(term); !slices.Equal(got, want) {
			t.Errorf("search %q = %v, want %v", term, got, want)
		}
	}
	for _, term := range []string{"istanbul", "İSTANBUL", "ISTANBUL"} {
		if got := find(term); !slices.Equal(got, []int64{city.ID}) {
			t.Errorf("search %q = %v, want [%d]", term, got, city.ID)
		}
	}
	if got := find("INFO"); !slices.Equal(got, []int64{info.ID}) {
		t.Errorf("search INFO = %v, want [%d]", got, info.ID)
	}
}

// Words are found whatever accents they are typed with, the last one also as the beginning of a word, and
// titles spelled like the term come first.
func TestSearchWithoutAccents(t *testing.T) {
	s, _, u1, _ := wbTestStore(t)
	ctx := context.Background()
	if _, err := s.SyncSearchStem(ctx, "tr_TR"); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	add := func(title, content string) int64 {
		t.Helper()
		day = day.Add(time.Hour)
		at := day
		p := &Post{Type: "post", AuthorID: u1, Title: title, Content: content, Status: "publish", PublishedAt: &at}
		if err := s.InsertPost(ctx, p); err != nil {
			t.Fatal(err)
		}
		return p.ID
	}
	accented := add("Çiçek bakımı", "")
	plain := add("Cicek yazimi", "")
	body := add("Bahçe", "<p>Yazın çiçekler açar, öğle sıcağı yakar.</p>")
	cafe := add("Café Größe", "")
	mac := add("Re\u0301sume\u0301", "") // decomposed, as a Mac writes it
	find := func(term string) []int64 {
		t.Helper()
		posts, _, err := s.QueryPosts(ctx, PostQuery{Types: []string{"post"}, Statuses: []string{"publish"}, Search: term, OrderBy: "relevance", PerPage: 20})
		if err != nil {
			t.Fatalf("search %q: %v", term, err)
		}
		var ids []int64
		for _, p := range posts {
			ids = append(ids, p.ID)
		}
		return ids
	}
	for term, want := range map[string][]int64{
		"çiçek": {accented, plain, body}, "ÇİÇEK": {accented, plain, body}, "cicek": {plain, accented, body},
		"ogle": {body}, "öğle sıcağı": {body}, "ogle sicag": {body}, "cafe": {cafe}, "CAFÉ": {cafe},
		"resume": {mac}, "résumé": {mac}, "cicek -yazimi": {accented, body}, "gurme": nil,
	} {
		if got := find(term); !slices.Equal(got, want) {
			t.Errorf("search %q = %v, want %v", term, got, want)
		}
	}
	// Categories, files and people too.
	term := &Term{Taxonomy: "category", Name: "Müzik", Slug: "muzik-kosesi"}
	if err := s.InsertTerm(ctx, term); err != nil {
		t.Fatal(err)
	}
	if got, _, err := s.QueryTerms(ctx, TermQuery{Taxonomy: "category", Search: "MUZIK", PerPage: 5, Page: 1}); err != nil || len(got) != 1 {
		t.Errorf("terms: %d, %v", len(got), err)
	}
	file := &Attachment{Slug: "senlik", FilePath: "2026/12/a.png", Mime: "image/png", Title: "Şenlik afişi"}
	if err := s.InsertAttachment(ctx, file); err != nil {
		t.Fatal(err)
	}
	if got, _, err := s.QueryAttachments(ctx, AttachmentQuery{Search: "senlik afisi", PerPage: 5, Page: 1}); err != nil || len(got) != 1 {
		t.Errorf("media: %d, %v", len(got), err)
	}
	if _, err := s.Pool.Exec(ctx, `UPDATE users SET display_name = 'Çağrı Özgür' WHERE id = $1`, u1); err != nil {
		t.Fatal(err)
	}
	if got, _, err := s.QueryUsers(ctx, UserQuery{Search: "cagri ozg", PerPage: 5, Page: 1}); err != nil || len(got) != 1 {
		t.Errorf("users: %d, %v", len(got), err)
	}
}
