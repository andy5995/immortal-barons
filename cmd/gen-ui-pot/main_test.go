package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Every text the game translates must reach the catalogs, so this fails for
// the change that adds one the extractor cannot follow, not at the next release.
func TestTheGameHasNoTextTheCatalogsWouldMiss(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	prog, err := load(root, "./cmd/immortal-barons")
	if err != nil {
		t.Fatal(err)
	}
	msgs, problems := extract(prog)
	if len(problems) > 0 {
		t.Errorf("this text would be missing from the catalogs (see the comment at the top of main.go):\n%s", strings.Join(problems, "\n"))
	}
	if len(msgs) < 1000 {
		t.Errorf("found only %d strings; the extractor is not reading the game", len(msgs))
	}
}

// extractFrom runs the extractor on a small module whose package main is body.
func extractFrom(t *testing.T, body string) (ids, problems []string) {
	t.Helper()
	helper := `func tr(s string) string { return i18n.T("de", s) }`
	if !strings.Contains(body, "tr(") { // a helper nothing calls is reported
		helper = "// no helper"
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"go.mod": "module github.com/andy5995/immortal-barons\n\ngo 1.26\n",
		"internal/i18n/i18n.go": `package i18n

func T(lang, msgid string) string                  { return msgid }
func TN(lang, one, many string, n int64) string { return one }
`,
		"main.go": `package main

import (
	"bytes"
	"errors"
	"fmt"
	"slices"

	"github.com/andy5995/immortal-barons/internal/i18n"
)

var _, _, _, _ = errors.New, fmt.Sprint, bytes.NewBuffer, slices.Max[[]int]

` + helper + `

` + body,
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	prog, err := load(root, ".")
	if err != nil {
		t.Fatal(err)
	}
	msgs, problems := extract(prog)
	for _, m := range msgs {
		id := m.id
		if m.plural != "" {
			id += "|" + m.plural
		}
		ids = append(ids, id)
	}
	return ids, problems
}

func TestTextIsFollowedToWhereItIsWritten(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       []string
	}{
		{"a new helper", `
func shout(n int, s string) { fmt.Println(tr(s)) }
func main() { shout(1, "Hello") }`, []string{"Hello"}},
		{"a helper kept in a variable", `
func main() { say := func(s string) { tr(s) }; say("Hello") }`, []string{"Hello"}},
		{"a table's field, and not the field beside it", `
type row struct{ id, label string }
var rows = []row{{"a", "First"}, {id: "b", label: "Second"}}
func main() { for _, r := range rows { tr(r.label) } }`, []string{"First", "Second"}},
		{"a map's keys, and not its values", `
var m = map[string]string{"Key": "value"}
func main() { m["Added"] = "x"; for k := range m { tr(k) } }`, []string{"Added", "Key"}},
		{"a constant, a result and joined literals", `
const c = "Constant"
func f(b bool) string { if b { return c }; return "Joined " + "up" }
func main() { tr(f(true)) }`, []string{"Constant", "Joined up"}},
		{"an error's words, through a function that returns it", `
var errFull = errors.New("It is full.")
func f() (int, error) { return 0, errFull }
func main() { _, err := f(); tr(err.Error()) }`, []string{"It is full."}},
		{"a counted pair, kept together through a helper", `
func plural(n int, one, many string) string { return i18n.TN("de", one, many, int64(n)) }
func main() { plural(1, "%d day", "%d days"); plural(2, "%d jet", "%d jets") }`,
			[]string{"%d day|%d days", "%d jet|%d jets"}},
		{"text that is never translated", `
func main() { fmt.Println("Debug"); fmt.Sprintf(tr("%s here"), tr("Jets")) }`, []string{"%s here", "Jets"}},
		{"an error of any type of the module's own", `
type code int
func (c code) Error() string { return "By code." }
type full struct{ m string }
func (f *full) Error() string { return f.m }
func f(b bool) error { if b { return code(1) }; e := new(full); e.m = "By field."; return e }
func main() { tr(f(true).Error()) }`, []string{"By code.", "By field."}},
		{"a method written as a function", `
type r struct{}
func (r) show(a, b string) { fmt.Println(a); tr(b) }
func main() { r.show(r{}, "Id", "Direct"); f := r.show; f(r{}, "Id", "Held") }`, []string{"Direct", "Held"}},
		{"a channel, an iterator and a copied list", `
func main() {
	ch := make(chan string, 1); ch <- "Sent"; for s := range ch { tr(s) }
	for s := range slices.Values([]string{"Listed"}) { tr(s) }
	to := make([]string, 1); copy(to, []string{"Copied"}); tr(to[0]) }`, []string{"Copied", "Listed", "Sent"}},
		{"a list filled in by a helper or through another name", `
func fill(a []string) { a[0] = "Filled" }
func main() { s := make([]string, 2); fill(s[1:]); u := s; u[1] = "Aliased"; tr(s[0]) }`, []string{"Aliased", "Filled"}},
		{"a list inside another list", `
func main() {
	in, more, set := make([]string, 1), make([]string, 1), make([]string, 1)
	out := [][]string{in}; out = append(out, more); out[0] = set
	for _, l := range out { l[0] = "Ranged" }
	out[0][0] = "Nested"
	tr(in[0]); fmt.Println(more, set) }`, []string{"Nested", "Ranged"}},
		{"a list inside another list, added later", `
func main() {
	in, out := make([]string, 1), [][]string{}
	out = append(out, in); out[0][0] = "Appended"; tr(in[0]) }`, []string{"Appended"}},
		{"a list put in a map", `
func main() {
	in, out := make([]string, 1), map[int][]string{}
	out[1] = in; out[1][0] = "Assigned"; tr(in[0]) }`, []string{"Assigned"}},
		{"the keys and elements of type parameters", `
func keys[M ~map[string]int](m M) { for k := range m { tr(k) } }
func list[L ~[]string](l L) { for _, v := range l { tr(v) } }
func main() { keys(map[string]int{"Key": 1}); list([]string{"Element"}) }`, []string{"Element", "Key"}},
		{"a line marked to skip", `
func main() { id := "local" //i18n:skip an ID
	tr(id) }`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, problems := extractFrom(t, tc.body)
			if !slices.Equal(got, tc.want) || len(problems) > 0 {
				t.Errorf("got %q with problems %q, want %q", got, problems, tc.want)
			}
		})
	}
}

