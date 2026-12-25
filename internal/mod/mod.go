// Package mod reads game mods: folders under <DataDir>/mods that change a
// world's Rules (#202).
//
// A mod is a folder holding a manifest, mod.toml, and its value overrides,
// values.toml. The base game is the base mod: its values are the balance*.go
// constants, built into game.BaseRules, so a mod states only what it changes.
// Mods apply in the order a sysop lists them, and a later one wins.
//
// A mod is read strictly. A key this version does not know is an error rather
// than something skipped, because a misspelled key that was silently ignored
// would leave a sysop believing a value changed when it had not. The same goes
// for a file in the folder this version does not use: a mod carrying one would
// otherwise load here and play without it.
//
// A mod may also carry scripts: pirates.star, which decides pirate raids
// (script.go), and one regions/<type>.star per region type it changes, which
// decides what that type yields and costs for each realm (region_script.go).
package mod

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/BurntSushi/toml"
	"github.com/andy5995/immortal-barons/internal/game"
)

// Dir is the folder under the data directory that holds the mods.
const Dir = "mods"

// The files a mod folder may hold, besides PiratesFile and the RegionsDir folder. values.toml is
// optional: a mod that changes nothing yet is still a mod.
const (
	ManifestFile = "mod.toml"
	ValuesFile   = "values.toml"
)

// validName keeps a mod's name to one plain path element, so a name read from
// config.json can never reach outside the mods folder.
var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// Manifest is mod.toml.
type Manifest struct {
	// Name must match the folder's name: it is what config.json lists.
	Name    string `toml:"name"`
	Version string `toml:"version"`
	// Label is what the Game Setup screen shows; blank shows Name.
	Label       string `toml:"label"`
	Description string `toml:"description"`
	// License is the mod's license, as an SPDX identifier (GPL-3.0-or-later,
	// CC-BY-4.0). It is required, so a sysop can tell whether they may share a
	// mod before passing it on.
	License string `toml:"license"`
	// ModAPI is the version of the mod format the mod was written for, as
	// written: an integer major or a "major.minor" string. Every mod must give
	// it: see ModAPI and parseModAPI.
	ModAPI any `toml:"mod_api"`
	// Options are the [options.<id>] tables a sysop may set at a reset. A mod
	// without options leaves this empty.
	Options map[string]*Option `toml:"options"`
	// Prefs are the [prefs.<id>] yes/no choices each player makes for their own
	// realm, read by the mod's scripts (prefs.go).
	Prefs map[string]*Pref `toml:"prefs"`
}

// APIVersion is a version of the mod format, major.minor.
type APIVersion struct{ Major, Minor int }

func (v APIVersion) String() string { return fmt.Sprintf("%d.%d", v.Major, v.Minor) }

// ModAPI is the version of the mod format this game reads: the folder's
// layout, the keys values.toml may set and what each one means, and what a
// script is given and may return. A change that could make a mod that worked
// before fail to load or run raises the major, and the game refuses a mod
// written for another major; a change in how a mod plays raises nothing. A release that adds to the
// format (a key, a script field, a wider limit) raises the minor once, and the
// game refuses a mod written for a later minor, so an older game says it is
// too old instead of calling a new key unknown. TestModAPIMinorFollowsSince
// holds the minor to the since table. A mod gives the version it was written
// for as mod_api in mod.toml.
var ModAPI = APIVersion{Major: 1, Minor: 2}

// Mod is one mod folder, read and hashed.
type Mod struct {
	Manifest
	Path string
	// Hash covers every file in the folder, so a world can tell that a mod it
	// was reset with has since been edited.
	Hash string
	// Files are the folder's contents, kept so a world can go on playing the
	// mod exactly as it was reset with.
	Files map[string]string
	// chosen is every option's value for the game being loaded: the default
	// for one the sysop did not set. Scripts compile against these values, so
	// they stay fixed for the whole game.
	chosen  map[string]int64
	values  values
	pirates *pirateScript
	regions map[*game.Region]*regionScript
}

// Ref is what a world records about m.
func (m *Mod) Ref() game.ModRef {
	return game.ModRef{
		Name: m.Name, Version: m.Version, Label: m.Label,
		Hash: m.Hash, Files: m.Files, Options: maps.Clone(m.chosen),
	}
}

