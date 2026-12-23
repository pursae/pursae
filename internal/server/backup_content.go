package server

import (
	"archive/zip"
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"wpgo/internal/db"
)

// The posts and terms of a part. Some parts keep half of their data in the tables of "Posts, pages &
// taxonomy": a product is a post plus a goo_products row, a contact form is only a post. A backup of
// such a part without the content part carries those rows on their own,
//
//	content/<part>/<table>.jsonl
//
// and a restore of the part without the content part merges them (from there, or picked out of the
// full content tables of the archive) instead of replacing the shared tables: the part's posts and
// terms become the archive's, every other post and term of the site stays. They are not filed under
// database/, where a Pursae that does not know them would take them for the whole posts table and
// empty the site's for them.

// bmgrContentTables are the content tables a part's rows are in, parents first.
var bmgrContentTables = []string{"content_types", "taxonomies", "terms", "posts", "post_terms", "post_revisions", "comments"}

// hasContent reports whether posts belong to the part.
func (c *bmgrCategory) hasContent() bool { return len(c.PostTypes) > 0 }

// ownsTaxonomy reports whether a taxonomy belongs to the part. "pa_*" stands for every name with that
// prefix (the taxonomies of the product attributes).
func (c *bmgrCategory) ownsTaxonomy(slug string) bool {
	for _, t := range c.Taxonomies {
		if p, ok := strings.CutSuffix(t, "*"); slug == t || ok && strings.HasPrefix(slug, p) {
			return true
		}
	}
	return false
}

// siteTaxonomies are the taxonomies of this site that belong to the part.
func (c *bmgrCategory) siteTaxonomies(ctx context.Context, q db.Reader) ([]string, error) {
	out := []string{}
	rows, err := q.Query(ctx, `SELECT slug FROM taxonomies ORDER BY slug`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var slug string
		if err := rows.Scan(&slug); err != nil {
			return nil, err
		}
		if c.ownsTaxonomy(slug) {
			out = append(out, slug)
		}
	}
	return out, rows.Err()
}

// bmgrContentFile is the archive entry of one content table of a part.
func bmgrContentFile(part, table string) string { return "content/" + part + "/" + table + ".jsonl" }

