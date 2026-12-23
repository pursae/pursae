package store

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"wpgo/internal/wp"
)

type Term struct {
	ID          int64
	Taxonomy    string
	ParentID    int64
	Slug        string
	Name        string
	Description string
	Count       int
	Meta        map[string]any
	Depth       int // set by HierarchicalTerms
	// TreeCount is Count plus the TreeCount of the term's children (set by HierarchicalTerms). A post
	// in several terms of one branch adds to it more than once, so only test it against zero.
	TreeCount int
}

const termCols = `id, taxonomy, coalesce(parent_id,0), slug, name, description, post_count, meta`

func scanTerm(row pgx.Row) (*Term, error) {
	t := &Term{}
	var meta []byte
	err := row.Scan(&t.ID, &t.Taxonomy, &t.ParentID, &t.Slug, &t.Name, &t.Description, &t.Count, &meta)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	t.Meta = map[string]any{}
	_ = json.Unmarshal(meta, &t.Meta)
	return t, nil
}

func scanTerms(rows pgx.Rows) ([]*Term, error) {
	defer rows.Close()
	var out []*Term
	for rows.Next() {
		t, err := scanTerm(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) GetTerm(ctx context.Context, id int64) (*Term, error) {
	return scanTerm(s.Pool.QueryRow(ctx, `SELECT `+termCols+` FROM terms WHERE id = $1`, id))
}

// TermsByIDs loads several terms in one query; missing ids are absent from the map.
func (s *Store) TermsByIDs(ctx context.Context, ids []int64) (map[int64]*Term, error) {
	out := map[int64]*Term{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.Pool.Query(ctx, `SELECT `+termCols+` FROM terms WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		t, err := scanTerm(rows)
		if err != nil {
			return nil, err
		}
		out[t.ID] = t
	}
	return out, rows.Err()
}

func (s *Store) TermBySlug(ctx context.Context, taxonomy, slug string) (*Term, error) {
	args := []any{taxonomy, slug}
	prefer := slugPrefer(ctx, "term", &args)
	return scanTerm(s.Pool.QueryRow(ctx, `SELECT `+termCols+` FROM terms WHERE taxonomy = $1 AND slug = $2 ORDER BY `+prefer+`id LIMIT 1`, args...))
}

// TermIDsBySlugs resolves several slugs of one taxonomy in a single query (slug → term id), with the
// same per-slug preference as TermBySlug (Golylang: the request language first). Unknown slugs are
// missing from the map.
func (s *Store) TermIDsBySlugs(ctx context.Context, taxonomy string, slugs []string) (map[string]int64, error) {
	out := map[string]int64{}
	if len(slugs) == 0 {
		return out, nil
	}
	args := []any{taxonomy, slugs}
	prefer := slugPrefer(ctx, "term", &args)
	rows, err := s.Pool.Query(ctx, `SELECT slug, id FROM (SELECT slug, id, row_number() OVER (PARTITION BY slug ORDER BY `+prefer+`id) AS rn
		FROM terms WHERE taxonomy = $1 AND slug = ANY($2)) x WHERE rn = 1 ORDER BY slug`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var slug string
		var id int64
		if err := rows.Scan(&slug, &id); err != nil {
			return nil, err
		}
		out[slug] = id
	}
	return out, rows.Err()
}

// TermsBySlugs is TermIDsBySlugs returning the whole terms (slug → term).
func (s *Store) TermsBySlugs(ctx context.Context, taxonomy string, slugs []string) (map[string]*Term, error) {
	out := map[string]*Term{}
	if len(slugs) == 0 {
		return out, nil
	}
	args := []any{taxonomy, slugs}
	prefer := slugPrefer(ctx, "term", &args)
	rows, err := s.Pool.Query(ctx, `SELECT `+termCols+` FROM terms WHERE id IN (SELECT id FROM (
			SELECT id, row_number() OVER (PARTITION BY slug ORDER BY `+prefer+`id) AS rn FROM terms WHERE taxonomy = $1 AND slug = ANY($2)) x
		WHERE rn = 1) ORDER BY slug`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		t, err := scanTerm(rows)
		if err != nil {
			return nil, err
		}
		out[t.Slug] = t
	}
	return out, rows.Err()
}

// NonEmptyTermsSQL selects the ids of the terms of taxonomy $1 that have posts or a descendant that has
// (the non-empty terms and all their ancestors).
const NonEmptyTermsSQL = `WITH RECURSIVE ne(id, parent_id) AS (
		SELECT id, parent_id FROM terms WHERE taxonomy = $1 AND post_count > 0
		UNION SELECT t.id, t.parent_id FROM terms t JOIN ne ON t.id = ne.parent_id)
	SELECT id FROM ne`

// TermHasPostsBelow reports whether a descendant of the term has posts.
func (s *Store) TermHasPostsBelow(ctx context.Context, id int64) (bool, error) {
	var ok bool
	err := s.Pool.QueryRow(ctx, `WITH RECURSIVE d(id) AS (
			SELECT id FROM terms WHERE parent_id = $1
			UNION SELECT t.id FROM terms t JOIN d ON t.parent_id = d.id)
		SELECT EXISTS(SELECT 1 FROM terms x JOIN d ON x.id = d.id WHERE x.post_count > 0)`, id).Scan(&ok)
	return ok, err
}

func (s *Store) TermByName(ctx context.Context, taxonomy, name string) (*Term, error) {
	return scanTerm(s.Pool.QueryRow(ctx, `SELECT `+termCols+` FROM terms WHERE taxonomy = $1 AND lower(name) = lower($2) ORDER BY id LIMIT 1`, taxonomy, name))
}

type TermQuery struct {
	Taxonomy   string
	Taxonomies []string // instead of Taxonomy: terms of any of these
	Search     string
	HideEmpty  bool
	// Hierarchical, with HideEmpty, keeps an empty term that has a non-empty descendant (a parent
	// category whose posts all sit in its subcategories), as WP_Term_Query's hierarchical does.
	Hierarchical bool
	OrderBy      string // "" (the manual order, then name), name, count, slug, id, description, term_order
	Order        string
	Page         int
	PerPage      int
	IDs          []int64
}

func (s *Store) QueryTerms(ctx context.Context, q TermQuery) ([]*Term, int, error) {
	args := []any{q.Taxonomy}
	conds := []string{"taxonomy = $1"}
	if len(q.Taxonomies) > 0 {
		args[0], conds[0] = q.Taxonomies, "taxonomy = ANY($1)"
	}
	if q.Search != "" {
		args = append(args, likeContains(ValidText(q.Search)))
		like := " LIKE " + FoldedArgSQL("$"+strconv.Itoa(len(args)))
		conds = append(conds, "("+FoldedTitleSQL("name")+like+" OR "+FoldedTitleSQL("slug")+like+")")
	}
	if q.HideEmpty && q.Hierarchical {
		conds = append(conds, "id IN ("+NonEmptyTermsSQL+")")
	} else if q.HideEmpty {
		conds = append(conds, "post_count > 0")
	}
	if len(q.IDs) > 0 {
		args = append(args, q.IDs)
		conds = append(conds, "id = ANY($"+strconv.Itoa(len(args))+")")
	}
	where := strings.Join(conds, " AND ") + QueryFilter.cond(ctx, "term", &args)
	var total int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM terms WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	col := "lower(name)"
	manual := q.OrderBy == "" || q.OrderBy == "term_order"
	switch q.OrderBy {
	case "count":
		col = "post_count"
	case "slug":
		col = "slug"
	case "id":
		col = "id"
	case "description":
		col = "description"
	}
	dir := "ASC"
	if strings.EqualFold(q.Order, "desc") {
		dir = "DESC"
	}
	orderBy := col + ` ` + dir + `, id`
	if manual { // terms placed by hand (meta "order", set by imports or earlier versions) first, the rest by name
		orderBy = termOrderExpr + ` ` + dir + ` NULLS LAST, lower(name), id`
	}
	sql := `SELECT ` + termCols + ` FROM terms WHERE ` + where + ` ORDER BY ` + orderBy
	if q.PerPage > 0 {
		page := q.Page
		if page < 1 {
			page = 1
		}
		sql += limitOffset(&args, q.PerPage, page)
	}
	rows, err := s.Pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, 0, err
	}
	terms, err := scanTerms(rows)
	return terms, total, err
}

// HierarchicalTerms returns all terms of a taxonomy in tree order with Depth set (parents before children).
func (s *Store) HierarchicalTerms(ctx context.Context, taxonomy string, hideEmpty bool) ([]*Term, error) {
	all, _, err := s.QueryTerms(ctx, TermQuery{Taxonomy: taxonomy})
	if err != nil {
		return nil, err
	}
	children := map[int64][]*Term{}
	ids := map[int64]bool{}
	for _, t := range all {
		ids[t.ID] = true
	}
	for _, t := range all {
		parent := t.ParentID
		if !ids[parent] {
			parent = 0
		}
		children[parent] = append(children[parent], t)
	}
	seen := map[int64]bool{}
	var order []*Term
	var walk func(parent int64, depth int)
	walk = func(parent int64, depth int) {
		for _, t := range children[parent] {
			if seen[t.ID] {
				continue
			}
			seen[t.ID] = true
			t.Depth = depth
			order = append(order, t)
			walk(t.ID, depth+1)
		}
	}
	walk(0, 0)
	// Terms caught in a parent loop (stored before UpdateTerm broke loops) are never reached from the
	// top: list them at the top level so they stay visible and editable.
	for _, t := range all {
		if !seen[t.ID] {
			children[-1] = []*Term{t}
			walk(-1, 0)
		}
	}
	// Descendants follow their ancestor in order, so a backwards pass sums each branch.
	tree := map[int64]int{}
	for i := len(order) - 1; i >= 0; i-- {
		t := order[i]
		t.TreeCount = tree[t.ID] + t.Count
		if ids[t.ParentID] && t.ParentID != t.ID {
			tree[t.ParentID] += t.TreeCount
		}
	}
	if !hideEmpty {
		return order, nil
	}
	// get_terms( hierarchical, hide_empty ): an empty term stays when a descendant has posts, so
	// the branch below it does not vanish.
	out := make([]*Term, 0, len(order))
	for _, t := range order {
		if t.TreeCount > 0 {
			out = append(out, t)
		}
	}
	return out, nil
}

// InsertTerm creates a term with a unique slug; it fails with ErrTermExists for a duplicate name under the same parent.
var ErrTermExists = errors.New("A term with the name provided already exists with this parent.")

func (s *Store) InsertTerm(ctx context.Context, t *Term) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		// Two posts saved at once with the same new tag must not both create it: the name check,
		// the slug check and the insert run under per-name and per-slug locks (see lockSlug).
		if err := lockSlug(ctx, tx, "term-name", t.Taxonomy, strings.ToLower(t.Name)); err != nil {
			return err
		}
		var exists bool
		args := []any{t.Taxonomy, t.Name, t.ParentID}
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM terms WHERE taxonomy=$1 AND lower(name)=lower($2)
			AND coalesce(parent_id,0)=$3`+QueryFilter.cond(ctx, "term", &args)+`)`, args...).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return ErrTermExists
		}
		slug, err := uniqueTermSlug(ctx, tx, t.Taxonomy, t.Slug, t.Name, 0)
		if err != nil {
			return err
		}
		t.Slug = slug
		meta, _ := json.Marshal(orEmpty(t.Meta))
		return tx.QueryRow(ctx, `INSERT INTO terms(taxonomy, parent_id, slug, name, description, meta)
			VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`, t.Taxonomy, nullable(t.ParentID), t.Slug, t.Name, t.Description, meta).Scan(&t.ID)
	})
}

