package game

import (
	"fmt"
	"strings"
	"time"
)

// roster.go — the planet's set of realms: generating a computer baron,
// admitting a caller, and taking a realm off the board again.

// AI baron names are built from a modifier x noun matrix rather than a fixed
// list, so a game can field far more distinct barons and the lineup varies
// game to game. The two single-word pools combine as "<modifier> <noun>"
// (e.g. "Crimson Horde"); ~24 x ~24 gives hundreds of gritty combinations.
var (
	aiNameModifiers = []string{
		"Crimson", "Iron", "Ashen", "Obsidian", "Void", "Rust", "Cinder", "Grim",
		"Ember", "Dread", "Storm", "Dust", "Salt", "Blood", "Frost", "Bone",
		"Shadow", "Molten", "Scarlet", "Onyx", "Thorn", "Gale", "Coal", "Ashfall",
	}
	aiNameNouns = []string{
		"Horde", "Dominion", "Clan", "Reavers", "Kings", "Pact", "Legion",
		"Marauders", "Barons", "Host", "Vanguard", "Coven", "Coil", "Wardens",
		"Raiders", "Syndicate", "Covenant", "Brood", "Vultures", "Jackals",
		"Corsairs", "Warband", "Conclave", "Sovereigns",
	}
)

// newAIName returns a "<modifier> <noun>" name not present in used, or ok=false
// only when every combination is taken. It tries random combinations first (via
// w.nameRng, so it is deterministic per seed and varied game to game), then
// falls back to a deterministic scan so the "pool exhausted" answer is exact.
func (w *World) newAIName(used map[string]bool) (string, bool) {
	for tries := 0; tries < 200; tries++ {
		name := aiNameModifiers[w.nameRng.Intn(len(aiNameModifiers))] + " " + aiNameNouns[w.nameRng.Intn(len(aiNameNouns))]
		if !used[strings.ToLower(name)] {
			return name, true
		}
	}
	for _, m := range aiNameModifiers {
		for _, n := range aiNameNouns {
			name := m + " " + n
			if !used[strings.ToLower(name)] {
				return name, true
			}
		}
	}
	return "", false
}

// addAIEmpire appends one AI empire (Owner "") with the standard AI starting
// setup and returns it, or nil when the planet has no free slot.
func (w *World) addAIEmpire(name string) *Empire {
	slot := w.freeSlot()
	if slot == 0 {
		return nil
	}
	e := w.newEmpire(name, "", w.Config, w.GameDay)
	e.Slot = slot
	e.Jets = AIStartJets * w.Config.StartingRegions / StartRegions
	e.Turrets = AIStartTurrets * w.Config.StartingRegions / StartRegions
	// Spread personalities evenly across the AI pool (#36) so a game gets a mix
	// of diplomats, balanced realms, and aggressors rather than all alike.
	e.AIProfile = aiProfiles[len(w.AIEmpires())%len(aiProfiles)]
	// Economic skill is rolled randomly (not cycled), so the sharp/dull split
	// varies game to game rather than being a fixed pattern.
	if w.rng.Intn(2) == 0 {
		e.AISkill = AISkillDull
	} else {
		e.AISkill = AISkillSharp
	}
	w.insertEmpire(e)
	return e
}

// AddAIEmpires injects up to n new AI barons into the live world, generating
// matrix names not already used by any existing empire (dead or alive,
// case-insensitive). It returns the count actually added, which is less than n
// when the planet runs out of slots or every name combination is taken.
//
// Barons and callers share the planet's PlanetSlots realms, and barons are
// seeded at reset, so they take their slots first and Max Players Per BBS
// bounds the callers within what is left.
//
// A league board gets none, ever, and adds none later: an inter-BBS game is
// played between the boards' human realms, and a computer baron would take a
// share of the planet's standing in a league it cannot be held accountable in.
// The guard is here rather than only in the editor so no path — reset, seeding,
// or a later injection — can slip one in. A test that wants barons on a league
// board asks for them by name, with AddLeagueAIEmpires.
func (w *World) AddAIEmpires(n int) int {
	if w.Config.IBBS {
		return 0
	}
	used := w.empireNames()
	added := 0
	for added < n {
		name, ok := w.newAIName(used)
		if !ok {
			break
		}
		if w.addAIEmpire(name) == nil {
			break // the planet is full
		}
		used[strings.ToLower(name)] = true
		added++
	}
	return added
}