// bmgrExportContent writes the posts and terms of part c, with their revisions and comments, and
// returns what it wrote for the manifest.
func (s *Server) bmgrExportContent(ctx context.Context, tx pgx.Tx, j *bmgrJob, sc *bmgrSchema, c *bmgrCategory, zw *zip.Writer, sums map[string]string) ([]bmgrTableInfo, error) {
	taxes, err := c.siteTaxonomies(ctx, tx)
	if err != nil {
		return nil, err
	}
	var out []bmgrTableInfo
	for _, t := range bmgrContentTables {
		var where string
		var arg []string
		switch t {
		case "content_types":
			where, arg = `t.slug = ANY($1)`, c.PostTypes
		case "taxonomies":
			where, arg = `t.slug = ANY($1)`, taxes
		case "terms":
			where, arg = `t.taxonomy = ANY($1)`, taxes
		case "posts":
			where, arg = `t.type = ANY($1)`, c.PostTypes
		default:
			where, arg = `t.post_id IN (SELECT id FROM posts WHERE type = ANY($1))`, c.PostTypes
		}
		name := bmgrContentFile(c.Key, t)
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Now()})
		if err != nil {
			return nil, err
		}
		hw := sha256.New()
		n, err := bmgrExportTable(ctx, tx, t, where, arg, nil, io.MultiWriter(w, hw))
		if err != nil {
			return nil, fmt.Errorf("exporting %s of %s: %w", t, c.Label, err)
		}
		sums[name] = hex.EncodeToString(hw.Sum(nil))
		info := bmgrTableInfo{Name: t, Category: c.Key, Rows: n, Columns: sc.columnNames(t)}
		if t == "posts" {
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM posts WHERE type = $1`, c.PostTypes[0]).Scan(&info.Items); err != nil {
				return nil, err
			}
		}
		out = append(out, info)
		if n > 0 && t != "content_types" && t != "taxonomies" {
			s.bmgrLog(j, "%s of %s: %d rows", t, c.Label, n)
		}
	}
	return out, nil
}

// bmgrContentMerge is the posts and terms of one part in an archive.
type bmgrContentMerge struct {
	Part    *bmgrCategory
	Columns map[string][]string
	Open    func(table string) (io.Reader, error) // the table's JSON lines, of this part or of the whole table; nil when the archive lacks it
}

// contentMerge returns where the archive keeps the posts of part c: in entries of its own, or in the
// content tables of a backup that holds them all. nil: nowhere (a partial backup of 0.8.9 or older).
func (m *bmgrManifest) contentMerge(c *bmgrCategory, open func(name string) (io.Reader, error)) *bmgrContentMerge {
	pick := func(list []bmgrTableInfo, file func(string) string) *bmgrContentMerge {
		mg := &bmgrContentMerge{Part: c, Columns: map[string][]string{}}
		for _, t := range list {
			if t.Category == c.Key || file == nil {
				mg.Columns[t.Name] = t.Columns
			}
		}
		if mg.Columns["posts"] == nil {
			return nil
		}
		mg.Open = func(t string) (io.Reader, error) {
			if mg.Columns[t] == nil {
				return nil, nil
			}
			if file == nil {
				return open("database/" + t + ".jsonl")
			}
			return open(file(t))
		}
		return mg
	}
	if mg := pick(m.Content, func(t string) string { return bmgrContentFile(c.Key, t) }); mg != nil {
		return mg
	}
	return pick(m.Tables, nil)
}

// lacksPosts reports whether the archive has part c without its posts: 0.8.9 and older wrote only the
// tables of a part that was backed up without the content part.
func (m *bmgrManifest) lacksPosts(c *bmgrCategory) bool {
	if !c.hasContent() || m.contentMerge(c, nil) != nil {
		return false
	}
	return slices.ContainsFunc(m.Tables, func(t bmgrTableInfo) bool { return t.Category == c.Key })
}

// rows calls f for every row of table t. Rows are handed over as Go read them and written back from
// that, so a line that Go reads differently from the database cannot slip a row past the part's filter.
func (mg *bmgrContentMerge) rows(t string, f func(row map[string]json.RawMessage) error) error {
	r, err := mg.Open(t)
	if err != nil || r == nil {
		return err
	}
	br := bufio.NewReaderSize(r, 1<<20)
	for {
		line, err := bmgrReadLine(br, bmgrMaxJSONLine)
		last := errors.Is(err, io.EOF)
		if err != nil && !last {
			return fmt.Errorf("reading %s: %w", t, err)
		}
		if line = strings.TrimSpace(line); line != "" {
			var row map[string]json.RawMessage
			if jerr := json.Unmarshal([]byte(line), &row); jerr != nil {
				return fmt.Errorf("reading %s: %w", t, jerr)
			}
			if ferr := f(row); ferr != nil {
				return ferr
			}
		}
		if last {
			return nil
		}
	}
}

func bmgrRowInt(row map[string]json.RawMessage, col string) int64 {
	var n int64
	_ = json.Unmarshal(row[col], &n)
	return n
}

func bmgrRowString(row map[string]json.RawMessage, col string) string {
	var s string
	_ = json.Unmarshal(row[col], &s)
	return s
}

// bmgrColumnValues reads one int64 column.
func bmgrColumnValues(ctx context.Context, tx pgx.Tx, q string, args ...any) ([]int64, error) {
	rows, err := tx.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int64{}
	for rows.Next() {
		var n int64
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// bmgrMergeContent makes the posts and terms of a part those of the archive. The ones both sides have
// are changed in place, so what hangs on them from other parts (translations, builder documents) stays;
// the ones only the site has are deleted, as the part's own tables are replaced. IDs are kept, because
// the part's tables refer to them; when one of them belongs to other content of this site nothing can be
// restored without damage and the restore stops.
func bmgrMergeContent(ctx context.Context, tx pgx.Tx, sc *bmgrSchema, mg *bmgrContentMerge, write func(map[string]json.RawMessage) (string, error)) error {
	c := mg.Part
	var batch []string
	size := 0
	flush := func(t, key string, cols []string) error {
		if len(batch) == 0 {
			return nil
		}
		rows := "[" + strings.Join(batch, ",") + "]"
		batch, size = batch[:0], 0
		var err error
		if key != "" {
			_, err = db.UpsertJSONRows(ctx, tx, t, key, cols, rows)
		} else {
			_, err = db.InsertJSONRows(ctx, tx, t, cols, rows, nil)
		}
		if err != nil {
			return fmt.Errorf("restoring %s of %s: %w", t, c.Label, err)
		}
		return nil
	}
	// load writes the rows of t that keep accepts. A key makes it an upsert; without one the rows get
	// new ids unless withID is set.
	load := func(t, key string, withID bool, keep func(map[string]json.RawMessage) bool) error {
		var cols []string
		for _, col := range bmgrWritableColumns(sc, t, mg.Columns[t]) {
			if col != "id" || withID {
				cols = append(cols, col)
			}
		}
		if len(cols) == 0 {
			return nil
		}
		err := mg.rows(t, func(row map[string]json.RawMessage) error {
			if !keep(row) {
				return nil
			}
			line, err := write(row)
			if err != nil {
				return err
			}
			batch, size = append(batch, line), size+len(line)
			if len(batch) >= 500 || size > 8<<20 {
				return flush(t, key, cols)
			}
			return nil
		})
		if err != nil {
			return err
		}
		return flush(t, key, cols)
	}
	// prune deletes the site's rows of the part that the archive does not have.
	prune := func(t string, site []int64, archive map[int64]bool) error {
		gone := []int64{}
		for _, id := range site {
			if !archive[id] {
				gone = append(gone, id)
			}
		}
		if len(gone) == 0 {
			return nil
		}
		if _, err := tx.Exec(ctx, `DELETE FROM `+bmgrTableRef(tx, t)+` WHERE id = ANY($1)`, gone); err != nil {
			return fmt.Errorf("clearing %s of %s: %w", t, c.Label, err)
		}
		return nil
	}

	// The registrations: only what the site lacks, its own labels stay.
	for _, t := range []string{"content_types", "taxonomies"} {
		have := map[string]bool{}
		rows, err := tx.Query(ctx, `SELECT slug FROM `+bmgrTableRef(tx, t))
		if err != nil {
			return err
		}
		for rows.Next() {
			var slug string
			if err := rows.Scan(&slug); err != nil {
				rows.Close()
				return err
			}
			have[slug] = true
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if err := load(t, "", false, func(row map[string]json.RawMessage) bool {
			slug := bmgrRowString(row, "slug")
			own := t == "content_types" && contains(c.PostTypes, slug) || t == "taxonomies" && c.ownsTaxonomy(slug)
			return own && !have[slug]
		}); err != nil {
			return err
		}
	}

	// Terms.
	taxes, err := c.siteTaxonomies(ctx, tx)
	if err != nil {
		return err
	}
	ownTerm := func(row map[string]json.RawMessage) bool { return c.ownsTaxonomy(bmgrRowString(row, "taxonomy")) }
	termIDs, ids := map[int64]bool{}, []int64{}
	if err := mg.rows("terms", func(row map[string]json.RawMessage) error {
		if ownTerm(row) {
			termIDs[bmgrRowInt(row, "id")], ids = true, append(ids, bmgrRowInt(row, "id"))
		}
		return nil
	}); err != nil {
		return err
	}
	var id int64
	var kind, name string
	switch err := tx.QueryRow(ctx, `SELECT id, taxonomy, name FROM terms WHERE id = ANY($1) AND taxonomy <> ALL($2) ORDER BY id LIMIT 1`, ids, taxes).Scan(&id, &kind, &name); {
	case err == nil:
		return bmgrIDTaken(c, "term", id, kind, name)
	case !errors.Is(err, pgx.ErrNoRows):
		return err
	}
	if len(mg.Columns["terms"]) > 0 {
		site, err := bmgrColumnValues(ctx, tx, `SELECT id FROM terms WHERE taxonomy = ANY($1)`, taxes)
		if err != nil {
			return err
		}
		if err := prune("terms", site, termIDs); err != nil {
			return err
		}
		if err := load("terms", "id", true, ownTerm); err != nil {
			return err
		}
	}

	// Posts.
	ownPost := func(row map[string]json.RawMessage) bool { return contains(c.PostTypes, bmgrRowString(row, "type")) }
	postIDs := map[int64]bool{}
	ids = ids[:0]
	if err := mg.rows("posts", func(row map[string]json.RawMessage) error {
		if ownPost(row) {
			postIDs[bmgrRowInt(row, "id")], ids = true, append(ids, bmgrRowInt(row, "id"))
		}
		return nil
	}); err != nil {
		return err
	}
	// An "Add New" screen that was opened and never saved is nobody's content: the row is taken over.
	switch err := tx.QueryRow(ctx, `SELECT id, type, title FROM posts WHERE id = ANY($1) AND type <> ALL($2) AND status <> 'auto-draft' ORDER BY id LIMIT 1`,
		ids, c.PostTypes).Scan(&id, &kind, &name); {
	case err == nil:
		return bmgrIDTaken(c, "post", id, kind, name)
	case !errors.Is(err, pgx.ErrNoRows):
		return err
	}
	site, err := bmgrColumnValues(ctx, tx, `SELECT id FROM posts WHERE type = ANY($1)`, c.PostTypes)
	if err != nil {
		return err
	}
	if err := prune("posts", site, postIDs); err != nil {
		return err
	}
	if err := load("posts", "id", true, ownPost); err != nil {
		return err
	}

	// What hangs on the posts and is not a table of the part: replaced for these posts only.
	for _, t := range []string{"post_terms", "post_revisions", "comments"} {
		if mg.Columns[t] == nil {
			continue
		}
		if _, err := tx.Exec(ctx, `DELETE FROM `+bmgrTableRef(tx, t)+` WHERE post_id IN (SELECT id FROM posts WHERE type = ANY($1))`, c.PostTypes); err != nil {
			return fmt.Errorf("clearing %s of %s: %w", t, c.Label, err)
		}
	}
	own := func(row map[string]json.RawMessage) bool { return postIDs[bmgrRowInt(row, "post_id")] }
	if err := load("post_terms", "", true, own); err != nil {
		return err
	}
	if err := load("post_revisions", "", false, own); err != nil { // nothing refers to a revision by its id
		return err
	}
	// A comment keeps its id unless a comment on other content of this site has it.
	ids = ids[:0]
	last := int64(0)
	if err := mg.rows("comments", func(row map[string]json.RawMessage) error {
		if own(row) {
			ids = append(ids, bmgrRowInt(row, "id"))
			last = max(last, bmgrRowInt(row, "id"))
		}
		return nil
	}); err != nil {
		return err
	}
	taken, err := bmgrColumnValues(ctx, tx, `SELECT id FROM comments WHERE id = ANY($1) ORDER BY id`, ids)
	if err != nil {
		return err
	}
	renumber := map[int64]int64{}
	if len(taken) > 0 {
		var top int64
		if err := tx.QueryRow(ctx, `SELECT max(id) FROM comments`).Scan(&top); err != nil {
			return err
		}
		last = max(last, top)
		for _, id := range taken {
			last++
			renumber[id] = last
		}
	}
	return load("comments", "", true, func(row map[string]json.RawMessage) bool {
		if !own(row) {
			return false
		}
		for _, col := range []string{"id", "parent_id"} {
			if to, ok := renumber[bmgrRowInt(row, col)]; ok {
				row[col] = json.RawMessage(fmt.Sprint(to))
			}
		}
		return true
	})
}

// bmgrIDTaken is the refusal of a part whose post or term has the id of other content here.
func bmgrIDTaken(c *bmgrCategory, what string, id int64, kind, name string) error {
	return fmt.Errorf("the %s %d of the backup's part %q is another one on this site (%s %q), so the part cannot be restored next to this site's content: restore %q from a full backup together with it, or restore on a site without that content",
		what, id, c.Label, kind, name, bmgrCategoryByKey("content").Label)
}
