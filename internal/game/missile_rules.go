package game

import "github.com/andy5995/immortal-barons/internal/numfmt"

// MissileRules are what each missile costs and how often it misfires: the three
// fired on the same planet, and the nuclear and chemical missiles sent to
// another planet. What a missile does when it lands is Rules.Attacks; this is
// whether it lands and what it costs.
//
// The local missiles never misfire in the base rules. The arriving ones keep
// the original's one in MissileMisfireOdds, and with these base figures draw
// the same die they always have. The S3-Sabre is not here: it keeps the base
// price and roll.
type MissileRules struct {
	// Prices, in gold per region, per million people (the original's
	// population unit) or per trooper the target holds. A local price is held
	// under StrikeCostCap, an interplanetary one between IPMissileCostMin and
	// IPMissileCostMax.
	NuclearPerRegion                        int64
	ChemicalPerPop, ChemicalPerRegion       int64
	BiologicalPerTrooper, BiologicalPerPop  int64
	BiologicalPerRegion                     int64
	IPNuclearPerRegion, IPChemicalPerRegion int64
	Nuclear, Chemical, Biological           Misfire
	IPNuclear, IPChemical                   Misfire
}

// Misfire is a missile's odds of failing: Chance in OutOf. A missile that
// misfires costs its gold and leaves the target untouched.
type Misfire struct{ Chance, OutOf int }

func baseMissileRules() MissileRules {
	never := Misfire{0, LocalMisfireOutOf}
	arriving := Misfire{MissileMisfireChance, MissileMisfireOdds}
	return MissileRules{
		NuclearPerRegion:     NukeCostPerRegion,
		ChemicalPerPop:       ChemCostPerPop,
		ChemicalPerRegion:    ChemCostPerRegion,
		BiologicalPerTrooper: BioCostPerTrooper,
		BiologicalPerPop:     BioCostPerPop,
		BiologicalPerRegion:  BioCostPerRegion,
		IPNuclearPerRegion:   IPNukeGoldPerRegion,
		IPChemicalPerRegion:  IPChemGoldPerRegion,
		Nuclear:              never, Chemical: never, Biological: never,
		IPNuclear: arriving, IPChemical: arriving,
	}
}

// local is the misfire odds of the local missile kind.
func (m MissileRules) local(kind EffectKind) Misfire {
	switch kind {
	case EffectNuclear:
		return m.Nuclear
	case EffectChemical:
		return m.Chemical
	case EffectBiological:
		return m.Biological
	}
	return Misfire{}
}

// arriving is the receiving board's misfire odds for an arriving op.
func (m MissileRules) arriving(op SpecialOp) Misfire {
	switch op {
	case OpNuclear:
		return m.IPNuclear
	case OpChemical:
		return m.IPChemical
	}
	return Misfire{MissileMisfireChance, MissileMisfireOdds}
}

// misfires rolls f. A chance of 0 draws nothing, so a missile that cannot
// misfire leaves the random sequence as it was.
func (w *World) misfires(f Misfire) bool {
	return f.Chance > 0 && w.rng.Intn(f.OutOf) < f.Chance
}

// Limits for the missile figures. A price times a realm's count is worked in
// int64 and then clamped by the missile's own cap.
const (
	ModMissilePriceMax = 1_000_000
	ModMissileOutOfMax = 1_000
)

// MissileField is one figure of MissileRules as a mod names it (see Field).
type MissileField = Field[MissileRules]

func missilePrice(key, desc string, p func(*MissileRules) *int64) MissileField {
	return MissileField{Key: key, Min: 0, Max: ModMissilePriceMax, Wide: true,
		Get:  func(m MissileRules) int64 { return *p(&m) },
		Set:  func(m *MissileRules, v int64) { *p(m) = v },
		Desc: desc}
}

