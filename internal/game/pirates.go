package game

import "math"

// PirateFactions are the nine raidable pirate factions. Their strength is
// randomized per game (NOT an easiest-to-hardest ladder), so any faction can
// turn out the strongest.
// The three generic words (Humans, Barbarians, Sharks) are kept; the rest are
// IB-original names, mostly adapted from Devonian sea life — fitting, since the
// kept "Sharks" are themselves Devonian survivors — plus Nightjackals. BRE's
// distinctive faction names are its own creative expression, so we don't reuse
// them (clean-room — see the bre-gather skill's license notes).
var PirateFactions = []string{
	"Humans", "Barbarians", "Nightjackals", "Sharks", "Dunkleoids",
	"Trilobarians", "Raptorians", "Gorgonoids", "Ammonians",
}

// PirateFaction is a living pirate faction. It raids empires — carrying off one
// kind of holding at a time and being granted new regions by the game (it does
// not steal the victim's regions) — and grows the longer it is ignored, since
// nothing shrinks it but a player attacking it. Pirates never take bombers or
// carriers.
type PirateFaction struct {
	Name string
	Land int // regions it holds (game-granted on raids; capturable)
	Gold int64
	// The loot IS the army. BRE keeps no strength stat for a faction — see Defense.
	LootTroopers int
	LootJets     int
	LootTurrets  int
	LootTanks    int
	LootAgents   int
	// Forces is the pre-0.0.5 strength scalar, kept only so an old save loads.
	// Nothing reads it; seedPirates no longer sets it.
	Forces int `json:",omitempty"`
}

// Defense is what a faction fields when a player raids it, computed live from
// the loot it is sitting on: BINARY-VERIFIED as tanks + turrets/2 + troopers/3
// (BRE.OVR 0x3671b). A faction has no strength of its own — it fights with what it
// holds — its starting hoard plus what it stole — so draining it is what
// actually weakens a faction.
//
// Note this does NOT gate raiding: a raid on a player is not a battle (the
// steal path never reads these fields), so a faction beaten down to nothing
// still robs players and arms itself from the proceeds.
func (p *PirateFaction) Defense() int {
	return p.LootTanks + p.LootTurrets/2 + p.LootTroopers/3
}

// seedPirates creates the nine factions with a starting hoard, as the original
// does -- so raiding one pays from the first turn rather than only after players
// have been robbed for days.
//
// IB created them EMPTY until 2026-09-12, on the reasoning that the only writes
// to a faction record anywhere in the overlay are the raid-steal and
// raid-resolution paths. That search was sound and its conclusion wrong: the
// reset composes the records and writes them straight to GAME.TMP, so nothing
// else references the address a scan would look for. A search that comes up
// empty bounds what was searched, not what exists.
//
// The rolls are in balance_pirates.go, read out of the seeding loop.
func (w *World) seedPirates() {
	pr := w.pirateFigures()
	roll := func(n, cap int64) int64 {
		if n <= 0 {
			return 0
		}
		return min(int64(w.setupRng.Intn(int(n))), cap)
	}
	w.Pirates = make([]PirateFaction, len(pr.Names))
	for i, name := range pr.Names {
		w.Pirates[i] = PirateFaction{
			Name:         name,
			LootTroopers: int(roll(pr.SeedTroopers, pr.CapTroopers)),
			LootTanks:    int(roll(pr.SeedTanks, pr.CapTanks)),
			LootJets:     int(roll(pr.SeedJets, pr.CapJets)),
			LootTurrets:  int(roll(pr.SeedTurrets, pr.CapTurrets)),
			Land:         int(roll(pr.SeedRegions, pr.CapRegions)),
		}
		// Two draws multiplied, as the original does it: the product is what
		// makes a rich faction rare rather than a flat one-in-N.
		w.Pirates[i].Gold = min(pr.SeedGoldBase+roll(pr.SeedGoldRoll, math.MaxInt64)*roll(pr.SeedGoldRoll, math.MaxInt64), pr.CapGold)
	}
}

// SyncPirateNames makes the factions carry the names the rules give them, so
// the rules are the one source of the displayed name. A mod loaded or reloaded
// after the factions exist (a repair, -reload-mods) changes them here.
func (w *World) SyncPirateNames() {
	names := w.pirateFigures().Names
	if len(names) != len(w.Pirates) {
		return
	}
	for i := range w.Pirates {
		w.Pirates[i].Name = names[i]
	}
}