// empireNames is the set of names in use, lowercased, dead realms included.
func (w *World) empireNames() map[string]bool {
	used := make(map[string]bool, len(w.Empires))
	for _, e := range w.Empires {
		used[strings.ToLower(e.Name)] = true
	}
	return used
}

func (w *World) newEmpire(name, owner string, cfg Config, day int) *Empire {
	// BRE's starting realm (verified from a live BRE new-empire screen): 15
	// regions — 2 Agricultural, 5 Desert, 5 Mountain, 3 Coastal — with 100
	// troopers, 1000 food, full morale, and no other units. Starting Regions
	// scales the land, troopers, food and gold by one factor; people are set by
	// startPeople instead, since population capacity does not scale with land.
	n := cfg.StartingRegions
	regions := startMix(n)
	e := &Empire{
		Name: name, Owner: owner, Alive: true,
		Gold:     StartGold * int64(n) / StartRegions,
		Food:     StartFood * n / StartRegions,
		Land:     regions.Total(),
		Regions:  regions,
		Troopers: StartTroopers * n / StartRegions, Tax: StartTax, Support: 100, Morale: 100,
		TurnsLeft: cfg.TurnsPerDay, Protection: cfg.ProtectionTurns,
		CreatedDay: day,
		// A new realm opens with one day's land allowance already granted, plus
		// whatever the sysop seeded the market with, so it can expand on day one
		// before its first Daily Land Creation arrives.
		LandAvailable: cfg.InitialMarketLand + cfg.LandPerDay,
		// The full pool goes to units, split so carrier output matches jet lift
		// (see DefaultProdTroopersPct); BRE defaults to 90% units, 10% gold.
		ProdTroopers: DefaultProdTroopersPct, ProdJets: DefaultProdJetsPct, ProdTurrets: DefaultProdTurretsPct,
		ProdBombers: DefaultProdBombersPct, ProdTanks: DefaultProdTanksPct, ProdCarriers: DefaultProdCarriersPct,
		ProdGold:        DefaultProdGoldPct,
		ProdInitialized: true, // so a player's later all-zero setting isn't overwritten
		Prefs:           DefaultPrefs(),
	}
	e.People = w.startPeople(e)
	return e
}

// startPeople is a new realm's population: the same share of its capacity
// that BRE's start holds (2000 of 2436, so it opens just under capacity and
// grows). Scaling the people with the land would not keep that share, because
// capacity carries a fixed base (PopCapBase) that does not scale; a 10,000-region
// realm would open 39% over capacity and shed people from its first turn.
// Held in int64: capacity times StartPeople passes 2^31 at the larger sizes.
func (w *World) startPeople(e *Empire) int {
	base := Empire{Regions: startMix(StartRegions), Support: e.Support, Tax: e.Tax}
	return int(int64(w.popCapacity(e)) * StartPeople / int64(max(1, w.popCapacity(&base))))
}

// ClampStartingRegions holds a Starting Regions value to its bounds, reading 0
// (a Config not built from DefaultConfig, or a league ruleset at the default)
// as StartRegions. Applied where the value enters a config, so every reader
// sees the figure the game plays by.
func ClampStartingRegions(n int) int {
	return min(max(n, StartRegions), MaxStartingRegions)
}

// startMix shares n regions out in BRE's 2/5/5/3 starting proportions by
// largest remainder: each type takes its floor, then the regions left over go
// one each to the largest fractions, earlier types winning ties. The total is
// always exactly n, and n = StartRegions gives BRE's mix.
func startMix(n int) RegionMix {
	var m RegionMix
	fields := [...]*int{&m.Agricultural, &m.Desert, &m.Mountain, &m.Coastal}
	parts := [...]int{StartAgricultural, StartDesert, StartMountain, StartCoastal}
	var rem [len(parts)]int
	left := n
	for i, p := range parts {
		*fields[i] = n * p / StartRegions
		rem[i] = n * p % StartRegions
		left -= *fields[i]
	}
	for ; left > 0; left-- {
		best := 0
		for i := range rem {
			if rem[i] > rem[best] {
				best = i
			}
		}
		*fields[best]++
		rem[best] = -1
	}
	return m
}

// HumanCount is the number of human (caller-owned) empires in the world.
func (w *World) HumanCount() int {
	n := 0
	for _, e := range w.Empires {
		if !e.IsAI() {
			n++
		}
	}
	return n
}

