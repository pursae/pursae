package sqlite

import (
	"context"
	"testing"

	"wpgo/internal/db"
)

// Search with the SQL the code writes (db.MatchSQL and friends), on the migrated SQLite schema.
func TestFullTextSearch(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	ins := `INSERT INTO posts (type, status, slug, title, excerpt, content) VALUES ('post', 'publish', $1, $2, $3, $4) RETURNING id`
	posts := []struct{ slug, title, excerpt, content string }{
		{"lamba", "IŞIK Lamba", "", "<p>Gece için <b>güzel</b> bir ışık.</p>"},
		{"kitap", "Kitap", "Işık üzerine bir kitap", "<p>Fizik</p>"},
		{"masa", "Masa", "", "<p>Ahşap masa, lamba yok</p>"},
		{"istanbul", "İstanbul notları", "", "<p>Boğaz</p>"},
	}
	ids := map[string]int64{}
	for _, p := range posts {
		var id int64
		if err := d.QueryRow(ctx, ins, p.slug, p.title, p.excerpt, p.content).Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids[p.slug] = id
	}
	find := func(q string, arg string) []string {
		t.Helper()
		rows, err := d.Query(ctx, q, arg)
		if err != nil {
			t.Fatalf("%s: %v", Translate(q), err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		return out
	}
	plain := `SELECT slug FROM posts p WHERE ` + db.MatchSQL("p.search", db.PlainQuerySQL(db.FoldArgSQL("$1"))) +
		` ORDER BY ` + db.RankSQL("p.search", db.PlainQuerySQL(db.FoldArgSQL("$1"))) + ` DESC, slug`
	for q, want := range map[string]string{
		"ışık":       "lamba kitap", // title (A) before excerpt (B); IŞIK folds to ışık… and ı to i
		"IŞIK":       "lamba kitap",
		"isik":       "lamba kitap", // without any accent
		"GUZEL":      "lamba",
		"ahsap":      "masa",
		"lamba":      "lamba masa", // title before content
		"istanbul":   "istanbul",   // İstanbul folds to istanbul
		"güzel":      "lamba",      // inside <b>: tags are stripped
		"b":          "",           // and not indexed as words
		"ahşap masa": "masa",
		"":           "",
	} {
		got := ""
		for i, s := range find(plain, q) {
			if i > 0 {
				got += " "
			}
			got += s
		}
		if got != want {
			t.Errorf("search %q = %q, want %q", q, got, want)
		}
	}
	web := `SELECT slug FROM posts WHERE ` + db.MatchSQL("search", db.WebQuerySQL(db.FoldArgSQL("$1"))) + ` ORDER BY slug`
	for q, want := range map[string]int{`lamba -masa`: 1, `"güzel bir ışık"`: 1, `"bir güzel"`: 0, `masa or kitap`: 2, `-lamba`: 0} {
		if got := len(find(web, q)); got != want {
			t.Errorf("websearch %q matched %d, want %d", q, got, want)
		}
	}
	or := `SELECT slug FROM posts WHERE ` + db.MatchSQL("search", db.OrQuerySQL(db.FoldArgSQL("$1")))
	if got := len(find(or, "masa | kitap")); got != 2 {
		t.Errorf("to_tsquery OR matched %d, want 2", got)
	}
	prefix := `SELECT slug FROM posts WHERE ` + db.MatchSQL("search", db.PrefixQuerySQL(db.FoldArgSQL("$1"))) + ` ORDER BY slug`
	for q, want := range map[string]int{"lam": 2, "bir ist": 0, "ahşap mas": 1, "istanbul not": 1} {
		if got := len(find(prefix, db.PrefixQueryText(q))); got != want {
			t.Errorf("prefix search %q matched %d, want %d", q, got, want)
		}
	}
	// updates and deletes keep the index
	if _, err := d.Exec(ctx, `UPDATE posts SET title = 'Abajur' WHERE slug = 'lamba'`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(ctx, `DELETE FROM posts WHERE slug = 'masa'`); err != nil {
		t.Fatal(err)
	}
	if got := find(plain, "lamba"); len(got) != 0 {
		t.Errorf("after the update and delete, lamba still finds %v", got)
	}
	if got := find(plain, "abajur"); len(got) != 1 {
		t.Errorf("abajur finds %v", got)
	}
	// stemmed search is PostgreSQL's until 3.5b: matches nothing, ranks 0
	stem := `SELECT count(*) FROM posts WHERE ` + db.MatchSQL("search_stem", db.StemQuerySQL(db.FoldCaseArgSQL("$1")))
	var n int
	if err := d.QueryRow(ctx, stem, "kitap").Scan(&n); err != nil || n != 0 {
		t.Errorf("search_stem: %d, %v", n, err)
	}
	var lower, upper string
	if err := d.QueryRow(ctx, `SELECT lower('ÇAĞRI İSTANBUL'), upper('çağrı')`).Scan(&lower, &upper); err != nil || lower != "çağri istanbul" || upper != "ÇAĞRI" {
		t.Errorf("lower/upper = %q, %q, %v", lower, upper, err)
	}
}

// Stemmed search (search_stem @@ …) through the configured language's Snowball stemmer.
func TestStemmedSearch(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	ins := `INSERT INTO posts (type, status, slug, title, content) VALUES ('post', 'publish', $1, $2, $3)`
	for _, p := range [][3]string{{"kitaplar", "Kitaplarımız", "<p>Okuduklarımız</p>"}, {"running", "Running shoes", ""}, {"masa", "Masa", ""}} {
		if _, err := d.Exec(ctx, ins, p[0], p[1], p[2]); err != nil {
			t.Fatal(err)
		}
	}
	stem := `SELECT slug FROM posts WHERE ` + db.MatchSQL("search_stem", db.StemQuerySQL(db.FoldCaseArgSQL("$1"))) +
		` ORDER BY ` + db.RankSQL("search_stem", db.StemQuerySQL(db.FoldCaseArgSQL("$1"))) + ` DESC`
	count := func(q string) int {
		t.Helper()
		rows, err := d.Query(ctx, stem, q)
		if err != nil {
			t.Fatalf("%v\n%s", err, Translate(stem))
		}
		n := 0
		for rows.Next() {
			n++
		}
		rows.Close()
		return n
	}
	// 'simple' (the default): no stems, as PostgreSQL's NULL search_stem
	if n := count("kitap"); n != 0 {
		t.Errorf("simple: kitap matched %d", n)
	}
	// Turkish: kitaplarımız → kitap
	if rebuilt, err := d.SyncSearchStem(ctx, "turkish"); err != nil || !rebuilt {
		t.Fatalf("SyncSearchStem(turkish) = %v, %v", rebuilt, err)
	}
	if n := count("kitap"); n != 1 {
		t.Errorf("turkish: kitap matched %d, want 1", n)
	}
	if n := count("kitabı"); n == 0 && Stem("kitabı", "turkish") == Stem("kitap", "turkish") {
		t.Errorf("turkish: kitabı matched nothing")
	}
	// new posts get stems from the trigger
	if _, err := d.Exec(ctx, ins, "defter", "Defterler", ""); err != nil {
		t.Fatal(err)
	}
	if n := count("defter"); n != 1 {
		t.Errorf("turkish, new post: defter matched %d", n)
	}
	// English: running → run; the plain search still needs the exact word
	if rebuilt, err := d.SyncSearchStem(ctx, "english"); err != nil || !rebuilt {
		t.Fatalf("SyncSearchStem(english) = %v, %v", rebuilt, err)
	}
	if n := count("run"); n != 1 {
		t.Errorf("english: run matched %d, want 1", n)
	}
	if again, err := d.SyncSearchStem(ctx, "english"); err != nil || again {
		t.Errorf("SyncSearchStem(english) twice rebuilt again: %v, %v", again, err)
	}
	plain := `SELECT count(*) FROM posts WHERE ` + db.MatchSQL("search", db.PlainQuerySQL(db.FoldArgSQL("$1")))
	var n int
	if err := d.QueryRow(ctx, plain, "run").Scan(&n); err != nil || n != 0 {
		t.Errorf("plain search for run = %d, %v; the stem column must not answer it", n, err)
	}
}

// A restore loads posts before search_stem_state: the posts are indexed without stems, then the
// state says "turkish" and SyncSearchStem sees nothing to do. RebuildSearchStem fixes the index (H-22.1).
func TestRebuildSearchStemAfterRestore(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(ctx, `INSERT INTO posts (type, status, slug, title) VALUES ('post', 'publish', 'k', 'Kitaplarımız')`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(ctx, `UPDATE search_stem_state SET cfg = 'turkish'`); err != nil { // as the restore writes it
		t.Fatal(err)
	}
	stem := `SELECT count(*) FROM posts WHERE ` + db.MatchSQL("search_stem", db.StemQuerySQL(db.FoldCaseArgSQL("$1")))
	var n int
	if err := d.QueryRow(ctx, stem, "kitap").Scan(&n); err != nil || n != 0 {
		t.Fatalf("before rebuild: %d, %v", n, err)
	}
	if rebuilt, err := d.SyncSearchStem(ctx, "turkish"); err != nil || rebuilt {
		t.Fatalf("SyncSearchStem = %v, %v", rebuilt, err)
	}
	if err := d.RebuildSearchStem(ctx); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow(ctx, stem, "kitap").Scan(&n); err != nil || n != 1 {
		t.Errorf("after rebuild: %d, %v", n, err)
	}
}
