package main

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"
)

// A place is somewhere a value can be kept: a variable, a parameter, a struct
// field (one place for every value of the struct type), or a function's result.
// A slice, an array, a map or a channel is one place with all its elements.
type place struct {
	obj types.Object
	// fn and result name a function's result instead: fn is its *types.Func or
	// its *ast.FuncLit.
	fn     any
	result int
}

// A value is an expression some place may hold, or the place it is copied from.
type value struct {
	p    *pkg
	e    ast.Expr // nil when from is set
	from place
	// result picks one value of a call that returns several.
	result int
	// keys means the keys of the map rather than what is stored under them.
	keys bool
	// site is the call, literal or assignment that put the value there. Two
	// halves of a counted pair belong together when they share it.
	site ast.Node
	// part means the place only gains the value, as with +=.
	part bool
	// element means the value was stored under an index of the place, so it is
	// never one of the keys.
	element bool
	// iterator means e is a function being ranged over.
	iterator bool
}

// slot is a place, or the keys of the map it holds.
type slot struct {
	place
	keys bool
}

// flow records, for every place in the program, the values it may hold.
type flow struct {
	prog    *program
	into    map[slot][]value
	seen    map[edge]bool
	dynamic []dynamicCall
	// methods are the module's declared methods by name, for a call made
	// through an interface.
	methods map[string][]*types.Func
	lits    map[*ast.FuncLit]*types.Signature
	// params are the parameters of every function the module writes.
	params map[types.Object]bool
	// words remembers, for text built as the game runs, the English found among
	// its parts ("" for none), so a string built from itself ends.
	words map[ast.Expr]string
	// calling are the calls through a variable being resolved, for the same end.
	calling map[ast.Expr]bool
	// shared holds, for a list, the lists it was copied from, and writes the
	// values put into its elements; wrote is which of those are recorded.
	shared map[place][]place
	writes map[place][]value
	wrote  map[edge]bool
}

type edge struct {
	to   slot
	v    ast.Expr
	from place
	site ast.Node
	n    int
}

// dynamicCall is a call of a function held in a variable or a field.
type dynamicCall struct {
	p    *pkg
	call *ast.CallExpr
}

func newFlow(prog *program) *flow {
	f := &flow{prog: prog, into: map[slot][]value{}, seen: map[edge]bool{}, methods: map[string][]*types.Func{},
		lits: map[*ast.FuncLit]*types.Signature{}, params: map[types.Object]bool{},
		words: map[ast.Expr]string{}, calling: map[ast.Expr]bool{},
		shared: map[place][]place{}, writes: map[place][]value{}, wrote: map[edge]bool{}}
	for _, p := range prog.pkgs {
		for _, o := range p.info.Defs {
			if fn, ok := o.(*types.Func); ok && fn.Signature().Recv() != nil && !types.IsInterface(fn.Signature().Recv().Type()) {
				f.methods[fn.Name()] = append(f.methods[fn.Name()], fn)
			}
		}
	}
	for _, p := range prog.pkgs {
		for _, file := range p.files {
			f.file(p, file)
		}
	}
	// What a variable of function type can call depends on what flows into it,
	// which can itself arrive through such a call: repeat until nothing is new.
	for n := -1; n != len(f.seen); {
		n = len(f.seen)
		for _, d := range f.dynamic {
			for _, fn := range f.targets(d.p, d.call) {
				f.bind(d.p, d.call, fn)
			}
		}
	}
	clear(f.words) // read from a flow that was not yet whole
	return f
}

// targets are the functions a call through a variable can reach.
func (f *flow) targets(p *pkg, call *ast.CallExpr) []any {
	if f.calling[call] {
		return nil
	}
	f.calling[call] = true
	defer delete(f.calling, call)
	t := newTrace(f)
	t.value(value{p: p, e: call.Fun})
	return t.funcs
}

func (f *flow) add(to place, v value) { f.addSlot(slot{place: to}, v) }

func (f *flow) addSlot(to slot, v value) {
	e := edge{to, v.e, v.from, v.site, v.result}
	if to.place == (place{}) || f.seen[e] {
		return
	}
	f.seen[e] = true
	f.into[to] = append(f.into[to], v)
	// Two names for one map or one pointed-at value: what is written through
	// either is seen through both.
	if v.e == nil || v.part || to.keys || v.keys {
		return
	}
	f.hold(to.place, v)
	src := ast.Unparen(v.e)
	if u, ok := src.(*ast.UnaryExpr); ok && u.Op == token.AND {
		src = ast.Unparen(u.X)
	} else if isSlice(v.p.info.TypeOf(src)) && !v.element {
		f.share(to.place, v.p.placeOf(src))
		return
	} else if !isMap(v.p.info.TypeOf(src)) {
		return
	}
	if back := v.p.placeOf(src); back != (place{}) {
		f.add(back, value{from: to.place, site: v.site})
	}
}

