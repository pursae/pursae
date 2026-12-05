// Package sqlcorpus collects the SQL statements written in the module's Go source, so tests can
// check every one of them against a database (plan §3 Aşama 2.3, §8.2 rule 2): today PREPARE on
// PostgreSQL, later EXPLAIN on SQLite after translation.
//
// It reads the source with go/ast only (no type checking, no extra dependency). A statement is any
// string a call receives as an argument that starts with an upper-case SQL keyword. The argument is
// evaluated as far as the source allows:
//   - string literals and + concatenations;
//   - constants and variables of the package or of another module package (pkg.Name), and local
//     variables assigned exactly once in the enclosing function;
//   - calls of module functions whose body is a single return statement (db.FoldSQL, store.FoldedTitleSQL,
//     forumPrefixed, …), with their arguments bound;
//   - fmt.Sprintf with %s, %d and %v.
//
// What cannot be evaluated (a column name chosen at run time, a WHERE clause built in a loop) becomes
// the marker Dyn and the statement is reported as Dynamic.
package sqlcorpus

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Dyn marks a part of a statement the collector could not evaluate.
const Dyn = "⟨dyn⟩"

// Query is one SQL statement found in the source.
type Query struct {
	Pos     string // "internal/store/posts.go:123", relative to the module root
	SQL     string // the evaluated text; Dyn where a part is unknown
	Dynamic bool   // SQL contains Dyn
}

// sqlStart is an upper-case SQL keyword followed by white space at the start of a statement. A
// parenthesised start, "(SELECT …", is a subquery fragment spliced into another statement, not one.
var sqlStart = regexp.MustCompile(`^\s*(SELECT|INSERT|UPDATE|DELETE|WITH|CREATE|ALTER|DROP|TRUNCATE|LOCK|SET|SHOW|VACUUM|ANALYZE|COPY|DO|REFRESH|LISTEN|NOTIFY|UNLISTEN|MERGE|VALUES|REINDEX|COMMENT|GRANT|REVOKE|DECLARE|FETCH|RESET|BEGIN|COMMIT|ROLLBACK|SAVEPOINT|RELEASE|EXPLAIN|CALL|DISCARD|CLUSTER)\s`)

// IsSQL reports whether s looks like the start of a SQL statement.
func IsSQL(s string) bool { return sqlStart.MatchString(s) }

// Options narrows Collect.
type Options struct {
	// Skip reports directories (slash paths relative to the root) not to read.
	Skip func(rel string) bool
}

type pkg struct {
	dir   string                   // slash path relative to the root ("" for the root package)
	decls map[string]ast.Expr      // package-level const and var initialisers
	funcs map[string]*ast.FuncDecl // package-level functions (not methods)
	files []*file
}

type file struct {
	rel     string
	ast     *ast.File
	imports map[string]string // local name → module-relative dir; only module packages
}

type collector struct {
	root    string
	module  string
	fset    *token.FileSet
	pkgs    map[string]*pkg // by dir
	queries []Query
}