// battleLoss is a percentage casualty, rounded as BRE rounds it.
func battleLoss(have, pct int) int { return int(int64(have) * int64(pct) / 100) }

// EnsurePirates seeds the factions after loading a save that predates them, and
// again if the sysop turns pirates back on. Turning them OFF leaves the factions'
// records alone rather than emptying them, so a faction keeps whatever it had
// stolen and the switch is reversible.
//
// It seeds only when there are NO factions, so a world created before the
// starting hoard existed is not retrofitted: its nine factions stay as they are
// and go on accumulating from raids. That is deliberate — handing every running
// league's pirates an army overnight would rewrite the balance of games already
// in progress — but it does mean the hoard reaches an existing game only on a
// -reset.
func (w *World) EnsurePirates() {
	if !w.Config.Pirates || len(w.Pirates) != 0 {
		return
	}
	// NAMES ONLY, no hoard. This runs from the store's repair pass, which fires
	// on every reload — so seeding random hoards here would hand the factions a
	// different army on every transaction, and one seeded during a read-only
	// transaction is never saved: the Attack Pirates screen would show a
	// different strength each time it was drawn until some write happened to
	// commit one. It was idempotent before only because the empty seed was.
	//
	// It is also the right answer on its own terms: this path exists to migrate
	// a save that predates the factions, and such a game is already under way.
	// Only a fresh game gets the hoard (seedPirates, from initFreshGame) — and
	// that is now the ONLY caller of seedPirates, just as the store's repair
	// pass is the only caller of this, so neither path can drift into the
	// other's job without someone noticing.
	names := w.pirateFigures().Names
	w.Pirates = make([]PirateFaction, len(names))
	for i, name := range names {
		w.Pirates[i] = PirateFaction{Name: name}
	}
}

// pirateTake is how much of a holding of size `have` a single raid carries
// off: BRE's min(have div 33, 24000 + Random(1000)). Both halves are read from
// the binary and confirmed against captures — six trooper notices reproduce
// have/33 exactly, and the three largest takes seen (24,048 / 24,415 / 24,546)
// are the jittered cap rather than a flat ceiling.
func (w *World) pirateTake(have int64) int64 {
	pr := w.pirateFigures()
	t := have / pr.RaidTakeDivisor
	if cap := pr.RaidCapBase + int64(w.rng.Intn(int(pr.RaidCapJitter))); t > cap {
		t = cap
	}
	return t
}

// pirateRaidChance is how many of the twenty faces of BRE's die let a raid
// through: regions/1200 + 2, held to 6. A big realm is a bigger target — the
// figure is 3-in-20 for a realm of any modest size and tops out at 7-in-20.
func (w *World) pirateRaidChance(e *Empire) int {
	pr := w.pirateFigures()
	return int(min(int64(e.Land)/pr.RaidRegionsPerStep+pr.RaidChanceBase, pr.RaidChanceCap))
}

// maybePirateRaid gives one empire its per-turn exposure to pirates (#21 — BRE
// rolls this per turn, not once a day). New-realm protection wards it off.
// Called from PlayTurn so it applies uniformly to human and AI empires; a human
// victim's notice surfaces at the next turn's income (BRE's "since your last
// play" timing).
//
// BRE writes the retry as a recursive call to its own entry point, so the loop
// below is that recursion flattened: roll, maybe raid, then a 1-in-10 roll to
// go round again with a freshly picked faction. A missed roll reaches the
// retry; a raid that took nothing does not.
func (w *World) maybePirateRaid(e *Empire) {
	if !w.Config.Pirates || !e.Alive || e.Protection > 0 || len(w.Pirates) == 0 {
		return
	}
	if b := w.rules().Pirates; b != nil {
		orders, err := w.askPirateBrain(b, e)
		w.Tally.script("pirates", err)
		if err == nil {
			for _, o := range orders {
				w.pirateRaid(o.Slot, e, pirateDraw{Spoil: o.Spoil, FromMarket: o.FromMarket, Share: o.Share, Land: o.Land})
			}
			return
		}
		b.Failed(err)
	}
	for {
		faction := w.rng.Intn(len(w.Pirates))
		// A raid that takes nothing ends the routine: no regions, no notice and
		// no retry (BRE.OVR 0x35f9b). A missed chance roll still reaches the
		// retry (0x35df7).
		if w.rng.Intn(int(w.pirateFigures().RaidChanceOutOf)) <= w.pirateRaidChance(e) &&
			w.pirateRaidVictim(faction, e) == 0 {
			return
		}
		if w.rng.Intn(PirateRaidRetryOutOf) != 0 {
			return
		}
	}
}

