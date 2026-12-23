package server

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"wpgo/internal/cli"
	"wpgo/internal/config"
	"wpgo/internal/i18n"
)

// The folders a site's files are in, for the commands that run next to the server: started without
// PURSAE_UPLOADS_DIR they would work on ./data below the current folder, write media nobody sees or a
// backup without the site's files.

// uploadsDirSetting is the absolute uploads folder of the running server. It describes this
// installation, not the site: a backup does not carry it and a restore keeps it.
const uploadsDirSetting = "server_uploads_dir"

// recordUploadsDir stores this server's uploads folder for the command line.
func (s *Server) recordUploadsDir(ctx context.Context) {
	dir, err := filepath.Abs(s.cfg.UploadsDir)
	if err != nil || !s.settings.Installed() || s.settings.String(uploadsDirSetting) == dir {
		return
	}
	if err := s.settings.Set(ctx, map[string]any{uploadsDirSetting: dir}); err != nil {
		slog.Warn("recording the uploads folder", "err", err)
	}
}

// checkUploadsDir refuses a command that reads or writes the site's files when PURSAE_UPLOADS_DIR is not
// set and the server keeps them in another folder of this machine.
func (e *cliEnv) checkUploadsDir(s *Server) error {
	want := s.settings.String(uploadsDirSetting)
	if want == "" || config.Env("UPLOADS_DIR") != "" {
		return nil
	}
	have, err := filepath.Abs(s.cfg.UploadsDir)
	if err != nil || have == want {
		return nil //nolint:nilerr // no working directory: the command itself reports it
	}
	there, err := os.Stat(want)
	if err != nil || !there.IsDir() { // another machine, or a copy of the database
		return nil //nolint:nilerr // there is no other folder to confuse this one with
	}
	if here, err := os.Stat(have); err == nil && os.SameFile(here, there) {
		return nil
	}
	return cli.Errorf("the server keeps this site's files in %s, but PURSAE_UPLOADS_DIR is not set and this command would use %s.\n"+
		"Run it with the server's environment, for example: PURSAE_UPLOADS_DIR='%s' %s …", want, have, want, e.prog)
}

// FileServer is Server for a command that works on the site's files (checkUploadsDir).
func (e *cliEnv) FileServer(ctx context.Context) (*Server, error) {
	s, err := e.Server(ctx)
	if err != nil {
		return nil, err
	}
	return s, e.checkUploadsDir(s)
}

// missingMedia counts the files of the media library and those that are not in the uploads folder,
// without the ones Pursae CDN removed from the server on purpose.
func (s *Server) missingMedia(ctx context.Context) (missing, total int, err error) {
	rows, err := s.store.Pool.Query(ctx, `SELECT m.file_path FROM media m
		WHERE m.file_path <> '' AND NOT EXISTS (SELECT 1 FROM gocdn_items i WHERE i.media_id = m.id AND i.local_removed)`)
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return 0, 0, err
		}
		if strings.Contains(p, "://") || !filepath.IsLocal(filepath.FromSlash(p)) {
			continue
		}
		total++
		if _, err := os.Stat(filepath.Join(s.cfg.UploadsDir, filepath.FromSlash(p))); errors.Is(err, os.ErrNotExist) {
			missing++
		}
	}
	return missing, total, rows.Err()
}

// missingLanguages are the languages the site and its users have chosen whose pack is not on this
// server: a restored site brings the choice, not the files.
func (s *Server) missingLanguages(ctx context.Context) []string {
	if s.lang == nil {
		return nil
	}
	want := []string{s.siteLocale()}
	if rows, err := s.store.Pool.Query(ctx, `SELECT DISTINCT meta->>'locale' FROM users WHERE meta->>'locale' <> ''`); err == nil {
		for rows.Next() {
			var l string
			if rows.Scan(&l) == nil {
				want = append(want, l)
			}
		}
		rows.Close()
	}
	var out []string
	for _, l := range want {
		if _, ok := i18n.LanguageByLocale(l); ok && !s.lang.IsInstalled(l) && !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	return out
}

// languageRetry is how long the server waits after a failed download of a language pack.
const languageRetry = 6 * time.Hour

// fetchMissingLanguages downloads the packs of missingLanguages in the background.
func (s *Server) fetchMissingLanguages(ctx context.Context) {
	if !s.settings.Installed() || time.Now().Before(s.langRetryAt) {
		return
	}
	missing := s.missingLanguages(ctx)
	s.langRetryAt = time.Now().Add(time.Hour) // the look itself costs a query
	if len(missing) == 0 {
		return
	}
	s.langRetryAt = time.Now().Add(languageRetry)
	safeGo("i18n.missing", func() {
		bg, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		for _, l := range missing {
			if err := s.lang.Install(bg, s.langInstaller(), l, langPluginPacks); err != nil {
				slog.Warn("the language pack of the site is missing and could not be downloaded", "locale", l, "err", err)
				continue
			}
			slog.Info("language pack installed", "locale", l)
			s.purgeAll(bg)
		}
	})
}
