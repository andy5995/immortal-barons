package mod

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/andy5995/immortal-barons/internal/game"
)

// decode.go — reading a mod's TOML strictly.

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