// hold shares the lists and maps that v puts inside the list or map at to, as
// elements of a literal, arguments of append, or an element assigned.
func (f *flow) hold(to place, v value) {
	var inside []ast.Expr
	switch e := ast.Unparen(v.e).(type) {
	case *ast.CompositeLit:
		if _, ok := deref(v.p.info.TypeOf(e)).Underlying().(*types.Struct); ok {
			return
		}
		for _, el := range e.Elts {
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				el = kv.Value
			}
			inside = append(inside, el)
		}
	case *ast.CallExpr:
		if id, ok := ast.Unparen(e.Fun).(*ast.Ident); ok && id.Name == "append" && v.p.info.Types[e.Fun].IsBuiltin() {
			inside = e.Args
		}
	default:
		if v.element {
			inside = []ast.Expr{e}
		}
	}
	for _, e := range inside {
		if lit, ok := ast.Unparen(e).(*ast.CompositeLit); ok {
			f.hold(to, value{p: v.p, e: lit})
			continue
		}
		from := v.p.placeOf(e)
		if from == (place{}) || from == to {
			continue
		}
		if t := v.p.info.TypeOf(e); isSlice(t) {
			f.share(to, from)
		} else if isMap(t) {
			f.add(from, value{from: to, site: v.site})
		}
	}
}

// share makes what is written into the elements of the list at to show in the
// one at from, which it was copied from. Only those writes go back: a list is
// passed around far more than a map, and anything put in place of one is not
// seen through the other.
func (f *flow) share(to, from place) {
	if from == (place{}) || from == to || slices.Contains(f.shared[to], from) {
		return
	}
	f.shared[to] = append(f.shared[to], from)
	for _, v := range f.writes[to] {
		f.write(from, v)
	}
}

// write records a value put into an element of the list at to.
func (f *flow) write(to place, v value) {
	if e := (edge{slot{place: to}, v.e, v.from, v.site, v.result}); f.wrote[e] {
		return
	} else {
		f.wrote[e] = true
	}
	f.add(to, v)
	f.writes[to] = append(f.writes[to], v)
	for _, from := range f.shared[to] {
		f.write(from, v)
	}
}

// core is the type t is made of. A type parameter stands for the type its
// constraint allows, as in M ~map[K]V.
func core(t types.Type) types.Type {
	if tp, ok := types.Unalias(t).(*types.TypeParam); ok {
		c := tp.Constraint().Underlying().(*types.Interface)
		for i := range c.NumEmbeddeds() {
			switch e := types.Unalias(c.EmbeddedType(i)).(type) {
			case *types.Union:
				return e.Term(0).Type().Underlying()
			case *types.Interface, *types.Named:
			default:
				return e.Underlying()
			}
		}
	}
	return t.Underlying()
}

func isSlice(t types.Type) bool {
	if t == nil {
		return false
	}
	_, ok := core(t).(*types.Slice)
	return ok
}

func isMap(t types.Type) bool {
	if t == nil {
		return false
	}
	_, ok := core(t).(*types.Map)
	return ok
}

// placeOf is the place an expression names, or none for one that is not a
// variable, a field, or an element of either.
func (p *pkg) placeOf(e ast.Expr) place {
	switch e := ast.Unparen(e).(type) {
	case *ast.Ident:
		return varPlace(p.info.ObjectOf(e))
	case *ast.SelectorExpr:
		return varPlace(p.info.Uses[e.Sel])
	case *ast.IndexExpr:
		return p.placeOf(e.X)
	case *ast.StarExpr:
		return p.placeOf(e.X)
	case *ast.SliceExpr:
		return p.placeOf(e.X)
	}
	return place{}
}

func varPlace(o types.Object) place {
	if v, ok := o.(*types.Var); ok {
		return place{obj: v.Origin()}
	}
	return place{}
}