// ManifestFromRef reads just the manifest from a mod saved in a world. A
// screen showing what a game plays needs the option labels but not its scripts.
func ManifestFromRef(ref game.ModRef) (*Manifest, error) {
	data, ok := ref.Files[ManifestFile]
	if !ok {
		return nil, fmt.Errorf("%s: no %s", ref.Name, ManifestFile)
	}
	var man Manifest
	if err := decodeStrict([]byte(data), &man); err != nil {
		return nil, fmt.Errorf("%s/%s: %w", ref.Name, ManifestFile, err)
	}
	// The copy came from a world or a league order, and its labels reach a
	// player's screen: hold them to what a mod folder's are.
	for key, v := range map[string]string{"label": man.Label, "version": man.Version, "description": man.Description} {
		if hasUnsafe(v) {
			return nil, fmt.Errorf("%s/%s: %s may not hold control characters", clean(ref.Name), ManifestFile, key)
		}
	}
	if err := checkOptions(man.Options, ref.Name+"/"+ManifestFile); err != nil {
		return nil, err
	}
	if err := checkPrefs(man.Prefs, ref.Name+"/"+ManifestFile); err != nil {
		return nil, err
	}
	return &man, nil
}

// values is values.toml. Each unit's section is read into a plain map and
// checked against unitFields, so the keys a file may use are named only there.
type values struct {
	Units map[string]map[string]any `toml:"units"`
	HQ    map[string]any            `toml:"hq"`
	// Combat is the one [combat] table: what the Attack Rewards and Attack
	// Damage levels mean (combat.go).
	Combat map[string]any `toml:"combat"`
	// Missiles is the one [missiles] table: the nuclear missiles' prices and
	// misfire odds.
	Missiles map[string]any `toml:"missiles"`
	// SDI is the one [sdi] table: the SDI program's figures.
	SDI map[string]any `toml:"sdi"`
	// Pirates is the one [pirates] table: the raid and faction figures and the
	// faction names (pirates.go).
	Pirates map[string]any `toml:"pirates"`
	// Regions is one section per region type (regions.go).
	Regions map[string]map[string]any `toml:"regions"`
	// Attacks holds the [attacks.<kind>.<side>] tables, as nested tables
	// whose depth depends on the kind (attacks.go).
	Attacks map[string]any `toml:"attacks"`
	// When holds sections selected by a bool option. Its shape is this same
	// struct, so [when.fast_start.units.tank] is written just like its
	// top-level counterpart.
	When map[string]values `toml:"when"`
}

// Entry is one folder in the mods directory. Mod is nil when the folder does
// not read as a mod, and Err says why.
type Entry struct {
	Name string
	Mod  *Mod
	Err  error
}

// ErrBrokenLink is an Entry's error when its name in the mods folder is a link
// that leads to nothing.
var ErrBrokenLink = errors.New("a link to a folder that is not there")

// Available lists the folders in dataDir's mods directory, by name, for the
// settings editor. A missing mods directory is an empty list, not an error.
func Available(dataDir string) ([]Entry, error) {
	dir := filepath.Join(dataDir, Dir)
	des, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, de := range des {
		// os.Stat follows a link, so a mod kept elsewhere and linked here is
		// listed; Read follows it the same way. A link that leads nowhere is
		// listed with its error rather than left out, so the sysop sees why.
		fi, err := os.Stat(filepath.Join(dir, de.Name()))
		if err != nil {
			if de.Type()&fs.ModeSymlink != 0 {
				err = fmt.Errorf("%w: %w", ErrBrokenLink, err)
			}
			out = append(out, Entry{Name: de.Name(), Err: err})
			continue
		}
		if !fi.IsDir() {
			continue
		}
		m, err := Read(filepath.Join(dir, de.Name()))
		out = append(out, Entry{Name: de.Name(), Mod: m, Err: err})
	}
	return out, nil
}

// Read reads the mod folder at path, and its RegionsDir folder if it has one.
// A file in RegionsDir is keyed "regions/<name>", with a forward slash on
// every system.
func Read(path string) (*Mod, error) {
	return ReadWithOptions(path, nil)
}

// ReadWithOptions reads a mod with one game's chosen option values, for the
// settings editors and reports that show what that game would play.
func ReadWithOptions(path string, options map[string]int64) (*Mod, error) {
	files := map[string]string{}
	if err := readFiles(path, "", files); err != nil {
		return nil, err
	}
	return parseFolder(path, files, options, filepath.Join(path, ValuesFile))
}

