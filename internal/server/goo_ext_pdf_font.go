package server

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf16"

	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/text/unicode/norm"
)

// The PDF writer's second set of fonts. The standard PDF fonts only have the Western European letters:
// "Kadıköy, ₺" needs an embedded one. A document whose text needs it is set in Go Regular and Go Bold
// (Latin with its extensions, Greek, Cyrillic; BSD licence, part of golang.org/x/image), and only the
// letters it uses are embedded. The lira sign is not in that font and is drawn here.

type gooPDFFace struct {
	font   *sfnt.Font
	tables map[string][]byte
	units  float64
	buf    sfnt.Buffer
	mu     sync.Mutex
	gids   map[rune]uint16
	loca   []uint32
	hm     int // numberOfHMetrics
}

var gooPDFFaces = sync.OnceValue(func() [2]*gooPDFFace {
	return [2]*gooPDFFace{gooPDFLoadFace(goregular.TTF), gooPDFLoadFace(gobold.TTF)}
})

// gooPDFLoadFace reads a TrueType font of the program itself: a damaged one is a build error, so it panics.
func gooPDFLoadFace(data []byte) *gooPDFFace {
	f, err := sfnt.Parse(data)
	if err != nil {
		panic("goo pdf font: " + err.Error())
	}
	fc := &gooPDFFace{font: f, tables: map[string][]byte{}, units: float64(f.UnitsPerEm()), gids: map[rune]uint16{}}
	for i := range int(binary.BigEndian.Uint16(data[4:])) {
		e := data[12+16*i:]
		off, n := binary.BigEndian.Uint32(e[8:]), binary.BigEndian.Uint32(e[12:])
		fc.tables[string(e[:4])] = data[off : off+n]
	}
	loca, long := fc.tables["loca"], binary.BigEndian.Uint16(fc.tables["head"][50:]) == 1
	for i := range f.NumGlyphs() + 1 {
		if long {
			fc.loca = append(fc.loca, binary.BigEndian.Uint32(loca[4*i:]))
		} else {
			fc.loca = append(fc.loca, 2*uint32(binary.BigEndian.Uint16(loca[2*i:])))
		}
	}
	fc.hm = int(binary.BigEndian.Uint16(fc.tables["hhea"][34:]))
	return fc
}

// gid is a character's glyph; 0 when the font lacks it.
func (f *gooPDFFace) gid(r rune) uint16 {
	f.mu.Lock()
	defer f.mu.Unlock()
	if g, ok := f.gids[r]; ok {
		return g
	}
	g, err := f.font.GlyphIndex(&f.buf, r)
	if err != nil {
		g = 0
	}
	if len(f.gids) > 4096 {
		clear(f.gids)
	}
	f.gids[r] = uint16(g)
	return uint16(g)
}

// width is a glyph's advance in 1/1000 em.
func (f *gooPDFFace) width(g uint16) float64 {
	i := min(int(g), f.hm-1)
	return float64(binary.BigEndian.Uint16(f.tables["hmtx"][4*i:])) * 1000 / f.units
}

const (
	gooPDFLira      = '₺'
	gooPDFLiraWidth = 600
)

// gooPDFNeedsFont reports whether text has letters or currency signs that the standard fonts lack and the
// embedded one has.
func gooPDFNeedsFont(s string) bool {
	for _, r := range s {
		if r < 0x100 || !unicode.IsLetter(r) && !unicode.Is(unicode.Sc, r) {
			continue
		}
		if _, ok := gooWinAnsiHigh[r]; !ok && (r == gooPDFLira || gooPDFFaces()[0].gid(r) != 0) {
			return true
		}
	}
	return false
}

// gooPDFRun is a piece of text in one font: glyphs of the embedded face, or lira signs.
type gooPDFRun struct {
	glyphs []uint16
	lira   int
}