// file records every value the file puts somewhere.
func (f *flow) file(p *pkg, file *ast.File) {
	var funcs []any // the enclosing functions, innermost last
	var stack []ast.Node
	ast.Inspect(file, func(n ast.Node) bool {
		if n == nil {
			switch stack[len(stack)-1].(type) {
			case *ast.FuncDecl, *ast.FuncLit:
				funcs = funcs[:len(funcs)-1]
			}
			stack = stack[:len(stack)-1]
			return true
		}
		stack = append(stack, n)
		switch n := n.(type) {
		case *ast.FuncDecl:
			fn := p.info.Defs[n.Name].(*types.Func)
			funcs = append(funcs, fn)
			f.signature(fn, fn.Signature())
		case *ast.FuncLit:
			funcs = append(funcs, n)
			f.lits[n] = p.info.TypeOf(n).(*types.Signature)
			f.signature(n, f.lits[n])
		case *ast.ReturnStmt:
			fn := funcs[len(funcs)-1]
			f.each(p, n.Results, n, func(i int, v value) { f.add(place{fn: fn, result: i}, v) })
		case *ast.AssignStmt:
			f.assign(p, n)
		case *ast.ValueSpec:
			f.each(p, n.Values, n, func(i int, v value) {
				if i < len(n.Names) {
					f.add(varPlace(p.info.Defs[n.Names[i]]), v)
				}
			})
		case *ast.RangeStmt:
			f.ranged(p, n)
		case *ast.SendStmt:
			f.add(p.placeOf(n.Chan), value{p: p, e: n.Value, site: n})
		case *ast.TypeSwitchStmt:
			f.typeSwitch(p, n)
		case *ast.CompositeLit:
			f.composite(p, n)
		case *ast.CallExpr:
			f.call(p, n)
		}
		return true
	})
}

// ranged records what a range statement gives its variables.
func (f *flow) ranged(p *pkg, n *ast.RangeStmt) {
	v := value{p: p, e: n.X, site: n}
	key := v
	switch t := core(p.info.TypeOf(n.X)).(type) {
	case *types.Map:
		key.keys = true
	case *types.Chan:
	case *types.Signature:
		v.iterator, key.iterator = true, true
		// An iterator over pairs gives a map's keys first, or a list's indexes.
		key.keys = t.Params().At(0).Type().Underlying().(*types.Signature).Params().Len() == 2
	default:
		key.e = nil // an index
	}
	if n.Key != nil && key.e != nil {
		f.add(p.placeOf(n.Key), key)
	}
	if n.Value != nil {
		f.add(p.placeOf(n.Value), v)
	}
}

// each gives fn every value of a list, taking apart one call that returns
// several.
func (f *flow) each(p *pkg, list []ast.Expr, site ast.Node, fn func(int, value)) {
	if len(list) == 1 {
		if t, ok := p.info.TypeOf(list[0]).(*types.Tuple); ok {
			for i := range t.Len() {
				fn(i, value{p: p, e: list[0], result: i, site: site})
			}
			return
		}
	}
	for i, e := range list {
		fn(i, value{p: p, e: e, site: site})
	}
}

func (f *flow) signature(fn any, sig *types.Signature) {
	for i := range sig.Params().Len() {
		f.params[sig.Params().At(i)] = true
	}
	for i := range sig.Results().Len() {
		if v := sig.Results().At(i); v.Name() != "" {
			f.add(place{fn: fn, result: i}, value{from: varPlace(v)})
		}
	}
}

func (f *flow) assign(p *pkg, n *ast.AssignStmt) {
	f.each(p, n.Rhs, n, func(i int, v value) {
		if i >= len(n.Lhs) {
			return
		}
		v.part = n.Tok != token.ASSIGN && n.Tok != token.DEFINE
		to := p.placeOf(n.Lhs[i])
		ix, indexed := ast.Unparen(n.Lhs[i]).(*ast.IndexExpr)
		v.element = indexed
		if indexed && isSlice(p.info.TypeOf(ix.X)) {
			f.write(to, v)
			return
		}
		f.add(to, v)
		if indexed && isMap(p.info.TypeOf(ix.X)) {
			f.addSlot(slot{to, true}, value{p: p, e: ix.Index, site: n})
		}
	})
}

func (f *flow) typeSwitch(p *pkg, n *ast.TypeSwitchStmt) {
	a, ok := n.Assign.(*ast.AssignStmt)
	if !ok {
		return
	}
	for _, c := range n.Body.List {
		f.add(varPlace(p.info.Implicits[c]), value{p: p, e: a.Rhs[0].(*ast.TypeAssertExpr).X, site: n})
	}
}

// composite records a struct literal's fields. A list or a map literal needs
// nothing here: its elements are read off it where it is used.
func (f *flow) composite(p *pkg, n *ast.CompositeLit) {
	st, ok := deref(p.info.TypeOf(n)).Underlying().(*types.Struct)
	if !ok {
		return
	}
	for i, e := range n.Elts {
		if kv, ok := e.(*ast.KeyValueExpr); ok {
			f.add(varPlace(p.info.Uses[kv.Key.(*ast.Ident)]), value{p: p, e: kv.Value, site: n})
			continue
		}
		f.add(varPlace(st.Field(i)), value{p: p, e: e, site: n})
	}
}

