package server

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"wpgo/internal/cli"
)

// `export`: Tools › Export from the command line, like `wp export`.

func registerExportCLI(r *cli.Registry, e *cliEnv) {
	r.Add(cli.Command{
		Path:  "export",
		Short: "Export content to a WordPress eXtended RSS (WXR) file.",
		Long: `Writes the file Tools › Export makes: posts, pages, comments (without spam), custom fields, terms, menus, contact forms,
patterns, templates and the entries of Custom Fields types. Media files are listed with their addresses; the
importing site downloads them. Settings, plugins, themes, products, orders and forum topics are not in it: use
'pursae backup' for a complete copy of a site.

The file is written to the current directory as <site>.WordPress.<date>.xml unless --output or --stdout says
otherwise. An existing file is never replaced without --force.`,
		Flags: []cli.Flag{
			{Name: "post_type", Usage: "Export one post type only: post, page, attachment, or a type of Custom Fields."},
			{Name: "start_date", Usage: "Only items dated on or after this day (YYYY-MM-DD) or month (YYYY-MM)."},
			{Name: "end_date", Usage: "Only items dated on or before this day (YYYY-MM-DD) or month (YYYY-MM)."},
			{Name: "author", Usage: "Only the items of this user (ID, login or e-mail)."},
			{Name: "category", Usage: "Only the posts of this category (ID or slug)."},
			{Name: "post_status", Usage: "Only items with this status.", Values: []string{"publish", "future", "draft", "pending", "private", "trash"}},
			{Name: "skip_comments", Bool: true, Usage: "Leave the comments out."},
			{Name: "output", Usage: "File, or existing directory, to write to."},
			{Name: "stdout", Bool: true, Usage: "Write the file to standard output."},
			{Name: "force", Bool: true, Usage: "Replace an existing file."},
		},
		Examples: []string{
			"export",
			"export --output=/backup/site.xml --force",
			"export --post_type=post --start_date=2026-01 --end_date=2026-06",
			"export --stdout | gzip > site.xml.gz",
		},
		Run: func(c *cli.Ctx) error { return cliExport(c, e) },
	})
}

func cliExport(c *cli.Ctx, e *cliEnv) error {
	ctx := c.Context
	s, err := e.Server(ctx)
	if err != nil {
		return err
	}
	u, err := e.Actor(c)
	if err != nil {
		return err
	}
	x := wxrExport{What: defaultStr(strings.TrimSpace(c.Flag("post_type")), "all"), Comments: !c.Bool("skip_comments")}
	switch {
	case x.What == "all" || x.What == "any":
		x.What = "all"
	case x.What == "post" || x.What == "page" || x.What == "attachment" || x.What == "wp_block" || x.What == "wb_template" || x.What == gontactPostType:
	case slices.Contains(wxrCustomTypes(), x.What):
	default:
		return cli.Errorf("--post_type: '%s' cannot be exported to a WXR file.", x.What)
	}
	x.Status = c.Flag("post_status")
	for flag, dst := range map[string]*string{"start_date": &x.Start, "end_date": &x.End} {
		v := strings.TrimSpace(c.Flag(flag))
		if v == "" {
			continue
		}
		if _, err := time.Parse("2006-01-02", v); err != nil {
			if _, err := time.Parse("2006-01", v); err != nil {
				return cli.Errorf("--%s: '%s' is not a date (YYYY-MM-DD or YYYY-MM).", flag, v)
			}
		}
		*dst = v
	}
	if v := strings.TrimSpace(c.Flag("author")); v != "" {
		a, err := e.User(ctx, v)
		if err != nil {
			return err
		}
		x.Author = a.ID
	}
	if v := strings.TrimSpace(c.Flag("category")); v != "" {
		if id, err := strconv.ParseInt(v, 10, 64); err == nil {
			x.Category = id
		} else if t, err := s.store.TermBySlug(ctx, "category", v); err == nil {
			x.Category = t.ID
		} else {
			return cli.Errorf("--category: there is no category '%s'.", v)
		}
	}
	if (x.Author != 0 || x.Category != 0 || x.Status != "") && x.What == "attachment" {
		return cli.Errorf("--author, --category and --post_status do not apply to media.")
	}
	out := strings.TrimSpace(c.Flag("output"))
	if c.Bool("stdout") && out != "" {
		return cli.Errorf("use --stdout or --output, not both.")
	}
	if !c.Bool("stdout") {
		if out == "" {
			out = s.exportFileName()
		} else if fi, err := os.Stat(out); err == nil && fi.IsDir() {
			out = filepath.Join(out, s.exportFileName())
		}
		if _, err := os.Stat(out); err == nil && !c.Bool("force") {
			return cli.Errorf("%s exists already; add --force to replace it.", out)
		}
	}
	file, err := s.exportWXR(ctx, u, x)
	if err != nil {
		return fmt.Errorf("the site's content could not be read completely, nothing was written: %w", err)
	}
	if c.Bool("stdout") {
		_, err := io.WriteString(c.Stdout(), file)
		return err
	}
	// Drafts, private posts and commenters' addresses are in it: only the user who ran the command reads it.
	if err := os.WriteFile(out, []byte(file), 0o600); err != nil {
		return cli.Errorf("writing the export: %v", err)
	}
	c.Success("Wrote %s (%d items).", out, strings.Count(file, "\n\t<item>"))
	return nil
}
