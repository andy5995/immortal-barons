package main

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"regexp"
	"strings"
	"unicode"
)

// trace follows values back to the literals they come from.
type trace struct {
	f    *flow
	seen map[visit]bool
	// found is every literal reached, funcs every function, and lost every
	// expression that builds its text as it runs and so holds no msgid.
	found []literal
	funcs []any
	lost  []problem
	// start is the translation call being traced.
	start token.Pos
}

type visit struct {
	at     slot
	e      ast.Expr
	result int
	keys   bool
}

type literal struct {
	text string
	pos  token.Pos
}

type problem struct {
	pos token.Pos
	why string
	// words is the English a built text holds, "" for any other problem.
	words string
	start token.Pos
}

func newTrace(f *flow) *trace { return &trace{f: f, seen: map[visit]bool{}} }

// place follows everything that at may hold.
func (t *trace) place(at slot) {
	if at.place == (place{}) || t.seen[visit{at: at}] {
		return
	}
	t.seen[visit{at: at}] = true
	if t.f.params[at.obj] && len(t.f.into[slot{place: at.place}]) == 0 {
		t.lost = append(t.lost, problem{pos: at.obj.Pos(), why: "nothing this program can see passes a value to " + at.obj.Name(), start: t.start})
	}
	for _, v := range t.f.into[slot{place: at.place}] {
		if at.keys && v.element {
			continue
		}
		if v.part {
			t.built(v.e, "text is added to a string", value{p: v.p, e: v.e})
			continue
		}
		v.keys = v.keys || at.keys
		t.value(v)
	}
	if at.keys {
		for _, v := range t.f.into[at] {
			t.value(v)
		}
	}
}

func (t *trace) lose(e ast.Expr, why string) {
	t.lost = append(t.lost, problem{pos: e.Pos(), why: why, start: t.start})
}

// value follows one value back to where its text is written.
func (t *trace) value(v value) {
	if v.e == nil {
		t.place(slot{v.from, v.keys})
		return
	}
	at := visit{e: v.e, result: v.result, keys: v.keys}
	if t.seen[at] {
		return
	}
	t.seen[at] = true
	if english[v.p.path] || t.f.prog.skipped(v.e.Pos()) {
		return
	}

	// An error of the module's own type reads as its Error method says, however
	// the value was made.
	if typ := v.p.info.TypeOf(v.e); typ != nil && !types.IsInterface(typ) {
		if fn := method(typ, "Error"); fn != nil && fn.Pkg() != nil && t.f.ours(fn.Pkg().Path()) {
			t.result(fn, 0, false)
		}
	}
	to := func(e ast.Expr) { t.value(value{p: v.p, e: e, keys: v.keys}) }
	if c := v.p.info.Types[v.e].Value; c != nil {
		if c.Kind() == constant.String {
			t.found = append(t.found, literal{constant.StringVal(c), t.written(v.p, v.e)})
		}
		return
	}
	if v.iterator && !t.isLibraryCall(v) {
		t.lose(v.e, "text comes from an iterator this program does not follow")
		return
	}
	switch e := v.e.(type) {
	case *ast.ParenExpr:
		to(e.X)
	case *ast.Ident:
		t.named(v, v.p.info.ObjectOf(e))
	case *ast.SelectorExpr:
		t.named(v, v.p.info.Uses[e.Sel])
	case *ast.IndexExpr:
		if _, ok := v.p.info.TypeOf(e.X).(*types.Signature); ok { // a generic function
			to(e.X)
			return
		}
		t.value(value{p: v.p, e: e.X})
	case *ast.SliceExpr:
		if isString(v.p.info.TypeOf(e.X)) {
			t.built(e, "part of a string", value{p: v.p, e: e.X})
			return
		}
		to(e.X)
	case *ast.StarExpr:
		to(e.X)
	case *ast.UnaryExpr: // &x, or a receive from a channel
		to(e.X)
	case *ast.TypeAssertExpr:
		to(e.X)
	case *ast.FuncLit:
		t.funcs = append(t.funcs, e)
	case *ast.BinaryExpr:
		t.built(e, "strings joined together", value{p: v.p, e: e.X}, value{p: v.p, e: e.Y})
	case *ast.CompositeLit:
		t.elements(v, e)
	case *ast.CallExpr:
		t.call(v, e)
	default:
		t.lose(e, "an expression this program does not know")
	}
}

