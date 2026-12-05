package main

import (
	"path/filepath"

	"wpgo/internal/config"
)

// launchDataDir is the container's data directory: the parent of the uploads directory, as the
// server derives it (config.DatabaseURLFile, plugins, themes …); /data in the image.
func launchDataDir() string {
	uploads := config.Env("UPLOADS_DIR")
	if uploads == "" {
		uploads = "./data/uploads"
	}
	dir, err := filepath.Abs(filepath.Dir(filepath.Clean(uploads)))
	if err != nil {
		return filepath.Dir(filepath.Clean(uploads))
	}
	return dir
}