// PirateSpoil names the one kind of thing a raid carried off, in the order
// BRE's own name table lists them (BRE.OVR, right after " has captured ").
type PirateSpoil int

const (
	SpoilTroopers PirateSpoil = iota
	SpoilJets
	SpoilTurrets
	SpoilTanks
	SpoilGold
	SpoilAgents
)

// PirateSpoils is every spoil, in PirateSpoil order.
func PirateSpoils() []PirateSpoil {
	var out []PirateSpoil
	for s := SpoilTroopers; s <= SpoilAgents; s++ {
		out = append(out, s)
	}
	return out
}

// loot is the faction's hoard of s and the cap it is held to, or nil for gold,
// which a faction keeps as Gold.
func (p *PirateFaction) loot(s PirateSpoil, pr *PirateRules) (*int, int64) {
	switch s {
	case SpoilTroopers:
		return &p.LootTroopers, pr.CapTroopers
	case SpoilJets:
		return &p.LootJets, pr.CapJets
	case SpoilTurrets:
		return &p.LootTurrets, pr.CapTurrets
	case SpoilTanks:
		return &p.LootTanks, pr.CapTanks
	case SpoilAgents:
		return &p.LootAgents, pr.CapAgents
	}
	return nil, 0
}

// pirateDraw is one face of BRE's sixteen-sided raid die: what the raid takes,
// and whether it comes out of the victim's own inventory or its Trading Market
// listing.
//
// Share and Land, when set, size a scripted raid: the percent of a normal
// raid's take and the regions granted. Nil leaves them to the usual roll.
type pirateDraw struct {
	Spoil      PirateSpoil
	FromMarket bool
	Share      *int
	Land       *int
}

// pirateSpoilWeights is BRE's draw for what a raid takes: one Random(16) over
// an eleven-way ladder that lands on a single field (BRE.OVR at 0x35e30). Each
// unit type appears three times and gold and agents twice, so the four unit
// types are 3/16 each and gold and agents 2/16. This is why 35 raid notices
// across five captures never name two things: a raid takes ONE, not a slice of
// everything.
//
// **Faces 11-15 target the Trading Market listing, not the inventory** — the
// ladder's second field per unit type is the market's For Sale slot. Proven by
// driving BRE: listing 73 of 100 troopers wrote 73 to record +0x211 (the raid's
// bucket-11 field) and left 27 at +0x76 (bucket 0/1). So escrowing military
// does NOT hide it from pirates; it moves 5 of the 16 faces onto the escrow.
var pirateSpoilWeights = [16]pirateDraw{
	{Spoil: SpoilTroopers}, {Spoil: SpoilTroopers},
	{Spoil: SpoilJets}, {Spoil: SpoilJets},
	{Spoil: SpoilTurrets}, {Spoil: SpoilTurrets},
	{Spoil: SpoilTanks}, {Spoil: SpoilTanks},
	{Spoil: SpoilGold}, {Spoil: SpoilGold},
	{Spoil: SpoilAgents},
	{Spoil: SpoilTroopers, FromMarket: true},
	{Spoil: SpoilJets, FromMarket: true},
	{Spoil: SpoilTurrets, FromMarket: true},
	{Spoil: SpoilTanks, FromMarket: true},
	{Spoil: SpoilAgents, FromMarket: true},
}

// Good is the table row a spoil takes from, and nil for gold — which is not a
// holding anyone trades. Both the raid's own bookkeeping and the front-end's
// wording go through here, so the enum and the names cannot fall out of step.
func (s PirateSpoil) Good() *Good {
	switch s {
	case SpoilTroopers:
		return Trooper
	case SpoilJets:
		return Jet
	case SpoilTurrets:
		return Turret
	case SpoilTanks:
		return Tank
	case SpoilAgents:
		return Agent
	}
	return nil
}

// Label is what a raid notice calls the spoil, in English for the front-end to
// translate.
func (s PirateSpoil) Label() string {
	if g := s.Good(); g != nil {
		return g.Plural
	}
	return "Gold"
}