func (s *Store) UpdateTerm(ctx context.Context, t *Term) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error { return updateTermTx(ctx, tx, t) })
}

func updateTermTx(ctx context.Context, tx pgx.Tx, t *Term) error {
	slug, err := uniqueTermSlug(ctx, tx, t.Taxonomy, t.Slug, t.Name, t.ID)
	if err != nil {
		return err
	}
	t.Slug = slug
	if t.ParentID == t.ID {
		t.ParentID = 0
	}
	if t.ParentID != 0 {
		// wp_check_term_hierarchy_for_loops(): a parent that is the term's own descendant would close a
		// loop (and hide both terms from every tree), so the term goes back to the top level. A parent
		// that does not exist or belongs to another taxonomy is dropped too. The depth bound keeps a
		// loop already in the data from spinning the walk.
		var parentOK, loop bool
		if err := tx.QueryRow(ctx, `WITH RECURSIVE up(id, parent_id, taxonomy, depth) AS (
				SELECT id, parent_id, taxonomy, 0 FROM terms WHERE id = $1
				UNION ALL
				SELECT p.id, p.parent_id, p.taxonomy, up.depth + 1 FROM terms p JOIN up ON p.id = up.parent_id
				WHERE up.depth < 1000)
			SELECT EXISTS(SELECT 1 FROM up WHERE depth = 0 AND taxonomy = $3), EXISTS(SELECT 1 FROM up WHERE id = $2)`,
			t.ParentID, t.ID, t.Taxonomy).Scan(&parentOK, &loop); err != nil {
			return err
		}
		if !parentOK || loop {
			t.ParentID = 0
		}
	}
	meta, _ := json.Marshal(orEmpty(t.Meta))
	_, err = tx.Exec(ctx, `UPDATE terms SET parent_id=$2, slug=$3, name=$4, description=$5, meta=$6 WHERE id=$1`,
		t.ID, nullable(t.ParentID), t.Slug, t.Name, t.Description, meta)
	return err
}