// BoardFull reports whether no new caller may enroll — either the planet has no
// free slot at all, or the sysop's Max Players Per BBS cap is reached.
//
// The slot check is the one that cannot be configured away. Max Players Per BBS
// counts HUMANS only, so it never saw the computer barons sharing the same
// roster, and 0 ("no cap of my own") left nothing bounding the set the pickers
// letter — either way a board could hold more realms than 25 and the surplus was
// addressable by nobody (#144). 0 now means "up to the planet's slots", which is
// the most it could ever have meant.
func (w *World) BoardFull() bool {
	if w.PlanetFull() {
		return true
	}
	return w.Config.MaxPlayers > 0 && w.HumanCount() >= w.Config.MaxPlayers
}

// AddHuman creates and registers a human empire keyed by handle, in the lowest
// free slot. It returns nil when the planet is full; callers check BoardFull
// under the same lock that does the insert, so this is the backstop rather than
// the refusal a player sees.
func (w *World) AddHuman(handle, realm string) *Empire {
	return w.AddHumanKey(handle, "", realm)
}

// AddHumanKey founds a realm for a caller whose drop file named a stable
// per-user key. Owner stays the normalized handle; UserKey is the lookup
// identity that follows the account through an alias change.
func (w *World) AddHumanKey(handle, userKey, realm string) *Empire {
	slot := w.freeSlot()
	if slot == 0 {
		return nil
	}
	e := w.newEmpire(realm, OwnerKey(handle), w.Config, w.GameDay)
	e.UserKey = userKey
	e.Slot = slot
	e.Founded = Recorded(timeNow())
	if w.Config.FullBankStart {
		w.fillBank(e)
	}
	w.insertEmpire(e)
	return e
}

// RealmNameTaken reports whether an empire already uses this realm name
// (case-insensitive). Call it under the world lock together with AddHuman so a
// concurrent onboarding cannot slip a duplicate name in between the check and
// the insert.
func (w *World) RealmNameTaken(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	for _, e := range w.Empires {
		// A renamed realm holds its old name too: inbound packets still address it
		// (see RenameEmpire), so nobody else may take delivery of that name.
		if strings.ToLower(e.Name) == n {
			return true
		}
		for _, old := range e.PriorRealmNames() {
			if strings.ToLower(old) == n {
				return true
			}
		}
	}
	return false
}

// PriorRealmNames returns every name this realm used to answer to and still
// takes delivery on — the one a player's rename moved it off (FormerName) and
// any a sysop's did (PriorNames). Callers that resolve a name written before a
// rename, or that hold a name against re-use, walk this rather than either
// field, so neither kind of rename can be missed.
func (e *Empire) PriorRealmNames() []string {
	return priorRealmNames(e.FormerName, e.PriorNames)
}

// priorRealmNames is the one merge of a player's rename (former) and a sysop's
// (prior), shared by a local realm and a remote score.
func priorRealmNames(former string, prior []string) []string {
	if former == "" {
		return prior
	}
	return append([]string{former}, prior...)
}

// dropEmpires removes every empire `gone` selects and forgets what the world
// still holds on its behalf. EVERY removal path goes through here, because two
// kinds of state outlive the record.
//
// w.Treaties rows and pending TreatyOffers are keyed by realm NAME: a name freed
// by one removal can be claimed by the next caller to onboard, and the new realm
// would then hold its predecessor's alliances and Enemy standing. The rows stay
// invisible in the meantime — alliesOf and TreatyPartners skip the non-living —
// so the leak only surfaces when the name comes back.
//
// The trading market is keyed by realm name too, and leaks the same way: the
// goods a dead realm had escrowed there, and the sale gold it had not been paid,
// would go to whoever claims the name next. So are the trade deals it sent that
// nobody has answered: a refusal would bring the goods home to that successor.
//
// What the realm has out on another planet needs nothing here: it is matched by
// RealmID and finds nobody. Its detachments in group attacks still assembling
// are withdrawn.
//
// The departing realm's SLOT is freed here too, and the next realm founded may
// take it — nothing waits for a reset. That is safe only because everything a
// realm leaves behind keys on its NAME, never on its slot: treaties, pending
// offers and market escrow are forgotten below, and mail and events name realms
// in prose. The one trace of a slot that outlives its holder is the letter a
// sent message recorded in its "To" field, which is a label written at send
// time and not a reference anything follows.
//
// BRE deletes an empire the same way, and more completely: its delete path
// (BRE.OVR 0x0079c1) clears the slot's messages, trade offers and reports by the
// player id, zeroes the pair's relation in BOTH directions for every other realm
// (0x050d74), and blanks the whole record before seeding a new realm into it.
func (w *World) dropEmpires(gone func(*Empire) bool) {
	kept := w.Empires[:0]
	var forget []*Empire
	for _, e := range w.Empires {
		if gone(e) {
			forget = append(forget, e)
			continue
		}
		kept = append(kept, e)
	}
	w.Empires = kept
	for _, e := range forget {
		w.forgetRelations(e.Name)
		w.forgetMarketPosition(e.Name)
		w.forgetLocalSpyReports(e.Name)
		w.returnPendingDeals(e, msgid("Your trade fleet could not find {who}, and has brought the goods home."))
		w.forgetSentDeals(e.Name)
		w.withdrawFromAttacks(e)
		if w.Directives != nil && w.Directives.From == e.Name {
			w.Directives = nil
		}
	}
}