// readFiles reads dir's files into files, each keyed prefix + its name. Only
// the mod folder itself may hold a folder, and only RegionsDir: parse names
// anything else as a mistake. A file must be a regular file of at most
// MaxModFileSize, and a link must lead to one inside the mod folder, so a mod
// cannot name a file elsewhere on the system or a device that never ends.
func readFiles(dir, prefix string, files map[string]string) error {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	return readFilesIn(dir, root, prefix, files)
}

func readFilesIn(dir, root, prefix string, files map[string]string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) > MaxModFiles {
		return fmt.Errorf("%s: more than %d files", dir, MaxModFiles)
	}
	for _, e := range entries {
		if prefix == "" && isReadme(e.Name()) || editorLeftover(e.Name()) {
			continue
		}
		full := filepath.Join(dir, e.Name())
		real, err := filepath.EvalSymlinks(full)
		if err != nil {
			return err
		}
		if rel, err := filepath.Rel(root, real); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("%s: a link in a mod may not lead outside the mod's folder", full)
		}
		fi, err := os.Stat(real)
		if err != nil {
			return err
		}
		if fi.IsDir() {
			if prefix != "" || e.Name() != RegionsDir {
				return fmt.Errorf("%s: a folder in a mod may only be %s, holding a script for each region type it changes", full, RegionsDir)
			}
			if err := readFilesIn(real, root, RegionsDir+"/", files); err != nil {
				return err
			}
			continue
		}
		if !fi.Mode().IsRegular() {
			return fmt.Errorf("%s: not a regular file", full)
		}
		data, err := readModFile(real, full)
		if err != nil {
			return err
		}
		files[prefix+e.Name()] = string(data)
	}
	return nil
}

// readModFile reads a regular file of at most MaxModFileSize. The file is
// opened, and what was opened is checked, not the path it was found by: the
// path could be swapped for a link or a pipe between a check and the open. A
// file with more than one hard link is refused (see linkCount).
func readModFile(real, shown string) ([]byte, error) {
	f, err := openModFile(real)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a regular file", shown)
	}
	if linkCount(f, fi) > 1 {
		return nil, fmt.Errorf("%s: a file in a mod may not have other hard links", shown)
	}
	if fi.Size() > MaxModFileSize {
		return nil, fmt.Errorf("%s: %d bytes; a file in a mod may hold at most %d", shown, fi.Size(), MaxModFileSize)
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxModFileSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxModFileSize {
		return nil, fmt.Errorf("%s: a file in a mod may hold at most %d bytes", shown, MaxModFileSize)
	}
	return data, nil
}

// checkFileSet refuses a set of mod files that is too many or too large, ahead
// of anything that parses or compiles them. It holds whatever the files came
// from: a folder, a copy saved in a world, a league's reset order.
func checkFileSet(path string, files map[string]string) error {
	if len(files) > MaxModFiles {
		return fmt.Errorf("%s: %d files; a mod may hold at most %d", path, len(files), MaxModFiles)
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if len(files[name]) > MaxModFileSize {
			return fmt.Errorf("%s: %s is %d bytes; a file in a mod may hold at most %d", path, clean(name), len(files[name]), MaxModFileSize)
		}
	}
	return nil
}

// parseFolder is parseWithOptions for files just read from a mod's folder, and
// holds them to the limits a copy saved in a world or a league order is not:
// those were accepted when they were read from a folder, and a later release
// tightening a limit must not stop a game that plays one.
func parseFolder(path string, files map[string]string, given map[string]int64, source string) (*Mod, error) {
	m, err := parseWithOptions(path, files, given, source)
	if err != nil {
		return nil, err
	}
	if err := checkDescriptions(m, filepath.Join(path, ManifestFile)); err != nil {
		return nil, err
	}
	return m, nil
}