// marketGood is the Trading Market good a spoil is listed under, or "" for gold
// (which is not traded).
func (s PirateSpoil) marketGood() string {
	if g := s.Good(); g != nil {
		return g.Singular
	}
	return ""
}

// PirateHit is one raid notice: the faction, what it took, and how much. The
// front-end owns the wording and the faction's color, so the engine stores the
// parts rather than a sentence.
//
// Slot is the faction's index in World.Pirates. The color BRE paints a faction
// belongs to its SLOT, not its name (PIRATECOLOR is indexed by faction number),
// so the front-end must not look the color up by name — a world seeded under
// different faction names would find no match and fall back to plain body text.
type PirateHit struct {
	Faction string
	Slot    int
	Spoil   PirateSpoil
	Amount  int64
}

// pirateRaidVictim carries off a share of ONE of v's holdings into p's hoard
// and grows p; the game grants it new regions rather than taking v's. All
// holdings are clamped to their caps. Bombers and carriers are never a target —
// they are absent from BRE's name table.
func (w *World) pirateRaidVictim(slot int, v *Empire) int64 {
	return w.pirateRaid(slot, v, pirateSpoilWeights[w.rng.Intn(len(pirateSpoilWeights))])
}

// pirateRaid carries out one raid by faction slot on v, taking what draw names.
// The built-in roll and a mod's PirateBrain both end here.
//
// It returns what the raid took. A raid that takes nothing aborts before it
// grants any land and sends no notice (BRE.OVR 0x35f9b); only a scripted order
// that names its own land still grants it.
func (w *World) pirateRaid(slot int, v *Empire, draw pirateDraw) int64 {
	p := &w.Pirates[slot]

	// A market face drains the victim's listing instead of its inventory. Gold
	// is not traded, so it has no market face.
	var src *int
	if draw.FromMarket {
		if l := w.marketListing(v.Name, draw.Spoil.marketGood()); l != nil {
			src = &l.Qty
		}
	} else if g := draw.Spoil.Good(); g != nil {
		src = g.Count(v)
	}

	pr := w.pirateFigures()
	var took int64
	if draw.Spoil == SpoilGold {
		took = w.sizedTake(v.Gold, draw)
		v.Gold -= took
		p.Gold = bank(p.Gold, mulSat(took, pr.RaidKeepMult), pr.CapGold)
	} else if src != nil {
		took = w.sizedTake(int64(*src), draw)
		*src -= int(took)
		if hoard, cap := p.loot(draw.Spoil, pr); hoard != nil {
			*hoard = int(bank(int64(*hoard), mulSat(took, pr.RaidKeepMult), cap))
		}
	}
	w.Tally.raid(draw.Spoil, took)
	if took == 0 && draw.Land == nil {
		return 0
	}
	var land int64
	if draw.Land != nil {
		land = int64(*draw.Land)
	} else if pr.RaidLandMax > 0 {
		land = int64(w.rng.Intn(int(pr.RaidLandMax)))
	}
	p.Land = int(bank(int64(p.Land), land, pr.CapRegions))

	// Only humans read the notice; the raid itself still hits AI victims.
	if v.Owner != "" && took > 0 {
		v.PirateHits = append(v.PirateHits, PirateHit{Faction: p.Name, Slot: slot, Spoil: draw.Spoil, Amount: took})
	}
	return took
}

// sizedTake is pirateTake, cut to a scripted raid's share when it names one.
// The draw is made either way, so a share changes the figure and not the stream.
func (w *World) sizedTake(have int64, draw pirateDraw) int64 {
	t := w.pirateTake(have)
	if draw.Share != nil {
		t = scaleShare(t, *draw.Share)
	}
	return t
}