// Kill marks e eliminated. The husk is kept rather than deleted so the
// next-day rebuild rule holds: removeDeadHusks collects it once GameDay has
// passed DiedDay, which is what stops an owner re-onboarding the same day.
//
// Every death goes through here — conquest, a Gooie Kablooie, starvation,
// and abdication — so whatever a death has to do is in one place: its forces
// leave the group attacks still assembling at once, not when the husk is swept.
// Abdication reaches it through Abdicate, which adds the news line.
func (w *World) Kill(e *Empire) {
	e.Alive = false
	e.DiedDay = w.GameDay
	w.withdrawFromAttacks(e)
}

// Abdicate ends e at its baron's own request and tells the planet. The news
// line is IB's own: BRE's confirm_end_game posts none, so a realm that
// abdicated vanished from its rivals' view. A realm already dead, crushed while
// its baron sat at the confirmation, is left as its death left it.
func (w *World) Abdicate(e *Empire) {
	if !e.Alive {
		return
	}
	w.Kill(e)
	w.postNews(fmt.Sprintf("The baron of %s has abdicated.", e.Name))
}

// WaiveProtection ends e's new-realm protection at the end of the current turn.
//
// It drops to a single turn rather than 0 on purpose: the realm stays protected
// for the rest of this turn — still unable to attack or be attacked — and the
// turn-end tick in PlayTurn clears it. Setting 0 here would let ending
// protection double as a free same-turn attack.
func (w *World) WaiveProtection(e *Empire) {
	if e.Protection > 1 {
		e.Protection = 1
	}
}

// RemoveEmpire deletes e from the world (Abdicate). The empire is gone
// entirely; the caller gets a fresh realm on their next visit.
func (w *World) RemoveEmpire(e *Empire) {
	w.dropEmpires(func(x *Empire) bool { return x == e })
}

// removeDeadHusks deletes eliminated empires whose death is in the past
// (GameDay > DiedDay), keeping husks that died today so the owner cannot
// re-onboard on the same day. AI barons are removed too; they never rebuild.
func (w *World) removeDeadHusks() {
	w.dropEmpires(func(e *Empire) bool { return !e.Alive && w.GameDay > e.DiedDay })
}

// removeUnplayedEmpires erases a human realm whose owner created it and then
// never took a single turn. It is removed outright rather than left as a husk,
// so the same caller can build a fresh realm normally the next time they show
// up — nothing is held against them.
//
// Governed by Config.IdleDaysRemove: 0 disables realm removal entirely. Nothing
// is collected until today is more than UnplayedRealmGraceDays past StartedDate.
//
// Only human realms are eligible: AI barons (IsAI) are driven by aiPlay and always
// have LastPlayed set.
//
// The timing works because onboarding runs AFTER maintenance in the login flow
// (internal/play): a realm created today survives to its first turn, and it is
// the NEXT day's maintenance that collects it if nothing was ever played. For
// the same reason this must only run on a day that actually advances, never on
// the already-ran-today path, or a second login would erase a realm the player
// had not had a chance to play yet.
func (w *World) removeUnplayedEmpires(today string) {
	// One switch governs whether this board reaps realms at all: a sysop who sets
	// Config.IdleDaysRemove to 0 ("never remove") keeps abandoned AND never-played
	// realms alike.
	if w.Config.IdleDaysRemove <= 0 {
		return
	}
	// BRE does not reap never-played realms until the game itself is more than
	// three days old, so a board's opening days leave every signup alone. It
	// counts calendar days from the start (BRE.OVR 0x7fd4: start + 3 < today), not
	// GameDay, which already reads 1 on the launch day of a scheduled start. A
	// start date set on a running board is later than StartedDate, and the realms
	// founded while it was pending get their grace from it.
	start := w.StartedDate
	if w.Config.GameStartDate > start {
		start = w.Config.GameStartDate
	}
	started, err := time.Parse("2006-01-02", start)
	if err != nil || today <= started.AddDate(0, 0, UnplayedRealmGraceDays).Format("2006-01-02") {
		return
	}
	w.dropEmpires(func(e *Empire) bool {
		return !e.IsAI() && e.LastPlayed == "" && w.GameDay > e.CreatedDay
	})
}

