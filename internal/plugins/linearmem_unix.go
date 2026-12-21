//go:build unix

package plugins

import (
	"math"
	"syscall"
)

// mapMemory reserves size bytes of zeroed memory, or returns nil.
func mapMemory(size uint64) []byte {
	if size == 0 || size > math.MaxInt32 {
		return nil
	}
	buf, err := syscall.Mmap(-1, 0, int(size), syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
	if err != nil { // for example an address space limit
		return nil
	}
	return buf
}

func unmapMemory(buf []byte) { _ = syscall.Munmap(buf) }