// isLibraryCall reports whether v is a call of a function outside the module.
func (t *trace) isLibraryCall(v value) bool {
	call, ok := ast.Unparen(v.e).(*ast.CallExpr)
	if !ok {
		return false
	}
	fn := v.p.callee(call)
	return fn != nil && fn.Pkg() != nil && !t.f.ours(fn.Pkg().Path())
}

// written is where the text of a constant expression stands in the source: the
// declaration, for a named constant.
func (t *trace) written(p *pkg, e ast.Expr) token.Pos {
	var id *ast.Ident
	switch e := ast.Unparen(e).(type) {
	case *ast.Ident:
		id = e
	case *ast.SelectorExpr:
		id = e.Sel
	default:
		return e.Pos()
	}
	return p.info.Uses[id].Pos()
}

func (t *trace) named(v value, o types.Object) {
	switch o := o.(type) {
	case *types.Var:
		t.place(slot{varPlace(o), v.keys})
	case *types.Func:
		sel, _ := v.e.(*ast.SelectorExpr)
		for _, fn := range t.f.implementations(o.Origin()) {
			if v.p.isMethodExpr(sel) {
				t.funcs = append(t.funcs, methodExpr{fn})
				continue
			}
			t.funcs = append(t.funcs, fn)
		}
	}
}

// elements follows what a list or map literal holds. A struct literal holds
// its text in fields, which are places of their own.
func (t *trace) elements(v value, e *ast.CompositeLit) {
	typ := v.p.info.TypeOf(e)
	if _, ok := deref(typ).Underlying().(*types.Struct); ok {
		return
	}
	for _, el := range e.Elts {
		if kv, ok := el.(*ast.KeyValueExpr); ok {
			if v.keys && isMap(typ) {
				t.value(value{p: v.p, e: kv.Key})
				continue
			}
			el = kv.Value
		}
		t.value(value{p: v.p, e: el, keys: v.keys})
	}
}

func isString(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsString != 0
}

// call follows what a call returns.
func (t *trace) call(v value, e *ast.CallExpr) {
	arg := func(i int, keys bool) { t.value(value{p: v.p, e: e.Args[i], keys: keys}) }
	fun := v.p.info.Types[e.Fun]
	switch {
	case fun.IsType():
		if from := v.p.info.TypeOf(e.Args[0]); isString(fun.Type) && !isString(from) {
			t.lose(e, "a conversion to string")
			return
		}
		arg(0, v.keys)
		return
	case fun.IsBuiltin():
		switch ast.Unparen(e.Fun).(*ast.Ident).Name {
		case "append", "min", "max":
			for i := range e.Args {
				arg(i, v.keys)
			}
		}
		return
	}
	fn := v.p.callee(e)
	if fn == nil {
		for _, fn := range t.f.targets(v.p, e) {
			if m, ok := fn.(methodExpr); ok {
				fn = m.Func
			}
			t.place(slot{place{fn: fn, result: v.result}, v.keys})
		}
		return
	}
	if fn.Name() == "Error" && types.Identical(fn.Signature().Recv().Type(), errorType) {
		t.value(value{p: v.p, e: ast.Unparen(e.Fun).(*ast.SelectorExpr).X})
		return
	}
	if translator(fn) != "" {
		return // already translated
	}
	if t.f.ours(fn.Pkg().Path()) {
		t.result(fn, v.result, v.keys)
		return
	}
	switch name := fn.FullName(); {
	case name == "errors.New", name == "fmt.Errorf" && len(e.Args) == 1:
		arg(0, false)
	case name == "maps.Keys":
		arg(0, true)
	case name == "errors.Join", fn.Pkg().Path() == "maps", fn.Pkg().Path() == "slices":
		for i := range e.Args {
			arg(i, v.keys)
		}
	case name != "fmt.Errorf" && types.Identical(fn.Signature().Results().At(v.result).Type(), errorType):
		// The system's own words for what went wrong.
	case fn.Pkg().Path() == "flag":
		// What was typed on the command line.
	default:
		var parts []value
		if sel, ok := ast.Unparen(e.Fun).(*ast.SelectorExpr); ok && fn.Signature().Recv() != nil {
			parts = append(parts, value{p: v.p, e: sel.X})
		}
		for _, a := range e.Args {
			parts = append(parts, value{p: v.p, e: a})
		}
		t.built(e, "the result of "+name, parts...)
	}
}