// removeIdleEmpires removes a human realm nobody has played for
// Config.IdleDaysRemove days, so an abandoned realm does not sit in the
// rankings forever or grow the world file without bound (#83). 0 means never
// remove, matching how GameLength already treats 0 as endless.
//
// The realm is removed outright, like a never-played one, so the same caller may
// build fresh whenever they return. Its land is NOT returned to anyone's Daily
// Land Creation allowance: allowances are per-empire, so there is no shared pool
// for it to go back to.
//
// AI barons are exempt — they are played by aiPlay every day by definition.
// `today` is the REAL date maintenance is running for, not the game clock: a
// human's LastPlayed is stamped with the real date they played, so "unplayed for
// N days" is measured in real days away from the board. The two can differ,
// since the game clock advances at most one day per real day.
func (w *World) removeIdleEmpires(today string) {
	days := w.Config.IdleDaysRemove
	if days <= 0 {
		return
	}
	cutoff, err := time.Parse("2006-01-02", today)
	if err != nil {
		return // unparseable clock: remove nobody rather than guess
	}
	limit := cutoff.AddDate(0, 0, -days).Format("2006-01-02")
	w.dropEmpires(func(e *Empire) bool {
		if !e.IsAI() && e.LastPlayed != "" && e.LastPlayed < limit {
			w.postNews(fmt.Sprintf("%s has been abandoned by its ruler and fades from the map.", e.Name))
			return true
		}
		return false
	})
}

// OwnerKey is a BBS handle as realms are keyed by it: trimmed and lowercased,
// so "Khan" and " KHAN " are the same caller. Everything that matches, stores or
// locks on a handle goes through it, so they cannot drift apart.
func OwnerKey(handle string) string {
	return strings.ToLower(strings.TrimSpace(handle))
}

// FindByOwner returns the realm belonging to a caller's BBS handle, or nil.
//
// An empty handle matches NOBODY, though every computer baron stores one: the
// empty handle is the AI marker, not an identity, so a lookup on it used to
// return an arbitrary baron and hand the caller its realm. Callers that pass a
// handle straight from outside — a dropfile alias, an inter-BBS packet, a
// market key — get nil instead of a stranger's empire.
func (w *World) FindByOwner(handle string) *Empire {
	h := OwnerKey(handle)
	if h == "" {
		return nil
	}
	for _, e := range w.Empires {
		if e.Owner == h {
			return e
		}
	}
	return nil
}

// FindByUserKey returns the realm carrying this exact per-user key, or nil.
// Unlike FindByOwner it does not fold case: USER_KEY is opaque and the host
// guarantees it is never reused, so the comparison has to be exact.
func (w *World) FindByUserKey(key string) *Empire {
	if key == "" {
		return nil
	}
	for _, e := range w.Empires {
		if e.UserKey == key {
			return e
		}
	}
	return nil
}

// AIEmpires is every living realm the computer plays, league test barons
// included.
func (w *World) AIEmpires() []*Empire {
	var r []*Empire
	for _, e := range w.Empires {
		if e.IsAI() && e.Alive {
			r = append(r, e)
		}
	}
	return r
}

func (w *World) Targets(attacker *Empire) []*Empire {
	var r []*Empire
	for _, e := range w.OathBreakerTargets(attacker) {
		if !w.AreAllied(attacker, e) {
			r = append(r, e)
		}
	}
	return r
}

// OathBreakerTargets is Targets with alliance partners on it: a baron may
// attack one, and the original asks them to confirm breaking the pact and then
// lets the battle happen. Only a caller that has ASKED belongs here — the AI
// picks from Targets, which keeps its word.
func (w *World) OathBreakerTargets(attacker *Empire) []*Empire {
	var r []*Empire
	for _, e := range w.Empires {
		if e != attacker && e.Alive && !e.Protected() {
			r = append(r, e)
		}
	}
	return r
}
