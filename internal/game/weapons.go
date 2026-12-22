package game

// weapons.go — the sysop's switch for each weapon (#362), IB's own.

// WeaponsOff names the weapons the sysop has taken out of the game. It holds
// what is OFF, so a config.json or a ruleset without it means every weapon is
// on. A weapon is usable only while this and the group switch over it (Missile
// Ops, Bombing Ops) both allow it. The S3-Sabre and the Gooie Kablooie have
// settings of their own.
type WeaponsOff struct {
	Nuclear    bool `json:",omitempty"` // on this planet and between planets
	Chemical   bool `json:",omitempty"` // likewise
	Biological bool `json:",omitempty"` // fired on this planet only
	BombFood   bool `json:",omitempty"`
	BombMarket bool `json:",omitempty"`
	BombRoutes bool `json:",omitempty"`
	Undermine  bool `json:",omitempty"`
}

// Op reports whether an interplanetary Special Operation is off.
func (o WeaponsOff) Op(op SpecialOp) bool {
	switch op {
	case OpNuclear:
		return o.Nuclear
	case OpChemical:
		return o.Chemical
	case OpBombFood:
		return o.BombFood
	case OpBombMarket:
		return o.BombMarket
	case OpBombRoutes:
		return o.BombRoutes
	case OpUndermine:
		return o.Undermine
	}
	return false
}

// Strike reports whether a missile fired on the same planet is off.
func (o WeaponsOff) Strike(kind EffectKind) bool {
	switch kind {
	case EffectNuclear:
		return o.Nuclear
	case EffectChemical:
		return o.Chemical
	case EffectBiological:
		return o.Biological
	}
	return false
}

// SpecialOpDisabled is the refusal for a Special Operation the sysop's settings
// take out of the game, or nil when op may be sent.
func (w *World) SpecialOpDisabled(op SpecialOp) error {
	switch {
	case isMissileOp(op) && !w.Config.MissileOps:
		return ErrMissileOpsDisabled
	case !isMissileOp(op) && !w.Config.BombingOps:
		return ErrBombingOpsDisabled
	case op == OpSabre && w.Config.SabreHandling == SabreNone:
		return ErrSabreDisabled
	case w.Config.WeaponsOff.Op(op):
		return ErrWeaponDisabled
	}
	return nil
}
