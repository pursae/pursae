package wp

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
)

func TestInlineDiffUnicodeWhitespace(t *testing.T) {
	for _, space := range []string{" ", "\t", "\u00a0", "\u2003"} {
		left, right := inlineDiff("alpha"+space+"old", "alpha"+space+"new")
		if !strings.Contains(left, "<del>old</del>") || !strings.Contains(right, "<ins>new</ins>") ||
			!strings.Contains(left, "alpha"+space) || !strings.Contains(right, "alpha"+space) {
			t.Errorf("space %q: left=%q right=%q", space, left, right)
		}
	}
}

func TestTextDiffNormalizesLineEndings(t *testing.T) {
	for _, tc := range [][2]string{{"a\rb", "a\nb"}, {"a\r\nb\rc", "a\nb\nc"}, {"\r", "\n"}, {"a\r\nb", "a\nb"}} {
		if got := TextDiff(tc[0], tc[1]); got != "" {
			t.Errorf("equivalent lines %q / %q produced %q", tc[0], tc[1], got)
		}
	}
	if got := TextDiff("a\rold", "a\nnew"); !strings.Contains(got, "old") || !strings.Contains(got, "new") {
		t.Errorf("changed lines missing from %q", got)
	}
}

// A large single-line post with small changes (and one whose differing middle is large) diffs in
// bounded memory: the common ends are trimmed and the LCS table has a size cap.
func TestTextDiffLargeLineBoundedMemory(t *testing.T) {
	var words []string
	for i := 0; i < 20000; i++ {
		words = append(words, fmt.Sprintf("w%d", i))
	}
	line := "<p>" + strings.Join(words, " ") + "</p>"
	edited := strings.Replace(line, "w10000 ", "changed ", 1)
	head := strings.Replace(strings.Replace(line, "w1 ", "first ", 1), "w19998 ", "last ", 1)
	for name, right := range map[string]string{"one word": edited, "both ends": head} {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		out := TextDiff(line, right)
		runtime.ReadMemStats(&after)
		if out == "" {
			t.Fatalf("%s: no diff", name)
		}
		if alloc := after.TotalAlloc - before.TotalAlloc; alloc > 200<<20 {
			t.Errorf("%s: diff allocated %d MB", name, alloc>>20)
		}
	}
	if l, r := inlineDiff("a b c", "a x c"); !strings.Contains(l, "<del>b</del>") || !strings.Contains(r, "<ins>x</ins>") {
		t.Errorf("small inline diff lost its marks: %q %q", l, r)
	}
}
