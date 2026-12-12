package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Theme packages on a server without a lasting disk (#339).
//
// Installed packages live in <data>/themes, but the choice of theme lives in the database. On Vercel
// (only /tmp is writable) or any container whose data directory is not a volume, an instance that
// starts later has the database without the files, so the site fell back to the default theme a few
// minutes after a theme from Pursae Manager was installed.
//
// Every package install therefore records, in the themes row of its slug, where the package came
// from (source: hub, library or upload) and the SHA-256 of the exact zip installed. A package that is
// recorded but missing on this disk is installed again:
//
//   - hub: the same version from the Manager's versioned download (…/download/<version>), accepted only
//     when it has the recorded SHA-256 (themes are not signed: the checksum is what vouches for them).
//     When the Manager no longer has that version, its current listing is installed only when that
//     package's digest is the one recorded at install (or nothing was recorded, as before #339).
//     A different package is refused, the same rule as a plugin restore. The listing's checksum is
//     what the download is checked against.
//   - library: from PURSAE_THEME_LIBRARY_DIR again.
//   - upload: cannot be fetched again; it shows as a theme that could not be loaded (theme_safety.go),
//     with the reason, instead of the site switching themes without a word.
//
// When: the active theme at start-up, before the first request is served (startThemeRestore); the
// active theme again whenever it is found missing (activeThemeMissing wakes themeRestoreLoop, which
// also checks every themeRestoreInterval, so a theme activated or updated on another instance follows);
// every recorded package when Appearance › Themes is opened or a theme is activated
// (restoreThemePackages). A Manager theme older on this disk than its record is updated the same way.
// The stylesheet option is never changed: the site shows the chosen theme again as soon as it is back.
//
// Plugins need no record of their own: the plugins row has the version and the source, and loadPlugin
// fetches a missing Manager package again (restorePluginPackage, plugins.go). Both are on by default
// and cost one small query when nothing is missing.

const (
	themeRestoreInterval = time.Minute     // how often the background loop checks the active theme
	themeRestoreRetry    = 5 * time.Minute // a package that could not be fetched is not asked for again before
	themeRestoreStartup  = 45 * time.Second
	themeRestoreScreen   = time.Minute // Appearance › Themes waits at most this long for missing packages
)

// packageRestoreCtx marks a context in which a missing package is being installed again (no install
// statistics are sent for it).
type packageRestoreCtx struct{}

func withPackageRestore(ctx context.Context) context.Context {
	return context.WithValue(ctx, packageRestoreCtx{}, true)
}

func packageRestoring(ctx context.Context) bool {
	on, _ := ctx.Value(packageRestoreCtx{}).(bool)
	return on
}

// themeRestoreState is the Server's memory of reinstalling missing packages.
type themeRestoreState struct {
	mu     sync.Mutex    // one pass at a time
	kick   chan struct{} // wakes themeRestoreLoop (nil before startThemeRestore)
	failMu sync.Mutex
	failed map[string]time.Time // slug → when fetching it last failed
	warned sync.Map             // slug → logged that the active theme is missing
}

// themeRecord is a themes row with a recorded package source.
type themeRecord struct {
	Slug, Version, Source, SHA256 string
}

// errThemeUploadLost: an uploaded package whose files are gone can only be uploaded again.
var errThemeUploadLost = errors.New("its files are not on this server, and an uploaded theme cannot be fetched again: upload the package again (Appearance › Themes › Add New Theme › Upload Theme). On a host without a lasting disk, install themes from the Pursae Manager library instead")

// recordThemePackage stores where an installed package came from and its SHA-256 in the themes row
// of its slug (the row of an active theme keeps its status). Errors are logged: the install itself
// succeeded.
func (s *Server) recordThemePackage(ctx context.Context, t *Theme, source string, data []byte) {
	if s.sandbox != nil || s.store == nil || t == nil {
		return
	}
	sum := sha256.Sum256(data)
	if _, err := s.store.Pool.Exec(ctx, `INSERT INTO themes (slug, version, source, package_sha256) VALUES ($1, $2, $3, $4)
		ON CONFLICT (slug) DO UPDATE SET version = EXCLUDED.version, source = EXCLUDED.source,
			package_sha256 = EXCLUDED.package_sha256, updated_at = now()`,
		t.Slug, t.Version, source, hex.EncodeToString(sum[:])); err != nil {
		slog.Warn("theme package: recording its source", "theme", t.Slug, "err", err)
	}
}

// themeRecords are the themes rows that name a package source.
func (s *Server) themeRecords(ctx context.Context) (map[string]themeRecord, error) {
	rows, err := s.store.Pool.Query(ctx, `SELECT slug, version, source, package_sha256 FROM themes WHERE source <> ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]themeRecord{}
	for rows.Next() {
		var r themeRecord
		if err := rows.Scan(&r.Slug, &r.Version, &r.Source, &r.SHA256); err != nil {
			return nil, err
		}
		out[r.Slug] = r
	}
	return out, rows.Err()
}

// backfillThemeRecords records the packages on this disk that were installed before their source was
// kept in the database (their .pursae-source file says where they came from; no checksum).
func (s *Server) backfillThemeRecords(ctx context.Context, have map[string]themeRecord) {
	for _, t := range packageThemes() {
		if _, ok := have[t.Slug]; ok || t.Package == nil {
			continue
		}
		source := themePackageSource(t)
		if source == "" {
			continue
		}
		if _, err := s.store.Pool.Exec(ctx, `INSERT INTO themes (slug, version, source) VALUES ($1, $2, $3)
			ON CONFLICT (slug) DO UPDATE SET source = EXCLUDED.source WHERE themes.source = ''`, t.Slug, t.Version, source); err != nil {
			slog.Warn("theme package: recording its source", "theme", t.Slug, "err", err)
			return
		}
		have[t.Slug] = themeRecord{Slug: t.Slug, Version: t.Version, Source: source}
	}
}

// themeNeedsRestore: no package of r.Slug is registered and its folder has no theme.json (a folder
// that is there but failed to load is left to the load-failure notice, not overwritten), or this
// disk has an older version of a Manager theme than the one recorded (updated on another instance).
func (s *Server) themeNeedsRestore(r themeRecord) bool {
	if t := themeBySlug(r.Slug); t != nil {
		return t.Package != nil && r.Source == themeSourceHub && r.SHA256 != "" && semverLess(t.Version, r.Version)
	}
	_, err := os.Stat(filepath.Join(s.themesDir(), r.Slug, "theme.json"))
	return errors.Is(err, os.ErrNotExist)
}

// startThemeRestore records the packages found on disk, installs the active theme again when its
// files are missing (before the first request) and starts themeRestoreLoop.
func (s *Server) startThemeRestore(ctx context.Context) {
	if s.sandbox != nil {
		return
	}
	s.themeRestore.kick = make(chan struct{}, 1)
	if have, err := s.themeRecords(ctx); err == nil {
		s.backfillThemeRecords(ctx, have)
	}
	if active := s.settings.String("stylesheet"); active != "" && s.installedTheme(active) == nil {
		rctx, cancel := context.WithTimeout(ctx, themeRestoreStartup)
		s.restoreThemePackages(rctx, active)
		cancel()
	}
	s.goBackground(s.themeRestoreLoop)
}

// themeRestoreLoop reinstalls the active theme when it is missing, or older than the version recorded
// (updated on another instance): woken by activeThemeMissing, and every themeRestoreInterval.
func (s *Server) themeRestoreLoop(ctx context.Context) {
	t := time.NewTicker(themeRestoreInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.themeRestore.kick:
		}
		active := s.settings.String("stylesheet")
		if active == "" {
			continue
		}
		rctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		s.restoreThemePackages(rctx, active)
		cancel()
	}
}

// activeThemeMissing is called when the active theme is not installed and visitors get the default
// theme: it is logged once, and the restore loop is woken.
func (s *Server) activeThemeMissing(slug string) {
	if slug == "" || slug == defaultTheme || s.sandbox != nil {
		return
	}
	if _, seen := s.themeRestore.warned.LoadOrStore(slug, true); !seen {
		slog.Warn("the active theme is not installed on this server; visitors see the default theme until it is back",
			"theme", slug, "fallback", defaultTheme)
	}
	select {
	case s.themeRestore.kick <- struct{}{}:
	default: // already woken (or no loop: a nil channel is never ready)
	}
}

// restoreThemePackages installs again the recorded packages missing on this disk (only the one of
// slug when slug is not ""), plus the active theme when it is missing without a record but the
// Manager has it. It returns how many were installed. A failure is logged, shown as a theme that
// could not be loaded, and not retried for themeRestoreRetry.
func (s *Server) restoreThemePackages(ctx context.Context, slug string) int {
	if s.sandbox != nil || s.store == nil {
		return 0
	}
	st := &s.themeRestore
	st.mu.Lock()
	defer st.mu.Unlock()
	recs, err := s.themeRecords(ctx)
	if err != nil {
		slog.Warn("theme packages: reading the installed packages", "err", err)
		return 0
	}
	active := s.settings.String("stylesheet")
	if _, ok := recs[active]; !ok && active != "" && themeBySlug(active) == nil && !removedThemes[active] && validSlug(active) {
		// Active but never recorded (installed before #339 on a disk that is gone): the Manager may have it.
		recs[active] = themeRecord{Slug: active, Source: themeSourceHub}
	}
	n := 0
	for _, r := range recs {
		if (slug != "" && r.Slug != slug) || !s.themeNeedsRestore(r) || st.failedRecently(r.Slug) {
			continue
		}
		t, err := s.restoreThemePackage(withPackageRestore(ctx), r)
		if err != nil {
			st.markFailed(r.Slug)
			slog.Warn("theme package missing on this server could not be installed again", "theme", r.Slug, "version", r.Version, "source", r.Source, "err", err)
			recordThemeLoadFailure(s.themesDir(), r.Slug, err)
			continue
		}
		st.forget(r.Slug)
		n++
		slog.Info("theme package missing on this server was installed again", "theme", t.Slug, "version", t.Version, "source", r.Source)
	}
	return n
}

// restoreThemePackage installs one missing package again from its recorded source.
func (s *Server) restoreThemePackage(ctx context.Context, r themeRecord) (*Theme, error) {
	switch r.Source {
	case themeSourceHub:
		return s.restoreHubTheme(ctx, r)
	case themeSourceLibrary:
		if s.themeLibrary == nil {
			return nil, errors.New("its files are not on this server and PURSAE_THEME_LIBRARY_DIR is not set")
		}
		lt := s.libraryTheme(ctx, r.Slug)
		if lt == nil {
			return nil, errors.New("its files are not on this server and the theme library no longer has it")
		}
		return s.installLibraryTheme(ctx, lt)
	default:
		return nil, errThemeUploadLost
	}
}

// restoreHubTheme fetches the recorded version of a Manager theme and checks it against the recorded
// checksum. When the Manager no longer has that version, it installs the current listing only when
// that package's digest is the one recorded (or nothing was recorded).
func (s *Server) restoreHubTheme(ctx context.Context, r themeRecord) (*Theme, error) {
	base := s.hubBase()
	if base == "" {
		return nil, fmt.Errorf("its files are not on this server and %w", errHubOff)
	}
	if r.SHA256 != "" && r.Version != "" {
		it := &hubItem{Slug: r.Slug, SHA256: r.SHA256,
			DownloadURL: base + "/api/v1/themes/" + url.PathEscape(r.Slug) + "/download/" + url.PathEscape(r.Version)}
		data, err := s.hubDownload(ctx, it)
		if err == nil {
			_, m, err := unpackThemeZip(data)
			if err != nil {
				return nil, fmt.Errorf("the package from Pursae Manager is not a valid theme: %w", err)
			}
			if m.Slug != r.Slug || m.Version != r.Version {
				return nil, fmt.Errorf("the package from Pursae Manager (%s %s) is not %s %s", m.Slug, m.Version, r.Slug, r.Version)
			}
			return s.installThemePackageFrom(ctx, data, themeSourceHub)
		}
		if !errors.Is(err, errHubNotFound) {
			return nil, err
		}
	}
	lt, err := s.hubThemeListing(ctx, r.Slug)
	if err != nil {
		return nil, fmt.Errorf("its files are not on this server and Pursae Manager has no listing for it: %w", err)
	}
	// The current listing is another zip. Accept it only when it is the package that was installed
	// (the digest recorded then). An empty record (installed before the checksum was stored) still
	// takes the listing. Plugins refuse a digest mismatch the same way.
	if r.SHA256 != "" && (lt.Item == nil || !strings.EqualFold(lt.Item.SHA256, r.SHA256)) {
		return nil, errors.New("the package from Pursae Manager is not the one that was installed (its digest differs)")
	}
	t, err := s.installLibraryTheme(ctx, lt)
	if err == nil && r.Version != "" && t.Version != r.Version {
		slog.Warn("theme package: Pursae Manager no longer has the installed version; its current version was installed",
			"theme", r.Slug, "recorded", r.Version, "installed", t.Version)
	}
	return t, err
}

func (st *themeRestoreState) failedRecently(slug string) bool {
	st.failMu.Lock()
	defer st.failMu.Unlock()
	at, ok := st.failed[slug]
	return ok && time.Since(at) < themeRestoreRetry
}

func (st *themeRestoreState) markFailed(slug string) {
	st.failMu.Lock()
	defer st.failMu.Unlock()
	if st.failed == nil {
		st.failed = map[string]time.Time{}
	}
	st.failed[slug] = time.Now()
}

func (st *themeRestoreState) forget(slug string) {
	st.failMu.Lock()
	delete(st.failed, slug)
	st.failMu.Unlock()
	st.warned.Delete(slug)
}