// runs splits text for the embedded font. used collects the glyphs with their characters.
func (p *gooPDF) runs(s string, bold bool) ([]gooPDFRun, float64) {
	face := gooPDFFaces()[gooPDFBold(bold)]
	var out []gooPDFRun
	w := 0.0
	var put func(r rune, depth int)
	put = func(r rune, depth int) {
		if r == gooPDFLira {
			w += gooPDFLiraWidth
			if n := len(out); n > 0 && out[n-1].lira > 0 {
				out[n-1].lira++
			} else {
				out = append(out, gooPDFRun{lira: 1})
			}
			return
		}
		if r < 0x20 {
			r = ' '
		}
		g := face.gid(r)
		if g == 0 && depth < 2 {
			alt := gooPDFTranslit[r]
			if alt == "" {
				for _, x := range norm.NFD.String(string(r)) {
					if x != r && !unicode.Is(unicode.Mn, x) {
						alt += string(x)
					}
				}
			}
			for _, x := range defaultStr(alt, "?") {
				put(x, depth+1)
			}
			return
		}
		if p.used[gooPDFBold(bold)] == nil {
			p.used[gooPDFBold(bold)] = map[uint16]rune{}
		}
		p.used[gooPDFBold(bold)][g] = r
		w += face.width(g)
		if n := len(out); n > 0 && out[n-1].lira == 0 {
			out[n-1].glyphs = append(out[n-1].glyphs, g)
		} else {
			out = append(out, gooPDFRun{glyphs: []uint16{g}})
		}
	}
	for _, r := range s {
		put(r, 0)
	}
	return out, w
}