// Collect reads the non-test Go files under root (a module root) and returns their SQL statements,
// sorted by position.
func Collect(root string, o Options) ([]Query, error) {
	mod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return nil, err
	}
	m := regexp.MustCompile(`(?m)^module\s+(\S+)`).FindSubmatch(mod)
	if m == nil {
		return nil, fmt.Errorf("sqlcorpus: no module line in %s/go.mod", root)
	}
	c := &collector{root: root, module: string(m[1]), fset: token.NewFileSet(), pkgs: map[string]*pkg{}}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel != "." && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules" || d.Name() == "testdata" ||
				(o.Skip != nil && o.Skip(rel))) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(c.fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		dir := filepath.ToSlash(filepath.Dir(rel))
		if dir == "." {
			dir = ""
		}
		p := c.pkgs[dir]
		if p == nil {
			p = &pkg{dir: dir, decls: map[string]ast.Expr{}, funcs: map[string]*ast.FuncDecl{}}
			c.pkgs[dir] = p
		}
		fl := &file{rel: rel, ast: f, imports: map[string]string{}}
		for _, im := range f.Imports {
			ip, _ := strconv.Unquote(im.Path.Value)
			if ip != c.module && !strings.HasPrefix(ip, c.module+"/") {
				continue
			}
			name := ip[strings.LastIndex(ip, "/")+1:]
			if im.Name != nil {
				name = im.Name.Name
			}
			fl.imports[name] = strings.TrimPrefix(strings.TrimPrefix(ip, c.module), "/")
		}
		p.files = append(p.files, fl)
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					p.funcs[d.Name.Name] = d
				}
			case *ast.GenDecl:
				if d.Tok != token.CONST && d.Tok != token.VAR {
					continue
				}
				for _, sp := range d.Specs {
					vs := sp.(*ast.ValueSpec)
					for i, n := range vs.Names {
						if i < len(vs.Values) && len(vs.Values) == len(vs.Names) {
							p.decls[n.Name] = vs.Values[i]
						}
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	var dirs []string
	for d := range c.pkgs {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	for _, d := range dirs {
		for _, f := range c.pkgs[d].files {
			c.scan(c.pkgs[d], f)
		}
	}
	sort.SliceStable(c.queries, func(i, j int) bool { return posLess(c.queries[i].Pos, c.queries[j].Pos) })
	return c.queries, nil
}

func posLess(a, b string) bool {
	fa, la := splitPos(a)
	fb, lb := splitPos(b)
	if fa != fb {
		return fa < fb
	}
	return la < lb
}

func splitPos(p string) (string, int) {
	i := strings.LastIndexByte(p, ':')
	n, _ := strconv.Atoi(p[i+1:])
	return p[:i], n
}

// scope is the evaluation context of one function body: its local single assignments and, for an
// inlined call, its bound parameters.
type scope struct {
	pkg    *pkg
	file   *file
	locals map[string]ast.Expr // name → its only assignment; nil value = assigned several times or a parameter
	params map[string]string   // bound parameters of an inlined call
	outer  *scope
	depth  int
}

func (c *collector) scan(p *pkg, f *file) {
	var walk func(n ast.Node, sc *scope)
	walk = func(n ast.Node, sc *scope) {
		ast.Inspect(n, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncDecl:
				if n.Body != nil {
					walk(n.Body, newScope(p, f, n.Type, n.Body, nil))
				}
				return false
			case *ast.FuncLit:
				walk(n.Body, newScope(p, f, n.Type, n.Body, sc))
				return false
			case *ast.CallExpr:
				if sc == nil {
					return true
				}
				if sel, ok := n.Fun.(*ast.SelectorExpr); ok {
					if x, ok := sel.X.(*ast.Ident); ok && x.Name == "fmt" {
						return true // a format string is not a statement; its result is collected where it is used
					}
				}
				for _, a := range n.Args {
					s, ok := c.eval(a, sc)
					if !IsSQL(s) {
						continue
					}
					if !ok && strings.TrimSpace(s) == Dyn {
						continue
					}
					c.queries = append(c.queries, Query{Pos: fmt.Sprintf("%s:%d", f.rel, c.fset.Position(a.Pos()).Line), SQL: s, Dynamic: !ok})
				}
			}
			return true
		})
	}
	for _, d := range f.ast.Decls {
		walk(d, nil)
	}
}

// newScope indexes the assignments of a function body (not of nested function literals).
func newScope(p *pkg, f *file, typ *ast.FuncType, body *ast.BlockStmt, outer *scope) *scope {
	sc := &scope{pkg: p, file: f, locals: map[string]ast.Expr{}, outer: outer}
	if outer != nil {
		sc.depth = outer.depth
	}
	if typ.Params != nil {
		for _, fl := range typ.Params.List {
			for _, n := range fl.Names {
				sc.locals[n.Name] = nil
			}
		}
	}
	if typ.Results != nil {
		for _, fl := range typ.Results.List {
			for _, n := range fl.Names {
				sc.locals[n.Name] = nil
			}
		}
	}
	set := func(name string, v ast.Expr) {
		if name == "_" {
			return
		}
		if _, seen := sc.locals[name]; seen {
			sc.locals[name] = nil
			return
		}
		sc.locals[name] = v
	}
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.AssignStmt:
			for i, l := range n.Lhs {
				id, ok := l.(*ast.Ident)
				if !ok {
					continue
				}
				if n.Tok == token.ASSIGN || n.Tok == token.DEFINE {
					if len(n.Lhs) == len(n.Rhs) {
						set(id.Name, n.Rhs[i])
					} else {
						set(id.Name, nil)
						sc.locals[id.Name] = nil
					}
				} else { // +=, etc.
					set(id.Name, nil)
					sc.locals[id.Name] = nil
				}
			}
		case *ast.ValueSpec:
			for i, id := range n.Names {
				if len(n.Values) == len(n.Names) {
					set(id.Name, n.Values[i])
				} else {
					set(id.Name, nil)
					sc.locals[id.Name] = nil
				}
			}
		case *ast.RangeStmt:
			for _, e := range []ast.Expr{n.Key, n.Value} {
				if id, ok := e.(*ast.Ident); ok {
					set(id.Name, nil)
					sc.locals[id.Name] = nil
				}
			}
		case *ast.IncDecStmt:
			if id, ok := n.X.(*ast.Ident); ok {
				set(id.Name, nil)
				sc.locals[id.Name] = nil
			}
		}
		return true
	})
	return sc
}

const maxDepth = 12

// eval returns the string value of e and whether it is complete (no Dyn inside).
func (c *collector) eval(e ast.Expr, sc *scope) (string, bool) {
	switch e := e.(type) {
	case *ast.BasicLit:
		switch e.Kind {
		case token.STRING, token.CHAR:
			s, err := strconv.Unquote(e.Value)
			if err != nil {
				return Dyn, false
			}
			return s, true
		case token.INT, token.FLOAT:
			return e.Value, true
		}
	case *ast.ParenExpr:
		return c.eval(e.X, sc)
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return Dyn, false
		}
		a, okA := c.eval(e.X, sc)
		b, okB := c.eval(e.Y, sc)
		return a + b, okA && okB
	case *ast.Ident:
		return c.ident(e.Name, sc)
	case *ast.SelectorExpr:
		if x, ok := e.X.(*ast.Ident); ok && sc != nil {
			if dir, ok := sc.file.imports[x.Name]; ok {
				if _, local := lookupLocal(x.Name, sc); !local {
					if p := c.pkgs[dir]; p != nil {
						if v, ok := p.decls[e.Sel.Name]; ok && sc.depth < maxDepth {
							return c.eval(v, c.pkgScope(p, sc.depth+1))
						}
					}
				}
			}
		}
	case *ast.CallExpr:
		return c.call(e, sc)
	}
	return Dyn, false
}