// built is text put together as the game runs from parts. No msgid can match
// it, so it is a problem when one of the parts is English text written in the
// source. Parts that are data, figures or already translated are not.
func (t *trace) built(e ast.Expr, why string, parts ...value) {
	words, done := t.f.words[e]
	if !done {
		t.f.words[e] = ""
		sub := newTrace(t.f)
		for _, part := range parts {
			sub.printed(part)
		}
		for _, l := range sub.found {
			if words == "" && hasWords(l.text) {
				words = l.text
			}
		}
		for _, l := range sub.lost { // a part that was itself built
			if words == "" {
				words = l.words
			}
		}
		t.f.words[e] = words
	}
	if words != "" {
		t.lost = append(t.lost, problem{pos: e.Pos(), why: fmt.Sprintf("%s holds English (%q)", why, words), words: words, start: t.start})
	}
}

// printed follows a value to the text it prints as: its own, or what its
// String method returns.
func (t *trace) printed(v value) {
	typ := v.p.info.TypeOf(v.e)
	if fn := method(typ, "String"); fn != nil && fn.Pkg() != nil && t.f.ours(fn.Pkg().Path()) {
		t.result(fn, 0, false)
		return
	}
	if b, ok := typ.Underlying().(*types.Basic); ok && b.Info()&types.IsString == 0 {
		return // a figure
	}
	t.value(v)
	if method(typ, "Error") == nil {
		t.fields(deref(typ), map[types.Type]bool{})
	}
}

// fields follows every field of a struct, or of the structs a list or a map
// holds, which is how fmt prints them.
func (t *trace) fields(typ types.Type, seen map[types.Type]bool) {
	if seen[typ] {
		return
	}
	seen[typ] = true
	if held, ok := typ.Underlying().(interface{ Elem() types.Type }); ok {
		t.fields(held.Elem(), seen)
		return
	}
	st, ok := typ.Underlying().(*types.Struct)
	if !ok {
		return
	}
	for i := range st.NumFields() {
		t.place(slot{place: varPlace(st.Field(i))})
		t.fields(st.Field(i).Type(), seen)
	}
}

// result follows what a function returns, or what every method that a call of
// it can reach does.
func (t *trace) result(fn *types.Func, n int, keys bool) {
	for _, fn := range t.f.implementations(fn.Origin()) {
		t.place(slot{place{fn: fn, result: n}, keys})
	}
}

// method is the method of that name a value of type typ has, or nil.
func method(typ types.Type, name string) *types.Func {
	fn, _, _ := types.LookupFieldOrMethod(typ, true, nil, name)
	m, _ := fn.(*types.Func)
	return m
}

var verb = regexp.MustCompile(`%[-+# 0]*[\d*]*(?:\.[\d*]+)?[a-zA-Z%]`)

// hasWords reports whether text holds a letter that is not part of a verb.
func hasWords(text string) bool {
	return strings.ContainsFunc(verb.ReplaceAllString(text, ""), unicode.IsLetter)
}

// english are the packages whose text is for the sysop and is never
// translated, even where a player's screen can show it.
var english = map[string]bool{
	internal + "mod":   true,
	internal + "store": true,
	internal + "ftn":   true,
}

var errorType = types.Universe.Lookup("error").Type()
