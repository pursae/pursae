package server

import (
	"path/filepath"

	"wpgo/internal/cli"
)

// registerDBConvertCLI registers `db convert` (db_convert.go).
func registerDBConvertCLI(r *cli.Registry, e *cliEnv) {
	r.Add(cli.Command{
		Path:  "db convert",
		Short: "Copy this site's database to another database (PostgreSQL ⇄ SQLite).",
		Long: `Copies every table of the site's database (DATABASE_URL) into the database --to names, PostgreSQL
or SQLite, in either direction: a small site that grew moves to PostgreSQL, a quiet one to a single
SQLite file. The rows travel in the Backup Manager's format; media, plugins and themes stay where
they are (only the database moves).

The site's database is only read, inside one snapshot: it is never written. The target is created
and migrated by this binary, filled in one transaction (all or nothing) and then compared with the
source table by table; the command fails if a count differs. A target that already holds a site is
refused unless --force, which replaces its contents.

Stop the server (or put it in maintenance mode) while converting: writes made after the snapshot are
not copied. Then point DATABASE_URL at the target and start the server.

SQLite targets: sqlite:///absolute/path/site.db or sqlite://./relative/site.db. A new file is created
with mode 0600 in a 0700 directory; a path inside the uploads or web directory is refused.`,
		Flags: []cli.Flag{
			{Name: "to", Required: true, Usage: "The target DATABASE_URL (postgres://… or sqlite:///…/site.db)."},
			{Name: "force", Bool: true, Usage: "Replace the contents of a target that already holds a site (asks first; --yes skips)."},
		},
		Examples: []string{
			"db convert --to=sqlite:///var/lib/pursae/site.db",
			"db convert --to=postgres://pursae:secret@db.internal:5432/pursae",
			"db convert --to=sqlite://./data/site.db --force --yes",
		},
		Run: func(c *cli.Ctx) error {
			to := c.Flag("to")
			force := c.Bool("force")
			if force {
				if err := c.Confirm("Every row of %s will be replaced by this site's.", redactDBURL(to)); err != nil {
					return err
				}
			}
			pool, err := e.Pool(c.Context)
			if err != nil {
				return err
			}
			cfg := e.Config()
			var served []string
			for _, d := range []string{cfg.UploadsDir, cfg.WebDir, filepath.Join(cfg.UploadsDir, "..", "themes"), filepath.Join(cfg.UploadsDir, "..", "plugins")} {
				if d != "" {
					served = append(served, d)
				}
			}
			counts, err := dbConvert(c.Context, pool, cfg.DatabaseURL, to, served, convertOpts{
				Force: force,
				Log:   func(f string, a ...any) { c.Log(f, a...) },
			})
			if err != nil {
				return cli.Errorf("db convert: %v", err)
			}
			var rows []cli.Row
			bad := 0
			for _, n := range counts {
				ok := "ok"
				if n.Source != n.Target {
					ok, bad = "DIFFERS", bad+1
				}
				rows = append(rows, cli.Row{"Table": n.Table, "Source": n.Source, "Target": n.Target, "Check": ok})
			}
			if err := c.Print(rows, cli.View{Fields: []string{"Table", "Source", "Target", "Check"}, ID: "Table"}); err != nil {
				return err
			}
			if bad > 0 {
				return cli.Errorf("db convert: %d tables have a different row count on the target", bad)
			}
			c.Success("copied %d tables to %s; set DATABASE_URL to it and start the server", len(counts), redactDBURL(to))
			return nil
		},
	})
}