// parseWithOptions reads a mod from its files, keyed by name. path is the
// folder they came from, or would have, for a copy saved in a world: its last
// element is the name the manifest must carry. given holds the values chosen
// for this game; source names where they came from in an error (config.json,
// world.json, or the league's reset order).
func parseWithOptions(path string, files map[string]string, given map[string]int64, source string) (*Mod, error) {
	if err := checkFileSet(path, files); err != nil {
		return nil, err
	}
	// The format version comes before anything else in the folder, so a mod
	// for a newer game is refused as that, not for a file or key this game
	// does not know.
	if data, ok := files[ManifestFile]; ok {
		var head struct {
			ModAPI any `toml:"mod_api"`
		}
		if _, err := toml.Decode(data, &head); err == nil {
			if err := checkModAPI(path, head.ModAPI); err != nil {
				return nil, err
			}
		}
	}
	m := &Mod{Path: path, Files: files}
	names := slices.Sorted(maps.Keys(files))
	var haveManifest bool
	licenses := map[string]string{}
	for _, name := range names {
		data := []byte(files[name])
		if isLicense(name) {
			folded := strings.ToLower(name)
			if other, ok := licenses[folded]; ok {
				return nil, fmt.Errorf("%s: %s and %s differ only in case, which some file systems cannot tell apart", path, clean(other), clean(name))
			}
			licenses[folded] = name
		}
		if name != ManifestFile && name != ValuesFile && name != PiratesFile && regionScriptType(name) == nil && !isLicense(name) {
			name := clean(name)
			if strings.HasPrefix(name, RegionsDir+"/") {
				return nil, fmt.Errorf("%s: %s is not a region script; %s holds a <type>.star for each region type the mod changes (%s)", path, name, RegionsDir, strings.Join(regionIDs(), ", "))
			}
			return nil, fmt.Errorf("%s: %s is not a file this version of the game uses in a mod; a mod holds %s and, optionally, %s, %s, a %s folder, a license file (%s, with .txt, .md or no extension) and a README (%s), each in any case", path, name, ManifestFile, ValuesFile, PiratesFile, RegionsDir, strings.Join(LicenseNames, ", "), strings.Join(ReadmeFiles, ", "))
		}
		file := filepath.Join(path, name)
		switch name {
		case ManifestFile:
			haveManifest = true
			if err := decodeStrict(data, &m.Manifest); err != nil {
				return nil, withKeyHint(fmt.Errorf("%s: %w", file, err))
			}
		case ValuesFile:
			if err := decodeValues(data, &m.values); err != nil {
				return nil, withKeyHint(fmt.Errorf("%s: %w", file, err))
			}
		}
	}
	if !haveManifest {
		return nil, fmt.Errorf("%s: no %s", path, ManifestFile)
	}
	if m.Name != filepath.Base(path) {
		return nil, fmt.Errorf("%s: name %q must match the folder's name, %q", filepath.Join(path, ManifestFile), m.Name, filepath.Base(path))
	}
	if !validName.MatchString(m.Name) {
		return nil, fmt.Errorf("%s: name %q may hold only lowercase letters, digits, - and _", path, m.Name)
	}
	if m.Version == "" {
		return nil, fmt.Errorf("%s: version is required", filepath.Join(path, ManifestFile))
	}
	if strings.TrimSpace(m.License) == "" {
		return nil, fmt.Errorf("%s: license is required, as an SPDX identifier such as GPL-3.0-or-later or CC-BY-4.0", filepath.Join(path, ManifestFile))
	}
	// The label and version are printed on every player's Game Setup screen,
	// where a control character would reach the terminal as a command.
	for key, v := range map[string]string{"label": m.Label, "version": m.Version, "description": m.Description, "license": m.License} {
		if hasUnsafe(v) {
			return nil, fmt.Errorf("%s: %s may not hold control characters", filepath.Join(path, ManifestFile), key)
		}
	}
	m.Hash = HashFiles(files)
	if err := checkOptions(m.Manifest.Options, filepath.Join(path, ManifestFile)); err != nil {
		return nil, err
	}
	if err := checkPrefs(m.Manifest.Prefs, filepath.Join(path, ManifestFile)); err != nil {
		return nil, err
	}
	var err error
	if m.chosen, err = chosenValues(m.Manifest.Options, given, source); err != nil {
		return nil, err
	}
	if src, ok := files[PiratesFile]; ok {
		s, err := newPirateScript(path, m.Name, m.Hash, src, m.scriptOptions())
		if err != nil {
			return nil, err
		}
		s.prefs = m.scriptPrefs()
		m.pirates = s
	}
	for _, g := range game.RegionTypes {
		src, ok := files[regionScriptFile(g)]
		if !ok {
			continue
		}
		s, err := newRegionScript(path, m.Name, m.Hash, g, src, m.scriptOptions())
		if err != nil {
			return nil, err
		}
		s.prefs = m.scriptPrefs()
		if m.regions == nil {
			m.regions = map[*game.Region]*regionScript{}
		}
		m.regions[g] = s
	}
	return m, nil
}

// HashFiles is a mod's hash: its files' names and contents, in name order so
// it is stable.
func HashFiles(files map[string]string) string {
	hash := sha256.New()
	for _, name := range slices.Sorted(maps.Keys(files)) {
		fmt.Fprintf(hash, "%s\x00%d\x00", name, len(files[name]))
		hash.Write([]byte(files[name]))
	}
	return hex.EncodeToString(hash.Sum(nil)[:8])
}