// raidLoot is the "You took" tally, in BRE's order: Gold, Regions, Agents,
// Troopers, Jets, Turrets, Tanks. A field that came to zero is left out, Gold
// included -- over thirty captured tallies show both ("You took 13 Regions, 75
// Troopers, ...", "You took 10k Gold, 3 Regions, 19k Jets, ...").
//
// EVERY field is shortened (numfmt.Short), gold and unit counts alike — the
// original's raid line runs "You took 111k Gold, 5 Regions, 8568 Agents, ...
// 13k Turrets", shortening each one past 10,000 and leaving the rest bare.
// Its launch_pirate_raid reaches the same helper the score table's Score and
// Net Worth columns use. The list is joined in the reader's language (listIn).
func raidLoot(gold int64, regions, troopers, jets, turrets, tanks, agents int) []Msg {
	var parts []Msg
	if gold > 0 {
		parts = append(parts, say("{n} Gold", "n", short(gold)))
	}
	if regions > 0 {
		parts = append(parts, sayN("{n} Region", "{n} Regions", "n", "n", short(regions)))
	}
	for _, u := range []struct {
		g *Good
		n int
	}{{Agent, agents}, {Trooper, troopers}, {Jet, jets}, {Turret, turrets}, {Tank, tanks}} {
		if u.n > 0 {
			parts = append(parts, counted(u.g, short(u.n)))
		}
	}
	return parts
}

// raidWinLines and raidFailLines are the headlines a raid may draw, picked at
// random so a player raiding the same faction all day is not told the same
// sentence every time. The first of each is BRE's own, verbatim from BRE.OVR;
// the rest are IB's, kept to its register and near enough its length that no one
// line stands out as the "real" one — and short enough not to force a wrap.
var raidWinLines = []string{
	msgid("Your efforts against {who} have brought you success!"),
	msgid("Your forces broke the {who} and came home loaded."),
	msgid("The {who} scattered before your assault."),
	msgid("You overran the {who}."),
	msgid("The {who} could not hold what they had taken."),
}

var raidFailLines = []string{
	msgid("You could not successfully raid {who}."),
	msgid("Your raid on the {who} came to nothing."),
	msgid("The {who} drove your forces back."),
	msgid("Your attack on the {who} was beaten off."),
	msgid("The {who} held against everything you sent."),
}

// raidWin renders a winning raid under an already-chosen headline (the caller
// owns the RNG). The losses line is BRE's, printed on a win too; see the note at
// the call site.
func raidWin(headline Msg, loot []Msg, losses []fieldedLoss) Msg {
	// No capture shows a win against a faction holding nothing, so what BRE
	// prints then is not known; IB leaves the tally out rather than print an
	// empty "You took .".
	var took Msg
	if len(loot) > 0 {
		took = say("You took {l}.", "l", loot)
	}
	return lines(headline, took, raidLostLine(losses))
}

// raidLosses pairs what a raid committed of each type with what it lost.
func raidLosses(troopers, jets, tanks, tLost, jLost, kLost int) []fieldedLoss {
	return []fieldedLoss{{Trooper, troopers, tLost}, {Jet, jets, jLost}, {Tank, tanks, kLost}}
}

// raidLostLine is the "You lost" tally. A type sent shows its loss, 0 included;
// one the player sent none of is left out, where BRE prints it ("and 0 Tanks").
// Empty when nothing was sent, which the menu refuses but a clamp to a
// concurrently emptied realm can still reach.
func raidLostLine(losses []fieldedLoss) Msg {
	l := fieldedList(losses, short[int])
	if len(l) == 0 {
		return Msg{}
	}
	return say("You lost {l}.", "l", l)
}

// raidOffense is a raiding force's strength against a faction's Defense.
func raidOffense(troopers, jets, tanks int) int { return troopers/2 + jets + tanks*2 }

