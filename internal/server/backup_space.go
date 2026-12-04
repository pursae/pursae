package server

import (
	"context"
	"fmt"
	"path/filepath"

	"wpgo/internal/db"
)

// bmgrCheckSpace refuses a backup that cannot fit in the backups directory. The estimate is the size of
// the selected files (mostly already compressed) plus half the selected tables.
func (s *Server) bmgrCheckSpace(ctx context.Context, dir string, sc *bmgrSchema, set map[string]bool, groups []string) error {
	roots := s.bmgrFileRoots()
	var need int64
	for _, g := range groups {
		need += bmgrDirSize(roots[g])
	}
	var tables []string
	for t := range set {
		tables = append(tables, t)
	}
	dbBytes, _ := db.TablesSize(ctx, s.store.Pool, tables)
	need += dbBytes / 2
	free, ok := bmgrFreeBytes(dir)
	if ok && need > free {
		return fmt.Errorf("not enough free disk space for this backup: about %s needed, %s free in %s", bmgrHuman(need), bmgrHuman(free), filepath.Clean(dir))
	}
	return nil
}
