package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"path/filepath"

	"wpgo/internal/plugins"

	"github.com/jackc/pgx/v5"
)

// errPluginUploadLost: an uploaded plugin whose package file is gone can only be uploaded again.
var errPluginUploadLost = errors.New("its package is not on this server, and an uploaded plugin cannot be fetched again: upload it again (Plugins › Add Plugin › Upload Plugin). On a host without a lasting disk, install plugins from the Pursae Manager marketplace instead")

// restorePluginPackage puts back <plugins>/<slug>.zip of an installed plugin whose package is missing
// on this disk (#339; see theme_restore.go for themes): a plugin from Pursae Manager is downloaded
// again in the version the plugins row names, and accepted only when it is that plugin and version,
// its signature verifies with the trusted keys, and it is the very package installed (the digest kept
// in plugins.signature). An uploaded plugin cannot be fetched again (errPluginUploadLost). Other rows
// (built-in plugins) are left to the caller.
func (s *Server) restorePluginPackage(ctx context.Context, slug string) error {
	if s.sandbox != nil || s.store == nil || !plugins.ValidSlug(slug) {
		return nil
	}
	var version, source, digest string
	if err := s.store.Pool.QueryRow(ctx, `SELECT version, source, signature FROM plugins WHERE slug = $1`, slug).
		Scan(&version, &source, &digest); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // not installed: the caller reports the missing file
		}
		return err
	}
	switch source {
	case pluginSourceHub:
	case pluginSourceUpload:
		return errPluginUploadLost
	default:
		return nil
	}
	base := s.hubBase()
	if base == "" {
		return fmt.Errorf("its package is not on this server and %w", errHubOff)
	}
	if _, err := s.hubIndexCached(ctx); err != nil { // the Manager's signing keys
		return fmt.Errorf("its package is not on this server and Pursae Manager could not be reached: %w", err)
	}
	it := &hubItem{Slug: slug, DownloadURL: base + "/api/v1/plugins/" + url.PathEscape(slug) + "/download/" + url.PathEscape(version)}
	data, err := s.hubDownload(ctx, it)
	if err != nil {
		return fmt.Errorf("its package is not on this server and could not be fetched again from Pursae Manager: %w", err)
	}
	pkg, err := plugins.LoadPackage(bytes.NewReader(data), int64(len(data)), s.plugins.trusted(), !s.allowUnsignedPlugins())
	if err != nil {
		return fmt.Errorf("the package fetched again from Pursae Manager was refused: %w", err)
	}
	if pkg.Manifest.Slug != slug || pkg.Manifest.Version != version {
		return fmt.Errorf("the package fetched again from Pursae Manager is %s %s, not %s %s", pkg.Manifest.Slug, pkg.Manifest.Version, slug, version)
	}
	if got := fmt.Sprintf("%x", pkg.Digest); digest != "" && got != digest {
		return errors.New("the package fetched again from Pursae Manager is not the one that was installed (its digest differs)")
	}
	if err := writeFileAtomic(filepath.Join(s.plugins.dir, slug+".zip"), data, 0o644); err != nil {
		return err
	}
	slog.Info("plugin package missing on this server was fetched again", "plugin", slug, "version", version)
	return nil
}