func TestTextThatCannotBeFollowedIsReported(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"a filled-in template", `
func main() { tr(fmt.Sprintf("Sell %d?", 3)) }`, "main.go:17: the result of fmt.Sprintf"},
		{"a literal added to a variable", `
func ask(s string) { tr(s + " (0 to cancel)?") }
func main() { ask("Which") }`, "main.go:17: strings joined together"},
		{"a literal added in place", `
func main() { s := tr("x"); s += " more"; tr(s) }`, "main.go:17: text is added to a string"},
		{"a filled-in template with more added", `
func main() { x := fmt.Sprintf("Sell %d", 3); tr(x + "?") }`, "main.go:17: strings joined together"},
		{"literals in a list", `
func join(p ...string) string { return fmt.Sprint(p) }
func main() { tr(join("Sell", "now")) }`, "main.go:17: the result of fmt.Sprint"},
		{"literals written to a buffer", `
func main() { var b bytes.Buffer; fmt.Fprintf(&b, "Sell %d", 3); tr(b.String()) }`, "main.go:17: the result of (*bytes.Buffer).String"},
		{"a value's own words in a sentence", `
type kind int
func (k kind) String() string { return "Quick" }
func main() { tr(fmt.Sprint(kind(1))) }`, "main.go:19: the result of fmt.Sprint"},
		{"a struct printed whole", `
type r struct{ name string }
func main() { tr(fmt.Sprint(r{"Hidden words"})) }`, "main.go:18: the result of fmt.Sprint"},
		{"a list of structs printed whole", `
type r struct{ name string; kids []r }
func main() { tr(fmt.Sprint([]r{{name: "Hidden words"}})) }`, "main.go:18: the result of fmt.Sprint"},
		{"an iterator of the module's own", `
func each(yield func(string) bool) { yield("Hidden") }
func main() { for s := range each { tr(s) } }`, "main.go:18: text comes from an iterator"},
		{"a singular set apart from its plural", `
type m struct{ one, many string }
func main() { v := m{"a day", "days"}; v.one = "a week"; i18n.TN("de", v.one, v.many, 2) }`, "main.go:18: this singular is set apart"},
		{"a helper only a library calls", `
func main() { errors.As(nil, func(s string) { tr(s) }) }`, "main.go:17: nothing this program can see"},
		{"a pair whose halves are set apart", `
type m struct{ one, many string }
func main() { v := m{one: "a day"}; v.many = "days"; i18n.TN("de", v.one, v.many, 2) }`, "main.go:18: this plural is set apart"},
		{"the translation function passed as a value", `
func main() { f := i18n.T; f("de", "Hello") }`, "main.go:17: i18n.T is used without calling it"},
		{"a mark on nothing", `
func main() { tr("a")
	fmt.Println("x") } //i18n:skip`, "main.go:18: this //i18n:skip marks nothing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, problems := extractFrom(t, tc.body); len(problems) != 1 || !strings.HasPrefix(problems[0], tc.want) {
				t.Errorf("got problems %q, want one starting %q", problems, tc.want)
			}
		})
	}
}
