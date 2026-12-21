package plugins

import (
	"context"

	"github.com/tetratelabs/wazero/experimental"
)

// guestMemory is the linear memory of one module instance. Where the platform can (linearmem_unix.go)
// it is an anonymous mapping of the maximum size: the kernel backs only the pages the guest touched,
// growing never copies, and the memory stays out of the Go heap, where the collector would let as
// much garbage pile up on top of it. Elsewhere, or when the mapping fails, it is a Go slice.
//
// wazero calls Free as soon as it notices that an instance is closed, which can be in the middle of
// a call: a host function that runs past the time budget calls wpgo_alloc, wazero closes the instance
// there, and the guest code the host function returns to still runs up to its next termination check.
// Unmapping at that point would crash the process, so Free does nothing and the plugin calls release
// once no call into the instance is running.
type guestMemory struct {
	buf    []byte
	mapped bool
}

// withGuestMemory returns a context that makes InstantiateModule use g.
func withGuestMemory(ctx context.Context, g *guestMemory) context.Context {
	return experimental.WithMemoryAllocator(ctx, experimental.MemoryAllocatorFunc(func(_, limit uint64) experimental.LinearMemory {
		if buf := mapMemory(limit); buf != nil {
			g.buf, g.mapped = buf, true
		}
		return g
	}))
}

// Reallocate implements experimental.LinearMemory.
func (g *guestMemory) Reallocate(size uint64) []byte {
	if n := uint64(len(g.buf)); size > n {
		if g.mapped {
			return nil // beyond the maximum
		}
		g.buf = append(g.buf, make([]byte, size-n)...)
	}
	return g.buf[:size]
}

// Free implements experimental.LinearMemory; see release.
func (g *guestMemory) Free() {}

// release gives the memory back. The instance must be closed and no call into it running.
func (g *guestMemory) release() {
	if g == nil {
		return
	}
	if g.mapped {
		unmapMemory(g.buf)
	}
	g.buf, g.mapped = nil, false
}
