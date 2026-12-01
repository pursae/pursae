// Package lazyre holds package-level regular expressions that compile on first use.
//
// Pursae declares hundreds of package-level regexps. Compiling them all in init cost about 5 MiB of
// heap that stays resident for the life of the process, although a typical site reaches only a few of
// them. MustCompile here has the signature of regexp.MustCompile and the returned *Regexp offers the
// methods of *regexp.Regexp the code uses; the pattern compiles on the first call, once, and is then
// the same shared, goroutine-safe regexp.Regexp as before.
//
// A bad pattern now panics on first use instead of at start-up; TestAllCompile compiles every
// registered pattern, so CI still catches it.
package lazyre

import (
	"regexp"
	"sync"
)

// Regexp is a *regexp.Regexp that compiles when first used.
type Regexp struct {
	expr string
	once sync.Once
	re   *regexp.Regexp
}

var (
	regMu    sync.Mutex
	registry []*Regexp
)

// MustCompile declares a pattern; it panics, on first use, when the pattern is not valid.
func MustCompile(expr string) *Regexp {
	r := &Regexp{expr: expr}
	regMu.Lock()
	registry = append(registry, r)
	regMu.Unlock()
	return r
}

// All returns every pattern declared so far (for the test that compiles them).
func All() []*Regexp {
	regMu.Lock()
	defer regMu.Unlock()
	return append([]*Regexp(nil), registry...)
}

// Regexp returns the compiled expression.
func (r *Regexp) Regexp() *regexp.Regexp {
	r.once.Do(func() { r.re = regexp.MustCompile(r.expr) })
	return r.re
}

// Expr is the source text of the pattern.
func (r *Regexp) Expr() string { return r.expr }

func (r *Regexp) String() string                 { return r.expr }
func (r *Regexp) NumSubexp() int                 { return r.Regexp().NumSubexp() }
func (r *Regexp) SubexpNames() []string          { return r.Regexp().SubexpNames() }
func (r *Regexp) SubexpIndex(name string) int    { return r.Regexp().SubexpIndex(name) }
func (r *Regexp) Match(b []byte) bool            { return r.Regexp().Match(b) }
func (r *Regexp) MatchString(s string) bool      { return r.Regexp().MatchString(s) }
func (r *Regexp) Find(b []byte) []byte           { return r.Regexp().Find(b) }
func (r *Regexp) FindIndex(b []byte) []int       { return r.Regexp().FindIndex(b) }
func (r *Regexp) FindString(s string) string     { return r.Regexp().FindString(s) }
func (r *Regexp) FindStringIndex(s string) []int { return r.Regexp().FindStringIndex(s) }
func (r *Regexp) FindSubmatch(b []byte) [][]byte { return r.Regexp().FindSubmatch(b) }
func (r *Regexp) FindSubmatchIndex(b []byte) []int {
	return r.Regexp().FindSubmatchIndex(b)
}
func (r *Regexp) FindStringSubmatch(s string) []string { return r.Regexp().FindStringSubmatch(s) }
func (r *Regexp) FindStringSubmatchIndex(s string) []int {
	return r.Regexp().FindStringSubmatchIndex(s)
}
func (r *Regexp) FindAll(b []byte, n int) [][]byte { return r.Regexp().FindAll(b, n) }
func (r *Regexp) FindAllIndex(b []byte, n int) [][]int {
	return r.Regexp().FindAllIndex(b, n)
}
func (r *Regexp) FindAllString(s string, n int) []string { return r.Regexp().FindAllString(s, n) }
func (r *Regexp) FindAllStringIndex(s string, n int) [][]int {
	return r.Regexp().FindAllStringIndex(s, n)
}
func (r *Regexp) FindAllSubmatch(b []byte, n int) [][][]byte {
	return r.Regexp().FindAllSubmatch(b, n)
}
func (r *Regexp) FindAllSubmatchIndex(b []byte, n int) [][]int {
	return r.Regexp().FindAllSubmatchIndex(b, n)
}
func (r *Regexp) FindAllStringSubmatch(s string, n int) [][]string {
	return r.Regexp().FindAllStringSubmatch(s, n)
}
func (r *Regexp) FindAllStringSubmatchIndex(s string, n int) [][]int {
	return r.Regexp().FindAllStringSubmatchIndex(s, n)
}
func (r *Regexp) ReplaceAll(src, repl []byte) []byte { return r.Regexp().ReplaceAll(src, repl) }
func (r *Regexp) ReplaceAllFunc(src []byte, repl func([]byte) []byte) []byte {
	return r.Regexp().ReplaceAllFunc(src, repl)
}
func (r *Regexp) ReplaceAllLiteral(src, repl []byte) []byte {
	return r.Regexp().ReplaceAllLiteral(src, repl)
}
func (r *Regexp) ReplaceAllString(src, repl string) string {
	return r.Regexp().ReplaceAllString(src, repl)
}
func (r *Regexp) ReplaceAllLiteralString(src, repl string) string {
	return r.Regexp().ReplaceAllLiteralString(src, repl)
}
func (r *Regexp) ReplaceAllStringFunc(src string, repl func(string) string) string {
	return r.Regexp().ReplaceAllStringFunc(src, repl)
}
func (r *Regexp) Split(s string, n int) []string { return r.Regexp().Split(s, n) }
func (r *Regexp) Expand(dst []byte, template []byte, src []byte, match []int) []byte {
	return r.Regexp().Expand(dst, template, src, match)
}
func (r *Regexp) ExpandString(dst []byte, template string, src string, match []int) []byte {
	return r.Regexp().ExpandString(dst, template, src, match)
}
func (r *Regexp) LiteralPrefix() (prefix string, complete bool) { return r.Regexp().LiteralPrefix() }
