package game

// SDIRules are the figures of the SDI program (#361): what it costs to keep,
// how fast it can be funded, the strength the funding buys and what that
// strength does. The base values are the constants of balance_costs.go, where
// each one's provenance is.
//
// The strength is worked out from these whenever it is read (World.SDIStrength)
// and never stored, so a realm's shield is always the one the rules in force
// give it.
type SDIRules struct {
	// UpkeepPct is the upkeep each turn and AllowancePct the gold that may go
	// in, both percents of the funding. AllowanceMin and AllowanceMax hold the
	// allowance, and Step is the amount it goes in by. Gold.
	UpkeepPct, AllowancePct          int
	AllowanceMin, AllowanceMax, Step int64
	// StrengthLandDivisor and StrengthMax shape the strength: the square root
	// of funding / (StrengthLandDivisor x (regions + 1)), to at most
	// StrengthMax percent.
	StrengthLandDivisor int64
	StrengthMax         int
	// What a strength of 100 does to an attack arriving from another planet:
	// the percent it takes off the jets and the bombers, and its chance to shoot
	// down a missile. A lower strength does that share of it.
	JetReduction, BomberReduction, MissileIntercept int
}

func baseSDIRules() SDIRules {
	return SDIRules{
		UpkeepPct: SDIMaintPct, AllowancePct: SDISpendPct,
		AllowanceMin: SDIMinSpend, AllowanceMax: SDIMaxSpend, Step: SDIIncrement,
		StrengthLandDivisor: SDIStrengthLandDivisor, StrengthMax: SDIMax,
		JetReduction: SDIJetReductionPct, BomberReduction: SDIBomberReductionPct,
		MissileIntercept: SDIMissileInterceptPct,
	}
}

// strength is the shield percentage a program of funding gold buys a realm
// holding land regions. The square root is taken over integers: trunc(sqrt(x))
// is the largest n with n*n <= x, so flooring the division first cannot change
// the answer, and this stays exact on the 32-bit door builds where a float would
// not.
func (r SDIRules) strength(funding int64, land int) int {
	if funding <= 0 {
		return 0
	}
	per := funding / (r.StrengthLandDivisor * (int64(land) + 1))
	return int(min(int64(r.StrengthMax), isqrt(per)))
}

// Limits for the SDI figures. The strength and what it does are percents of at
// most 100, so a shield never takes more than all of a force. The allowance
// percent may pass 100, since a program may be let grow faster than it stands.
// The money figures are held well inside int64, and the step inside an int.
const (
	ModSDIPctMax       = 100
	ModSDIAllowanceMax = 1_000           // percent
	ModSDIGoldMax      = 100_000_000_000 // gold
	ModSDIStepMax      = 1_000_000_000   // gold
	ModSDIDivisorMax   = 1_000_000
)

// SDIField is one figure of SDIRules as a mod names it (see Field).
type SDIField = Field[SDIRules]

func sdiPct(key, desc string, limit int64, p func(*SDIRules) *int) SDIField {
	return SDIField{Key: key, Min: 0, Max: limit,
		Get:  func(r SDIRules) int64 { return int64(*p(&r)) },
		Set:  func(r *SDIRules, v int64) { *p(r) = int(v) },
		Desc: desc}
}

func sdiGold(key, desc string, lo, hi int64, paired bool, p func(*SDIRules) *int64) SDIField {
	return SDIField{Key: key, Min: lo, Max: hi, Wide: true, Paired: paired,
		Get:  func(r SDIRules) int64 { return *p(&r) },
		Set:  func(r *SDIRules, v int64) { *p(r) = v },
		Desc: desc}
}

// SDIFields are the figures a mod can set under [sdi], in the order
// -print-base-mod writes them and validation reports them.
var SDIFields = []SDIField{
	sdiPct("upkeep_pct", "Percent of the program's funding a realm pays each turn to keep it.", ModSDIPctMax,
		func(r *SDIRules) *int { return &r.UpkeepPct }),
	sdiPct("allowance_pct", "Percent of the program's funding, as it stood when the turn began, a realm may add in one turn.", ModSDIAllowanceMax,
		func(r *SDIRules) *int { return &r.AllowancePct }),
	sdiGold("allowance_min", "The allowance is never less than this much gold, so a new program can start. At least `funding_step`.", 1, ModSDIGoldMax, true,
		func(r *SDIRules) *int64 { return &r.AllowanceMin }),
	sdiGold("allowance_max", "The allowance is never more than this much gold. At least `allowance_min`.", 1, ModSDIGoldMax, true,
		func(r *SDIRules) *int64 { return &r.AllowanceMax }),
	sdiGold("funding_step", "Gold goes into the program only in multiples of this.", 1, ModSDIStepMax, false,
		func(r *SDIRules) *int64 { return &r.Step }),
	sdiGold("strength_land_divisor", "The program's strength in percent is the square root of `funding / (strength_land_divisor x (regions + 1))`. A higher figure makes every percent cost more.", 1, ModSDIDivisorMax, false,
		func(r *SDIRules) *int64 { return &r.StrengthLandDivisor }),
	sdiPct("strength_max", "The highest strength a program can reach, in percent.", ModSDIPctMax,
		func(r *SDIRules) *int { return &r.StrengthMax }),
	sdiPct("jet_reduction", "Percent of its jets' strength an attack from another planet loses to a program at 100% strength. At a lower strength it loses that share of it.", ModSDIPctMax,
		func(r *SDIRules) *int { return &r.JetReduction }),
	sdiPct("bomber_reduction", "The same for its bombers.", ModSDIPctMax,
		func(r *SDIRules) *int { return &r.BomberReduction }),
	sdiPct("missile_intercept", "Percent chance for a program at 100% strength to shoot down a missile from another planet. A lower strength has that share of the chance. Above 0, every realm has at least 1 chance in 100, even with no program. 0 shoots down none.", ModSDIPctMax,
		func(r *SDIRules) *int { return &r.MissileIntercept }),
}

func (r *Rules) validateSDI(bad func(format string, a ...any)) {
	s := r.SDI
	validateFields(SDIFields, s, bad) // the paired two are checked below
	if s.AllowanceMin < s.Step || s.AllowanceMin > ModSDIGoldMax {
		bad("allowance_min %d must be at least funding_step (%d) and at most %d", s.AllowanceMin, s.Step, int64(ModSDIGoldMax))
	}
	if s.AllowanceMax < s.AllowanceMin || s.AllowanceMax > ModSDIGoldMax {
		bad("allowance_max %d must be at least allowance_min (%d) and at most %d", s.AllowanceMax, s.AllowanceMin, int64(ModSDIGoldMax))
	}
}