// lookupLocal finds name among the bound parameters and locals of sc and its outer scopes.
func lookupLocal(name string, sc *scope) (ast.Expr, bool) {
	for s := sc; s != nil; s = s.outer {
		if s.params != nil {
			if _, ok := s.params[name]; ok {
				return nil, true
			}
		}
		if v, ok := s.locals[name]; ok {
			return v, true
		}
	}
	return nil, false
}

func (c *collector) ident(name string, sc *scope) (string, bool) {
	if sc == nil {
		return Dyn, false
	}
	for s := sc; s != nil; s = s.outer {
		if s.params != nil {
			if v, ok := s.params[name]; ok {
				return v, !strings.Contains(v, Dyn)
			}
		}
		if v, ok := s.locals[name]; ok {
			if v == nil || sc.depth >= maxDepth {
				return Dyn, false
			}
			inner := *s
			inner.depth = sc.depth + 1
			return c.eval(v, &inner)
		}
	}
	if v, ok := sc.pkg.decls[name]; ok && sc.depth < maxDepth {
		return c.eval(v, c.pkgScope(sc.pkg, sc.depth+1))
	}
	return Dyn, false
}

// pkgScope evaluates package-level initialisers: no locals; imports of the declaring file are not
// known per declaration, so the package's first file that imports a name is used.
func (c *collector) pkgScope(p *pkg, depth int) *scope {
	merged := &file{imports: map[string]string{}}
	for _, f := range p.files {
		for k, v := range f.imports {
			if _, ok := merged.imports[k]; !ok {
				merged.imports[k] = v
			}
		}
	}
	return &scope{pkg: p, file: merged, locals: map[string]ast.Expr{}, depth: depth}
}

func (c *collector) call(e *ast.CallExpr, sc *scope) (string, bool) {
	if sc == nil || sc.depth >= maxDepth {
		return Dyn, false
	}
	var fd *ast.FuncDecl
	var fp *pkg
	switch fn := e.Fun.(type) {
	case *ast.Ident:
		if _, local := lookupLocal(fn.Name, sc); !local {
			fd, fp = sc.pkg.funcs[fn.Name], sc.pkg
		}
	case *ast.SelectorExpr:
		x, ok := fn.X.(*ast.Ident)
		if !ok {
			return Dyn, false
		}
		if _, local := lookupLocal(x.Name, sc); local {
			return Dyn, false
		}
		if x.Name == "fmt" && fn.Sel.Name == "Sprintf" {
			return c.sprintf(e.Args, sc)
		}
		if dir, ok := sc.file.imports[x.Name]; ok {
			if p := c.pkgs[dir]; p != nil {
				fd, fp = p.funcs[fn.Sel.Name], p
			}
		}
	}
	if fd == nil || fd.Body == nil || len(fd.Body.List) != 1 || fd.Type.Params == nil {
		return Dyn, false
	}
	ret, ok := fd.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return Dyn, false
	}
	var names []string
	variadic := false
	for _, f := range fd.Type.Params.List {
		if _, ok := f.Type.(*ast.Ellipsis); ok {
			variadic = true
		}
		for _, n := range f.Names {
			names = append(names, n.Name)
		}
	}
	if variadic || len(names) != len(e.Args) {
		return Dyn, false
	}
	inner := c.pkgScope(fp, sc.depth+1)
	inner.params = map[string]string{}
	for i, n := range names {
		v, _ := c.eval(e.Args[i], sc)
		inner.params[n] = v
	}
	return c.eval(ret.Results[0], inner)
}

var verb = regexp.MustCompile(`%[-+# 0]*[0-9]*(?:\.[0-9]+)?[a-zA-Z%]`)

func (c *collector) sprintf(args []ast.Expr, sc *scope) (string, bool) {
	if len(args) == 0 {
		return Dyn, false
	}
	format, ok := c.eval(args[0], sc)
	if !ok {
		return Dyn, false
	}
	rest := args[1:]
	complete := true
	i := 0
	out := verb.ReplaceAllStringFunc(format, func(v string) string {
		if v == "%%" {
			return "%"
		}
		switch v[len(v)-1] {
		case 's', 'd', 'v':
		default:
			complete = false
			return Dyn
		}
		if i >= len(rest) {
			complete = false
			return Dyn
		}
		s, ok := c.eval(rest[i], sc)
		i++
		if !ok {
			complete = false
		}
		return s
	})
	return out, complete && i == len(rest)
}