// missileMisfire is the two keys of one missile's misfire odds, named
// <prefix>_misfire_out_of and <prefix>_misfire_chance.
func missileMisfire(prefix, what string, f func(*MissileRules) *Misfire) []MissileField {
	return []MissileField{
		{Key: prefix + "_misfire_out_of", Min: 1, Max: ModMissileOutOfMax,
			Get:  func(m MissileRules) int64 { return int64(f(&m).OutOf) },
			Set:  func(m *MissileRules, v int64) { f(m).OutOf = int(v) },
			Desc: "Faces of the die rolled for each " + what + "."},
		{Key: prefix + "_misfire_chance", Min: 0, Max: ModMissileOutOfMax, Paired: true,
			Get:  func(m MissileRules) int64 { return int64(f(&m).Chance) },
			Set:  func(m *MissileRules, v int64) { f(m).Chance = int(v) },
			Desc: "How many of those faces make it fail. 0 means it never fails. At most `" + prefix + "_misfire_out_of`."},
	}
}

// missileMisfires are the misfire odds a mod can set, by key prefix.
var missileMisfires = []struct {
	prefix, what string
	f            func(*MissileRules) *Misfire
}{
	{"nuclear", "same-planet nuclear missile", func(m *MissileRules) *Misfire { return &m.Nuclear }},
	{"chemical", "same-planet chemical missile", func(m *MissileRules) *Misfire { return &m.Chemical }},
	{"biological", "same-planet biological missile", func(m *MissileRules) *Misfire { return &m.Biological }},
	{"ip_nuclear", "nuclear missile arriving from another planet, before SDI and the target's turrets", func(m *MissileRules) *Misfire { return &m.IPNuclear }},
	{"ip_chemical", "chemical missile arriving from another planet, before SDI and the target's tanks", func(m *MissileRules) *Misfire { return &m.IPChemical }},
}

// MissileFields are the figures a mod can set under [missiles], in the order
// -print-base-mod writes them and validation reports them.
var MissileFields = func() []MissileField {
	local := " The price never passes " + numfmt.Comma(StrikeCostCap) + "."
	remote := " The price stays between " + numfmt.Comma(IPMissileCostMin) + " and " + numfmt.Comma(IPMissileCostMax) + "."
	out := []MissileField{
		missilePrice("nuclear_price_per_region", "Gold a same-planet nuclear missile costs for each region the target holds."+local,
			func(m *MissileRules) *int64 { return &m.NuclearPerRegion }),
		missilePrice("chemical_price_per_million_people", "Gold a same-planet chemical missile costs for each million people the target holds, added to its region price.",
			func(m *MissileRules) *int64 { return &m.ChemicalPerPop }),
		missilePrice("chemical_price_per_region", "Gold a same-planet chemical missile costs for each region the target holds."+local,
			func(m *MissileRules) *int64 { return &m.ChemicalPerRegion }),
		missilePrice("biological_price_per_trooper", "Gold a same-planet biological missile costs for each trooper the target holds, added to its other two prices.",
			func(m *MissileRules) *int64 { return &m.BiologicalPerTrooper }),
		missilePrice("biological_price_per_million_people", "Gold a same-planet biological missile costs for each million people the target holds.",
			func(m *MissileRules) *int64 { return &m.BiologicalPerPop }),
		missilePrice("biological_price_per_region", "Gold a same-planet biological missile costs for each region the target holds."+local,
			func(m *MissileRules) *int64 { return &m.BiologicalPerRegion }),
		missilePrice("ip_nuclear_price_per_region", "Gold a nuclear missile sent to another planet costs for each region the target holds."+remote,
			func(m *MissileRules) *int64 { return &m.IPNuclearPerRegion }),
		missilePrice("ip_chemical_price_per_region", "Gold a chemical missile sent to another planet costs for each region the target holds."+remote,
			func(m *MissileRules) *int64 { return &m.IPChemicalPerRegion }),
	}
	for _, s := range missileMisfires {
		out = append(out, missileMisfire(s.prefix, s.what, s.f)...)
	}
	return out
}()

func (r *Rules) validateMissiles(bad func(format string, a ...any)) {
	m := r.Missiles
	validateFields(MissileFields, m, bad) // each chance is checked below
	for _, s := range missileMisfires {
		if f := *s.f(&m); f.Chance < 0 || f.Chance > f.OutOf {
			bad("%s_misfire_chance %d is outside 0 to %s_misfire_out_of (%d)", s.prefix, f.Chance, s.prefix, f.OutOf)
		}
	}
}
