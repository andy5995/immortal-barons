package game

import (
	"reflect"
	"testing"
)

// fillAll sets every exported field reachable from v to a non-zero value, one
// level deep into a self-containing type, so a reset that kept something it
// should not cannot hide behind a field that was zero anyway.
func fillAll(v reflect.Value, path map[reflect.Type]bool) {
	switch v.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(7)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(7)
	case reflect.Float32, reflect.Float64:
		v.SetFloat(7)
	case reflect.Bool:
		v.SetBool(true)
	case reflect.String:
		v.SetString("x")
	case reflect.Slice:
		el := reflect.New(v.Type().Elem()).Elem()
		fillAll(el, path)
		v.Set(reflect.Append(reflect.MakeSlice(v.Type(), 0, 1), el))
	case reflect.Map:
		m := reflect.MakeMap(v.Type())
		k, e := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		fillAll(k, path)
		fillAll(e, path)
		m.SetMapIndex(k, e)
		v.Set(m)
	case reflect.Pointer:
		if path[v.Type().Elem()] {
			return
		}
		v.Set(reflect.New(v.Type().Elem()))
		fillAll(v.Elem(), path)
	case reflect.Struct:
		if path[v.Type()] {
			return
		}
		path[v.Type()] = true
		defer delete(path, v.Type())
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				fillAll(v.Field(i), path)
			}
		}
	}
}

// A reset erases every field the save holds, including one added after this
// test was written, and brings it back exactly as a brand-new world has it.
// The fields the save does not hold (json:"-") are read from their own files
// and are left alone.
func TestResetErasesEverythingSaved(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Pirates = false // seeding draws the RNG, which the fill leaves elsewhere
	fresh := NewWorldSeed(cfg, 1)

	w := NewWorldSeed(cfg, 1)
	v := reflect.ValueOf(w).Elem()
	for i := range v.NumField() {
		if v.Type().Field(i).IsExported() {
			fillAll(v.Field(i), map[reflect.Type]bool{})
		}
	}
	w.Config = cfg
	// The filled rule set would price the reset's fresh market; a fresh world
	// plays the base rules, which is what nil means.
	w.Rules = nil
	mods, pending := w.Mods, w.PendingLeagueReset
	unsaved := map[string]any{}
	for i := range v.NumField() {
		if f := v.Type().Field(i); f.IsExported() && f.Tag.Get("json") == "-" {
			unsaved[f.Name] = v.Field(i).Interface()
		}
	}
	if len(unsaved) == 0 {
		t.Fatal("no World field is tagged json:\"-\"; the test is not looking at what it should")
	}
	w.Reset()

	fv, after := reflect.ValueOf(fresh).Elem(), reflect.ValueOf(w).Elem()
	for i := range after.NumField() {
		f := after.Type().Field(i)
		if !f.IsExported() {
			continue
		}
		got := after.Field(i).Interface()
		if f.Name == "Mods" {
			// A game's mods outlive a timed end of game; only a sysop reset,
			// which sets them before calling Reset, changes them (#202).
			if !reflect.DeepEqual(got, mods) {
				t.Errorf("Mods changed in a reset: %v, want %v kept", got, mods)
			}
			continue
		}
		if f.Name == "NextAttackID" {
			// Counting on keeps an old game's results off the new one's strikes.
			if got != 7 {
				t.Errorf("NextAttackID = %v after a reset, want 7 kept", got)
			}
			continue
		}
		if f.Name == "OwnGameBegan" {
			if _, ok := ParseStamp(w.OwnGameBegan); !ok {
				t.Errorf("OwnGameBegan = %q after a reset, want the time of it", w.OwnGameBegan)
			}
			continue
		}
		if f.Name == "PendingLeagueNumber" || f.Name == "PendingLeagueKey" {
			continue // kept with PendingLeagueReset, checked below
		}
		if f.Name == "PendingLeagueReset" {
			// A refused league order waits for a game that can play it, so it
			// outlives the game that was running when it came.
			if !reflect.DeepEqual(got, pending) {
				t.Errorf("PendingLeagueReset changed in a reset: %v, want %v kept", got, pending)
			}
			continue
		}
		if want, ok := unsaved[f.Name]; ok {
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s is not in the save, so a reset must leave it alone, but it changed", f.Name)
			}
			continue
		}
		if want := fv.Field(i).Interface(); !reflect.DeepEqual(got, want) {
			t.Errorf("%s survived a reset: %v, a new world has %v", f.Name, got, want)
		}
	}
}
