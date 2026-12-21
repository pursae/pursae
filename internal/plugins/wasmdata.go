package plugins

import (
	"bytes"
	"cmp"
	"math"
	"slices"
)

// mergeGap is the largest run of zero bytes written out to join two data segments.
const mergeGap = 256

// mergeDataSegments joins neighbouring active data segments of a Wasm module. Go's linker starts a
// new segment at every short run of zeros, so a plugin has tens of thousands of them, and wazero
// keeps an object and a separate buffer for each as long as the module is loaded. A module's own
// memory starts out zeroed, so writing the gap as zeros leaves the same memory image.
//
// Anything but plain, non-overlapping segments (passive segments, a data count section, computed
// offsets, overlaps, an imported memory, malformed input) returns the module unchanged; wazero
// reports what is wrong with it.
func mergeDataSegments(wasm []byte) []byte {
	const header = 8
	if len(wasm) < header {
		return wasm
	}
	secStart, bodyStart, bodyEnd := -1, 0, 0
	for i := header; i < len(wasm); {
		id, start := wasm[i], i
		n, next, ok := uleb32(wasm, i+1)
		if !ok || uint64(next)+uint64(n) > uint64(len(wasm)) {
			return wasm
		}
		end := next + int(n)
		switch id {
		case 2: // imports: a memory another module owns need not be zeroed
			if importsMemory(wasm[next:end]) {
				return wasm
			}
		case 11:
			if secStart >= 0 {
				return wasm
			}
			secStart, bodyStart, bodyEnd = start, next, end
		case 12: // data count: memory.init and data.drop may refer to segments by index
			return wasm
		}
		i = end
	}
	if secStart < 0 {
		return wasm
	}

	body := wasm[bodyStart:bodyEnd]
	count, i, ok := uleb32(body, 0)
	if !ok {
		return wasm
	}
	type segment struct {
		off  uint64
		data []byte
	}
	var all []segment
	for range count {
		if i+1 >= len(body) || body[i] != 0 || body[i+1] != 0x41 { // active in memory 0, i32.const
			return wasm
		}
		off, next, ok := sleb32(body, i+2)
		if !ok || off < 0 || next >= len(body) || body[next] != 0x0b { // end
			return wasm
		}
		n, next, ok := uleb32(body, next+1)
		if !ok || uint64(next)+uint64(n) > uint64(len(body)) {
			return wasm
		}
		data := body[next : next+int(n)]
		i = next + int(n)
		if n > 0 {
			all = append(all, segment{uint64(off), data})
		}
	}
	// The linker does not write the segments in address order. Without overlaps the order in which
	// they are copied does not matter.
	slices.SortFunc(all, func(a, b segment) int { return cmp.Compare(a.off, b.off) })
	var segs []segment // merged; data is a fresh buffer
	var end uint64     // memory offset after the last segment
	for _, s := range all {
		if s.off < end {
			return wasm
		}
		if len(segs) > 0 && s.off-end <= mergeGap {
			last := &segs[len(segs)-1]
			last.data = append(append(last.data, make([]byte, s.off-end)...), s.data...)
		} else {
			segs = append(segs, segment{s.off, bytes.Clone(s.data)})
		}
		end = s.off + uint64(len(s.data))
	}
	if i != len(body) || len(segs) == int(count) {
		return wasm
	}

	sec := appendUleb(nil, uint64(len(segs)))
	for _, s := range segs {
		sec = append(sec, 0, 0x41)
		sec = appendSleb(sec, int64(s.off))
		sec = append(sec, 0x0b)
		sec = appendUleb(sec, uint64(len(s.data)))
		sec = append(sec, s.data...)
	}
	if len(sec) > math.MaxInt32 {
		return wasm
	}
	out := make([]byte, 0, secStart+len(sec)+6+len(wasm)-bodyEnd)
	out = append(out, wasm[:secStart]...)
	out = append(out, 11)
	out = appendUleb(out, uint64(len(sec)))
	out = append(out, sec...)
	return append(out, wasm[bodyEnd:]...)
}

// importsMemory reports whether an import section imports anything but functions (or cannot be read).
func importsMemory(sec []byte) bool {
	count, i, ok := uleb32(sec, 0)
	if !ok {
		return true
	}
	for range count {
		for range 2 { // module, name
			n, next, ok := uleb32(sec, i)
			if !ok || uint64(next)+uint64(n) >= uint64(len(sec)) {
				return true
			}
			i = next + int(n)
		}
		if sec[i] != 0 {
			return true
		}
		if _, i, ok = uleb32(sec, i+1); !ok {
			return true
		}
	}
	return false
}

func uleb32(b []byte, i int) (v uint32, next int, ok bool) {
	var r uint64
	for shift := 0; shift < 35; shift += 7 {
		if i >= len(b) {
			return 0, 0, false
		}
		c := b[i]
		i++
		r |= uint64(c&0x7f) << shift
		if c < 0x80 {
			return uint32(r), i, r <= math.MaxUint32
		}
	}
	return 0, 0, false
}

func sleb32(b []byte, i int) (v int32, next int, ok bool) {
	var r int64
	for shift := 0; shift < 35; {
		if i >= len(b) {
			return 0, 0, false
		}
		c := b[i]
		i++
		r |= int64(c&0x7f) << shift
		shift += 7
		if c < 0x80 {
			if c&0x40 != 0 {
				r |= -1 << shift
			}
			return int32(r), i, r >= math.MinInt32 && r <= math.MaxInt32
		}
	}
	return 0, 0, false
}

func appendUleb(b []byte, v uint64) []byte {
	for v >= 0x80 {
		b = append(b, byte(v)|0x80)
		v >>= 7
	}
	return append(b, byte(v))
}

func appendSleb(b []byte, v int64) []byte {
	for {
		c := byte(v & 0x7f)
		v >>= 7
		if (v == 0 && c&0x40 == 0) || (v == -1 && c&0x40 != 0) {
			return append(b, c)
		}
		b = append(b, c|0x80)
	}
}
