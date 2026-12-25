package mod

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/andy5995/immortal-barons/internal/game"
)

// load.go — building a game's rules from a list of mods, read from their folders or
// from the copy a world or a league order carries.

// modLoader is one way of loading a list of mods. Every caller checks the names,
// applies each mod in order and validates the combined result; its own checks
// and wording live in source and the three error helpers.
type modLoader struct {
	// source reads one mod. A caller's extra checks belong here: the league
	// reader refuses scripts before parse compiles one, and Restore plays a
	// stand-alone board's folder where it differs from the saved copy.
	source func(name string, options map[string]int64) (*Mod, error)
	// options supplies the values chosen for one mod. A loader reading a
	// saved game takes them from the world; one applying config.json takes
	// them from there. A nil map means "use the defaults".
	options     func(name string) map[string]int64
	listErr     func(error) error
	applyErr    func(name string, err error) error
	validateErr func(names []string, err error) error
}

// load applies the mods in names, in order, to a fresh copy of the base rules.
func (l modLoader) load(names []string) (*game.Rules, error) {
	r := game.BaseRules()
	var seen []string
	var loaded []*Mod
	for _, name := range names {
		if err := checkListed(name, seen); err != nil {
			return nil, l.listErr(err)
		}
		seen = append(seen, name)
		var chosen map[string]int64
		if l.options != nil {
			chosen = l.options(name)
		}
		m, err := l.source(name, chosen)
		if err != nil {
			return nil, err
		}
		if err := m.Apply(r); err != nil {
			return nil, l.applyErr(name, err)
		}
		loaded = append(loaded, m)
	}
	if err := checkWorldPrefs(loaded); err != nil {
		return nil, l.validateErr(seen, err)
	}
	if err := r.Validate(); err != nil {
		return nil, l.validateErr(seen, err)
	}
	return r, nil
}

// modRefs indexes refs by the name a list names them by. A list with a name
// twice is refused by load before its source can look one up.
func modRefs(refs []game.ModRef) map[string]game.ModRef {
	byName := make(map[string]game.ModRef, len(refs))
	for _, ref := range refs {
		byName[ref.Name] = ref
	}
	return byName
}

// Resolve reads the named mods from dataDir and applies them, in order, to the
// base rules. options is config.json's ModOptions: mod name, option id, value.
// It returns the rules and what a world records about each mod, options filled
// in with defaults where the sysop made no choice.
func Resolve(dataDir string, names []string, options map[string]map[string]int64) (*game.Rules, []game.ModRef, error) {
	if len(names) == 0 {
		return nil, nil, nil
	}
	refs := make([]game.ModRef, 0, len(names))
	l := modLoader{
		options: func(name string) map[string]int64 { return options[name] },
		source: func(name string, given map[string]int64) (*Mod, error) {
			files := map[string]string{}
			if err := readFiles(filepath.Join(dataDir, Dir, name), "", files); err != nil {
				return nil, err
			}
			m, err := parseFolder(filepath.Join(dataDir, Dir, name), files, given, "config.json")
			if err != nil {
				return nil, err
			}
			refs = append(refs, m.Ref())
			return m, nil
		},
		listErr:  func(err error) error { return fmt.Errorf("mod %w", err) },
		applyErr: func(_ string, err error) error { return err },
		validateErr: func(names []string, err error) error {
			return fmt.Errorf("mods %s: %w", strings.Join(names, ", "), err)
		},
	}
	r, err := l.load(names)
	if err != nil {
		return nil, nil, err
	}
	total := 0
	for _, ref := range refs {
		for name, data := range ref.Files {
			total += len(name) + len(data)
		}
	}
	if total > MaxModSetSize {
		return nil, nil, fmt.Errorf("mods %s: %d bytes of files together; a game's mods may hold at most %d, since a league reset carries them all",
			strings.Join(names, ", "), total, MaxModSetSize)
	}
	return r, refs, nil
}

// Replacement is a script in a mod list that never runs: mod By carries a
// script File that replaces Over's.
type Replacement struct{ File, By, Over string }