// LicenseNames are the names a mod's license text may have, each with
// LicenseExts. A license file is hashed and carried with the rest of the mod,
// so it goes wherever the mod does, a league's boards included.
var (
	LicenseNames = []string{"LICENSE", "LICENCE", "COPYING", "UNLICENSE"}
	LicenseExts  = []string{"", ".txt", ".md"}
)

// isLicense reports whether name is one of LicenseNames with one of
// LicenseExts, in any case. Two license names differing only in case are
// refused, since a board whose file system cannot tell them apart would lose one.
func isLicense(name string) bool {
	for _, n := range LicenseNames {
		for _, ext := range LicenseExts {
			if strings.EqualFold(n+ext, name) {
				return true
			}
		}
	}
	return false
}

// ReadmeFiles are the names of a mod's notes for people. The game does not
// read one, so it is neither hashed nor carried with the mod, and editing it
// does not change the mod.
var ReadmeFiles = []string{"README", "README.md", "README.txt"}

// isReadme reports whether name is one of ReadmeFiles, in any case: a readme
// is as often written readme.md as README.md.
func isReadme(name string) bool {
	return slices.ContainsFunc(ReadmeFiles, func(r string) bool { return strings.EqualFold(r, name) })
}

// editorLeftover reports whether name is a file an editor leaves beside the
// one being edited: a hidden file (vim's .values.toml.swp, emacs's .#values.toml
// lock), a backup ending in ~, or an emacs #autosave#. A stand-alone game reads
// its mods' folders at every start (Restore), so one of these must not stop the
// game while an author has a file open. None is part of the mod or its hash.
func editorLeftover(name string) bool {
	return strings.HasPrefix(name, ".") || strings.HasSuffix(name, "~") ||
		len(name) > 1 && strings.HasPrefix(name, "#") && strings.HasSuffix(name, "#")
}

// The starting files -init-mod copies. {{MOD_NAME}} and {{MOD_API}} in
// template/mod.toml are filled when a mod is created.
var (
	//go:embed template/mod.toml
	templateManifest []byte
	//go:embed template/values.toml
	templateValues []byte
)

// DefaultLicense is the license Init writes into a new mod's mod.toml, for its
// author to change.
const DefaultLicense = "MIT"

// Init creates a new, empty mod in dir: a mod.toml with the folder's name, a
// first version, this game's ModAPI and DefaultLicense, and a values.toml that
// changes nothing yet. It refuses a dir that already exists, or whose name
// config.json could not list.
func Init(dir string) error {
	name := filepath.Base(dir)
	if !validName.MatchString(name) {
		return fmt.Errorf("%q: a mod's name may hold only lowercase letters, digits, - and _", name)
	}
	if _, err := os.Stat(dir); err == nil {
		return fmt.Errorf("%s already exists", dir)
	}
	manifest := strings.NewReplacer("{{MOD_NAME}}", name, "{{MOD_API}}", strconv.Quote(ModAPI.String())).
		Replace(string(templateManifest))
	if strings.Contains(manifest, "{{") {
		return fmt.Errorf("the mod template has a placeholder Init does not fill")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, ManifestFile), []byte(manifest), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, ValuesFile), templateValues, 0o644)
}

// checkModAPI holds a mod to the mod format it says it was written for,
// before any of its files are read further.
func checkModAPI(path string, v any) error {
	file := filepath.Join(path, ManifestFile)
	if v == nil {
		return fmt.Errorf("%s: mod_api is required; this version of the game reads mod_api = %q", file, ModAPI.String())
	}
	api, err := parseModAPI(v)
	if err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	switch {
	case api.Major > ModAPI.Major || api.Major == ModAPI.Major && api.Minor > ModAPI.Minor:
		return fmt.Errorf("%s: written for mod_api %s, but this version of the game reads mod_api %s; it needs a newer version of the game", file, api, ModAPI)
	case api.Major < ModAPI.Major:
		return fmt.Errorf("%s: written for mod_api %s, but this version of the game reads mod_api %s; the mod needs updating (the ChangeLog says what changed)", file, api, ModAPI)
	}
	return nil
}