// DeleteTerm removes a term. Posts left without a category get the default one, children move to the parent.
func (s *Store) DeleteTerm(ctx context.Context, t *Term, defaultCategory int64) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var orphaned []int64
		if t.Taxonomy == "category" {
			rows, err := tx.Query(ctx, `SELECT post_id FROM post_terms pt WHERE term_id = $1 AND NOT EXISTS (
				SELECT 1 FROM post_terms o JOIN terms ot ON ot.id = o.term_id
				WHERE o.post_id = pt.post_id AND ot.taxonomy = 'category' AND o.term_id <> $1)`, t.ID)
			if err != nil {
				return err
			}
			for rows.Next() {
				var id int64
				if err := rows.Scan(&id); err != nil {
					rows.Close()
					return err
				}
				orphaned = append(orphaned, id)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE terms SET parent_id = $2 WHERE parent_id = $1`, t.ID, nullable(t.ParentID)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM terms WHERE id = $1`, t.ID); err != nil {
			return err
		}
		for _, pid := range orphaned {
			if _, err := tx.Exec(ctx, `INSERT INTO post_terms(post_id, term_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, pid, defaultCategory); err != nil {
				return err
			}
		}
		if len(orphaned) > 0 {
			_, err := tx.Exec(ctx, `UPDATE terms SET post_count = (SELECT count(*) FROM post_terms pt JOIN posts p ON p.id = pt.post_id
				WHERE pt.term_id = $1 AND p.status = 'publish') WHERE id = $1`, defaultCategory)
			return err
		}
		return nil
	})
}

// uniqueTermSlug is wp_unique_term_slug(). It takes the slug's lock (lockSlug), so q should be the
// transaction that writes the term.
func uniqueTermSlug(ctx context.Context, q DBTX, taxonomy, slug, name string, excludeID int64) (string, error) {
	slug = wp.SanitizeTitle(slug)
	if slug == "" {
		slug = wp.SanitizeTitle(name)
	}
	if slug == "" {
		slug = "term"
	}
	cand := slug
	for i := 2; ; i++ {
		// Same race as uniqueSlug: the -N suffix has to be locked too, not only the base slug.
		if err := lockSlug(ctx, q, "term", taxonomy, cand); err != nil {
			return "", err
		}
		var taken bool
		args := []any{taxonomy, cand, excludeID}
		scope := slugScope(ctx, "term", excludeID, &args)
		if err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM terms WHERE taxonomy=$1 AND slug=$2 AND id<>$3`+scope+`)`,
			args...).Scan(&taken); err != nil {
			return "", err
		}
		if !taken {
			return cand, nil
		}
		cand = slug + "-" + strconv.Itoa(i)
	}
}

