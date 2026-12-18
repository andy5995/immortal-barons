package session

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// TestASCIICoversSourceGlyphs parses every string literal in the game's Go
// sources and checks that each non-ASCII rune in them has an ASCII stand-in, so
// a glyph added to a screen cannot reach an ASCII caller as "?". It was written
// with the Entry menu's fading rule, whose ≡ had no stand-in.
func TestASCIICoversSourceGlyphs(t *testing.T) {
	root := filepath.Join("..", "..")
	seen := map[rune]string{}
	for _, dir := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				// The sysop panel is its own module and a desktop window, never a session.
				if d.Name() == "ib-sysop" || d.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			// Each language's own name for itself: an ASCII session is held to
			// English and never offered the others.
			if filepath.Base(path) == "languages.go" {
				return nil
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			ast.Inspect(f, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || (lit.Kind != token.STRING && lit.Kind != token.CHAR) {
					return true
				}
				s := lit.Value
				if v, err := strconv.Unquote(s); err == nil {
					s = v
				}
				if !utf8.ValidString(s) {
					return true // raw bytes such as ATASCII's "\x9b", not glyphs
				}
				for _, r := range s {
					if r >= 0x80 {
						if _, dup := seen[r]; !dup {
							seen[r] = path
						}
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	// A walk that found no source would pass with nothing checked.
	if _, ok := seen['─']; !ok {
		t.Fatal("scan found no box rules; is the repository root still ../..?")
	}
	var bad []string
	for r, path := range seen {
		if strings.Contains(ToASCII(string(r)), "?") {
			bad = append(bad, string(r)+" U+"+strconv.FormatInt(int64(r), 16)+" ("+path+")")
		}
	}
	sort.Strings(bad)
	for _, b := range bad {
		t.Errorf("no ASCII stand-in: %s", b)
	}
}