func deref(t types.Type) types.Type {
	if ptr, ok := t.Underlying().(*types.Pointer); ok {
		return ptr.Elem()
	}
	return t
}

func (f *flow) call(p *pkg, n *ast.CallExpr) {
	if tv := p.info.Types[n.Fun]; tv.IsType() || tv.IsBuiltin() {
		if id, ok := ast.Unparen(n.Fun).(*ast.Ident); ok && tv.IsBuiltin() && id.Name == "copy" {
			f.write(p.placeOf(n.Args[0]), value{p: p, e: n.Args[1], site: n})
		}
		return
	}
	fn := p.callee(n)
	f.written(p, n, fn)
	if fn == nil {
		f.dynamic = append(f.dynamic, dynamicCall{p, n})
		return
	}
	sel, _ := ast.Unparen(n.Fun).(*ast.SelectorExpr)
	for _, fn := range f.implementations(fn) {
		if p.isMethodExpr(sel) {
			f.bind(p, n, methodExpr{fn})
			continue
		}
		f.bind(p, n, fn)
	}
}

// methodExpr is a method written as a function, T.Method, which takes its
// receiver as its first argument.
type methodExpr struct{ *types.Func }

func (p *pkg) isMethodExpr(e *ast.SelectorExpr) bool {
	s := p.info.Selections[e]
	return s != nil && s.Kind() == types.MethodExpr
}

// written records text a library call writes into a strings.Builder or a
// bytes.Buffer, which its String method hands back.
func (f *flow) written(p *pkg, n *ast.CallExpr, fn *types.Func) {
	if fn == nil || fn.Pkg() == nil || len(n.Args) == 0 {
		return
	}
	to, args := ast.Expr(nil), n.Args
	switch path := fn.Pkg().Path(); {
	case path == "fmt" && strings.HasPrefix(fn.Name(), "Fprint"), path == "io" && fn.Name() == "WriteString":
		to, args = n.Args[0], n.Args[1:]
	case (path == "strings" || path == "bytes") && strings.HasPrefix(fn.Name(), "Write") && fn.Signature().Recv() != nil:
		to = ast.Unparen(n.Fun).(*ast.SelectorExpr).X
	default:
		return
	}
	if u, ok := ast.Unparen(to).(*ast.UnaryExpr); ok {
		to = u.X
	}
	for _, a := range args {
		f.add(p.placeOf(to), value{p: p, e: a, site: n, part: true})
	}
}

// callee is the function or method a call names, or nil for one held in a
// variable.
func (p *pkg) callee(n *ast.CallExpr) *types.Func {
	fun := ast.Unparen(n.Fun)
	switch ix := fun.(type) { // explicit type arguments
	case *ast.IndexExpr:
		fun = ix.X
	case *ast.IndexListExpr:
		fun = ix.X
	}
	var id *ast.Ident
	switch fun := fun.(type) {
	case *ast.Ident:
		id = fun
	case *ast.SelectorExpr:
		id = fun.Sel
	default:
		return nil
	}
	fn, _ := p.info.Uses[id].(*types.Func)
	if fn == nil {
		return nil
	}
	return fn.Origin()
}

// implementations is fn itself, or the module's methods that a call of the
// interface method fn can reach.
func (f *flow) implementations(fn *types.Func) []*types.Func {
	recv := fn.Signature().Recv()
	if recv == nil || !types.IsInterface(recv.Type()) {
		return []*types.Func{fn}
	}
	iface := recv.Type().Underlying().(*types.Interface)
	var out []*types.Func
	for _, m := range f.methods[fn.Name()] {
		if types.Implements(m.Signature().Recv().Type(), iface) {
			out = append(out, m)
		}
	}
	return out
}

// bind passes a call's arguments to the parameters of fn, a *types.Func, a
// methodExpr or an *ast.FuncLit.
func (f *flow) bind(p *pkg, n *ast.CallExpr, fn any) {
	var sig *types.Signature
	receiver := 0
	switch fn := fn.(type) {
	case *types.Func:
		sig = fn.Signature()
	case methodExpr:
		sig, receiver = fn.Signature(), 1
	case *ast.FuncLit:
		sig = f.lits[fn]
	}
	params := sig.Params()
	f.each(p, n.Args, n, func(i int, v value) {
		i -= receiver
		if sig.Variadic() {
			i = min(i, params.Len()-1)
		}
		if i >= 0 && i < params.Len() {
			f.add(varPlace(params.At(i)), v)
		}
	})
}

// ours reports whether path is one of the module's own packages.
func (f *flow) ours(path string) bool {
	for _, p := range f.prog.pkgs {
		if p.path == path {
			return true
		}
	}
	return false
}
