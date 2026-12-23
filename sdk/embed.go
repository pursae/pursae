// Package sdk carries the source of the plugin SDK inside the pursae binary, so `pursae plugin new`
// can write a plugin that compiles without a copy of the Pursae repository.
package sdk

import (
	"embed"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

//go:embed go/wpgo/*.go go/wpgo/wpgotest/*.go
var files embed.FS

// GoMod is the module file of the written SDK: the import path stays wpgo/sdk/go/wpgo.
const GoMod = "module wpgo\n\ngo 1.27\n"

// Write puts the SDK below dir as the Go module wpgo (without the SDK's own tests).
func Write(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(GoMod), 0o644); err != nil {
		return err
	}
	return fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasSuffix(name, "_test.go") {
			return err
		}
		data, err := files.ReadFile(name)
		if err != nil {
			return err
		}
		to := filepath.Join(dir, filepath.FromSlash(path.Join("sdk", name)))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		return os.WriteFile(to, data, 0o644)
	})
}