// Replaced is each script in the mods names lists that a later mod's script of
// the same name replaces. It is for the editors that build the list, which
// word it in the reader's language; a list Resolve refuses gives nothing here.
func Replaced(dataDir string, names []string) []Replacement {
	owner := map[string]string{}
	var out []Replacement
	for i, name := range names {
		if checkListed(name, names[:i]) != nil {
			return nil
		}
		m, err := Read(filepath.Join(dataDir, Dir, name))
		if err != nil {
			return nil
		}
		for _, file := range slices.Sorted(maps.Keys(m.Files)) {
			if file != PiratesFile && regionScriptType(file) == nil {
				continue
			}
			if prev, ok := owner[file]; ok {
				out = append(out, Replacement{File: file, By: name, Over: prev})
			}
			owner[file] = name
		}
	}
	return out
}

// checkListed is the check a mod's name in a list passes before it becomes a
// path: a plain name, not listed earlier in the same list.
func checkListed(name string, earlier []string) error {
	if !validName.MatchString(name) {
		return fmt.Errorf("%q: a mod's name may hold only lowercase letters, digits, - and _", name)
	}
	if slices.Contains(earlier, name) {
		return fmt.Errorf("%q is listed twice", name)
	}
	return nil
}

// HasScripts reports whether a mod carries a script, which a league board plays
// only with AcceptLeagueScripts on.
func HasScripts(ref game.ModRef) bool {
	for file := range ref.Files {
		if file == PiratesFile || strings.HasPrefix(file, RegionsDir+"/") {
			return true
		}
	}
	return false
}

// LoadForLeague rebuilds the rules a league reset's mods play by, from the
// files the Coordinator's order carries (game.LoadLeagueMods). Each copy is
// checked as a stand-alone reset checks a mod folder, in the order listed, and
// the result against the limits. A mod with a script is refused unless scripts
// is set: that is this board's AcceptLeagueScripts, its sysop's choice.
func LoadForLeague(refs []game.ModRef, scripts bool) (*game.Rules, error) {
	byName := modRefs(refs)
	names := make([]string, 0, len(refs))
	for _, ref := range refs {
		names = append(names, ref.Name)
	}
	l := modLoader{
		options: func(name string) map[string]int64 { return byName[name].Options },
		source: func(name string, given map[string]int64) (*Mod, error) {
			ref := byName[name]
			// Before parse, which compiles each script, and compiling runs its top
			// level: a board that does not accept scripts must run none of it.
			if !scripts && HasScripts(ref) {
				return nil, fmt.Errorf("the league's mod %q carries scripts, and this board does not accept them; set AcceptLeagueScripts Yes in bbs.cfg to play it", ref.Name)
			}
			m, err := parseWithOptions(ref.Name, ref.Files, given, "the league's reset order")
			if err != nil {
				return nil, fmt.Errorf("the league's mod %q: %w", ref.Name, err)
			}
			if m.Hash != ref.Hash {
				return nil, fmt.Errorf("the league's mod %q does not match the hash the Coordinator sent", ref.Name)
			}
			return m, nil
		},
		listErr:  func(err error) error { return fmt.Errorf("the league's mod %w", err) },
		applyErr: func(name string, err error) error { return fmt.Errorf("the league's mod %q: %w", name, err) },
		validateErr: func(names []string, err error) error {
			return fmt.Errorf("the league's mods %s: %w", strings.Join(names, ", "), err)
		},
	}
	return l.load(names)
}

