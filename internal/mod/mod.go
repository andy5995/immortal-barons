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
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math"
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

// number takes a TOML integer or float, so `upkeep = 1` and `upkeep = 0.4`
// both read.
func number(v any) (float64, error) {
	switch n := v.(type) {
	case int64:
		return float64(n), nil
	case float64:
		return n, nil
	}
	return 0, fmt.Errorf("want a number, got %s", shownValue(v))
}

// fixed reads v as a count of 1/scale units, refusing a value with more
// decimal places than scale holds rather than rounding it away unseen.
func fixed(v any, scale int64) (int64, error) {
	f, err := number(v)
	if err != nil {
		return 0, err
	}
	x := f * float64(scale)
	if math.IsNaN(x) || math.Abs(x) > math.MaxInt32 {
		return 0, fmt.Errorf("%v is out of range", f)
	}
	r := math.Round(x)
	if math.Abs(x-r) > 1e-6 {
		return 0, fmt.Errorf("%v has more decimal places than %s allows", f, game.FixedPoint(1, scale))
	}
	return int64(r), nil
}

// whole reads v as an int, which is 32 bits on the door builds. The real
// limits are game.Rules.Validate's; this only keeps the conversion from
// wrapping before they are checked.
func whole(v any) (int, error) {
	n, ok := v.(int64)
	if !ok {
		return 0, fmt.Errorf("want a whole number, got %s", shownValue(v))
	}
	if n < math.MinInt32 || n > math.MaxInt32 {
		return 0, fmt.Errorf("%d is out of range", n)
	}
	return int(n), nil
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

// errUnknownKey marks an error about a key this game does not read, which
// withKeyHint explains once however many there are.
var errUnknownKey = errors.New("unknown key")

// withKeyHint adds to an error naming an unknown key that it may be a key a
// newer version of the game reads.
func withKeyHint(err error) error {
	if !errors.Is(err, errUnknownKey) {
		return err
	}
	return fmt.Errorf("%w\na key this version of the game does not know is misspelled, or needs a later mod_api than %s, which mod.toml should then give", err, ModAPI)
}

// decodeStrict decodes TOML into v and fails on any key v has no field for.
func decodeStrict(data []byte, v any) error { return decodeTOML(data, v, false) }

// decodeValues reads values.toml. BurntSushi reports the nested keys of an
// inline table decoded into any, so option = "id" would look like an unknown
// key; optionValue checks that table itself and refuses anything else in it.
func decodeValues(data []byte, v any) error { return decodeTOML(data, v, true) }

func decodeTOML(data []byte, v any, allowOption bool) error {
	md, err := toml.NewDecoder(bytes.NewReader(data)).Decode(v)
	if err != nil {
		return err
	}
	var keys []string
	for _, k := range md.Undecoded() {
		name := k.String()
		// The decoder reports every key under an interface-typed table as
		// undecoded. attacks.go reads these tables in a values file and names
		// its own errors; anywhere else they are unknown keys.
		if allowOption && isAttackKey(k) {
			continue
		}
		if allowOption && isOptionReference(k) {
			continue
		}
		keys = append(keys, name)
	}
	if len(keys) > 0 {
		return fmt.Errorf("%w %s", errUnknownKey, strings.Join(keys, ", "))
	}
	return nil
}

// isAttackKey reports whether k lies under [attacks] or [when.<id>.attacks].
func isAttackKey(k toml.Key) bool {
	return len(k) > 1 && (k[0] == "attacks" || (k[0] == "when" && len(k) > 2 && k[2] == "attacks"))
}

// flatSections are the sections of values.toml that hold their keys directly,
// with no table per unit, region or kind under them.
var flatSections = []string{"hq", "combat", "missiles", "sdi", "pirates"}

// isOptionReference reports whether an undecoded key is the option of a
// { option = "id" } inline table standing in for a figure: units.<id>.<key>,
// regions.<id>.<key> or <flat section>.<key>, each also under when.<bool>. Any
// other key named option is a stray, and stays unknown.
func isOptionReference(k toml.Key) bool {
	if len(k) < 3 || k[len(k)-1] != "option" {
		return false
	}
	if k[0] == "when" {
		k = k[2:]
	}
	switch {
	case len(k) == 4 && (k[0] == "units" || k[0] == "regions"):
		return true
	case len(k) == 3 && slices.Contains(flatSections, k[0]):
		return true
	}
	return false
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
