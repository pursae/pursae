package plugins

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"runtime"
	"unsafe"

	"github.com/tetratelabs/wazero/api"
	"golang.org/x/sys/unix"
)

// codeFileSystems are the local, disk-backed file systems the machine code may be mapped from. A
// read error on a mapped page kills the process, so network and FUSE mounts are out; tmpfs would
// only move the code to other memory.
var codeFileSystems = map[int64]bool{
	unix.EXT4_SUPER_MAGIC:      true, // also ext2 and ext3
	unix.XFS_SUPER_MAGIC:       true,
	unix.BTRFS_SUPER_MAGIC:     true,
	unix.F2FS_SUPER_MAGIC:      true,
	unix.OVERLAYFS_SUPER_MAGIC: true,
	0x2fc12fc1:                 true, // ZFS
}

var errNoCodeFile = errors.New("machine code stays in memory")

// fileBackCode replaces the anonymous memory that holds the machine code of mod with a private
// mapping of a file with the same bytes, at the same address. Only pages that run are then resident,
// and the kernel can drop them under pressure. The code stays as wazero made it on any error.
//
// The file is unlinked before anything is written to it and never opened again, so unlike a
// compilation cache it cannot be used to slip in other code. Callers hold the instance lock and no
// call into mod runs.
func fileBackCode(mod api.Module, dir string) error {
	code, err := executableOf(mod)
	if err != nil {
		return err
	}
	defer runtime.KeepAlive(mod) // wazero unmaps the code when the compiled module is collected
	page := uintptr(os.Getpagesize())
	addr := unsafe.Pointer(unsafe.SliceData(code)) //nolint:gosec // G103: the address is only passed to mremap
	if len(code) == 0 || uintptr(addr)%page != 0 {
		return fmt.Errorf("%w: unexpected code address", errNoCodeFile)
	}
	size := (uintptr(len(code)) + page - 1) &^ (page - 1)

	f, err := os.CreateTemp(dir, ".code-*")
	if err != nil {
		return err
	}
	defer f.Close()
	if err := os.Remove(f.Name()); err != nil {
		return err
	}
	fd := int(f.Fd())
	var fs unix.Statfs_t
	if err := unix.Fstatfs(fd, &fs); err != nil {
		return err
	}
	if !codeFileSystems[int64(fs.Type)] { //nolint:unconvert // int32 on some architectures
		return fmt.Errorf("%w: file system %#x", errNoCodeFile, fs.Type)
	}
	if _, err := f.Write(code); err != nil {
		return err
	}
	// Written back, the pages are clean: the kernel can drop them, and does so here.
	if err := f.Sync(); err != nil {
		return err
	}
	_ = unix.Fadvise(fd, 0, 0, unix.FADV_DONTNEED)

	// Mapped elsewhere first: whatever can be refused (a noexec mount, for one) is refused here.
	// mremap then swaps the mapping in one step.
	tmp, err := unix.MmapPtr(fd, 0, nil, size, unix.PROT_READ|unix.PROT_EXEC, unix.MAP_PRIVATE)
	if err != nil {
		return fmt.Errorf("map code file: %w", err)
	}
	if _, err := unix.MremapPtr(tmp, size, addr, size, unix.MREMAP_MAYMOVE|unix.MREMAP_FIXED); err != nil {
		_ = unix.MunmapPtr(tmp, size)
		return fmt.Errorf("replace code mapping: %w", err)
	}
	return nil
}

// executableOf returns the machine code of mod. wazero has no API for it, so this reads the
// unexported ModuleInstance.Engine.parent.executable; a wazero release that renames them makes it
// return an error (and TestCodeIsFileBacked fail), nothing worse.
func executableOf(mod api.Module) ([]byte, error) {
	v := reflect.ValueOf(mod)
	for _, name := range []string{"Engine", "parent", "executables", "executable"} {
		for v.Kind() == reflect.Interface || v.Kind() == reflect.Pointer {
			v = v.Elem()
		}
		if v.Kind() != reflect.Struct {
			return nil, fmt.Errorf("%w: unknown wazero module layout", errNoCodeFile)
		}
		v = v.FieldByName(name)
	}
	if !v.IsValid() || v.Type() != reflect.TypeFor[[]byte]() {
		return nil, fmt.Errorf("%w: unknown wazero module layout", errNoCodeFile)
	}
	return v.Bytes(), nil
}
