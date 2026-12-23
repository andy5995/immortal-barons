// Command gen-ui-pot collects the game's translatable text into the gettext
// template, po/ui/immortal-barons.pot. Run it from anywhere in the repository:
//
//	go run ./cmd/gen-ui-pot
//
// It type-checks the game and follows each string that reaches i18n.T or
// i18n.TN back to the literals it came from, through parameters, variables,
// struct fields, tables, function results and errors. A new helper that prints
// text is therefore found without being listed anywhere.
//
// Text put together as the game runs matches no msgid, so it stops with an
// error naming the line rather than leave it out. Translate the template and
// then fill it in: fmt.Sprintf(tr(s, "Sell %s?"), tr(s, name)). For a string
// that is not text for a player (an ID, a sysop's error), end its line with
// "//i18n:skip" and the reason.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "gen-ui-pot:", err)
		os.Exit(1)
	}
}

func run() error {
	mod, err := exec.Command("go", "env", "GOMOD").Output()
	if err != nil {
		return err
	}
	root := filepath.Dir(strings.TrimSpace(string(mod)))
	prog, err := load(root, "./cmd/immortal-barons")
	if err != nil {
		return err
	}
	msgs, problems := extract(prog)
	if len(problems) > 0 {
		return fmt.Errorf("nothing written, because this text would be missing from the catalogs:\n%s", strings.Join(problems, "\n"))
	}
	out := filepath.Join(root, "po", "ui", "immortal-barons.pot")
	if err := os.WriteFile(out, []byte(template(msgs)), 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote %s (%d strings)\n", out, len(msgs))
	return nil
}