// Restore rebuilds the rules a world plays from the copies of its mods saved
// in the world, and returns what the world should record about each mod.
//
// folders says the board plays its mods' folders in dataDir: a stand-alone
// board does (#434), so a mod edited since the game began is played as its
// folder stands now, without a reset or -reload-mods, and the returned record
// holds the new copy for the next save. A folder that cannot be read or no
// longer loads is an error, so the author sees the mistake. A folder that is
// gone is warned about, and the saved copy goes on playing. A league board has
// no folders: its mods came from the Coordinator, and every board must play
// the same copy.
func Restore(dataDir string, recorded []game.ModRef, folders bool) (rules *game.Rules, refs []game.ModRef, warnings []string, err error) {
	if len(recorded) == 0 {
		return nil, recorded, nil, nil
	}
	byName := modRefs(recorded)
	names := make([]string, 0, len(recorded))
	for _, ref := range recorded {
		names = append(names, ref.Name)
	}
	refs = slices.Clone(recorded)
	fromDisk := map[string]bool{}
	l := modLoader{
		options: func(name string) map[string]int64 { return byName[name].Options },
		source: func(name string, given map[string]int64) (*Mod, error) {
			ref := byName[name]
			// The name comes from world.json, which a reset wrote but anyone with
			// the file can edit; load holds it to a plain name so it cannot leave
			// the mods folder, and checks it as a reset checks the list.
			path := filepath.Join(dataDir, Dir, ref.Name)
			if folders {
				m, dropped, err := fromFolder(path, ref, given)
				for _, id := range dropped {
					warnings = append(warnings, fmt.Sprintf("mod %q: this game's choice for option %q no longer fits the mod, so the option's default is played", ref.Name, id))
				}
				if m != nil || err != nil {
					if m != nil {
						warnings = append(warnings, fmt.Sprintf("mod %q has changed since this game last saved it; the game now plays it as its folder stands", ref.Name))
						fromDisk[name] = true
						refs[slices.IndexFunc(refs, func(r game.ModRef) bool { return r.Name == name })] = m.Ref()
					}
					return m, err
				}
				if !dirExists(path) {
					warnings = append(warnings, fmt.Sprintf("mod %q is no longer in the mods folder; this game plays the copy saved with it", ref.Name))
				}
			}
			m, err := parseWithOptions(path, ref.Files, given, "world.json")
			if err != nil {
				return nil, fmt.Errorf("the copy of mod %q saved with this game: %w", ref.Name, err)
			}
			// The copy is in world.json, which anyone with the file can edit. It is
			// played as it stands, but not silently.
			if m.Hash != ref.Hash {
				warnings = append(warnings, fmt.Sprintf("the copy of mod %q saved with this game has been edited since the reset; this game plays it as it now stands", ref.Name))
			}
			return m, nil
		},
		listErr: func(err error) error { return fmt.Errorf("this game's saved mod %w", err) },
		applyErr: func(name string, err error) error {
			if fromDisk[name] {
				return fmt.Errorf("mod %q as its folder stands now: %w", name, err)
			}
			return fmt.Errorf("the copy of mod %q saved with this game: %w", name, err)
		},
		// A newer version of the game may have tightened a limit the saved
		// values met at the reset. That is an error, not a warning: the limits
		// are what keep the arithmetic safe.
		validateErr: func(names []string, err error) error {
			return fmt.Errorf("this game's mods %s: %w", strings.Join(names, ", "), err)
		},
	}
	rules, err = l.load(names)
	if err != nil {
		return nil, nil, nil, err
	}
	return rules, refs, warnings, nil
}

// fromFolder is the mod in its folder at path when the folder differs from the
// saved copy ref, parsed with the game's option values. It is nil, with no
// error, when the folder is gone or matches the copy: then the copy is played.
// A recorded choice the edited mod no longer accepts is left out, and named in
// dropped, so the option plays its default rather than stopping the game.
func fromFolder(path string, ref game.ModRef, given map[string]int64) (m *Mod, dropped []string, err error) {
	if !dirExists(path) {
		return nil, nil, nil
	}
	disk := map[string]string{}
	if err := readFiles(path, "", disk); err != nil {
		return nil, nil, fmt.Errorf("mod %q could not be read: %w", ref.Name, err)
	}
	if HashFiles(disk) == ref.Hash {
		return nil, nil, nil
	}
	// The world records every option's value, defaults included, so a value
	// still at the saved copy's default follows the folder's new default.
	if old, err := ManifestFromRef(ref); err == nil {
		given = maps.Clone(given)
		for id, v := range given {
			if o, ok := old.Options[id]; ok && o.Value() == v {
				delete(given, id)
			}
		}
	}
	// A manifest that does not read is reported by the parse below.
	if man, err := ManifestFromRef(game.ModRef{Name: ref.Name, Files: disk}); err == nil {
		given, dropped = keptOptions(man.Options, given)
	}
	m, err = parseFolder(path, disk, given, "world.json")
	if err != nil {
		return nil, nil, fmt.Errorf("mod %q as its folder stands now: %w", ref.Name, err)
	}
	return m, dropped, nil
}