// RaidFaction resolves a player's attack on a pirate faction. The attacker
// commits troopers/jets/tanks (each clamped to what it owns); its strength is
// troopers/2 + jets + tanks*2 against the faction's Defense, and it wins on
// strictly greater. BINARY-VERIFIED shape (BRE.OVR 0x366e5 and 0x3671b).
//
// BOTH sides take casualties whichever way it goes, then a win hands back a
// third of the faction's gold, regions, agents and troopers and a quarter of
// its jets, turrets and tanks — so draining a fat faction takes several hits.
// The report names the loot; capturedLand is the number of regions won (0 on a
// loss or against a landless faction), which the caller lets the player allocate
// by type through the same picker a Regular Attack uses (#21). The land is
// parked untyped on PendingRegions here, in the raid's own save, and the picker
// types it.
func (w *World) RaidFaction(a *Empire, faction, troopers, jets, tanks int) (report Msg, capturedLand int) {
	if faction < 0 || faction >= len(w.Pirates) {
		return say("There are no pirates by that name."), 0
	}
	p := &w.Pirates[faction]

	troopers = min(max(troopers, 0), a.Troopers)
	jets = min(max(jets, 0), a.Jets)
	tanks = min(max(tanks, 0), a.Tanks)

	offense := raidOffense(troopers, jets, tanks)
	defense := p.Defense()

	// Both sides pay, win or lose: BRE charges the attacker a slice of what it
	// committed and the faction a slice of what it holds BEFORE testing who won
	// (BRE.OVR 0x367ad-0x369ff, the losses are straight-line above the compare).
	pr := w.pirateFigures()
	attackerLoss := func() int { return w.rng.Intn(int(pr.AttackerLossJitter)) + int(pr.AttackerLossMin) }
	defenderLoss := func() int { return w.rng.Intn(int(pr.DefenderLossJitter)) + int(pr.DefenderLossMin) }
	tLost := battleLoss(troopers, attackerLoss())
	jLost := battleLoss(jets, attackerLoss())
	kLost := battleLoss(tanks, attackerLoss())
	a.Troopers -= tLost
	a.Jets -= jLost
	a.Tanks -= kLost
	losses := raidLosses(troopers, jets, tanks, tLost, jLost, kLost)
	p.LootTroopers -= battleLoss(p.LootTroopers, defenderLoss())
	p.LootJets -= battleLoss(p.LootJets, defenderLoss())
	p.LootTanks -= battleLoss(p.LootTanks, defenderLoss())

	if offense > defense {
		// A win hands back a third of the faction's gold, regions, agents and
		// troopers and a quarter of its jets, turrets and tanks (BRE.OVR
		// 0x36bd3 onward: f09 divides by 3 or 4 per field). Confirmed against
		// three consecutive raids on one faction in cap/kde3-01.cap, where the
		// untouched-by-combat fields decay by exactly 2/3 (gold, agents) and
		// exactly 3/4 (turrets).
		gotT := p.LootTroopers / int(pr.ReclaimDivMain)
		gotJ := p.LootJets / int(pr.ReclaimDivArmour)
		gotU := p.LootTurrets / int(pr.ReclaimDivArmour)
		gotK := p.LootTanks / int(pr.ReclaimDivArmour)
		gotA := p.LootAgents / int(pr.ReclaimDivMain)
		gotG := p.Gold / pr.ReclaimDivMain
		gotLand := p.Land / int(pr.ReclaimDivMain)

		p.LootTroopers -= gotT
		p.LootJets -= gotJ
		p.LootTurrets -= gotU
		p.LootTanks -= gotK
		p.LootAgents -= gotA
		p.Gold -= gotG
		p.Land -= gotLand

		// Saturating: a realm near MaxUnits must not wrap on a win, and a mod
		// can make the faction's hoard as large as a billion.
		a.Troopers = addUnits(a.Troopers, gotT)
		a.Jets = addUnits(a.Jets, gotJ)
		a.Turrets = addUnits(a.Turrets, gotU)
		a.Tanks = addUnits(a.Tanks, gotK)
		a.Agents = addUnits(a.Agents, gotA)
		w.creditGold(a, gotG, say("reclaimed pirate loot"))
		a.PendingRegions = addUnits(a.PendingRegions, gotLand)
		capturedLand = gotLand
		addScore(a, PirateScoreBase+w.rng.Intn(PirateScoreRoll))
		w.postPirateNews(a, p.Name, true)
		// BRE's wording, verbatim from BRE.OVR ("Your efforts against ",
		// " have brought you success!", "You took ", "You lost "). Three short
		// lines rather than IB's old single sentence — though a full tally can
		// still pass 80 columns, because BRE abbreviates gold ("78k Gold") where
		// IB prints the figure, so the display still wraps it.
		//
		// The third line is the attacker's own casualties, which BRE prints on a
		// win too — a winning raid is not free there (#119).
		headline := say(raidWinLines[w.rng.Intn(len(raidWinLines))], "who", p.Name)
		return raidWin(headline, raidLoot(gotG, gotLand, gotT, gotJ, gotU, gotK, gotA), losses), capturedLand
	}

	// A failed raid costs no Score: launch_pirate_raid has ONE Score site and it
	// is the award. The penalty here was IB's own.
	w.postPirateNews(a, p.Name, false)
	return lines(say(raidFailLines[w.rng.Intn(len(raidFailLines))], "who", p.Name),
		raidLostLine(losses)), 0
}
