package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// internal is where the game's own packages live, and i18nPath is the one whose
// T and TN every translated string ends up in.
const (
	internal = "github.com/andy5995/immortal-barons/internal/"
	i18nPath = internal + "i18n"
)

// pkg is one of the module's packages, parsed and type-checked from source.
type pkg struct {
	path  string
	files []*ast.File
	info  *types.Info
	types *types.Package
}

// program is every package of the module that the patterns name or import,
// type-checked together, so one function is one object wherever it is used.
type program struct {
	fset *token.FileSet
	root string
	pkgs []*pkg
	// skips are the lines marked //i18n:skip, and whether a trace met each.
	skips map[line]bool
}

// line is one line of one source file.
type line struct {
	file string
	n    int
}

const skipMark = "//i18n:skip"

func (prog *program) lineOf(pos token.Pos) line {
	at := prog.fset.Position(pos)
	return line{at.Filename, at.Line}
}

// skipped reports whether the line pos is on carries the skip mark.
func (prog *program) skipped(pos token.Pos) bool {
	at := prog.lineOf(pos)
	if _, ok := prog.skips[at]; !ok {
		return false
	}
	prog.skips[at] = true
	return true
}

// listed is the part of `go list -json` the loader reads.
type listed struct {
	ImportPath, Dir, Export string
	GoFiles, IgnoredGoFiles []string
	Imports                 []string
	Module                  *struct{ Main bool }
}

// load reads the packages matching patterns, and what they import, from the
// module at root. The module's own packages are checked from source; the rest
// come from the compiler's export data, which `go list -export` builds.
func load(root string, patterns ...string) (*program, error) {
	cmd := exec.Command("go", append([]string{"list", "-export", "-deps",
		"-json=ImportPath,Dir,Export,GoFiles,IgnoredGoFiles,Imports,Module"}, patterns...)...)
	cmd.Dir = root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w\n%s", err, stderr.Bytes())
	}

	prog := &program{fset: token.NewFileSet(), root: root, skips: map[line]bool{}}
	exports := map[string]string{}
	source := map[string]*types.Package{}
	fromExport := importer.ForCompiler(prog.fset, "gc", func(path string) (io.ReadCloser, error) {
		return os.Open(exports[path])
	})
	imp := importerFunc(func(path string) (*types.Package, error) {
		if p := source[path]; p != nil {
			return p, nil
		}
		return fromExport.Import(path)
	})

	// -deps lists a package after everything it imports, so one pass will do.
	for dec := json.NewDecoder(bytes.NewReader(out)); ; {
		var l listed
		if err := dec.Decode(&l); errors.Is(err, io.EOF) {
			return prog, nil
		} else if err != nil {
			return nil, err
		}
		if l.Module == nil || !l.Module.Main {
			exports[l.ImportPath] = l.Export
			continue
		}
		// A file built only for another system is not read, so a package that
		// translates may not have one.
		if len(l.IgnoredGoFiles) > 0 && slices.Contains(l.Imports, i18nPath) {
			return nil, fmt.Errorf("%s translates text and has files this system does not build (%v): their text would be left out",
				l.ImportPath, l.IgnoredGoFiles)
		}
		p := &pkg{path: l.ImportPath, info: &types.Info{
			Selections: map[*ast.SelectorExpr]*types.Selection{},
			Types:      map[ast.Expr]types.TypeAndValue{},
			Defs:       map[*ast.Ident]types.Object{},
			Uses:       map[*ast.Ident]types.Object{},
			Implicits:  map[ast.Node]types.Object{},
		}}
		for _, name := range l.GoFiles {
			f, err := parser.ParseFile(prog.fset, filepath.Join(l.Dir, name), nil, parser.SkipObjectResolution|parser.ParseComments)
			if err != nil {
				return nil, err
			}
			p.files = append(p.files, f)
			for _, group := range f.Comments {
				for _, c := range group.List {
					if strings.HasPrefix(c.Text, skipMark) {
						prog.skips[prog.lineOf(c.Pos())] = false
					}
				}
			}
		}
		conf := types.Config{Importer: imp}
		if p.types, err = conf.Check(l.ImportPath, prog.fset, p.files, p.info); err != nil {
			return nil, err
		}
		source[l.ImportPath] = p.types
		prog.pkgs = append(prog.pkgs, p)
	}
}

type importerFunc func(string) (*types.Package, error)

func (f importerFunc) Import(path string) (*types.Package, error) { return f(path) }
