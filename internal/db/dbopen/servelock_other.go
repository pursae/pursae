//go:build !unix && !windows

package dbopen

import "os"

// No file locking on this system (wasm, plan9): no release target, so the check is skipped.
func lockFile(*os.File) error   { return nil }
func unlockFile(*os.File) error { return nil }
