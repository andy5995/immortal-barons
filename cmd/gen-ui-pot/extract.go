package main

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

// message is one entry of the template.
type message struct {
	id, plural string
	pos        token.Position
}

// extract finds every string that reaches i18n.T or i18n.TN. Its problems are
// the texts it could not follow, each naming the line at fault.
func extract(prog *program) (msgs []message, problems []string) {
	x := &extraction{f: newFlow(prog), byID: map[string]message{}, pairs: map[[2]value]bool{}}
	x.t = newTrace(x.f)
	for _, p := range prog.pkgs {
		if p.path == i18nPath {
			continue
		}
		for _, file := range p.files {
			x.file(p, file)
		}
	}
	for _, l := range x.t.found {
		x.add(l.text, "", l.pos)
	}
	for _, l := range x.t.lost {
		x.problem(l)
	}
	for at, met := range prog.skips {
		if !met {
			x.problems = append(x.problems, fmt.Sprintf("%s:%d: this %s marks nothing that is translated; remove it",
				x.rel(at.file), at.n, skipMark))
		}
	}
	slices.Sort(x.problems)
	msgs = slices.SortedFunc(maps.Values(x.byID), func(a, b message) int { return cmp.Compare(a.id, b.id) })
	return msgs, slices.Compact(x.problems)
}

type extraction struct {
	f        *flow
	t        *trace
	byID     map[string]message
	pairs    map[[2]value]bool
	problems []string
}

func (x *extraction) rel(file string) string {
	if r, err := filepath.Rel(x.f.prog.root, file); err == nil {
		return filepath.ToSlash(r)
	}
	return file
}

func (x *extraction) at(pos token.Pos) string {
	p := x.f.prog.fset.Position(pos)
	return fmt.Sprintf("%s:%d", x.rel(p.Filename), p.Line)
}

func (x *extraction) problem(l problem) {
	x.problems = append(x.problems, fmt.Sprintf("%s: %s, and it is translated at %s", x.at(l.pos), l.why, x.at(l.start)))
}

// add records a msgid, at the first place in the tree it is written.
func (x *extraction) add(id, plural string, pos token.Pos) {
	if id == "" {
		return
	}
	at := x.f.prog.fset.Position(pos)
	at.Filename = x.rel(at.Filename)
	m, ok := x.byID[id]
	if !ok || cmp.Or(cmp.Compare(at.Filename, m.pos.Filename), cmp.Compare(at.Line, m.pos.Line)) < 0 {
		m.pos = at
	}
	m.id = id
	if plural != "" {
		if m.plural != "" && m.plural != plural {
			x.problems = append(x.problems, fmt.Sprintf("%s: %q has two plurals, %q and %q", x.at(pos), id, m.plural, plural))
		}
		m.plural = plural
	}
	x.byID[id] = m
}

// file starts a trace at every use of i18n.T and i18n.TN.
func (x *extraction) file(p *pkg, file *ast.File) {
	called := map[*ast.Ident]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			name := translator(p.callee(n))
			if name == "" {
				return true
			}
			called[ast.Unparen(n.Fun).(*ast.SelectorExpr).Sel] = true
			x.t.start = n.Pos()
			if name == "T" {
				x.t.value(value{p: p, e: n.Args[1]})
			} else {
				x.pair(value{p: p, e: n.Args[1]}, value{p: p, e: n.Args[2]})
			}
		case *ast.Ident:
			if fn, ok := p.info.Uses[n].(*types.Func); ok && translator(fn) != "" && !called[n] {
				x.problems = append(x.problems, fmt.Sprintf("%s: i18n.%s is used without calling it, so what it translates cannot be followed",
					x.at(n.Pos()), n.Name))
			}
		}
		return true
	})
}

// translator is "T" or "TN" for the two functions that translate, else "".
func translator(fn *types.Func) string {
	if fn != nil && fn.Pkg() != nil && fn.Pkg().Path() == i18nPath && (fn.Name() == "T" || fn.Name() == "TN") {
		return fn.Name()
	}
	return ""
}

// pair follows the two halves of a counted text back together, matching them
// by the call, the literal or the assignment that holds both.
func (x *extraction) pair(one, many value) {
	if x.pairs[[2]value{one, many}] {
		return
	}
	x.pairs[[2]value{one, many}] = true
	id, isText := text(one)
	plural, bothText := text(many)
	if isText && bothText {
		x.add(id, plural, x.t.written(one.p, one.e))
		return
	}
	from, to := x.f.intoValue(one), x.f.intoValue(many)
	if isText || bothText || from == nil && to == nil {
		x.problem(problem{pos: many.pos(x.t.start), why: "the two halves of this counted text cannot be followed together", start: x.t.start})
		return
	}
	for _, m := range to {
		// A message with one form leaves its plural empty.
		if s, ok := text(m); ok && s == "" {
			continue
		}
		i := slices.IndexFunc(from, func(o value) bool { return o.site == m.site })
		if i < 0 {
			x.problem(problem{pos: m.pos(x.t.start), why: "this plural is set apart from its singular", start: x.t.start})
			continue
		}
		x.pair(from[i], m)
	}
	// A literal or a call may leave the plural out, for a message with one form.
	// An assignment to the singular alone leaves the old plural beside it.
	for _, o := range from {
		if _, ok := o.site.(*ast.AssignStmt); ok && !slices.ContainsFunc(to, func(m value) bool { return m.site == o.site }) {
			x.problem(problem{pos: o.pos(x.t.start), why: "this singular is set apart from its plural", start: x.t.start})
		}
	}
}

func (v value) pos(otherwise token.Pos) token.Pos {
	if v.e != nil {
		return v.e.Pos()
	}
	return otherwise
}

// text is the string a value is, when it is a constant.
func text(v value) (string, bool) {
	if v.e == nil {
		return "", false
	}
	c := v.p.info.Types[v.e].Value
	if c == nil || c.Kind() != constant.String {
		return "", false
	}
	return constant.StringVal(c), true
}

// intoValue is what may flow into the variable or field v names.
func (f *flow) intoValue(v value) []value {
	at := v.from
	if v.e != nil {
		at = v.p.placeOf(v.e)
	}
	return f.into[slot{place: at}]
}

// template writes the messages as a gettext template.
func template(msgs []message) string {
	var b strings.Builder
	b.WriteString(`# Immortal Barons UI strings — extraction template.
# Generated by cmd/gen-ui-pot. Fill msgstr in
# internal/i18n/locale/<lang>.po (same msgid).
msgid ""
msgstr ""
"Content-Type: text/plain; charset=UTF-8\n"

`)
	for _, m := range msgs {
		fmt.Fprintf(&b, "#: %s:%d\nmsgid %s\n", m.pos.Filename, m.pos.Line, quote(m.id))
		if m.plural != "" {
			fmt.Fprintf(&b, "msgid_plural %s\nmsgstr[0] \"\"\nmsgstr[1] \"\"\n\n", quote(m.plural))
			continue
		}
		b.WriteString("msgstr \"\"\n\n")
	}
	return b.String()
}

var poEscapes = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\t", `\t`, "\r", `\r`)

func quote(s string) string { return `"` + poEscapes.Replace(s) + `"` }
