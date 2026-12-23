package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"

	"wpgo/internal/db"
)

// The database half of Backup Manager: schema discovery, the cascade closure of a table set, the
// row export (JSON lines) and the one-transaction restore.

// bmgrColumn is a table column the export carries.
type bmgrColumn struct {
	Name string
	Gen  bool // generated or identity ALWAYS: never written
}

// bmgrFK is a single-column foreign key (composite ones are deferred but not repaired).
type bmgrFK struct {
	Name, Child, Col, Parent, ParentCol string
	Rule                                byte // a no action, r restrict, c cascade, n set null, d set default
	Nullable                            bool
	Composite                           bool
}

// bmgrSchema is the live schema of the public tables.
type bmgrSchema struct {
	Tables  []string
	Columns map[string][]bmgrColumn
	FKs     []bmgrFK
	Serials map[string][]string // table -> columns fed by a sequence
}

func (sc *bmgrSchema) has(t string) bool { _, ok := sc.Columns[t]; return ok }

// columnNames are the columns of t, as the manifest lists them.
func (sc *bmgrSchema) columnNames(t string) []string {
	cols := make([]string, 0, len(sc.Columns[t]))
	for _, c := range sc.Columns[t] {
		cols = append(cols, c.Name)
	}
	return cols
}

// bmgrLoadSchema reads tables, columns, foreign keys and sequence columns.
func bmgrLoadSchema(ctx context.Context, q db.Reader) (*bmgrSchema, error) {
	return bmgrLoadSchemaExcept(ctx, q, bmgrNever)
}