func gooPDFBold(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Width is a text's width in points in the document's fonts.
func (p *gooPDF) Width(s string, size float64, bold bool) float64 {
	if !p.embed {
		return gooPDFWidth(s, size, bold)
	}
	_, w := p.runs(s, bold)
	return w * size / 1000
}

// Wrap breaks text into lines of at most maxW points.
func (p *gooPDF) Wrap(s string, size float64, bold bool, maxW float64) []string {
	return gooPDFWrapBy(s, maxW, func(v string) float64 { return p.Width(v, size, bold) })
}

// writeRuns writes the text-showing operators of a text in the embedded fonts.
func (p *gooPDF) writeRuns(b *bytes.Buffer, s string, size float64, bold bool) {
	runs, _ := p.runs(s, bold)
	for _, r := range runs {
		if r.lira > 0 {
			ch := "r"
			if bold {
				ch = "b"
			}
			fmt.Fprintf(b, "/F3 %s Tf (%s) Tj ", gooPDFNum(size), strings.Repeat(ch, r.lira))
			continue
		}
		fmt.Fprintf(b, "/F%d %s Tf <", 1+gooPDFBold(bold), gooPDFNum(size))
		for _, g := range r.glyphs {
			fmt.Fprintf(b, "%04X", g)
		}
		b.WriteString("> Tj ")
	}
}

// subset is the font file with the outlines of the used glyphs only. Glyph numbers stay as they are.
func (f *gooPDFFace) subset(used map[uint16]rune) []byte {
	keep := map[uint16]bool{0: true}
	glyf := f.tables["glyf"]
	var add func(g uint16)
	add = func(g uint16) {
		if int(g)+1 >= len(f.loca) || keep[g] && g != 0 {
			return
		}
		keep[g] = true
		d := glyf[f.loca[g]:f.loca[g+1]]
		if len(d) < 10 || int16(binary.BigEndian.Uint16(d)) >= 0 {
			return
		}
		for i := 10; i+4 <= len(d); { // a composite glyph: keep its parts
			flags := binary.BigEndian.Uint16(d[i:])
			add(binary.BigEndian.Uint16(d[i+2:]))
			i += 6
			if flags&1 != 0 {
				i += 2
			}
			switch {
			case flags&8 != 0:
				i += 2
			case flags&0x40 != 0:
				i += 4
			case flags&0x80 != 0:
				i += 8
			}
			if flags&0x20 == 0 {
				break
			}
		}
	}
	for g := range used {
		add(g)
	}
	var out, loca bytes.Buffer
	for g := range len(f.loca) - 1 {
		_ = binary.Write(&loca, binary.BigEndian, uint32(out.Len()))
		if keep[uint16(g)] {
			out.Write(glyf[f.loca[g]:f.loca[g+1]])
			for out.Len()%4 != 0 {
				out.WriteByte(0)
			}
		}
	}
	_ = binary.Write(&loca, binary.BigEndian, uint32(out.Len()))
	head := slices.Clone(f.tables["head"])
	binary.BigEndian.PutUint32(head[8:], 0)
	binary.BigEndian.PutUint16(head[50:], 1) // long offsets
	tables := map[string][]byte{"head": head, "glyf": out.Bytes(), "loca": loca.Bytes()}
	for _, t := range []string{"cvt ", "fpgm", "hhea", "hmtx", "maxp", "prep"} {
		if d := f.tables[t]; d != nil {
			tables[t] = d
		}
	}
	names := make([]string, 0, len(tables))
	for t := range tables {
		names = append(names, t)
	}
	slices.Sort(names)
	var file, body bytes.Buffer
	file.Write([]byte{0, 1, 0, 0})
	pow, exp := 1, 0
	for pow*2 <= len(names) {
		pow, exp = pow*2, exp+1
	}
	for _, v := range []int{len(names), pow * 16, exp, (len(names) - pow) * 16} {
		_ = binary.Write(&file, binary.BigEndian, uint16(v))
	}
	base := 12 + 16*len(names)
	for _, t := range names {
		d := tables[t]
		var sum uint32
		for i := 0; i < len(d); i += 4 {
			var w [4]byte
			copy(w[:], d[i:])
			sum += binary.BigEndian.Uint32(w[:])
		}
		file.WriteString(t)
		for _, v := range []uint32{sum, uint32(base + body.Len()), uint32(len(d))} {
			_ = binary.Write(&file, binary.BigEndian, v)
		}
		body.Write(d)
		for body.Len()%4 != 0 {
			body.WriteByte(0)
		}
	}
	file.Write(body.Bytes())
	return file.Bytes()
}

func gooPDFStreamObj(out *bytes.Buffer, dict string, data []byte) {
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	_, _ = zw.Write(data)
	_ = zw.Close()
	fmt.Fprintf(out, "<< %s /Filter /FlateDecode /Length %d >>\nstream\n", dict, z.Len())
	out.Write(z.Bytes())
	out.WriteString("\nendstream")
}

func gooPDFToUnicode(codes string, m map[uint16]rune) []byte {
	keys := make([]uint16, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	digits, last := 4, "FFFF"
	if codes == "1" {
		digits, last = 2, "FF"
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "/CIDInit /ProcSet findresource begin 12 dict begin begincmap /CMapName /Pursae def /CMapType 2 def\n1 begincodespacerange <%0*X> <%s> endcodespacerange\n", digits, 0, last)
	for len(keys) > 0 {
		n := min(len(keys), 100)
		fmt.Fprintf(&b, "%d beginbfchar\n", n)
		for _, k := range keys[:n] {
			fmt.Fprintf(&b, "<%0*X> <", digits, k)
			for _, u := range utf16.Encode([]rune{m[k]}) {
				fmt.Fprintf(&b, "%04X", u)
			}
			b.WriteString(">\n")
		}
		b.WriteString("endbfchar\n")
		keys = keys[n:]
	}
	b.WriteString("endcmap CMapName currentdict /CMap defineresource pop end end")
	return b.Bytes()
}

// fontHead is object 3 (regular) or 4 (bold) of a document with embedded fonts.
func (p *gooPDF) fontHead(out *bytes.Buffer, bold, first int) {
	fmt.Fprintf(out, "<< /Type /Font /Subtype /Type0 /BaseFont /%s /Encoding /Identity-H /DescendantFonts [%d 0 R] /ToUnicode %d 0 R >>",
		gooPDFFontName(bold), first+4*bold, first+4*bold+3)
}

func gooPDFFontName(bold int) string { return [2]string{"PURSAE+GoRegular", "PURSAE+GoBold"}[bold] }

func (p *gooPDF) fontObjs(out *bytes.Buffer, first int, obj func(func()) int) {
	for i, f := range gooPDFFaces() {
		used := p.used[i]
		keys := make([]uint16, 0, len(used))
		for g := range used {
			keys = append(keys, g)
		}
		slices.Sort(keys)
		n := first + 4*i
		scale := func(table string, off int) int {
			return int(float64(int16(binary.BigEndian.Uint16(f.tables[table][off:]))) * 1000 / f.units)
		}
		obj(func() {
			fmt.Fprintf(out, "<< /Type /Font /Subtype /CIDFontType2 /BaseFont /%s /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /FontDescriptor %d 0 R /CIDToGIDMap /Identity /DW 556 /W [", gooPDFFontName(i), n+1)
			for _, g := range keys {
				fmt.Fprintf(out, "%d [%s] ", g, gooPDFNum(f.width(g)))
			}
			out.WriteString("] >>")
		})
		obj(func() {
			fmt.Fprintf(out, "<< /Type /FontDescriptor /FontName /%s /Flags 32 /FontBBox [%d %d %d %d] /ItalicAngle 0 /Ascent %d /Descent %d /CapHeight 723 /StemV %d /FontFile2 %d 0 R >>",
				gooPDFFontName(i), scale("head", 36), scale("head", 38), scale("head", 40), scale("head", 42), scale("hhea", 4), scale("hhea", 6), 80+60*i, n+2)
		})
		file := f.subset(used)
		obj(func() { gooPDFStreamObj(out, fmt.Sprintf("/Length1 %d", len(file)), file) })
		obj(func() { gooPDFStreamObj(out, "", gooPDFToUnicode("2", used)) })
	}
	n := first + 8
	obj(func() {
		fmt.Fprintf(out, "<< /Type /Font /Subtype /Type3 /FontBBox [0 0 %d 730] /FontMatrix [0.001 0 0 0.001 0 0] /CharProcs << /lira %d 0 R /lirabold %d 0 R >> /Encoding << /Type /Encoding /Differences [98 /lirabold 114 /lira] >> /FirstChar 98 /LastChar 114 /Widths [%d%s %d] /Resources << >> /ToUnicode %d 0 R >>",
			gooPDFLiraWidth, n+1, n+2, gooPDFLiraWidth, strings.Repeat(" 0", 15), gooPDFLiraWidth, n+3)
	})
	// Each part is filled on its own: their outlines run in different directions and overlap.
	const box = "600 0 0 0 600 730 d1\n"
	obj(func() {
		gooPDFStreamObj(out, "", []byte(box+"190 723 m 278 723 l 278 80 l 400 84 470 160 478 330 c 564 330 l 556 118 440 0 240 0 c 190 0 l h f\n"+
			"70 250 m 420 420 l 420 502 l 70 332 l h f\n70 392 m 420 562 l 420 644 l 70 474 l h f"))
	})
	obj(func() {
		gooPDFStreamObj(out, "", []byte(box+"170 723 m 308 723 l 308 118 l 398 126 440 190 446 330 c 580 330 l 572 112 450 0 230 0 c 170 0 l h f\n"+
			"50 220 m 440 400 l 440 512 l 50 332 l h f\n50 378 m 440 558 l 440 670 l 50 490 l h f"))
	})
	obj(func() {
		gooPDFStreamObj(out, "", gooPDFToUnicode("1", map[uint16]rune{'r': gooPDFLira, 'b': gooPDFLira}))
	})
}