// SetPostTerms replaces the post's terms of one taxonomy and recounts the affected terms.
func (s *Store) SetPostTerms(ctx context.Context, postID int64, taxonomy string, termIDs []int64) error {
	before, err := s.postTermIDs(ctx, postID)
	if err != nil {
		return err
	}
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM post_terms WHERE post_id = $1
			AND term_id IN (SELECT id FROM terms WHERE taxonomy = $2)`, postID, taxonomy); err != nil {
			return err
		}
		for i, id := range termIDs {
			if _, err := tx.Exec(ctx, `INSERT INTO post_terms(post_id, term_id, sort_order)
				SELECT $1, id, $3 FROM terms WHERE id = $2 AND taxonomy = $4 ON CONFLICT DO NOTHING`, postID, id, i, taxonomy); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return s.RecountTerms(ctx, append(before, termIDs...))
}

// AddMissingCategory puts posts that have no category (auto-drafts aside) into one and returns how many
// there were: the post postID, or with 0 every post, of the language lang when one is given.
func (s *Store) AddMissingCategory(ctx context.Context, categoryID, postID int64, lang string) (int64, error) {
	q := `INSERT INTO post_terms(post_id, term_id) SELECT p.id, t.id FROM posts p JOIN terms t ON t.id = $1 AND t.taxonomy = 'category'
		WHERE p.type = 'post' AND p.status <> 'auto-draft' AND NOT EXISTS
			(SELECT 1 FROM post_terms pt JOIN terms c ON c.id = pt.term_id WHERE pt.post_id = p.id AND c.taxonomy = 'category')`
	args := []any{categoryID}
	if postID != 0 {
		args = append(args, postID)
		q += ` AND p.id = $` + strconv.Itoa(len(args))
	}
	if lang != "" {
		args = append(args, lang)
		q += ` AND p.id IN (SELECT post_id FROM pll_post_langs WHERE lang = $` + strconv.Itoa(len(args)) + `)`
	}
	tag, err := s.Pool.Exec(ctx, q+` ON CONFLICT DO NOTHING`, args...)
	if err != nil || tag.RowsAffected() == 0 {
		return 0, err
	}
	return tag.RowsAffected(), s.RecountTerms(ctx, []int64{categoryID})
}

func (s *Store) postTermIDs(ctx context.Context, postID int64) ([]int64, error) {
	rows, err := s.Pool.Query(ctx, `SELECT term_id FROM post_terms WHERE post_id = $1`, postID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Store) recountPostTerms(ctx context.Context, postID int64) error {
	ids, err := s.postTermIDs(ctx, postID)
	if err != nil {
		return err
	}
	return s.RecountTerms(ctx, ids)
}

// RecountTerms refreshes the cached published-post count of the given terms (_update_post_term_count()).
func (s *Store) RecountTerms(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := s.Pool.Exec(ctx, `UPDATE terms t SET post_count = (SELECT count(*) FROM post_terms pt
		JOIN posts p ON p.id = pt.post_id WHERE pt.term_id = t.id AND p.status = 'publish')
		WHERE t.id = ANY($1)`, ids)
	return err
}

// TermsForPosts returns each post's terms of a taxonomy, ordered by name; an empty taxonomy
// returns the terms of every taxonomy (cache tags, product duplicates).
func (s *Store) TermsForPosts(ctx context.Context, postIDs []int64, taxonomy string) (map[int64][]*Term, error) {
	out := map[int64][]*Term{}
	if len(postIDs) == 0 {
		return out, nil
	}
	rows, err := s.Pool.Query(ctx, `SELECT pt.post_id, `+prefixed("t", termCols)+` FROM post_terms pt
		JOIN terms t ON t.id = pt.term_id WHERE pt.post_id = ANY($1) AND ($2 = '' OR t.taxonomy = $2)
		ORDER BY pt.post_id, lower(t.name)`, postIDs, taxonomy)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var pid int64
		t := &Term{}
		var meta []byte
		if err := rows.Scan(&pid, &t.ID, &t.Taxonomy, &t.ParentID, &t.Slug, &t.Name, &t.Description, &t.Count, &meta); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(meta, &t.Meta)
		out[pid] = append(out[pid], t)
	}
	return out, rows.Err()
}

// TermIDsByNames resolves comma-separated tag names, creating missing ones (the tag box behaviour).
// Under a QueryFilter (Golylang's language filter) only terms of the request language match; the caller
// gives new terms their language (Server.postTermIDsByNames).
func (s *Store) TermIDsByNames(ctx context.Context, taxonomy string, names []string) ([]int64, error) {
	var ids []int64
	seen := map[int64]bool{}
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n == "" {
			continue
		}
		// The lookup follows QueryFilter (the request language), like InsertTerm's duplicate check: a
		// translated post's tag box resolves names among the terms of its language.
		find := func() (*Term, error) {
			args := []any{taxonomy, n}
			return scanTerm(s.Pool.QueryRow(ctx, `SELECT `+termCols+` FROM terms WHERE taxonomy = $1 AND lower(name) = lower($2)`+
				QueryFilter.cond(ctx, "term", &args)+` ORDER BY id LIMIT 1`, args...))
		}
		t, err := find()
		if errors.Is(err, ErrNotFound) {
			t = &Term{Taxonomy: taxonomy, Name: n}
			// InsertTerm checks and inserts under a per-name lock; a request that created the same
			// term since the lookup above makes it ErrTermExists, and that term is the answer.
			if err = s.InsertTerm(ctx, t); errors.Is(err, ErrTermExists) {
				t, err = find()
			}
		}
		if err != nil {
			return nil, err
		}
		if !seen[t.ID] {
			seen[t.ID] = true
			ids = append(ids, t.ID)
		}
	}
	return ids, nil
}

func orEmpty(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// termOrderExpr is a term's manual position: meta "order" when it is an integer (WooCommerce keeps
// product_cat positions under the same key), NULL otherwise.
const termOrderExpr = `(CASE WHEN meta->>'order' ~ '^-?[0-9]{1,9}$' THEN (meta->>'order')::int END)`

// SetTermOrder stores ids, in that order, as the manual order (meta "order" = 1, 2, …) of the terms
// of taxonomy; ids of other taxonomies are ignored.
func (s *Store) SetTermOrder(ctx context.Context, taxonomy string, ids []int64) error {
	_, err := s.Pool.Exec(ctx, `UPDATE terms t SET meta = coalesce(t.meta, '{}'::jsonb) || jsonb_build_object('order', o.ord)
		FROM unnest($2::bigint[]) WITH ORDINALITY AS o(id, ord) WHERE t.id = o.id AND t.taxonomy = $1`, taxonomy, ids)
	return err
}