// bmgrLoadSchemaExcept is bmgrLoadSchema leaving out the tables in skip instead of bmgrNever.
func bmgrLoadSchemaExcept(ctx context.Context, q db.Reader, skip map[string]bool) (*bmgrSchema, error) {
	sc := &bmgrSchema{Columns: map[string][]bmgrColumn{}, Serials: map[string][]string{}}
	tables, err := db.Tables(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, t := range tables {
		if !skip[t] {
			sc.Tables = append(sc.Tables, t)
			sc.Columns[t] = nil
		}
	}
	cols, err := db.Columns(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, c := range cols {
		if _, ok := sc.Columns[c.Table]; !ok {
			continue
		}
		sc.Columns[c.Table] = append(sc.Columns[c.Table], bmgrColumn{Name: c.Name, Gen: c.Generated})
		if c.Serial {
			sc.Serials[c.Table] = append(sc.Serials[c.Table], c.Name)
		}
	}
	fks, err := db.ForeignKeys(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, f := range fks {
		sc.FKs = append(sc.FKs, bmgrFK{Name: f.Name, Child: f.Child, Col: f.Col, Parent: f.Parent, ParentCol: f.ParentCol,
			Rule: f.OnDelete, Nullable: f.Nullable, Composite: f.Composite})
	}
	return sc, nil
}

// bmgrClosure adds every table that depends on one of the set through ON DELETE CASCADE, transitively:
// replacing or exporting a parent without them would wipe them or leave them dangling.
func (sc *bmgrSchema) closure(set map[string]bool) map[string]bool {
	out := map[string]bool{}
	for t := range set {
		out[t] = true
	}
	for changed := true; changed; {
		changed = false
		for _, fk := range sc.FKs {
			if fk.Rule == 'c' && out[fk.Parent] && !out[fk.Child] && sc.has(fk.Child) {
				out[fk.Child] = true
				changed = true
			}
		}
	}
	return out
}

func bmgrQ(t string) string { return pgx.Identifier{"public", t}.Sanitize() }

// bmgrTableRef is table as the statements on q name it: schema-qualified on PostgreSQL (a theme
// preview sandbox moves the search path), bare on SQLite, which has one schema.
func bmgrTableRef(q any, t string) string {
	if db.IsSQLite(q) {
		return pgx.Identifier{t}.Sanitize()
	}
	return bmgrQ(t)
}

// bmgrUserFilters are the per-table WHERE clauses that keep only the chosen users' rows. users itself
// is filtered by id, and every table in the set that cascades from users by its user column.
func (sc *bmgrSchema) userFilters(set map[string]bool) map[string]string {
	f := map[string]string{}
	if set["users"] {
		f["users"] = pgx.Identifier{"id"}.Sanitize() + " = ANY($1)"
	}
	for _, fk := range sc.FKs {
		if fk.Parent == "users" && fk.Rule == 'c' && !fk.Composite && set[fk.Child] && set["users"] {
			if f[fk.Child] == "" {
				f[fk.Child] = pgx.Identifier{fk.Col}.Sanitize() + " = ANY($1)"
			}
		}
	}
	return f
}

// bmgrExportTable streams one table as JSON lines into w and returns the row count. where, when
// non-empty, takes arg (the user ids, a part's post types) as $1.
func bmgrExportTable(ctx context.Context, tx pgx.Tx, table, where string, arg any, noSettings []string, w io.Writer) (int64, error) {
	row, err := db.RowJSONSQL(ctx, tx, table, "t")
	if err != nil {
		return 0, err
	}
	q := `SELECT ` + row + ` FROM ` + bmgrTableRef(tx, table) + ` t`
	var args []any
	if where != "" {
		q += ` WHERE ` + where
		args = append(args, arg)
	}
	if table == "settings" {
		if where == "" {
			q += ` WHERE `
		} else {
			q += ` AND `
		}
		args = append(args, noSettings)
		q += fmt.Sprintf(`t.key <> ALL($%d)`, len(args))
	}
	rows, err := tx.Query(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	bw := bufio.NewWriterSize(w, 256<<10)
	var n int64
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return n, err
		}
		if _, err := bw.WriteString(line + "\n"); err != nil {
			return n, err
		}
		n++
	}
	if err := rows.Err(); err != nil {
		return n, err
	}
	return n, bw.Flush()
}

// bmgrRestoreOpts steer a database restore.
type bmgrRestoreOpts struct {
	Tables    map[string]bool // tables to replace (already closed over cascades)
	Columns   map[string][]string
	OldURL    string // the archive site's address ("" = no rewrite)
	NewURL    string
	Me        int64                                 // the administrator running the restore
	Open      func(table string) (io.Reader, error) // the table's JSON lines from the archive; nil when the archive lacks it
	Progress  func(i, n int, table string)
	LogWriter func(string)
	Reseal    *bmgrResealer // re-encrypts sealed secrets from the archive's site secret to this site's (nil: none)
	// AllSettings replaces every option, this site's own (bmgrKeepSettings) included: a conversion
	// moves the same site to another database (db_convert.go).
	AllSettings bool
	// NewSite is a restore on a server without a site: it gets the archive's address (bmgrKeepNewSite).
	NewSite bool
	// Merge are the parts whose posts and terms go into the content tables next to the site's own
	// (backup_content.go); empty when the content tables themselves are in Tables.
	Merge []*bmgrContentMerge
	// Repaired reports the rows of a partial restore that point at something this site does not have:
	// n rows of fk.Child were left out (ON DELETE CASCADE), or lost the link in fk.Col.
	Repaired func(fk bmgrFK, n int64)
	// UsersOnly marks an archive of chosen users (by role or by account): its users are merged into
	// this site's instead of replacing them (bmgrUserMerge).
	UsersOnly bool
}

// keepSettings are the options the restore leaves as they are on this site.
func (o bmgrRestoreOpts) keepSettings() []string {
	if o.NewSite {
		return bmgrKeepNewSite
	}
	return bmgrKeepSettings
}

// bmgrUserMerge is the restore of an archive that holds chosen users only. Replacing the users table
// with it would delete every other account (the administrator running the restore too) and orphan
// their content, so only the archive's accounts are replaced: their rows, and the rows that hang on
// them, are deleted by user id and written again; the other accounts stay. This site's roles stay as
// they are: a role of the archive that this site lacks is added, and role links follow the slug.
type bmgrUserMerge struct {
	ids     []int64
	filters map[string]string // table -> WHERE on $1 (the archive's user ids)
	roleMap map[int64]int64   // archive role id -> this site's role id
	addRole map[int64]bool    // archive roles added to this site
}

// bmgrPrepareUserMerge reads the archive's accounts and roles and refuses an account whose login,
// e-mail or author slug belongs to another account of this site.
func bmgrPrepareUserMerge(ctx context.Context, tx pgx.Tx, sc *bmgrSchema, o bmgrRestoreOpts) (*bmgrUserMerge, error) {
	mg := &bmgrUserMerge{ids: []int64{}, filters: sc.userFilters(o.Tables), roleMap: map[int64]int64{}, addRole: map[int64]bool{}}
	type row struct {
		ID       int64  `json:"id"`
		Login    string `json:"login"`
		Email    string `json:"email"`
		Nicename string `json:"nicename"`
		Slug     string `json:"slug"`
	}
	each := func(t string, f func(row)) error {
		r, err := o.Open(t)
		if err != nil || r == nil {
			return err
		}
		br := bufio.NewReaderSize(r, 1<<20)
		for {
			line, err := bmgrReadLine(br, bmgrMaxJSONLine)
			if line = strings.TrimSpace(line); line != "" {
				var x row
				if jerr := json.Unmarshal([]byte(line), &x); jerr != nil {
					return fmt.Errorf("reading %s: %w", t, jerr)
				}
				f(x)
			}
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return fmt.Errorf("reading %s: %w", t, err)
			}
		}
	}
	var logins, emails, nicenames []string
	if err := each("users", func(x row) {
		mg.ids = append(mg.ids, x.ID)
		logins, emails, nicenames = append(logins, strings.ToLower(x.Login)), append(emails, strings.ToLower(x.Email)), append(nicenames, x.Nicename)
	}); err != nil {
		return nil, err
	}
	var taken string
	err := tx.QueryRow(ctx, `SELECT login FROM users WHERE id <> ALL($1) AND (lower(login) = ANY($2) OR lower(email) = ANY($3) OR nicename = ANY($4)) ORDER BY id LIMIT 1`,
		mg.ids, logins, emails, nicenames).Scan(&taken)
	switch {
	case err == nil:
		return nil, fmt.Errorf("an account of the backup has the login, e-mail or author slug of this site's account %q: rename or remove one of them first", taken)
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, err
	}
	if !o.Tables["roles"] || !sc.has("roles") {
		return mg, nil
	}
	site := map[string]int64{}
	used := map[int64]bool{}
	rows, err := tx.Query(ctx, `SELECT id, slug FROM roles`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var slug string
		if err := rows.Scan(&id, &slug); err != nil {
			rows.Close()
			return nil, err
		}
		site[slug], used[id] = id, true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := each("roles", func(x row) {
		switch id, ok := site[x.Slug]; {
		case ok:
			mg.roleMap[x.ID] = id
		case !used[x.ID]:
			mg.roleMap[x.ID], mg.addRole[x.ID] = x.ID, true
		default:
			if o.LogWriter != nil {
				o.LogWriter("note: the role " + x.Slug + " of the backup is not added: its id is taken on this site, its users are restored without it")
			}
		}
	}); err != nil {
		return nil, err
	}
	return mg, nil
}

// line adapts one archive row of t to the merge; "" drops it.
func (mg *bmgrUserMerge) line(t, line string) string {
	switch t {
	case "roles":
		var x struct {
			ID int64 `json:"id"`
		}
		if json.Unmarshal([]byte(line), &x) != nil || !mg.addRole[x.ID] {
			return ""
		}
	case "user_roles":
		var x map[string]json.RawMessage
		if json.Unmarshal([]byte(line), &x) != nil {
			return ""
		}
		var rid int64
		if json.Unmarshal(x["role_id"], &rid) != nil {
			return ""
		}
		to, ok := mg.roleMap[rid]
		if !ok {
			return ""
		}
		x["role_id"] = json.RawMessage(fmt.Sprint(to))
		b, err := json.Marshal(x)
		if err != nil {
			return ""
		}
		return string(b)
	}
	return line
}

// bmgrMaxJSONLine is the largest database row a restore will buffer. The reader stops at this
// size instead of growing without a bound, so one crafted line cannot exhaust the process.
const bmgrMaxJSONLine = 64 << 20

// bmgrReadLine reads one newline-terminated row, or the last row when the file ends without one.
// A row longer than max is refused before the rest of it is buffered.
func bmgrReadLine(r *bufio.Reader, max int) (string, error) {
	var b []byte
	for {
		frag, err := r.ReadSlice('\n')
		if len(b) > max-len(frag) {
			return "", fmt.Errorf("a row is larger than %d bytes", max)
		}
		b = append(b, frag...)
		if err == nil || errors.Is(err, io.EOF) {
			return string(b), err
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		return string(b), err
	}
}

// bmgrRestoreDB replaces the chosen tables from the archive inside one transaction. Foreign keys are
// made deferrable for its duration (and back afterwards); orphans left by a partial restore are
// repaired by the key's own ON DELETE rule before the constraints are checked.
//
// On SQLite (lite) the same steps take its forms: the foreign key checks are deferred for the
// transaction (defer_foreign_keys), the SET NULL / SET DEFAULT keys a PostgreSQL restore drops keep
// their links through db.Catalog.KeepLinks instead, and the final check reads foreign_key_check.
// Rows are read and written in one JSON form on both (db.RowJSONSQL, db.InsertJSONRows), so an
// archive restores on either database whichever one made it.
func bmgrRestoreDB(ctx context.Context, tx pgx.Tx, sc *bmgrSchema, o bmgrRestoreOpts) error {
	lite := db.CatalogOf(tx)
	tref := func(t string) string { return bmgrTableRef(tx, t) }
	var tables []string
	for t := range o.Tables {
		if sc.has(t) {
			tables = append(tables, t)
		}
	}
	sort.Strings(tables)

	merged := map[string]bool{} // the content tables some rows go into
	if len(o.Merge) > 0 {
		for _, t := range bmgrContentTables {
			merged[t] = true
		}
	}
	var touched []bmgrFK // every FK with a side in the set
	for _, fk := range sc.FKs {
		if o.Tables[fk.Child] || o.Tables[fk.Parent] || merged[fk.Child] {
			touched = append(touched, fk)
		}
	}
	// A key from a table outside the set to a restored one with ON DELETE SET NULL / SET DEFAULT would fire
	// during the DELETE below (PostgreSQL never defers referential actions), wiping every link even though the
	// parent rows come back with the same ids: restoring Users alone would orphan every post's author. Such keys
	// are dropped for the restore and added back afterwards (which validates them); links whose parent is
	// really gone are repaired by the key's own rule first.
	type bridge struct {
		fk  bmgrFK
		def string
	}
	var bridges []bridge
	var relinks []func(context.Context) error // SQLite: the links KeepLinks saved, put back in reverse order
	bridged := map[string]bool{}
	for _, fk := range touched {
		if !o.Tables[fk.Parent] || o.Tables[fk.Child] || (fk.Rule != 'n' && fk.Rule != 'd') || fk.Composite || !sc.has(fk.Child) {
			continue
		}
		if lite != nil {
			restore, err := lite.KeepLinks(ctx, fk.Child, fk.Col, fk.Parent, fk.ParentCol)
			if err != nil {
				return fmt.Errorf("lifting %s: %w", fk.Name, err)
			}
			relinks = append(relinks, restore)
			bridged[fk.Child+"\x00"+fk.Name] = true
			continue
		}
		def, err := db.ConstraintDef(ctx, tx, fk.Child, fk.Name)
		if err != nil {
			return fmt.Errorf("reading %s: %w", fk.Name, err)
		}
		if _, err := tx.Exec(ctx, `ALTER TABLE `+bmgrQ(fk.Child)+` DROP CONSTRAINT `+pgx.Identifier{fk.Name}.Sanitize()); err != nil {
			return fmt.Errorf("lifting %s: %w", fk.Name, err)
		}
		bridges = append(bridges, bridge{fk, def})
		bridged[fk.Child+"\x00"+fk.Name] = true
	}
	for _, fk := range touched {
		if lite != nil {
			break
		}
		if fk.Rule == 'r' || bridged[fk.Child+"\x00"+fk.Name] {
			continue
		}
		if _, err := tx.Exec(ctx, `ALTER TABLE `+bmgrQ(fk.Child)+` ALTER CONSTRAINT `+pgx.Identifier{fk.Name}.Sanitize()+` DEFERRABLE INITIALLY DEFERRED`); err != nil {
			return fmt.Errorf("deferring %s: %w", fk.Name, err)
		}
	}
	if lite != nil {
		if err := lite.DeferForeignKeys(ctx); err != nil {
			return fmt.Errorf("deferring the foreign keys: %w", err)
		}
	}

	var merge *bmgrUserMerge
	if o.UsersOnly && o.Tables["users"] && sc.has("users") && o.Open != nil {
		var err error
		if merge, err = bmgrPrepareUserMerge(ctx, tx, sc, o); err != nil {
			return err
		}
		if o.LogWriter != nil {
			o.LogWriter(fmt.Sprintf("the backup holds %d chosen users: they are added or replaced, the site's other accounts stay", len(merge.ids)))
		}
	}

	// Empty the tables, keeping this site's own options (and, merging chosen users, the other accounts).
	for _, t := range tables {
		if merge != nil && t == "roles" {
			continue
		}
		if merge != nil && merge.filters[t] != "" {
			if _, err := tx.Exec(ctx, `DELETE FROM `+tref(t)+` WHERE `+merge.filters[t], merge.ids); err != nil {
				return fmt.Errorf("clearing %s: %w", t, err)
			}
			continue
		}
		if t == "settings" && !o.AllSettings {
			if _, err := tx.Exec(ctx, `DELETE FROM `+tref(t)+` WHERE key <> ALL($1)`, o.keepSettings()); err != nil {
				return fmt.Errorf("clearing settings: %w", err)
			}
			continue
		}
		if _, err := tx.Exec(ctx, `DELETE FROM `+tref(t)); err != nil {
			return fmt.Errorf("clearing %s: %w", t, err)
		}
	}

	// Migration 0048 made lower(login) and lower(email) unique, but only on a site without accounts that
	// differ by case. An archive of such a site (or of a version before 0048) may hold them: the indexes are
	// lifted for the restore and put back afterwards the way 0048 does, unique when the restored rows allow.
	var liftedCI []string
	if o.Tables["users"] && sc.has("users") {
		var err error
		if liftedCI, err = bmgrLiftUserCIIndexes(ctx, tx); err != nil {
			return err
		}
	}

	rewrite := func(s string) string { return s }
	if o.OldURL != "" && o.NewURL != "" && o.OldURL != o.NewURL {
		oldEsc, newEsc := strings.ReplaceAll(o.OldURL, "/", `\/`), strings.ReplaceAll(o.NewURL, "/", `\/`)
		rewrite = func(s string) string {
			return strings.ReplaceAll(strings.ReplaceAll(s, o.OldURL, o.NewURL), oldEsc, newEsc)
		}
	}
	keep := map[string]bool{}
	if !o.AllSettings {
		for _, k := range o.keepSettings() {
			keep[k] = true
		}
	}
	// An archive made before menu_locations existed (0.1.7 and older) holds each menu's location in a
	// menus.location column: it is collected while the menus are read and becomes menu_locations below.
	legacyLocs := o.Tables["menu_locations"] && contains(o.Columns["menus"], "location")
	var menuLocs []bmgrLegacyMenuLoc
	inArchive := map[string]bool{}

	for i, t := range tables {
		if o.Progress != nil {
			o.Progress(i, len(tables), t)
		}
		if o.Open == nil {
			continue
		}
		r, err := o.Open(t)
		if err != nil {
			return err
		}
		if r == nil {
			continue
		}
		inArchive[t] = true
		cols := bmgrWritableColumns(sc, t, o.Columns[t])
		if len(cols) == 0 {
			continue
		}
		// The keep-list of settings is applied by the same parser that inserts, so a line that Go
		// reads differently from the database (two objects, duplicate or differently cased keys)
		// cannot write one of this site's own options.
		var skipKeys []string
		if t == "settings" && !o.AllSettings {
			skipKeys = o.keepSettings()
		}
		sc2 := bufio.NewReaderSize(r, 1<<20)
		batch := make([]string, 0, 500)
		size := 0
		flush := func() error {
			if len(batch) == 0 {
				return nil
			}
			_, err := db.InsertJSONRows(ctx, tx, t, cols, "["+strings.Join(batch, ",")+"]", skipKeys)
			batch, size = batch[:0], 0
			if err != nil {
				return fmt.Errorf("restoring %s: %w", t, err)
			}
			return nil
		}
		for {
			line, err := bmgrReadLine(sc2, bmgrMaxJSONLine)
			line = strings.TrimSpace(line)
			if line != "" {
				if t == "settings" {
					var k struct {
						Key string `json:"key"`
					}
					if json.Unmarshal([]byte(line), &k) == nil && keep[k.Key] {
						line = ""
					}
				}
				if line != "" && t == "menus" && legacyLocs {
					var m bmgrLegacyMenuLoc
					if json.Unmarshal([]byte(line), &m) == nil && strings.TrimSpace(m.Location) != "" {
						menuLocs = append(menuLocs, m)
					}
				}
				if line != "" && merge != nil {
					line = merge.line(t, line)
				}
				if line != "" {
					batch = append(batch, rewrite(o.Reseal.line(line)))
					size += len(line)
					if len(batch) >= 500 || size > 8<<20 {
						if ferr := flush(); ferr != nil {
							return ferr
						}
					}
				}
			}
			if err == io.EOF {
				break
			}
			if err != nil {
				return fmt.Errorf("reading %s: %w", t, err)
			}
		}
		if err := flush(); err != nil {
			return err
		}
	}

	if legacyLocs && !inArchive["menu_locations"] && len(menuLocs) > 0 {
		if err := bmgrRestoreLegacyMenuLocations(ctx, tx, menuLocs); err != nil {
			return err
		}
	}

	if len(liftedCI) > 0 {
		if err := bmgrRestoreUserCIIndexes(ctx, tx, liftedCI, o.LogWriter); err != nil {
			return err
		}
	}

	// SQLite: the links kept across the restore come back where their parent did (the others stay
	// as the key's rule left them), then the lifted triggers.
	for i := len(relinks) - 1; i >= 0; i-- {
		if err := relinks[i](ctx); err != nil {
			return fmt.Errorf("restoring links: %w", err)
		}
	}
	for _, mg := range o.Merge {
		if err := bmgrMergeContent(ctx, tx, sc, mg, func(row map[string]json.RawMessage) (string, error) {
			b, err := json.Marshal(row)
			return rewrite(o.Reseal.line(string(b))), err
		}); err != nil {
			return err
		}
	}

	// This site's address wins over the archive's.
	if o.Tables["settings"] && o.NewURL != "" {
		// kept rows were never deleted, but a site without them still gets its address.
		for _, k := range []string{"siteurl", "home"} {
			if _, err := tx.Exec(ctx, `INSERT INTO settings(key, value) VALUES ($1, to_jsonb($2::text)) ON CONFLICT (key) DO NOTHING`, k, o.NewURL); err != nil {
				return err
			}
		}
	}

	// Content whose author was not restored goes to the administrator running the restore (chosen users
	// leave that account in place too).
	if (o.Tables["posts"] || merged["posts"]) && (!o.Tables["users"] || merge != nil) && o.Me > 0 {
		if _, err := tx.Exec(ctx, `UPDATE posts SET author_id = $1 WHERE author_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM users u WHERE u.id = posts.author_id)
			AND EXISTS (SELECT 1 FROM users me WHERE me.id = $1)`, o.Me); err != nil {
			return err
		}
	}
	// Orphans of a partial restore follow the key's own ON DELETE rule.
	for _, fk := range touched {
		if fk.Composite || !sc.has(fk.Child) {
			continue
		}
		orphan := ` FROM ` + tref(fk.Child) + ` c WHERE c.` + pgx.Identifier{fk.Col}.Sanitize() + ` IS NOT NULL AND NOT EXISTS (SELECT 1 FROM ` +
			tref(fk.Parent) + ` p WHERE p.` + pgx.Identifier{fk.ParentCol}.Sanitize() + ` = c.` + pgx.Identifier{fk.Col}.Sanitize() + `)`
		switch {
		case fk.Rule == 'n' || (fk.Rule != 'c' && fk.Nullable):
			tag, err := tx.Exec(ctx, `UPDATE `+tref(fk.Child)+` SET `+pgx.Identifier{fk.Col}.Sanitize()+` = NULL WHERE ctid IN (SELECT c.ctid`+orphan+`)`)
			if err != nil {
				return fmt.Errorf("repairing %s.%s: %w", fk.Child, fk.Col, err)
			}
			if n := tag.RowsAffected(); n > 0 && o.Repaired != nil {
				o.Repaired(fk, n)
			}
		case fk.Rule == 'c':
			tag, err := tx.Exec(ctx, `DELETE FROM `+tref(fk.Child)+` WHERE ctid IN (SELECT c.ctid`+orphan+`)`)
			if err != nil {
				return fmt.Errorf("repairing %s.%s: %w", fk.Child, fk.Col, err)
			}
			if n := tag.RowsAffected(); n > 0 && o.Repaired != nil {
				o.Repaired(fk, n)
			}
		}
	}

	// The keys lifted for the restore come back in their original form (validated: orphans were just repaired).
	if len(bridges) > 0 && len(merged) > 0 { // a table with checks still waiting cannot be altered
		if _, err := tx.Exec(ctx, `SET CONSTRAINTS ALL IMMEDIATE`); err != nil {
			return fmt.Errorf("the restored data breaks a relation: %w", err)
		}
	}
	for _, b := range bridges {
		if _, err := tx.Exec(ctx, `ALTER TABLE `+bmgrQ(b.fk.Child)+` ADD CONSTRAINT `+pgx.Identifier{b.fk.Name}.Sanitize()+` `+b.def); err != nil {
			return fmt.Errorf("restoring %s: %w", b.fk.Name, err)
		}
	}

	// The next generated id must clear the restored ones.
	numbered := tables
	for _, t := range bmgrContentTables {
		if merged[t] && !o.Tables[t] {
			numbered = append(numbered, t)
		}
	}
	for _, t := range numbered {
		for _, col := range sc.Serials[t] {
			if err := db.ResetSerial(ctx, tx, t, col); err != nil {
				return fmt.Errorf("resetting the %s.%s sequence: %w", t, col, err)
			}
		}
	}
	// PostgreSQL: media takes its ids from the sequence of posts, which the reset moved to the largest
	// post: the next upload would get the id of a file that exists. SQLite resets the two together.
	if o.Tables["posts"] || o.Tables["media"] || merged["posts"] {
		var top int64
		if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(id), 0) FROM media`).Scan(&top); err != nil {
			return err
		}
		if err := db.RaiseSerial(ctx, tx, "posts", "id", top); err != nil {
			return fmt.Errorf("moving the id sequence of posts and media: %w", err)
		}
	}
	// Sequences no column owns (the translation groups) as well (PostgreSQL; SQLite needs nothing).
	if err := db.ResetStandaloneSequences(ctx, tx); err != nil {
		return err
	}

	if lite != nil {
		// The deferred checks run at COMMIT; asking now names the rows instead.
		bad, err := lite.ForeignKeyViolations(ctx)
		if err != nil {
			return err
		}
		if len(bad) > 0 {
			return fmt.Errorf("the restored data breaks a relation: %s", strings.Join(bad, "; "))
		}
		return nil
	}
	if _, err := tx.Exec(ctx, `SET CONSTRAINTS ALL IMMEDIATE`); err != nil {
		return fmt.Errorf("the restored data breaks a relation: %w", err)
	}
	for _, fk := range touched {
		if fk.Rule == 'r' || bridged[fk.Child+"\x00"+fk.Name] {
			continue
		}
		if _, err := tx.Exec(ctx, `ALTER TABLE `+bmgrQ(fk.Child)+` ALTER CONSTRAINT `+pgx.Identifier{fk.Name}.Sanitize()+` NOT DEFERRABLE`); err != nil {
			return fmt.Errorf("restoring %s: %w", fk.Name, err)
		}
	}
	return nil
}

// bmgrWritableColumns are the columns present in both the archive and the live table, minus generated ones.
// bmgrRebuildSearchStem rebuilds SQLite's stemmed search index after a restore or conversion
// committed: the tables load in name order, so posts were indexed before search_stem_state held the
// language (H-22.1). It runs outside the restore's transaction (it writes in batches of its own).
// PostgreSQL rebuilds its stems from the language setting (store.SyncSearchStem) and needs nothing.
func bmgrRebuildSearchStem(ctx context.Context, pool any) error {
	if r, ok := pool.(interface{ RebuildSearchStem(context.Context) error }); ok {
		return r.RebuildSearchStem(ctx)
	}
	return nil
}

func bmgrWritableColumns(sc *bmgrSchema, table string, archive []string) []string {
	in := map[string]bool{}
	for _, c := range archive {
		in[c] = true
	}
	var out []string
	for _, c := range sc.Columns[table] {
		if !c.Gen && (len(archive) == 0 || in[c.Name]) {
			out = append(out, c.Name)
		}
	}
	return out
}

// bmgrLegacyMenuLoc is a menus row of an archive from before menu_locations: its single location.
type bmgrLegacyMenuLoc struct {
	ID       int64  `json:"id"`
	Location string `json:"location"`
}

// bmgrRestoreLegacyMenuLocations maps the old menus.location column into menu_locations, as migration
// 0038 does: a location claimed by several menus goes to the oldest one.
func bmgrRestoreLegacyMenuLocations(ctx context.Context, tx pgx.Tx, locs []bmgrLegacyMenuLoc) error {
	sort.SliceStable(locs, func(i, j int) bool { return locs[i].ID < locs[j].ID })
	for _, l := range locs {
		if _, err := tx.Exec(ctx, `INSERT INTO menu_locations (location, menu_id) SELECT $1, id FROM menus WHERE id = $2
			ON CONFLICT (location) DO NOTHING`, strings.TrimSpace(l.Location), l.ID); err != nil {
			return fmt.Errorf("restoring the menu locations: %w", err)
		}
	}
	return nil
}

// bmgrIndexRef names an index of the public schema (bare on SQLite).
func bmgrIndexRef(q any, name string) string {
	if db.IsSQLite(q) {
		return pgx.Identifier{name}.Sanitize()
	}
	return pgx.Identifier{"public", name}.Sanitize()
}

// bmgrUserCIColumns are the users columns migration 0048 indexes case-insensitively: the unique index
// and the plain lookup index (0032) a site with case duplicates keeps instead.
var bmgrUserCIColumns = []struct{ Col, Unique, Plain string }{
	{"login", "users_lower_login_key", "users_lower_login"},
	{"email", "users_lower_email_key", "users_lower_email"},
}

// bmgrLiftUserCIIndexes drops the case-insensitive unique indexes of users for a restore (a plain lookup
// index takes their place) and returns the columns bmgrRestoreUserCIIndexes settles afterwards: all of
// them, so a site left non-unique by older data becomes unique again once the restored accounts allow it.
func bmgrLiftUserCIIndexes(ctx context.Context, tx pgx.Tx) ([]string, error) {
	var cols []string
	for _, ci := range bmgrUserCIColumns {
		exists, err := db.RelationExists(ctx, tx, "public."+ci.Unique)
		if err != nil {
			return nil, err
		}
		if exists {
			if _, err := tx.Exec(ctx, `DROP INDEX `+bmgrIndexRef(tx, ci.Unique)); err != nil {
				return nil, fmt.Errorf("lifting %s: %w", ci.Unique, err)
			}
		}
		// The plain lookup index serves the login form while the unique one is gone (and stays when it cannot come back).
		if _, err := tx.Exec(ctx, `CREATE INDEX IF NOT EXISTS `+pgx.Identifier{ci.Plain}.Sanitize()+` ON users (lower(`+pgx.Identifier{ci.Col}.Sanitize()+`))`); err != nil {
			return nil, fmt.Errorf("indexing users.%s: %w", ci.Col, err)
		}
		cols = append(cols, ci.Col)
	}
	return cols, nil
}

// bmgrRestoreUserCIIndexes puts the lifted unique indexes back as migration 0048 does: unique when the
// restored accounts have no case duplicates in that column, otherwise the plain lookup index stays.
func bmgrRestoreUserCIIndexes(ctx context.Context, tx pgx.Tx, cols []string, logf func(string)) error {
	for _, ci := range bmgrUserCIColumns {
		if !contains(cols, ci.Col) {
			continue
		}
		col := pgx.Identifier{ci.Col}.Sanitize()
		var dup bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users GROUP BY lower(`+col+`) HAVING count(*) > 1)`).Scan(&dup); err != nil {
			return err
		}
		if dup {
			if logf != nil {
				logf("note: the backup has accounts whose " + ci.Col + " differs only by case; " + ci.Col + " stays non-unique regardless of case")
			}
			continue
		}
		if _, err := tx.Exec(ctx, `CREATE UNIQUE INDEX `+pgx.Identifier{ci.Unique}.Sanitize()+` ON users (lower(`+col+`))`); err != nil {
			return fmt.Errorf("restoring %s: %w", ci.Unique, err)
		}
		if _, err := tx.Exec(ctx, `DROP INDEX IF EXISTS `+bmgrIndexRef(tx, ci.Plain)); err != nil {
			return err
		}
	}
	return nil
}