// parseModAPI reads mod_api as TOML gives it: an integer is a major alone,
// read as major.0, and a string is "major" or "major.minor". The parts are
// compared as numbers, so 1.10 is later than 1.9. A float is refused, since
// 1.10 and 1.1 are the same float.
func parseModAPI(v any) (APIVersion, error) {
	switch v := v.(type) {
	case int64:
		if v < 1 {
			return APIVersion{}, fmt.Errorf("mod_api %d is not a version", v)
		}
		return APIVersion{Major: int(v)}, nil
	case float64:
		return APIVersion{}, fmt.Errorf("mod_api %v is not a version; write it as a string, mod_api = %q", v, strconv.FormatFloat(v, 'f', -1, 64))
	case string:
		bad := fmt.Errorf("mod_api %q is not a version; write it as major.minor, such as %q", v, ModAPI.String())
		parts := strings.Split(v, ".")
		if len(parts) > 2 {
			return APIVersion{}, bad
		}
		var n [2]int
		for i, p := range parts {
			// Atoi alone would take a sign.
			if p == "" || strings.Trim(p, "0123456789") != "" {
				return APIVersion{}, bad
			}
			var err error
			if n[i], err = strconv.Atoi(p); err != nil {
				return APIVersion{}, bad
			}
		}
		if n[0] < 1 {
			return APIVersion{}, bad
		}
		return APIVersion{Major: n[0], Minor: n[1]}, nil
	}
	return APIVersion{}, fmt.Errorf("mod_api is not a version; write it as major.minor, such as %q", ModAPI.String())
}

// moddableUnits are the goods a values file may name, by ID.
func moddableUnit(id string) *game.Good {
	for _, g := range game.MilitaryGoods {
		if g.ID == id {
			return g
		}
	}
	return nil
}

// Apply writes m's overrides into r. It checks only that each value converts;
// whether the result is playable is r.Validate's question, asked once every
// mod has been applied. Option references are replaced before the figures go
// through the same conversion and limit checks as a figure written directly.
func (m *Mod) Apply(r *game.Rules) error {
	plain, err := m.resolveValues(m.values)
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Join(m.Path, ValuesFile), err)
	}
	errs := plain.apply(r, m)
	errs = append(errs, m.applyWhen(r)...)
	if m.pirates != nil {
		r.Pirates = m.pirates
	}
	// A later mod's script for a type replaces an earlier one's, as a later
	// mod's figure in values.toml does.
	for g, s := range m.regions {
		if r.RegionBrains == nil {
			r.RegionBrains = map[*game.Region]game.RegionBrain{}
		}
		r.RegionBrains[g] = s
	}
	if err := errors.Join(errs...); err != nil {
		return withKeyHint(fmt.Errorf("%s: %w", filepath.Join(m.Path, ValuesFile), err))
	}
	return nil
}

// Check reads the mod at path and applies it alone to the base rules, which is
// what -check-mod runs: the same reading and the same limits a reset uses, but
// for this mod only. It returns the rules the mod would play.
func Check(path string) (*Mod, *game.Rules, error) {
	return CheckWithOptions(path, nil)
}

// CheckWithOptions reads the mod at path with one game's chosen options, which
// lets -check-mod show what config.json would play rather than only defaults.
func CheckWithOptions(path string, options map[string]int64) (*Mod, *game.Rules, error) {
	m, err := ReadWithOptions(path, options)
	if err != nil {
		return nil, nil, err
	}
	r := game.BaseRules()
	if err := m.Apply(r); err != nil {
		return nil, nil, err
	}
	if err := r.Validate(); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	return m, r, nil
}

// MaxModDescription keeps a mod's own description to a few lines on every
// player's Game Setup screen, and MaxOptionDescription an option's to about one
// line of the sysop's option list.
const (
	MaxModDescription    = 320
	MaxOptionDescription = 75
)

// checkDescriptions holds the descriptions of m and of each of its options to
// their limits; where is the manifest they came from.
func checkDescriptions(m *Mod, where string) error {
	if n := utf8.RuneCountInString(m.Description); n > MaxModDescription {
		return fmt.Errorf("%s: description is %d characters; at most %d are allowed", where, n, MaxModDescription)
	}
	for _, id := range slices.Sorted(maps.Keys(m.Manifest.Options)) {
		if n := utf8.RuneCountInString(m.Manifest.Options[id].Description); n > MaxOptionDescription {
			return fmt.Errorf("%s: option %q: description is %d characters; at most %d are allowed", where, id, n, MaxOptionDescription)
		}
	}
	return nil
}

// dirExists reports whether path is a directory, following a link.
func dirExists(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}
