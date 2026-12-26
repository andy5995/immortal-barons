# BRE mechanics reference

This document describes how the original *Barren Realms Elite* (BRE) and
its predecessor *Solar Realms Elite* (SRE) played. It is a reference for
building Immortal Barons faithfully. It records game *rules and mechanics*
only (which are not covered by copyright). No original code, text, or art
is copied.

Sources are listed at the bottom. Numbers marked "config" are sysop
settings from a real league, so they are defaults, not fixed rules.

## Military units

**Attack fidelity status (2026-08-24).** What has been read out of the binary
and what has not, for the three attack paths. "Verified" means read from the
code, not from `attack.hlp` or a strategy guide.

| Piece | Local regular | Interplanetary individual | Group |
| --- | --- | --- | --- |
| Offense weights | verified | verified (flat tank 2, no bombers); **IB diverges**: the attacker's tanks take its HQ (#404) | as individual |
| Per-contributor technology | own realm's, in the resolver | verified: `technology_factor(1.4, slot 5)`, fixed per slot on the sending board | as individual, per contributor |
| Defense weights | verified | verified (own tank factor) | as individual |
| Morale factor | verified (`0.6m+50`) | verified (`m/1.75+50`), defender only; **IB applies it to the attacker too** (#404) | as individual |
| Attrition loop | verified (with upset roll) | verified (no upset roll) | as individual |
| Per-round flat loss | verified, and scale-corrected | same constant | same |
| Retreat share ladder | verified | verified, own rescaling | fights as Normal |
| Capture shape and floor | verified (floor 15) | verified (floor 10) | as individual |
| Attack Rewards ladder | verified (High 25) | verified (High 15) | as individual |
| Type multipliers | n/a | verified (1.2 / 1.0 / 0.85, capture 1/2, 1, 5/4) | fights as Normal |
| Air battle (jets vs bombers) | not applicable | verified | verified |
| SDI | verified: does not apply | verified (jets 30%, bombers 20%) | verified: none |
| Capture cap and floor | verified (`min`/`max` pair) | verified | as individual |
| Whole-planet target | n/a | n/a | verified (`Z` = all, summed pool) |
| Reproduces a live capture | **yes, exactly** | not yet captured | not yet captured |

Still open, and each is IB's own or unread rather than known-correct:

- **The capture chain is fully read**: `min_i32(total_regions,
  max_i32(floor, trunc(total_regions x pct / 100)))`, and as of 2026-08-26 it is
  ALL IB does (#200). A total conquest is the case where that takes everything;
  IB also crowned one when the defender was left with no people, until then.
- **There is no bombing run.** IB flew the attacker's bombers against the
  defender's airfields first — three grounded jets per bomber, one bomber shot
  down per 25 turrets — and no routine in the original does either: turrets are
  one addend in the defense pool, and the local resolver applies ONE loss
  fraction to troopers, jets, tanks and bombers alike (proc `+0x1581..+0x1631`).
  Bombers add no offense locally and bleed with the rest; both removed 2026-08-26.
- **There is no capture-density modifier.** IB scaled the local capture by the
  two realms' net worth per region; the original reads the defender's region
  count and the level constant and nothing else. Removed 2026-08-26.
- **The per-contributor Real48 factor at `+0x1c` is READ (2026-08-26, #200).**
  It is the contributor's Technology military factor. `configure_attack_forces`
  (`ovr_02b783 +0x7f2..+0x825`) loads 1.4, pushes slot 5, calls
  `technology_factor`, and stores the Real48 into the caller's own slot at the
  record's `+0x24` — the builder's `+0x1c`, since the builder is handed
  `record + 8`. So every contributor to a group attack brings their own
  research, fixed when they joined, and the target board multiplies each slot by
  it without recomputing anything. IB carries it as `Contribution.Tech` and
  applies it in the same places the original does: the offense, the SDI ratio,
  and the spoils split. The neighboring `+0x18` is the attack's gold cost.
- **The catalog name `resolve_received_invasion__calculate_attacker_strength`
  is wrong.** That block reads defender-shaped fields, and the attacker's
  strength provably comes from `calculate_attack_force_offense` on the force
  record. It is the whole-planet defense loop, now understood (below).

**What a turret actually does (exhaustive, 2026-08-24).** Every reference to the
turret field in the overlay was enumerated — 46 sites, all of them mapped — by
scanning both addressing idioms (a realm's own record at `+0x82`, another
realm's at `-0xeeb`). The result:

| What | Where | Turrets are... |
| --- | --- | --- |
| A neighbor's regular attack | `resolve_regular_attack` | **defense** — one term in the pool |
| An arriving interplanetary invasion | `resolve_received_invasion` | **defense** — one term in the pool |
| Civil unrest | `resolve_civil_unrest` | destroyed (read, then written back) |
| An S3-Sabre missile | `resolve_received_sabre_strike` | destroyed (read, then written back) |
| An arriving nuclear strike | `resolve_received_sabre_strike` `+0x4de` | the **garrison** that can bring it down (see "The three missiles are NOT the local missiles") |
| A covert operation | `resolve_received_covert_operation` | read |
| Total defeat | `resolve_regular_attack__transfer_defeated_military` | handed to the winner |
| Food, maintenance, status, advisor, budget, trading | six routines | bookkeeping and display |

So a turret defends against **an attack, as a whole** — never against a
particular attacking unit. In both resolvers it is one addend in
`troopers + turrets + tanks x <factor>`, and nothing in either reads what the
attacker brought in order to decide what a turret does.

Two consequences, both contradicting the guide-sourced table below:

- **Turrets do not shoot down jets.** No defense term reads the attacker's jets,
  and a live capture settles it from the other side: 112 turrets destroyed none
  of 3 attacking jets.
- **Turrets do not intercept a neighbor's nuclear, chemical or biological
  missiles.** No local WMD routine appears in the 46 sites at all. This matches
  the existing finding that no local WMD routine reads tanks, turrets or SDI
  either. A missile from ANOTHER planet is different: the arriving resolver's
  read of turrets at `+0x4de`, filed above as Sabre damage until 2026-10-01, is
  the garrison roll an arriving nuclear strike meets (tanks for a chemical one,
  troopers for a Sabre).

One limit worth stating: the scan sees the two displacement idioms, not the
`add di,<n>` then bare `[es:di]` form, which no scan of this shape can rule out.

### Combat values (exact, from the Wennagel guide)

| Unit | Offense | Defense | Notes |
|------|---------|---------|-------|
| Trooper | 1 | 1 | Cheap. Eats a lot of food. Hurt by terrorist ops. The garrison an arriving S3-Sabre must get past, and a large one also makes it likelier to backfire. |
| Jet | 2 | **0** | Offense only. High upkeep. Needs carriers (1 carrier moves 100 jets). An enemy SDI cuts jet strength, but only on an interplanetary strike — see "SDI Defense". |
| Turret | **0** | 2 | Defense only. Cannot be destroyed by terrorist ops. **What it defends against is exactly two things — see "What a turret actually does" below** — plus an arriving nuclear strike's garrison roll. |
| Tank | **3.5–4.5** | **3.5–4.5** | Best all-round. Low upkeep, high buy cost. Strength scales with **HQ** (`TankStrengthPctBase`/`PerHQ`, `balance_hq.go`: 3.5 at 0%, 4 at 50%, 4.5 at 100%) and with morale. The guide's flat "4" is the HQ-50 value; its own "3-5" range is wider than what IB implements — see HeadQuarters below. (`whatsnew.doc` claims tanks help defend against chemical missiles. The LOCAL chemical routine never reads the tank count; an ARRIVING chemical strike does, as its garrison roll — see "The three missiles are NOT the local missiles".) |
| Bomber | 0 | 0 | Carries bombs and special ops, which need 500 of them. Adds NOTHING to a local attack: it is outside the offense sum and bleeds with the rest of the committed force, so sending one is a pure loss. The grounded-jet strike this row described until 2026-09-13 was IB's own and went under #200. |
| Carrier | 0 | 0 | Support: moves jets to battle and goods for trade. |
| HeadQuarters | — | — | Raises tank effectiveness; enemies bomb it to weaken your tanks. |

A mod can change each unit's Offense and Defense for same-planet battles
(`docs/mods.md`); the figures above are the base game's. A mod can also change
the HeadQuarters figures (build rate, battle loss, price) and which units it
strengthens, by how much,; the
HeadQuarters section below gives the base values. A mod can also change the
figures of each region type, for every realm or, with a script, realm by
realm (`docs/mods.md`); the region sections give them for the base game.

So combat must track a separate **offense score** and **defense score**,
not one shared value. Jets add only offense; turrets add only defense.

### HeadQuarters (BRE-verified — disassembly + `breins.txt`)

HQ is an `int32` at empire record `+0x26b`, holding percent complete.

- **Buying it sets the field to 5** (`BRE.OVR 0x12C8C`), after refusing when it
  is already above 0. Confirmed live: bre-3 prints "You have started work on your
  HeadQuarters." and the buy menu's `# Owned` column then reads 5. That column
  *is* the completion percent — it reads 100 on a finished HQ.
- **It advances +5 at end of turn while it sits in 1…99, then clamps to [0,100]**
  (`0xD010`). The buying turn's own end-of-turn advance counts, so it finishes
  19 turns after the purchase.
- **A tank's strength depends on which resolver is fighting**, where a trooper
  is `0.5` and a jet/turret is `1.0`:
  - the **interplanetary invasion** resolver uses `1.5 + HQ/100` for the
    DEFENDER's tanks, and IB for the attacker's too (`0x40241`,
    `0x4043D` — the float constants decode exactly to 1.5, 100.0, 0.5, 175.0,
    2.0): in whole troopers **3 at HQ 0, 4 at 50, 5 at 100**
    (`remoteTankStrength`);
  - the **same-planet** regular attack uses `1.75 + HQ/200` (`resolve_regular_attack
    +0xadb`..`+0xaff` and `+0xbea`..`+0xc0e`: HQ ÷ Real48 200, + Real48 1.75):
    **3.5 at HQ 0, 4.5 at 100** (`tankStrength`), for both sides.

  In the original an invading tank is a flat 4 troopers: the invasion's offense
  builder reads neither the sender's HQ nor its morale. IB applies the invasion
  curve and morale factor to the attacker as well (#404).

  `breins.txt` calls a tank "about the equivalent of four Troopers", which both
  curves pass through. IB used 4 rising to 8 until 2026-07-30.
- The invasion's defense expression (and in IB, each attacking slot) scales
  the whole sum by `0.5 + morale/175` and divides by 2 (`0x402D6`,`0x404D2`); a same-planet attack uses
  `morale × 0.6 + 50` (`0x0F37B`). IB implements each on its own path —
  `remoteMoraleFactor` for both sides of an interplanetary battle, `moraleFactor`
  locally.
- Bombers are excluded from the sum and accumulated separately, matching
  `breins.txt` ("no offensive or defensive strength").
- **The price rises with the empire's lifetime turn count.** The military units
  walk around the center of a fixed band; a HeadQuarters only ever climbs (5,039
  … 12,649 across the captures). Covert agents price the same way — see the
  covert-agent entry under the price walk below. `BRE.OVR 0x128BA`:

      price = min(5000 + 75 x turnsPlayed + Random(300),
                  100000 - Random(1000))

  The turn counter is its own `int32` at record `+0x281` — not the Score, which
  merely happens to track it at a flat 213/turn. Checked against 163 distinct
  captured prices over seven captures and two empires: 161 fall inside the
  300-wide window and are spread flat across it; the two strays are one turn's
  worth out, from a day-boundary off-by-one in the score-to-turns derivation used
  to check them. So a HeadQuarters rewards committing early, and the cap stops a
  very old realm being priced out. IB mirrors this with `Empire.TurnsPlayed` and
  `World.HQPrice` (`HQPrice*` in `balance_hq.go`); it charged a flat 5,104 until
  2026-07-30.

Terminology note: some BRE guides call the defensive unit a **"Missile
Base"** rather than a "Turret" (same defensive role: it shoots down jets,
destroys tanks, and kills troops). **Commanders** are a support unit —
you need roughly **1 commander per 50 troops** (100 per 5,000) to keep
troops effective.

Guides sometimes mix in Solar Realms Elite's space theme. The unit map is:
region↔planet, trooper↔soldier, jet↔fighter, tank↔heavy cruiser,
turret↔defense station, commander↔general, agent↔covert agent. Same roles,
different names.

### Costs, maintenance, and net-worth values

Rough buy-cost ratio: about **7 troopers = 1 tank**, and about **6 jets =
1 tank**. So a tank has the offense of 4 troopers but costs ~7 — troopers
are cheaper short-term, tanks win long-term (lower upkeep).

Maintenance per unit per turn, at the sysop's low / medium / high setting. The
**Medium column is measured**, not taken from the guide: a controlled capture
held one unit type at a time with no Technology reduction and read
"Your Armed Forces Require" each turn —

| held | charged | rate |
|------|---------|------|
| 100 / 50 troopers | 40 / 20 | 0.40 |
| 20 / 60 jets | 24 / 72 | 1.20 |
| 20 / 60 turrets | 18 / 54 | 0.90 |
| 20 / 40 tanks | 12 / 24 | 0.60 |
| 20 bombers | 26 | 1.30 |
| 20 carriers | 2 | 0.10 |

The guide is right on every row **except troopers**, where it prints 0.60 against
a measured 0.40 (seen in three separate games). Trust the measurements, not the
table.

| Unit | Low | Medium | High |
|------|-----|--------|------|
| Trooper | 0.10 | ~~0.60~~ **0.40 measured** | 1.60 |
| Jet | 0.30 | 1.20 | 4.80 |
| Turret | 0.255 | 0.90 | 3.60 |
| Bomber | 0.32 | 1.30 | 5.20 |
| Tank | 0.15 | 0.60 | 2.40 |
| Carrier | 0.025 | 0.10 | 0.40 |

Net-worth value contributed per unit — **binary-verified** 2026-08-01, read out of
`056d:0F43` (`BRE.EXE 0x8F53`), the function the See Scores screen calls for its
Net Worth column:

| Item | Value | Item | Value |
|------|-------|------|-------|
| Trooper | 0.250 | Tank | 1.250 |
| Jet | 0.325 | Bomber | 3.000 |
| Turret | 0.425 | Carrier | 1.000 |
| Agent | 0.500 | Region | 12.50 |

Every weight matches what IB already had from the strategy guide, to the digit.
Bombers and carriers are integer multiplies (3 and 1); the rest are Turbo Pascal
6-byte reals, and the region term multiplies the same nine-region sum
(`056d:0EC6`) the Territory column uses. Three further details:

- **There is no debt subtraction.** IB subtracted `Debt/100` until 2026-08-01 and
  no longer does. This slightly raises the loan ceiling, which is built from net
  worth (below the ten-million cap it stops counting at).
- **Units out of the realm's hands still count.** Each unit term adds a second
  count from a parallel array at record `+0x211` before applying the weight;
  that array is the Trading Market escrow (measured, see
  `docs/dev/bre-save-format.md`), so listing goods for sale does not lower net
  worth. Units committed to an interplanetary attack count too: the send
  routine (`configure_attack_forces`, `BRE.OVR 0x02b83c`) subtracts them from
  the home counts and adds their weighted value, truncated to a whole number,
  into record `+0x125`, which this function adds at the end. Creating a trade
  offer adds to `+0x125` the same way (`create_trade_offer`, `BRE.OVR
  0x026d11`). IB counts the market escrow, goods offered in a pending trade
  deal, and every detachment that is waiting with a group party or in flight,
  at the same weights (fixed 2026-10-02; until then net worth dropped for a
  strike's whole round trip).

  **Deliberate divergence:** no code in either binary was found that subtracts
  from `+0x125` (a byte search for every way of addressing it found the two
  writes above and the read here), so in BRE a strike's value apparently stays
  in net worth after its survivors come home and are counted again, and an
  offer's after its goods are delivered or lost. IB counts the detachment and
  the escrowed goods themselves, so the value leaves when they do: survivors
  rejoin the army, an accepted deal's goods go to the recipient, and an expired
  or declined deal's are destroyed.
- **A dead realm is worth 0** rather than a computed figure. IB does this on the
  scores screen rather than inside `NetWorth`, so that a zero there is a display
  and nothing that reads `NetWorth` for a mechanic sees a dead realm as free.

`+0x125`, added at the end, is the value of forces sent away (above).

*Unreconciled:* pairing the See Scores figure 4,526,733 in
`cap/eots-covert-agents.cap` with the unit counts on screen around it gives about
464,000, roughly a factor of ten out. The disassembly is not in doubt — the
weights are literal constants — so the mismatch is in how that screen's snapshot
lines up with those counts (it refreshes daily, and its "Territory" column does
not equal the Spending menu's regions-owned). Worth settling before treating any
absolute net-worth figure as calibrated.

### Maintenance payment flow (BRE-verified)

Captured live from BRE (fresh realm, Auto-Pay Maintenance off). With Auto-Pay on
and enough gold on hand, all maintenance is paid silently. Otherwise the manual
flow runs in this order:

1. **Visit the bank? (y/N)** — opens the bank so a baron short on hand can
   withdraw savings to cover upkeep.
2. **Armed-forces upkeep**, then **region maintenance** — each a "how much will
   you give?" prompt. The prompt's max is the amount **required** (you cannot
   overpay); if you can't afford it, the max is your gold.
3. **Crown tax** — a per-turn tax to the Queen Royale (a non-player NPC monarch),
   asked **last of the whole sequence**, after the conditional prompts below
   (`allocate_turn_budget`'s blocks in order, and a capture in
   `docs/dev/bre-screens.md` shows the support boost ahead of it). Its prompt max
   is your available gold. The gold is not destroyed: it goes into
   a planet-wide purse the Queen refunds out of (see **The Queen Royale's tax
   refund** below).
   The amount is **binary-verified**:
   `crownTax = trunc(goldEarnedThisTurn × PlanetaryTaxRate / 1000)`, where the
   rate is a sysop field in tenths of a percent (default 50 = **5% of the turn's
   gross gold income**, editor maximum 200). The base is that turn's six income
   lines only — not gold on hand, bank, net worth, score, or unit value. It
   reproduces 28 of 28 live charges exactly.

   **The industrial-gold line is in the base — capture-confirmed**, not only read
   from the binary. It matters because a baron who sells manufactured units
   instead of taking industrial gold pays no crown tax on the proceeds: a unit
   sale is a spending-menu transaction, not income. At a 10% rate that is a 10%
   edge to produce-and-sell before any other consideration.

   **Underpaying is allowed** and costs **popular support**, applied at the end
   of the same turn (see "The pending penalties" below), by
   `trunc((1 − (paid+1)/(required+1)) × 15)` — a ceiling of 15 that the +1s stop
   it from ever reaching (paying nothing costs 14). No land loss, no unit loss,
   and the debt is not carried forward.

   **Live-confirmed:** paying 0 dropped support 100→86, then 100→86, 86→72 and
   72→58 across four turns of a captured game — exactly 14 each time, matching
   the formula with no fitting. (The prompt's low number is a suggestion, not a
   floor; typing 0 is accepted.)

   BRE's five shortfall penalties all share this shape and differ only in scale
   and target — **binary-verified**, and IB implements every one:

   | Shortfall | Scale | Stat | Address |
   |---|---:|---|---|
   | Armed forces | 40 | military morale | `BRE.OVR 0x2F077` |
   | Regions | 50 | popular support | `BRE.OVR 0x2F196` |
   | Crown tax | 15 | popular support | `BRE.OVR 0x2FAF1` |
   | Food, the people's share | 40 | popular support | `BRE.OVR 0x38104` |
   | Food, the army's share | 40 | military morale | `BRE.OVR 0x382E9` |

   The armed-forces branch touches morale **only** — not support — and the region
   branch support only. Two of them additionally file a **civil war** (below).

   **IB implements this**, including the deferral. **The pending penalties —
   binary-verified.** BRE files every one of the five into two signed bytes on
   the empire record, `+0x2b9` morale and `+0x2ba` support, and never writes the
   stat at the prompt. Both bytes are cleared at the start of each turn
   (`BRE.EXE 0x397E`, `0x398C`, with the civil-war byte `+0x2bb` beside them), so
   nothing carries into the next turn. They land at two different points of the
   SAME turn:

   - **Morale** lands in `resolve_civil_unrest` (`BRE.OVR 0xC172`, the byte
     cleared at `0xC1EB`), stage 6 of `run_player_turn` (`BRE.EXE 0x3d40`):
     straight after food, **before** the Covert, Bank, Spending and Attack
     menus. Desertion and a filed civil war follow in the same routine, so the
     attacks a baron makes this turn fight at the morale this turn's shortfalls
     left. IB: `World.ResolveCivilUnrest`, its own turn stage.
   - **Support** lands at the end of the turn, in the one update that also takes
     the riot and the tax drift (see "Riots and emigration").

   IB applied both at the rollover until 2026-09-25, a turn late for morale and
   after the drift for support. One deliberate divergence — the rate is
   stored as a whole percent (default 5, maximum 20) rather than BRE's tenths, so
   the config editor and the stored value use one unit rather than two.

   One original bug not copied: BRE's *region* shortfall computes
   `1 − ratio×50` rather than `(1 − ratio)×50`, which goes negative for any
   shortfall under 98% and would *raise* support. The forces and tax branches use
   the correct ordering; IB follows those.
   ### The Queen Royale's tax refund (#93)

   The crown tax is a redistribution, not a sink. Every gold **actually paid**
   (not the sum demanded) is banked in a planet-wide purse — an `int32` in the
   config record at `+0x24`, seeded 100,000 at game init — and the Queen hands a
   share of it back. **Fully binary-verified** (`BRE.OVR 0x18280`, called once
   from `BRE.EXE 0x61dd`; the feed is at `BRE.OVR 0x2FAF1`):

   ```
   rate    = 0.02, or 0.07 once purse > 100,000,000
   payout  = trunc(purse × rate)          capped at 1,000,000 while protected
   purse   = trunc(purse × (1 − rate))
   ```

   **When it fires.** The routine holds no `Random()`, so it pays whenever it is
   called, and it has one caller: the "since your last play" recap, behind two
   tests — the turn-stage counter (`+0x2b8`) is zero and `turnsRemaining ≥
   turnsPerDay`. That is **no turn part-way through and none taken today**: the
   player's first play of a game day. It is not a random event. The routine
   called immediately after it is the **lottery**, the other half of the same
   first-play-of-the-day event block (its own entry follows).

   **The cap is a newcomer guard.** It applies only when a per-empire predicate
   holds; that predicate (`056d:19b5`) compares the realm's lifetime turn counter
   (record `+0x281`) against the config's **Turns Of Protection** (`+0x38`) — it
   is BRE's own "is this realm still under New Realm Protection?" test, the same
   one that prints "Our empire is in protection, my lord." on a covert op. So a
   newcomer to a mature planet is held to 1,000,000 while an established realm
   takes the full share. Captured payouts run 354 to 14,000,000, with eighteen at
   the cap.

   **Because the purse is read fresh each time**, the first baron to play on a
   given day takes the largest cut and everyone after them draws on what is left.

   **IB implements this**, constants in `balance*.go`. One divergence: IB pays
   exactly 1,000,000 where BRE usually pays 999,999. BRE caps by substituting
   `1000000 / purse` for the rate and multiplying back by the purse; the round
   trip through a six-byte real loses the last unit. That is its float format,
   not a rule.

   ### The Queen's purse also hands out gold and troopers (#219)

   The refund above is not the purse's only outlet. BINARY-VERIFIED from
   `write_economic_policy_news` (`BRE.OVR 0x04F082`), tail-called from
   `process_end_of_turn` behind `Random(100) == 0` — about one turn in a
   hundred. It then rolls `Random(6)` and runs one of six crown events; two pay
   out of the purse, so a handout of either kind lands on roughly one turn in
   six hundred.

   - **Gold** (roll 5): `share = trunc(purse / 50)` (`mov cx,0x32`, +0x198d),
     computed ONCE before the loop. Every living realm gains `share`, and the
     purse is charged `share` **per realm** — so the last realm paid gets as
     much as the first, and a large league drains the purse faster.
   - **Troopers** (roll 0): `share = trunc(trunc(purse / 1000) / livingRealms)`
     (`mov cx,0x3e8` at +0x1683, then a second divide at +0x168f), capped at
     **25,000** (`0x61a8`, +0x16a2) and skipped entirely when it comes out at
     zero. The division by 1,000 is the price: the crown buys the troopers.

   Note the two divide in opposite directions — gold is a share of the whole
   purse handed to each realm, troopers are a fixed pot split between them — so
   a crowded planet gets *more* gold in total and *fewer* troopers each. That
   asymmetry is the original's.

   Capture evidence: nine gold handouts between 2,818,071 and 4,749,609 and six
   trooper handouts between 529 and 25,000, the cap hit twice.

   **IB implements both** (`internal/game/crown_handout.go`, constants in
   `balance_crown.go`). The other four rolls are the investment-rate nudges
   (IB's existing investment drift stands in for them) and the crown-tax random
   walk, which is not ported: IB holds that rate as a whole-percent sysop knob,
   so adopting a floating value is an ownership decision rather than a copy.

   IB expresses the trigger as a per-day flag on the empire (`RefundTaken`,
   cleared with the other daily counters) rather than re-deriving BRE's two
   tests, since it has no turn-stage counter to test — `TurnProgress` is a set of
   named flags, not a 0–20 counter. The two agree on every path traced through
   the original.

   ### The Planetary Master's share of the purse

   The same purse pays the Planetary Master. **Fully binary-verified**
   (`BRE.OVR 0x007aeb`, `update_planet_title`, whose only caller is
   `run_daily_maintenance` — the daily update's "Awarding Planetary Master"
   step):

   ```
   master  = the living realm with the most regions (total_regions,
             056d:0ec6); a tie stays with the earlier letter
   payout  = purse / 100
   purse  -= payout
   ```

   Settling the title and paying for it are one routine. It scans the realm
   letters, takes the most regions among those still living, files the news
   line, writes the winner's letter to the config record `+0x49`, then credits
   that realm's gold (`+0x66`) and takes the same amount back out of the purse.
   The award is **uncapped and ungated** — the New Realm Protection cap belongs
   to the refund above and is not tested here.

   The comparison is a region count, not net worth: the call at `+0x5c` is
   `056d:0ec6`, the same `total_regions` the region-price surcharge reads. This
   section and IB said net worth until 2026-09-24, when a board crowned a realm
   holding fewer regions; do not "correct" it back. IB crowns a game's
   `LastMaster` by the same rule (`planetMaster`); the original's end-of-game
   crowning has not been read.

   Three news phrasings, chosen by what changed: the holder *keeps* the title,
   *takes* it from a named predecessor, or *claims* it where there was no holder.
   The winner additionally gets a personal notice on their own recap naming the
   gold. **IB implements all of this** (`postMasterNews` / `payMaster`,
   `MasterAwardPct`), in its own wording.

   **One deliberate divergence: a predecessor who is gone.** The daily sweep
   that deletes a crushed or abdicated realm runs before this routine and
   zeroes the whole record, but the stored letter at `+0x49` is left pointing
   at it, so the original's *takes* line reads its predecessor's name from that
   zeroed record and should name nobody (read from the disassembly, not
   captured). IB uses the *claims* line whenever the previous holder is no
   longer a living realm.

   ### The Queen's lottery

   The other half of the same first-play block, settled immediately after the
   refund and from the same routine's caller (`BRE.OVR 0x018610`, called from
   `BRE.EXE 0x038a2`). **Fully binary-verified.**

   A ticket costs **5,000 gold**, taken the moment the offer is accepted and
   **never shown on screen**. The offer is skipped entirely for a realm holding
   less than the price, and the block runs once a game day, so refusing it — or
   being too poor for it — means no second offer until tomorrow.

   The player types **six letters**, A–Z only, one keypress each with no Enter to
   finish; **Enter takes a random letter** for that position, so a held key still
   produces a playable ticket. Six letters are then drawn, each uniform over the
   26, and scored by **set intersection with multiplicity**: a drawn letter
   matches any not-yet-used letter on the ticket wherever it sits and consumes
   it, so one `A` on the ticket scores at most one drawn `A`. Position is
   irrelevant — the original's scan blanks the ticket slot it matched.

   | Matches | Prize |
   |---:|---:|
   | 1 | 2,500 |
   | 2 | 10,000 |
   | 3 | 500,000 |
   | 4 | 1,000,000 |
   | 5 | 4,000,000 |
   | 6 | 10,000,000 |

   One match is still a 2,500-gold loss. The six-letter prize is `0x00989680` =
   ten million; the hundred million that circulates among players is not in the
   binary. Winnings go to the **bank**, not to gold in hand.

   Whether the lottery runs at all is the **BBS sysop's** choice, not the League
   Coordinator's: the switch is the `LOTTERY` boolean in the per-install
   `RESOURCE.DAT`, default on, so two boards in one league may differ.

   **IB implements this**, constants in `balance*.go`, the switch as `Lottery` in
   `bbs.cfg` — IB's own per-board file, which no broadcast rewrites. Two
   divergences. Where the prize would carry the bank past the money cap BRE pays
   **nothing at all**; IB banks what fits and pays the rest into gold in hand
   through `creditGold`, which reports what the ceiling ate rather than deleting
   a win it has just announced. And IB draws an unmatched letter in bright red
   rather than the original's dark red, which sits at 2:1 against black, and
   states the match count in words so color is not what tells a win from a miss.

4. Conditional, and asked between the region maintenance and the crown tax: SDI
   maintenance (with SDI), waste-region decontamination (with waste regions),
   then the popular-support and military-morale boosts (shown only below 100).
   Support/morale are *requested* (optional), not required.
5. **Reconsider gate** — asked once, at the very end, and covering **five** of
   the prompts: forces, regions, SDI, **decontamination** and the crown tax. Each
   of those runs its answer through the same "was it the full amount" helper
   (`+0x97f`, `+0xaa9`, `+0xc84`, `+0xd7b`, `+0x13d7`), which sets one flag byte
   tested at `+0x145d`; neither boost calls it, so giving the crowd less than it
   asked buys fewer points rather than counting as a shortfall. Underpaying warns
   of disastrous results and offers to reconsider: Yes **restarts the whole
   sequence from the bank prompt**; No proceeds, with desertion/revolt for the
   shortfall.

   **Nothing is charged until that gate is answered.** Gold, popular support,
   morale, the waste pile and the region pool are all written afterward, at
   `+0x14e6`, which is what lets a restart re-ask everything with no gold moved.
   IB matches this; it used to commit the required charges before the
   decontamination question, which kept that question out of the check.

Prompt colors (from a color capture): text plain white; the required and
suggested amounts bright cyan, the max dark cyan, the `(…; …)` parens bright blue.

IB implements steps 1, 2, 3, all of 4, and 5, with the required-capped prompts
and these colors. The SDI prompt is `Your SDI Program requires N gold.`, asked
after the region maintenance and before the decontamination offer (live
capture).

**Auto-Pay Maintenance bypasses itself, per turn, on more than affordability
— BINARY-VERIFIED.** The silent one-line total only fires when all of these
hold:

- Auto-Pay is on
- gold covers the bill
- popular support is at its 100 cap
- military morale is at its 100 cap
- the realm holds no Waste regions

Any one of those failing falls through to the full manual sequence above for
that turn — including the optional support/morale boost prompts and the
waste-decontamination offer — even though the Auto-Pay *preference* itself is
never touched. It is a per-turn bypass, re-checked fresh every turn, not a
timed or persistent switch-off: once support and morale are back at 100 and
any Waste is cleared, the very next turn collapses to the silent total again.

Read from `BRE.OVR` procedure `allocate_turn_budget` (0x02eebb), the routine
`run_player_turn` (`BRE.EXE` flat 0x36e1) calls once per turn. Its gate, at
flat 0x3b12-0x3b6d: `real_compare` the gold on hand against the summed total
due, then `cmp word [es:di+0x94],0` / `cmp word [es:di+0x92],0x64` (support's
int32 at record `+0x92`, required == 100), `cmp word [es:di+0x90],0` /
`cmp word [es:di+0x8e],0x64` (morale's int32 at `+0x8e`, required == 100),
`or ax,[es:di+0xb6],[es:di+0xb8]` (the Waste count at `+0xb6`, required == 0),
then `cmp byte [es:di+0x339],0` (the Auto-Pay preference flag). Any failure
jumps to the block that calls `allocate_turn_budget` — the manual sequence;
passing all five skips that call and prints the collapsed total instead. The
`+0x339` preference byte is only ever read here, never written, which is why
this is a bypass rather than the checkbox itself flipping off.

IB implements this in `paymentStage` (`internal/menu/turnstages.go`): the same
five conditions gate the silent branch, reusing the empire's existing
`Support`, `Morale`, and `Regions.Waste` fields (0-100 support/morale is
already a structural range in the code, so no new `balance*.go` constant was
needed for the 100 threshold).

**IB's own: Show Waste Decon Prompt (#342).** A Preferences toggle, on by
default. On, the waste condition above applies as in BRE. Off, the
decontamination offer is never made, and nothing is cleaned unless Auto-Pay
Decon (below) pays for it; waste no longer bypasses Auto-Pay, and `N Waste regions, 0 decontaminated.` is printed instead
(under the `Gold paid.` line on the silent path). Support and morale below 100
still bypass Auto-Pay either way.

**IB's own: Auto-Pay Decon (#395).** A Preferences row that steps through 5%,
10%, 25% and Off (`AutoDeconPcts`); a new realm starts at 5%. The turn's whole
allowance is cleaned without asking when both of these hold:

- the bill is at most that percent of gold in hand before maintenance is paid
  (in the pay-by-hand sequence, after the bank visit)
- the gold left after all of maintenance, the crown tax included, covers the
  bill, however little the player gave at the prompts before it

It never pays part of the bill. On a turn it pays, waste does not bypass
Auto-Pay Maintenance, Show Waste Decon Prompt is ignored, and the cleaned land
still goes through the region picker. On any other turn it changes nothing, and
Show Waste Decon Prompt decides as above. The allowance and price are the
original's. A realm saved before the setting existed gets 5%, or Off if its
player had turned Show Waste Decon Prompt off (`World.EnsurePrefs`).

**Method — the Auto-Pay line is a better probe than the prompts.** With Auto-Pay
Maintenance on, BRE collapses the whole sequence into one `N Gold paid.` line.
That single number is *more* useful than the itemised prompts, because every
component has to reconcile against it at once:

```
Gold paid = RegionUpkeepPerRegion × regions      (constant for a given realm)
          + perUnitMaint × units held
          + trunc(turn income × PlanetaryTaxRate / 1000)
```

Two unknowns can be separated by playing turns where one of them moves. This is
how the industrial-gold question above was settled: over ten captured turns,
assuming industry **is** taxed leaves a region-maintenance figure of exactly
913.000 per region on every turn across three different region counts (4,417 →
4,917 → 5,417), while assuming it is **not** leaves a figure that drifts with
income (974.8, 975.0, 981.3, 991.6…). A constant that survives a changing
denominator is the signal; see also the standing warning about checking whether
the denominator moved before explaining any per-unit figure.

The same decomposition recovered per-unit maintenance as a by-product: on the
turret-producing turns the per-region figure sits at 920.375 rather than 913, and
the gap is 44,392 turrets × 0.9 — matching the Medium maintenance table.

Both figures were later confirmed **directly**, without the decomposition, by a
capture taken with Auto-Pay off: the itemised `N gold is required to maintain
your regions` line divides exactly by 913 at four empire sizes from 15 regions
(13,695 gold) to 6,837 (6,242,181), across two separate games and every region
mix — so the rate is flat, with no dependence on type or size. On the same
capture a turret-only army was charged exactly `trunc(0.9 × turrets)` at four
sizes up to 219,032 turrets (197,128 gold), confirming the Medium table's
figures are literal gold rather than a ratio.

Region upkeep is the dominant drain: that 6,837-region empire owed 6.2M on land
against 197k on a 219,032-strong army. IB charges both figures as of the
constants in `balance*.go` (`RegionUpkeepPerLand`, `Maint*Tenths`); before that it
charged 2 gold per region and ten times BRE's per-unit rate, which made expansion
effectively free and armies disproportionately expensive.

IB's config field **Max Tax Rate** is *not* BRE's Planetary Tax Rate, despite
having started life as a misreading of it. BRE caps nothing — its own prompt
offers `New Tax Rate [0-100]` regardless of that config value. IB keeps a
cap as a deliberate divergence (ceiling `MaxPlayerTaxRate`, 50), separate from
the crown tax rate (`PlanetaryTaxRate`). It binds the computer barons as well as
the players, and a setting of 0 is a ceiling of zero rather than "no cap set" —
it read as the latter for the AI alone until #203.

## Score (distinct from Net Worth)

The scores board shows **Score** and **Net Worth** as separate columns. Net
Worth is the wealth snapshot above; **Score is cumulative and earned**, starting
at 0 and rising only when the realm does something. It is a **32-bit integer at
empire record +0x286** — the field `show_scores` prints; Territory and Net Worth
beside it are computed by helpers rather than stored.

**Every award, read out of the binary 2026-08-23:**

| action | award | routine |
|---|---|---|
| a turn played | **flat 213** | `run_player_turn`, BRE.EXE 0x03a4f |
| won attack | **82 x regions captured** | `resolve_regular_attack`, BRE.OVR 0x010405 |
| total conquest | **192 x regions captured** | same routine, 0x0102b0 |
| nuclear strike | **Random(900)** | `launch_nuclear_attack` |
| chemical strike | **Random(700)** | `launch_chemical_attack` |
| biological strike | **Random(400)** | `launch_biological_attack` |
| won pirate raid | **Random(300) + 100** | `launch_pirate_raid` |

**The three missiles are rolled, and the per-turn award is not** — corrected
2026-09-03, after a 2026-08-23 pass recorded all four as flat. The four
aggressive routines and the pirate raid write the field through the same
sequence — `add di,0x286`, push the pointer, load the immediate, `call
0c03:0ed0`, push the result, `call 0c03:0f10` — at `+0x24db`, `+0x29bd`,
`+0x2c21` and `+0x1334`. The pirate site names `0ed0`: 100 is added to its result
before the add, giving the `Random(300) + 100` already verified from play. The
per-turn award at `BRE.EXE +0x3a4f` has no `0ed0` call between its immediate and
the add, which is what a genuinely flat award looks like.

The per-turn award is a plain `push 0x00D5` — size-independent and hardcoded,
which closes a question that stood open for months: it is a constant, not the
realm's net worth at creation. The two attack sites are told apart by the report
each one follows — the higher rate sits under "You have crushed the enemy
completely!", the lower under "You won the battle!" — and both are gated the same
way: an interplanetary attack always scores, a local one only when the league's
Local Attack Scoring byte is set.

**Nothing subtracts Score, and no realm ever changes another's.** Across both
binaries every write to +0x286 is one of the seven above, and each writes the
acting player's own record. So a repelled attack pays the defender nothing and
costs the attacker nothing, a failed pirate raid is free, and riots and spoilage
leave Score alone. IB's earlier model — an award scaled by casualties, a
defender's bonus, a loser's penalty, a raid penalty — was invented throughout and
is gone.

**Two earlier notes here were wrong**, and both read like proofs, which is why
they are named rather than quietly deleted:

- *"213 appears nowhere in either binary, so the award is computed."* The search
  was for a 32-bit 213; the instruction carries a **16-bit** immediate.
- *"Score is a Real48 at +0x28A, written from two sites, neither per-turn."*
  Wrong FIELD. +0x28A is the last-played timestamp `run_door_session` stamps from
  the clock global — the same global the Gooie launch countdown reads. Its two
  writers are session bookkeeping.

The sweep that missed the real field looked for the offset baked into an
instruction's modrm. Six of the seven award sites reach it with a separate
`add di,0x286` instead, so none of them matched. See the `bre-gather` skill.

**IB implements all seven** (`ScorePerTurn`, `CombatScoreWinPerRegion`,
`CombatScoreCrushPerRegion`, `NukeScoreRoll`, `ChemScoreRoll`, `BioScoreRoll`,
`PirateScoreBase`/`PirateScoreRoll`), with Score floored at 0.

## Attack types

**One LOCAL attack per turn, of any kind.** This bounds the Attack Menu and
nothing else. The interplanetary attacks described below are not subject to it:
they run on their own per-day allowances — the sysop's Max Individual Attacks,
Max Group Attacks and Max Terrorist Operations — which `reset.hlp` describes as
deliberately adjustable so a realm can or cannot destroy "a smaller opponent in
several strikes at once". IB models those as `Empire.AttacksToday`,
`GroupAttacksToday` and `TerrorOpsToday` against the matching `Config` caps.
`GroupAttacksToday` counts only the group attacks a baron creates; joining one
is not limited.

The Attack Menu is a forced turn stage
(stage 11 of `run_player_turn`, `BRE.EXE 0x03da5`), and `run_attack_menu`
(`BRE.OVR 0x011e2a`) re-draws it only while the key pressed is not the quit key
AND the flag at `[0x22d8]` is clear. All four handlers —
`resolve_regular_attack`, `launch_nuclear_attack`, `launch_chemical_attack`,
`launch_biological_attack` — set that flag in the same block that reports the
strike landed. So a conventional attack and a WMD are interchangeable and
neither leaves room for the other, and `launch_nuclear_attack` has exactly one
caller, so no second route to a local missile exists.

Aborting does not spend the turn. Declining the arms dealer's price returns to
the menu with the flag clear — captured live in `cap/kd3-01.cap`, where
`Deal? (Y/n) No` is followed by a redrawn Attack Menu while the same prompt
answered `Yes` goes straight to End of Turn Statistics.

**The accounting sits ABOVE the strike in both games, which is what makes it
easy to misread.** Neither `launch_nuclear_attack` nor IB's `NuclearStrike`
touches a turn counter; the original uses `[0x22d8]` around the menu loop and IB
uses `TurnProgress.AttackDone` around the menu stage. Reading the strike routine
alone suggests, wrongly, that missiles are unlimited.

In IB an attack cannot be repeated by leaving the session after it: the menu
action sets `AttackDone` in the same save that applies the strike, so a turn
resumed after a boot or a dropped connection goes on past the Attack Menu.

- **Regular attack** — direct assault; the winner takes some of the
  loser's regions. Losses are asymmetric, and the asymmetry is an outcome of the
  strength ratio rather than a pair of rates: see "The regular attack's
  casualties and capture" under the combat section, which supersedes the earlier
  reconstruction from two live samples.
  - **Quick Strike / Extended Battle** (`attack.hlp`): these belong to the
    **IBBS individual attack**, not to local combat and not to group attacks. A
    live local Regular Attack offers no variant menu, and `breins.txt` gives a
    group attack no type choice either. A **disassembly of BRE.OVR's IBBS attack
    unit** settles it: the three-item menu is drawn inside `Indiv. Attack Force`.
    See "Individual attack variants" below.

  Region **capture** follows `min(loser regions, max(RegularAttackCaptureFloor,
  trunc(the Attack Rewards share × loser regions / 100)))` — BRE's own chain and
  nothing more. IB multiplied a net-worth **density factor** into the share
  (50–200%, the attacker's net worth per region over the defender's) until
  2026-08-26; the binary reads the defender's region count and the level
  constant and nothing else, so it went (#200). The rate comes from a **live
  region-count sweep**
  (2026-07-21, Attack Rewards = Medium, five points 30–574 regions) gave a clean
  formula: **a ~15-region floor** below ~150 regions, **~10% above** — and it is
  **independent of the strength ratio** (verified 1.3×–4×). So a small realm loses
  a big share (a 100-region defender loses 15 = 15%), a large one ~10% (a 574-region
  defender loses 57). `attack.hlp`'s "20%" is likely the *High*-rewards value;
  Medium is ~10%. (An earlier "scales with the strength ratio" reading was an
  artifact of comparing victims of different *sizes* across resets — the count
  sweep corrected it.) The **loser only loses regions if it is the defender** — a
  losing attacker never loses land. In BRE the **winner then picks which region
  *types*** to take (a region picker); IB does the same on the human path (#58) —
  the winning attacker chooses the captured composition, decoupled from the
  proportional mix the loser bleeds, while the AI and group attacks auto-allocate.
  **Which regions the loser gives up is not chosen by anyone**: BINARY-VERIFIED,
  `resolve_regular_attack` passes the count to the proportional remover
  `056d:11f1` (`BRE.OVR 0x0100dc`), which draws on all nine types, **Waste
  included**, and then adds that same count to the winner's untyped pool at
  `+0xba` (`0x0103db`). Nothing adds to the winner's Waste, so **captured ruin
  changes hands as clean land** the winner types in the picker. IB moved it
  across as Waste, with only the clean part reaching the picker, until
  2026-10-25.
  Like BRE, the attacker first picks a **committed force** — how many
  Troopers/Jets/Tanks/Bombers to send (jets usable only up to `Carriers × 100`).
  Only the committed units add offense, and only they take the loss; held-back
  units stay home and unhurt.
  The win **captures regions and takes no gold** — BRE's Regular Attack rewards
  land, not money (*"a successful assault brings you extra regions"*, `breins.txt`;
  gold-to-bank is the separate pirate-raid path). Either way a
  large empire is ground down over many attacks, while a small one can lose its
  last regions in one, which eliminates it (and the conqueror absorbs its
  surviving military).

  **A local attack is paced by the TURN, and by nothing else — there is no
  per-day allowance on it.** BINARY-VERIFIED (`run_attack_menu`, `BRE.OVR`
  0x3621-0x3803): the routine clears a flag at 0x3630, and its loop at 0x3635
  re-runs only while the choice is not the quit key **and** that flag is still
  zero, so the first handler to complete an attack breaks the loop and sets
  empire record `+0x274`. One completed attack of ANY kind — regular, nuclear,
  chemical, biological or a pirate raid — ends that turn's visit to the menu, so
  a baron gets at most `TurnsPerDay` attacks a day and cannot press two in one
  turn. `cap/kd3-01.cap` agrees across 188 turns: never two attacks in one turn,
  and up to six in a day on eight turns.

  `Config.MaxIndividualAttacks` is therefore an **interplanetary** allowance
  only, spent by the **Indiv. Attack Force** (#62) — one baron striking one named
  baron on another planet. BRE's own editor help calls the setting
  "InterBBS: Max Individual Attacks" and its text "the number of individual
  Inter-BBS Attacks allowed per day" (`game/reset.hlp` 202-208), and the three
  local launch routines hold no counter and no refusal string; `…  individual
  Strike(s) per day!` belongs to `run_interbbs_attack_menu` (verified
  2026-09-05). IB counted local attacks against it, and defaulted it to 3, until
  2026-09-18 — which cost a baron on an eight-turn board five of their attacks a
  day. The count resets at daily maintenance. Group attacks, terrorist ops and
  bombing ops have their own separate allowances.

  **The default is 1. BINARY-VERIFIED** (`BRE.OVR` 0x44db9, in the reset routine
  `reset_game_data` calls): the reset writes four consecutive words into the
  settings record, which `show_game_settings` prints as four consecutive screen
  lines —

  | Field | Screen line | Default |
  | --- | --- | --- |
  | `+0x62` | Maximum Individual Attacks Per Day | 1 |
  | `+0x64` | Maximum Group Attacks Per Day | 1 |
  | `+0x66` | Maximum Terrorist Ops Per Day | 10 |
  | `+0x68` | Maximum Bombing Operations Per Day | 5 |

  The offsets are pinned by the printer rather than assumed: `show_game_settings`
  loads string `cs:0x399` and prints `[0x28b4]+0x62` beside it, then `0x3be`
  with `+0x64` and `0x3e3` with `+0x66`. `cap/20240527-134Pho_Lazarus_Public.cap`
  corroborates — that board left Terrorist Ops at 10 while raising Individual
  and Group to 2. IB's reset writes all four of these defaults (from
  2026-09-23; Group, Terror and Bombing were 4, 25 and 4 before).

  A cap of 1 binds only the interplanetary strike, which is repeatable inside a
  turn because `indivAttackForce` returns to the InterPlanetary menu. Nothing
  else paces it, which is why the original ships a cap here and none at home.

  **IB adds a local allowance of its own: `Config.MaxLocalAttacks`** (Max Local
  Attacks/Day, default **0** = no daily limit). The original has no such setting;
  a sysop who wants one can cap a baron's attacks on the board per day on top of
  the turn's one attack. It counts every local attack that ends the turn —
  regular, nuclear, chemical, biological and a pirate raid — in
  `Empire.LocalAttacksToday`, incremented in the same save as the strike, and
  resets at daily maintenance. A spent allowance is refused before a target is
  chosen. It is a league rule, carried in the ruleset with `omitempty`, so a
  league that leaves it at 0 sends the same bytes and fingerprint as before it
  existed.

  **The computer barons carry a daily cap of their own,
  `AIMaxLocalAttacksPerDay` (3, `balance_ai.go`).** IB's own: the AI's pacing is
  IB's design, and a human keeps the turn's one attack with no daily limit. Left
  uncapped, a bot attacks on every turn it judges favorable and eliminates about
  4.8 of 8 realms in 60 days; at 3 it is about 1.7 (24 seeds, 2026-11-27). It
  counts in the same `LocalAttacksToday`, which resets at daily maintenance, and
  a lower `MaxLocalAttacks` still wins.
- **Nuclear attack** — turns enemy regions into waste. BINARY-VERIFIED
  (`BRE.OVR` `launch_nuclear_attack`, unit `ovr_00e809` +0x225e):

  ```
  cost    = min(targetRegions * 3543, 50,000,000)
  percent = 7 + Random(3) - Random(3)          -- a 5-9% band, centerd on 7
  ruined  = targetRegions * percent / 100      -- truncated
  ```

  The ruined count is taken out of the target's mix proportionally — *including*
  any waste it already holds, so a realm that is already half-ruined absorbs part
  of the next strike with land that was ruined anyway — and the same number is
  added back as Waste. **No land changes hands, nobody dies, and no realm can be
  eliminated by a nuclear strike.** Against a small realm the truncation can
  round the damage to zero.

  **The strike is not intercepted.** Nothing in the routine reads the target's
  SDI or turret count; its only reads of the target record are the realm name and
  the region total. SDI's "up to 50% of incoming missiles" (breins.txt) is the
  interplanetary path, and `whatsnew.doc`'s much older "Missile Bases now help
  defend against incoming Nuclear Missiles" does not survive into v0.988's local
  routine. IB previously scaled the damage by `(100 - SDI)`; that was IB's own
  invention and is gone.

  The price is quoted only after a target is named — all three missile screens
  reach one shared arms-dealer routine (`offer_black_market_weapon`, +0x206a)
  that prints the figure and takes a yes before deducting anything — so IB asks
  for the target first, then quotes. **That routine settles the bill against
  gold in hand PLUS the bank**: it compares the price against the sum, then takes
  whatever gold on hand cannot cover straight out of the bank.

  **IB diverges here, deliberately, since 2026-09-12.** A missile is charged
  against gold in hand only; short of it, the sale is refused and the screen
  offers the bank — withdraw the shortfall where you stand, or open the bank
  menu. Savings are then spent by an answer the player gave rather than by a
  purchase that reached past what they were holding. The same offer covers every
  other quoted price that can outrun the purse (covert ops, the three
  interplanetary ops, attacks, trade deals, bids on an allied market); buying
  regions keeps its own refusal.

  The attacker also gains **`Random(900)` Score**. Empire field +0x286 is the
  Score: it is written by eight aggressive actions and read by the empire status
  screen, the scores table's middle column, and the recon record. The draw is
  unrelated to the damage, so a strike that ruins nothing still pays.

  **The sibling awards, recovered in the same pass (for #103):**

  | Action                          | Score award              |
  |---------------------------------|--------------------------|
  | Nuclear strike                  | `Random(900)`            |
  | Chemical strike                 | `Random(700)`            |
  | Biological strike               | `Random(400)`            |
  | Pirate raid                     | `Random(300) + 100`      |
  | Send spy                        | `Random(30)`             |
  | Regular attack (two branches)   | a battle figure × 192, × 82 |
  | Returning interplanetary attack | a battle figure × 233    |

  The two regular-attack awards sit behind a league config byte (config record
  +0x3d8) and need their own pass before IB adopts them.
- **Chemical attack** — the nuclear missile's little brother: it ruins a third
  as much land, and gasses the people, the morale and the popular support on top.
  BINARY-VERIFIED (`BRE.OVR` `launch_chemical_attack`, unit `ovr_00e809` +0x25f0):

  ```
  cost    = min(targetPopulation * 94 + targetRegions * 2037, 50,000,000)
  percent = 3 + Random(3) - Random(3)          -- a 1-5% band, centerd on 3
  ruined  = targetRegions * percent / 100      -- truncated, then made Waste
  killed  = targetPopulation * 20 / 100        -- a FLAT fifth, no roll at all
  morale  = round(morale  * 3/4)               -- record +0x8e
  support = round(support * 2/3)               -- record +0x92
  ```

  `targetPopulation` is in the original's unit of **one million**, so IB divides
  its own head count by `PopBREUnitScale` before pricing the shot. The damage
  percentages need no such conversion, being unit-free.

  The land damage goes through the very same region-to-waste helper the nuclear
  strike uses (`056d:18f0` — remove the count proportionally across the nine
  region fields, then add it to Waste at +0xb6), which is what `whatsnew.doc`
  records as "Local Nuclear & Chemical Missiles … now makes regions into WASTE
  regions instead of destroying them". **IB used to destroy the land outright**,
  and to kill troopers, and to scale everything by `(100 - SDI)` — none of the
  three is in the routine.

  **Not intercepted either.** The routine's only reads of the target record are
  the realm name, the region total, the population, morale and support: no SDI,
  no turrets, and no tanks. `whatsnew.doc`'s "Tanks now help defend against
  incoming Chemical Missiles" is an entry from before v0.988 and does not survive
  into the shipped routine, exactly as its nuclear/missile-base twin does not.

  Attacker sees the ruined-region count and the civilian toll, in that order;
  the victim's log gets both plus the famine that follows. Score: `Random(700)`.
- **Biological attack** — kills people and troopers, halves military morale, and
  touches no land at all. BINARY-VERIFIED (`BRE.OVR` `launch_biological_attack`,
  unit `ovr_00e809` +0x2ac6):

  ```
  cost      = min(targetTroopers * 23 + targetPopulation * 434
                  + targetRegions * 1237, 50,000,000)
  killed    = targetPopulation * (10 + Random(4) - Random(2)) / 100   -- 9-13%
  troopers -= targetTroopers  * (15 + Random(6) - Random(4)) / 100    -- 12-20%
  morale    = morale / 2                       -- an integer divide, truncating
  support   = round(support * 2/3)
  ```

  Same population unit as the chemical missile. The routine never reaches the
  region-to-waste helper, so the land is untouched — including its waste.

  The **Score lands on the sale**, before any damage is rolled, so a plague that
  kills nobody still pays its `Random(400)`.

  Attacker sees the trooper toll and then the civilian one — the reverse of the
  chemical report's order, which leads with land.

  **None of the three can eliminate a realm.** The nuclear and chemical strikes
  leave every region on the target's books as waste, and a percentage of a
  population never reaches zero. IB used to declare a realm "utterly conquered"
  on a chemical or biological strike; that was IB's own and is gone.

  **No per-day cap on any of the three, locally.** Every "N per day" limit BRE
  has is inter-BBS: the four `*` config knobs (Individual Attacks / Group Attacks
  / Terrorist Attacks / Bombings per day), and the refusal strings that enforce
  them (`… individual Strike(s) per day!`, `… Group Strike(s) per day!`,
  `… Terrorist Operations per day!`) belong to `create_group_attack` and
  `run_interbbs_attack_menu` alone. The three local launch routines hold no
  counter and no such refusal — gold, turns, and the **Local Attacks** switch are
  the only limits (verified 2026-09-05).
- **Attack pirates** — the nine pirate factions are living raiders, not a
  fixed difficulty ladder: their strength is random (any faction can be the
  strongest). **They START with a hoard**, so raiding one pays from the first
  turn rather than only after players have been robbed for days — see "The
  starting hoard" below. Their **names are IB-original** (BRE's coined names are its own
  creative work). Pirates raid players at random; the rate and the retry are
  binary-verified and given under "How often" below. (This paragraph used to
  open by stating IB's old flat 20%-plus-5% guess as though it were current,
  two sentences above the correction that retired it. Corrected 2026-09-08.)
  A raid carries off a
  share of **one** of the victim's holdings, drawn at random — never bombers or
  carriers, and never the victim's regions; the game grants a raiding pirate new
  regions instead, so a pirate that just raided is fatter. The draw is BINARY-
  VERIFIED (`BRE.OVR` at `0x35e30`: one `Random(16)` feeding an eleven-way ladder
  that selects a single victim field and a single name from the six-entry table
  after `" has captured "`): **troopers, jets, turrets, tanks 3/16 each, gold and
  agents 2/16 each**. Thirty-five raid notices across five captures never name
  two things, which is this draw and not a display limit. **Faces 11-15 read the
  victim's Trading Market listing instead of its inventory** — see the escrow
  entry below.

  **The starting hoard (BINARY-VERIFIED).** A `BRE RESET` leaves all nine
  factions holding stock, and IB seeded them empty until 2026-09-12 — which made
  a new league's Attack Pirates screen worthless, since a faction with nothing
  stolen has nothing to take back. The figures come from **54 faction records
  across six live resets** (`cap/pirate-seed-20260912*.cap`), read out of
  `game.dat`, where the table sits in the 541 bytes past the 25 empire slots —
  base 25, stride 57, a 25-byte name then eight int32 fields. In memory the
  fields start at `DS:0x7940`, same stride.

  | slot | holds | generator | read at |
  | --- | --- | --- | --- |
  | +0x00 | troopers | `Random(7000)` | `mov ax,0x1b58` |
  | +0x04 | tanks | `Random(4000)` | `mov ax,0x0fa0` |
  | +0x08 | jets | `Random(7000)` | `mov ax,0x1b58` |
  | +0x0c | turrets | `Random(9000)` | `mov ax,0x2328` |
  | +0x10 | regions | `Random(75)` | `mov ax,0x004b` |
  | +0x14 | agents | **always 0** | `xor ax,ax` |
  | +0x18 | (nothing) | 50 + `Random(1000)` | `mov ax,0x3e8` then `add ax,0x32` |
  | +0x1c | gold | **500,000 + `Random(300)` × `Random(300)`** | two draws, `mul dx`, `add ax,0xa120` / `adc dx,0x7` |

  **Which unit is in which slot comes from the code that reads the record**,
  not from the seeder: the steal ladder in `resolve_pirate_attack` pairs each
  slot with its spoil name (troopers +0x00, jets +0x08, turrets +0x0c, tanks
  +0x04, gold +0x1c, agents +0x14, regions +0x10), and the reclaim in
  `launch_pirate_raid` divides the same slots by 3 or 4 to match. Nothing in
  either binary references +0x18, so the 50 + `Random(1000)` roll is dead and a
  new faction holds no agents. Until 2026-11-10 IB labeled the slots in the
  spoil-name table's order, which gave jets, turrets and tanks the wrong rolls
  and seeded agents from +0x18.

  The loop runs nine times (`cmp word [bp-0x2],0x9`), one per faction.

  **Why a static search could not find this, which is worth keeping.** No scan
  locates the seeder: not the pointer form (`add di,0x794x`), not direct or
  immediate stores, not even every occurrence of the raw displacement bytes
  anywhere in either binary. That search returns nine references in
  `launch_pirate_raid` and three in `resolve_pirate_attack` and nothing else, and
  IB's own code asserted "nothing seeds a faction" on the strength of it. The
  reset builds the records at a DIFFERENT address and writes them straight to
  `DATA\GAME.TMP`, so the address a scan looks for is never touched at reset.
  **A search that comes up empty bounds what was searched, not what exists.**

  What did find it: a write watchpoint under a DOSBox built with the heavy
  debugger. `BPINT 21 40` on the DOS write showed the file being composed —
  2,489 bytes of header, then 26,725 of empire slots, then **513 = 9 × 57** from
  `DS:0x7960` — and a `BPM` on that region caught the seeder mid-write
  (`1398:797E - 00 -> 03`). The recipe is in the `bre-gather` skill.

  Fitting 54 live samples got gold's shape wrong in a way the samples could not
  show: its product of two draws looked like a wide flat roll fitted to the
  mean. The fit also read the 50 + `Random(1000)` slot as agents, because the
  fields were labeled in the spoil-name table's order; the code that reads the
  record says otherwise (above). A distribution fit can match an average and
  still be the wrong mechanism.

  The raid chance, the take, the faction's share, the land a raid grants, the
  caps, the seed rolls, the battle losses and the reclaim divisors below are
  the base values of `[pirates]` in a mod's `values.toml` (#351); the numbers
  here are what an unmodded game uses. The 1-in-10 retry is not a key: a retry
  chance of 1 in 1 would never end.

  **When it happens** (BINARY-VERIFIED, `process_economic_production`, call at
  `BRE.OVR` `0x34b63`): at the start of a turn, after the turn's units are built
  and before its gold income is added to gold in hand (`+0x66`). This turn's
  units can be taken and this turn's gold cannot. `process_end_of_turn` never
  calls the raid. IB rolls it in `World.StartTurn`, between `Manufacture` and
  `CollectIncome`; until v0.3.2 it rolled as the turn ended (#447).

  **How often**: the roll is `Random(20) <= min(6, regions/1200 + 2)`
  (`0x35db5`), so exposure RISES WITH THE REALM — 3-in-20 for a small realm up
  to a 7-in-20 ceiling at 4,800 regions. Afterward a 1-in-10
  roll re-runs the whole routine with a freshly picked faction (`0x363ba`, a
  recursive call), so a turn can carry several raids. A missed roll still
  reaches it (`0x35df7`). A raid that takes nothing does not: a zero take jumps
  straight to the routine's end (`0x35f9b`), so it grants no regions, sends no
  notice and rolls no retry. Any holding under 33 takes nothing, as does a
  market face with no listing. IB's old flat 20% plus a
  5% "second raid by a different faction" was a guess; neither shape is in the
  binary.

  A mod's `pirates.star` can replace this decision: which faction raids, what
  it takes, and how many times (`docs/mods.md`). Unless an order names a
  `share` or a `land`, how much each raid takes and the regions it is granted
  are as described here; an order that names `land` grants it even when the
  raid took nothing.

  **The faction's defense** (BINARY-VERIFIED, settled 2026-11-10) is
  `turrets/2 + troopers/3 + tanks`, built at `launch_pirate_raid +0x0a45` from
  slots +0x0c, +0x00 and +0x04, which the slot mapping in the starting-hoard
  table names. IB's `PirateFaction.Defense` already matched.

  How much it takes is BINARY-VERIFIED too (`BRE.OVR` at `0x35f66`: a 32-bit
  divide by `0x21`, then a min against `0x5dc0 + Random(0x3e8)`):
  **`min(holdings / 33, 24000 + Random(1000))`** — about 3%, with a *jittered*
  cap. Six trooper notices in the captures reproduce `holdings / 33` exactly
  (15 of 510, 16 of 528, 90 of 2,976, 88 of 2,909, 1,058 of 34,933, 1,551 of
  51,187), and the three largest takes seen — 24,048 and 24,546 turrets,
  24,415 tanks — land inside the 24,000–24,999 band rather than on one ceiling.
  The earlier reconstructed "5%, capped at 24,999" was about two-thirds too
  harsh and read the jitter's top as a flat cap.

  **The faction keeps three times what the victim loses** (BINARY-VERIFIED,
  `resolve_pirate_attack` `+0x342` to `+0x553`, `BRE.OVR` `0x36018` to `0x36229`): every face subtracts the take
  from the victim once and adds `take × 3` to the faction's slot (`mul_i32` by 3,
  then `add_i32_indirect`), before the caps clamp it. A raid that costs you 1,000
  troopers puts 3,000 in the faction. IB credited 1× until 2026-11-10, so its
  factions refilled at a third of the original's rate and paid little to attack.
  Read from the code only; no capture shows a faction's holdings before and
  after a raid on a player.

  **Gold** takes confirm the order (**When it happens**, above): a raid takes
  1/33 of what was left in hand from the turn before. Of 130 gold raids in
  `cap/`, 127 land in the 24,000–24,999 cap band. The other three match to the
  gold piece, both in the take and in the gold in hand after the turn's income:
  839 of 27,718 (`eots-ibbs-01.cap`), 89 of 2,962 (`kd3-01.cap`) and 4,891 of
  161,424 (`121125-666H4H_Camembert_Public.cap`, where the gold before the raid
  is worked back from the total after it).
  **A faction's army is nothing but stolen goods.** BRE keeps no strength stat for
  a faction: its defense is computed live from its loot as
  **`tanks + turrets/2 + troopers/3`** (`BRE.OVR` `0x3671b`). Apart from the
  reset's seeder, the only writes to a faction's record are the raid-steal path
  and the raid-resolution path. **A raid on a player is not a battle**, so a
  faction whose stock has been beaten down robs you exactly as well as a fat one
  and arms itself from the proceeds. Faction strength is consulted only when
  *you* attack *them*.

  A player's raid commits troopers/jets/tanks at **`troopers/2 + jets +
  tanks*2`** and wins on strictly greater. **Both sides take casualties either
  way**, computed before the win/loss test: the attacker loses
  `Random(5)+2` percent of what it committed, the faction `Random(10)+4` percent
  of what it holds. A winning raid is therefore never free (#119).

  A win hands back **1/3** of the faction's gold, regions, agents and troopers
  and **1/4** of its jets, turrets and tanks. Three consecutive raids on one
  band in `cap/kde3-01.cap` confirm it: gold 3391→2261→1507 and agents
  1460→973→649 decay by exactly 2/3, turrets 8516→6387→4790 by exactly 3/4,
  while troopers, jets and tanks fall faster because they also pay battle
  losses — those three are the types the faction commits to the fight, so they
  are docked twice and turrets are not. So
  one raid recovers a third of what a faction holds, two recover 5/9, three 70% —
  which is why one attack sometimes suffices and two or three usually do.
  **A winning raid that seizes pirate-held land opens the same region-type
  picker a Regular Attack uses (#21)**, while a raid on a landless faction yields
  only gold and military.

  Hard caps on what a faction can hold, read from the clamp sites themselves
  (`BRE.OVR` `0x3629c` and `0x36a59`, each a min against a literal, applied at
  the end of every raid and again after a player beats the faction):

  - troopers **300,000**
  - jets **400,000**
  - turrets **400,000**
  - tanks **200,000**
  - agents **200,000**
  - regions **300**
  - gold **600,000,000**

  A raid that takes something also grants the
  faction `Random(25)` regions. This supersedes the earlier reading of the
  BRE.EXE table at `0x14ede` — that table is some other set of limits.
  Military listed on the Trading Market is NOT safe from pirate raids: five of
  the sixteen faces of the raid die take from the listing rather than the
  inventory (see "Escrowed goods are safe from attacks, but NOT from pirates").
- **Group vs. individual** (interplanetary) — a solo strike returns double;
  a group attack shares the returns.

**Gooie Kablooie** — the ultimate weapon, aimed at an entire enemy planet
rather than one empire, and one per planet at a time. IB implements the original's lifecycle (#16): begin
construction against a named planet → any baron funds it a million gold at a time
→ complete → three days' construction → it launches itself → in flight → arrival
→ a five-day siege. It can be dismantled before it flies and the gold is not
refunded.

**IB abandons a weapon on a planet with no realm** (`abandonOrphanAnnihilator`,
daily maintenance). Once the planet holds no realm at all, a weapon that has not
launched, paid for or not, is scrapped and its target told, as for a
dismantling. It used to stand until the next reset after its builder was purged
for inactivity, with no Coordinator to dismantle it, and listed on the target's
Incoming view throughout. A realm killed in battle stays as a husk until the
next day's sweep, so its owner has that long to rebuild before the weapon goes.
One already in the air flies on. BRE's handling of this case has not been
checked.

**The Queen Royale puts in her share when construction starts — BINARY-VERIFIED**
(`fund_gooie_kablooie`, BRE.OVR 0x027bc5-0x027c93): the lesser of a fifth of the
cost and one million for every two million in the planet's refund pool
(`World.RefundPool`, the purse her tax refund is paid from), taken out of that
pool (`AnnihilatorQueenCostDivisor`, `AnnihilatorQueenPoolPerMil`). A Lazarus
capture shows 5 million against a 371 million cost, leaving 366, and 0 on a
later weapon when the pool was low. A fresh game's pool is too small for her to
give anything. Barons' payments are capped by the gold they hold, in whole
millions, and IB no longer files a news line for each one; the original's news
covers only the start and the completion.

**Who may call it off is the elected BBS Coordinator**, from item 1 of the
Coordinator menu — the original's *Dismantle Gooie*. Standing a strike down is a
diplomatic lever rather than a change of mind: the planet makes peace and calls
off the weapon still aimed at its new ally, over the builder's head (#45, built
2026-08-18). Nobody else may stand it down, and nobody launches it: **funding
reaching its target is the whole trigger** (#114, built 2026-08-23). The funding
routine stamps a launch date of `now + 3.0 days` (BRE.OVR 0x27a47, a Real48
3.0) and reports the hours left — "Gooie Kablooie Complete. / Launch to <planet>
in N hours. / Gooie is awaiting launch." **IB stamps the same instant** (`Annihilator.LaunchAt`), and did not until
2026-09-10: it scheduled by whole game day, so the desk could only ever say 72,
48, 24 or 0 hours, and said **0 for the whole of launch day** — the weapon's day
had come but the launch waits for a run. The weapon now goes on the planetary
run as well as at daily maintenance, for the reason a group attack does (the
planetary step runs several times a day), and the desk counts down in the short
form the Join Group Attack table uses. A record saved before the instant still
launches on its game day. No launch prompt exists anywhere in the
overlay, and *Dismantle Gooie* sits on the Coordinator Ops menu
(`run_interbbs_operations_menu`) beside Modify Diplomacy and Global Recon
Request, not on the weapon's own desk.

**The Coordinator cannot call off a group attack.** IB had a *Call Off Attack
Party* item (#270) through v0.2.9, removed because it let a board hide forces:
units in an assembling party are out of reach of any attack, and a call-off just
before departure handed them all back (#381).

The **funding cost is binary-verified** from BRE.OVR's overlay unit at 0x27441
(the routine at 0x277A0-0x27950), in millions of gold:

    cost  = round(targetPlanetLand x 0.0044743) + 100     { land floored at 1000 }
    cost  = min(cost, 5000)
    ratio = targetPlanetLand / ourPlanetLand
    cost  = cost x 2.0   if ratio > 4
            cost x 1.5   if ratio > 2
            cost x 1.2   if ratio > 1

so the weapon is priced against how much bigger the target planet is than yours.
The constants are `Annihilator*` in `balance*.go`.

**The siege is binary-verified** from the daily resolver (`resolve_gooie_attack`,
BRE.OVR 0x47c52), called once a day from `run_daily_maintenance`. The weapon
lands with a strength of 100 and a five-day counter, and each day:

    day 5 (arrival):  every realm loses regions / 10   { 10% }
    days 4..1:        every realm loses regions / 20   { 5%  }
    counter--, and at zero the weapon is gone

The share is taken from what the realm *still holds*, so five days cost it
`1 - 0.9 x 0.95^4` = about 26.7% of its land rather than a flat 30%. Three things
the resolver does **not** read: the weapon's own remaining strength, the
defender's SDI (#111), and anything else at all — strength is hit points, not a
damage multiplier, so a weapon battered to 1% bites as deep as a fresh one. It
**does** call `is_under_protection` (056d:19b5) per realm and skip anyone still
under new-realm protection.

**Killing it is a planet-wide effort, and jets are the only thing that can do
it.** BRE asks every baron at the top of their turn — `run_player_turn` calls the
jet-attack routine (BRE.OVR 0x2827b) directly, so it is not hidden behind a menu
— and refuses a baron with no jets outright: "Only Jets can attack Gooie
Kablooies due to their dynamic structure". The math, from 0x28897-0x28961 and
0x2879d-0x287d3:

    required = min(2,000,000,000, planetLand x (planetLand / 750 + 15))
    knocked  = min(75, jets x 100 / required)          { percent, truncated }
    jetsLost = jets x (33 + Random(5) - Random(5)) / 100

`planetLand` is every living realm's regions on the *defending* planet, so a big
planet has to raise more jets to save itself. The **75% ceiling per sortie** is
what makes it cooperative: no single air force, however large, can finish the
weapon in one wave. The jets are spent whether they connect or not.

**IB's own divergences here.** The flight is a fixed two days
(`AnnihilatorFlightDays`) where BRE's is the league's real packet transit.

**Several planets can besiege this one at once**, one weapon per builder board,
and the jets pick their target from the original's numbered list (" #  From /
Strength / Days Until Self-Destruct", with its "Enter Gooie Number" prompt —
both strings are in `launch_gooie_kablooie`, which despite its name is the
DEFENDER's screen — its only caller is `run_player_turn` at `0x03dc1`, stage 12
of that routine's turn state machine, after the Attack menu (stage 11,
`0x03da5`) and before the Trading Market (stage 13, `0x03df0`) and the
InterPlanetary menu (stage 14, `0x03e06`), so it is a forced turn stage rather
than a menu item and is offered on EVERY turn. IB ran it once per
ENTRY, ahead of the turn loop, until 2026-09-14). IB tracked a single weapon until
2026-09-13, and a second board's was not merely unlisted but folded into the
first's record: the launch warning fires only on the transition to flying, so
that planet's weapon was never announced, and whether it landed came down to
whether its next status happened to arrive before its arrival instant. The three questions are asked in the
original's order, which is load-bearing: the yes/no FIRST, as an early way out of
a screen every baron is shown at the start of their turn (a "no" leaves at
`0x0f29` before the table is drawn); then the jets check, so a baron with none is
told rather than shown a list they cannot act on; then the number, asked even
when only ONE weapon is on the ground — the row loop has no count comparison
before the prompt. `World.Incoming` is the list; `IncomingOne` is the pre-list
save field, migrated by `EnsureIncoming`.

**The numbers are dense, and they have to be.** The "#" is the row loop's own
counter, incremented only for a record that passes the filter, and the typed
number is resolved by re-walking the list with that same predicate rather than by
indexing it — so a planet under two weapons always sees 1 and 2 with no gap, and
a weapon still in flight can be neither numbered nor selected by any number that
can be typed. IB's `Landed()` plus `landed[pick-1]` is the same arrangement.

**A number past the end is asked again, not treated as a cancel.** The original
reads it through a shared bounded-integer editor (`BRE.EXE 0x090e9`, reached from
both of this screen's number prompts and from `resolve_regular_attack`), which on
an over-max value shows the limit and loops back to its input loop keeping the
buffer. Only an empty answer leaves, because empty substitutes the MINIMUM and
this call site's minimum is zero. A negative cannot be typed at all: the editor
accepts digits, backspace, K, M, `>` and Enter, and silently discards everything
else. IB canceled on any out-of-range value until 2026-09-13, which threw a
baron out of a forced turn screen for a typo.

The gate on the whole screen is the same field twice over: the original counts
only records whose days-until-self-destruct is under five and skips the screen
when none qualify, and that same byte is what prints in the "Days Until
Self-Destruct" column. So the prompt is withheld unless a weapon has landed and
is counting down, which is what `Landed()` selects.

**The arrival crosses as an INSTANT, never as a day number.** `GameDay` is each
board's own count from its own first maintenance, so two boards' day numbers have
no relation to each other — and the status packet crosses between boards. Sending
`ArrivesDay` meant the target measured the sender's calendar against its own: a
target whose counter had run ahead **dropped a live weapon silently** (no record,
no news, nothing destroyed — a weapon that simply vanished between two test
boards), and one whose counter was behind was told it was 1,392 hours away.
`AnnihilatorStatus.ArrivesAt` carries the instant and the target translates it
onto its own count. Same fix, and the same reason, as `GroupAttack.DepartAt`.

Two wire details, both load-bearing. It is an RFC3339 **string**, not a
`time.Time`, because `omitempty` does not omit a zero struct: as a struct it
would ride on every packet in the league and change the bytes every board signs.
And it is **excluded from the origin signature** (`boardSigningBytes`, as
`Battles` is), because signing covers the marshalled packet — a board that
predates the field drops it on parse, re-marshals without it, and the signature
fails, refusing the WHOLE status rather than merely reading it without an
instant. `omitempty` does not prevent that: it protects every packet that does
not carry the field, never the one that does. That distinction is what the
Bulletins breakage (1da5698) cost a six-board league, and it is why no protocol
bump is needed here. The threat feed a SpyGuy reads was
already instant-based (`ThreatAt(d.LaunchAt)`) and was never affected.

**Dismantling tells every baron on the planet directly**, in their own event log,
not only in the planet news: the weapon is funded out of the planet's pockets and
one office holder can scrap it, so the people who paid must not have to notice a
news line to learn it is gone. Nothing is refunded, and the notice says so. It
also says who ordered it. Without that notice a scrapped weapon is
indistinguishable, from the funders' side, from one that went missing in transit.

**The builder re-announces a weapon in flight on every planetary run, and this is
IB's own design.** The original sends nothing at all during the flight and one
attack packet at arrival: `process_gooie_launch` runs on the BUILDER's board
(the flag it gates on, written only in `fund_gooie_kablooie`, is the builder's
own weapon state), compares the weapon's launch instant against the clock, and
calls `write_gooie_attack_packet` when it is due, so BRE's flight is the packet's
transit and nothing else. The packet IS the arrival, so a
target that was down simply applies it whenever it next reads inbound, and there
is nothing to announce twice. IB repeats instead so that one lost packet cannot
keep the weapon from landing — chosen 2026-09-13 over matching the original
exactly and over a single announcement at launch, either of which a single lost
packet turns into a weapon that silently never arrives.

Repeating has a price, and `World.AnnihilatorDone` is it: the arrival instant of
the last weapon from each builder board this planet has finished with — burned
out, shot down, or dismantled. A first sighting whose instant matches that
board's entry is a copy that outlived its weapon and is refused, where without it
the siege would run a second time. For the same reason the instant **pins the
weapon's identity**: once one from a board is on the books, a status from that
board carrying a different instant is about their next weapon and does not
rewrite the live one's arrival.
The builder is free to start a second weapon the day after the first lands
(`RetireSpentAnnihilator`), so with `AnnihilatorBuildDays` + `AnnihilatorFlightDays`
against `AnnihilatorSiegeDays` a second generation routinely reports during the
first's siege. A weapon with no instant — from a board that predates the field —
cannot be recorded either way, and is left to the "already due" test.

**The target planet is told nothing on its own, built or flying** — that is
what a SpyGuy is for. The flight status IB sends is the weapon itself and
reaches the target unwatched, so it posts no news and draws no Incoming row; a
watcher on the builder's planet reports the launch with the hours until it
LANDS, and the Incoming view counts down to that. With no watcher, a planet
first learns of the weapon from the jets' prompt once it is down. Interception
is only possible on the ground (`InterceptAnnihilator` refuses one still aloft,
as the original does; #63).

**The first bite comes at the next daily maintenance after landing, not at the
landing.** BRE's `run_interbbs_maintenance` calls `run_daily_maintenance` (site
0x274b, which runs `resolve_gooie_attack`) BEFORE it reads inbound packets
(`process_incoming_interbbs_data`, 0x2840), and the receiver
(`validate_gooie_packet`) writes no news and destroys nothing. IB lands the
weapon on the planetary step and bites in maintenance, the same order. Between
the two the weapon is on the ground, the jets can reach it, and the news says
nothing yet. Both of BRE's
construction strings, "Gooie Kablooie destined for our planet is under
construction at ..." and "Gooie Kablooie arrives from ... in N Hours.", belong
to `show_gooie_arrival_time`, whose only caller is the SPY_GUY packet receiver,
and its funding and dismantle reports are gated on the target's spy counter as
well. IB broadcast the whole build to its target for free until 2026-08-18,
which left a watcher with nothing to report that his planet did not already
know.

**SDI Defense** — a funded anti-missile/anti-jet shield. The original names
three separate ceilings: it destroys **up to 50%** of incoming missiles, and
reduces attacking **jets by up to 30%** and **bombers by up to 20%**
(`game/breins.txt`). All three are BINARY-VERIFIED, along with what the shield
does NOT reach — see "The SDI program" below for the funding, the strength curve,
and the reach.

Per-day caps (config): individual 4, group 4, terrorist 25, bombing 4.

**The three special-attack switches remove their operations from the menus.**
`game/reset.hlp` describes Bombing Operations, Missile Operations and Gooie
Kablooies as classes of special attack a sysop may disable outright, so IB hides rather than refuses — `byKey` skips a hidden item,
so the hotkey goes with the label:

| Setting | Config byte | What it hides |
| --- | --- | --- |
| `GooieKablooie` | `cfg+0x18a` | Gooie Kablooie Ops on the InterPlanetary menu |
| `BombingOps` | `cfg+0x18b` | Bomb Food Market / Bomb Trading Market / Bomb Trade Routes / Undermine Investments on Special Operations |
| `MissileOps` | `cfg+0x18c` | Nuclear Assault / Chemical Bombing / S3-Sabre on Special Operations |

**BINARY-VERIFIED reach** (2026-08-23), and narrower than IB had it. Sweeping
both binaries for every `cmp byte [es:di+<offset>]` against those three bytes
returns **two testers each**: the Configuration Editor that sets it, and exactly
one menu that reads it — `run_interbbs_menu` for the Annihilator (drawing its
`(9)` item), and `run_bombing_operations_menu`, which is Special Operations, for
the other two.

**Nothing local is gated by any of them**, which matches how `game/reset.hlp`
words all three: settings about attacks *sent to another board*. IB used to hide
the Attack menu's own Nuclear/Chemical/Biological behind Missile Ops and Bomb
Enemy Targets behind Bombing Ops; neither is BRE's and both are gone. The local
WMDs answer to **Local Attacks** alone, which is the switch a live capture shows
collapsing that menu.

**Each weapon also has a switch of its own (IB's own, #362).** They are all on
by default, and `Config.WeaponsOff` records the ones that are off, so a config
or a ruleset without the field has every weapon.

| Switch | What it covers |
| --- | --- |
| Nuclear Missiles | Nuclear Attack and Nuclear Assault |
| Chemical Missiles | Chemical Attack and Chemical Bombing |
| Biological Missiles | Biological Attack; there is no interplanetary form |
| Bomb Food Market, Bomb Trading Market, Bomb Trade Routes, Undermine Investments | That one operation, on a league board only |

- A weapon can be used only when its own switch and the group switch over it are
  both on. The group switches still reach Special Operations alone, so Missile
  Ops off leaves the local missiles in the game.
- The S3-Sabre and the Gooie Kablooie have no second switch. They keep Sabre
  Handling and `GooieKablooie`.
- A weapon that is off leaves every menu that offers it. The engine refuses it
  too (`ErrWeaponDisabled`), and a computer baron picks among the ones left.
- An arriving Special Operation of a kind that is off here is refused. It does
  nothing, this planet's news says so, and the answer goes home as `refused`:
  the sender's planet reads a news line, and a missile's owner gets an event.
  The gold and the 500 Bombers are given back (see "Turned back"). The boards of a league share one ruleset, so this
  happens mainly to an operation sent just before the switch changed.
- The refusal reads only the weapon's own switch. The group switches and Sabre
  Handling are not tested on arrival, as in the original.
- `GooieKablooie` is read by the menu alone too, as in the original
  (`process_gooie_launch` and `resolve_gooie_attack` do not test it). One
  already paid for still launches and lands. One still being paid for stays
  unfinished, since the menu is where barons pay.

### Local Attacks, Local Attack Scoring, Dupe Checking

Three more inter-BBS-only settings, all from BRE's Configuration Editor page two
and documented in `game/reset.hlp`. Each is off-league inert: IB checks
`Config.IBBS` first, because BRE scopes all three to interplanetary games.

- **Local Attacks** (default **Enabled**; the original's help "highly
  recommends" leaving it on, "forcing BBS's to use teamwork to remove
  troublemakers"). Disabled, barons on one board may not attack each other. The
  Attack Menu then collapses to the pirate and alliance entries — **captured
  live**, `docs/dev/bre-screens.md` "Attack Menu (InterBBS, local attacks OFF)" —
  so Regular, Nuclear, Chemical and Biological all go, hotkeys with them. IB
  binds its AI barons by the same switch.
- **Local Attack Scoring** (default **Disabled**, which is how BRE ships it and
  what its help recommends: "so that users cannot attack each other just to
  build up score"). Disabled, a local battle moves neither side's score;
  `whatsnew.doc` records the change as "score is no longer given for winning
  local attacks".

  **The "loser's penalty" question is closed, and the answer is that there was
  never one to suppress** (read 2026-08-23). `resolve_regular_attack` writes
  Score at two sites, both on winning-attack paths and both crediting the acting
  player's own record; no routine in either binary writes a second realm's Score.
  So the toggle governs exactly one thing — whether a won local attack pays its
  attacker — and the gate is the same at both sites: `[0x6a9a]` decides whether
  the league byte at `cfg+0x3d8` is consulted, so an interplanetary attack always
  scores. See "Score (distinct from Net Worth)".
- **Dupe Checking** (default **Enabled**). BRE looks "for users on your system
  that may be playing on other BBSes and temporarily lock them out of the game
  (until they delete one of their players)". IB does the same from the scores
  packet, and **deliberately diverges on how**: BRE compares handles, IB compares
  a 64-bit hash of the normalized handle (`RemoteScore.OwnerHash`), so a packet
  that lands on every sysop's board carries nobody's handle. As in BRE, a
  caller whose hash another board's recent scores list is refused a new realm
  (`World.DupeElsewhere`), so a caller cannot found a second realm once the
  other board's scores have arrived. Two realms founded before the boards
  exchanged scores lock only the newer of the two, by the founding stamp each
  score carries (`RemoteScore.Founded`), so the baron keeps playing where they
  began (#323). That is IB's own: BRE locks the baron out with no word on which
  realm. The stamps are each board's own wall clock, so boards whose clocks
  disagree can pick the wrong one. A realm founded before the stamp existed (no
  stamp at all) is the older of a stamped pair; equal stamps, or two missing
  ones, lock both. A locked baron is refused at login
  with the board that reported them and, as in BRE, asked whether to erase this
  realm, which is also the way out if the wrong realm was locked.

  The lock lifts when that board stops listing them, or when the Coordinator
  turns the switch off. `World.DupeLocked` reads the switch at the gate rather
  than clearing state. A board that sends no more scores can never lift what it
  set, so a board no longer on the league roster refuses and locks nobody, and
  each planetary run releases the locks it held (`ReleaseDepartedDupeLocks`):
  taking a dead board off the roster is how a Coordinator frees the barons it
  held. The lock is cleared, not ignored, so a board put back on the roster
  locks again only with the event its next scores bring. A board left with no players
  says so (`Packet.NoRealms`, #314), which empties its roster here and releases
  its locks at once. A packet that arrives behind a later one from its board
  carries no scores here, so a late packet cannot bring back a baron who
  has gone. A lock is only set while checking is on, so every lock comes with
  the event that announced it. One set earlier survives the switch going off
  and is enforced again when it comes back on; a lock that would have started
  while it was off waits for the next packet.
  The League Coordinator's `-playerlist` report (`PLAYERLIST.LST`) is where the
  results show. BRE's version names every caller in the league by handle, read
  from its dupe file. IB names this board's callers by handle and other boards'
  realms by realm name, since no handle crosses the wire. Rows whose owner hash
  matches share a letter in its Owner column, a local caller included, and a
  locked realm names the board that locked it. The report says when checking is
  off, because remote rows then carry no hash and cannot be marked.

All three ride the `LeagueConfig` broadcast, since a league has to agree on them.

**Which settings the Coordinator broadcasts follows one rule: anything that
changes how the local game plays has to be the same on every planet, or the
game is not a fair one.** Only a board's identity, its file paths, and its
session policy (the idle-caller timeout and its warning count) stay local; so
does the AI count, which a league board never uses. Note this is a WIDER set
than the fields the Configuration Editor stars — the star means "an inter-BBS
option", which a rule like the tax cap or the pirate factions is not, though both
still have to match across the league. `TestEveryGameRuleIsBroadcast` holds the
line: a field added to `Config` must be either in `LeagueConfig` or in
`perBoardConfigFields` with the reason it is not a rule. It found three on the
wrong side when it was written — idle-realm removal, the money cap, and
unlimited food, each of which would have let two planets play a different
game.

**A terrorist op costs `(opsToday + 63) × total regions` gold PER AGENT —
BINARY-VERIFIED.** The InterPlanetary Operations menu prices the op in its own
cost column, and the price scales with the launcher's **region count** and
**daily op count**, rising as a realm buys land or launches more ops. The four
menu readings below were all taken at opsToday ≤ 1, where the original's quote
clamps the counter up to 1 and shows 64 per region; each additional op adds 1 per
region, and the QUOTE stops at 163 at the cap of 100 (the charge does not stop;
see below). Terrorism Costs scales the result:

| Regions | × 64 | Price on the menu |
| --- | --- | --- |
| 8,466 | 541,824 | 541,824 |
| 8,471 | 542,144 | 542,144 |
| 8,474 | 542,336 | 542,336 |
| 8,484 | 542,976 | 542,976 |

Four readings, four exact matches, from one session as the realm's land grew
(opsToday = 0 throughout, so the per-region cost held at 64).
The chain: `launch_terrorist_operation` (`BRE.OVR 0x2afbf`) passes empire field
`+0x276` to the pricing routine at `0x2aca8`, which clamps it with `max_i32(…,1)`
then `min_i32(…,100)`, calls `total_regions` (`056d:0ec6`), and combines them
through Real48. The result is compared against gold before the op is allowed.

The `+0x276` term is the per-day counter — written at `0x864f`, incremented at
`0x2b603` after a launch, read by both the menu and the launcher, and separately
tested against the configured cap at `[0x1040]`. The pricing routine (`ovr_02aca8_entry_0000`)
clamps it with `max_i32(…,1)` then `min_i32(…,100)`, adds 63, and multiplies
by `total_regions`:

	capped   := clamp(terrorOpsToday, 1, 100)
	base     := (capped + 63) × totalRegions
	goldCost := base × configMult

For opsToday ≤ 1 the per-region cost is 64 (matching the four captures above);
each subsequent op raises it by 1, up to 163 at the cap of 100. BINARY-VERIFIED.
That is the QUOTE. The charge is a different routine, below.

**That figure is the rate for ONE AGENT, and each agent is one operation.** The
send is charged `agents × rate` and spends `agents` out of the day's allowance,
which is what the original's prompt counts down — `Send how many? (1; 15)` and
then `(1; 7)` once eight have gone. CAPTURE-VERIFIED against four sends in
`cap/eots-ibbs-02.cap`, reproduced to the gold:

| agents | ops used before | regions | charged |
|---:|---:|---:|---:|
| 8 | 0 | 8,957 | 4,514,328 |
| 7 | 8 | 8,957 | 4,451,629 |
| 7 | 0 | 6,835 | 3,014,235 |
| 8 | 7 | 6,835 | 3,827,600 |

Note the first send of a day: the QUOTED rate clamps `opsToday` up to 1 and shows
64 a region, while the charge uses the unclamped 63 (8 × 63 × 8,957 = 4,514,328,
where 8 × 64 × 8,957 would be 4,585,984). The two agree from the second op on.

**The charge is worked in Real48 and clamps nothing — BINARY-VERIFIED.**
`ovr_02aca8_proc_00e5` (`BRE.OVR 0x2ad8d`), called by the launcher with the
day's count, 0 and the agents sent, computes

	charge := trunc(totalRegions / 100 × (opsToday + 63) × agents × levelPct)

left to right, each step rounded to the runtime's 40-bit significand, with the
level as a percent (100 / 0 / 20 / 300); it subtracts the same product for 0
agents, which adds nothing. `opsToday` is not clamped at either end, so past the
hundredth op of a day the bill keeps climbing while the quote holds at 163. The
early divide by 100 is why the bill can miss exact arithmetic by a gold piece:
8,957 regions at High is billed 1,692,872 for one agent where the product is
1,692,873. Of 4,000 random cases checked against `scripts/bre_real48.py`, 449
differ from exact integer arithmetic. IB ports the rounding
(`internal/game/real48.go`) and agrees with the Python port on all 4,000. The
original truncates through a signed longint and would stop with a runtime error
on a bill past 2,147,483,647; IB's money is 64-bit and bills it.

IB charges it: `World.TerrorOpGoldCost` is the bill, `World.TerrorOpGoldRate`
is the bill for one agent, and `SendTerror` takes the bill and adds the count
to `TerrorOpsToday`. Until 2026-10-01 IB floored a per-agent rate and
multiplied it by the count, clamping the count at 100 as the quote does; on Low
that under-billed a large send by up to a gold piece per agent. Until 2026-09-05 IB charged ONE rate for any number of agents
and counted a send as a single op, so fifteen agents cost what one did and the
day's allowance was fifteen SENDS rather than fifteen agents.

**The price is drawn on the menu**, as BRE draws it — the rate right-aligned
against the cell's edge, `(2) Terrorist Ops       570,304`, the only item on that
menu carrying a figure. IB's cell sits two columns right of the original's, which
is the engine's standing indent rather than anything about this item.

**DELIBERATE DIVERGENCE: the menu quotes the one-agent bill.** The original
quotes from its own integer routine, clamping `opsToday` to 1..100, and bills
from the Real48 one, which clamps nothing. So the first op of a day is
advertised at 64 a region and billed at 63, the advertised rate stops rising
after the hundredth op while the bill does not, and on Low or High the two can
differ by a rounding. IB quotes the bill, so the menu and the receipt always
agree. Nobody pays differently — the charge is the capture-verified side. The
upper clamp used to stay in IB's quote; it went on 2026-10-01, when the charge
stopped clamping, since keeping it would have made the menu disagree with the
bill on exactly the days it matters (100+ ops, reachable only with no daily
cap).

**The screen flow follows the original's — BINARY-VERIFIED and
CAPTURE-VERIFIED** (`launch_terrorist_operation`, `BRE.OVR 0x2afbf`;
`cap/eots-ibbs-02.cap`). Before any target is asked for, the launcher refuses
when the day's allowance is used up (unit `ovr_02aca8` +0x372) and when one
agent's price is more than the gold in hand (+0x336). It then asks for the
planet, then the baron, and only then draws the Terrorist Ops menu, which it
runs against that one baron send after send. `Send how many?` is bounded by
`min(allowance left, agents, gold-affordable, 255)` (+0x3d1, +0x4c7, +0x725),
the count being one byte of the 18-byte record; Enter answers 1, the number
reader's lower bound (`056d:01bf`). The price is confirmed only for two or more
agents (+0x79f); one agent goes at once. The menu closes when nothing is left
to send, and Quit goes back to the baron prompt on the same planet, where Enter
leaves. IB does all of this (`terroristOps`, `internal/menu/actions_ipops.go`)
with one difference: gold is not an up-front refusal or part of the bound, and
a baron short of it is offered the bank after choosing the count, as everywhere
else in IB. IB asked for the operation first and the target per send until
2026-10-01, always confirmed the price, and suggested the maximum.

The four Special Operations entries price themselves on their own menu — see
"Interplanetary Special Operations" below.

### The two cost levels (Attack Costs, Terrorism Costs) — BINARY-VERIFIED

Both are inter-BBS-only settings: Attack Costs scales what an interplanetary
strike charges, Terrorism Costs what a terrorist op charges. **Neither uses the
generic Level ladder** the other presets use (0 / 50 / 100 / 200):

| Level | Multiplier |
| --- | --- |
| None | 0% |
| Low | 20% |
| Medium | 100% |
| High | 300% |

Read out of `BRE.OVR` two independent ways that agree exactly. The attack site
(`0x2bbc2`, config byte `0x182`) branches on the level and divides the price by
Real48 `5.0` or multiplies it by `3.0`; the terrorist pricing routine (`0x2ad9f`,
config byte `0x184`) writes the same spread as literal percents 100 / 0 / 20 /
300, and a sibling site (`0x2ad1a`) repeats the ÷5 / ×3 form on longints. BRE
encodes the byte Medium 0, None 1, Low 2, High 3, which is what ties each figure
to its level; the direction also matches `game/reset.hlp`, which says a High
Attack Costs setting "will make attacking more difficult".

The figures live in `balance_combat.go` as `CostLevel*Pct` and reach the two knobs
through `Level.CostPercent()`. Maintenance, Region, Attack Damage and Attack
Rewards each have a ladder of their own — `Level.MaintCostScaled`,
`RegionCostSurcharge`, `AttackRetreatPct` and `AttackCapturePct` — and Trade
Deal Costs a third, below. The generic `Level.Percent()` those four once shared
is gone: every knob now names the figures it uses.

### Maintenance Costs — BINARY-VERIFIED, and wider than it looked

| Level | Effect on upkeep |
| --- | --- |
| None | 0 |
| Low | ÷ 4 |
| Medium | unchanged |
| High | × 4 |

Read at `BRE.OVR 0x2E836` inside `calculate_military_maintenance`, and again at
`0x2E948` inside `calculate_region_maintenance` — the same two charges IB scales.
Both switch on config byte **+0x180** and divide by Real48 `4.0` or multiply by
it.

**Low is a quarter and High is four times**, so between the two ends the same
army costs SIXTEEN times as much to keep. IB applied the generic ladder's half
and double until this was read, which understated the knob badly at both ends.
`Level.MaintCostScaled` now carries it.

### Trade Deal Costs — BINARY-VERIFIED, and a ladder of its own

| Level | Effect on the per-day transit rate |
| --- | --- |
| None | 0 |
| Low | ÷ 6 |
| Medium | unchanged |
| High | × 3 |

Read at `BRE.OVR 0x5158F`, inside the trade-deal cost routine: it switches on
config byte **+0x186** (BRE's own encoding, Medium 0 / None 1 / Low 2 / High 3)
and either leaves the figure alone, zeroes it, divides by Real48 `6.0`, or
multiplies by `3.0`. The two runtime calls it uses are the same pair the
attack-cost site at `0x2BBC2` uses with `5.0` and `3.0`, which is what pins
divide against multiply — that site was verified independently, so this reading
rests on a case already checked rather than on a fresh guess.

**Note the Low arm divides by SIX**, where the attack pair divides by five and
the generic presets halve. Three knobs, three ladders. IB assumed this one
matched the generic ladder until the routine was read; `Level.TradeCostScaled`
now applies the original's arithmetic, and the test pins the figures as golden
literals.

### Region Cost Change — BINARY-VERIFIED, and a big-realm surcharge

It does not scale the price. Config byte **+0x185**, read at `BRE.OVR 0x3019C`,
selects a value and the routine then does:

```
flag  = protected ? 0                   -- call is_under_protection (056d:19b5)
      : (total_regions >= 300) ? 1 : 0  -- call total_regions (056d:0ec6), cmp 0x12C
climb = 33 + flag x value               -- mul [bp-0x6], add 0x21
```

**New Realm Protection waives the surcharge outright**, whatever the realm's
size — the protection test comes FIRST and zeroes the flag before the size is
even looked at. The count it compares is `total_regions`, which sums all NINE
region fields including Waste, not the eight the purchase screen lists.

| Level | Value added | Climb below 300 regions | Climb at 300+ |
| --- | --- | --- | --- |
| None | 0 | 33 | 33 |
| Low | 15 | 33 | 48 |
| Medium | 35 | 33 | 68 |
| High | 55 | 33 | 88 |

So the knob is **inert until a realm passes 300 regions**, then steep — and it
moves the per-region CLIMB, which the region count then multiplies, so the effect
on the price of the next region grows with the realm.

This also settles where IB's `LandPerRegion = 33` came from: it is the binary's
own `add ax,0x21`, not an approximation. Live sampling read a flat 33 because
every realm sampled was under the threshold, so the knob had never engaged — and
33 was right all along, for the realms that were measured.

IB used to multiply the whole price by a percentage of the level, which is the
wrong shape and taxes small realms the original leaves alone. It then applied the
surcharge to PROTECTED realms as well, which the original never does (fixed
2026-09-08); a sysop who sets a long allowance leaves realms shielded well past
300 regions, and BRE sells them land at the un-surcharged climb throughout. One
captured league game runs 130 protection turns against this project's test
install's 0, which is why its purchase screens fit a climb of 33 and not 68.

**Verified by driving BRE**, not inferred: a staged realm of 1,000 regions with
Region Cost Change Medium and Protection Turns 0 was quoted **68,934** gold a
region on the Spending Menu — `934 + 1000 x 68`, the surcharged climb, with 934
the walking base of the moment (the purchase screen says outright that "Region
prices are constantly changing", so the base is not a constant to pin).

### All five cost knobs, side by side (#56)

Every one is now read from the binary, and **no two share a ladder** — which is
the point worth carrying away, because IB had assumed a shared one and was wrong
about three of them.

| Knob | Config byte | None | Low | Medium | High | Shape |
| --- | --- | --- | --- | --- | --- | --- |
| Maintenance Costs | +0x180 | 0 | ÷4 | ×1 | ×4 | scales upkeep |
| Region Cost Change | +0x185 | +0 | +15 | +35 | +55 | adds to the climb, only at 300+ regions |
| Trade Deal Costs | +0x186 | 0 | ÷6 | ×1 | ×3 | scales the transit rate |
| Attack Costs | +0x182 | 0 | ÷5 | ×1 | ×3 | scales an interplanetary strike |
| Terrorism Costs | +0x184 | 0 | ÷5 | ×1 | ×3 | scales a terrorist op |

Trade Deal Costs was the one reaching nothing at all: stored, shown on Game Setup
and broadcast to the league while no gameplay read it, so a sysop could set it to
None or High and no number moved. A Protective Trade pact discounts what that
setting leaves, not the raw rate.

The **Covert Operations fees** (`Cost*`) are a different case and #56 should not
be read as covering them. There is no covert cost knob among the five, and none
of those fees is a literal in either binary in 32-bit or Real48 form, so the
figures IB sampled cannot be treated as one point on a ladder. Scaling them is
**unevidenced**, not merely unbuilt; sampling a second BRE setup live would
settle it.

"Days before 'lost' forces returned" (`Config.LostForcesDays`, default 3) is an
**inter-BBS** setting, not a local-combat one. A strike sent to another board is
away for the whole packet round trip, and packets go missing; the setting gives a
detachment back to its owner when no result has come home in that many days. IB
implements this (#96): `World.InFlight` records every strike that leaves, a
returning result clears it, and `ReturnLostForces` — run from the planetary step
after inbound packets are applied — hands back anything that has waited too long.
Each owner gets an event saying what came home. An attack also gets a news line
naming the realm that sent it, or calling it a group attack, and its target
(#326). Trades, terror ops and Special Operations reach only their owner's
events. The day an item is sent does not count toward the wait, so a
wait of 1 still lasts a full game day; counting it let an item sent just before
the day changed come home at the next run, before any answer could make the
round trip. The setting runs from 1 to 30 days. The minimum is IB's own (#390),
so no strike, operation, bid or deal waits forever; the original's help gives no
range. A 0 from an older config or league ruleset, which
meant never, is read as the default of 3. The same timer covers every kind of
item that waits on another board: attacks and group attacks, terror ops,
Special Operations, interplanetary trade-bid escrow and interplanetary trade
deals. All of them wait the same number of days (#391). A league that sets a wait
shorter than its round trip can have an item given back before its answer
arrives. The late answer is still applied, without the forces (#392), and a late
trade fill is offered to the buyer to pay for. A deal that arrives late is still
delivered, so both realms then hold the goods.

**The timer pauses while the target board's packets are held** for a protocol
difference (#190, IB's own; BRE has no packet hold). Such a link is stalled, not
gone, and its answer may be one of the held packets; giving the forces back first
would make that answer a late one, and the units that died would already be home.
The store names the held boards to `ReturnLostForces` on each run: a board counts while a packet from it waits in
the `held` folder for its protocol and nothing from it has been applied since
that hold (`World.ProtocolHeldAt` against `LastPacketFrom`), so a leftover file
from a board that has since caught up does not keep the pause going. A hold with
no recorded time (kept by an older build, or a stamp without a zone) is judged by
the held file's arrival time instead; before 2026-10-01 it counted as current
until the file expired, which paused every strike at a board that had already
updated. Each
in-flight item records the game days it spends held (`HeldDays`, plus
`Held`/`HeldSince` for a hold in progress), counted from the day after launch so
a hold covering the launch day does not take it off twice, and those days do not
count toward
`LostForcesDays`: a hold in the middle of the window extends it by the held
span, and nothing is given up while its board is held. A strike launched on day
0 to a board held on days 1–3 comes home on day 7 at the default 3. Holds for
other reasons (a divergent ruleset, a failed signature) do not pause it, since
those packets never become an answer.

The far board's holds pause it too (#397). A receipt lists the packets that
board holds for their ruleset apart from the ones it applied, and while one
carrying the item is listed the timer stops for it the same way, up to the
same backstop. A held packet may still be applied once the rules match, and
the forces must not be home when it is.

Nothing is given up either for seven days after a receipt from the far board
confirms the packet carrying the item arrived (#393). The far board has acted on
it, and a lost answer is sent again for up to seven days, so giving the forces
back sooner would let a resent result arrive for a strike already home. One that
does is still applied, without the forces (#392). An item
whose packet is never confirmed waits only for the timer. A lost strike, bid or
deal is never sent again.

The pause has a **backstop**: an item is given up while still held once
`LostForcesHeldBackstop` (5) × `LostForcesDays` days have passed since launch —
day 16 at the default — so a board that never comes back cannot strand forces for
good. The planetary run's report and its
log name each board the recovery is paused for.

## Covert operations

Neither realm's agent count changes an operation's odds. That is not IB's
choice — it is what the original's one covert roll computes, and the routine
below is where it comes from. An agent is what an operation SPENDS (one per try,
lost when the try fails); what moves the odds is the operation's own difficulty,
a bribed agent inside the target, an Expose Enemy Ops shield, and the two agent-
lending treaties.

**What the binary actually does — Send Spy (`BRE.OVR 0x4BA48`, reached through
overlay stub `0x4DC:0x3E`).** Read 2026-08-01. `a` is the attacker (the current
player, the global empire letter at `DS:0x28DC`); `d` is the chosen target;
`kind` is a difficulty divisor the caller passes, and Send Spy passes 1:

    if bribed[d][a] > threshold then
        if Random(10) <> 0 then { caught; fail }        { 90% auto-fail }
    r := Random(10)
    if r = 0 then success                               { 10% auto-succeed }
    if r = 10 then { caught; fail }                     { dead code: Random(10) is 0..9 }
    A := covertStrength(a, 0) div kind
    B := covertStrength(a, 1)
    if allied[a][d] = 1 then A := A * 2
    while A > 32767 or B > 32767 do begin A := A div 2; B := B div 2 end
    if Random(A + B) < A then begin score[a] := score[a] + Random(30); success end
    else { caught; fail }

    covertStrength(e, mode):
        total := e.Agents
        for x := 'A' to 'Y' do
            if e.treaty[x] = 4 and mode <> 0 then total := total + x.Agents * 0.5
            if e.treaty[x] = 5 and mode = 0  then total := total + x.Agents * 0.4
        if total > 1e9 then total := 1e9
        result := trunc(total)

**IB resolves EVERY local covert operation through this routine** (`covertRoll`
in `internal/game/covert.go`), defect included, on Andy's call. It is BRE's only
local covert roll: the menu queues each effect op as a type-7 record
(`BRE.OVR 0x04CA06`) and the resolver at `0x04BE9F` drains the queue and calls
this routine once per op — twice for Set Up, once against each court. Send Spy
and Spy on Relations skip the queue and reach it through `report_spy_result`
(`BRE.OVR 0x016D67`). There is no second roll anywhere for the local menu, which
is what retired IB's own attacker-against-defender `covertSuccess`. Verified
2026-08-16 by walking all seven resolver call sites and both info-op sites.

What that means in play:

- **The defender's agents never enter the roll.** This is the startling one, and
  it is deliberate in IB because it is what the original does — a future reader
  will take it for a bug, so: both `covertStrength` calls pass `a`; the bytes are
  identical (`8A 46 10`) at `0x4BAE7` and `0x4BB03`, only the mode byte changes.
  With no alliances `A = agents div kind` and `B = agents`, the agent count
  cancels, and an easy op is a flat `0.1 + 0.9 x 1/(1+1)` = **55%** whatever
  either side holds. The same function is called correctly elsewhere (`0x4AA5E`
  passes a different empire with mode 1), so the site looks like a copy-paste bug
  in the original rather than a design.

  **Consequence: agents defend against nothing on the local menu.** Stockpiling
  them buys staying power against the one-per-failure loss and the attacking side
  of the roll once an Intelligence Alliance is in play, and nothing else. The
  only defenses that exist are Expose Enemy Ops and a Terrorist Prevention treaty
  — and the latter, per the entry below, works backwards.
- **The divisor is integer division, so a thin realm is worse off than the
  cancellation suggests.** At 1 agent, `A = 1 div 2 = 0` and a Demoralize Forces
  can only land on the flat one-in-ten. The cancellation to a fixed rate holds
  only once the count is large against the divisor.
- **The two alliance weights are not equal**: 0.5 on the defending side, 0.4 on
  the attacking one. IB lent half in both directions until this was read. Which
  treaty number is which is inferred from the documented effect (an Intelligence
  Alliance helps the attacker, a Terrorist Prevention treaty the defender), not
  read from a name table.
- **A Terrorist-Prevention treaty raises `B`**, which lowers the holder's *own*
  spy success — a direct consequence of the defect above.
- **One roll in ten succeeds before any of this** is weighed. A fourth branch
  (`r = 10`) is dead code: `Random(10)` returns 0..9.
- **The first guard is the Expose Enemy Ops shield, not a bribe.** IB read the
  bribed-agent flag here until 2026-08-16; the Real48 slot the routine compares
  against the clock is the shield's expiry, and the bribe flag is read further
  down as a doubling of `A`. See the two entries below.

**The per-op difficulty divisor** (`kind`) is:

- 1 for Send Spy, Spy on Relations, Stir Revolts, Set Up and Support Dissensions
- 2 for Demoralize Forces and Bomb Enemy Targets
- 3 for Bribery

Read from the seven resolver call sites at
`BRE.OVR 0x04BFD4`, `0x04C0A2`, `0x04C0CA`, `0x04C16E`, `0x04C277`, `0x04C353`
and `0x04C6F5`, plus `report_spy_result` at `0x016D8A`. With no treaties in play
that gives 55% / 40% / 32.5%. IB's `CovertDifficulty*` constants carry them.

**An effect op spends an agent up front** (`BRE.OVR 0x17957` decrements agents as
the record is queued) and hands one back on success (`0x04C69D` and its five
siblings), so the net cost is one agent per failure. IB does both now, and the
distinction is visible rather than cosmetic: between sending an agent and hearing
back, a realm really is one agent short.

**"Limit one try per turn!" is per OPERATION.** The menu indexes a per-digit byte
at record `+0xFD + digit` — read at `BRE.OVR 0x017AE0`, set at `0x017C4F` — so a
turn holds one try of each item, not one item overall. Digits 1 and 6 (the info
ops) skip the check and never set the byte; digit 9 (Expose Enemy Ops) is
dispatched before either. **IB counts the same allowance by the DAY instead** —
see "Each effect op, TurnsPerDay times a day" below.

**The covert menu closes when the last agent is spent.** Its wrapper
(`enter_covert_operations_menu`, `BRE.OVR 0x0179db`) re-reads the 32-bit agent
count at record `+0x26f` at the head of every pass and returns when it reaches
zero, so the operation that spends a realm's last agent ends the menu and the
turn moves on. Otherwise the menu loops until the choice byte is `'0'` — an
operation never advances the turn by itself, and the same wrapper serves both
the turn's covert step and the System menu's entry to it. IB tested the count
only on the way in, and went on drawing a menu that could do nothing but refuse;
it now matches, through `Menu.ExitWhen`.

**Bribery is an OFFENSIVE holding.** The flag lives in the ATTACKER's record
indexed by the target (`BRE.OVR 0x04BA48` at `+0x15D`, set by the resolver at
`0x04CD67`), and a set flag doubles `A` — the attacker's own numerator. It buys
the bribed realm nothing. IB read the same flag backwards, as a shield making
that realm's ops against you fail, until it was checked; it now doubles the
briber's odds (`CovertBribeOffenseMultiplier`). The menu still refuses a second
bribe inside a realm you already hold one in, before charging (`0x01790A`).

**Expose Enemy Ops shields against ONE realm** — one of the realms you already
hold a bribed agent inside, chosen from a list of exactly those
(`bribe_enemy_agents`, `BRE.OVR 0x01701B`, which walks the per-letter bribe array
and lists every entry that is set). It writes `now + 1.0` days into a per-pair
Real48 slot, charges the fee, spends no agent and takes no allowance, and
blocks 9 attempts in 10 from that realm — the tenth lands normally. IB matches
all of that; `Empire.ExposedFrom` holds the per-realm expiry.

> **Not reproduced — an off-by-one in the original.** `bribe_enemy_agents` reads
> the player's chosen letter into `[bp-2]` (the read is at `BRE.OVR 0x0171C7`,
> and `[bp-2]` is what the routine echoes back and tests for RETURN), then writes
> the expiry into the slot indexed by `[bp-1]` (`BRE.OVR 0x0172D4`) — the listing
> loop's counter, which the loop leaves at `'Y'`, the 25th and last realm slot.
> The Pascal source almost certainly said `c` where it meant `ch`. So BRE's
> shield does not land on the realm the player picked: it lands on slot 25, which
> is a real realm on a full board and an empty record on every other, where the
> 600,000 buys nothing.
>
> Re-examined 2026-08-17, weighing three ways to render it. **Reproducing the
> index** is out: a realm's letter in BRE is its permanent index into a fixed
> 25-entry array, while `World.Empires` is unbounded and IB's letters are
> assigned per screen by list position, so `Empires[24]` usually exists and the
> misfire would hit an arbitrary innocent realm instead of missing harmlessly.
> **Reproducing the outcome** — take the 600,000 and do nothing — matches what a
> player on a half-full board experiences, but it is wrong on a full one, and it
> would strand the rest of the routine: the per-pair expiry, the nine-in-ten
> block and the bribed-realms-only picker are all binary-verified, all read by
> `covertRoll`, and nothing else in IB writes that expiry, so the verified half
> of the mechanic would become dead code behind a dead menu item. **IB therefore
> keeps the intended behavior** — the shield lands on the realm you picked —
> which diverges on one instruction's index and reproduces everything else the
> routine does. The artifact is recorded here instead of built.
>
> The sole-writer claim has since been swept properly (2026-08-23). The expiry
> array is one Real48 per realm, indexed `letter x 6` — a distinctive
> `shl ax,1 / mov si,ax / shl ax,1 / add ax,si` — and that idiom occurs **three
> times in both binaries together**: this routine, `save_interbbs_times` (the
> travel-times array) and `send_spy` (the spy expiries). Only this one carries
> the expiry array's `-0xb` displacement. So `bribe_enemy_agents` is the only
> writer, unless another reaches the field by some other index idiom.

**Each op charges a gold fee up front** (on top of the agent risk), shown as
a cost column on the menu. The fees below are live-sampled from BRE's default
(medium) game setup on 2026-07-21 — other BRE setups scale them, so IB keeps
them as tunable `Cost*` constants in `balance*.go`. A failed op still risks
losing the agent, but an op you cannot afford does nothing (charges neither
gold nor agent). The menu footer shows `You have <gold> gold and <N> agents.`

The menu's item order, labels, numeric hotkeys (1-9), and per-op costs are
confirmed from BRE (BRE.OVR string table plus a live capture, #73):

- **(1) Send Spy** — read the enemy's full status. Cost `CostSendSpy` (5,000).
  **IB files a spy that got in in the Spy Database (IB's own; BRE shows the
  report once and keeps nothing).** Only the realm that sent it can read the
  entry (`SpyEntry.By`, `World.SpyReportsFor`), and the per-realm limit and age
  limit of the interplanetary entries apply to each sender's reports separately,
  so one baron's spies cannot push out another's. A rename carries the entries
  with it, and deleting a realm removes those it bought or was the subject of,
  so a later realm taking the name inherits nothing.
- **(2) Stir Revolts** — propaganda that lowers popular support by
  `Random(4)+5` POINTS, floored at 5. Cost `CostStirRevolts` (25,000).
- **(3) Set Up** — trick d and a second realm into believing the other declared
  war, voiding every treaty between them (useful against a defense pact
  protecting a target). BRE rolls the covert attempt against EACH of the two.
  Cost `CostSetUp` (50,000).
- **(4) Support Dissensions** — agitate d's own troopers into fleeing;
  `Random(10)+10-Random(10)` percent of them go, so 1-19% around a mean of a
  tenth. Cost `CostSupportDissensions` (80,000).
- **(5) Demoralize Forces** — lower enemy military morale by `Random(5)+5`
  POINTS, floored at 5; they fight worse and, if low enough, units desert.
  Cost `CostDemoralizeForces` (80,000).
- **(6) Spy on Relations** — reveal the enemy's treaties. Cost
  `CostSpyOnRelations` (100,000), which IB charges and BRE only advertises — see
  the deliberate divergence below.
- **(7) Bomb Enemy Targets** — ONE flat terror-bombing op, not a submenu (see
  below). Cost `CostBombEnemyTargets` (100,000).
- **(8) Bribery** — buy an agent inside d over to your side, doubling your own
  odds on every later op against d. BRE refuses at the menu, before charging
  anything, when a bribed agent is already in place. Cost `CostBribery`
  (200,000).
- **(9) Expose Enemy Ops** — per BRE.OVR ("Bribed Agent will expose enemy
  operations for 24 Hours"), a one-day shield against ONE realm you already
  hold a bribed agent inside, blocking 9 of its attempts in 10. Spends no agent
  and takes no allowance, so it can be run repeatedly. IB models the 24
  hours as one game-day (`ExposeOpsShieldDays`). Cost `CostExposeEnemyOps`
  (600,000).
- **(V) Visit Bank**.

**Who the target is told about (BINARY-VERIFIED).** The target learns which
realm came after it only when an agent is **caught**. An operation that succeeds
is reported to the target with no attribution at all. Three independent paths in
the original agree, which is why this is treated as the rule and not one screen's
wording:

- the local **Send Spy** / **Spy on Relations** report (`BRE.OVR 0x016d67`)
  files an event on the target naming the caller's realm on the caught branch,
  and files *nothing* on the target when the spy gets away;
- a received **interplanetary agent packet** (`BRE.OVR 0x04a96b`) resolves each
  agent in turn, counts the successes, and files a source-naming line — realm
  plus the sending planet in parentheses, count = agents caught — only when that
  count is short of the number sent. The per-operation lines the target sees for
  the agents that *did* get through carry no source;
- a received **interplanetary bombing run** (`BRE.OVR 0x04a09a`) fails two rolls
  in three, and on failure files the one line in its template that names the
  source; the four success lines name nobody.

IB follows this in `internal/game/covert.go`: every foiled op goes through
`covertFoiled`, which names the attacking realm, and every success event stays
anonymous. An arriving **interplanetary terror op** follows it too, through
`agentsCaught` (`ibbs_terror.go`) — the packet carries the sending realm in
`RemoteTerror.FromEmpire` so the target board can name it, and it does so only on
the count of agents its security stopped. Until 2026-09-03 that path had it
backwards: every line named the sending BOARD, so an op that got through gave
its source away, and a batch that was caught named no realm because the packet
never carried one. The Expose Enemy Ops guard in `covertRoll` routes to the same branch,
so **an exposed realm hands you its name nine times in ten** — which is most of
what the shield buys.

Two paths deliberately sit outside the rule, both because the original puts them
there:

- an **S3-Sabre that arrives from another planet** names the firing
  realm and its planet on impact. BRE reports an incoming sabre as a missile
  strike, alongside nuclear and chemical, rather than as an agent operation. The
  *local* S3-Sabre stays anonymous on a hit — BRE resolves a same-planet
  strike through a report template (`GAME\COVERT.DAT`) that is not shipped with
  0.988 and cannot be read, so only the half with evidence attributes the hit.
- IB's **interplanetary bombing ops** (`applyPlanetOp` in `ibbs_special.go`)
  name the sending realm and board on success, where BRE names nobody. This is a
  standing IB divergence, not an oversight: everything else that crosses in a
  packet — attacks, nuclear and chemical strikes — is board-attributed, and the
  packet is signed anyway.

### The local resolver, read 2026-08-16

The six EFFECT ops are queued by the menu ("Covert Agent Sent out") and resolved
out of daily maintenance by **`BRE.OVR 0x04be9f`** — catalogd
`run_ai_covert_operations`, which is a **misnomer**: it walks the queued 19-byte
covert records of every player and is the only resolver the local menu reaches.
It dispatches on the MENU DIGIT, with cases for 2, 3, 4, 5, 7 and 8 only. Digits
1, 6 and 9 are absent because they resolve inside the menu itself
(`run_covert_operations_menu`, `0x017469`): '9' branches at `0xAA3` without
queuing, and '1' and '6' resolve immediately through `report_spy_result` at
`0xB4A` and are exempt from the once-per-turn flag.

**IB queues the six effect ops the same way** (`World.CovertQueue`,
`internal/game/covert_queue.go`), read 2026-08-16 and built the same day. The
menu path takes the fee, the agent and one of the day’s allowance and files a record;
`DailyMaintenance` drains the queue — before `aiPlay`, so an AI's operations wait
a day exactly as a player's do — and files the results on the ATTACKER's event
recap, which is where an asynchronous player reads it. IB adds the results up
rather than filing a line per record, as the original does (#409). The sender
reads one report per target: a line per kind of result, counted ("3 times"),
and a line for the agents caught. The target reads what got through added up
across every sender, naming nobody, and each sender's caught agents as a
separate event naming that sender but not the operation; filed together, the
caught line would say who carried out the rest. Where the evidence sits:

- **The record.** `commit_agent` (`BRE.OVR 0x01793C`) sets the per-digit byte at
  `+0xFD + digit`, decrements agents at `+0x26F`, then passes a 19-byte buffer to
  the queue writer at `0x04CA06`, which copies `0x13` bytes and appends it as a
  **type 7** record. Its fields, filled at `0x0175A6-0x0175D3`: `+0x00` the
  attacker's 32-bit player ID (record `+0x5D`), `+0x04` the target's, `+0x0C` the
  attacker's realm letter, `+0x0D` the target's, `+0x0F` the menu digit as a
  32-bit. Digit '3' calls a picker first and stores the second court beside the
  target. IB's `QueuedCovertOp` mirrors this, carrying names in place of the two
  IDs and the two letters.
- **It is persisted.** The list helpers (`0490:0025` append, `0490:002A` delete)
  share an overlay unit with `open_and_validate_game_data`, and BRE's maintenance
  is a separate program run (`BRE PLANETARY`), so the record must outlive the
  door session that made it. IB persists `CovertQueue` in `world.json`.
- **The player sees no result at the menu**, only "Covert Agent Sent out". The
  resolver files report lines to BOTH sides from `GAME\COVERT.DAT` — the
  `COVERT_SENDER_HIT` / `COVERT_SENDER_FAIL` categories are the attacker's half.
  That file is not shipped with 0.988, so **the wording is unknown** and IB
  writes its own.
- **A realm that dies in between is not struck.** The resolver re-reads the
  target's stored ID out of the empire record indexed by `+0x0D` and compares it
  with `+0x04`; a mismatch jumps clear of the whole resolution
  (`0x04BF3D-0x04BF6A`, branching to `0x04BF5C` and out). Nothing is refunded. IB
  compares the `RealmID` kept with the name for the same reason, since a new
  realm may take a removed one's name. It also checks that the realm is still
  alive. Unlike the original, it returns the agent and the fee and tells the
  attacker why (see "Turned back"). An agent whose sender has been replaced is
  discarded.
- **BRE's own manual corroborates the split**, singling Send Spy out with "This
  operation takes place immediately" and telling the other operations no such
  thing.

**Consequence for play, and it is a large one:** a covert operation cannot soften
a realm you attack in the same turn. IB resolved every operation on the spot
until this landed, which made covert a tactical move; in the original it is a
strategic one, planned a day ahead. The AI's pre-battle demoralize (`aiWageWar`)
was removed with the same change — it could no longer affect the battle it was
paid for, and `aiCovertOps` already makes that judgment a day earlier.

**A whole family of spec figures was sourced from the WRONG resolver.** The
inter-BBS packet path, `resolve_received_covert_operation` (`BRE.OVR 0x04a68e`),
uses a **different op enumeration**, so an address inside it says nothing about
what a local menu digit does. Everything corrected below came from that mistake.

| Menu digit / op | Local resolver site | What it actually does | What this spec claimed | Corrected |
|---|---|---|---|---|
| 2 Stir Revolts | `0x04C00C` | `support -= Random(4)+5`, then floor 5 | `support × 11/13` from `0x4AE61` | yes — `0x4AE61` is inside the inter-BBS resolver |
| 3 Set Up | `0x04C084` | rolls the attempt against BOTH named realms, then zeroes the relation slot in each direction | one roll, and only a Full Defense Alliance broken | yes |
| 4 Support Dissensions | `0x04C178` | `troopers -= Trunc(troopers × (Random(10)+10−Random(10)) / 100)` | "~10% trooper loss" | yes — a flat tenth was IB's own |
| 5 Demoralize Forces | `0x04C2BD` | `morale -= Random(5)+5`, then floor 5 | `morale × 6/7` from `0x4AC91` | yes — `0x4AC91` is inside the inter-BBS resolver |
| 7 Bomb Enemy Targets | `0x04C37D` | `Random(6)+1` picks one of six holdings; it loses `Trunc(held × pct / 100)` (table below) | a seven-item lettered submenu of player-chosen variants | yes |
| 8 Bribery | `0x04C6D1` | sets the bribed-agent flag for the target on the ATTACKER's record, where the roll reads it as a doubling of the ATTACKER's numerator | a shield making the bribed realm's ops against you fail | yes — the flag is offensive, not defensive |

Two figures the same reading corrected on the way past:

- **The floor of 5 on morale and support is not the computer's.** `0x4C02F` and
  `0x4C2E0` sit in this resolver, which runs every player's queued op, so every
  successful Stir Revolts and Demoralize Forces stops at 5. IB applied it only
  after an AI op (`aiCovertFloor`), which has been removed in favor of the
  universal `CovertStatFloor`.
- **A successful op hands the attacker an agent back** (`agents += 1` on the
  attacker's record in every case). Since the menu spends one agent when the op
  is queued, that is the same net result as IB's "lose the agent only on
  failure" and needs no change.

**The Bomb Enemy Targets table** (`0x04C37D` rolls `Random(6)+1`; each slot then
takes `base + Random(spread)` percent of the named holding):

| Pick | Holding (record field) | Percent | Site |
|---:|---|---|---|
| 1 | population (`+0x62`) | `Random(10)+5` → 5-14% | `0x04C39E` |
| 2 | troopers (`+0x76`) | `Random(5)+5` → 5-9% | `0x04C427` |
| 3 | agents (`+0x26F`) | `Random(5)+5` → 5-9% | `0x04C4B0` |
| 4 | tanks (`+0x86`) | `Random(3)+5` → 5-7% | `0x04C539` |
| 5 | jets (`+0x7E`) | `Random(3)+5` → 5-7% | `0x04C5C2` |
| 6 | food in store (`+0x6E`) | `Random(70)+20` → 20-89% | `0x04C64B` |

Picks 1-5 truncate; the food slot calls the rounding helper instead
(`0x04C6C6`). Nothing else is touched, and the player chooses neither the target
holding nor the percentage.

**The per-op cost is a runtime table, not a constant in the file.** The menu
reads a 32-bit fee at `DS:0x57A + keycode×4` — `DS:0x63E` for '1' through
`DS:0x65E` for '9' — which is why neither binary contains 5,000 or 600,000
anywhere. So **BRE's local bombing fee cannot be read out of the binary**: IB's
100,000 stays, being the default-setup figure sampled live on 2026-07-21.

Two smaller things read on 2026-08-16, both settled on 2026-08-17 from a second
reading of the menu:

- **DELIBERATE DIVERGENCE — Spy on Relations charges what its menu says.**
  BRE's item 6 advertises 100,000 (`cap/covert-menu-20260817.cap`,
  `cap/kd3-01.cap`) and takes 5,000: `report_spy_result` serves both info ops and
  subtracts `DS:0x63E`, the slot-'1' Send Spy fee, whichever one called it
  (`BRE.OVR 0x016E73`, the tail of the routine). The menu's own affordability
  gate still measures the advertised 100,000, so what the original does is hold
  you to a price it never charges. **IB charges the advertised 100,000 on
  purpose** (`CostSpyOnRelations`), which makes the op twenty times dearer than
  in the original and shifts covert economics accordingly — Andy's call, made
  knowing that. Do not "correct" this back to 5,000;
  `TestSpyOnRelationsChargesTheFeeItAdvertises` locks it.
- **Expose Enemy Ops IS affordability-checked, in the menu.** The earlier note
  here read the fee subtraction inside `bribe_enemy_agents` (`BRE.OVR 0x0175D9`),
  which does no checking, and concluded gold could go negative. It cannot: the
  menu compares the pressed key's fee against the caller's gold before it
  dispatches anything — `BRE.OVR 0x01775C`, printing "Sorry!  You cannot afford
  that!" — and digit 9 is dispatched after that gate, at `0x0177BD`. IB's refusal
  (`ErrCantAfford`) already matched; nothing changed.

**A realm under New Realm Protection cannot run the effect ops or Expose Enemy
Ops** — the menu tests the CALLER's own shield right before the fee gate, and
refuses (`BRE.OVR 0x017716`, refusal string loaded at `0x01772E`). The predicate
is `056d:19b5`, the same lifetime-turns-against-Turns-Of-Protection test the
Queen's refund cap uses. Digits 1 and 6, the info ops, jump past it (`0x01770B` and
`0x017714`), so a sheltered realm may still spy.

**IB matches this.** `covertOp` refuses the seven effect ops — including Expose
Enemy Ops, which does not share the target picker — while `covertInfoOp` lets
Send Spy and Spy on Relations through. The gate sits ahead of the fee, so a
refused operation costs no gold, no agent and none of the day’s allowance, and it carries
the covert menu's own wording, "Our empire is in protection, my lord." — each
protection refusal is scoped to its routine (`docs/dev/bre-screens.md`).

An earlier reading of this section claimed IB gated nothing here. That was
wrong — the six ops routed through `localAttack` were gated all along, with the
attack wording. The real divergences were that the two info ops were gated too,
and that Expose Enemy Ops and the interplanetary Send SpyGuy were not.

The resolver also files a report line to **both** sides
from `GAME\COVERT.DAT` — categories `COVERT_TARGET_HIT`, `COVERT_TARGET_FAIL`,
`COVERT_SENDER_HIT`, `COVERT_SENDER_FAIL`, `BOMB_TARGET_HIT`, `BOMB_SENDER_HIT`,
`COVERT_MISC`. Its formatter (`0x04bc05`) substitutes the sending realm's name,
the target's, a third realm's, and an amount, so the sender's name *is* available
to the target-side lines. The file itself ships with neither the 0.988 tree nor
the `BREDATA.EXE` payload, so the wording — and therefore whether those lines use
it — is unknown. IB applies the caught-agent rule above to these ops on the
strength of the three paths that can be read, the local spy among them.

**One try of EACH effect op per turn (#54).** "Limit one try per turn!" is keyed
per OPERATION, not per turn overall. The menu computes `digit - '0'`, indexes the
per-digit byte array at record `+0xFD`, and refuses only when THAT digit's byte
is already set (`BRE.OVR 0x017AE0`, set at `0x017C4F`). So a turn holds one Stir
Revolts, one Set Up, one Support Dissensions, and so on. The two *info* ops —
**Send Spy** and **Spy on Relations** — skip the check outright (`0x017AC9`
tests for digits '1' and '6') and never set a byte, and **Expose Enemy Ops** is
dispatched at `0x017AA3` before the check is reached.

**DELIBERATE DIVERGENCE — IB counts the same allowance by the DAY.** Each effect
op may be run `Config.TurnsPerDay` times a day, in whatever turns the baron
likes, counted in `Empire.CovertOpsToday` and cleared at daily maintenance beside
`AttacksToday` and the rest. The ceiling is unchanged: BRE has no banked turns
(`DailyMaintenance` sets `TurnsLeft = TurnsPerDay` flat), so one try per turn
already came to `TurnsPerDay` tries a day, and a baron who wanted eight
Demoralize Forces had to walk the covert menu on eight separate turns to get
them. What moves is when they may be spent, not how many. Two second-order
effects, both accepted: the fees and agents must be in hand at once rather than
earned across the day, and the covert step's per-turn visit stops being the thing
that paces an op.

The info ops stay uncapped (`capped=false`) and Expose Enemy Ops does not go
through `covertCost` at all, exactly as in the original.

**The menu asks how many agents to send**, as the interplanetary Terrorist Ops
screen does, and sends that many at the one target — each its own operation with
its own fee, its own agent and its own roll on arrival. The suggested count is
the tightest of the three bounds: agents held, what today's allowance still
permits, and what the gold in hand can pay the fee for. Without it the day's
allowance is unusable in practice and invisible besides: nothing on the screen
would say it existed, and spending it would mean walking the menu once per agent.
The two info ops keep the single-agent flow — they are uncapped, they answer at
once, and a second look at the same realm in the same breath says nothing new.

> An earlier note here recorded the opposite from live play — Stir Revolts
> followed by Set Up, refused. That could not be reconciled with the code on a
> re-read (2026-08-16), and the code is unambiguous, so the live note is treated
> as a misattributed refusal (a spent agent or an unaffordable fee would give the
> same "nothing happened") rather than evidence. Re-testing it live would settle
> what that session actually hit.

**Bomb Enemy Targets is ONE op, and the bombing submenu is interplanetary.**
Settled from the LOCAL resolver, which is the direct evidence (#159): the
digit-7 case in `run_ai_covert_operations` rolls `Random(6)` at `0x04C3B4` and
dispatches on the result through six branches, each taking a band off one field
— the table above. Six sub-targets chosen by the die, no menu, and no reading of
the eight-item string table anywhere on the path. The ownership argument below
points the same way and is kept because it settles who the eight items belong
TO, but it is not what settles the local op.

The eight-item bombing table at `BRE.OVR 170011` is read by
`run_bombing_operations_menu` (`0x029EA9`) alone, and that procedure's only
caller is `run_interbbs_menu` — so Bomb Food Market, Bomb Trading Market, Bomb
Trade Routes, Undermine Investments, Nuclear Assault, Chemical Bombing, S3-Sabre
and Send SpyGuy belong to the InterPlanetary **Special Operations** menu and to
no other. The 500-Bomber requirement is that menu's too: the gate and the 500
Bombers each launch consumes are both inside it (`+0x1015`, `+0x1146`), and the
local Covert menu tests no bomber count anywhere. BRE's own manual agrees on the
local op — "your intelligence agency will randomly bomb targets". IB spends the
500 Bombers on every launch since 2026-10-01; it checked for them and never
took them before.

IB offered a seven-item lettered submenu here (`B/M/R/U/N/C/S`) and charged
100,000 per variant. That was IB's own construction, built by reading the shared
string table as if the local menu took its first seven entries, and it has been
replaced by BRE's single op with the six-slot table above. The interplanetary
Special Operations menu is unchanged and keeps all eight items.

The **S3-Sabre** is therefore an interplanetary weapon only, and the sysop's
`S3-Sabre Handling` setting gates it there.

**The dial AIMS the missile. BINARY-VERIFIED, and it corrects this document.**
Until 2026-08-31 this section said only 3 of the 11 dial settings did anything
and that "from the player's seat the result was random", and IB implemented the
dial as a bluff that changed nothing. Both were wrong. The arriving strike
(`resolve_received_sabre_strike`, `BRE.OVR 0x04546e`) puts the dial through a
mapper at `ovr_0450a9 +0xf9` whose entire body is a table onto the seven
`^SABREHIT` lines of `game/ipreport.dat`:

| Dial | Effect | What the original's switch writes back |
| --- | --- | --- |
| 0, 1 | Intelligence Headquarters | covert agents, `+0x26f` — not the HeadQuarters, which is `+0x26b` |
| 2, 3 | residential zones | population, `+0x62` |
| 4 | military bases | troopers, jets, turrets and tanks (`+0x76`, `+0x7e`, `+0x82`, `+0x86`) |
| 5, 6 | airbases | jets alone, `+0x7e` |
| 7, 8 | regions incinerated | regions, through a helper |
| 9, 10 | food supply | food, `+0x6e` |
| 11 | regions DEVELOPED for the target | — |

(Offsets are own-record, anchored on `-0xeeb` being Turrets, i.e. `+0x82`.)

Two rolls blur it, which is what made the weapon read as arbitrary and why the
original's manual never explained the numbers:

- the dial is nudged by `Random(2) - Random(2)` and taken mod 11 before the table
  is read (`+0x6f7`..`+0x767`) — so one lower at ¼, unchanged at ½, one higher
  at ¼;
- one launch in ten (`Random(10) == 0`, `+0x6d1`) discards the dial and takes
  `Random(11)` instead (`+0x6e1`).

So dial 4 lands on military bases half the time, while dial 5 lands on airbases
three quarters of the time, because 5 and 6 both map there. That asymmetry
matches the advice long-time players give — aim 4 at an army, 5 at a realm known
to hold jets — which is the corroboration that prompted the re-read.

Row 11 is unreachable from a dial: the input is taken mod 11, so the mapper's
last row never fires from this path. **It fires on the BACKFIRE instead**, and
that is the whole of what a backfire does (#266, read 2026-09-14).

A backfiring missile costs the realm that fired it nothing. `process_sabre_return`
runs from `+0x0F9C` to its `retf` at `+0x1173` composing report strings and
writes no field of the firer's record; the dispatch into its develop-regions
block is at `+0x0FD6` and keys on a status byte of 0 or 3-and-above, not on 3
alone. What the backfire does is hand the TARGET land: effect 7 of the arriving
resolver (`+0x0C23`) is the only branch calling the region helper at
`0xc03:0xf10`, and it adds `trunc((Random(10) + 10) / 100 x the target's total
regions)` to record field `+0xBA` — the untyped-region slot that `total_regions`
skips and the region picker drains, NOT a finished region count. So the target
gains 10-19% more land and chooses its types at their next turn.

**In 0.988 that code is unreachable, and IB restores it deliberately.** The
effect index is set from the mapper and from nowhere else (`+0x0777`), and every
input the mapper is given is in 0-10: the nudged dial is taken mod 11, and both
wildcard branches (`+0x06BD` and `+0x06E1`) roll `Random(11)`. The mapper
returns 7 only for an input of exactly 11, which no path produces. So the
region-granting branch sits in the shipped 0.988 binary and never runs, while
`process_sabre_return` still reports row 11 on the backfire — a report of
something that did not happen.

**What BRE 0.953 does and does not establish.** In 0.953 the weapon is the XL-2
StarFire, and its firer-side effect table carries seven entries whose seventh
reads `backfired and developed unused regions!` — naming both the trigger and
the untyped land. 0.953 also has **no dial**: the blurb and the `Enter a number
for the dial:` prompt that 0.988 carries are absent from it entirely, so the
dial and its mod-11 wrap postdate that version.

That is a string and an absence, NOT an executing branch. Nobody here has read
0.953's effect-selection code — its overlay is outside the catalog the
`bre-disasm` tooling is pinned to — so "0.953 performed the effect" is
reasonable inference and not a verified fact. It is worth stating plainly
because 0.988 is itself proof that a report line can outlive the behavior it
describes, which is the same trap in the other direction. Long-time players say
the effect used to fire and had stopped by the last release; 0.953's string and
missing dial are consistent with that and do not prove it.

**The divergence does not rest on 0.953.** It rests on player demand and on
0.988's own arithmetic. 0.953 is corroboration that the mechanic once existed,
nothing more. (Binary kept out of tree; Andy's copy extracted to
`~/bre-0953-private/` from `bre0953.zip`.)

**So this is a DELIBERATE DIVERGENCE, not a fidelity fix (#266).** IB performs
what 0.988 only reports. The reason is player demand, not a judgment about the
original: the effect was removed from BRE more than twenty-five years ago, and
players of this game have asked for it back. What makes restoring it cheap and
exact rather than an invention is that the arriving resolver still carries the
arithmetic — the share and the untyped slot are the original's, read from its
own code; only their reachability is IB's. IB applies it to
`Empire.PendingRegions`, the slot of the same kind a won interplanetary strike
already feeds (#107). IB damaged the FIRER on a backfire until 2026-09-14; that
was invented before the return path was read, and it is gone.

Whether a launch arrives is the original's, not IB's: the shared arriving-missile
gates — the `Random(10)` misfire, SDI, and the garrison roll (see "The three
missiles are NOT the local missiles") — and nothing in the sabre's own branch
asks a second time. Since 2026-10-01 the Sabre makes the original's garrison roll against the
target's TROOPERS, ahead of everything else in its branch, so a Sabre the
garrison stops neither damages nor backfires. The #266 backfire is unchanged
and comes after it; its own trigger (`SabreBackfireScale`) also reads the
troopers, so a large army both stops more Sabres and turns more of the rest
into backfires. Andy chose to keep both (2026-10-01). IB had an invented 3-in-10 delivery roll here until
2026-09-05, written before the resolver was read and three times harsher than the
gate that turned out to exist; removing it takes the sabre from about 3 launches
in 10 landing to about 9.

**The Intelligence Headquarters row kills covert agents. BINARY-VERIFIED
2026-09-25.** Effect 1 (`+0x7e3`..`+0x85c`, `BRE.OVR 0x04586F`-`0x0458FE`) reads
and writes `+0x26f` only: `agents := trunc(agents × (0.70 + Random(30)/100))`, a
loss of 1-30 %. Nothing in the unit touches the HeadQuarters at `+0x26b`. IB hit
the HeadQuarters on this row until then, having read the table's `+0x26f` as the
HQ field. IB applies it with integer percent (`SabreIntelKeepBasePct`,
`SabreIntelKeepSpread`), which differs from the Real48 result by one agent on a
few exact multiples.

**The other five damage rows are BINARY-VERIFIED and applied (2026-09-25).**
Each is one case of the same switch (`ovr_0450a9`, file offset `0x04508C` +
the code offset): a `Random(n)`, a Real48 share, and a truncated write back.

| Row | Code | What survives | Loss |
| --- | --- | --- | --- |
| residential zones | `+0x863` | `trunc(people × (0.6 + Random(40)/100))` | 1-40 % |
| military bases | `+0x8e6` | `trunc(n × (Random(20)+80)/100)` for each of the four counts, one roll each | 1-20 % each |
| airbases | `+0xacd` | `trunc(jets × (Random(40)+50)/100)` | 11-50 % |
| regions | `+0xb4c` | loses `trunc((Random(5)+5)/100 × total_regions)` | 5-9 % |
| food supply | `+0xbb2` | `trunc(Random(30) × (food/100))` | 71-100 % |

The regions row passes its count to the resident helper at `056d:11f1`, the same
proportional remover the nuclear strike's region-to-waste routine (`056d:18f0`)
calls first, but the sabre calls it directly and adds nothing back to Waste: the
land is destroyed, not ruined. Waste is one of the nine types the remover draws
on. IB applies it through `RegionMix.remove`, whose split among the types is
IB's own — the helper rounds each type's share (`Round(type × n / total)`) and
fills any shortfall one region at a time from `Random(9)`-chosen types, so its
total can overshoot `n` by a few, where IB floors each share and fills from the
largest type. That difference belongs to every caller of the remover and is not
the sabre's alone.

The food row has no base: it leaves at most 29 % of the supply, and one hit in
thirty clears it entirely. It is the harshest row by far; IB's 5-30 % took a
fraction of that before 2026-09-25.

IB applies the people, military base and region rows as integer percent
(`Sabre*Keep*`, `SabreRegionLoss*`), which reproduces the Real48 result exactly
at every count to 2^31 − 1. The agents, airbase and food rows are computed in
Real48, as the original does: there integer math would come out one unit high on
some exact multiples, where the Real48 share sits just under its decimal value
(300 agents on a roll of 3 keep 218, not 219).

Backfire is a continuous probability scaled by the target's troopers
(`d.Troopers / SabreBackfireScale`), IB's own and a playtest knob; the tables
above are the fidelity contract.

**Under None the S3-Sabre is not on the menu at all.** The Special Operations
menu draws item 7 only when the Sabre flag (`+0x280`) is clear AND the handling
byte (`cfg+0x3d9`) is non-zero (`ovr_029088 +0xf78..+0xf8e`). IB listed it and
refused on selection until 2026-10-01.

**Sabre Handling has four modes, and only one of them prompts.** BINARY-VERIFIED:
the setting is one byte at `cfg+0x3d9`, and the Configuration Editor's own labels
(`format_configuration_choice`, `BRE.OVR 0x5f1c`) name the four — None/Disabled,
User Select/Original, Random, and a Constant that fires one fixed dial. **Only
User Select ever asks the player for a number**: the launch menu's guard is a bare
`cmp al,1` at `0x2a654`, and every other mode skips both the prompt and the two
"Dial-technology is not 100% accurate" paragraphs of the blurb. A live board on a
non-prompting mode is why two players reported the missile never asking them
(`cap/eots-ibbs-02.cap`); that is the setting working, not a fault. The shipped
DEFAULT has not been read — the one immediate write of 1 to that byte could not be
attributed to an initializer.

**IB stores the mode and the Constant's dial as two fields; the original packs
them into one byte (DELIBERATE DIVERGENCE).** BRE has a single byte of a binary
record to work with, so it encodes 0 None, 1 User Select, 2 Random and 200-210 a
Constant firing `value - 200`. IB writes named JSON, so `SabreHandling` holds the
mode and `SabreConstantDial` holds the number — the packing is a constraint of the
original's file format, not one of its rules, and IB copies its rules. The
behavior is identical either way.

IB had a four-value enum with the Constant's dial hard-coded until 2026-08-31.
Because the mode order changed to the original's, `MigrateSabreHandling` carries
an existing board's `SlappenheimerHandling` across on load: the old 0 meant User
Select and now means None, so reading a file straight would have silently
disabled the weapon on every upgraded board. The target's SDI intercepts on `Random(100) <=
SDI/2` — BINARY-VERIFIED from the arriving-strike routine (`BRE.OVR ovr_0450a9
+0x481`), which is where breins.txt's "up to 50% of incoming missiles" comes from
and why a full shield stops half of them rather than halving one. The comparison
is inclusive, so an unshielded realm still turns one shot in a hundred aside.

The dial rides the packet as `RemoteSpecialOp.Dial`. It is `omitempty`, so a
launch dialled to 0 is byte-identical to one from a board that predates the
field — but every other setting is not, and the field is inside
`boardSigningBytes`, so a board that predates it would drop the field,
re-marshal without it and fail the origin signature. `omitempty` alone is the
safe form only for a field that is also unsigned, which this is not. It
therefore rides the `game.Protocol` bump to 2 that the rename news (#235) made
in the same release.

**The three missiles are once a day EACH, and do not touch the bombing
allowance.** BINARY-VERIFIED: BRE keeps three flag bytes on the empire record —
Nuclear Assault `+0x27e`, Chemical Bombing `+0x27f`, S3-Sabre `+0x280` — set when
the strike launches (`BRE.OVR 0x2a1c4`, `0x2a2b1`, `0x2a64a`), tested while the
Special Operations menu is DRAWN so a spent missile is left off the list
altogether rather than refused on selection (`0x29f9c`, `0x29fd0`, `0x2a004`), and
cleared together at daily maintenance (`0x08669`). They are booleans, not a
counted allowance.

`Maximum Bombing Operations Per Day` governs the four bombing ops and nothing
else. Once it is spent the four leave the menu, as a spent missile does: the
menu draws items 1-4 only while the realm's count (`+0x27c`) is below the limit
(`cfg+0x68`, `ovr_029088 +0xe3f..+0xe50`), and IB hides them the same way since
2026-10-01. One difference stands: the original reads a limit of 0 as "none
allowed", and IB reads it as "no limit", which its config editor and Game
Setup screen both say. `Maximum Terrorist Ops Per Day` is a third allowance
again — a live
Game Setup screen shows them as 5 and 15 (`cap/eots-ibbs-02.cap`). IB counted
every op on the menu against `MaxBombingOps` until 2026-08-31
(`Empire.MissileUsedToday`, `World.CanSpecialOp`).

The other interplanetary Special Operations, unchanged by this. Two runs in
three of the four bombing ops are driven off before they land (`BombingLandOdds`,
see "What a Special Operation posts" below):

- **Bomb Food Market** — burn 20-99% of a planet's food-market supply.
- **Bomb Trading Market** — destroy 5-9% of everything listed on a planet's
  trading market. Pending sale gold is untouched.
- **Bomb Trade Routes** — damage the goods riding in the planet's pending trade
  deals: each deal has two chances in three of being hit, and a deal that is
  hit loses 5-9% of each of the nine goods it is sending, gold included. One
  percentage is drawn for the whole run. What the deal demands back is not in
  transit and is not touched. A deal whose own two parties hold Protective
  Trade is spared (see that pact under Diplomacy for the BRE rule and its
  addresses). IB kept 5-9% and destroyed the rest, rolled per good and applied
  to both baskets, until 2026-10-01. IB tells both parties to a deal the strike
  cut into, in their events, naming the other and the share lost; BRE tells
  neither (see "Screen output that deliberately diverges").
- **Undermine Investments** — trim 2-5% off every investment on the planet
  that is at most three days from maturity, principal and return alike.
- **Nuclear Assault** / **Chemical Bombing** — the WAR menu's strikes, aimed
  across planets.

**Alliances:** a Terrorist Prevention treaty adds **half** (50%) of an ally's
agents to your covert defense; an Intelligence Alliance adds **two-fifths**
(40%) of theirs to your covert offense. The two shares are not equal.
BINARY-VERIFIED: both are Real48 literals thirty bytes apart in one routine,
`covert_resolution` (`BRE.OVR 0x04cab7`) — relation 4 with the defense flag
multiplies by `0.5` (`800000000000`), relation 5 with the offense flag by `0.4`
(`7fcdcccccc4c`). BRE caps the accumulated total at 1e9; IB does not, which is
unreachable at any real agent count.

## Economy and regions

Land is bought from a market (config: 3000 starting units, 4000–5000 new
units created per day). There are eight region types, each with a
different economic role:

- **Coastal** — highest tourism income, but it collapses with low public
  support (under ~300/region at 0% support; about equal to mountains at
  37% support).
- **Mountain** — lowest income of the money regions, but the most stable
  (never fails); also boosts industrial output.
- **Desert** — solar income; swings widely (3,000–5,000 per region — the
  widest band of any region).
- **River** — the highest and steadiest gold of any region (hydroelectric), and
  it grows a little food alongside it every turn. In BRE a river does one or the
  other; IB pays both (see Rivers below).
- **Agriculture** — grows food; food self-sufficiency.
- **Urban** — more population, tax revenue, and trade capacity.
- **Technology** — long-term efficiency. Produces no direct gold. See the full
  mechanic below; IB currently models it as a single accumulating `TechFactor`
  percent, which is the right *shape* but not the original's structure.
- **Industrial** — produces military goods; vital when buying arms is
  disabled and you must *build* instead. Also yields gold.

**Waste** is the ninth region type, not destroyed land. Nuclear and chemical
strikes convert productive regions into it; it counts toward territory, costs the
same region upkeep as anything else, produces nothing, and cannot be bought or
sold. BINARY-VERIFIED (`BRE.OVR` `ovr_02e6b2` +0x458 and +0x4b1), decontamination
is offered in the maintenance sequence — after the SDI upkeep, before the
support and morale boosts — and is optional:

```
allowance = min(max(waste / 5, 10), waste)        -- a fifth per turn, floor 10
perRegion = regionPrice / (2 * technologyFactor(2.0, slot 0))  -- the FOOD factor
cost      = allowance * perRegion
```

The technology factor is the **food** one, not the maintenance one: the routine
passes `(2.0, slot 0)`, the pair the agricultural yield uses, where region and
military maintenance pass `(1.4, slot 3)` and SDI upkeep passes `(2.0, slot 1)`.
Reading those four sibling call sites together is what pins it — and it
independently confirms IB's whole slot/cap table. So an unteched realm cleans at
half the price of new land and a fully teched one at a quarter.

The original's `whatsnew.doc` records the per-turn share being raised from 10% to
20%, which the disassembled `/ 5` confirms. Underpaying is the original's rule
too, not IB's: it divides the gold given by the full bill and scales the count by
the result, so part of the bill cleans part of the pile.

**IB also offers decontamination on the Spending menu** (`D) Decontaminate
Waste`, grayed with no waste). BRE has no such item. It asks the same question
and draws on the same allowance: the share is of the pile the turn began with,
less what has been cleaned since (`TurnProgress.Decontaminated`), so cleaning at
both places, or in several visits, cleans no more in a turn than one full
payment at maintenance would.

**IB's own: spreading waste (#364).** A mod may set waste's `spread` percent.
At the end of each turn, after that turn's decontamination and before the
random event, `waste * spread / 100` of the realm's other regions (rounded
down, and never more than it has) become waste. They are taken from every
type in proportion, as a nuclear strike takes them, and the End of Turn
Statistics print the count. The base rules set 0, so the base game has no
spread.

**Cleaned land has no type of its own.** The original moves it to a pool of
unallocated regions (empire field +0xba, an int32 that sits just past the nine
region counts) and asks the owner to name the types, through the same
`[N Regions left]` / `How many <Type> regions?` screen that shares out conquered
land — the screen IB already implements as the #58 capture picker. Conquest,
pirate spoils, a returning interplanetary attack and decontamination all feed
that one pool.

`total_regions` sums the nine region counts and **excludes** the pool, so
unallocated land is not territory until it is placed: it does not count toward a
nuclear strike's damage base, technology dilution, or the scores table's
Territory column. IB's pool is `PendingRegions`, and it is excluded the same way.

**The picker cannot be quit.** Its loop (`allocate_unassigned_regions`,
`BRE.OVR 0x030ebb`) sends Enter, `?` and `*` alike to the bottom at `+0x124c`,
which reloads the pool and jumps back to the prompt unless it has reached zero.
Untyped land is not a state a realm can hold, so there is no answer that leaves.
IB used to take `0` as quit and retype the remainder as Coastal; it now
re-prompts, matching this.

IB parks the land in its pool (`PendingRegions`) in the same save that cleaned
or won it — decontamination, a regular attack, a pirate raid, or a missile or
covert strike a mod gives `capture_regions` — and runs the picker straight
away. A session that ends before every region is placed keeps what was placed
and leaves the rest in the pool, which the start of the next turn offers
again, as the original's `run_player_turn` does. The land is never lost and
never typed without an answer. (Until 2026-11-11 IB held the land as
Coastal while the picker was open, so the picker's table showed it there and a
player placing it read Coastal falling as land lost.)

**Confirmed in live play 2026-09-12** (`cap/nuke-waste-20260912.cap`, and see
"Nuclear strike, waste, and decontamination" in `docs/dev/bre-screens.md`). A
2,000-region realm with no technology was nuked: the missile was quoted at
**7,086,000 gold = 3,543 per region**, matching `NukeCostPerRegion`; **120
regions** were ruined (6%, inside the 5-9% band); every region type lost exactly
6% and the total land did not move. On the victim's next turn the bill was
**1,642,800 for 24 regions** — `waste/5`, at 68,450 each, half the 136,900
region price — and paying it printed the revived count and opened the picker
with 24 untyped regions to place.

**Nothing dumps waste automatically, and no rule ever forces it.** Every writer
of the Waste field `+0xb6` was enumerated across both binaries and all four
addressing idioms: the ruin helper adds, the decontamination step subtracts,
`confirm_end_game` clears, and `process_end_of_turn` zeroes it together with the
eight other region counts — that last one guarded by **population** falling
below 1, which wipes the realm's whole region block, not by anything about
waste. So a nuked realm holds its waste, paying upkeep on land that produces
nothing, until its owner pays to decontaminate or **drops** the regions from the
Sell menu. Both halves of the manual's "must either be dropped or slowly
repaired" are player actions.

**Region gold income (BRE-verified — disassembly of BRE.OVR, offsets
0x342C0–0x34A4E).** Each gold region yields, per turn,
`perRegion = Base + Random(Rate)` — a uniform integer draw over the **whole**
of `[0, Rate)` — times its region count. So Base is the floor and Rate is the
full width of the swing. Each region type draws **independently**; there is no
planet-wide year factor (in one live turn desert drew near the top of its band
while agriculture drew zero).

The draw is over every integer in the range, not a coarse percentage: one live
ore turn came out at Base + **279**, which is not a multiple of Rate/100.

Live-verified across four region types in two separate games, expressed as a
share of Rate:

- desert 2.6–99.8%
- tourism 0.4–99.8%
- ore 0.5–99.8%
- hydro 2.0–99.0%

Two earlier readings were wrong and are recorded here so they are not
re-derived: a reconstructed 1.0–1.5 multiplier ran high, and a later 0.30–0.80
band came from 12 turns — the sample size at which any uniform looks narrow.

| Region | Rate | Base | Notes |
|--------|-----:|-----:|-------|
| Mountain (ore) | 400 | 3,550 | smallest swing → most stable |
| Coastal (tourism) | 1,000 | 3,750 | × support factor `0.1 + 0.9·(Support/100)` — floor 375/region at 0% support, never zero. **Binary-verified:** the three constants decode to exactly 100.0, 0.9 and 0.1 in the coastal-only float sequence, so this is read from the original rather than fitted. An earlier headless sweep (#31) fitted `0.099 + 0.901·(Support/100)` — that was fit noise around the round values |
| Desert (solar) | 2,000 | 3,000 | widest swing |
| River (hydro) | 100 | 5,000 | **Binary-scale-verified** — 44 captured figures all divided exactly by the river count, 5,002–5,099. IB pays `(100 − RiverFishShare)%` of this as gold and the rest as food (#29) |

**Industrial** regions run **two separate pools**, both binary-verified against
BRE.OVR:

- **Gold** — `yield×55/100 + 2,500` per region, paid on the **unallocated %**
  only (so allocating everything to units earns no industrial gold). It takes
  **no technology factor**: every other gold block in the production routine
  opens with `technology_factor(1.5, slot 0)` and the industrial one does not.
  IB scaled it until 2026-09-11, which also made the figure on Set Industries
  disagree with the one credited.
- **Units** — a flat **2,100** points per region, unaffected by the yield draw,
  which is why unit output is identical turn to turn while gold varies.
  Costs: trooper 100 / jet 140 / turret 150 / tank 500 / bomber 1,500 /
  carrier 1,750. Specialize: ×1.25 to the chosen unit, ×0.85 to the rest.

The unit pool is multiplied by the **Mountain boost**,
`min(1.5, 1 + 3 × Mountain / TotalRegions)` — mountains raise manufacturing by
up to half, but the boost is a *share* of the realm, so it dilutes as an empire
expands elsewhere. BRE keeps the whole chain in floating point and rounds once at
the end.

**IB evaluates that chain in exact arbitrary-precision arithmetic**
(`unitsMade`, `internal/game/income.go`), because int64 is not wide enough for
it. Six factors are multiplied before anything is divided, and the boost rides
as a pair of RAW LAND COUNTS rather than a reduced fraction, so the product grows
with the square of the realm's size: it passed int64 at around 6,000 industrial
regions with research behind it and wrapped, handing back counts that were wrong
and often negative — which were then added to the army. Dividing in stages would
have fixed the overflow and moved the rounding, which is binary-verified, so the
arithmetic was widened instead; every figure below the old ceiling is unchanged,
and `TestExactProductionMatchesTheOldFormula` holds it there.

## Technology (binary-verified)

Read from the original binary and confirmed against live play. **IB implements
this**, including the 15 slots, the random distribution, and the freeze.

**It is fifteen counters, not one level.** The empire record holds 15 research
slots. Only **six** do anything; the other nine are pure dilution, so 9 of every
15 research points are wasted.

**Research per turn**, run just before the income phase:

```
if techRegions <= 0:  nothing happens at all
points = 4 × round( (techRegions² / totalRegions)^0.75 )
  + for each ally who also holds Technology:
        round( (min(myTech, allyTech)² / totalRegions)^0.75 )     [not ×4]
each point:  slot[random 0..14] += 1
```

So research is **quadratic in Technology regions and only inverse-linear in
realm size** — it rewards a large tech block in a small realm.

Re-read 2026-08-23 in `process_economic_production`, which is what puts it ahead
of the income phase. The gate is a 32-bit Technology-region count at record
`+0xb2`, and `^0.75` is spelled `exp(ln(x) x 3 / 4)` — the three Real48 literals
decode to 1.0, 3.0 and 4.0. The ally term takes `min` through `0c03:12e1`,
requires the ally's relation word to be **6** (Technology Agreement) and their
own Technology regions to be above zero, and divides by the CALLER's total
regions rather than the ally's. Its `add` carries no x4, which is the whole of
the difference between the two terms. Distribution is
`random_bounded_i32(15)` per point into `record + idx*4 + 0xbe`.

**Effect of a level**, per slot:

```
factor = 1 + (cap − 1) × (1 − exp( −level / (totalRegions + 1) ))
```

| effect | cap | applied as |
|---|---:|---|
| food decay | 5.0 | `100/factor` |
| food production | 2.0 | `100×factor` |
| SDI funding | 2.0 | `100/factor` |
| gold income | 1.5 | `100×factor` |
| population tax | 1.5 | `100×factor` |
| military strength | 1.4 | `100×factor` |
| maintenance costs | 1.4 | `100/factor` |
| unit production | 1.35 | `100×factor` |

Food decay has by far the largest ceiling, which is why it moves first and
furthest — at low levels Technology is effectively a spoilage technology.

**The lowered effects are the same factor, divided — not a second formula.**
Worth stating because it has been doubted. `technology_factor` (`056d:1a07` ->
`056d:1a42`) is one routine taking the realm, the slot and the cap as a Real48
argument, and every effect calls it; the growth and decay sites differ only in
what they do with the answer. Re-read 2026-08-23:

- `calculate_agricultural_food_yield` passes slot 0 / cap 2.0 and multiplies
- `calculate_military_maintenance` and `calculate_region_maintenance` pass
  slot 3 / cap 1.4 and divide
- `calculate_sdi_maintenance` passes slot 1 / cap 2.0 and divides
- `process_end_of_turn` passes slot 4 / cap 5.0 for food decay

`level / (totalRegions + 1)` is negated before `exp` and clamped at -50.

Every cap and slot in the table above has now been read from its own call site,
not carried forward from this document:

- gold 1.5 at three sites in `process_economic_production`
- population tax 1.5 at a fourth (slot 2)
- unit production 1.35 (`ovr_034f48`)
- military strength 1.4 at slot 5 in `resolve_regular_attack` and
  `configure_attack_forces`
- waste decontamination on slot 0 / cap 2.0 — the same pair food production
  uses, which is why IB reads it through `TechFoodFactor`

The two do trace different CURVES — `1/f` is not the mirror of `f` — which is
probably how the belief in a separate decay formula arises. But the curve is a
consequence of the inversion, not evidence of a second formula, and reading the
call sites settles it either way.

The research loop, the total-regions sum and `technology_factor` were read again
on 2026-12-25 and agree with IB: x4 on own research, one point per pass into
`random(15)`, all nine region types in the denominator, `+1`, clamp at -50.

**IB's Technology advisor adds three figures the original does not show:**

- **Research share** — the share of land that does research, which sets the speed.
- **Potential reached** — the mean of `1 − exp(−level / (totalRegions + 1))` over
  the six slots that have an effect.
- **Turns to the next mark** — 50%, then 90% of the potential, at the present
  research rate (partners included). A share that earns no points is told so
  instead.

The share does not cap the potential. A realm whose size and share hold steady
gets closer to 100% every turn, slowly at a small share.

**There is no decay.** The 15 research counters live at record offset `0xbe`,
four bytes each, and a sweep of BOTH binaries for every idiom that reaches them
— the `-0xeaf` displacement other realms are read through, and the `add reg,0xbe`
the compiler emits for the caller's own record — finds exactly **two** sites in
the whole product: the read in `technology_factor`, and the `+1` above. Nothing
decrements and nothing zeroes them. (A bulk clear of the whole empire record on
a new game would not match such a sweep, and is not decay either.) Selling
Technology regions only trips the gate, so research stops; the level itself
**freezes permanently**. Confirmed live: a realm that dropped to zero Technology
regions held identical advisor percentages across four further turns.

**But the benefit dilutes as the realm grows**, since total regions is the
denominator — which is what BRE's advisor NOTE means by "larger empires need more
advanced technology to maintain the same efficiency." Confirmed live: with the
level frozen at zero Technology regions, buying 500 regions moved food decay from
72% to 89%, matching the formula's prediction exactly.

Together those two properties mean a player can bank research cheaply while
small, then liquidate the regions and keep the benefit — but cannot expand
afterward without giving most of it back. **IB keeps this behavior
deliberately**: the exploit is self-limiting, because a realm that stays small to
preserve its technology pays for that in income, military and land.

**Technology Agreement (#11) — fully verified** (`BRE.OVR`
`process_economic_production`, unit `ovr_033b64`; own research at `+0x34b`, the
partner loop `+0x3c2`..`+0x4cb`). A partner adds an unmultiplied research
contribution, bounded by whichever side holds *fewer Technology regions*:

```
per partner:  round( (min(myTech, partnerTech)^2 / myTotalRegions)^0.75 )
```

So the pact accelerates a realm that is already researching and does nothing for
one holding no Technology at all — IB previously let a tech-less realm inherit a
partner's level, which the original does not.

The two details left open when the mechanic was first written up are settled:

- **What the `min` keeps** — both operands are **Technology region counts**
  (record field `+0xb2`, the eighth of the nine region counts): the researcher's
  own, read through the current-empire pointer, and the partner's, read from its
  record. The denominator is the **researcher's** total regions, not the
  partner's, and the term does not get the ×4. IB's `advanceTech` already did
  exactly this.
- **The second condition on the partner** — the loop skips a partner whose
  `+0x5d` is not positive. That is the slot's in-use marker, not a treaty or
  activity flag. In a live `game.dat` every one of the 24 unoccupied slots reads
  `-1` there while the one occupied slot reads a positive serial, and three saves
  from different games give 921, 932 and 933 — a counter that advances as realms
  are created (the second realm's value is the first's plus one). The binary
  reads or tests the field at 83 sites, always through the indexed
  other-empire pointer and always as `> 0`, and writes it nowhere. IB's
  `alliesOf` filter on `Alive` is the same gate.

The loop walks realms `A`..`Y` testing the **researcher's own** relation row
(`+0xae + 2×index`) for value **6**, and skips the researcher's own slot; the
treaty enum is the one recorded under Diplomacy above. The exponent is computed
as `exp(ln(x) × 3 / 4)` and rounded half away from zero, and the own-research
term's ×4 is an integer multiply on the rounded result — so the two terms round
separately before they are summed and spent on random slots.

**Urban and Technology produce no direct gold** (BRE-verified): Urban is
population housing, Technology is an efficiency multiplier (see the Technology
region above). Food output is covered under the food
section: an Agricultural draw raised by the Technology factor (#20), plus a
share of every river's yield. These income numbers, the caps (2B money / 1.599B
interest) and the pirate caps table are BRE-scale, and the net-worth weights are
binary-verified, and so is the population tax (below); **the yield band is IB's
own reconstruction** anchored to this scale. All tunables live in `internal/game/balance*.go`.

**Per-turn price walk (#30), binary-verified.** Every empire stores its own price
for each of the six military units (`Empire.Prices`) and steps it once per turn
(`World.stepPrices`, from `PlayTurn`). BRE's walk, at `BRE.OVR 0x12633`:

    up, down := 1, 1
    if price < mid  then down := Random(3) + 1
    if price > mid  then up   := Random(3) + 1
    price := price + Random(step) div up
    price := price - Random(step) div down
    if price < lo   then price := lo + Random(60)
    if price > hi   then price := hi - Random(100)

`mid` is the midpoint of `[lo, hi]`. Whichever side of it a price sits on, the
move that would carry the price further out is divided by 1..3 while the move
back is taken in full, so the walk is **mean-reverting** and prices sit near the
center of a band they are free to roam.

The three tables are arrays of six words in `BRE.EXE`'s data segment (`DS:0x508`
step, `DS:0x514` low, `DS:0x520` high):

| Unit | Low | High | Mid | Step |
| --- | ---: | ---: | ---: | ---: |
| Troopers | 200 | 350 | 275 | 25 |
| Jets | 250 | 400 | 325 | 25 |
| Turrets | 300 | 475 | 387 | 25 |
| Bombers | 2,500 | 5,000 | 3,750 | 125 |
| Tanks | 1,125 | 2,250 | 1,687 | 75 |
| Carriers | 4,750 | 6,000 | 5,375 | 125 |

Checked against `cap/eots-covert-agents.cap`, 30 consecutive turns: every buy
price is inside its band, the observed spread stays close to mid (troopers
226–305, carriers 5,257–5,457), and no turn-to-turn move reaches the unit's step.

BRE seeds a new empire's prices deliberately outside the bands (`BRE.EXE 0x8DEC`:
troopers 1,000, jets 15,000, turrets 1,400, bombers 2,000, tanks 6,000, carriers
18,000), so the first walk step snaps each one to a band edge. IB seeds at the
floor instead, which lands in the same place for bombers and one clamp lower for
the rest; it washes out within a few turns either way. The same initializer
confirms the starting realm (3 Coastal, 2 Agricultural, 5 Desert, 5 Mountain, 100
troopers, morale and support 100) and sets each of the six Set-Industries
allocations to 15%.

The stored value is what the Spending menu shows and what a buy/sell charges
within the turn (shown == charged; buy and sell route through the same accessor,
sell = buy/3 truncated), and it persists across days via the save.

**Where that division falls is BINARY-VERIFIED, and it falls PER UNIT (#204).**
`sell_empire_assets` (`BRE.OVR 0x0166a9`) loads the unit's 32-bit price and
divides it by 3 into a local as its first arithmetic (0x04c7-0x04db); only at
0x0702 does it multiply that local by the quantity before adding the result to
gold. The same local is the one item `'7'` overwrites with a flat `0x64` — 100,
IB's `SellAgentPrice` — which is what puts the reading beyond doubt. So a sale
pays the quoted price n times, and a quoted price times a quantity is exactly
what the seller receives. IB divided the whole sale instead until 2026-09-11,
which paid slightly MORE than the menu quoted, by more as the quantity grew. Steps are
deterministic (keyed per empire and turn, the same `GameDay`/`TurnsLeft` basis
region yields use) so play is reproducible and concurrency-safe. The walk is
per-empire, AI empires included — each is keyed on its own name.

**Covert agents do not walk.** Their price ratchets with the empire's lifetime
turn count instead, the same shape as a HeadQuarters and read off the same
counter (`BRE.OVR 0x1293E`, record `+0x281`), with no cap:

    price = 450 + 20 x turnsPlayed + Random(300)

So a realm 100 turns old pays about 2,450–2,749 per agent where a new one pays
450–749, and the price never comes back down. Pinned by the same capture:
solving each turn's agent *and* HeadQuarters price for a shared turn count leaves
exactly one integer feasible per turn, and it advances by one every turn, day
boundary included. Constants are `AgentPrice*` in `balance_prices.go`; **agents sell at
a flat 100** (`SellAgentPrice`, the literal at `BRE.OVR 0x16AEB`), not buy/3.

**Regions do not walk either** — their price rises purely with holdings
(`917 + owned×33`), which BRE held exact every turn.

**Population and tax** are a major income engine. The population tax is
BINARY-VERIFIED (`process_economic_production`, `BRE.OVR 0x3406B`–`0x340E6`),
one real truncated once:

```
taxes = trunc(population x 311 x 0.01 / 90 x tax x support x techTaxFactor)
```

with population in BRE's unit of a million (IB divides its own count by
`PopBREUnitScale` inside the same fraction), tax the rate in percent and support
the popular support figure — so **popular support scales the tax take in
full**: a realm at 50 support collects half what it would at 100. BRE's new
realm (100 million, 15%, 100 support) earns exactly 5,183, the figure on its
first-turn income report, and IB's matches it. Constants: `TaxGold*` in
`balance_ai.go`. That is a minor share of income, with region income
dominating, as in BRE. A *low* tax rate (2–3%)
drives fast population growth; late game, tax on a huge population becomes
the main income. Set tax to 0% for a few turns to spike growth, then buy
**urban** regions so people don't leave when you raise tax back to ~7–9%.
Growing population needs enough **agricultural** regions to stay fed.

**Regular attack strength — BINARY-VERIFIED.** Read out of the attack routine
(`BRE.OVR` `0xF130`–`0xF3A0`), which builds both sides the same way:

```
attacker = troopers x 0.5 + jets    x 1 + tanks x (1.75 + HQ/200)
defender = troopers x 0.5 + turrets x 1 + tanks x (1.75 + HQ/200)
           x (morale x 0.6 + 50)/100 x techFactor(military, cap 1.4)
```

Only the ratios matter, since both sides are scaled identically, so IB doubles
them into whole troopers: **1 : 2 : 3.5..4.5**. Notes:

- **A finished HeadQuarters adds one trooper's worth per tank**, not two — the
  HQ term spans 1.75 to 2.25, i.e. half a tank across the whole range. IB's
  earlier 3..5 curve read *breins.txt*'s "a tank is about the equivalent of four
  Troopers" as a base when it is the HQ-50 mid-point.
- **Full morale fights ABOVE par**, at 110%, and a broken army at 50%. IB had
  derived the slope from the floor (`100 - 50`), capping effectiveness at 100.
- **Technology multiplies combat strength**, applied inside this computation via
  the tech routine at `056d:1a07` with slot 5 and cap 1.4. This is why an attack
  figure taken from a capture cannot be used as a constant unless the realm's
  technology factors are known — see the `bre-gather` skill.
- The empire record's military block is `+0x76` troopers, `+0x7a` **bombers**,
  `+0x7e` jets, `+0x82` turrets, `+0x86` tanks, `+0x8a` carriers, `+0x8e`
  morale, and HeadQuarters sits apart at `+0x26b` (all confirmed against the
  Spending menu's key dispatch at `0x163d0`).
- A separate pass scans every empire for treaty type **7** (Full Defense
  Alliance) and contributes **30**, which matches IB's `AllyDefenseContribPct`.

**A lost defense damages the HeadQuarters**: `Random(3)+5` points off, clamped
at zero (`0xFFA2`, subtracted via `0c03:0fe3`). So a HeadQuarters is not
permanent — a realm under repeated attack loses the tank bonus it spent 20 turns
building. IB had no HQ damage at all.

**A lost attack costs the attacker morale**: `Random(5)+5` points off the
attacker's own `+0x8e`, floored at zero, with no line on the report
(`resolve_regular_attack +0x1ca5`, `BRE.OVR 0x104AE`, the "You lost the battle!"
path). The winning path writes no morale, and the defender's is never touched.
IB applies it in `AttackDetailed`'s loss branch (`LostAttackMoraleMin/Jitter`).

**A total victory takes the loser's whole military.** The "crushed the enemy
completely" path transfers all six unit types — troopers, jets, turrets, tanks,
bombers and carriers (`0x101E4`-`0x10294`) — which is what "you also get all the
remains of your opponent's military" means literally.

**Allied defenders contribute at their own morale**, on a different curve from
the main one: `allyMorale div 2 + 25`, so 25% at broken morale and 75% at full
(`0xF5D7`). The detachment is valued on its own terms as well
(`resolve_regular_attack__add_allied_defenders`, `0xF57C`-`0xF72B`): each
ally's 30% of troopers counts `0.5` and its 30% of tanks a flat `2` in the
original's units — 1 and 4 at IB's — with no HeadQuarters term on the tanks and
no technology factor. IB valued it as the ally's own defense (morale
`× 0.6 + 50`, tanks by the ally's HQ, tech-raised) until 2026-09-25.

**The regular attack's casualties and capture — BINARY-VERIFIED.** Both were
reconstructed from play until 2026-08-14; they are now read out of the driver
(`BRE.OVR` `0xEF90`) and the resolver it calls (`0xE81F`).

Two sysop knobs drive it, and each has its own table — neither is the generic
`Level.Percent` multiplier applied to a Medium baseline, which is how IB had
modelled them:

| Level | Attack Rewards: share of the defender's regions | Attack Damage: share a side loses before it retreats |
|---|---|---|
| None | 0% | 1% |
| Low | 5% | 10% |
| Medium | 10% | 20% |
| High | **25%** | **30%** |

The rewards table is loaded at `0xFFF9`–`0x10062` (default `0.10`, then a switch
on the config byte at `+0x183`); the damage table at `0xF84F`–`0xF8B8` on the
byte at `+0x181`, where the constants are what *survives* — `0.99`, `0.90`,
`0.80`, `0.70` — so the losses are their complements. Note **None still costs 1%**,
not nothing. `attack.hlp`'s flat "15%" and "20%" describe the interplanetary
variants, not this table.

A mod can redefine every figure in this table, the interplanetary ladder, the
floor, and the score per region captured listed under "Score (distinct from
Net Worth)" (`[combat]`, #359). The values here are the base game's.

Capture is `min(defenderRegions, max(15, round(defenderRegions × share)))` —
the floor of **15** is pushed at `0x1009f` and the defender's own region count
into the min at `0x100c3`. Capture depends on nothing else: not on the strength
ratio, and not on any measure of how developed the land is.

**Casualties are an outcome of the fight, not a rate.** The resolver runs a
round at a time:

```
each round, while both sides are above their retreat threshold:
    defender is hit with probability  attackerStrength / (attackerStrength + defenderStrength),
                          or failing that on a flat 5% chance
    attacker is hit the same way, on the defender's share, against the updated strengths
    a hit multiplies that side by 0.99 and takes 1 more off the top
loss reported = 1 - remaining/initial, or 100% for a side driven to nothing
```

So the side that breaks off has lost exactly the retreat share, and the other
has lost only what the strength ratio cost it: an overwhelming attacker is
almost never the side being hit and comes home nearly intact, while an evenly
matched one pays nearly as much as the loser.

**Confirmed against the running binary, at the extreme (2026-08-30,
`cap/small-vs-large-20260830.cap`).** A staged 763-trooper/525-tank/140-bomber
raid on a 526k/531k/87k/209k defender (~730:1), six times: the attacker was
repelled at 20.4–20.7% losses every time, while the defender lost NOTHING in
three of the six, ~1% in one and ~2% in two — the upset roll's ~1%-per-hit
quanta (trial: 5,053 troopers + 5,101 turrets + 839 tanks in one hit). A
token force stripping five figures off a giant is the original's own
behavior, not an IB defect.

**Corroborated in a live game, not only on a staged board (2026-08-31,
`cap/kd3-01.cap`).** A 600-trooper/800-jet/800-tank raid on a realm holding
12,527 regions, whose Full Defense ally added 11,508 troopers and 8,636 tanks:
repelled at 20.5–20.6% of each type committed, and `You destroyed 0 Troopers,
0 Turrets, 0 Tanks, and 0 Jets.` IB's own loop returns 0.206 attacker losses
and no defender loss in roughly a third of runs at that ratio, so the capture
is the modal outcome rather than a contradiction.

**BRE's report under-tells the defender's jet losses; IB's does not.** Across
those six battles the defender's jets fell 209,235 → 198,983 — the ground
fraction applied to jets like every other type, matching IB — while BRE's
"You destroyed … and N Jets" printed **0** every time (that slot shows the
separate bombers-vs-jets air tally, 0 here). IB reports the jets actually
lost; keep it that way.

IB previously handed the winner a
flat 8% and the loser a flat 20% — about right for an even match, and wrong
everywhere else. It also rolled a ±20% jitter over each side's strength before
the fight; that is gone, because the variance belongs inside the battle.

**A divergence that is gone:** IB scaled the capture by a net-worth *density*
factor (softer, thinly-held land fell faster) until 2026-08-26. The binary reads
the defender's region count and the level constant and nothing else, so the
factor was IB's own; it was removed under #200.

**Population / migration — BINARY-VERIFIED.** Read out of BRE's end-of-turn
routine (`BRE.OVR` `0xD08A`–`0xD3CC`). This supersedes an earlier partial
reading of the same routine, which had support as an *additive* `Support·90`
term and could not recover the tax curve at all; both are resolved below. IB
previously replaced the whole thing with its own logistic tuning
(`Land·20 + Urban·60 + Agricultural·20 + Support·30`, `1/12` approach, ±8%/turn)
— that is gone.

Carrying capacity:

```
capacity = Σ(regions × weight) × support/90 × 10/max(3, tax) + 50
```

with these per-region weights:

- **Coastal 7**
- **River 10**
- **Agricultural 8**
- **Desert 4**
- **Industrial 9**
- **Urban 102**
- **Mountain 8**
- **Technology 7**
- **Waste 0**

Raw land does
not house anyone — the *mix* does, and **Urban outweighs every other type by more
than ten to one**, so a realm that wants people buys Urban. Support and tax are
**multiplicative**, not additive: 90% support is neutral and a 10% tax rate is
neutral, so a realm at 45% support taxing at 20% carries a quarter of what its
land could otherwise hold. The `+50` is a floor every realm gets regardless of
holdings.

**Waste is zero, read from the binary rather than assumed.** The routine loads
eight region counts — `+0x96` through `+0xb2`, one per weight above — and stops;
the ninth count, Waste at `+0xb6`, is never read (eight loads, seven adds). Ruined
land therefore houses nobody, which is where a nuclear strike gets its bite: the
target keeps every region and goes on paying upkeep on it, but the people those
regions held drain away as the population settles to a capacity that no longer
counts them.

Each turn the population moves toward that capacity:

```
move   = (capacity − People) × (Random(5)+5) / 100     -- 5-9% of the GAP
if move < 0:  move = move × sqrt(tax) / 2              -- leaving is faster, and taxes drive it
move  += Random(capacity/100) − Random(capacity/300)   -- churn, either way
if tax > 50:  move -= abs(move × 0.25)                 -- punitive rate, on top
if move > People/2:  move = People/2                   -- 50%/turn ceiling
People += move  (floored at 0)
```

**Food does not gate migration.** The routine reads the region counts, the
population, support and tax, and never touches the food field at `+0x221`; a
shortfall costs support, morale and, past the threshold, a civil war, and
nothing more. IB suppressed a turn's growth whenever the granary was empty — a
leftover of its own pre-binary logistic model (`6ace5fd`) that outlived the
rewrite — so a realm that fed its people in full at the maintenance prompts,
spending its food down to zero, lost the growth it had paid for. Removed
2026-08-18.

Because the movement is a share of the **gap** rather than of the population, a
realm far below capacity fills quickly and one near it barely stirs. The
`People/2` ceiling is BRE's characteristic explosive growth. Above a 50% tax
rate the realm settles *below* its capacity rather than at it — measured at
about 75-81% of capacity after 40 turns.

**The `sqrt` is verified, not assumed.** The decline branch calls a Turbo Pascal
System-unit real routine (`fd0:1841`) on the tax rate, which the call shape alone
does not distinguish from `Ln`. Resolved by reading the routine itself in the
resident image at `BRE.EXE` `0x13e81`: it seeds its guess by halving the real's
biased exponent (`add cl,0x80` / `sar cl,1` / `add cl,0x80`), sets a 2⁻²⁰
tolerance (`sub al,0x14`), and loops divide → add → halve (`dec al` on the
exponent byte) until convergence — Newton-Raphson for a square root. `Ln` would
carry a `ln(2)` polynomial and would neither halve an exponent nor divide in a
loop. The same routine backs the combat-odds code at `0x4a81c`, which is
therefore also `sqrt`.

**Unit conversion — millions to people.** BRE stores population as a **16-bit
count of millions** (record `+0x62`; the status screen prints "Population: 101
Million" and migration reports "gained N million people"). IB counts people
directly, and **twenty of IB's to one of BRE's** — so the weights and the `+50`
above, all in BRE's unit, are multiplied by 20 (`PopBREUnitScale`) to give a
capacity in IB's.

The factor is pinned by the two games starting the same realm. BRE's new realm —
2 Agricultural, 5 Desert, 5 Mountain, 3 Coastal, 100 troopers, 1000 food, 100%
support, 15% tax, which is IB's starting mix exactly — reads "Population: 100
Million" against a capacity of 121, so it opens just *under* capacity and grows.
IB starts that realm at 2000 people. The population tax converts through the
same factor, so that realm collects BRE's 5183 gold at 15% tax in both games.

Leaving the conversion out was a real defect, not a theoretical one: it put the
starting realm sixteen times over its own capacity, and a new baron who changed
nothing lost about 300 people on their first turn.

**Capacity is decoupled from food, as in BRE.** Carrying capacity is
support-driven; food is a separate gate (positive growth needs stored food, and
a food shortage starves population back). So a high-support, low-agriculture
realm can sit at a food *surplus* while its population climbs toward a capacity
whose food need will outrun production. This is the intended balance — you
manage agriculture (or the food market) to match a support-driven population,
not the other way round. The Civilian advisor warns ahead of that wall: when the
realm is fed now but its food need *at full population* would exceed production,
it flags "our people are still growing… add agricultural regions before then"
(issue #35). Its food figures are averages per turn, agricultural and river
on separate lines, and its surplus and shortfall are worked out from them.

**Industrial production:** industrial regions output military units. You
set production percentages across trooper/jet/turret/tank/bomber/carrier.
BRE starts every type at 15%, leaving 10% to fall through to industrial gold.
**IB spends the whole pool on units**: jets 16%, carriers 2%, turrets and tanks
21% each, troopers and bombers 20%. Because a type's output is `pct/cost`, a
flat split builds one carrier per 12.5 jets while a carrier lifts 100 — IB's
share makes the two rates meet exactly (`DefaultProdPct` and friends in
`balance*.go`).
A common money tip: set industry to 100% carriers and *sell* the carriers
— more profitable than producing gold directly. Mountain regions boost
industrial output (see the region table for the formula) and are the most
war-stable.

Guide region mixes for orientation:

- early game leans money regions (coastal + river, ~1:1, plus ~5–10%
  agricultural)
- a war build leans industrial + mountain (~40/40)
- a mature economy runs roughly a 4:3:3 agricultural : urban : technology ratio

Protection at game start is long
(about 20–70 turns), and a "day" is about 10–15 turns.

Other economy pieces:

- military maintenance
- food consumption
- land maintenance
- tax payments
- spending on public support/morale
- the food market (limited supply — relying on it is risky)

Banking offers
interest-earning savings and loans; investment rates move over time.

**Popular support and military morale** are 0–100 stats, held as `int32`s on the
empire record at `+0x92` and `+0x8e`. Each turn's payment stage prompts for both
when they are below 100 ("N gold is requested to boost popular support / improve
military morale"). **A paid boost does not raise the stat on the spot:**
`allocate_turn_budget` subtracts the points bought from the turn's pending
penalty (support `BRE.OVR 0x2F65E`, morale `0x2F987`, both committed to the
bytes at `0x2FBD1` / `0x2FBEB`), so they net against whatever the turn's
shortfalls cost and land with them, clamped once — morale before the menus,
support at the end of the turn. BRE prints nothing when the boost is paid; IB
printed "rose N points" until 2026-09-25 and no longer does.

**Both must sit at exactly 100 for the silent Auto-Pay Maintenance branch to
run** (`BRE.EXE` flat `0x3b12`–`0x3b6d`, alongside "gold ≥ due" and "no waste").
So anything that nudges either off 100 puts the baron back through the manual
payment sequence — which is why the two carry more weight in the original than a
status-screen figure suggests. IB mirrors the gate (`internal/menu/gameflow.go`,
`paymentStage`).

Every input and effect below was read out of the binary by taking the **complete
access list** for the two fields: 62 sites in `BRE.OVR` and 4 in `BRE.EXE`.

**What raises them**

| Input | Effect | Address |
|---|---|---|
| Founding a realm | both set to 100 | `BRE.EXE 0x8D99` / `0x8DA7` |
| Paying the boost | see the formulas below; nets against the pending penalty | `BRE.OVR 0x2F740` / `0x2F91E` |
| Tax under 10% while support < 85 | support `+ (10 − tax)` | `BRE.OVR 0xCE97` |
| Tax under 30% | support `− (tax−30)/10`, i.e. a gain | `BRE.OVR 0xCE97` |

**What lowers them**

| Input | Effect | Address |
|---|---|---|
| Underpaying forces / regions / crown tax / food | the five shortfall penalties tabled above | — |
| A tax riot | support `− tax/3` | `BRE.OVR 0xCE97` |
| Support under 10 | morale `− (10 − support)` | `BRE.OVR 0xCF9C` |
| Civil war | support halved | `BRE.OVR 0xC5C8` |
| Breaking a treaty by attacking | both `× 3/4` (integer) | `BRE.OVR 0x1A881` |
| Losing a regular attack you launched | attacker's morale `− (Random(5)+5)`, floor 0, no message | `BRE.OVR 0x104AE` |
| Chemical strike on you | morale `× 3/4` rounded, support `× 2/3` rounded | `BRE.OVR 0x110AE`, `0x11109` |
| Biological strike on you | morale halved, support `× 2/3` rounded | `BRE.OVR 0x115FE`, `0x11645` |
| Demoralize Forces against you (local) | morale `− (Random(5)+5)`, floor 5 | `BRE.OVR 0x4C2BD` |
| Stir Revolts against you (local) | support `− (Random(4)+5)`, floor 5 | `BRE.OVR 0x4C00C` |
| Demoralize Forces arriving in a packet | morale `× 6/7` | `BRE.OVR 0x4AC91` |
| Stir Revolts arriving in a packet | support `× 11/13` | `BRE.OVR 0x4AE61` |
| A Free Trade Agreement partner in worse shape | drags you toward them (built, #153 — one 1-in-3 roll per stat per day, floored at the partner's figure, silent) | `BRE.OVR 0x99BF` |

Both are clamped to `[0, 100]` where they are applied. **Every** covert op — not
only an AI's — floors its victim at **5** of either stat (`BRE.OVR 0x4C02F`,
`0x4C2E0`, both inside the resolver that runs every player's queued op). The two
packet-path rows are IB's received-terror path (`ibbs_terror.go`,
`applyTerrorOp`), which applies both ratios. The lost-attack row was added
2026-09-25, after the 62-site list: that site reaches the field through a
pointer (`add di,0x8e` into the clamped sub32 helper `0c03:0fe3`), which a
search for direct displacements does not match.

**What they do**

- Low popular support cuts the **population tax** in proportion (`× support`,
  no floor), **Coastal income** (`0.1 + 0.9 × support/100`) and **population
  capacity** (`× support/90`), and below **35** it puts a riot line
  in the planet news at 1-in-20 a turn (`BRE.OVR 0xD5AD`) — cosmetic, unlike the
  tax riot. It is tested on the support the end-of-turn update leaves
  (`0xD5A3`), whether or not the realm also rioted. That test is the ONLY caller
  of BRE's riot news (`write_riot_news`), so a tax riot itself makes no news.
  IB matches this; until 2026-09-25 it also posted a riot line for every tax
  riot.
- The End of Turn Statistics open with a line on how the people feel, chosen on
  the support the update leaves by **eleven uneven bands** — 0–10, 11–17, 18–23,
  24–30, 31–38, 39–47, 48–65, 66–80, 81–88, 89–96, 97–100 (`BRE.OVR 0xD5D8`,
  `SupportMoodBands`). The bands are BRE's; the wording is IB's own.
- Military morale scales **combat effectiveness** (`morale × 0.6 + 50`, so a
  full-morale army fights at 110%) and drives **desertion**, below.
- Both are shown on the status screen (`BRE.OVR 0x1969A`, `0x19B11`) and ride the
  inter-BBS score packet (`BRE.OVR 0x4AB5A`).

**Desertion — binary-verified (`BRE.OVR 0xC1F9`–`0xC2D5`).** Once per turn BRE
draws a percentage from a band chosen by morale:

| Morale | Rate |
|---|---|
| 0–9 | `22 + Random(7) − Random(17)` |
| 10–19 | `17 + Random(5) − Random(12)` |
| 20–29 | `10 + Random(3) − Random(8)` |
| 30–39 | `5 + Random(2) − Random(5)` |
| 40+ | none |

A rate of zero or less costs nothing, which is why the milder bands often pass
without a loss. Each of **Troopers, Jets and Tanks** then loses `count div 100 ×
rate`, independently, with a 1-in-4 chance of being spared; the same is taken
from anything of that type escrowed on the Trading Market. **Turrets, bombers and
carriers never desert** — the routine loads three unit types and stops.

**There is NO free morale recovery.** Nothing anywhere in the binary adds to
morale except the boost the baron pays for. IB used to drift it back 4 points a
turn; that is removed.

**No auto-pay for the boost, deliberately (#39).** The prompt appears every turn
support sits under 100 and there is no preference to pay it automatically. That
is not a missing convenience: BRE's silent Auto-Pay Maintenance branch is gated
on popular support and military morale BOTH reading exactly 100, so a realm that
has slipped is routed through the manual sequence precisely so the boost is put
in front of the player. A toggle that paid it unattended would remove the
decision the original built the gate to force.

**The support boost — binary-verified (BRE.OVR 0x2F4C4 and 0x2F740):**

```
deficit = min(100 - Support, 15)
cost    = deficit × (3 × People + 500)          # People in millions
points  = deficit × (given + 1) / (cost + 1)    # truncated
maximum payable = cost × 3 / 2
```

Reproduced exactly by two live prompts: 216,366 gold at 23,874M people and
218,139 at 24,071M, both three points short, each restoring exactly 3 points.
The `3 × People` term is per BRE unit, so IB divides its own count by
`PopBREUnitScale` before applying it (see the population section) — without that
the crown charges twenty times the price.
Note the deficit **charged for** is capped at 15, but the award is a plain ratio
of what you paid — so **overpaying by half buys 22 points, not 15**. That is the
original's behavior, not an IB addition. The `+1` on each side is the same shape
the crown-tax penalty uses.

**The morale boost — binary-verified (BRE.OVR 0x2F6BA, 0x2F6CA, 0x2F82C and
0x2F91E):** the same shape, priced off the ARMY rather than the population.

```
deficit = min(100 - Morale, 15)
cost    = deficit × (0.10·Troopers + 0.05·Jets + 0.10·Turrets + 0.15·Tanks) + 500
points  = deficit × (given + 1) / (cost + 1)          # truncated
maximum payable = cost × 3 / 2
```

Three differences from the support boost worth noticing, all read from the code
rather than inferred. **Bombers and carriers are not priced at all** — the
routine loads four unit counts and stops. Units escrowed on the **Trading
Market** are counted, exactly as they are for maintenance. And the flat 500 sits
*outside* the multiply here, where the support boost has it inside
(`deficit × (3·People + 500)`), so a realm with no army pays a flat 500 whatever
its deficit. The cost is capped at 2,000,000,000 (`BRE.OVR 0x2F7E5`).

IB's earlier placeholder charged a flat 100 gold a point up to 20 points a turn.

**Riots and emigration — verified against a BRE.OVR disassembly (HIGH confidence):**

- **Riot trigger + chance:** each turn a riot fires iff `tax > 10` **and**
  `tax*tax >= Random(10000)` — i.e. **riot probability = tax² / 10000**
  (quadratic, not linear). Samples: tax 15 → 2.25%, 20 → 4%, 30 → 9%,
  50 → 25%, 71 → ~50%, 100 → 100%.
- **Riot effect:** each riot removes **`People div 15`** (~6.67%) of the
  population and docks **`tax div 3`** popular support. (An earlier reading had
  the `tax div 3` term canceling population growth — wrong; it is the support
  penalty, confirmed by live capture below.)
- **Support drifts with the tax rate every turn, riot or not:**

  ```
  pending += riotPenalty                     # tax div 3, only on a riot
  Support = clamp(Support - pending - (tax - 30) / 10, 0, 100)
  if Support < 10:              Morale -= (10 - Support)
  if tax < 10 and Support < 85: Support += (10 - tax)
  ```

  `pending` is the turn's support byte (`+0x2ba`): the region, crown-tax and
  people's-food shortfalls less any support boost paid, plus the riot. It is ONE
  update (`process_end_of_turn`, `BRE.OVR 0xCF41`–`0xCF88`), and the two
  follow-on rules test its RESULT (`0xCFA7`, `0xCFD6`–`0xD000`). This block
  opens BRE's end-of-turn routine, ahead of migration, so a riot's people are
  gone before migration measures the realm and the capacity reads the updated
  support. IB (`World.endOfTurnSupport`) matches all of this since 2026-09-25;
  before then it applied the pending penalty after the drain and the bonus.

  Integer division truncates toward zero, so a rate **below 30 recovers support
  for free** (+1/turn at tax 12–29) and one above 40 bleeds it. This is why a
  low-tax realm sits pinned at 100. **Live confirmation:** at tax 12 a riot took
  support 100 → 97 on two separate turns — exactly `100 − 12/3 − (12−30)/10`.
  Both turns also show that riots at a *low* rate are real, just rare: 12² /
  10000 = 1.4% a turn.
- **Emigration is NOT a gameplay mechanic.** Misrule attrition is **riots (tax)
  and the civil war (food, land upkeep) only** — no realm ever loses people
  merely for being badly run, and none loses people to starvation either.
  BRE's tiered "most of your empire has left your rule" / troops-fleeing
  *messages* sit in the block the **crack/registration check** reaches
  (`BRE.OVR 0xC4F3`, behind three global flags), so they are seen only when a
  pirated copy is detected.

  **Correction to an earlier reading.** That check was previously recorded here
  as the *only* nonzero setter of the civil-war severity byte (`+0x2bb`). It is
  not: taking the byte's whole access list finds three setters, one of which is
  the crack check (a flat 50) and two of which are ordinary play — see below.
  The earlier note was made from the two sites nearest the question rather than
  from the full list, which is exactly the failure mode
  `.claude/skills/bre-gather/references/disassembly.md` warns about.
- **Random population swings ARE real, though** — separate from the above.
  BRE's sysop-editable random events (`events.dat`, `^GAINPEOPLE` / `^LOSEPEOPLE`)
  make population appear "from nowhere" and vanish "into oblivion" — never a
  transfer to/from another realm. The clone implements these as random
  per-empire events (`internal/game/events_random.go`, `eventPeople`).

  **The file's full shape** (read 2026-08-23): 14 `^` category headers — LOSE
  and GAIN for each of **seven** resources, `TROOPERS JETS TURRETS TANKS AGENTS
  FOOD PEOPLE` — over 71 one-line events. There are no gold events and no land
  events. Its header states the contract for a sysop: add or remove lines
  freely, every line needs a `%%` where the number is substituted, and an event
  must be one line.

  **IB's `eventResource` set is those same seven, with the same gain/lose
  split**, so the structure matches; only the wording is IB's own, and
  deliberately — the 71 lines are the original's expression, not its mechanics,
  so they may not be copied (see the license note in the `bre-gather` skill).
  One of them is where "galactic coordinator" appears in BRE: a joke event about
  a galactic official killing population, NOT a name for the League Coordinator,
  which is the office that owns a league's ruleset.

  **The driving code, read 2026-09-08** (`resolve_random_game_event`,
  `BRE.OVR ovr_00dde0 +0x05d3`, tail-called from `process_end_of_turn`). All of
  it is BINARY-VERIFIED and IB now matches it:

  - **Once per TURN, not once per day.** The roll sits at the end of a turn.
  - **A realm under New Realm Protection is skipped** before any roll
    (`is_under_protection`, +0x05e6).
  - **`Random(100)`, and it proceeds only on 91..99** — nine turns in a hundred.
    Everything else returns having done nothing.
  - **`Random(7)+1` picks the resource** and **`Random(2)` picks gain or lose**,
    both flat: no resource or direction is favored.
  - **The amount is a SHARE of what the realm already holds**,
    `trunc(held x pct / 100)`, and an amount that truncates to zero means the
    event does not happen. The percentages live one byte per resource in a
    ten-byte record beside each resource's name, at DGROUP offset `0x476`
    (`BRE.EXE`, DS base `0x148a0`), read at `+9`:

    | Troopers | Jets | Turrets | Tanks | Agents | Food | People |
    | --- | --- | --- | --- | --- | --- | --- |
    | 3% | 5% | 5% | 7% | 5% | 15% | 4% |

  IB used a flat band per resource (troopers 1-20, food 50-500, ...) rolled at
  25% once per maintenance day until 2026-09-08. Both halves were wrong, and the
  magnitude one badly: a share scales with the realm, a band cannot, so a mature
  realm's "event" moved a rounding error and the feature was invisible past the
  first day. `RandomEventChancePct` and `eventMagnitudePct` carry the figures.

  **Not built:** IB has no sysop-editable events file. A sysop who wants their
  own events has nowhere to put them.

The clone implements all of the above (`internal/game/turn.go`):

- the trigger and chance
- the `People div 15` loss
- the `tax div 3` support hit
- the per-turn tax drift
- the low-support morale drain
- the low-tax buy-back

IB's earlier
invented model — a drift toward `100 − (tax−15)×3` plus a free 5-point boost for
a "well-run realm" — has been removed; the tax drift covers free recovery, as it
does in the original.

### Civil war — binary-verified, IMPLEMENTED

BRE keeps a **civil-war severity percentage** on the empire record at `+0x2bb`,
files into it during the turn, and spends it in the civil-unrest routine
(`BRE.OVR 0xC59A`), which runs after the food stage and before the turn's menus
(see "The pending penalties"); IB spends it at the same point. It is not a separate subsystem so much as the severe end of
the two shortfalls that can light it:

- **Famine** — the people got under **65%** of their food need:
  `severity += round((1 − r) × 30)` (`BRE.OVR 0x381E5`).
- **Unpaid land upkeep** — under **90%** of region maintenance was paid:
  the same `round((1 − r) × 30)` (`BRE.OVR 0x2F23C`). A far easier trigger than
  famine, and letting land upkeep slide is the fastest way to tear a realm apart.
- A third setter exists — the crack/registration check, a flat 50. Not a
  gameplay input.

When it fires, at severity `S` percent:

- popular support is **halved** (`BRE.OVR 0xC5C8`);
- `S`% of the realm's **regions** are destroyed, removed proportionally across
  the nine types, and returned to the planet-wide land pool the game sells new
  land from (config record `+0x20`);
- `S`% of **every one of the six unit types** is destroyed — held *and* escrowed
  on the Trading Market (`BRE.OVR 0xC663`), so a listing is no shelter.

The end-of-turn report then words it on **five severity bands** — `<=10`,
`<=25`, `<=40`, `<=60`, above — one message each, and **none of them names a
cause** (`resolve_civil_unrest`, five `cmp al,imm8` pairs at `BRE.OVR` `0xC899`,
`0xC8F0`, `0xC947`, `0xC99E` and `0xC9F4`). That is not a stylistic choice of the original's: severity is one
accumulator fed by both triggers, so at the point it is reported the cause is
no longer known. IB reported every civil war as a famine until 2026-09-16,
which told a realm sitting on a food surplus that its granary had emptied; it
now bands the line as the original does (`game.CivilWarReportBands`,
`menu.civilWarLine`), in its own prose.

**IB implements all of this** (`internal/game/morale.go`, `resolveCivilWar`),
with one divergence: IB has no planet-wide land pool — its Daily Land Creation
allowance is per-empire — so the destroyed regions are simply gone rather than
resold.

Tax rate, bank interest, and investment rates are configurable (a real
league ran tax 85%, interest 75%).

### Concrete economy numbers (from strategy guides)

**Treat every figure in this section as unverified.** The public player guides
are not tied to a version, so a number in one may describe a build other than the
0.988 this clone is matched against. They are useful for finding what a mechanic
*is*; the figure itself needs the binary or a live game behind it before anything
relies on it.

*Audited 2026-08-23: every claim below is resolved — rejected outright,
contrasted against what IB actually does, or kept as a stated choice with its
reason. None of them feeds a constant on the guides' authority alone.* The
section is a record of what was claimed and how it was settled, so the word
"unverified" here describes its subject rather than marking work to do.

- **Bank interest: about 1% per turn** on gold held in the bank *while you
  are playing* (investments tie money up until your next login and are
  less useful for this). This is *not* what IB does: its Interest Rate knob is
  read the way BRE's own config help describes it — the return over ten days, so
  the default 50 is 5.0%/day, credited across the day's turns — which comes out
  well under 1% on a turn.
- **An interest cap of 1,599,999,999 is CLAIMED and REJECTED** — gold above it
  earning no interest, and roughly 25–35 million per turn at the ceiling. Nothing
  supports the figure: neither it nor a round 1.6 billion is a 32-bit constant
  anywhere in `BRE.EXE` or `BRE.OVR`, and no capture shows the interest
  flattening. IB carried it as `InterestCap` until v0.0.4 and no longer does —
  the whole balance earns, and the money cap is the bank's only ceiling. Do not
  put it back without evidence that is not a guide.
- **Absolute money cap: 2,000,000,000 — CONFIRMED BY PLAY, and BINARY-VERIFIED.**
  It binds three things there: gold in hand, gold in savings, and the
  investment returns maturing on any one date. Unlike the interest cap it survives the check that killed
  that one, and the literal is in `BRE.OVR` — four sites in `run_bank`
  (0x0389d6), the investment ceiling among them, each loading `0x77359400` as
  `mov ax,0x9400` / `mov dx,0x7735`.

  This entry said for months that no literal existed in either binary. That was
  a false negative from searching for the contiguous dword: Turbo Pascal loads a
  longint as two 16-bit immediates, so the bytes run `B8 00 94 BA 35 77` and the
  second opcode splits the halves. Search the halves, not the value.

  IB matches all three (#284). The invest prompt sums the returns already
  maturing on the chosen date and offers the principal that fills the rest of
  the 2 billion (`World.MaxInvestPrincipal`, `MaxReturnsPerDate`); a full date
  offers 0, and `Invest` refuses more. The principal is truncated, so a date
  filled this way lists `$1,999,999,999`, one gold short — reproduced to the
  gold from two captured prompts at 7.00% (9 days, room 76,445,740: offered
  41,581,417, returning 76,445,739; 8 days, room 380,002,381: offered
  221,164,845, returning 380,002,380). The formula is fitted to those two
  captures, not read from `run_bank`. More than 2 billion may still be invested
  in a turn by spreading it across dates.

  **IB's cap is 2,000,000,000, and no editor offers it (#205).**
  `Config.MoneyCapBillions` is the cap in whole billions, read through
  `World.MoneyCap()`, and it defaults to `MoneyCapMinBillions` = 2. It was a
  sysop knob ranged up to `MoneyCapMaxBillions` = 999 through v0.0.7; the
  Configuration Editor's "Money Cap (billions)" field is gone, so a new game
  gets BRE's figure and nothing raises it. Gold credited above the cap is
  discarded, and the Game Setup screen reports the ceiling so a player can see
  what they play under.

  A `config.json` written while the field existed is **honored, not clamped**:
  `MoneyCapBillions` still reads back through the 2..999 range. Clamping a
  league's saved cap on load would take gold it had been playing with, and the
  field remains the mechanism whatever sets it later (#202). `LeagueConfig`
  still broadcasts the value, so a league's boards agree on one ceiling
  mid-game; whether a mod ships it instead is a #202 question.

  Two billion is NOT the largest a 32-bit signed integer holds (that is
  2,147,483,647), so it is a rule the original chose rather than the machine
  limit it is usually presented as. IB's money fields are `int64`, so the
  ceiling is a game rule and behaves the same on a 32-bit door as on a 64-bit
  one. The 999 ceiling above it was never reachable without pushing a treasury
  past what a 32-bit `int` holds, which is why the field went rather than being
  re-ranged.

  Deposits and withdrawals are unbounded up to the cap — nothing gates the bank
  per turn, so a per-action limit there only cost keystrokes. Investments are
  bounded by maturity date, as above; the number of them is not limited.
- **A bank at the money cap pays its interest into gold in hand** rather than
  having it clamped away (`processEconomy`). The cap limits what one purse
  holds; a full purse is no reason to destroy the earnings. Gold in hand carries
  the same cap, so a baron whose hand is also full still loses the overflow.
  **Binary-verified:** `process_end_of_turn` (BRE.OVR unit 0xbdc6, +0x1722)
  banks only what fits under 2,000,000,000 and adds the remainder to gold in
  hand.
- **Gold destroyed by the cap raises an event**, naming the amount and its
  source ("a lottery win", "the trading market"). Every path that pays gold in
  runs through `World.creditGold`, which is what holds gold in hand at the cap
  and files the notice; `Withdraw` is the deliberate exception, since it draws
  only what fits and leaves the remainder banked. The turn-start credits (the
  turn's income and a matured investment's share) file no event: what they
  lose is shown under the Spending menu's footer, above its prompt, beside a
  warning whenever gold looks set to be lost by the start of next turn. The
  warning allows for the end-of-turn auto-deposit and a full bank's interest
  spilling into gold in hand, then adds next turn's income (taken to be this
  turn's) and the investment share that turn will pay (a new day's share on
  the day's last turn), so it is an estimate. BRE reports nothing here — it just
  stops counting.
- **Figures of a billion or more are printed in full, grouped — BRE-VERIFIED.**
  1,000,000,000 renders `1,000,000,000` and 1,847,392,104 renders
  `1,847,392,104`, with the locale thousands separator (de `1.847.392.104`, ru
  `1 847 392 104`). This is what the original does at the top of its own range:
  `Bank: 2,000,000,000` and a bank-history row `Today        $1,846,153,847`,
  both read off live captures (`cap/121125-666H4H_Camembert_Public.cap`,
  `cap/20240527-134Pho_Lazarus_Public.cap`); 8,581 occurrences of the capped
  2,000,000,000 in the first of those, and no figure anywhere in the captures
  carrying a decimal `B` suffix except the one noted below. The rule lives in one
  place (`internal/numfmt`, which the engine and the menu layer both call) and
  applies to any figure, not only gold. No float is involved at any size.

  IB rendered a billion and over as a fixed 4-decimal `1.8473B` through v0.0.7
  (#205). The form was not invented: BRE prints `How many Jets? (0; 1.0737B):`
  — 2^30, the trade-deal Request sentinel — in `cap/shsbbs.cap`, the only `B`
  form in any capture. IB no longer shows that prompt's ceiling at all
  (`promptSuggestedOpen`), so nothing is left that needs it.

  **An abbreviated column steps its suffix with the magnitude** — nothing below
  a thousand, then `k`, `m` and `b`, truncated rather than rounded
  (`numfmt.Abbrev`). 1,373,000,000 renders `1b`; 34,833,289 renders `34m`.

  This is a **deliberate divergence**, and the shape of BRE's own behavior is
  worth recording so it is not "corrected" back. BRE does not step: each of its
  columns picks one suffix and keeps it however far the figure runs. Its See
  Scores board prints `1962k` and `12m` in the SAME row — Score fixed on `k`,
  Net Worth fixed on `m`, at one magnitude — and its Daily Bulletin holds `k` to
  `25,750k`. No capture reaches billion scale in any abbreviated column, so
  BRE's behavior there is unknown either way. IB steps because one rule across
  every screen beats two columns that disagree, and it keeps any figure inside
  four digits and a letter.
- **Food market (issue #19):** food is bought and sold against a **shared
  planet-wide pool** that starts each day at `FoodMarketDailySupply` (1,000,000
  units, from BRE's live "~1,001,452 available today"). Buying depletes the pool
  and is capped to what remains; selling replenishes it. The sysop's **Food
  Unlimited** toggle (Config Editor; default off/limited) removes the cap. Prices
  **vary daily** within `buy ∈ [FoodBuyPriceMin, 3×FoodBuyPriceMin]` with
  `sell = buy/3` — BRE's own [20,60]/[7,20] band (IB runs BRE-native economy
  scale; `FoodBuyPriceMin = 20` in `balance_costs.go`).
- **Food production:** `Agricultural × (300 + Random(5))` per turn, calibrated to
  live BRE (97 Agri → 29,197; 16 Agri → 4,864, both no River) and read from the
  binary (below).
- **Rivers — IB pays gold *and* food every turn (DELIBERATE DIVERGENCE, #29).**
  In BRE each turn an empire's rivers do EITHER hydropower (gold) OR fishing,
  never both — strictly exclusive across 63/63 captured turns, and the
  production routine says why: it rolls `Random(4)` and fishes only on a zero.
  **IB pays both every turn instead**, splitting a river's yield by
  `RiverFishShare`: 75% of the hydropower gold plus 25% of a fishing haul, every
  turn.

  The split is **expectation-preserving** — it is BRE's average, not a buff or a
  nerf — so no rebalancing follows from it. What it removes is the variance.
  It is exact as of 2026-09-11: IB had also rolled a 10% "bad year" that halved
  the hydropower gold, which cost 5% of the expectation and which the production
  routine has no branch for. Its only fork is the `Random(4)` fishing roll, so
  the constant was removed. At
  24 rivers the swing is ~121,000 gold present or absent; a player who commits to
  rivers at scale faces millions of gold appearing and vanishing with no way to
  plan around it, and a food source that shows up a quarter of the time is close
  to useless for covering consumption. One constant drives both halves so they
  cannot drift apart when tuned, which is why the share IS the fishing chance.

  **Live measurements (63 turns across five captures):** rivers fished on **19 of
  63 turns, 30%**, which was the original source of `RiverFishShare` — a
  reasonable read of 19/63 but wide enough to hold the true 25%, and the binary
  settles it. Hydropower gold is a clean `5,000 + Random(100)` per region (every
  one of 44 captured figures divided exactly by the river count, 5,002–5,099).

  This does **not** make rivers a food region: a quarter of ~120 is ~30 food per
  region per turn against an Agricultural region's 300, about a tenth. It is a
  steady garnish, not a substitute for farmland.
- **Both food yields are binary-verified, and technology raises the base only.**
  `BRE.OVR 0x33b64` returns `300 × technologyFactor(2.0, slot 0)` — the **food**
  factor — and `0x33ba6` returns `110 × ` the same factor. Their shared caller in
  the production routine then adds the per-turn draw (`Random(5)` for
  Agricultural, `Random(20)` for a fishing river) and multiplies by the region
  count. So the draw is *not* scaled by technology, and the Agricultural
  per-region figures of exactly 300 … 304 seen across six captures are the
  untech'd band. IB paid a flat `RiverFishFood = 124` with no draw and no
  technology; both are now `RiverFishFood (110) + Random(RiverFishRate (20))`
  raised on the base, matching the Agricultural shape.

  **Superseded (was recorded here as a caveat on 2026-07-23):** an earlier reading
  of "0 fishing across ~240 river-turns" was a counting error, not a finding — the
  captures are `\r`-separated, so `grep -c` reported one line where six fishing
  turns were present, and the fishing line is announced separately from the
  food-grown line. Fishing was happening all along. Count these captures with
  `grep -oc`.

  **Fishing is NOT gated on food need**, which that error had suggested. A
  controlled test — the same empire driven through a food deficit and then a
  surplus — fished on 4 of 9 short turns versus 3 of 11 surplus turns (Fisher
  exact, p = 0.64). See issue #67.
- **Agricultural output is a draw, not a flat rate.** Per region per turn it is
  `FoodAgriBase (300) + Random(FoodAgriRate (5))` — one roll per turn shared by
  every Agricultural region, exactly like the gold regions. Across six captures
  and nine region counts (2 … 194) every printed total divided exactly by its
  region count, and the per-region figure landed on 300, 301, 302, 303 and 304 —
  all five, so the width is 5 and the floor is 300; the binary read below says
  the same. (IB paid a flat 300 until 2026-07-30, i.e. always the bottom.)
- **Food growth is a *turn-start* credit (matches BRE).** This turn's food yield
  (Agricultural draw + river fishing) is added to the realm's food at the **start**
  of the turn — alongside military production and gold income, exactly what the
  start-of-turn income report announces (`World.GrowFood`). So the player can
  **sell or spend this turn's growth the same turn**. (Earlier IB deferred the
  growth to the end-of-turn economy step, where it arrived after the food market
  and was always subject to spoilage — corrected 2026-07-20 after driving BRE.)
- **Food consumption is TWO obligations, not one (#91).** BRE bills the people
  and the armed forces from two separate routines, prompts for them one after
  the other, and truncates each on its own:

  ```
  people = trunc(populationInMillions × 1.5)
  forces = trunc((troopers × 0.5 + everyOtherMilitaryUnit × 0.01) × 0.01)
  ```

  Both are read straight out of the binary — `BRE.OVR 0x37418` (people) and
  `0x37459` (armed forces), the two need routines in the food overlay unit,
  called back to back by the allocation routine at `0x37fdf` that prints
  `Your People Need N units of food` and then `Your Armed Forces Require N units
  of food`. The prompts default to as much of the stored food as the obligation
  asks for, and if either goes unmet BRE warns that the decision *may lead to
  DISASTEROUS results* and offers to reconsider, which restarts both prompts.

  **The people** eat 1.5 per million, exactly. Nine live samples from 100M to
  34,600M are all exact under truncation (4,081M → 6,121, i.e.
  `trunc(6121.5)`). IB counts people directly, `PopBREUnitScale` (20) to BRE's
  million, so the conversion runs through that constant —
  `FoodPerBREPopUnitTenths` in `balance_costs.go`.

  **Every military unit type eats**, which BRE's own changelog states outright:
  *"All military units now require food to survive"* (`docs/whatsnew.doc`,
  0.97). The armed-forces routine sums **twelve** terms as one real and
  truncates once — six unit types, each counted both where it is held
  (record `+0x76 … +0x8a`) and where it sits escrowed on the Trading Market
  (`+0x211 … +0x231`), so listing an army for sale no more dodges its rations
  than it dodges its maintenance. Food (`+0x221`) and agents (`+0x229`) are
  **not** among the twelve, so neither eats — which settles the covert-agent
  question that live play could only bound.

  Troopers carry weight `0.5` and everything else `0.01`, and the whole sum is
  then multiplied by `0.01`: **1 food per 200 troopers, 1 per 10,000 of
  everything else**. Both rates are corroborated in play — 42,259 troopers →
  211 and 7,212 → 36 for the trooper rate; **30,000 tanks bill 3 and 29,999 bill
  2** for the other, which allows only 9,999.67 … 10,000 and proves truncation
  over rounding. `breins.txt` gives troopers "the added need for food, as
  compared to other units", which is comparative and matches the 50× weight.

  **The two obligations are truncated separately, then summed.** Four turns of a
  combined `N units of Food consumed` line discriminate the models (25,865M +
  49,840 turrets billed 38,801, where one accumulator gives 38,802); the same
  holds at 219,032 and 278,857 turrets. Summing before truncating reads one unit
  high whenever both terms have a fractional part.

  Food pressure still comes from population, not the army: the non-trooper
  charge is ~0.02% of a realm's bill, which is why IB's earlier troopers-only
  formula survived so long. The measurement that appeared to clear jets and
  tanks added 1,000 jets and 533 tanks — 0.15 food between them, so it had no
  power to detect either.
- **Food spoilage:** **5% of the food remaining after growth and consumption**
  spoils each turn — `floor(0.05 × food)` — reduced by Technology regions, and
  **only once the stock passes 1,000**. **Verified by driving the original
  (2026-07-20):** spoilage matched `floor(5% × food-after-grow-and-consume)` to
  the unit at three stocks (1,452→72, 2,668→133, 0→0), and **again at scale
  (2026-07-30)** over every capture: 62 of 63 turns matched to the unit, once
  food sold or bought at the market between the stock line and the spoilage line
  is counted. Truncation, not rounding (29,759 → 1,487, from 1,487.95).

  The 1,000 floor is **binary-verified** — BRE's decay block (`BRE.OVR 0xd8ef`)
  sums the stored and market-listed food and jumps past the whole step unless
  the total exceeds 1,000, which is why a fresh realm's starting food never
  rots. A 2026-07-11 read had hypothesised the floor **and** that only the
  excess decays; the live driving disproved the second half (excess-only gives
  22/83, not 72/133) and the first half was discarded with it. Below the floor
  nothing rots; above it, the whole stock is charged. IB spoiled every stock
  down to the last unit until this was corrected.

  Because growth is credited at turn start (above), selling the surplus down to
  next-turn consumption drains the food after feeding, yielding **zero
  spoilage** — BRE's "sell excess → no decay" behavior. (`FoodSpoilPct` and
  `FoodSpoilFloor` in `balance_costs.go`.)
- **Feeding & food shortfall:** each turn the realm consumes food in a **feed
  stage** (BRE's Payment→Food-Market slot). **BINARY-VERIFIED:** the gate is not in
  BRE's food routine — `allocate_food` (`BRE.OVR 0x37fdf`) opens the Food Market
  with an unconditional `call` twelve instructions in, and reads no preference at
  all. It sits one level up, in `run_player_turn`'s stage dispatch
  (`cmp al,0x5`, `BRE.EXE 0x3c22`), which sums the two obligations,
  `real_compare`s them against the realm's stored food, and skips the routine only
  when the realm is **covered AND the Auto-Feed byte (empire `+0x33a`) is set** —
  feeding it silently instead. Short of food, or Auto-Feed off, the market opens
  and both obligations are asked, **every turn, food to spare or not**
  (`cap/121125-666H4H_Camembert_Public.cap`: 1,608 food against a 150 need, and
  the market still comes up). So Auto-Feed means *feed me without asking, if I can
  afford it* — BRE's own help says "automatically feed all your people and army
  **if possible**" — not *open the market for me*. IB shipped the two halves the
  other way round until 2026-08-29, opening the market only when short and only
  with Auto-Feed on, and merely printing a warning with it off. There is no
  "do you wish to visit the Food Market?" prompt — the bank's has no food
  counterpart. Going underfed hurts, and **BRE's own penalties are read, and IB
  implements them.**
  The allocation routine files three byte-sized penalties on the empire record,
  applied later in the SAME turn — the morale and civil-war bytes in the
  civil-unrest step before the menus, the support byte at the end of the turn —
  and all three cleared again at the next turn's start (see "The pending
  penalties"). With `r` the fraction of
  an obligation that was actually given (BRE computes it as `(given+1)/(need+1)`):

  | shortfall | penalty | applied at |
  | --- | --- | --- |
  | armed forces | military morale `-= trunc((1−r) × 40)` | `BRE.OVR 0xc1a1`, clamped to 0…100 |
  | people | popular support `-= trunc((1−r) × 40)` | `BRE.OVR 0xcf41`, clamped to 0…100 |
  | people, and only when `r < 0.65` | **civil war** of severity `round((1−r) × 30)` percent | `BRE.OVR 0xc59a` |

  A civil war **halves popular support and destroys that percentage of every
  military unit type**, and it is the same routine an anti-crack punishment
  fires at severity 50. So BRE's starvation has no emigration at all: the people
  do not leave, the army collapses.

  **IB matches this** (`internal/game/morale.go`, `resolveCivilWar`): the two
  shortfalls are billed apart at BRE's rates, a famine under two thirds of the
  people's need triggers the civil war, and starvation no longer drives anyone
  out of the realm. The rates and the collapse landed together, which was the
  point — either alone leaves starvation weaker than both games intend.
  Going underfed hurts:
  **BINARY-VERIFIED (`BRE.OVR 0x38104` / `0x381E5` / `0x382E9`).** BRE bills the
  people's need and the army's need **separately** and scores each on the usual
  `(paid+1)/(due+1)` ratio: the people's shortfall costs `trunc((1 − r) × 40)`
  **popular support**, the army's costs the same in **military morale**, and a
  people's ratio under 65% lights a **civil war** (above). IB feeds the people
  first and the army from what is left, matching the order BRE prompts in.

  **The food leaves the granary AT the prompt, not at rollover.** `allocate_food`
  scores `given/need` and applies both penalties where the baron answers, so
  everything still on the shelf afterward is genuinely surplus and safe to sell.
  IB recorded the answers and consumed at rollover until 2026-09-16, which made
  the food market able to sell food that had already been handed over: a baron
  fed his realm in full, sold what the granary still showed, bought land with the
  proceeds, and took a 30% civil war at rollover for a famine he had paid to
  avoid. `menu.feedStage` now commits through `World.FeedGiven` once the sequence
  is answered — a reconsider re-asks against the untouched granary — and the
  rollover's automatic `feed` runs only for a turn that never reached the stage
  (the AI's, or an abandoned one), gated on `TurnProgress.Fed`.

  **The Food Market's two defaults reserve a meal UNCONDITIONALLY — do not make
  them notice that this turn's obligations are already paid.** `trade_food`
  (`BRE.OVR 0x3792a`, unit offset `+0x8c7`) builds the sell default as a plain
  `Food − (people_food_need + forces_food_need)`, with no test anywhere for
  whether the food stage has run; the buy default is its inverse. Captures agree:
  `(1458; 1608)` and `(14,785,682; 15,279,399)`, each short of the max by a meal.
  IB's `FoodDue` in `menu.sellFoodMarket` matches that exactly.

  It reads like a bug once feeding moved to the prompt — the reserved meal has
  already been eaten, so the screen appears to hold back food the baron could
  sell — and it was "fixed" that way on 2026-09-17 and reverted the same day.
  After feeding, the meal it reserves is the NEXT turn's, which is the one thing
  standing between a baron who empties his granary on purpose and the famine
  this whole section is about. The two helpers are named in
  `scripts/bre-semantic-names.json`: `people_food_need` is population at record
  `+0x62` × Real48 1.5, `forces_food_need` sums held and market-escrowed units.

  **The stage's two shapes differ in more than the market.** `cap/eots-ibbs-01.cap`
  carries 130 silent turns and 8 market ones, and they print differently:

  | | silent (covered + Auto-Feed on) | market |
  | --- | --- | --- |
  | after `N Gold paid.` | `N units of Food consumed.` | a **pause**, no blank line |
  | then | a blank line, then the pause | the Food Market, then the two obligations |
  | then | the bank | the bank — **no** "Food consumed." line, **no** second pause |

  So the summary line belongs to the silent path alone: on the market path the
  player has just answered both obligations by hand, and BRE goes straight on.
  The line has exactly ONE reference in either binary
  (`run_player_turn__branch_0821`, BRE.EXE 0x3c81) and both market routes jump
  past it — `jmp 0x3d29` from the short branch at 0x3c6f and from the
  Auto-Feed-off branch at 0x3c7e — so it cannot print there.

  **The pause belongs to the auto-pay summary, not to the food stage.** All 22
  auto-pay market turns across two captures pause between `N Gold paid.` and the
  market; the one turn that pays maintenance BY HAND goes straight from the
  Queen Royale prompt to the market with no pause at all (`cap/kd3-01.cap`).
  Paid by hand, every figure was read as its prompt was answered, so there is
  nothing waiting to be read. IB printed the summary on both paths and paused
  before neither until 2026-08-29.

  **Nobody emigrates.** BRE has no starvation attrition at all — the three
  penalty bytes are the whole of it. IB's own 70/80/10 reconstruction, which also
  drove 10% of the population out, is removed. breins.txt agrees on direction:
  *"Without food, morale and public support will [decline]"* — and says nothing
  about people leaving.
- **Land market:** you may buy at most **500 regions per turn**, and the
  per-region price rises as you own more (about 1,100 coins/region when you hold
  only 2). Land is also **finite**: see Daily Land Creation below.
- **Daily Land Creation — a PER-EMPIRE allowance (BINARY-VERIFIED).** A realm may
  only buy land its own allowance covers, and each purchase draws that allowance
  down; every daily maintenance grants `Config.LandPerDay` more. When it is used
  up the original answers *"No land is available at this time."*

  It is **not** a shared planet-wide pool. `BRE.OVR 0x12D30` bounds a purchase
  against a field at `+0x331` on the **empire** record (the same record that
  holds gold and popular support), and `0x12EF9` subtracts the number bought
  through the sub-32 helper. IB modelled it as one contested planet pool first;
  the disassembly disproved that, and the difference matters — a shared pool
  makes realms race each other for land, a per-realm allowance does not.

  IB had the config fields (`LandPerDay`, `InitialMarketLand`) since before this:
  editable in the Configuration Editor, shown on the Game Setup screen, and
  broadcast over inter-BBS — but **nothing read them**, so land was effectively
  infinite. That is why a beaten realm could rebuild faster than any war could
  take land from it; a 60-day bot game reached 267,000 regions with not one realm
  ever conquered. A new realm opens with `InitialMarketLand + LandPerDay` so it
  can expand on its first day.

  The Buy Regions screen's "You can afford N" is the least of gold, the day's
  region cap and this allowance, and a realm with none left is refused before
  the screen opens, both as the original does. Until 2026-10-28 IB offered the
  gold figure alone, so a realm short of allowance was offered regions the
  purchase then refused.

- **Loans** from the bank scale with how many regions you own.
- **Trade deals** can send gold from one player to another (used by teams
  to stack bank interest across many players).
- **Starting force** (one league): 50 soldiers and 2 commanders, plus 2
  regions. Unit terms seen in guides also include tanks, "commanders," and
  "missile bases."
- **Starting food:** about 30,000 tons; a new empire uses only ~1,000 per
  turn early on.
- **Tax cap:** you can raise tax to about **39%** before you start losing
  popular support (people leave). Low tax (2–5%) maximizes population
  growth.
- **Emperor gifts:** a very small realm (e.g. one left at 2 regions)
  receives daily gifts — stolen coins from the Emperor or free military
  (e.g. thousands of tanks). It enables a "quit and idle" fast-start exploit.
  (This entry used to cite the original's "Gold for being" award text as
  corroboration. That string belongs to the Planetary Master's daily share of
  the Queen's purse — see its own section above — and says nothing about
  gifts to small realms, which are still unverified.)
- **Investment** is a separate, higher-return option than bank interest,
  but it ties money up until a set time (e.g. ~24 hours). Bank interest
  (~1%/turn) applies to money on hand *while you play*.
- **Registered-only:** in the original, bank interest, loans, and
  investments only work in the registered (paid) version. Not a constraint
  for our clone, but it explains why some guides note "registered only."
- **Technology regions** give gradual, game-long improvements (no discrete
  "discoveries"): lower maintenance on regions/military/SDI and rising
  economic and military efficiency over time.

### Banking and investments (from the binary strings)

The bank menu (BRE "Crazy Gold Bank", IB "Goldie Luck's Bank"):

- **Cash Relief / Loans**
- **Deposit Funds**
- **Withdraw Funds**
- **Investments**
- **List Investments / Loans**
- **View Bank Rates**

- **Savings** earn the *Bank Interest Rate* on gold in the bank. BRE-faithful
  (config-help verified): the knob is "interest the bank gives in **10 days**", so
  `InterestRate/10` is the **daily** rate (config 50 → **5.0%/day**, shown in View
  Bank Rates), credited "at the end of each turn" — so per turn it is the daily
  rate spread across `TurnsPerDay` turns: `Bank × InterestRate / (1000 ×
  TurnsPerDay)`, **rounded** to the nearest gold (binary-verified,
  `process_end_of_turn` +0x16be: BRE takes `Round()` of that quotient, so 199
  gold at 5.0% over ten turns earns 1). IB truncated it until 2026-09-24. (This replaced IB's old flat ~1%/turn, which compounded to a much
  higher effective daily rate.) With the **Deposit gold at End of Turn**
  preference on, the deposit is banked *before* that turn's interest is credited,
  so the turn's takings earn on the turn that made them. The next pirate raid
  is rolled at the start of the next turn, so banked gold is out of the raiders'
  reach.
- **Investments** are term deposits (like bonds): you choose an **amount**
  and a **number of days** — **2 to 10 days** (`MinInvestDays`=2, `MaxInvestDays`=10,
  live-BRE-verified: the bank prints "There is now a 2 day minimum on
  investments." and prompts "…invest for? (2; 10)"). A term over 10 is
  corrected to 10 on screen and a second Enter commits it, BRE's input helper's
  clamp-and-confirm; a term under 2 (0 or 1) **cancels** back to the bank menu
  with nothing invested (`run_bank`, BRE.OVR 0x394eb). IB matches both; it used
  to raise 1 to 2 silently (#291). The gold is **locked**, and
  it **matures on a future date**, returning principal plus interest at the
  current **Investment Rate**, **compounded daily** (live-verified: 1000 for 2
  days at 5%/day returns 1102 = 1000·1.05²). Before confirming, the bank shows
  "Returns expected to be approximately N gold. Accept? (Y/n)"; on accept it
  reports "Investment will be returned on MM/DD/YYYY." The list view shows
  columns: Date / Investments / Loans Due; its layout is in
  `docs/dev/bre-screens.md`.

  **BRE does not store investments individually at all.** The empire record
  holds day slots, one 32-bit figure per day from today (slot 0) to ten days
  out, at `+0x2c1` (eleven slots; read 2026-09-24 from `run_daily_maintenance`,
  BRE.OVR 0x8c3b-0x8df3, which shifts all eleven down a day). `run_bank` adds
  an investment's computed **return**, not its principal, to the slot for its
  maturity day (0x397d6), so investing twice against one day merges the two.
  That is also why BRE's cap is on the *returns maturing on one date*: it is the
  unit its storage uses. The **day-slot array at `+0x2f5` is the LOANS**, not
  the investments (an earlier reading here had it the wrong way round): `run_bank`
  adds a loan's compounded total to it (0x39084) and sums slots 0-10 of it into
  the loan ceiling (0x38c44); the daily shift touches a twelfth slot, `+0x321`,
  that nothing writes.

  **A day's returns are paid a share per turn**, binary-verified. At daily
  maintenance whatever the last day's turns did not pay goes into a hold at
  `+0x2ed`, kept in **thousands** (so up to 999 gold of it is lost); the slots
  shift, and one loop over all eleven slots (BRE.OVR 0x8c62-0x8e09) pours the
  hold into each in turn, today first, up to the two-billion date limit, so
  what today cannot take goes onto later dates and, at the end, the new tenth
  day. The per-turn share at `+0x2f1` is set to slot 0 over the
  turns per day, truncated. Each turn played then pays that share into gold in
  hand after the income lines (`process_economic_production`, BRE.OVR
  0x34b83), which is why a capture shows the same figure on every turn of a day
  (`cap/eots-ibbs-01.cap`: 14,699,020 on all ten). A day with turns left
  unplayed carries their shares into the next day through the hold. The List
  screen shows today's slot as "Today" and the hold as "In Hold". IB paid the
  whole day's returns at maintenance until 2026-09-24; it now keeps
  `InvestDue`, `InvestShare` and `InvestHeld` and pays each share into gold in
  hand at the start of a turn, where a loss to the money cap is shown under the
  Spending menu.
  Until 2026-10-11 IB poured the hold into today only and kept the rest, so a
  realm investing every date to the limit saw it stuck In Hold for days; it now
  pours into the next ten dates as return-only `Investment` records.

  **IB diverges — deliberately, and it stays.** `Empire.Investments` is an
  unbounded slice of individual `Investment` records, each with its own amount,
  return and maturity day, so IB keeps them separate where BRE merges them by
  date, and the count has no ceiling. The per-date cap is still BRE's: IB sums
  the records sharing a maturity day. The slice is self-draining rather than unbounded in practice:
  `matureInvestments` (`internal/game/bank.go`) rebuilds it without the matured
  entries each turn, so its size is bounded by how many investments a realm
  makes inside a ten-day window.
- **Cash Relief / Loans** (#40) — term-based borrowing (`internal/game/loan.go`).
  You choose a **repayment term** of **1–10 days** (`LoanMinDays`/`LoanMaxDays`);
  a term of 0 **cancels** back to the bank menu with nothing borrowed, as BRE's
  `run_bank` does (BRE.OVR +0x0778), where IB used to raise it to 1 silently.
  Otherwise the bank shows the **rate** ("The loan rate will be X% per day, totalling Y%
  overall") and a **ceiling** ("We will provide up to N gold"), then you borrow
  up to it and **owe the compounded total on the due date** ("You owe N gold in D
  Days."). Loan math is **live-BRE-verified**: daily rate = `8.0 + 0.2·days` %
  (`LoanBaseRateTenths`/`LoanRatePerDayTenths`; 2d→8.4, 5d→9.0, 10d→10.0),
  compounded daily (1000@2d=1175, 616@5d=947, 500@10d=1296).

  **The ceiling is binary-verified** (`run_bank`, BRE.OVR 0x38648-0x38973; read
  2026-08-23). It is a *discount*, not a multiple, which is why the earlier
  sampling "would not fit" — nobody had varied the term:

      base    = 10 x min(netWorth, 10,000,000)          { net_worth, 056d:0f43 }
      base   -= each of the realm's eleven loan day slots
      base    = min(base, 2,000,000,000 - outstanding)
      ceiling = trunc( base / (1 + dailyRate)^days )

  So the bank sizes what the realm will **owe at maturity** rather than what it
  takes now, and a ten-day term offers well under half what a one-day term does.
  Net worth stops counting at ten million, so the richest realm in the game
  borrows against the same headroom as a merely rich one. IB implements all of
  it, clamping against `World.MoneyCap()` where BRE has a flat 2,000,000,000 —
  the same figure.

  **One part still diverges.** BRE's daily rate is
  `max(investRate, savingsRate) + 30` tenths, plus `2 x days`, reading two config
  words through `max_i32`; IB has a constant `LoanBaseRateTenths = 80`, which is
  that expression on a board sitting at 5.0%. A board whose sysop moved either
  rate would see a different loan rate than IB gives. Not built yet. Both
  rates are held in tenths of a percent in IB as in BRE, so it is now a direct
  swap; the overdue growth below already reads them that way.

  **Collection is binary-verified** (2026-09-24). BRE keeps loans in day slots
  (`run_bank` adds the compounded total to the slot for its due day), and on the
  due day the slot becomes what the bank is collecting — IB's `Empire.Debt`.
  Nothing is taken at maintenance. Instead, at the start of each turn played,
  after the income lines (`process_economic_production`, BRE.OVR 0x34ca3), the
  bank takes `min(installment, owed, gold in hand)` from **gold in hand only** —
  never savings — and prints the amount in red. `run_daily_maintenance`
  (0x8e0c-0x8fe1) then, each day:

      owed        = trunc(owed x (1 + (max(investRate, savingsRate) + 60) / 1000))
      owed       += every loan falling due today
      installment = max(owed / turnsPerDay, 100)

  So the unpaid remainder grows 11.0% a day on a board at 5.0%, a full day of
  turns clears all but the rounding, and the floor of 100 finishes a small
  remainder in one turn. There is **no default, no penalty and no loss of
  support** — the "late payments will incur additional penalties" warning is
  the growth. IB matched none of this until 2026-09-24: it took the whole sum
  from gold then savings at the due date, added a 25% penalty, cut support by
  10 and grew what was left 10% per TURN.

  Two IB differences remain. IB grows the balance in integers, where BRE
  multiplies in reals: BRE can land one gold lower when the exact product is a
  whole number. BRE's `Trunc` raises a runtime error past 2^31; IB holds the
  balance at the money cap. And IB lets a baron pay early from Cash Relief,
  which BRE's bank has no option for.
- **The Investment Rate floats** — each daily maintenance updates it.
  **Binary-verified** (`run_daily_maintenance`, BRE.OVR 0x9008-0x92ab, read
  2026-09-24):
  - Each living realm's returns due today are cut to whole millions, summed and
    divided by the number of realms. The average picks the day's step, bounds
    inclusive: 0-25 million **+0.3**, 26-65 **+0.2**, 66-125 **+0.1**, 126-200
    hold, 201-1,200 **-0.1**, 1,201-1,600 **-0.2**, 1,601-2,000 **-0.3**
    (`InvestRateSteps`). Light investing raises the rate; heavy investing lowers
    it.
  - Two rails override that step: below **half** the Standard Investment Rate
    (integer half) the bank raises the rate **0.5**, and above **one and a half
    times** it the bank lowers it 0.5 ("In order to control collapsing /
    skyrocketing …"). There is no random step and no hard band; only a rate
    below zero would be held at zero.
  - A move of 0.2 or more makes the news; 0.1 moves post nothing.
  - With **Steady** on, the rate is pinned to the Standard rate and none of the
    above runs.
  - Under IB's Full Bank Start (see New-player start), each new realm's returns
    count toward that average like any other, so the rate falls while new
    realms join.
  - Separately, the Queen occasionally raises or lowers the rate by 1% as a
    random event (BRE.OVR 0x4f282). **IB does not have this event.**

  **IB holds the rate in tenths of a percent per day** (`World.InvestRate`),
  which is the unit BRE works in throughout: the Standard Investment Rate knob
  states the return over ten days, so its default 35 is 3.5%/day; the
  Investments screen quotes two decimals ("5.00%") and View Bank Rates one
  ("5.0%"). IB used its own rule until 2026-09-24 — a 0.5 nudge on a flat
  5-million total plus a random step, clamped to 3.5%-10.0% a day — and none of
  that was in the binary. The rails keep a live rate at or above 14 tenths
  (1.4%) on a board whose Standard rate is 35, and no more than 0.3 above one
  and a half times the Standard rate. IB held the rate as a whole percent until
  v0.0.4; a save from before then is converted on load when its rate is 13 or
  less (`EnsureInvestRate`). An old rate of 14 to 25 cannot be told from a live
  one and loads as it stands, and the rails lift it within days.
- **Loans**: you borrow gold at a stated loan interest rate ("The loan rate
  will be N% interest overall"); loans appear in the list with a due date.
- **Undermine Investments** is a covert op that damages a rival's pending
  investments.

Longer terms and higher rates mean bigger returns, but the gold is locked
until maturity — the strategy guides exploit this heavily (invest in
staggered tranches so one matures each day).

## New-player start

A new player sees `Welcome to <board>` / `Barren Realms Elite`, then the
new-player intro text (`NEWPLAY.TXT`), then the naming step titled "Name
Your Empire" with the prompt `Name your Realm:`. A name must have at least
3 letters/numbers and must not match another player; otherwise: "Your
empire name is invalid…". The player is then asked "Would you like
Instructions?" (`BREINS.TXT`). Our clone reproduces the naming prompt, and
**deliberately loosens the rule**: it asks for three VISIBLE characters
rather than three letters or numbers, so a name drawn entirely from CP437's
block and line-drawing glyphs is accepted (#151). Control characters are
refused outright — an escape in a realm name would move the cursor on every
screen that lists it.

**IB adds a Welcome menu before the naming step (#28), where the original asks
its one Instructions question afterward.** It stands between the first-run
language picker and `Name your Realm:`, styled like the opening menu, and
carries Create Realm, Show Instructions, See Scores, Game Setup, Help, and — in a
league — InterBBS Scores and Travel Times. Enter takes Create Realm; Quit ends
the visit with no realm created, which is why the caller is asked rather than
dropped straight into naming. Travel Times is there because it is the one list
of every planet in the league: InterBBS Scores leaves out a planet until its
scores arrive.

The reason it is a menu rather than a screen: what a newcomer needs before
committing is the board's own rules — turns per day, protection, the caps — and
those live on Game Setup, which a player otherwise met two menus in and a realm
too late. Every item reuses the action the opening, System or Interplanetary
menu calls, so nothing here is a second rendering of an existing screen, and
each reads the world rather than the caller's empire, which is what lets them
run before one exists.

**Deliberate divergence: Full Bank Start (IB's own league setting, off by
default).** When on, a new realm is founded with its savings at the money cap
and investment returns at the per-date limit on ten dates: today and the next
nine. Today's are paid a share per turn from the realm's first turn, the same
as returns that matured at that morning's maintenance. Every realm founded
gets it, whatever the game day, including one founded again after its first was
destroyed. Those returns count toward the average that moves the floating
investment rate (Banking and investments), so the rate falls while new realms
join; Steady Investment Rate stops that. The original has no such setting.

**Deliberate divergence: Starting Regions (IB's own league setting, default
15, maximum 20,000).** A new realm is founded with this many regions, split in
the original's 2/5/5/3 Agricultural/Desert/Mountain/Coastal proportions by
largest remainder (10,000 gives 1,334/3,333/3,333/2,000). Its troopers, food and
gold scale by the same factor (n / 15, truncated), so gold income keeps the
original's ratio to region upkeep: about 3.75 to 1 at Medium maintenance.

People do not scale with the land. Population capacity includes a fixed base of
50 that is a large share of it at 15 regions and almost none at 10,000, so
scaled people would open a large realm 39% over capacity, losing people from
its first turn. Instead a realm opens at the share of capacity the original's
start holds, 2,000 of 2,436, and grows: 787,392 people at 10,000 regions. The
same base gives a large realm more food to spare than the original's start.

The day-one land allowance does not scale: it is market supply, not part of
the realm. A value outside the bounds is held to them when the config is loaded
or a league ruleset is applied. At 15 the start is the original's exactly. The
original has no such setting.

## Computer barons: retired in v0.2.0

A baron is an empire with an empty `Owner`, played by `aiPlay` at daily
maintenance. Up to v0.1.2 a sysop seeded them with the `AICount` config field or
injected them later with `-add-ai`. Both are gone.

The reason is diplomacy. A baron answers a treaty offer from a fixed table keyed
on its personality (`aiAcceptsTreaty`), reads no mail, holds no grudge and
coordinates with nobody — and there is no treaty in the set that ends a war, so
a player under attack by an aggressor baron has no way out but force. Players
who know the original found that the way they play it did not work against one.
No accept table fixes that; an opponent that negotiates is a different program.

What remains, and where:

- **The AI code stays** (`internal/game/ai.go`, `ai_turn.go`, `balance_ai.go`).
  The three personalities and the sharp/dull economic split are unchanged.
- **`IB_ADD_AI=N` is the only way to seed one**, a development hook documented
  in `.claude/skills/ib-testing/`, not in the sysop manual. A populated planet
  is what a screen with rivals on it, a multi-day economy run and the score
  table are checked against.
- **A world saved before v0.2.0 loses its barons on its next load**, through
  `dropEmpires`, so their treaties and market escrow go with them. The planet's
  news names each one. The sweep runs once and records itself, so a baron
  seeded afterwards survives (`internal/game/retire_ai.go` — temporary, deleted
  a few releases on).
- **A league board never had them** and is unaffected. `IB_ADD_AI` still refuses
  one. A test asks for a separate kind there, the league test baron, with
  `IB_RIG_BARONS=N` (`internal/game/ai_league.go`). It has an owner handle, so
  its strikes and trades come home as a caller's do, and it takes one
  interplanetary action a turn by rotation: attacks, group attacks, terrorist
  ops, Special Operations, trade bids and deals, messages and SpyGuys.
- **A baron plays through the player's own `World` calls**, in the player's
  turn order (`World.StartTurn`, the four maintenance charges, the Food Market,
  feeding, civil unrest, then spending and the attack stage), so a rule enforced
  there binds it too. Its attack stage makes one attack a turn: a regular attack
  when favored, else (aggressors) an attack on a Full Defense Alliance partner,
  else a nuclear, chemical or biological strike, else a raid on the pirates
  (`ai_attack.go`). It also runs every covert operation, collects the Queen's
  refund, plays the lottery, specializes, funds SDI and sells surplus agents
  (`ai_extras.go`). These exist for test coverage, not for play.
- **`IB_AI_TRACE=<file>` logs each baron's decisions**, for debugging a test
  run (`ai_trace.go`).

Every mechanic below that names a baron still describes what the code does. It
describes a test world now, not a board's game.

## Realm slots: the planet holds 25, and a letter is a realm's name

**A planet holds exactly 25 realms, and each holds one permanent slot.** BRE
keeps its empires in a fixed 25-entry array and uses the letter that indexes it
as the realm's public identity: slot 1 is `A` and slot 25 is `Y`, with `Z`
reserved for "All" in the pickers. Three independent readings agree — the save
record's diplomatic relation row is 25 int16s, "one per empire letter A..Y"
(`docs/dev/bre-save-format.md`); each record carries an in-use marker (`+0x5d`,
-1 when free) rather than the array being packed; and its own config help says
"the normal maximum is 25" (`game/reset.hlp`). The rosters print the gaps: a
captured See Scores board runs `(A)`, `(B)`, `(E)`, and a captured Relations
table `[A]` then `[F]` (`docs/dev/bre-screens.md`).

IB matches all of it.

- **The slot is assigned once and never moves.** `Empire.Slot` is 1..25, and
  every screen that shows an `Id` or takes a selection letter — See Scores, the
  attack picker, the recipient picker, `-*Relations*-`, the letters a message
  records in `Message To  :` — reads `'A' + Slot - 1`. A realm keeps its letter
  however many neighbors die, are pruned, or join, and the See Scores board
  letters by slot rather than by rank, so its rows are not in letter order.
- **The id is parenthesised as BRE parenthesises it, and BRACKETED for a realm
  under New Realm Protection** — `[C]` against `(C)`, IB's own flag (#214). BRE
  brackets the id on `-*Relations*-`, which is left alone: brackets cannot mean
  protection on a screen where the original gives them to everyone, and it is a
  standings roster rather than a picker.
- **Creation is bounded by the slots, not by a separate count.** The lowest free
  slot is taken under the same world lock that checks for one, so two BBS nodes
  onboarding at once cannot both claim it. A caller arriving at a full planet is
  refused with a message and no realm is made. Before this (#144) nothing
  bounded the roster: the pickers stopped at 25 entries while the world kept
  growing, so a realm past the 25th could act on everyone and be acted on by
  nobody, in silence.
- **Callers and computer barons share the 25.** They live in one roster and one
  set of pickers, so barons take slots that callers then cannot have. This is
  history for a shipped game since v0.2.0 (see Computer barons, above), and
  still the rule on a test world that has seeded some.
- **Max Players Per BBS is a cap on CALLERS within that.** A sysop may seat fewer
  than the planet allows; 0 means "as many as the slots left", not "unlimited" —
  it never bounded the roster the pickers letter, which is half of what made #144
  possible on a default board.
- **A freed slot is reusable at once, and its next holder inherits nothing.**
  BRE does the same — delete the realm holding C and the next realm founded is
  lettered C — so this matches rather than merely being IB's own call. Observed in
  play; the original's purge loop is in the disassembly but its re-seeding side
  was never found there, which is why this was recorded as undetermined until it
  was simply asked about.
  Every removal path goes through one function, which forgets the departing
  realm's treaties, pending offers and market escrow. All of that keys on the
  realm's NAME, never on its slot, so nothing follows the slot to its next
  occupant. The one trace that outlives a realm is the letter an already-sent
  message recorded in its `To` field: a label written at send time, not a
  reference anything follows.
- **A slot is per-planet, and other planets show it.** Two realms on different
  planets can hold the same letter. A scores packet carries each realm's letter
  (`RemoteScore.Letter`), and every screen that letters another planet's realms
  uses it: the Send Message picker, the target lists for interplanetary attacks,
  Terrorist Ops, Special Ops and trade deals, the Spy Database, the target card
  before a strike, and Players by Planet (#332). An attack or a message still
  names its realm on the wire, and the letters in a delivered message's
  `Message To  :` are stamped by the board that receives it.
- **One rule covers a far letter that is missing or wrong (IB's own).** Scores
  saved by an older release can have no letters, and a faulty board can send a
  bad or repeated one. `RemoteBoard.LetteredScores` settles it for every screen
  above: a realm keeps a good letter that no realm before it in the packet
  claimed, and the rest take the lowest letters nobody claimed. So each realm
  has one key and each key one realm. The result is never stored, so the next
  scores packet corrects it.
- **A world saved before slots existed gets them on load**, in the saved order —
  which is the order the letters used to come from, so a live board's players
  keep the letters they know. The pass is idempotent, so a reload never
  renumbers anyone twice. A world that had grown past 25 keeps its callers ahead
  of its barons and drops whatever is left over, which was addressable by nobody
  in any case.

### Preferences belong to the player, not to the board

The Preferences toggles — the three Visit-menu skips, Enter-exits-BUY,
end-of-turn deposit, Auto-Pay Maintenance, Auto-Feed, and IB's own Show Waste
Decon Prompt and Auto-Pay Decon — are one player's own settings, held on
`Empire.Prefs`.

BRE keeps them the same way, and the disassembly says so outright rather than
the manual: the Auto-Pay flag is read as `cmp byte [es:di+0x339],0` with `es:di`
on the empire record (see "Auto-Pay Maintenance bypasses itself" above), so the
preference is a field inside the player, at record offset `+0x339`.

IB held all seven on the `World` until this was corrected, which made them the
board's: every caller on a BBS shared one set, and each player's choices
overwrote the last player's. The world-level fields survive as migration input
only — `World.EnsurePrefs`, run from `store.repair` on every load, copies them
onto any realm that has not got its own yet, so a board that upgrades mid-game
keeps the settings it was playing with.

Defaults for a new realm are IB's, not BRE's: BRE opens with the three Visit
menus and the two buy/deposit toggles on and the two automations off, so an
untouched realm walks through every optional menu and answers the same
maintenance and food prompts by hand each turn. IB starts with the walk-through
menus off and the automations on.

### Renaming a realm (IB's own; BRE has none)

A realm may be renamed **once**, from the Preferences menu, and never again.
The item is listed from the start but refuses while the realm is under either
protection — a realm nobody may touch should not also be able to shed the
name its rivals know it by — and disappears from the menu once the rename is
spent. `Empire.FormerName` holds the previous name and is what makes it
once-only. The planet is told in the news.

The realm name is an identity key as well as a label, so `World.RenameEmpire`
rewrites every reference in the same transaction:

- treaties (re-sorted, since the pair is held in canonical order)
- the covert queue
- market listings and market proceeds
- treaty offers
- barter offers
- local mail senders
- bribed-agent lists
- `ExposedFrom`
- the Planetary Master fields

Prose already written —
events and past news — is left alone: it records what was said at the time.

What cannot be rewritten is what has already left the board, and two things
cover it:

- **Committed interplanetary forces find their way home regardless.**
  `InFlightStrike` and `GroupAttack` record their contributors by
  `Empire.RealmID`, not by realm name.
- **A packet addressed to the old name still lands.** `remoteTarget` and the
  inbound trade path resolve through `FindByNameOrFormer`, so an attack,
  message, recon request, special op or market bid sent before the rename
  reaches the realm. The old name is also held against re-use for as long as
  the realm lives (`RealmNameTaken`), so no second realm can take delivery of
  it.

Other planets see the new name from this board's next score export
(`ImportBoard` replaces a board's snapshot wholesale, so no ghost row is left),
which is the same packet round trip every other cross-board fact takes. **They
are told, too** (#235): the score carries `FormerName`, and each receiving board
posts the rename to its own news. A sysop's rename travels the same way in
`PriorNames` (#321), which carries the newest four. It posts it once — `Empire.FormerName` is kept
for the life of the realm and so rides in every later export, so the bound is the
snapshot being replaced. The news is filed only while that snapshot still held a
realm under the old name, which is true of exactly the import that carries the
change across. A board that joined the league after the rename says nothing,
having never known the realm by the old name.

### Sysop edits to a player (`-players`, BRE's `VIEW`)

The original's `VIEW` command lists the players and, for one of them, changes
the caller's user name, changes the empire's name, or deletes the empire behind
a confirmation. IB's `-players` does the same three (#161). It is a command-line
mode, as BRE's is: sysop work, and two of the three are things no player may do
to themselves. Each edit is one locked transaction — lock, re-read, apply,
save — and the prompts run outside the lock, so it is safe to run on a live
board without holding a caller's turn up.

**The interface follows `manage_players` (`BRE.OVR` 0x405a).** BRE browses one
realm per screen: the up and down arrows step through the roster, a letter A-Y
jumps to that realm, ESC leaves, and RETURN opens an action prompt reading
`Delete Empire, Player Name, Empire Name, or Quit?` on the keys D, P, E and Q.
A delete asks `Are you sure?` and takes only Y; a rejected name draws
`Invalid Empire Name.`; an empty roster is said in words rather than drawn as
an empty table.

IB keeps the realm LETTER as what a realm is picked by, the four keys, and
their order. Two deliberate divergences: the arrow-key browse is not
reproduced, since this mode reads a pipe as readily as a terminal and prints
the roster as a table; and BRE's `E` for Empire Name is `R`, because a realm is
what IB calls the thing on every other screen.

- **Change the realm name** — `World.SysopRenameEmpire`, the same rewrite the
  player's rename performs, without the once-only limit or the protection bar.
  The old name goes to `Empire.PriorNames` rather than `FormerName`, so a name
  changed FOR a player does not spend the rename that is theirs to make. Both
  fields take delivery of packets addressed to an old name and both are held
  against re-use; `PriorRealmNames` is what every lookup walks.
- **Change the caller name** — `World.RenameOwner` re-keys the realm to a
  different BBS handle and repoints everything stored under the old one: group
  attack contributors, strikes and bids away on another planet, the Gooie
  Kablooie's builder, and every realm's Coordinator vote. The incoming
  weapon's builder is NOT touched — that handle belongs to another board.
  Nothing needs holding for a packet in the air, unlike a realm rename: every
  interplanetary answer is matched to the local record it belongs to by id, and
  the handle is read off that record rather than off the packet.
- **Delete the realm** — `World.RemoveEmpire`, the path Abdicate takes, which
  already forgets the realm's treaties and market position. The caller may
  build fresh at their next login.

## Turn structure

Turns per day: 10 (config; BRE's own default is 8). New players get protection
turns at the start (config: 15). A turn walks through a sequence of menus:

1. Status screen
2. Payment / food market
   - then, with no screen of its own, the civil-unrest step: the turn's morale
     penalty lands, low morale deserts, a filed civil war is spent
     (`resolve_civil_unrest`, `BRE.EXE 0x3d40`; IB `World.ResolveCivilUnrest`).
     BRE prints the civil-war and desertion lines from that routine, and IB
     prints its own there too, pausing once when there is anything to report.
     Until 2026-09-25 IB held them for End of Turn Statistics.
3. Covert operations (shown only when the step is enabled in Preferences and
   the player holds at least one covert agent — a fresh realm starts with none)
4. Bank — opened automatically, with no yes/no prompt in front of it
   (`run_player_turn` calls `run_bank` at `BRE.EXE 0x3d81`, between
   `enter_covert_operations_menu` and the Spending menu; the menu is drawn
   unasked right after the food line in `cap/kd3-01.cap` and
   `cap/covert-menu-20260817.cap`). The manual-maintenance path additionally
   asks *"Do you wish to visit the Bank? (y/N)"* before the upkeep prompts, so a
   baron short on hand can draw savings first — that is a second, earlier visit,
   not this one.
5. Spending (buy military and regions)
6. Attacks
7. Trading
8. Interplanetary operations (multi-BBS games only)
9. Messages
10. System menu (tax rate, industrial output, skip menus)

Diplomacy and Change Production were pre-turn stops in earlier builds; they now
live on the System menu (#70).

If a player is cut off mid-turn, they resume where they left off.

**Mail arrives at the head of a turn, unasked.** In BRE the recap runs straight
into the inbox: each message is drawn in its box and read on one keypress
(`[R]eply / [D]elete / [I]gnore / [Q]uit`), and an empty inbox prints *"You have
no messages."* in that same spot. There is no count line and no "read them now?"
gate — IB had both and dropped them. Two deliberate differences remain:

- **IB re-checks each turn, BRE once per play.** Another node can deliver mail
  while a session is in progress (#3), so a later turn opens the reader again;
  it stays silent on an empty inbox so the line is not repeated all day.
- **Enter does nothing at the message prompt.** Every other prompt in the game
  treats Enter as the default, which here would skip an unread message for a
  player holding Enter through the pre-turn stops. Only R/D/I/Q act.
- **An inbox holds at most `MailboxMax` (50) messages**, local and
  interplanetary together, the owner's sent copies included. When a new one
  arrives in a full inbox, the oldest sent copy goes first, and only when there
  is none the oldest message received. The losses are tallied and reported as
  ONE recap line, `Mailbox full, deleting message from <date>.` or `Mailbox
  full, deleted N messages, the oldest from <date>.`, with the date on the
  reader's clock: a line per message would let a flood of mail at an absent
  player grow the world file after all. A copy sent into an inbox full of mail
  received is simply not kept, with no notice. IB's own bound, so a mail-bomb
  cannot grow the world file.

Box geometry, measured from a live capture: a 76-column top rule carrying the
date and time, and a short 41-column rule under the From/To headers (it does not
span the box). Colors are in `docs/dev/bre-screens.md`.

**Sending: the recipient picker addresses a LIST, not one realm.** BRE's
`(A-Y,Z=All,?=List) Send to:` prompt toggles: each letter adds or removes that
realm, `Z` toggles the whole `A`..`Y` range at once, `?` prints the roster and
re-draws the prompt, and **RETURN closes the list** (empty = cancel). Anything
else is ignored silently, the caller's own letter and dead slots included. One
composition then goes to every selected realm, and every copy carries the same
`Message To  :` letters in letter order — which is what the boxed capture's
`Message To  : ABCE` is. Verified against the selection routine at `BRE.OVR`
0x1b65e and its per-letter toggle at 0x1b575; layout and colors are in
`docs/dev/bre-screens.md`. Two consequences worth stating outright:

- **`Z` does not send.** It only marks everyone; the message is not composed
  until RETURN. IB used to treat `Z` as a one-key "all" that jumped straight to
  the editor.
- **A picker letter is the realm's world SLOT, not its row number**, so a dead
  realm or your own leaves a gap in the lettering. That is the same letter
  `Message To  :` records, and the same one the `-*Relations*-` roster shows.

Editor: 20 lines under a 68-column ruler, `/S` save, `/A` abort, `/C` clear.

**Replying to local mail asks who the reply goes to** (`BRE.OVR` unit 0x1d75d:
the tests sit at +0xe02, +0xeb7 and +0xf13). `R` asks `Public Reply, Author
only, or Select Destinations?`, keyed `P`/`A`/`S`; Enter and any other key do
nothing. `P` addresses every living realm on the original message's address
except the reader, so a reply to a message sent to everyone reaches everyone on
the board; `S` opens the same picker as Send Message. **The author is added
after every answer** (+0x10fc), so `S` with nobody picked is a reply to the
author alone. Local mail stays on this board whatever the answer; interplanetary
mail asks its own two-way `Public Reply?` instead (below).

**IB checks the address by name where BRE checks the letter (IB's choice).**
BRE sends a public reply to whoever holds each letter today, so a realm given a
swept realm's letter receives replies to mail it was never sent. IB records the
realm names with each message (`Message.ToNames`) and matches those, following a
rename. Mail stored before that field existed falls back to the letters.

**After a reply is sent, IB asks `[D] Delete or [K] Keep original message?`**
about the message answered; Enter keeps it. BRE asks nothing. A reply abandoned
in the editor asks nothing either, and the message stays.

**The sender keeps a copy of everything they send (IB's own; BRE keeps
nothing).** Send Message, a reply, and every interplanetary message file one
copy, read from the Messages menu's **View Sent Messages** (`V`) and nowhere
else: Read Messages, the stop on choosing Play Game and the stop at a later turn
show received mail only. Copies share the inbox's 50-message limit, and a full
inbox gives them up before any mail received (above). `Message To  :` shows the letters of a local address, or the names of an
interplanetary one: the planets, `CO @ <planet>` for a Coordinator, or
`<realms> @ <planet>`. Replying to a local copy asks who to send it to, as Send
Message does; replying to an interplanetary copy does nothing. A planet-wide
message to the sender's own planet reaches them as received mail as well. Copies
stay on the board and are never sent in a packet.

**The Messages menu's Event Log (`E`) is the "since your last play" recap, on
demand (IB's own).** It shows the same entries the recap shows on choosing Play
Game and consumes them the same way, so Play does not show them again. The item
is dimmed when there is nothing to show, and carries the number waiting as
`(n)` otherwise.

**The System menu's Terrorist Ops (`O`) holds the terror ops a realm was not
part of (#384)**, in an inter-BBS game: those its planet's other barons sent,
told when each comes home with how many agents got through and were caught, and
those other planets sent against its planet's other realms. It shows them as the
recap shows events, clears them, and carries the number waiting as `(n)`. A
realm keeps at most 100 unread (`MaxTerrorReports`), dropping the oldest.
A neighbor learns no more than the target: nothing of a spy that got in or of an
op stopped by New Realm Protection, and the sender only when agents were caught.

The Spending menu's System Menu item (`*`) carries the two counts added
together as `(n)`, Terrorist Ops' only in an inter-BBS game. Messages, on
both the System and Entry menus, carries the Event Log's count plus the received
mail still waiting (mail this session has not ignored), and Read Messages the
mail alone.

### The game clock, and days nobody played

The world keeps two dates. `LastMaintDate` is the **game clock** — the day the
game believes it is, and the date stamped on the news masthead and on every
inter-BBS packet the board files. `LastMaintRun` is the real date maintenance
last ran, and is what keeps several callers logging in on one day from running
it several times.

The clock tracks the real calendar. A day that passes with nobody logging in is
simulated on the next login: land and turns accrue, the AI barons take their
turns, investments mature, and each day's news rolls the day before it out of
view, so a player returning after a week reads one day of news rather than
seven. **No scheduled task is needed for this** — every login runs daily
maintenance inside its own transaction (`internal/play`). `-maint` from a
nightly job is still worth running on a board with real callers, because it
moves the work off a caller's login, but a board that never runs it no longer
falls behind.

The clock **must not** be allowed to lag, which is why this is not left to the
sysop's cron. A board a few days behind reports its scores, news and battles to
its league under a day the league has already passed. Until 2026-09-08 the
clock advanced at most one day per call, so a night the board was down cost a
day that nothing ever gave back, and the gap only grew.

`GameDay` counts maintenance runs, so catching up keeps it level with the
calendar: a board played twice a month reaches game day 60 on the same date as
one played daily. Games (`Config.GameLength`) are counted in game days, which
is why this matters to a league — a board that fell behind used to reach the end
of a game later in real time than an active one. `GameDay` was never out of
step with the game clock; the two lagged real time together.

**There is no ceiling on a catch-up.** `MaxCatchUpDays` is the knob and it is
set to `0`, meaning no cap; a day the game skips is a day the board's league
played without it. Simulating one day measures at about 0.7ms and is flat in the
number of realms, so even a board dormant for a year catches up in a quarter of
a second — well inside the login's exclusive lock. Setting the constant above
zero would cap the catch-up and snap the clock to today, losing the days beyond
it but never the date.

## Menu fidelity vs BRE

IB's menus match BRE's layout, item order, and hotkeys where practical (#17 menu
audit, verified live with `tmux capture-pane -e`). A few places diverge on
purpose:

- **Number formatting is locale-aware.** Prices and totals use the selected
  language's thousands separator (comma for English, `.` for German, space for
  Russian; see `groupSep`), so a column won't always read exactly like BRE's
  English, no-separator figures.
- **Menu label/column widths flex for translations.** German/Russian labels differ
  in length from English, so column widths can't be pinned to BRE's exact English
  spacing.
- **The Sell menu omits HeadQuarters.** BRE lists it and refuses the sale ("you
  cannot sell your headquarters!"); IB simply doesn't offer an option that always
  fails.
- **Set Industries / Change Production keeps the current % on Enter.** BRE walks
  each unit with a suggested value of **0** (pressing Enter zeroes it), so a stray
  Enter wipes the allocation; IB suggests the unit's **current** % instead, so Enter
  leaves it unchanged. Both cap the running total at 100% via a shrinking max (the
  remainder becomes gold). The order and per-unit prompt otherwise match BRE.
  IB then **redraws the table and pauses** rather than printing a line saying the
  percentages were updated: the new figures are the confirmation, and the rows the
  walk stopped short of show their own zeros. Whether BRE redraws here is not
  established — the capture in `docs/dev/bre-screens.md` ends at the prompts.
- **The picker can address all allies.** On top of BRE's letters and `Z`, IB
  adds `*`, which toggles every realm the sender holds a standing treaty with, of
  any type (Enemy is a relation, not a treaty, so an enemy is never included).
  The key is offered only while they hold one, and it marks the allies on the
  same list — RETURN still closes it, so letters can be added or removed after.
- **Diplomacy is on the opening menu as well as System.** BRE lists it under
  System alone.
- **Buy Regions tells a player who arrives at a limit why nothing can be
  bought**, gold or the day's region cap, and closes. What BRE does for that
  player has not been captured. After a purchase that leaves nothing more to
  buy, IB returns silently to the Spending Menu as BRE does (see "Regions buy
  screen" in `docs/dev/bre-screens.md`); this note said BRE asked again until
  2026-10-28.
- **About lives in the Help browser** (keyed `A`), not on the Game/System menus,
  so `I` stays BRE's InterBBS Scores key.
- **Menu items carry a 2-space left margin** where BRE's start at column 0 — a
  minor deliberate layout choice, kept because it applies uniformly across every
  menu and reads cleanly in a terminal.
- Otherwise the region-type order (Buy Regions), the unit rows, the Price/Owned
  column colors, and the hotkey layout follow BRE.

## Elimination and restart

An empire is destroyed when its people or land reach zero (from an attack, a
weapon, or starvation). A destroyed empire is removed from the game — its owner
cannot keep playing it. As in BRE, the player builds a **new realm the next
day**: on a later day's login they are prompted to name a new realm (it need not
be the old name) and start fresh under the same handle. Voluntary abdication
works the same way.

**Abdication asks ONE question** (`confirm_end_game`, called from the System
menu): "Are you POSITIVE you wish to erase your empire?" — yes signs off and
**ends the session**, no answers "Glad you changed your mind!" IB matches both,
ending through `session.End` the way an elimination does, though its sign-off is
IB's own wording rather than the original's two lines. **IB also posts a planet
news line** naming the realm that abdicated (`World.Abdicate`). The original
posts none: `confirm_end_game` only zeroes the realm's people and units, drops the
player's queued records and its diplomacy, and signs off, and
`game/news.dat` has no section for it. IB adopted the shape in
2026-08-23; it had asked the player
to retype their realm name, which is not the original's and rested on the
mistaken idea that realm names are typed somewhere. They are not — every picker
in the game (attack target, message recipient, diplomacy) selects by Id letter,
which is also why the realm-name rule is about a name being READ rather than
typed.

**BRE deletes the record, and it does it at daily maintenance — never in the
attack.** Read from a disassembly of the original: the attack resolver
(`BRE.OVR 0xef90`) that crushes a realm only moves its land and surviving
military to the winner and files the news; it leaves the loser's record in place,
holding zero regions. The record is collected by the daily-maintenance sweep
(`BRE.OVR 0x007ed2`), which walks every slot and deletes it when **any** of these
holds:

- it has no regions left
- it has no population left
- nobody has played it for the configured idle limit (`DeletionDays`, default
  7, per `docs/bre.doc`)
- it was created and never played and the game is more than three days old

IB follows that rule: `removeUnplayedEmpires` collects a human realm that was
founded and never played, but only once today is more than
`UnplayedRealmGraceDays` (3) calendar days past `StartedDate`, the day the game
began, or past a later Game Start Date set on a running board. BRE makes the same test on dates (`BRE.OVR 0x7fd4`: start + 3 < today),
and IB does not use `GameDay` for it because a game with a scheduled start
already reads day 1 on its launch day. The grace runs on the game's age, so a
young game keeps every early signup, including a realm founded before a
scheduled Game Start Date. Play is refused until that date, with the date
shown, and the caller stays at the opening menu; a caller who founds a realm
before it is told so at once. Whether BRE refuses Play the same way has not
been checked against a capture or the disassembly. After the grace, a realm
founded and never played is collected by the next maintenance that moves the
game on a day.

The slot in play is exempt. Two things follow. A crushed realm stays visible for
the rest of the game day, which is why the loser's neighbors can still see what
happened — IB's one-day husk (`removeDeadHusks`) is the same window. And
abdication has to reach the player "the next day" because it also goes through
this sweep: the deletion routine has exactly two callers, that sweep and the
sysop's Delete Empire.

**Deleting a realm clears its diplomacy, both ways.** BRE's deletion routine
(`BRE.OVR 0x0079c1`) discards the player's messages, trade offers and reports,
then calls a helper (`BRE.OVR 0x050d74`) that walks every other slot and zeroes
the relation **in both directions** — the dead realm's row toward each rival and
each rival's row toward it — before blanking the record and marking the slot free
(the per-record player id is set to -1; that field, not the realm name, is what
BRE tests for an empty slot). IB does the same in `forgetRelations`, called from
`dropEmpires` for every realm any removal path drops: `w.Treaties` rows and
pending `TreatyOffers` are keyed by realm NAME, and a freed name can be claimed
by the next caller to onboard, so a leftover row would hand a reborn realm its
predecessor's alliances and Enemy standing.

**It clears the realm's Trading Market position too.** IB's listings and unpaid
sale proceeds are keyed by realm NAME, like the treaty rows, so a freed name
would hand the next caller to claim it the dead realm's escrowed goods and
unsettled gold. `forgetMarketPosition`, called from `dropEmpires` beside
`forgetRelations`, destroys both — the goods are gone with the realm that owned
them and the gold is paid to nobody, matching the full wipe BRE's delete path
performs on the slot's trade offers.

The market was keyed by the owner HANDLE until v0.0.4, which every computer
baron carries empty (the emptiness is what marks a baron as AI), so the whole
pool shared one position per good: each baron's listing overwrote the last and
the escrowed goods behind the overwritten row were destroyed, and all their sale
gold settled to whichever baron the handle lookup returned first. A world saved
under the old key migrates on load (`EnsureMarket`): a handle that still names a
realm keeps its position, the shared computer-baron row goes to the first living
baron, and a handle with no realm left forfeits its position the way
`forgetMarketPosition` already treats one.

## Interplanetary operations (IB implementation)

**When packets stop flowing, both ends are told — separately (#187).** The
sysop's half is a count: each planetary run adds the faults the previous run did
not carry to a tally on the world, and Game Setup shows one line naming the
count, the day it started, and where to read them — only when there is something
to report. The faults themselves stay in `planetary.log` and the run report,
which a scheduled run throws away, which is why the count exists at all.

**A board that has simply gone SILENT is one of those faults** — and it had to be
added, because the tally could not see it. A fault is a packet that arrived and
could not be read, so a board sending nothing at all produces none and silence
reads as health. `NoteSilentLinks` runs each planetary step, after the inbound
packets so a board that answered on that very run is never named, and raises one
notice per board quiet longer than `LinkSilentAlarmDays`. The existing plumbing
does the rest: `newNotices` counts it once when it first appears rather than once
per run, and it keeps appearing in the log while it is true.

`LinkSilentAlarmDays` (7) is deliberately longer than the `LinkSilentMax` (3) a
player's warning uses. Being wrong at a player costs a needless caution about a
message that may sit a while; being wrong at a sysop puts noise in the one
channel that is supposed to mean something broke, and a board polling every few
days is a setup rather than a fault. A board never heard from is not reported
either way — that is every league before its first exchange.

**A board whose own sending has stopped is another** (`NoteUnansweredProbes`).
Packets from a peer keep arriving, so nothing is silent, but no probe sent to it
has come back for more than `RoundTripAlarmDays` (3). The peer's mail arriving
shows it runs its planetary step, and every build echoes a probe, so what fails
is this board's outbound or the route out. A board with no completed round trip
on record is not reported. Added 2026-09-25, after a board whose netmail named
files its mailer could not find sent nothing for days while receiving normally.

The player's half is about THEIR action, never the board's health. Picking a
planet nothing has come back from in more than `LinkSilentMax` days prints a
warning at the prompt, before the turn is spent. Deliberately not a refusal —
silence is not proof a link is down, and a packet posted into a quiet link still
arrives when the link comes back — and deliberately not the routability test:
`Routable` asks whether this board can ADDRESS a packet there, which the roster
answers, while `LinkQuiet` asks whether anything is coming back. A planet never
heard from is new, not quiet, so a league's first day warns about nobody. No
broadcast and no per-empire event: one fault must not become a line in every
player's recap, every turn, for as long as it lasts.

InterBBS ops run over file-drop packets. IB matches BRE's player-facing model
(verified against a disassembly of the original binary):

- **Group Attack** — commit real forces. Each baron sends troopers,
  jets, tanks and bombers (deducted from their army); the pooled detachments are
  the strike's offense, valued by the combat table (trooper 1, jet 2, tank 4,
  bombers not at all — see the air battle below). Survivors return to each contributor,
  reduced by what the battle cost. A strike that meets a protected realm, or no
  realm, fights nobody and comes home whole (see "Turned back"). A group attack gets **no type choice** (confirmed by a live capture —
  its picker goes straight from the target to the force prompts), so it fights
  on the Normal Attack's terms. Its departure delay is set in **hours, floor 12
  and ceiling 120** — BINARY-VERIFIED (BRE.OVR 0x2c38a/0x2c391 push the bounds,
  0x2c3ce/0x2c3d2 re-check the answer, 0x2c40b divides it by 24 and 0x2c41c adds
  the quotient to the clock). BRE therefore stores an **instant** the force
  leaves at, not a game day, and IB does the same (`GroupAttack.DepartAt`): the
  planetary step runs several times a day, so a 12-hour wait really does leave
  before a day-long one, and a strike can be timed to land before the target's
  next turn (#124). Its whole-planet option is still a row in a numbered list
  rather than BRE's `(O)ne Dominion or (A)ll?` keypress, recorded in
  `docs/dev/bre-screens.md` as an open divergence. **The original also charges
  GOLD to join one, and refuses the join when it cannot be met** — captured
  2026-09-02, `cap/eots-ibbs-02.cap`. IB charges none, at either end, so a group
  attack is currently its cheap way to send forces abroad; the rate behind the
  captured figure is not yet read, and #252 tracks both. Its picker is a table of
  the parties forming, with each one's committed forces by unit type; IB lists a
  sentence per party instead (#251). **Indiv. Attack Force** commits the same four types
  (#62), picks a type (see below), and carries off
  `IndividualAttackReturnsPct` (200%) of what a group attack of the same weight
  would — BRE states the trade in both of its own docs: "You get twice as many
  returns if you send the attack yourself, but you can't attack an entire
  planet" (`game/breins.txt`, `docs/bre.doc`).
- **Individual attack variants.** An individual strike is pressed one of three
  ways. Every figure is fidelity contract, not a playtest knob; the capture
  percentages are relative to a Normal Attack's take, which is how BRE's own
  in-game help (`game/attack.hlp`) states them.

  | Type | Attacker strength | Land taken | Both sides retreat at |
  | --- | --- | --- | --- |
  | Quick Strike | 120% | 50% of normal | 8% losses |
  | Normal Attack | 100% | 100% | 15% losses |
  | Extended Battle | 85% | 125% of normal | 20% losses |

  **Land and losses come from `attack.hlp`; the strength column comes from the
  code, because the two disagree.** BRE's invasion resolver
  (BRE.OVR 0x4055a-0x405a8) switches on the arriving type byte and scales the
  incoming force by a Real48 constant: Quick loads **1.2**, Extended loads 0.85,
  Normal is left alone. The help advertises the quick strike at "110%". The
  disassembly is authoritative for exact constants, so IB applies 120% and the
  in-game help says 120%.

  **Attack Damage rescales the retreat share.** The 8/15/20% above is the
  Medium reading. The same resolver then reads the sysop's Attack Damage byte
  (+0x181, the one the local resolver reads at 0xF85E) and does something
  different with it than the local table: **None** flattens survival to 0.99
  (1% losses whatever the type), **Low** halves the type's loss, **Medium**
  leaves it, **High** doubles it. `Level.InterplanetaryLossPct`.

  **The retreat share is where the battle STOPS, not what either side pays.**
  This is the single most-misread figure in the whole mechanic, and IB read it
  wrong until 2026-08-24 (#199): "both sides will only fight until they suffer
  8% losses" in `attack.hlp` describes a loop's exit condition. BRE fights the
  strike out round by round in `ovr_03f4a0 +0x0647`, reached from
  `resolve_received_invasion` (`BRE.OVR 0x040012`):

  ```
  A0 = attacker offense (troopers, jets, tanks; no morale or HQ — IB adds both, #404) x the strength column
  B0 = defender defense (troopers, turrets, tanks; tanks x HQ%/100 + 1.5) x morale
  C0 = defender's jets
  L  = attacker's bombers, summed over all 25 contributor slots
  f  = the retreat share above, as a survival fraction (0.92 / 0.85 / 0.80)

  repeat until  A <= f*A0  or  B <= f*B0 :
      with P = A/(A+B)        B <- max(0, 0.99*B - 1)
      with P = 5L/(5L + C)    C <- max(0, 0.99*C - 1)
      with P = B/(A+B)        A <- max(0, 0.99*A - 1)

  attacker lost = 1 - A/A0        defender lost = 1 - B/B0
  jets lost     = 1 - C/C0        attacker won <=> A > f*A0
  ```

  Evidence: exit tests at `+0x068d` / `+0x06b7`; rolls at `+0x06e1`, `+0x0744`,
  `+0x07cb` with hits at `+0x0718`, `+0x079f`, `+0x0802`; clamps at `+0x082e`,
  `+0x0853`, `+0x0878`; fractions written at `+0x08e7` / `+0x094a`; outcome at
  `+0x08c0`. Unlike the LOCAL resolver there is no upset roll — each side is hit
  on its opponent's share and on nothing else.

  So the loser pays the retreat share and the winner pays only what the strength
  ratio cost it. A force far weaker than the defense reaches its own threshold
  after a round or two, which is what stops a token strike from hurting anybody.
  Handing the defender the share outright instead let 100 troopers and 1,000
  tanks destroy 7,696 units of a 97,000-unit realm, as much as a full invasion.

  **Jets fight their own battle, and only bombers are in it.** The defender's
  loss fraction is applied to troopers (`+0x76`), turrets (`+0x82`) and tanks
  (`+0x86`); the air fraction is applied to jets (`+0x7e`) alone. Bombers are
  absent from the offense builder, which is what gives them this job instead. A
  strike carrying no bombers costs the defender no jets however hard it presses,
  and nothing on the ground shields the airfield — turrets and tanks are in the
  ground strength and never enter the air roll.

  **The land a strike carries off is a FLAT SHARE, not a share of the margin.**
  `resolve_received_invasion` at `+0x1862` calls `total_regions` on the target,
  multiplies by the capture percentage it has built, divides by 100, truncates,
  and takes `max_i32` against a floor of **10** — where the local resolver's
  floor is 15. Nothing in it looks at how lopsided the battle was, so a squeaker
  and a rout carry off the same share. That is what makes an interplanetary
  campaign a grind rather than one decisive blow.

  The percentage is built in three steps, all binary (`+0x130b`-`+0x1391`):
  the Attack Rewards rung, **doubled** when a baron sent the strike alone
  (`x2`, the documented "twice as many returns if you send the attack
  yourself"), then scaled by the type — Quick **halves** it, Normal leaves it,
  Extended multiplies by **5/4**. So the 50% and 125% capture figures that came
  from `attack.hlp` are now confirmed in code, and an individual Normal strike
  at Medium takes 20% of the defender's regions.

  IB took a share of the MARGIN and quartered it until 2026-08-24. That was its
  own and had no support.

  **A winning strike also takes a fifth of the HeadQuarters.** The same
  per-realm block, right after the regions are taken (`+0x18f2`-`+0x191f`,
  `BRE.OVR 0x40D92`), does `HQ −= HQ div 5` on that realm's `+0x26b` through the
  clamped sub32 helper, with no line on any report. It runs for every realm the
  block takes regions from, so a planet-wide win knocks back every standing
  realm's HeadQuarters. A repelled strike skips the block and costs none. IB
  had no invasion HQ loss until 2026-09-25 (`InvasionHQLossDivisor`).

  **A strike aimed at the PLANET fights every realm at once.** The target is
  carried as a letter, and `Z` means all — the same "Z=All" convention BRE's own
  multi-select picker uses. On seeing it (`+0x0d3d`) the resolver loops `A`..`Y`
  (`+0x0d47`), skipping a realm on a per-letter flag, and for each one computes
  the ordinary defense expression — including that realm's technology military
  factor, slot 5 capped at 1.4 (`056d:1a42`) — summing them into the defense and
  pooling their jets into the air battle. Then ONE battle is fought against the
  total, and the capture runs per realm, reading `total_regions` on whichever it
  is taking from.

  Anything other than `Z` takes the single-realm path at `+0x0f60`.

  IB sent a planet-wide group attack against the single strongest baron and left
  every other realm untouched, which made it far cheaper than the original's.
  Protected realms are left out of the pool — the skip flag's meaning is not
  read, but protection excludes a realm from every other arriving strike.

  **Attack Rewards has its own ladder too.** The resolver switches on the config
  byte `+0x183` (`+0x12a4`) exactly as it switches on the Attack Damage byte, and
  loads a Real48 per level. Against BRE's byte encoding (Medium 0, None 1, Low 2,
  High 3) those are **10, 0, 5 and 15** — the local ladder's High is **25**. IB
  applied no Attack Rewards setting to an interplanetary strike at all until
  2026-08-24, so the knob moved local attacks and nothing else.
  `Level.InterplanetaryCapturePct`.

  **The flat per-round loss is in the ORIGINAL's units, and IB's are double.**
  Each hit is `strength x 0.99 - 1`, and that `- 1` is an absolute subtraction in
  a scale where a trooper is 0.5, a jet 1, a turret 1 and a tank 2. IB values
  everything at twice that, so the same term is **2** here. The survival factor
  is a ratio and cancels under rescaling; a flat subtraction does not, and the
  error is invisible in a large battle while deciding a small one.

  Verified against a live v0.988 game captured 2026-08-24: 3 jets at full morale
  against 112 turrets, 15 regions, no other units, Attack Damage Medium. The
  original reported **0 jets lost and 2 turrets destroyed**. Both figures fall
  out exactly, and each pins a separate thing — zero jets only if the strengths
  stay fractional rather than being truncated to integers first, and two turrets
  only with the flat term at the right scale and **no per-region defense bonus**
  (IB carried one of 2 per region; with it the figure is odd for every possible
  round count). `TestCapturedJetsVersusTurrets`.

  That capture also disposes of the guide's claim that turrets are the
  "counterpart to jets" which shoot them down: 112 turrets destroyed none of 3
  jets, and the defense is one undifferentiated pool.

  **The shield reaches the air battle, not the offense.** The resolver calls the
  SDI-strength routine (`0x56d:0x1139`) at `+0x10aa` and hands the resulting
  percentage as the second argument to BOTH the offense builder and the
  bomber-count routine. The offense builder uses it to blunt the jets; the
  bomber routine returns `trunc((1 - SDI x 0.2/100) x bombers)`, which is exactly
  the published "up to 20%" figure. So `SDIBomberReductionPct` applies to `L`
  rather than to any offense term.

  **The builders' own weights, read 2026-08-24.** Both differ from the LOCAL
  resolver's, which is why applying one set to both battles was wrong.

  Offense, per contributor slot (`ovr_03f4a0 +0x0000`):

  ```
  (troopers x 0.5  +  jets x (1 - SDI x 0.3/100)  +  tanks x 2) x factor(+0x1c)
  ```

  Doubled into trooper units that is **trooper 1, jet 2, tank 4** — the table IB
  already uses, so its offense values were right. Bombers are absent, as above.
  The per-contributor `+0x1c` factor is the contributor's Technology military
  factor, written by `configure_attack_forces` when they commit their forces
  (see "Attack fidelity status"); IB's `Contribution.Tech` is the same value,
  and the shield is applied BEFORE it, as here.

  **IB values the attacker the way it values the defender (#404).** The
  original's slot holds the unit counts and that factor and nothing else
  (`configure_attack_forces +0x5e2..+0x825` fills it with exactly the counts it
  subtracts from the realm), so a demoralized realm struck at full strength and
  a HeadQuarters did nothing for an army that left. IB fixes each contributor's
  tank strength and morale factor on its slot when the strike leaves — at once
  for an individual strike, at departure for a group one — from the invasion
  resolver's own curves (the defense's below), and multiplies the slot by its
  morale after technology: a tank is `(300 + 2*HQ)/100` troopers and the slot
  fights at `50 + morale/1.75` percent. Technology stays fixed at the last
  join, as in the original. `Contribution.TankPct`, `Contribution.MoralePct`.

  Defense (`resolve_received_invasion +0x0f9d`):

  ```
  round( (troopers x 0.5 + turrets + tanks x (HQ/100 + 1.5)) x (morale/175 + 0.5) )
  ```

  Two things there are NOT the local resolver's:

  | | Local (`resolve_regular_attack`) | Invasion |
  | --- | --- | --- |
  | Tank value, in troopers | `(350 + HQ)/100` (`+0x0adb`: HQ/200 + 1.75) | `(300 + 2*HQ)/100` (`+0x0f9d`: HQ/100 + 1.5) |
  | Morale factor | `50 + 0.6 x morale` (`+0x0b72`) | `50 + morale/1.75` (`+0x1040`) |

  The tank factors cross at HQ 50: a realm with no HeadQuarters defends an
  invasion **worse** than a neighbor's attack, and a finished one better. The
  morale slope is gentler, so full morale holds at 107% against an invasion and
  110% at home. `remoteTankStrength`, `remoteMoraleFactor`, `remoteDefense`.

  This is where the `TankStrengthPctBase` comment's rejected reading — "300
  rising to 500" — came from. It was never a misread; it belongs to the other
  resolver.

  The strength multiplier is applied to the offense that leaves the sending
  board; the capture and casualty rates are applied by the **target** board on
  arrival, so the type travels in the packet. Its wire codes are BRE's own —
  **Quick=0, Normal=1, Extended=2** — read from a disassembly of the IBBS attack
  unit in `BRE.OVR`, which presets the type to Normal Attack before drawing the
  menu and writes 0 for `2` and 2 for `3`.

  The menu itself was **captured live end-to-end** (docs/dev/bre-screens.md):
  a 21-column red box with a `(?) Help` item, and **Enter takes Quit**, the
  ordinary menu default. (An earlier reading of the disassembly's `bp-0xa`
  preset suggested Enter picked Normal Attack; the capture disproved it — that
  preset is only the variable's initial value.) The quit key prints BRE's
  `Attack aborted.` Launching also **costs gold, priced per unit type off the
  LAUNCHER's own size** (see "The price of a strike" below), and BRE confirms
  with `Send this Attack? (Y/n)` before it goes. Its force prompts ask about **every** unit type, including
  ones held at zero, each defaulting to 0.
- **The round trip.** An interplanetary strike is four steps, not one, and each
  is on a different board's schedule (#107).
  1. **It leaves.** An individual strike goes out on the sending board's next
     planetary run; a group attack waits out its hours first. Either way the
     committed units leave the baron's army at once and the strike is recorded
     on `World.InFlight`, which is what makes step 4 possible.
  2. **It lands.** The target board resolves it on its own planetary run
     (`resolveRemoteAttack`): protection is re-checked *on arrival*, since it
     can lapse in transit. If a battle is fought, both sides spend the type's retreat share of
     what they brought — the **defender bleeds units too**, by unit type,
     through the local battle's own `loseForces` — and a winner takes land.
  3. **The answer comes home.** The result carries the survivors per
     contributor, what the strike destroyed (`Enemy`, a `UnitLoss`), the land
     taken, and a **verdict**: BRE's returning report prints one of SUCCESS /
     FAILURE / NOT FOUND / PROTECTED (BRE.OVR strings at 0x04123c-0x041256),
     which `AttackResult.Outcome` carries. A strike that found no such realm is
     not the same as one that was beaten, and the baron is told which.
  4. **The baron reads it and places the land.** Each contributor gets a
     **private event report** — the attack type, the target realm and planet,
     the verdict, what was lost and what came home by unit type, and what it
     destroyed. That is BRE's own report structure, read off its returning-
     attack routine (BRE.OVR 0x04136c), and IB lays it out the same way: the
     header line, a `Date:` line with the verdict, the outcome sentence, then
     the three tallies indented two spaces in BRE's order. The outcome
     sentences are IB's own words.

     **The `Date:` is when the strike LEFT its board,** not when the result
     arrived (that is the recap rule's own stamp). BINARY-READ: the attack
     record carries it at `+0x35b`; `validate_outbound_attack_file` packs a
     strike only once that time has passed, `reconcile_missing_attack` counts
     the lost-forces wait from it, and the target sends the record back with it
     unchanged for `resolve_returning_attack` to print. IB stores it as
     `InFlightStrike.Launched` (a group party's scheduled departure) and shows
     it in the reader's own time zone; a strike saved before it was recorded
     prints the verdict alone.

     **Each of those three is ONE line, naming only the unit types with a
     count.** Two captures pin it. `cap/eots-ibbs-02.cap`:

     ```
     Normal Attack Results.  Target: Pirates Ahoy! (The Eclipse)
     Date: 09/01/2026  02:39:02    Result: FAILURE
     Your forces were crushed by the enemy!
       31k Troopers, 18m Jets, 1506k Tanks, and 66k Bombers returned.
       You lost 5924 Troopers, 3429k Jets, 280k Tanks, and 12k Bombers!
       You destroyed 86k Jets and 1009k Tanks!
     ```

     The destroyed line naming two of four types is what settles the zeros: a
     type that took no loss is left out. Items are comma-joined with a comma
     before the final "and", the lost and destroyed lines end in "!" and the
     returned line in ".", and the defender's types run **Troopers, Jets,
     Turrets, Tanks** — `cap/20240527-134Pho_Lazarus_Public.cap` has
     `1111 Troopers, 115k Turrets, and 105k Tanks!`, putting Turrets before
     Tanks.

     IB printed one line per unit type with zeros included until 2026-09-01, on
     a misreading of that older capture's `1233k Tanks returned.` — an attacker
     who sent only tanks, so a one-item list rather than a per-unit line. Captured land
     is **parked** on `Empire.PendingRegions` and the **region picker** — the
     same one a Regular Attack opens (#58) — runs at the start of the baron's
     next turn, because the result arrives while they are not in a session. A
     A group attack's land is split between contributors in proportion to the
     offense each committed, with the remainder to the largest, and each
     contributor's report gives their own share of the regions and of every
     destroyed count, never the strike's whole take. The original scales each
     report the same way (`resolve_returning_attack`, BRE.OVR ovr_03f4a0
     +0x24ca..+0x2986) but divides by the total offense plus 1 and credits the
     rounded figure, so a token strike keeps only part of its land (one trooper
     alone keeps a third) and rounding can lose regions. **IB deliberately
     keeps its own split for the land**, so every region taken is handed out.

  **A late return is still applied; a duplicate is not** (#392). The lost-forces
  timer may give a force back before its result comes. The far board has taken
  the damage by then, so the result, when it comes, brings the captured land
  (parked for the region picker, and shared out in a group strike), the captured
  units a mod allows, the report and the news, as one in time would. The force
  came home whole: its survivors are not credited again, and the units that died
  are not taken back. The report says so. A late terror result brings its report,
  and the agents stay home. A late Special Operation brings its report and its
  score, and under a mod the regions a missile captured and what it cost the realm
  that fired it. `World.GivenUp` holds each item the timer gave up for `LateResultDays`
  (30) game days, at most `MaxGivenUp` (500) of them, and an item leaves it with
  its result, so a second copy of a result does nothing. A trade bid's gold
  came home, but the seller sold the goods and was paid, so the goods of a
  late fill wait (`Empire.LateFills`) until the buyer's next turn. The game then
  asks once whether to pay the price bid, and offers the bank to a buyer short of
  gold in hand. A no, or still falling short, loses the goods. A late refusal
  pays nothing. A result that matches
  nothing in flight and nothing given up is ignored, and only the sysop is told.
  The same goes for an answer from a board the item was not sent to.

  **This deliberately diverges from BRE and must not be "corrected" back.** The
  original deletes the return ("Duplicate or Late Attack Return Recieved - Packet
  Deleted", BRE.OVR 0x04115f), and `reset.hlp`'s "Days for Lost Attacks" entry
  says a late return is processed as though the assault was never made. The
  target has lost its land all the same, so there the land is gone from both
  planets.

  **Turned back: nothing happened there, so nothing is spent — DELIBERATE
  DIVERGENCE** (#450). Three answers say the far board did nothing with an item:
  the target was under protection (`protected`), no such realm was there
  (`notfound`), or the weapon is switched off there (`refused`). Each returns
  everything the sender committed, and the gold it cost:

  | Sent | What comes home |
  | --- | --- |
  | individual or group attack | the whole force, and each baron's own gold |
  | terrorist op | the agents and the fee |
  | Special Operation | the 500 Bombers and the price |
  | trade deal | the goods, the carriers and the fee |

  On the realm's own planet the same goes for a trade deal and a covert
  operation whose target is gone, or placed under the League Coordinator's
  protection, before the deal is answered or the agent arrives.

  The original gives none of the gold back, and a strike lost its retreat share
  of the force to a target it never fought. One helper serves every kind
  (`World.turnedBack`), from the sending board's own record (`InFlightStrike`,
  with the gold in `Paid`), so the answer only has to say why. The day's
  allowance the item used is not given back.

  The lost-forces timer refunds no gold, because the far board may have acted
  before its answer was lost. If such an item is then answered late as turned
  back, the gold is refunded at that point, and the Bombers of a Special
  Operation with it.

  **What comes home goes to the realm that sent it, or to nobody** (#436).
  Every realm has a number of its own (`Empire.RealmID`), never reused within a
  game. Whatever a realm has out on another planet records it: strikes, terror
  ops, Special Operations, trade bids and trade deals. A realm that has died or
  been removed gets nothing back, by a result or by the lost-forces timer, and a
  new realm under the same handle or name gets nothing of the old one's. In a
  group strike a gone contributor's share of the survivors and the land is lost,
  not passed to the others. When no contributor is left the planet's news says
  the strike has no realm to come home to. In a world saved before realms were
  numbered, an item is taken to be the present handle holder's unless that realm
  was founded on a later day than the item left.

  **A realm that ends leaves the group attacks still assembling** at once,
  however it ended (`World.Kill`, `dropEmpires`), and its detachment is lost. A
  party with nobody left in it is called off, and a target planet watching with a
  SpyGuy reads that in its news and loses the entry from its Incoming list. The
  trade deals it had pending with its neighbors go too, goods and all.

  **News.** BRE keeps six returning-strike lines (`game/ipnews.dat`'s
  `IP-RET-INDIV`, `-GROUPSINGLE`, `-GROUPBBS`, each with a win and a loss form,
  plus `IP-RET-KILL`), because who to congratulate differs: a solo baron is
  named, a group strike is the planet's doing, and a whole-planet raid names no
  enemy realm. IB distinguishes individual from group, win from loss, in its own
  wording; the finer subtypes are still open. A strike that found no such realm,
  or that was turned away by New Realm Protection, gets NO return line: those two
  outcomes are not defeats in battle, and `ipnews.dat` has a category for a win
  and one for a loss and none for either of them. IB announced both as failures
  until #201, because the line was picked from `AttackResult.Won` rather than
  from the resolved outcome.
- **The player never sees an attack's wire id** (#254). `World.NextAttackID` is
  one counter shared by every interplanetary action — both attack kinds, special
  ops, trade deals, spy recon and terror ops — and never reused, so it is a
  running total of everything the board has ever sent. It stays that way, because
  a wire key wants exactly that. What changed is that nothing shows it: a group
  attack is displayed and joined by its **slot**, a small number the board hands
  back once the party comes home (`GroupAttack.Slot`, which is what the two-
  character Id column in the original's table is sized for), and an individual
  strike now reports no number at all — it is never referred to again, so there
  was nothing for one to mean.
- **One detachment per baron.** The original keeps one force slot per realm in
  a group attack, indexed by the joining realm's own letter
  (`create_individual_attack`, BRE.OVR 0x02d2c0), so joining a party twice, or
  joining the one you created, adds to the same detachment, and each baron reads
  one report when it comes home. IB merges a repeat join the same way
  (`GroupAttack.addContribution`); it used to add a second detachment, which
  returned the first one's survivors twice and the second's never. Two reports
  with the same departure time are two group attacks:
  `cap/20240527-134Pho_Lazarus_Public.cap` has one realm running four parties at
  once on a board allowing two a day, each joined alone at "100.00%", and two
  08/13/2024 reports departing at 10:56:05 with different forces returning.
- **Jets need carriers on an interplanetary strike too, and the carriers go
  with them — BINARY-VERIFIED** (#380). The same routine offers at most
  `min(jets, carriers × 100)` jets (`configure_attack_forces`, `BRE.OVR`
  `ovr_02b783` +0x138..+0x15b), takes `trunc(jets / 100 + 0.99)` carriers,
  which is the ceiling of jets / 100 (+0x1c8..+0x1ed), and subtracts them
  beside the other units (+0x6ff..+0x70f). The force record holds them as a
  count of their own. They do not fight. Survivors come home as the same share
  of every type sent, rounded, carriers included (`resolve_returning_attack`;
  IB truncated until 2026-12-02, which left a lone carrier behind), and a
  force that gives up waiting brings all of them back
  (`reconcile_missing_attack`). The captures agree: 10,536,803 jets and
  104,398 carriers are offered 10,439,800 (`cap/eots-ibbs-02.cap`), a realm
  with 3,988 jets and no carriers is offered 0
  (`cap/20240527-134Pho_Lazarus_Public.cap`), 5,137,672 jets took 51,377
  carriers (52,281 to 904), and after "5137k Jets and 10k Bombers returned"
  the carriers went from 895 to 52,272. The returning report does not list
  them. IB does the same in `commitForce`; until 2026-12-02 it offered every
  jet held and sent no carriers.
- **The price of a strike — BINARY-VERIFIED, and it is charged on all three
  paths** (#252). ONE routine prompts for the four counts, quotes the price and
  refuses a baron who cannot pay (`configure_attack_forces`, `BRE.OVR`
  0x02b83c), and its callers are `create_group_attack`,
  `create_individual_attack` and `run_interbbs_attack_menu` — so creating a group
  attack and joining one are charged exactly as a lone strike is. IB charged for
  neither until 2026-09-05, which made the group attack the cheap way to move an
  army between planets.

  The rate is per unit type and climbs with the launcher's OWN region count,
  the same self-limiting shape the terror-op price has:

  | unit | gold each | unit offset |
  |---|---|---|
  | Trooper | `regions/5000 + 1` | `+0x39d` |
  | Jet | `regions/1500 + 2` | `+0x35b` |
  | Tank | `regions/5000 + 2` | `+0x319` |
  | Bomber | `regions/2500 + 1` | `+0x2d7` |

  Then the **Attack Costs** level scales it (÷5 at `+0x481`, ×3 at `+0x4ab`, zero
  for None), then `AttackCostCap` (200,000,000) clamps it at `+0x4b9`, and only
  then is it truncated to whole gold. See "The two cost levels" below.

  Confirmed against `cap/eots-ibbs-02.cap`: a realm of 9,003 regions joining with
  12,141 troopers, 12,378,520 jets, no tanks and 105,520 bombers is quoted
  **99,572,437** gold, which the four rates above reproduce exactly. The earlier
  reading of "1 gold per unit" came from a capture of a realm small enough for
  every divisor to vanish, leaving the addend alone.
- **Protection crosses the league.** A scores packet marks each realm still
  under New Realm Protection. The attack and terror target lists bracket those
  realms' letters and refuse the strike when one is picked — matching the local
  attack list, which flags them the same way (#214). The IP Scores rankings
  bracket a protected realm's rank the same way, `[  3]` against `(  3)`, and
  bracket a planet's rank when every realm on it is protected. That is also when
  Create Group Attack refuses an Entire Planet strike on it. The target board
  still refuses an arriving strike itself, since the flag can go stale while the
  strike is in transit. **Spying is refused too** — a protected realm cannot be
  spied on any more than it can be struck, so every target list flags it and
  refuses the pick, whatever the list is for. This paragraph claimed the
  opposite until 2026-08-26; no code ever did.

  For terrorist ops this refusal is a **DELIBERATE DIVERGENCE** (Andy,
  2026-10-01). The original's launcher (`launch_terrorist_operation`,
  `BRE.OVR 0x02afbf`) and its target picker (`select_player`, `0x22a0c`) test
  no protection, so a protected baron can be picked and sent at, and the
  shield is found only when the agents arrive (`process_terrorist_report`).
  IB refuses at the baron prompt, as its other strike lists do.
- **The League Coordinator's protection (IB's own, #450).** `-league-protect`
  puts one realm on any board under protection for 1 to
  `MaxLeagueProtectionDays` game days. `Empire.LeagueProtection` holds the days
  left, apart from New Realm Protection's turns (`Empire.Protection`), and
  `Empire.Protected` asks about both. It stops everything New Realm Protection
  stops, in both directions, locally and between planets. What differs:

  - daily maintenance counts it down, after the day's covert agents arrive
    (`countLeagueProtection`), so it runs whether the realm plays or not
  - the player cannot waive it, and End Protection is not on the menu
  - it changes no price, payment, vote or random event: those tests read New
    Realm Protection alone

  An order for a realm under New Realm Protection changes nothing, and the
  Coordinator is told so. What was on its way to the realm is turned back as it
  arrives (see "Turned back"); the realm's own market listings stay up, and what
  it sent before the order carries on. The order and its answer are in
  `docs/dev/ibbs-packet-format.md`.
- **The caller's own shield gates this menu too.** The InterPlanetary menu tests
  it on the same predicate the covert menu uses, at `BRE.OVR 0x020F88`, for
  digits 2, 3, 4, 6, 8 and 9 — Terrorist Ops, Send Trade Deal, Create Group
  Attack, Indiv. Attack Force, Special Operations and Gooie Kablooie. Digits 1,
  5 and 7 (View IPScores, Join Group Attack, Send Message) jump past it. Its
  refusal is "Sorry....You are under New Realm Protection!", and IB prints it
  from each of those items. **Join Group Attack is refused further in**: right
  after its turn-played test, the join path runs the same predicate and prints
  its own "Sorry... You're under new realm protection." (`BRE.OVR` 0x02d212).
  IB does the same, in that order. Behind the menu gate, the Gooie Kablooie
  routine's own refusal ("Sorry, this option is not available in protection.",
  `fund_gooie_kablooie`) is never reached, since the menu is its only caller;
  IB prints the menu's.
- **Five items need a turn played THIS ENTRY, BINARY-VERIFIED (#162).** Send
  Trade Deal, Create Group Attack, Indiv. Attack Force and Special Operations
  (digits 3, 4, 6, 8) call `enforce_interbbs_turn_requirement` (`BRE.OVR`
  0x020a12) from `run_interbbs_menu` (0x020caf) at sites 0x021038, 0x021051,
  0x021076 and 0x02109b; Join Group Attack (digit 5) carries the same refusal
  inline at 0x02d1c5, after drawing the party table and before the New Realm
  Protection test. **IB matches that order** as of 2026-09-11: it wrapped the
  item in the shared gate until then, so a baron who had not begun a turn was
  refused from the menu and never saw what was forming — which is the one thing
  that would tell them whether beginning one was worth it. The other nine items are exempt — View IPScores, Terrorist
  Ops, Send Message, Gooie Kablooie Ops, SDI Program, the diplomacy list, the
  spy database, travel times and the bank — so a caller who has played no turn
  can still bank, look and send mail, and can still buy terrorist ops. **Every
  refusal prints**: the helper's whole body is the write, and the inline copy
  writes too, so no gated item redraws silently.

  What "played a turn" tests is a **process-lifetime global**, `BRE.EXE`
  `DS:0x22fe` — zeroed once from the program entry point (0x4e94) and set to 1
  when the turn state machine reaches stage 2 (0x628a, keyed on record +0x2b8).
  It is not a save-record field, so it cannot mean "today": it means this run of
  the door, which is what the refusal's own wording says. Because it is set at
  the head of the turn, the InterPlanetary stage *inside* a turn is never the
  one refused — only a visit made from the opening menu is. IB keeps the flag on
  the session, not on the empire.
- **Terrorist Ops — the nine operations differ, BINARY-VERIFIED (#166).** Commit
  agents; the op is queued and resolves on the target board's next packet run,
  where `resolve_received_covert_operation` (`BRE.OVR` 0x04a96b) dispatches on the
  operation byte the packet carried. New Realm Protection blocks the lot. What
  each one does to the target, per agent that lands:

  | # | Operation | Field | Effect | Branch |
  |---|-----------|-------|--------|--------|
  | 1 | Send Spy | — | takes intelligence, costs the target nothing | 0x3F0 |
  | 2 | Bomb Intelligence Agencies | agents `+0x26F` | −(2 + `Random(3)`)% | 0x56A |
  | 3 | Demoralize Forces | morale `+0x8E` | × 6/7 | 0x5E9 |
  | 4 | Cause Dissensions | troopers `+0x76` | −(2 + `Random(3)`)% | 0x63C |
  | 5 | Bomb Air Bases | jets `+0x7E` | −(3 + `Random(5)`)% | 0x6BB |
  | 6 | Stir Emigrations | population `+0x62` | −(4 + `Random(7)`)% | 0x73A |
  | 7 | Spread Propaganda | support `+0x92` | × 11/13 | 0x7B9 |
  | 8 | Bomb Food Storages | food `+0x6E` | −`Random(30)`% | 0x80C |
  | 9 | Sabotage HQ | HeadQuarters `+0x26B` | −15 points, flat, floored at 0 | 0x87C |

  Turbo Pascal's `Random(n)` returns 0..n-1, so Bomb Intelligence takes 2, 3 or
  4 percent and Bomb Food Storages can take nothing at all. The percentage bands
  are `Random(n)/100 + base` computed in Real48 and multiplied by the field; the
  two ratio operations and the flat HQ hit have no roll in them. The HQ
  hit, like the percentage rows checked beside it (2 and 8), subtracts through
  the clamped sub32 helper `0c03:0fe3`
  (`sub_i32_indirect`, which adds the negation through `add_i32_indirect` and
  stores 0 for a result below zero), so the HeadQuarters never goes negative.
  There is no guard in front of it, and none is needed. Re-read 2026-09-25 after an
  audit took the helper for an unclamped subtract. The operation
  names come from the report templates in `game/ipreport.dat`, whose eight
  damaging entries are in this order.

  **Each agent is rolled for — BINARY-VERIFIED.** `calculate_combat_odds`
  (`BRE.OVR` 0x04a7a9) is called once per committed agent, and only a winner
  reaches the branch above. It takes one roll in a hundred as an automatic
  success, then one in twenty as an automatic failure, then weighs the two
  covert pools: it takes the ROUNDED SQUARE ROOT of each, gives the defender
  half again its own, and succeeds on `Random(a + d*3/2) < a`. Roots mean
  quadrupling your agents only doubles your edge, and evenly matched realms land
  about two agents in five. Both figures are halved together until the total
  fits 30,000, which guards the original's 16-bit `Random`.

  The attacker's pool cannot be measured on the defending board, so it TRAVELS:
  the launcher calls the covert-pool routine for itself and writes the figure
  into the record the packet carries (`launch_terrorist_operation` 0x02B201, at
  record `+0x0D`), which is what 0x04a7a9 weighs against the local pool. IB does
  the same through `RemoteTerror.Strength`; a packet without it lands every
  agent, as every packet did before this.

  IB also reports a batch the way the original does — one line carrying the count rather than one line
  per agent, which is what `ipreport.dat`'s `MULTI_`/`SINGLE_` template pair is
  for ("... %N times!"). Until this landed, IB ignored the operation and
  destroyed random units whichever of the nine was sent. An op that names none
  of the nine has no effect.

  **A terror op is reported on the two recaps and posts no news — BINARY-VERIFIED
  (#285).** Neither the received-op resolver (`BRE.OVR` 0x04a96b) nor the
  returning-report routine (`process_terrorist_report`, 0x04b38a) calls the news
  writer; both file events for their own realm. The shape of each:

  - **Target:** if any agent was caught, one line counting them and naming the
    sending realm and planet (singular and plural forms); then, if any got
    through, one line for the operation — the `SINGLE_TERRORIST_HIT` form when
    exactly one did, the `MULTI_` form counting them when more did. Two cases
    file nothing at all. A target under protection: the protection test
    (+0x37c) jumps straight to the sender's result. And a Send Spy that got
    in: the Send Spy branch writes the spy report and returns (+0x560), so the
    first spy in ends the batch, the agents after it are never rolled, and
    neither the caught line nor an operation line is filed. Until 2026-10-01
    IB told a protected target which board had tried, and told a spied-on
    realm that terrorists went through its files, and rolled every spy.
  - **Sender:** a `Date :` / `Target:` header naming the realm and planet, then
    the same two lines from the other side — the agents caught, counted and
    naming the realm they were caught in, and the `SINGLE_`/`MULTI_TERRORIST_REPORT`
    line for the ones that got through. A target not found and a target under
    protection each have a line of their own.

  The count the original reports is the agents that WON the odds roll
  (`inc [bp-0x15]` straight after `calculate_combat_odds`), whether or not the
  operation found anything to damage. IB words every line itself
  (`terrorOpDeed`, `terrorOpReport`, `agentsCaught`) and opens the sender's entry
  with the operation and the target rather than a date, since the recap's own
  rule already carries the time. Until #285 IB also posted a line to the news on
  BOTH planets.

  **Only a Send Spy that got in brings intel home (BINARY-VERIFIED).** The
  original's resolver calls `write_spy_report` from one site, `0x04abe9`,
  inside its Send Spy branch, which runs only after an agent wins the odds
  roll; the protection test at the top of the routine jumps past it altogether.
  A caught spy, a protected target and the other eight operations therefore
  send back no intel. IB sent intel for every terror op that found its target
  until 2026-09-24. The sender files the intel in the Spy Database without the
  "Our agents reported back" line it gives a Coordinator sweep; the original
  files it as an event too (`update_spy_intelligence`).

  **IB's Send Spy event carries the figures; this is IB's own.** When the spy
  got in, the sender's event ends with the regions, unit counts and military
  morale from the intel that came home beside it, so a spy sent after a strike
  shows its effect in the sender's own event (at the next turn, or at once as a
  mid-session notice) rather than only in the Spy Database. The database stamps
  each entry with when it arrived here (two reports on one realm can share a
  game day) and keeps the newest `SpyReportsPerRealm` (5) on each realm, none
  older than `SpyReportMaxAgeDays` (7) real days except the newest on each
  realm, which stays however old it is. Daily maintenance prunes it as well as
  each new filing, so old reports go even when nothing new arrives. The viewer
  groups them by realm, lists each realm's newest first in the record's own
  columns (regions, the four unit counts, morale), and puts the change between
  its two newest reports under those two, paged for an 80x24 screen. A report
  filed before Protocol 3 carries no unit counts and is left out, as the card
  before a strike leaves it out. Counts are shortened as the score tables
  shorten them (`numfmt.Short`), and so is a change's magnitude, with its sign
  in front. Neither change touches the packet.

  A planet's score packet lists every living human realm it holds, so when one
  arrives the reports on that planet's realms it no longer lists go (erased, or
  eliminated), and a realm renamed by its baron or the sysop keeps its reports
  under the new name. A packet that arrives behind a later one from its board
  changes nothing. A planet
  left with no players reports that it has none (`Packet.NoRealms`, #314), so
  its reports go too, and it is no longer offered as a target.

  BRE keeps ONE (BINARY-VERIFIED): `DATA\SPY.BRU` is 255 planet blocks of 25
  31-byte slots, one per realm letter A-Y (`open_spy_data`, BRE.OVR 0x04cd9f),
  and `save_spy_data` (0x04ce41) seeks to `(node-1)*25 + letter-'A'` and
  overwrites that slot. A later report replaces the earlier one, which is why a
  before-and-after pair cannot be read there.

  **What a report holds (BINARY-VERIFIED, from the readers of the slot).** A
  slot is an identity dword, then troopers, jets, turrets and tanks, then
  regions, a one-byte military morale and a Real48 timestamp:
  `update_spy_intelligence` (0x04d0c2) prints the four unit counts and morale
  when the intel is filed, and `show_player_intelligence` (0x02dbb0) prints all
  of it. IB's report carried only land, offense, defense and gold until v0.2.0,
  a shape set before any of this was read. It gained the unit counts and morale
  in Protocol 3, and dropped offense, defense and gold in Protocol 7 (v0.2.8),
  so it now holds the original's fields and no others.

  **The target card before a strike (BINARY-VERIFIED).** `show_player_intelligence`
  is called by `create_individual_attack`, `create_group_attack` and the Join
  Group Attack path of `run_interbbs_attack_menu`, once the target is named. It
  prints the slot only when its identity matches the realm now in that letter,
  and otherwise returns having printed nothing, so a strike on an unspied realm
  goes straight on; the 2026-08-11 capture is consistent with that. IB prints
  the newest report on the realm at the same three points, matched by board and
  name, and skips a report filed before Protocol 3, whose military figures are
  all zero. Its date is when the report arrived here.

  **IB's returning report accounts for every agent, which the original's does
  not.** `ipreport.dat`'s templates count successes, so a batch of 25 against a
  headquarters that seven agents flatten reads exactly like a batch of 8: the
  other seventeen land on a field already at zero, achieve nothing, and appear
  nowhere. IB splits the batch three ways — caught, did damage, found nothing
  left to damage — so the sender can see when a batch was larger than the
  target could absorb. The report is written on the target's board, which
  knows both the target and its own name, and the sender prints it with no
  heading, each part on a line of its own: "Your agents sank Mango Salsa's
  morale on ConstructiveChaos BBS 9 times." then "Mango Salsa caught and
  publicly executed 1 of your agents." Each part translates on its own
  (#297); it travels as a message and is put into words on the sender's
  board, in the sender's language. The target's own
  event counts only the hits, because that is all the defender can observe,
  and it says terrorists got nowhere only when an agent actually got past its
  security. The caught-agent sentence is one of the failure lines (below).
- **Send SpyGuy — BINARY-VERIFIED, and not a covert agent at all.** IB keeps the
  original's name here, as it does for the Gooie Kablooie and the S3-Sabre
  (#218): players coming from the original look for these by name. Do not
  "correct" it under the distinctive-names rule. He is a
  watcher posted on a PLANET, bought with gold rather than an agent, and he
  gathers no intelligence. Read out of `run_bombing_operations_menu`
  (BRE.OVR 0x029ea9), `ovr_044225_entry_0000` and `run_daily_maintenance`:

  - **Price**: the SENDER's own total regions × `SpyGuyGoldPerRegion` (300),
    **per day** — "A SpyGuy will cost N gold per day." — charged for the whole
    stay at once. The same shape as Terrorist Ops, which is total regions × 64.
  - **Stay**: the caller is asked "How many days would you like him to remain?",
    defaulting to 3, bounded by `SpyGuyMaxDays` (15) and by what the gold
    covers. **IB offers the full 15 whatever the gold, and deals with the money
    afterward**: the original's cap tells a short baron that 8 days is the
    length of the office rather than the length of their purse. When the stay
    cannot be paid for, IB names the shortfall and opens the Bank where the
    baron stands (`offerBank`); the send is re-checked on the way out, so
    someone who comes back no richer is refused there and charged nothing. The 15 is corroborated by `whatsnew.doc` — "Extended SpyGuy to
    function for up to 15 days (previously, max was 10)".
  - **The watched board holds the counter**, one byte per foreign board, and
    keeps the LONGER of a stay already running and a newly paid one. Daily
    maintenance decrements every counter ("Processing SpyGuys"); at zero he is
    gone. **Nobody is told, on either side** — there is no discovery and no
    execution. ("found and executed" belongs to `investigate_traitors`, and
    "was found spying on you" to the LOCAL Send Spy.)
  - **What he reports**: a group attack assembled against his planet (or a realm
    on it), with the hours until it leaves, and a Gooie under construction,
    funded, or dismantled. IB's watcher also reports the launch, with the hours
    until it lands, because IB's Gooie flies for two days where BRE's packet
    IS the arrival. `breins.txt`: "he(she) will report information on all
    incoming group attacks and Gooie Kablooies allowing realms to prepare for
    the incoming onslaughts." On arrival he is caught up on both at once
    (`show_gooie_arrival_time`, `estimate_attack_arrival`).
  - **Reports are PLANET NEWS on the paying planet**, not mail: every report
    goes out through `append_news_record`, which writes a `NEWS_DATA` packet.
  - **IB lists the paying planet's SpyGuys; BRE keeps no record of them there.**
    The Send SpyGuy screen opens with each watcher this planet has out, the days
    left and the realm that sent him (`World.SpyGuysSent`), so every baron can
    see them and a sender can see that a planet is already watched. The list
    keeps the longer stay, as the far board does, and counts down at daily
    maintenance from the day he was SENT, so it can run out a little before he
    does. Nothing about it goes on the wire.
  - **IB refuses a planet it cannot route to** (`ErrSpyGuyNoRoute`), before
    charging, and does not offer one at the target prompt. It used to charge
    the full stay and discard the dispatch on the way out.
  - **IB offers only a planet that has realms** (`ScoredBoards`), as every
    other interplanetary op's picker does, so a planet whose first scores have
    not arrived is not offered either. No op leaves a planet with no realm on
    it. BRE has not been checked on this.

  **IB adds an Incoming view, keyed `I` on the InterPlanetary menu (#268).** The
  original's reports are news lines and nothing else, and a news line is frozen:
  "leaves in 12 hours" means twelve hours from whenever it was written, and a
  baron reading it later has to know when that was. The lines are unchanged — a
  log that reads differently depending on when you open it is a worse log — and
  a `game.Threat` record now rides beside each one, so the view counts the same
  threat down live in the short form the Join Group Attack table uses (`3h`,
  `90m`, `away`). It is no new knowledge: a record is written only where a
  report was already going out, so a planet with no watcher posted sees an empty
  list, and the watched planet is still never told it is being watched. A weapon
  already in the air is listed from the status packet that announces it (#63)
  rather than twice, with its arrival in whole days, which is all `ArrivesDay`
  knows. Records are dropped when the threat is called off, and
  `ThreatMemoryHours` (24) after its hour has passed. The menu item carries
  the number still to come, as `(n)` after the label, the way Join Group Attack
  carries its forming parties: a group attack until it departs (nothing records
  when it lands), a Gooie until it lands.

  The view says where it comes from and how old it is (#6, #405). A line under
  each row gives the date this planet last filed the report
  (`World.ThreatHeard`, local only, never on the wire) and whether a SpyGuy of
  ours is still posted there; with none, the report reads "may be out of date",
  since nothing can correct it. While a watcher is posted, the builder sends him
  the COMPLETE list of what is aimed at his planet on every planetary run
  (`Packet.ThreatsFull`, protocol 8; it lists a group party that left in the
  last 24 hours too, as "away"): a reader with a SpyGuy posted there replaces
  every record from that board, an empty list included, so what ended while the
  watcher was away is cleared and the date is the last confirmation. A snapshot
  that arrives behind a newer packet from the same board is state like the
  scores, and is dropped (`withoutStaleState`). A Gooie that lands, or is
  destroyed or burns out here, takes its reports with it, because the target
  sees that without a spy; one filed after the arrival is about the builder's
  next weapon and stays. A report that names no hour, with no SpyGuy of ours
  left on its planet, leaves the list once it is more than
  `UnwatchedThreatMaxAgeDays` (5) days old, or at once when it has no filing
  date; nothing else would retire it, and hiding it at the launch would tell the
  target that the weapon had gone up.

  **IB adds an Attacks Away view, keyed `W` on the same menu (#379).** Join
  Group Attack lists a party only until it departs; this lists every military
  strike in `World.InFlight`, group and individual, to every baron on the
  planet, in the Join table's columns with `Leave` turned into `Gone` (time
  since departure, rounded down). An individual strike has no slot and shows
  `-` for its Id. A row leaves when its result comes home or the lost-forces
  timer gives the force back. The item carries the row count as `(n)`.

  IB implements all of it. **What IB had before was its own invention** — a
  per-baron Send Recon that spent an agent, warned the target, and filed figures
  in the Spy Database. That errand is gone; the Spy Database is now filled the
  way the original fills it, by a Send Spy that got in carrying home the state
  it found its target in (`resolve_received_covert_operation` →
  `write_spy_report` → "Information added to Global Spy Data Bank").
- **Send Trade Deal** — a ONE-WAY shipment of goods to a named realm on another
  planet, BINARY-VERIFIED and built for #195. Its own routine in the original
  (`send_trade_offer`, BRE.OVR 0x024212, sole caller the InterBBS menu), NOT the
  local deal aimed further; IB ran the local action here, against a realm on the
  sender's own planet, until 2026-08-26. What separates the two:

  | | Local deal | Interplanetary deal |
  | --- | --- | --- |
  | Demand something back | yes | **no** |
  | Recipient may refuse | yes | **no** — it lands |
  | Cost | a rate per day, over a span | **a flat fee**, no span |
  | Needs a pact | any pact at all | **none** |
  | Protective Trade discount | cost/3 | **no** |
  | Target | a realm here | a realm on ANOTHER planet, never this one |

  **The fee** is the nine goods against fixed weights — troopers, jets, turrets,
  tanks and carriers 1 each, bombers 3, agents 0.5, food 0.05, gold 0.01 —
  summed, divided by 5, plus a 100,000 base, then scaled by the sysop's Trade
  Deal Costs ladder and capped at two billion (`calculate_trade_offer_cost`,
  0x0513e7). An empty basket costs nothing: the original tests the weighted sum
  for zero before adding the base. IB holds the two fractional weights as exact
  integers where the original holds Real48 approximations, so on an enormous
  basket the two can part by a gold or two.

  **Carriers are sized to the cargo**, and this now governs the LOCAL deal too,
  where IB charged a flat one per deal: 1,000 troopers to a carrier, 100 jets,
  1,000 turrets, 5,000 tanks, 100,000 gold, with food, bombers, agents and
  carriers riding free. The capacities are summed and the TOTAL rounded up, so
  half a carrier of troopers and half of jets is one carrier, not two. The
  original adds 0.9999 and truncates rather than taking a true ceiling, which
  comes out one low when the fraction lands inside the last ten-thousandth; IB
  reproduces that exactly (`TradeDealCarriers`).

  **On arrival** the goods are credited straight onto the named realm, each good
  capped at two billion, and a private event is filed for each side: the
  recipient's on the spot, the sender's when a receipt rides the reply packet
  home (`resolve_received_trade_offer` builds both, posting the sender's through
  `append_report_record`, 0x048b31). **No planet news** — no `.dat` template
  carries a trade-deal category and the original's arrival routine calls no news
  writer.

  **DELIBERATE DIVERGENCE — the carriers come home with a delivered deal.** The
  original never returns an interplanetary deal's carriers: `send_trade_offer`
  is the only routine on that path that writes the sender's Carriers field, and
  neither `resolve_received_trade_offer` nor the report it posts home touches
  it. The receiver does not get them either: the arrival routine's only write to
  a realm is its loop over the nine goods (+0x035a to +0x03bc), so carriers
  shipped as cargo arrive and the transport is simply gone. A local deal gets its carriers back on accept (below), so IB treats the
  delivered receipt the same way and credits `TradeDealCarriers` of the goods
  back to the sender when it arrives.

  **IB's own — a lost packet gives the deal back.** The original keeps no record
  of a deal once it is sent, so a packet that never arrives costs the sender the
  goods and the carriers, and nobody is told. IB records the deal in
  `World.InFlight` and returns the goods and the carriers when no receipt comes
  home within its wait, as it does for a strike (see "Days before 'lost' forces
  returned"). The fee is not returned. A receipt that arrives
  after that returns no goods. A delivered one tells the sender the deal reached
  the realm after all, and one that found no realm refunds the fee. The deal carries an `ID` that the receipt echoes,
  which is what moved the packet protocol to 5. Deals Out, on the InterPlanetary
  Trading menu, lists a baron's deals still waiting for a receipt.

  **IB's own — the lost receipt.** When no living realm of that name is there to
  take the deal, the original destroys the goods and the carriers and sends no
  report, so its sender cannot tell a lost deal from one still in transit. IB
  sends a receipt saying so, and the sender gets the goods, the carriers and the
  fee back (see "Turned back"). A deal sent before
  Protocol 5 has no record to return, so its goods stay lost.

  **DELIBERATE DIVERGENCE — protection.** The original destroys a deal aimed at a
  realm under New Realm Protection: `resolve_received_trade_offer` (0x043df1)
  checks and returns, so the goods and the fee are gone and neither side is told
  anything. IB refuses that target at the picker instead, where the sender can
  still act on it, and the target lists bracket the realm's letter to make it
  visible (#214). A realm clear when the deal left can still be protected when it
  lands, by the League Coordinator (#450). The deal is then turned back, and
  `IPTradeReceipt.Protected` tells the sender why.

  **On the wire:** `Packet.TradeDeals` out and `Packet.TradeReceipts` back, both
  `json:",omitempty"`. The receipt moved `Protocol` to 4.
- **Special Operations** — the cross-planet bombing and missile set; see below.
- **SDI** — puts gold into the program; the strength it buys is capped at
  `SDIMax` (100%, the original's own clamp; a mod's `[sdi]` can lower it). See
  "The SDI program" below.

### Interplanetary Special Operations

The Special Operations submenu (InterPlanetary Ops → 8) runs the local Bomb
Enemy Targets set against a baron on another planet, plus Send SpyGuy. The
original resolves them by **writing a packet** rather than touching the target:
its handler (`run_bombing_operations_menu`, `BRE.OVR` 0x029ea9) calls
`write_special_operation_packet`, so the strike lands when the packet does. IB
does the same, on the machinery that already carries terror ops.

The menu is numbered 1-8 with no Help item (live capture):

| # | Operation | Price |
|---|---|---|
| 1 | Bomb Food Market | 10,000,000 |
| 2 | Bomb Trading Market | 25,000,000 |
| 3 | Bomb Trade Routes | 25,000,000 |
| 4 | Undermine Investments | 75,000,000 |
| 5 | Nuclear Assault | quoted |
| 6 | Chemical Bombing | quoted |
| 7 | S3-Sabre | quoted |
| 8 | Send SpyGuy | quotes its own, after the target is named |

The four prices are the original's own, off the menu's price column
(`docs/dev/bre-screens.md`), and are fidelity constants in `balance*.go`.

**Items 1-4 are aimed at the PLANET, items 5-7 at a named baron.** What the four
bombing ops wreck belongs to the whole planet — its food market, its trading
market, the trade deals in transit across it, the investments in its bank — so
they carry no realm, and one realm's New Realm Protection has nothing to refuse.
The three missiles ruin land and kill people, so they must name the realm that
owns them, and protection stops them as it stops any strike. The original's menu
handler splits the same way: keys `1`-`4` all branch to ONE shared handler
differing only by an index into a price table, while `5`, `6` and `7` each have
their own (`BRE.OVR` 0x029ea9, dispatch at 0x105a-0x124c).

**What a landed bombing run destroys — BINARY-VERIFIED** from the three branches
of `resolve_received_bombing` (`BRE.OVR 0x04a09a`). Each draws one percentage
per run, shared by every realm and good it reaches:

| Op | draw | site | what it reaches | result |
|---|---|---|---|---|
| Bomb Food Market | `Random(80)+20`, 20-99% | `+0x13d` | the planet's food supply (config `+0x1c`) | loses `Trunc(supply × (pct / 100))` |
| Bomb Trading Market | `Random(5)+5`, 5-9% | `+0x1b7` | every occupied slot's nine For Sale escrow counts (`+0x211`..`+0x231`) | each becomes `Trunc(qty × (100 − pct) / 100)` |
| Undermine Investments | `Random(4)+2`, 2-5% | `+0x2e8` | the first four slots of each occupied slot's investment array (`+0x2c1`) | each becomes `Round(value / 100 × (100 − pct))` |

The investment array is one int32 per day left to maturity: `run_bank` adds a
new investment at `+0x2c1 + 4 × days` (`+0x121a`, in the branch that prints the
two-day minimum), and daily maintenance moves every slot down a day
(`+0x12e3`). So Undermine reaches only what matures within three days, and IB
cuts each of its individual investments in that window. Neither the market nor
the investment branch touches any gold: IB destroyed a quarter of the pending
sale proceeds and of every investment, and burned half the food market, until
2026-09-23; those figures were IB's own. The constants are in
`balance_prices.go`. IB computes the food and investment figures in Real48 as
the original does (`real48.go`): its inexact `pct / 100` and `value / 100` land
one lower on a product that should come out whole, or on an exact half for the
rounded investment. IB computed them in integers until 2026-10-01. The market
form is exact, so it stays in integers.

Every op needs the 500 Bombers the original requires of anything on this
menu, and spends them when it is sent, whatever happens to it at the far end:
the bombing handler subtracts 500 from record `+0x7a` beside the gold, after the
confirmation and before anything is rolled (`ovr_029088 +0x3d0..+0x3e1`), and
each missile branch does the same once `prepare_bombing_attack` has charged it
(`+0x1146`, `+0x1233`, `+0x1689`). The four bombing ops answer to the sysop's
Bombing Ops switch and count against the daily bombing allowance; the three
missiles answer to Missile Ops and have their own once-a-day flags. Each op but
the S3-Sabre also has a switch of its own (IB's own, "The three special-attack
switches" above).

A baron short of the 500 is offered the missing bombers at the market price
once the target is picked and the op priced, and the op carries on once they are
bought (IB's own; the original refuses and stops). The quote names the bombers'
price and the total with the op; when the gold in hand does not cover the total,
the bank is offered first. A purchase is refused if the price moved after the
quote. A league with Buy Military set to No gets the plain refusal, before a
target is asked for.

**A bombing op sends one or more runs at once (IB's own).** The original sends
one bomb per pass through the menu: its shared bombing handler asks
`Send a bomb to <planet>?` and answers a no with `The bomb was not sent.`
(`ovr_029088 +0x10b`). IB asks `Send how many?` once the planet is picked,
quotes the total with `This will cost you N gold.  Accept?` (for one run too,
since the original confirms every bomb), and sends the batch all or none
(`SendBombingRuns`). The count is bounded by the day's remaining allowance and
by `BombingRunsPerSendMax`, and, where the league sells no military, by the
Bombers held. Each run is still its own op: its own price, its own 500 Bombers,
its own slot in the allowance, its own packet record and its own result, so a
batch changed nothing on the wire. The three missiles stay one per send, since
each is once a day.

**New Realm Protection shields the target from a missile, never from a bombing
op — BINARY-VERIFIED.** A baron under protection cannot launch either kind: the
InterPlanetary menu refuses Special Operations as a whole ("The caller's own
shield gates this menu too", under Interplanetary operations). On the receiving board the two resolvers differ.
`resolve_received_sabre_strike` calls `is_under_protection` (`056d:19b5`) at
`+0x457` and fails the strike on it. `resolve_received_bombing`
(`BRE.OVR 0x04a09a`) calls no protection test at all: its per-realm loops for
the trading market (`+0x1d7`) and the investments (`+0x308`) walk slots `A`-`Y`
and skip only a slot whose record `+0x5d` is not positive — an empty slot — and
the trade-deal walker it calls for Bomb Trade Routes (`ovr_050dfb +0x1f9`) reads
no protection field either. So a sheltered newcomer's market listings,
investments and deals in transit are hit with everyone else's. IB matches
(`applyPlanetOp` has no protection test). This section said until 2026-09-23
that protection stopped every op; the code never did.

**The three missiles are NOT the local missiles** — read 2026-09-03, correcting
this section, which had them sharing the local helpers. The receiving board runs
one resolver for all three (`BRE.OVR ovr_0450a9 +0x3c5`, catalogd as
`resolve_received_sabre_strike`; the op type is a byte it switches on at
`+0x5b9`, `+0x62f` and `+0x6b6`), and that resolver carries its own gates and its
own damage bands:

| stage | rule | site |
|---|---|---|
| the realm is still there | identity match, else "no such realm" | `+0x432` |
| New Realm Protection | `is_under_protection` → the strike fails | `+0x457` |
| misfire | `Random(10) == 0` → the strike fails | `+0x467` |
| SDI | `Random(100)` against the strength percentage → intercepted, and reported with its own line | `+0x481` |
| garrison | the target's turrets (nuclear), tanks (chemical) or troopers (Sabre), divided by its total regions + 1; the strike fails when `Random(50000)` is under that AND `Random(10) > 2` | `+0x4c7..+0x5b6` |
| nuclear damage | `10 + Random(5)` percent of the target's regions to waste, capped at 32,000 | `+0x5c0` |
| chemical damage | `15 + Random(15)` percent of the target's PEOPLE, and nothing else — no land, no morale, no support | `+0x636` |

So an arriving nuclear strike ruins a wider band than the local one
(`7 + Random(3) - Random(3)`), and an arriving chemical strike is a
population weapon alone where the local one ruins land, gasses a flat fifth and
breaks morale and support. (`whatsnew.doc` lists "InterPlanetary Chemical
Missiles" among the strikes that make waste; the routine never touches land,
and a victim's capture agrees: its waste after an arriving nuke and chemical
strike is the nukes' share alone.) There is **no interplanetary biological
strike** at all: the menu has none and `game/ipreport.dat` carries no line for
one.

The outcome lines come from that file — the planet's news line and the reader's
own event line, in pairs, for each of the four nuclear outcomes, four chemical,
and three S3-Sabre (`^SPECIAL_OPERATIONS`), with the attacker's own report in
`^SPECIAL_RESULTS`. The chemical pair names no figure to the victim ("killed
several million people in chemical bombings!") while the attacker is told
"killing %A million people!", and the nuclear pair names the region count to
both.

**IB matches the gates and the bands** (#255, 2026-09-05). An arriving nuclear or
chemical strike runs `arrivingNuclearEffect` / `arrivingChemicalEffect` against
the bands above, behind `arrivingMissileStopped` — the misfire, SDI, then the
garrison roll (`MissileDefenseRoll`, `missileGuarded`, since 2026-10-01), after
the realm-found and New-Realm-Protection gates the resolver already applied to
every special op. The chemical strike touches nothing but the population. The
garrison sets the same failure flag the misfire does, not the SDI one; IB
reports it as its own outcome (`guarded`) so both planets can say what stopped
the missile. A realm with 50,000 or more of the unit per region stops seven
missiles in ten; one with 5,000 per region, about one in fourteen. The S3-Sabre
takes it too, against troopers, ahead of IB's backfire.

All three missiles meet the gates, the S3-Sabre included: its invented 3-in-10
delivery roll is gone, replaced by the misfire the resolver actually carries.

One knowing difference remains. The **32,000 ceiling converts for people and not
for regions**: the original counts population in millions, so the same figure is
`IPMissilePeopleCap` = 32,000 × `PopBREUnitScale` here, while a region is a
region in both games. IB's event text also still names exact figures in both
directions where the original tells the victim "several million".

**What a Special Operation posts to the target's planet — BINARY-VERIFIED (#288).**
Each of the original's two receivers makes ONE call to the news writer, reached
by every outcome except a realm that is not there:

- **Missiles** (`resolve_received_sabre_strike`, `+0x0d1a`). The line is
  `^SPECIAL_OPERATIONS` entry `4 × (op − 1) + 1`, the failure form, when the
  strike failed, and two further on, the success form, when it did not. The
  failure flag is set by New Realm Protection, the misfire and the SDI roll
  alike, and by the garrison roll at `+0x540` (turrets, tanks or troopers per
  region against `Random(50000)`, then `Random(10) > 2`; see the table above).
  When the SDI stopped it, the resolver appends a sentence naming the
  shield to the same line. A backfired S3-Sabre is NOT a failure there — the
  backfire is the last row of the Sabre's damage mapper — so the original's
  target planet reads the success form for it.
- **Bombing ops** (`resolve_received_bombing`, `+0x0483`). One `Random(3)` roll
  at the top decides the run: two in three fail, and the planet reads
  `^BOMBING_HITS` line 1, which names the sending realm; otherwise it reads that
  operation's own line, which names nobody. The effect is a percentage of
  whatever is there, applied without checking there is anything, so the
  original has no line for a run that found nothing.

The firer's own board posts too (`process_sabre_return`, `process_bombing_results`),
from `^SPECIAL_RESULTS` and `^BOMBING_RESULTS`. For a missile that is every
outcome: `process_sabre_return` (`BRE.OVR 0x046045`) calls the news writer at
`+0x1051` on the branch taken by a nuclear or chemical strike and by any failed
strike, and at `+0x1107` on the branch taken by an S3-Sabre that landed.

IB posts one line on the target's planet for every outcome but a missing realm
or a misfire,
chosen by the outcome and worded as IB's own (`missileNews`, `planetOpNews` in
`ibbs_special.go`):

- a hit
- an SDI interception
- a missile the target's garrison brought down
- an S3-Sabre that backfired
- a Sabre that reached its target and did negligible damage
- a protected realm
- for the bombing ops, a run that found nothing to wreck
- for the bombing ops, a run driven off by the landing roll before it arrived

A misfire is the one missile outcome with no line on the target's planet: the
target reads it as a personal event instead, one of the failure lines (below).

**Who is told in person — BINARY-VERIFIED, and IB matches since
2026-10-01.** The news is the only channel the original never skips; the
per-realm event (the report a baron reads on their next turn) is written
selectively:

- **Missile, target's board.** The realm is told in person of every outcome
  but an SDI interception: the event writer at `+0x0d8a` is skipped when the
  SDI flag is set (`+0x0d2c`). A Sabre that landed is told by its own row at
  `+0x07d6`, which runs before the damage switch, so even a hit that took
  nothing is reported. IB told the target of an interception, and nothing of a
  failed or negligible Sabre, until then.
- **Missile, firer's board.** `process_sabre_return` posts the news line for
  every outcome; a nuclear or chemical strike is then told to the firer in
  person (`+0x10b1`), a Sabre that landed too (`+0x116b`), but a failed Sabre
  is NOT (`+0x1056` skips it). IB tells the firer of a failed Sabre in person
  too, a deliberate divergence (see "Screen output that deliberately diverges").
- **Bombing ops, both boards.** News only. `resolve_received_bombing` and
  `process_bombing_results` each call the news writer once and the event
  writer never. IB filed an event with every realm on the target planet and
  with the firer; the firer's planet news names the share destroyed, as the
  original's success line does (food, trading market, investments; no figure
  for the trade routes). The target's board writes the share as a sentence in
  the report that rides home ("37% of the supply burned."), and the firer's
  line appends it. The captures agree: `cap/eots-ibbs-02.cap` and
  `-03.cap` show bombing outcomes on both planets' news screens and in no
  realm's turn report, and missile hits in both. One deliberate exception: a
  trade deal Bomb Trade Routes cut into is reported to its two parties as an
  event (see "Screen output that deliberately diverges").

Until #288 every outcome past protection posted "X struck Y", so a
missile that backfired read as a hit on the target's planet while the firer's
report said it failed. Two places where IB's line knowingly differs from the
original's choice:

- **A backfire is reported as a backfire**, not as the success form. It is what
  the firer's report and the target's recap both say, and the two planets'
  lines now agree with them.
- **A bombing run that landed on nothing says so.** The original cannot reach
  that case; IB can, because its effects are the local ops' and report what
  they destroyed.

**Failure lines — IB's own.** Three kinds of failure each read one fixed line
(`internal/game/flavor.go`): a missile that misfired, a bombing run driven off,
and a caught agent (interplanetary Terrorist Ops and the local covert ops
alike). The missile and agent lines come in halves, the target's event and the
report the firer reads, both filled on the board where the strike lands. The
bombing run has the target planet's news line alone, because it has no firer
event: the firer is told through its planet's news only, and a run that fails
sends home an empty report. IB picked one of several wordings at random until
#409.

A Sabre backfire's count of new regions appears in the target's event and the
target planet's news. The firer's planet line gives no count, since the land is
settled on the target's board and does not travel.

**The landing roll covers all four bombing ops** (`bombingLands`,
`BombingLandOdds`), as the receiver's `Random(3)` at `+0x11b` sits ahead of its
switch on the op type at `+0x12e` and a non-zero roll jumps straight to the news
and report at `+0x3d5`. IB rolled it for Bomb Trade Routes only until
2026-09-23. A run that fails it touches nothing, and the planet's line names the
sending realm, as the original's failure line does.

**The firer's planet reads a line for every missile outcome** too
(`missileReturnNews` in `ibbs_return.go`), agreeing with the target's:

- a hit
- a misfire
- an SDI interception
- the garrison
- New Realm Protection
- a backfire
- a Sabre that did negligible damage

The answer carries the outcome home as a narrower
`Outcome` value — `misfire`, `intercepted` or `negligible` where it said
`failure` — which needed no `game.Protocol` bump, since the field and its
signed bytes are unchanged for a board that predates the values. A `failure`
from such a board gets a line saying only that the strike failed. IB's firer
posted for a backfire alone until 2026-09-23.

**The firer's planet reads a line for every bombing outcome** as well
(`bombingReturnNews`): a run that landed, one driven off by the landing roll,
and one that landed on nothing. `process_bombing_results` (`BRE.OVR 0x04a4a6`)
has one branch, at `+0x501`, which only picks the failure or success line, and
reaches its news call at `+0x0622` either way. The answer carries `drivenoff`
or `nothing` in `Outcome` where it said `failure`, on the same no-bump terms as
the missile values; a `failure` from an older board gets a line saying the run
came to nothing. The driven-off line names what the run was sent at and no cause:
the roll is chance, so nothing on the target planet turned the bombers back.
IB's firer posted nothing for a bombing run until 2026-09-23.

**Interplanetary missile prices — binary-verified AND capture-confirmed.** The
three missiles are priced off the TARGET's last-known territory, at a rate of
their own each, and the product is held between 1,000,000 and 1,000,000,000:

| Missile | gold per region of the target |
| --- | --- |
| Nuclear Assault | 2,559 |
| Chemical Bombing | 2,694 |
| S3-Sabre | 4,453 |

`prepare_bombing_attack` (`BRE.OVR ovr_029088 +0x4e4`) branches on the menu key
and multiplies one per-target longint by each constant. Which field that longint
held was settled by capture rather than by reading further: `cap/eots-ibbs-02.cap`
quotes three costs against `Pirates Ahoy!`, whose IPScores row reads **8,112**
Territory, and 20,758,608 / 21,853,728 / 36,122,736 divide by it exactly; a
fourth quote of 15,340,585 is 4,453 × 3,445 against another target.

Three things follow, all of them differences from the local path:

- The rates are NOT the local ones (a local nuke is 3,543 a region against
  2,559 here), so the two paths being priced differently is the original's
  design.
- There is **no `StrikeCostCap`** — the 50,000,000 literal is in all three local
  routines and in none of these branches. The clamp is a different one: the
  product goes through `max_i32` against 1,000,000 and then `min_i32` against
  1,000,000,000 (`+0x58b`), so a strike at a small realm still costs a million
  and none costs more than a billion (`IPMissileCostMin`/`Max`; IB had no clamp
  until 2026-10-01).
- The price is quoted as `Cost: N Gold` AFTER the target is chosen, which is why
  the menu's price column is blank for these three: the column was never where
  it lived.

IB priced them off the LAUNCHER until 2026-09-18, reasoning that a board cannot
know how big a realm on another planet is. It can — the scores it imports carry
`Land` per remote realm, which is the same Territory column the capture reads —
and `World.RemoteLand` is that lookup. A realm this board holds no scores for
cannot be priced, and the engine refuses the launch rather than sending a free
missile (`ErrNoTargetSize`); the menu only offers scored barons, so that guard is
the engine refusing a call the menu would not make. **No sysop dial scales any
of the seven.** The bombing handler charges the price table at `DS:0x7c2 + 4 ×
key` as it stands, and nothing in either binary writes that table, so the
Terror Costs level never reaches it. IB scaled the four bombing ops by it until
2026-10-01.

**One IB decision**, not established from the original:

- **A lost packet returns nothing.** A Special Operation commits no agents,
  and its gold and 500 Bombers were spent on launching it, as the original
  spends them. The sender is told the strike was never heard of again rather
  than left waiting.

### The SDI program

The shield is a pot of gold rather than a level bought outright. Its screen
shows four figures — Total Funding, Yearly Maintenance, Funding / Region,
Current SDI Strength — then the turn's allowance and the funding prompt.

Two of its rules are **capture-verified**, fitting all seventeen consecutive SDI
screens in a live league game exactly, from an empty program to just over seven
million gold (`docs/dev/bre-screens.md`):

- **Upkeep** = 4% of total funding, billed every turn even though the screen
  calls it yearly.
- **Spending allowance** = 20% of total funding, never less than 250,000, and
  refilled every turn. Gold goes in only in whole thousands, which the screen
  says outright. BINARY-VERIFIED further (`BRE.EXE` 0x6305-0x6386): the
  allowance is set **once a turn**, from the funding at that moment, capped at
  **250,000,000**, and each deposit is subtracted from it. It does not grow
  with the deposits made during the turn; IB let it, until #290.

  **Deliberate divergence:** the original takes the whole amount typed and
  credits only the whole thousands in it, so 800 gold buys nothing and 1,500
  buys 1,000. IB takes only what it credits and says when nothing went in.

**Strength is BINARY-VERIFIED** (`BRE.EXE` resident `056d:1139`, the routine every
reader of the percentage calls):

```
strength% = trunc(sqrt(funding / (10 x (totalRegions + 1))))     clamped 0..100
```

The original stores the pot in **whole thousands** and computes
`thousands * 1000 / (regions+1) / 10` before the square root, which is the same
figure. It reproduces all sixteen captured screens exactly at that game's **8,321
regions** — the Terrorist Ops price on the surrounding menu is `regions × 64` (base per-region cost at opsToday=0),
which pins the count — so land is a divisor of the shield and not just of its
cost. Two consequences worth stating: taking land thins your own shield, and each
further percent costs more than the last (the curve is quadratic in the
percentage).

That also explains the screen's `Funding / Region: 0,000 Gold` line, previously
recorded here as an unexplained defect. It divides the stored thousands by the
region count and prints a literal `,000`, so any realm funding under 1,000 gold
per region reads as zero. The label is honest; the granularity is coarse. IB
prints the gold figure the label describes — a deliberate divergence.

IB keeps the funding and works the percentage out whenever it is read
(`World.SDIStrength`), so it always follows the land held and the rules in
force. The figures in this section are the base game's; a mod can change them
under `[sdi]` (`docs/mod-reference.md`). The interception roll is drawn whatever
they are.

One thing is still **not** established:

- **What underpaying the upkeep does.** The captured player always paid in full.
  IB scales the program back to what was funded; without some consequence the
  upkeep would be optional and an unmaintained shield would defend as well as a
  maintained one.

#### What the shield reaches — BINARY-VERIFIED

Every reader of the percentage calls the same resident routine, so its call list
is the whole of the mechanic. There are **seven call instructions in four
routines** — the earlier note here said "four call sites", which conflated the
two counts:

| where | site | what it does |
|---|---|---|
| `show_empire_status` | `BRE.OVR 0x19b48`, `0x19b7f` | tests `> 0` to decide whether to print the line, then formats the number |
| `run_interbbs_menu` (SDI Program screen) | `0x212f3`, `0x215df` | prints the strength on entry and again after gold is added |
| arriving interplanetary attack (`ovr_03f4a0`) | `+0xed6` | inside the A..Y loop that builds the planet-wide land-weighted average |
| arriving interplanetary attack (`ovr_03f4a0`) | `+0x10aa` | the named defender's own shield, applied to the incoming force |
| arriving missile (`ovr_0450a9`) | `+0x481` | the interception roll — one resolver, so it covers the arriving nuclear and chemical strikes as well as the S3-Sabre |

- **Missiles** arriving from another planet are *intercepted*, not discounted:
  `Random(100) <= SDI x 0.5` stops a nuclear missile, a chemical one or an
  S3-Sabre outright, since one resolver handles the three. Hence "up to 50%".
- **Jets** on an arriving strike fight at `1 - SDI x 0.3/100`, **bombers** at
  `1 - SDI x 0.2/100` (truncated). Linear in the percentage; the published "up to
  30% / 20%" are what they reach at SDI 100.
- **A GROUP attack faces no shield at all.** The whole-planet path averages every
  living realm's SDI by land and then divides by 100 a second time
  (`ovr_03f4a0 +0xf18`); no average can reach 100, so the truncated result is
  always zero. Only a strike aimed at a named baron meets a shield. IB follows
  this rather than correcting it — it is what the original does, and the
  alternative reading would be a guess.
- **Nothing local is touched.** Not a neighbor's attack, not a nuclear, chemical
  or biological missile (#103), and not the Gooie Kablooie (#111). IB applied
  `(100 - SDI)` in four such places until 2026-08-14; all four were IB's own
  invention and are gone.

**Picking a planet is one prompt everywhere.** BRE asks
`Enter Planet Name or Number (? for list)` on every screen that needs a planet —
the Spy Database's viewer and the IP Messages screens both, from the live
capture — and `?` draws the red-ruled "List of Planets" table of number, planet
name and location. The number is the planet's **roster** number (`ibnodes.dat`,
BRE's BRNODES.DAT), so a planet keeps the same number on every screen; a board
heard from over a packet but absent from the roster is numbered on after it.
The list includes the board you are calling from.

IB routes every planet pick through it (`pickPlanetNamed`):

- Create Group Attack
- Indiv. Attack Force
- the spy and terrorist targeting
- the Gooie Kablooie
- IP Messages

A name must be typed in full (case-insensitively) — whether BRE
accepts an abbreviation was never observed, and guessing would risk sending to
the wrong planet. An IB divergence: a message addressed to your OWN board is
delivered locally rather than queued as a packet, which would otherwise leave
for a transport with nowhere to take it. It reaches every realm there but the
sender, who keeps the sent copy.

### Travel Times (binary-verified)

BRE's "Average Turn Around Times to All BBSes" is a measurement of the
*transport*, kept per node in `DATA\TIMES.BR` (255 six-byte reals, indexed by
node number, in days). Read from the overlay routines at `BRE.OVR`
0x445B0-0x44770 (the loader/saver and the `TIME_CHECK` handler) and 0x23D70 (the
display):

- **The probe.** A record of `{fromNode, toNode, sentStamp}` is sent to every
  other active node. The receiving board's only job is to send it back
  **unchanged**, with the two node bytes swapped; the stamp is never rewritten,
  so what the originator finally measures is a full round trip.
- **The average**, folded in when the echo comes home:
  `avg = (avg + 2*elapsed) / 3` — weighted two-to-one toward the newest sample,
  so a transport that changes speed is reflected within a few exchanges rather
  than being diluted by every trip ever made. A board with `avg == 0` has never
  completed one and reads "No Data".
- **The display** quantizes before printing: under two days it shows
  `round(days*240)/10` as `N.NN hours`; at two days or over,
  `round(days*100)/100` as `N.NN days`. Colors are BRE's — bright green for
  hours, cyan for days, red for "No Data" — and each row is the planet name in a
  30-column field with the figure straight after, between two 75-column inset
  rules.

**A league can set a minimum travel time** (`Config.MinTravelMinutes`, #110,
IB's own): minutes, 0 to 720 (`MaxTravelMinutes`), default 0 for none. BRE has no
such rule; its leagues polled a few times a day, and an always-on link can carry
a strike and its result in minutes, which leaves the target's players no time to
answer.

- It is a round trip, as the Travel Times figures are. Each packet takes at least
  half of it.
- It is a league rule, sent in the ruleset (`LeagueConfig.MinTravelMinutes`).
- The receiving board enforces it. A packet stays in the inbound directory until
  half the minimum has passed since `Packet.Sent`, so time in the mail counts
  (`World.TravelTimeLeft`, `store.leftTraveling`).
- Every packet but a freeze or thaw order is covered: results, probes and the
  Coordinator's other orders included. A strike's forces are away for at least
  the minimum, and Travel Times shows the wait as part of the round trip.
- A hub passes on a packet for another board at once. The wait covers the
  whole trip, not each hop.
- One sender's packets are applied in the order it sent them, so a later packet
  waits behind an earlier one. A receipt that listed the later one alone would
  tell the sender the earlier one was lost.
- A freeze order is applied on arrival, with whatever the Coordinator sent before
  it. Nothing waits on a frozen board, so the league drains and a thaw counts at
  once.
- The lost-forces timer leaves an item alone while its answer waits
  (`World.NoteAnswersWaiting`).
- A send time in the future (the sender's clock is ahead) or missing is replaced
  by the time the file arrived, so a packet waits at most the whole minimum here.
- The ceiling keeps a round trip inside the shortest lost-forces wait, which can
  be 24 hours.
- A send time that is too early shortens the wait or skips it, and nothing
  reports it. A sender whose clock is behind writes one, and so could a board
  that runs a changed build.

**IB adds two smaller units** (`TravelSecondsCutoff`, `TravelMinutesCutoff`): a
round trip under a minute reads in seconds, under an hour in minutes, and a real
measurement is never rounded down to zero. BRE never needed them — a league
polling a few times a day is measured in hours — but a modern always-on link
answers in seconds, where BRE's format prints `0.00 hours` and reads as "never
measured". The stored figure and the averaging are unchanged; this is the
display only, and it is a deliberate readability divergence.

**IB also shows how old each figure is, which neither game's stored average
carries.** The average is written only when a probe completes the round trip
home, so a link that stops delivering freezes the screen at its last good
measurement — indistinguishable from a fast one, and probing more often does not
help, since each probe only queues into an outbox that is not draining. Nothing
else catches it either: the transport fault counter counts packets that ARRIVED
and could not be read, so a board receiving nothing at all reports zero faults.
A board showed `40 minutes` through a three-day outage on that combination.
`World.TravelSeen` stamps each arrival and the screen appends `(N days old)`
once the newest completed trip is older than `TravelStaleDays` (2 — a probe goes
out on every planetary run, so even a board that runs the step once a day
completes a round trip well inside it). A figure carried over from a world saved
before the stamp existed is left unmarked, rather than being called fresh or
stale on no evidence.

IB implements the mechanic as described, except for how often it probes.
Constants: `TravelAvgNewWeight`, `TravelAvgDenom`, `TravelHoursCutoff` in
`balance*.go`. The stamp is RFC3339, so boards in different time zones measure
the same interval.

**IB probes on every planetary run; the original probes once per game day.**
This is a deliberate divergence (#287). BRE sends its probe from daily
maintenance, and IB did the same until #287, which cost two things: a probe lost
to a dead link got no replacement until the next game day, so a link that came
back stayed marked stale for up to a day; and a board whose game day stopped
moving (nobody playing, no scheduled `-maint`) sent no probes at all (#289).
Probing on every run (`World.PingTravelTimes`) makes the screen follow the
transport at the rate the transport moves. The price is comparability: a board
that runs more often folds more samples into its averages, so its figures react
faster than a slower board's. The probes ride along with whatever else the run
is sending, adding at most one small packet per board per run, plus its echo.
`-full` is a planetary run too, so a board that uses it also probes once per
caller. That is kept: `-full` exists to move packets at the moment a caller
enters, and a probe is part of that. It never replaces the scheduled `-maint`
a league board needs.

### IP Messages

Interplanetary mail is addressed to a **planet**, not to a baron: it lands in
the mailbox of every realm on the receiving side. The menu (live capture) is
Single Planet, Select Planets, All Planets, Allied Planets, Planet Coordinator,
Quit, drawn as a 25-column cyan box. Naming a planet shows "Our current
relations with X" first; the text is then written in the same 20-line editor
local mail uses.

**All Planets includes the sender's own board**, whose realms get the message at
once, as any message addressed home does; the other boards get a packet each.
Whether BRE's All Planets reaches the sender's own board has not been checked.

**Single Planet then asks WHO on that planet.** Naming the planet is only half
the address: BRE follows it with the same `(A-Y,Z=All,?=List) Send to:` toggle
list local mail uses, over a roster of the barons on the chosen planet. Captured
live (`cap/eots-ibbs-01.cap`, and see docs/dev/bre-screens.md, "IP Messages: the
recipient picker") and read out of `send_interbbs_message` (`BRE.OVR` 0x1f335),
which calls the recipient prompt at 0x1ed14 and a per-letter toggle at 0x1f1ac:

- A letter toggles that realm on the list; the same letter again takes it off,
  rubbing the echo out with `BS`/space/`BS` and re-drawing what is left.
- `Z` applies that toggle to every letter A..Y, so it marks all from an empty
  list and CLEARS all from a full one. It does not close the prompt.
- `?` draws the roster — `-*Players at <planet>*-` over Id / Empire Name /
  Territory / Score / Networth — and asks again.
- RETURN closes the list. With nothing marked the capture goes straight back to
  "send another message?" without opening the editor, so an empty list sends
  nothing.
- The prompt is only on **Single Planet**. The other four modes address a planet
  or an office and never letter a realm.

IB sends one packet message per marked realm, each narrowed with
`IPMessage.ToEmpire` (the field the author-only reply already used).

**Every copy carries the WHOLE address, so a reader can see who else got it.**
BRE renders the address as a run of realm letters — `Message To  : ABCDE`,
captured live on a five-realm planet (`cap/eots-ibbs-02.cap`) — exactly as the
local mail reader does. Because IB sends one message per recipient, each copy
would otherwise know only itself, and a reader saw a single letter and could not
tell whether the message went to them alone. `IPMessage.ToEmpires` carries the
list (omitempty, added under Protocol 2); the receiving board renders it in its
OWN empire order and drops any realm it does not have, since the sender's roster
can be stale. A planet-wide message needs nothing on the wire — the receiving
board renders every living realm's letter from its own roster. Fixed 2026-09-01;
the interplanetary path was the only one that had it wrong.

Two addresses are narrower than a planet. **Planet Coordinator** reaches the
receiving planet's elected Coordinator alone — BRE heads such a message
`Message To  : Coordinator`. And a **reply** may be sent to its author alone;
see below.

**Allied Planets** writes to every planet the board's own diplomacy chart calls
Allied (see Planetary diplomacy, below) — the one thing that chart drives rather
than describes. A message to a planet reaches every living realm there,
computer barons included, which is the same reach the local "send to all" has.

**The letters are each realm's own at home**, as BRE's are. BRE holds every
planet's whole 25-slot empire array, so a remote picker letter carries the same
gaps its home board shows: the captured rosters run `(A) (B) (D) (E)` for
months. IB reads the letter from the scores packet, which lists only living
human realms, so its rosters skip letters the same way. It lettered the rows of
the packet from A with no gaps until v0.3.2 (#332). See "Realm slots", above.

**IB diverges on one point.** A planet with **no known player** is not written
to, in any of the five modes: All Planets and Allied Planets leave it out, and
the other three refuse it by name. Its last scores packet said it has no human
realm, or, for a newly listed board, none has arrived yet. BRE has every
planet's array either way and always asks. A planet that emptied after its last
scores packet can still be written to, and that message bounces (below).

**Arriving mail posts no news, on either planet.** BRE's inbound handler
(`process_interbbs_message_packet`) writes `DATA\MSG.BRF` and touches no news
file, and no news or report template carries a message category. IB filed a
planet news line for each arrival — naming the sender of a planet-wide message,
and reporting one addressed to the Coordinator or to a realm that had since
died — which put private mail in front of the whole planet. Removed 2026-08-18
(#146).

**A message to a Coordinator on a planet that has elected none, to a realm
that has died or was mistyped, or to a planet where no realm is alive, now
bounces back to its sender — a deliberate divergence, decided 2026-09-13, not a
fidelity fix.** It went undelivered and
unreported for over a year; disassembling `process_interbbs_message_packet`
(`BRE.OVR` 0x048f2f) settles what it does on this point too: the handler is
file I/O only — `rewrite_typed_file`/`seek_typed_record`/`write_typed_record`
and nothing else — with no check that the addressee exists and no call that
queues a reply. **BRE has the same silent failure IB just removed for arrivals,
and never tells the sender either.** IB chooses to do better: `deliverIPMessage`
sends these failures back as an ordinary `IPMessage`, addressed to the
original sender with `FromEmpire` left empty — a notice from the planet, not
from a baron, which is also the loop guard: a bounce is never generated for a
message whose own `FromEmpire` is already empty, so a bounce that cannot itself
be delivered (the original sender has since died too) dies quietly instead of
answering forever. The notice reads as an ordinary message: the reason, then
the original's date and address, then its body — mail, not a recap event. The
reason travels as data (`IPMessage.Bounce`, Protocol 6) rather than as words,
because the board that bounces a message cannot know who will read the bounce;
the reader's board words it in the reader's language, with the original's date
on the reader's clock like the stamp above it (#313). That is deliberately different from how an unreachable strike or
terror op reports home (`applyAttackResult`, `OutcomeNotFound`, a private
recap line): a message has a natural place to be handed back — the mailbox the
sender already reads — where a strike has nothing else to show. The two are not
meant to converge.

**Replying is BRE's own.** It ships a SECOND message reader for interplanetary
mail (`DATA\MSG.BRF`, strings at `BRE.OVR` 0x1F94C), separate from the local one
(`DATA\MSGS.DAT`, 0x1DC0E). It heads the box `Message From: <realm> on <planet>`,
offers the same R/D/I/Q, and asks **`Public Reply?`** — yes sends the answer to
the whole of the author's planet, no to the author alone. It then offers
`Quote Message?` with a first and last line to quote, and quotes under a
`Quote From <realm> Of <planet>` header.

IB implements the addressing (`IPMessage.ToEmpire` carries an author-only reply,
`Message.FromBoard` the route home), the "Public Reply?" prompt, both headers,
and the quote (below). One divergence: IB has a **single mail reader** that
names the planet when a message came from one, where BRE keeps a separate
interplanetary reader. The screens read the same; the duplication is not worth
reproducing.

### Planetary diplomacy

Each board keeps a chart of where it stands with every other planet: **Enemy**,
**None**, **Peace** or **Allied**. It is shown by InterPlanetary Ops → Diplomacy
List, and beside every planet a player names ("Our current relations with X").

It is **not** a treaty system, and BRE says so on the screen that edits it
(`BRE.OVR` 0x23425): the chart "is *not* official… None of the info in this
chart is official. (ie, none of this is forced nor reported to the other
planets.)" So:

- **In BRE the value binds nothing.** Calling a planet an Enemy does not stop a
  treaty, a trade or an attack, in either direction.
- **IB gives it two jobs**, both IB's own: "Allied Planets" addresses a message
  to every planet marked Allied, and — since interplanetary trading (#47) — a
  baron may only bid at a planet's market while this board marks it **Allied**.
  `SendTradeBid` refuses otherwise, and `resolveRemoteTradeBid` re-checks on
  arrival, so an alliance dropped while a bid is in transit sends the gold back.
  Since the chart never rides a packet, each side gates on its OWN view: the
  buyer's board must call the seller's planet Allied to send, and the seller's
  board must call the buyer's Allied to fill. Proven live 2026-08-15 between two
  Mystic boards.
- It never rides a packet. Two boards can hold contradictory views of the same
  pair and neither will ever learn of the other's.
- Only the elected **BBS Coordinator** may change it, on a Diplomacy
  Modification screen: pick a planet, then answer `Change status to War, None,
  Peace, or Ally?`. *War* files Enemy and *Ally* files Allied — the prompt's
  words and the display words are two different tables in the original
  (`BRE.OVR` 0x23530 and `BRE.EXE` 0x158b5).

One thing reads it rather than displaying it: **Allied Planets** on the IP
Messages menu addresses the planets it calls Allied.

### Electing the BBS Coordinator — BINARY-VERIFIED

The Coordinator is elected by the planet's own barons, from the System Menu's
**Coordinator Vote** (`5`), and the vote may be changed at any time.

- **A baron still under new-realm protection cannot vote.** BRE draws the menu
  item only after the protection predicate clears the caller
  (`show_game_settings`, the guard at `BRE.OVR` unit `ovr_013753` +0x082f).
  IB matches this. The original's turn-opening Coordinator notice contradicts
  the guard — it tells every voter to change the vote in the system menu, the
  one menu the same routine has just left the item out of. **IB diverges on
  that second line**: a protected realm is told how many turns are left instead
  (`docs/dev/bre-screens.md`).
- **Every realm holding a slot is a candidate — protected realms included, and
  yourself.** The ballot is the shared realm picker
  (`choose_target_empire`, `BRE.OVR` 0x01aa99), which builds its key set from
  one test, the slot's player id > 0. Its two extra filters — the target's net
  worth must be positive, and the target must not be protected — ride an
  argument the vote passes as 0, and the exclude-yourself branch rides another
  it passes as 1. **IB excluded protected realms until 2026-08-18**, which in a
  young game left a voter with only their own realm on the ballot (#149).
- The office goes to the living realm with the most votes; IB breaks a tie by
  net worth, which the original does not state.

**Every turn opens by telling you where you stand.** The moment Play Game is
chosen, before the "since your last play" recap and only in an InterBBS game,
BRE prints one of two lines (`run_door_session`, `BRE.EXE 013a:0cf7`, behind the
InterBBS flag at `0x6a9a`; it compares the elected Coordinator's id against the
caller's own):

- to the Coordinator, that they hold the office;
- to everyone else, the realm their vote is currently for, and that the vote can
  be changed from the System menu.

The office and the realm name are the bright segment of the line, the rest the
body color. A baron who has not voted is named **"No one"**: the formatter
(`format_no_recipient`, `BRE.OVR 0x0176f`) falls back to that literal when the
stored vote is not a realm letter A-Y, and takes the same path when the realm it
names has zero net worth — so a choice that has since died reads the same as
never having chosen. The line is one sentence in every case.

The notice does not test protection, so a realm still under protection is told
where to change a vote it cannot yet cast — the menu builder having just left
that item out (above). **IB copies both halves**, contradiction included: the
line is printed to everyone, and the item appears when protection ends.

IB implements all of this. One thing is not established from the original: the
color it prints **Enemy** in (the capture only ever showed the other three, so
IB infers bright red). The hotkey is settled — BRE's Coordinator Ops menu has
**four** items keyed `1`-`4` and this screen is `2` (see the table in
`docs/dev/bre-screens.md`); the "eight-item menu, IB uses `D`" this file used to
record came from the same misread string that section corrects. A league reset clears the chart, since the
Coordinator who filed it is cleared with every other empire.

### Directives from CO — IB's own

The original has no such feature. In an InterBBS game the Messages menu carries
**Directives from CO** (`D`): the BBS Coordinator's standing notice to the
planet, drawn in the mail reader's box with `Message To  : All` and the stamp it
was posted at.

- A player who is not the Coordinator is shown the directives straight away.
- The Coordinator is asked **`[R] Read, [W] Write, [A] Append, or [E] Erase>`**,
  and Enter reads. Write opens the message editor and replaces what is posted.
  Append opens it with the current lines already in it, as a reply opens with
  its quote, so the directives stay within the editor's 20 lines; on a full set
  it says so instead of opening the editor. Saving an empty editor erases them.
  Erase asks `Erase the current directives?` (default No). The office is
  checked again when the change is saved.
- **Every choice of Play shows them**, to the Coordinator as well, right after
  the Coordinator notice, and also when no turns are left.
- They stay up when the office changes hands, until the new Coordinator writes
  or erases them. They come down when the realm that wrote them is removed from
  the game, however it is removed. A realm rename carries over to their sender
  line. A new game clears them. They are never sent to another board.

### Quoting a reply

Both of BRE's readers offer the same quote, and IB's one reader does it for
local and interplanetary mail alike (captured live, `cap/eots-ibbs.cap`):

- **`Quote Message? (Y/n)`** — default **Yes**.
- **`First Line to Quote:`** and **`Last Line to Quote:`**, in the message's own
  line numbers. The bounds are forgiving, not strict: the captured reply answered
  20 for a message one line long and was quoted without complaint. In IB a line
  past the end meets the same clamp-and-confirm every over-max entry does (#9) —
  the figure is corrected to the message's length on screen and a **second Enter**
  commits it, so an over-range answer costs one extra keypress rather than an
  error.
- The chosen lines open the editor **already in it**, each prefixed `> ` under a
  `> Quote From <realm>` header (`> Quote From <realm> Of <planet>` on the
  interplanetary side). They are ordinary editor lines from there on — numbered,
  counted against the 20-line limit, and cleared by `/C` with everything else.
  BRE numbers them in blue where a line being typed is green, and IB does the
  same.
- A line that was **already** quoted carries over like any other, nesting as
  `> > `. Choosing the range is what keeps a long exchange from growing without
  bound — IB used to drop previously-quoted lines instead, which it no longer
  needs to do now that the range is asked for.

IB's own additions to the range prompts are the `(suggested; max)` hint every
other numeric prompt carries — BRE pre-fills the field with the value instead,
which IB's line reader cannot do — and no quoting at all when the message being
answered is empty.

## Diplomacy

**One relation per pair (BRE-faithful, #88).** Two empires hold exactly ONE
relation at a time, so forming a pact **replaces** whatever stood before —
trading a Full Defense Alliance for a Tariff Trade Agreement gives up the
alliance. IB previously kept a list and let realms stack every benefit at once.
The relation enum, decoded from BRE.OVR's value→name dispatch (table at 0x1C0E3):

| value | relation | | value | relation |
|---:|---|---|---:|---|
| −1 | Enemy | | 4 | Terrorist Prevention |
| 0 | None | | 5 | Intelligence Alliance |
| 1 | Tariff Trade Agreement | | 6 | Technology Agreement |
| 2 | Protective Trade | | 7 | Full Defense Alliance |
| 3 | Free Trade Agreement | | 8 | Declaration Of War |

This is also the independent confirmation that **6 is Technology Agreement**, the
value the Technology Agreement research bonus keys on. Menu index equals relation
value for 1–8, so the Diplomacy menu's numbering *is* the enum.

**Declaration Of War is a menu item in the original as well as a relation
label** — `(8) Declaration Of War`, between Full Defense Alliance and View
Treaties, captured live from BRE's own Diplomacy Menu
(`cap/nuke-waste-20260912.cap`). Its menu index is its relation value, as the
table above says of 1–8.

This corrects what this file and `World.DeclareWar` both said until 2026-09-12
(#242): that the original had no such item and the string was a label only. The
reading behind that took the menu's own consecutive ShortString table — the
Turbo Pascal idiom where declaration order is menu order — for a list of relation
names. `run_diplomacy_menu` calls `format_diplomatic_status` to draw its items
from exactly that table.

**The declaration is free; the breach is not.** The two are separate paths and
only one of them charges:

- **Attacking a realm you hold a pact with tears the pact up and costs a quarter
  of both popular support and military morale** (`World.BreachTreaty`, called
  from the menu before the force is chosen and again from `Attack`). The pair is
  left with **no relation**, not at Enemy: the original zeroes both rows.
- **Declaring war costs nothing** (`World.DeclareWar`). `break_diplomatic_treaty`
  holds the charge and has exactly one caller, the target picker the four attacks
  share; `run_diplomacy_menu` is not among that picker's callers, so a
  declaration cannot reach it. The menu's only action strings are the three it
  shares with the seven pacts (`" proposed to "`, `"You do not have formal
  relations with "`, `"Message sent to "`), so a declaration is proposed and
  mailed like any other relation. BRE's manual calls it a way "to break an
  agreement with another empire without causing internal troubles", which is
  what a free exit is; IB charged for it until 2026-09-12.

**What the declaration stores: NOTHING — it leaves the pair at None (0).** Read
2026-09-12, and it corrects a guess made earlier the same day that the original
writes 8.

The Diplomacy menu never writes the relation. Its war branch first tests that a
relation exists at all (`cmp word [es:di+0xae],0` — otherwise `"You do not have
formal relations with "`), then builds a record and mails it. The relation is
written on the RECEIVING side, in `process_diplomatic_proposal`, which carries
the strings `" declared "`, `"war"`, `" on your empire."`, `"Your treaty with "`
and `" has been broken."` — and zeroes both realms' relation rows (`xor ax,ax`
into `+0xae`, and into the other record at its `0x42d` stride).

So **the two exits agree in the original**: a declaration and a breach both leave
0. Relation **8 is a menu index and a display label, never a stored value** — and
so is **−1 Enemy**. Every write of the field found in `BRE.OVR` stores zero
(`process_end_of_turn`'s realm wipe, `break_diplomatic_treaty`, `confirm_end_game`
and this handler); none writes 8 or −1. Only 0–7 are ever persisted.

**IB diverges here:** `World.DeclareWar` leaves `RelationEnemy`, which has no
counterpart in the original's saved state. The pact-accept write was not read, so
"only 0–7 are persisted" rests on the four writes enumerated above rather than on
a reading of every store.

**Every Diplomacy action that addresses a realm takes a LIST.** The Diplomacy
menu calls the same toggling picker Send Message uses — the selection routine at
`BRE.OVR` 0x1b65e, reached from two sites inside its diplomacy menu (0x1c800
+0x08e7 and +0x0a79) — so one action proposes a pact to, or declares war on, as
many realms as are marked. Letters toggle, `Z` marks the whole `A`..`Y` range,
`?` lists, RETURN closes and an empty list cancels; the full behavior is under
"Sending: the recipient picker addresses a LIST" above. One thing differs here,
and BRE passes it to the routine as a flag: `?` lists the `-*Relations*-` table
rather than the score table. IB's rules on top of that:

- **Marking exactly one realm is the negotiation proper** — it proposes the pact,
  or accepts that realm's matching offer.
- **Selecting the pact a realm ALREADY holds with you changes nothing
  (DELIBERATE DIVERGENCE).** IB reports that the agreement stands and returns to
  the Diplomacy menu. BRE files the proposal again regardless: its treaty items
  (1–7) read no relation before sending — verified in `BRE.OVR` at 0x1C800, where
  the send loop at +0x0995 goes straight to `"<pact> proposed to <realm>"` with no
  test of the relation row, while the Declaration Of War loop at +0x0ADA is the
  only one that reads it. IB used to offer to BREAK the standing pact here, which
  is neither BRE's behavior nor safe — it put the one destructive diplomatic act
  behind the same key as the constructive one. BRE's break-with-penalty prompt
  ("Are you sure you wish break your agreement?", `BRE.OVR` 0x1A838) belongs to
  the shared target picker, not to diplomacy — and there only for the callers
  that pass its breach flag, which is the four attacks and the seven covert
  operations that spend an agent, not trading and not the two that only look.
  **An alliance partner is on the war menu's target list, wearing its letter**,
  which is what makes that prompt reachable — captured live in `cap/kd3-01.cap`
  (grep it for "wish break your agreement"): the ally is listed among the
  targets, choosing it asks the question, and answering yes prints the
  broken-treaty revolt and fights the battle. IB withheld the letter from an
  alliance partner until 2026-09-01, so the one relation the prompt most needed
  to cover could never raise it. **A covert operation reaches the same list and
  asks the same question** — see the breach entry below.
- **Marking several sends one proposal each**, skipping any realm that already
  holds that pact, and asks the covering message once for the whole batch.
- **The covering message is optional, rides on the offer, and is mailed
  nowhere.** Attaching one is a separate step in the diplomacy menu
  (`prompt_diplomatic_message_attachment`, `BRE.OVR` 0x1C5BC), and the target
  reads it inside the offer itself: the proposal line is followed by a
  `Message attached:` block (`attach_message_to_diplomatic_proposal`, 0x1CCD9)
  before the Regions/Net Worth/Score line. Captured live in `cap/kd3-01.cap`,
  where the next proposal on the same screen carries no message and goes
  straight to its figures. A proposal puts nothing in the mailbox at all. IB
  mailed a generated "proposes a pact" line on every proposal, so the target was
  told twice what the offer prompt had just asked them.

**Known simplification:** the original says a treaty "is not officially broken
until the other realm is notified", implying the old pact still binds until the
message lands. IB breaks it immediately and mails the notice in the same step;
that delay window is not modelled.

A save written before this held stacked relations; `EnsureTreaties` collapses
each pair to the last one recorded on load.

**The proposer is told how the offer was answered.** A pending offer sits on the
target realm until it plays, so the reply is asynchronous — it lands on the
proposer's "since your last play" log whenever the other side gets around to
answering. **Captured live from a league game (2026-07):** seven replies over
about three and a half hours, each one line, in BRE's wording —
`X accepted your Full Defense Alliance proposal.` /
`X rejected your Full Defense Alliance proposal.` (note *rejected*, not
"declined"). IB files the same two lines (`notifyProposer` in
`internal/game/diplomacy.go`), for AI answers as well as human ones.

**IB shows the proposals you sent; BRE shows them nowhere (#92, DELIBERATE
DIVERGENCE).** A proposal is stored on the *recipient*, so in BRE the sender's
View Treaties still reads `None` for that realm — indistinguishable from one they
never contacted. IB derives the sender's list by scanning (`ProposalsFrom`) and
prints it as an "Awaiting a reply" block under the Relations table; no new state
is stored, so the two views cannot drift. Safe because your own outgoing offers
are information you already hold — nothing about another realm is revealed.

Two rules go with it. A proposal **does not expire** — BINARY-VERIFIED, and the
answer to #95: it stands until the target accepts, rejects, or is eliminated.
`process_diplomatic_proposal` (`BRE.OVR` 0x1CF73) walks the same record list a
trade deal uses and selects proposals by type, then goes straight to the
identity checks; the timestamp compare that lapses a trade deal has no
counterpart there, and the proposal record carries no day count to compare.
BRE puts proposals to the player only on entering Play Game (`run_player_turn`
calls `process_diplomatic_proposal` once, at 0x385A, ahead of its turn loop at
0x38D7). IB also puts one at the head of the next turn when a realm on another
node proposed during the sitting, which a single-node game never meets. And a **new proposal to the same realm
replaces the pending one**, for the same reason a pair holds one relation at a
time (#88) — only one can ever be agreed, so leaving both live would let a realm
accept a pact the proposer had already thought better of. Re-sending the
*identical* type is still a no-op and does not mail them twice.

The recap itself is styled as BRE styles it: each entry sits under its own
76-column rule carrying a 1-based counter and the real date and time the thing
happened (`eventRule` in `internal/menu/gameflow.go`; layout and colors in
`docs/dev/bre-screens.md`). Events are therefore stamped when they are filed
(`game.Event`), not when they are read. Entries carried over from a save written
before the stamp existed draw an unbroken rule with no time.

Seven treaty types are proposed / accepted / broken through the Diplomacy menu,
and each carries a gameplay effect (#11 wired the last two):

- **Full Defense Alliance** — blocks attacks between the two realms; when either
  is attacked, its ally **sends 30% of its troopers and tanks** (*not*
  jets/turrets/bombers/carriers, and **not agents**) to reinforce the defender in
  that battle (`AreAllied`, `AllianceStrength`). **Verified live against BRE
  (2026-07):** an ally holding 10,903 tanks / 97 troopers contributed exactly
  3,271 tanks / 29 troopers = 30.0% (Attack Menu → Alliance Strength screen), and
  a losing attacker's report opens "The empire's allies send N Troopers and M
  Tanks." BRE in-game text: "the most balanced and powerful alliance… puts forth a
  large amount of all of your forces in defending an ally in need. NOTE: effective
  only in Local Games." **IB implements this** (`allyDefenseBoost` / `AllyDefenders`
  in `internal/game/diplomacy.go`, `AllyDefenseContribPct = 30` in `balance*.go`):
  when a realm is attacked, each Full Defense Alliance partner adds 30% of its
  troopers + tanks, each rounded (`allySent`; the 3,271 above is a rounding of
  3,270.9), to the defender's battle power (valued the original's way, not as
  the ally's own `Defense()` — tanks a flat 4 troopers, scaled by
  `allyMorale div 2 + 25` percent, no tech; see the regular attack section;
  turrets stay home, agents are covert); the attacker's battle report notes the
  reinforcements, and the committed detachment bleeds at the defender's casualty
  rate (`bleedAllies`). **The bleed truncates where the battle rounds**
  (BINARY-VERIFIED 2026-09-25): the deduction recomputes the detachment with
  integer arithmetic, `troopers × 30 div 100` (`mul_i32`/`div_i32` at
  `BRE.OVR 0x1076A`/`0x10774`; tanks at `0x107DB`/`0x107E5`), and takes
  `trunc(detachment × the defender's loss fraction)` from the ally — so 10,903
  tanks send 3,271 into the battle but bleed from 3,270 (`allyBled`). The bleed
  also **tells each partner what it lost and in whose
  defense** — BRE files that line in the same loop iteration as the deduction
  (`BRE.OVR 0x00ef90`, the aid loop in `resolve_regular_attack`), and without it
  a player's units disappear from a battle they were never told about.
  See the `bre-binary-verified-math` memory.

  **It does NOT defend against an interplanetary attack**, and that is what the
  "Local Games" note means — not that the treaty is inert in a league game.
  BINARY-VERIFIED (2026-09-08) on three agreeing readings: `send_defensive_aid`
  (`BRE.OVR 0x01177a`) has exactly one caller, `run_attack_menu`, on the local
  Attack Menu's `A` key (`cmp al,0x41` at `0x37bb`) and with no game-mode test,
  so the aid is live on-planet in a league; `resolve_received_invasion`
  (`0x040012`), which meets an arriving strike, calls no aid routine at all, and
  its battle helper `resolve_invasion_battle` (`0x03fae7`) calls nothing but
  arithmetic; and BRE draws the distinction itself in prose, describing the
  Intelligence Alliance as aiding "other empires on the planet and in
  Inter-planetary conflict" while the Full Defense Alliance is "effective only
  in Local Games". IB matches — `resolveRemoteAttack` meets a strike with the
  target's own `Defense()` alone, pinned by
  `TestFullDefenseAllianceDoesNotDefendAgainstInterplanetaryStrikes`.

  **Who is told is wider than who helps, and the line is filed unconditionally.**
  BINARY-VERIFIED. The report loop's guard is `cmp word [es:di-0xebf],0x5 / jg`
  (`BRE.OVR 0x10545`) — every relation ABOVE 5 — while the detachment share is
  written only at `cmp ax,0x7 / jnz` (`0xf541`), equality with Full Defense
  Alliance. So a **Technology Agreement** partner receives a battle notice
  reading zero and zero, having sent nothing and lost nothing. The 236
  instructions between guard and deduction contain no branch of any kind, and the
  recap filer itself (`04ef:002f`) is 25 instructions with no conditional jump —
  there is no zero-total test and no dedup, so a partner that sent nothing is
  told so. IB matches who is told and files the notice unconditionally
  (`battleNotified`), but words it as its other casualty lists: a type the
  partner sent shows its loss, 0 included, one it sent none of is left out, and a
  partner that sent nothing reads "You sent no forces to the defense." in place
  of BRE's zeros (deliberate divergence, 2026-12-12).

  **A Declaration Of War does NOT qualify**, and the reasoning that first said so
  was incomplete rather than wrong (#242). It rested on `break_diplomatic_treaty`
  zeroing both relation rows (`0x1a8f0`, `0x1a912`), which only covers the BREACH
  path — the declaration is menu item 8 and never reaches that routine. What
  settles it is the declaration's own handler, `process_diplomatic_proposal`
  ("<X> declared war on your empire.", "Your treaty with <X> has been broken."),
  which zeroes both rows as well. Relation 8 is a menu index and a display label
  and is never stored, so `docs/dev/bre-save-format.md`'s two `+0x130` entries
  are settled in favor of the one saying 8 and 9 are menu items only. See
  "Declaration Of War is a menu item in the original as well as a relation label"
  above.

  **The Alliance Strength screen has three figure columns and TWO treaties feed
  them.** BINARY-VERIFIED at `BRE.OVR 0x01177a` (`send_defensive_aid`), which
  sets two independent shares from the pair's relation: `0x32` (50) against
  relation 4, **Terrorist Prevention**, applied to **agents**; `0x1e` (30)
  against relation 7, **Full Defense Alliance**, applied to **troopers and
  tanks**. The attack resolver's aid loop reads troopers and tanks only, and the
  attacker's in-battle line names only those two. A pair holds one relation at a
  time, so a partner appears on exactly one of the two lists. IB credited an
  alliance partner 30% of its agents as well until 2026-08-16, lending help the
  original never lends; `AllyDefenders` now splits the rows by treaty.
  **The "only in Local Games" note is a rule, not a caveat, and IB honors it**:
  the relation lives in one planet's empire records and never rides a packet, so
  an arriving interplanetary strike meets the target's own `Defense()` and
  nothing more — `resolveRemoteAttack` does not consult `allyDefenseBoost`, and
  `TestFullDefenseAllianceDoesNotDefendAgainstInterplanetaryStrikes` fails if it
  ever starts to.
- **Tariff Trade Agreement** / **Free Trade Agreement** — per-turn trade income.
  BINARY-VERIFIED (BRE.OVR 0x03416b Tariff, 0x0341f0 Free Trade, both in
  `process_economic_production`): each partner pays
  `min(myPopulation, partnerPopulation) x rate`, with the rate assembled inline
  from both realms' New Realm Protection flags —
  `6 - 3*protectedSelf - 2*protectedPartner` for a Tariff,
  `11 - 5*protectedSelf - 5*protectedPartner` for Free Trade. Paying on the
  SMALLER population is what stops a pact with a giant from being free money, and
  the protection cuts stop a sheltered newcomer farming one.
  `TariffTradeGoldPerHead` / `FreeTradeGoldPerHead` and their cuts in
  `balance*.go`, applied by `tradeIncome`. The rates are **gold per head of IB's
  own `People` count** — BRE counts population in millions and IB counts people,
  and IB applies BRE's population-side figures to its own unit unchanged, as it
  already does for the carrying-capacity weights. (IB previously paid
  `People/40` and `People/20` off the holder's OWN population, roughly a
  twelfth of the original and rounding to nothing at starting scale.)
- **Intelligence Alliance** / **Terrorist Prevention** — lend an ally's agents to
  your covert offense / defense, at **40%** and **50%** respectively — the shares
  differ (`covert.go`, `CovertAllyOffensePct` / `CovertAllyDefensePct`).
  BINARY-VERIFIED in `covert_resolution` (`BRE.OVR 0x04cab7`); see the Covert
  Operations section for the two constants.
- **Technology Agreement** — a tech-sharing pact (BRE: "gain some of the
  technological advances of its partner"). Each partner adds an unmultiplied
  research term bounded by whichever side holds fewer Technology regions, so it
  accelerates a realm that is already researching and does nothing for one
  holding none (`advanceTech`; full derivation under Technology above).
- **Protective Trade** — guards a trade deal from bombing (BRE: "preventing
  bombing of trade deals"), and the guard belongs to the DEAL, not to the
  attacker. BINARY-VERIFIED (BRE.OVR 0x051077, the routine that
  `resolve_received_bombing` at 0x04a09a calls for a received op type 3, Bomb
  Trade Routes): a deal is skipped when the deal's own sender and recipient hold
  Protective Trade with each other — whoever fired the strike. The deal record's
  fields +8 and +9 are the sender and recipient letters (confirmed against
  `create_trade_offer`, BRE.OVR 0x024961+0x1e97), and relations are mutual, so
  reading one row settles both. The attacker's own relations are never read.

  Three further facts about that routine:

  - The check runs at RESOLUTION on the receiving board, after the attacker has
    paid and the packet has flown, so nothing is refused, nothing is refunded,
    and no per-deal message exists.
  - A separate `random(3)` per deal lets one deal in three escape whatever the
    relation.
  - Another `random(3)` at the top of `resolve_received_bombing` voids the whole
    strike two times in three.

  A deal that is not spared loses `trunc(qty / 100 x pct)` of each of the nine
  goods in its send basket (`+0x0a..+0x2d`, gold included), where `pct` is ONE
  `random(5)+5` drawn for the whole run by `resolve_received_bombing` at
  `+0x2bd`. So it loses 5-9% and keeps 91-95%. The demand basket (`+0x2e`) is
  not touched. IB had this inverted — keeping 5-9%, rolled per good, on both
  baskets — until 2026-10-01.

  **IB follows all of it** (`bombingLands`, `bombRoutesEffect`,
  `bombDealBasket`; the three rolls are `BombingLandOdds`,
  `BombRoutesDealEscapeOdds` and `BombRoutesLossPctMin`/`Spread` in `balance*.go`).
  A strike damages the goods in pending `TradeDeal`s rather than severing any
  standing agreement, and the guard reads the deal's own two parties, so holding
  Protective Trade with the realm you are bombing buys you nothing and a deal
  between a guarded pair survives whoever fires. Since only one relation can
  stand between a pair (#88), the pact that guards a deal is also the pact that
  makes it cheap to send. IB used to REFUSE the op outright — no fee, no agent
  spent — when the ATTACKER held Protective Trade with the target; that was IB's
  own invention and has been removed.

  **Bomb Trading Market reads no relation at all.** Op type 2 loops every living
  realm and scales each one's market quantities; nothing in that branch compares
  a relation, so Protective Trade shields no market. IB's market guard has been
  removed to match.

  **Bomb Trade Routes is interplanetary-only in BRE, and now in IB.** Its menu
  (`run_bombing_operations_menu`, BRE.OVR 0x029ea9) is reached only from
  `run_interbbs_menu`. BRE's LOCAL Covert Operations item 7 is a different op
  that rolls `random(6)+1` and damages one of six quantities, comparing no
  relation — which is what IB's local item 7 now is. Only the interplanetary
  menu offers the trade-route strike.

  **What a strike reaches is BRE's scope: every pending local deal on the
  planet**, with one landing roll for the whole strike. That includes a deal
  waiting on a realm that has since died — the walker has no alive test, and
  those goods go home to the sender when the husk is removed. Two things are
  outside it. An **interplanetary trade deal** is never pending on either planet,
  in BRE or IB. BINARY-VERIFIED: `send_trade_offer` (BRE.OVR 0x024212) takes
  the goods and writes the packet record (`write_trade_offer_packet`,
  0x043cf9) without ever adding the deal to the offer list, whose only
  type-1 writer is the local `create_trade_offer`; and
  `resolve_received_trade_offer` credits the goods directly. The walker has no
  local-or-remote test because nothing remote is ever in its list. And IB's **interplanetary market bids** (#47, IB's own) are
  not trade routes; they buy against the market's listings, which Bomb Trading
  Market already damages, so they are reached through that op and need no rule
  of their own here.

  Protective Trade also makes trade deals **cheaper to send**: the per-day transit rate is
  divided by `ProtectiveTradeCostDivisor` (3) before the span is chosen, so a
  guarded deal costs a third of its cargo-weighted rate a day
  (`TradeDealGoldPerDayBetween`). BINARY-VERIFIED — BRE.OVR 0x0268bc compares the
  recipient's relation against 2 (Protective Trade) and divides the per-day cost
  by three; the manual's "and maintain" has no separate charge behind it, because
  the one up-front `days x rate` payment is the whole cost.

**Tearing up a pact is expensive, and the charge belongs to ATTACKING a partner.**
BINARY-VERIFIED (BRE.OVR 0x01a838, `break_diplomatic_treaty`): once confirmed,
popular support (record `+0x92`) and military morale (`+0x8e`) are each divided by
four and multiplied by three — a quarter off both — and only then are the relation
rows on *both* empires cleared, to 0 (None). The screen's own message speaks of
revolts and of morale dropping severely.

That routine has exactly **one** caller: the shared target picker
`choose_target_empire` (0x01aa99). At +0xc4a the picker reads the pair's relation
word at `+0xae`, and calls the break only when it is a pact (`> 0`) **and** the
caller passed the breach flag at `[bp+0x8]`. `resolve_regular_attack`,
`launch_nuclear_attack`, `launch_chemical_attack` and `launch_biological_attack`
all pass 1; `create_trade_offer`, `run_trading_market` and `run_coordinator_vote`
pass 0, and `run_covert_operations_menu` decides per operation (below). A
returned `N` resets the target to `@`, aborting the attack outright.

**A covert operation pays the same price for the same target, with two
exceptions — BINARY-VERIFIED.** `run_covert_operations_menu` (0x017469) is a
caller too, and it computes the flag rather than fixing it. At unit `+0xb19` it
compares the menu choice against `'1'` and `'6'` — Send Spy and Spy on Relations
— pushing **0** for those two and **1** for every other operation, then calls the
picker once for whichever was chosen:

    push 0                         { arg 1 }
    al := (choice != '1' and choice != '6')
    push al                        { arg 2 -> [bp+0x8], the breach flag }
    push 'N'                       { arg 3 }
    call choose_target_empire

So an operation that spends an agent tears up a pact exactly as an army does, and
the two that only gather information reach an ally without a word — the picker
skips its break block and hands back the letter as it would for any rival.
`cap/kd3-01.cap` confirms the charging half: a Demoralize Forces aimed at a realm
holding a Full Defense Alliance draws the identical prompt and the identical
four-line revolt, and then goes out anyway. Gold and the agent are both spent
after the pact falls; **the break is the price of the target, not an alternative
to the operation.** IB matches on both sides. Until 2026-09-06 it refused an ally
as a covert target outright, so neither behavior existed.

So the confirmation, the charge and the break land *before* the force is chosen,
which means the battle is then fought at the reduced morale. IB matches
(`TreatyBreakKeepNumerator` / `TreatyBreakKeepDenominator`, `World.BreachTreaty`,
`confirmBreach` in `internal/menu/actions_attack.go`). **No pause follows the
revolt message** — the original prints it and goes straight on to the force
prompts or to "Covert Agent Sent out". Live capture: `cap/kd3-01.cap`.

**IB read this backwards until 2026-08-31**, charging the quarters on
`DeclareWar` and nothing on the breach, on the stated reasoning that "no attack
path in BRE reads the relation at all". The read is a level up, in the picker the
attack shares with trading — the same mistake the gathering guide warns about
under "A prompt's TEXT is not its behavior — read the caller". Recorded so it is
not reasoned back.

One manual statement is **wrong about the shipped game**, and is recorded here so
it is not "fixed" back in: *"The treaty is not officially broken until the other
realm is notified"* — BRE clears both rows in the same routine that prompts, with
nothing waiting on the message. There is no delayed-break window, and IB models
none.

**Declaring war is free in both games** (#242): the original carries the menu
item and does not reach the routine that charges. See "Declaration Of War is a
menu item in the original as well as a relation label" above. IB leaves the pair
at **Enemy**, where the original leaves **None** — its declaration handler zeroes
both relation rows, the same state its breach path leaves. That divergence is
IB's own and still open; this sentence claimed the original wrote 8 until
2026-09-13, which was a guess made before the handler was read.

The two newly-wired treaties' magnitudes are IB tunables — BRE's manual gives the
intent, not the numbers.

## Trading

Local and interplanetary markets let empires specialize. Teamwork and trade are
described as the main path to winning large InterBBS games.

**General Trading Market (#17, built).** Reached via `System → Trading → Trading
Market`. Any empire can list goods for other empires to buy:

- **Goods:** troopers, jets, turrets, bombers, food, agents, tanks, carriers
  (units + food + agents; not regions or HQ). Verified live against BRE.
- **Listing escrows the goods:** setting a For Sale quantity moves that many out
  of your inventory into the market (Owned drops); `Change setup` to a lower
  quantity or 0 returns them. Columns: `Your Prices · Owned · For Sale · Total
  For Sale` (Total = the planet-wide pool).
- **Buying:** pick a good, choose a selling empire from the live listings (`Id ·
  Empire · For Sale · Price`), and buy. You cannot buy your own listing. The
  buyer pays the full price immediately (verified live — no markup); the seller's
  proceeds are deposited at **day-end maintenance** (`settleMarketProceeds` —
  BRE's "Depositing trading market money" step). **There is NO commission**
  (`MarketCommissionPct = 0`), measured 2026-07-30 (#43): a 200-trooper listing
  at 1,000 cost the buyer exactly 200,000 and put exactly 200,000 in the seller's
  bank. The bank read 201,250 the next day because it accrues interest —
  confirmed by watching it reach 205,048 with no further deposit, which is
  `201,250 x 1.00625^3` to the coin. Full pass-through, verified from both ends.
- **Bank interest is per TURN, not per day:** 0.625% a turn under a 5.0% daily
  rate at 8 turns/day, compounding — the daily rate divided by turns per day.
  This was a by-product of the commission test and it **confirms IB's existing
  formula** (`Bank x InterestRate / (1000 x TurnsPerDay)`, `processEconomy`),
  which until now rested on the config help text alone.
- **Protection-gated:** a realm under new-realm protection cannot trade at all.
  BRE's own reset help defines the setting as the turns for which a new empire
  "is unable to attack, trade, and be attacked", and its changelog adds that
  trade deals cannot be received under protection. IB refuses every path that
  moves goods between realms: listing on or buying from the Trading Market
  (`SetMarketListing`, `BuyFromMarket`), trade deals in both directions
  (`SendTradeDeal` checks the sender and the target), and interplanetary bids
  (`SendTradeBid`). Send Trade Deal refuses where the original's
  `create_trade_offer` does and in its words: a sheltered sender before the
  picker ("Your dominion is still under protection."), a sheltered target as
  soon as it is picked ("That realm is still in protection."), before either
  basket is built. Implemented 2026-08-15; this entry had stated the rule while
  only attacks were actually gated.
- **Escrowed goods are safe from attacks, but NOT from pirates.** The community
  guide's "park military to evade pirates" is wrong about pirates, and IB now
  follows the original: five of the sixteen faces of the raid's category ladder
  read the Trading Market listing rather than the inventory (one per unit type —
  gold is not traded). MEASURED by driving BRE: listing 73 of 100 troopers wrote
  73 to record `+0x211`, the field bucket 11 reads, and left 27 at `+0x76`.
  Escrowing therefore does not hide military; it moves about a third of the raid
  risk onto the listing. Listing also does **not** dodge
  your own economy: escrowed **military units still cost maintenance** and escrowed
  **food still spoils**. `Bomb Trading Market` (Special Operations) destroys
  5-9% of every listing on the planet (`BombMarketLossPctMin`), and no proceeds.

Negotiated empire-to-empire trade deals carrying goods with demands (BRE's other
trading half) are built: `SendTradeDeal` takes a full basket each way, escrows
what is offered, takes the carriers the cargo needs and charges the per-day
transit fee (#17).

**The carriers always come back — BINARY-VERIFIED.**
`create_trade_offer` subtracts the carrier count from the sender (`BRE.OVR`
0x260CD, unit offset 0x23A7) and stores it in the offer record at `+0x52`;
`process_trade_offer`'s accept branch adds `+0x52` back to the sender's Carriers
(0x02563a), and the helper that returns an unaccepted deal adds it back too
(0x024961 +0x0231; see "Every unaccepted deal comes home" below). The refund
is the STORED count, so a deal Bomb Trade Routes cut in transit still returns
every carrier it took; IB keeps it on the deal as `TradeDeal.Carriers`, and a
deal saved before that field existed works it out from what it still carries.
A live
capture agrees: a 20-carrier deal took 565 carriers to 545, and they were back
at 565 once it was accepted (`cap/kd3-01.cap`). IB consumed them outright until
2026-10-05. Interplanetary trading is built too, as its own type (`IPTradeBid`,
a buy order that travels to another planet and is filled there); carrier-moved
goods remain future work.

**The per-day fee is the cargo's weighted cost — BINARY-VERIFIED.**
`create_trade_offer` calls `calculate_trade_offer_cost` (BRE.OVR 0x268A1), the
routine that prices an interplanetary deal outright, and uses its result as the
rate per day, divided by three under Protective Trade. So 50,000,000 gold costs
200,000 a day to send, and a deal that sends nothing and only asks is free. IB
charged a flat 100,000 a day until 2026-09-27; the capture's `120,000 gold per
day` for a 20-carrier basket was the sign it was wrong.

**A deal is sent for at least 2 days (`TradeDealMinDays`) — BINARY-VERIFIED.**
`create_trade_offer` (`BRE.OVR` +0x21bb) answers a shorter span with "Sorry,
trade deals must be sent for at least 2 days." and returns, so nothing is sent,
escrowed or charged. IB matches it; it used to raise the span to 2 silently.

**A deal cannot reach anyone earlier in their day than it left yours —
BINARY-VERIFIED.** `create_trade_offer` stamps the offer record with the
SENDER's turns-remaining-today at the moment of sending (`BRE.OVR` 0x260CD,
unit offset 0x238B, into record byte `+0x60`) and prints the same figure back
to them as the turn it will arrive on (0x2451, rendered as
`TurnsPerDay - turnsRemaining + 1`). `process_trade_offer` then compares that
stamp against the RECIPIENT's own turns-remaining (0x24D6B, unit offset 0x05B1)
and, when the recipient still has more turns left than the sender did, leaves
the record pending — it is neither shown nor deleted, only re-stamped with its
integrity word. Because both halves read the same counter, a deal sent on the
sender's third turn of the day is waiting from the recipient's third turn
onward on the day it was sent. The gate does NOT carry over: daily
maintenance's pass over the offer list (`pack_trade_offer_list`, 0x050e1a)
sets every surviving record's `+0x60` to `0xFF`, the no-gate value, so from the
next day the deal meets the recipient on any turn. IB applied the gate on
every day the deal survived until 2026-10-03.

A held deal is put to the recipient in the SAME sitting, on the turn it lands.
`process_trade_offer` clears a 32-byte set (`DS:0x2692`) on entry and adds each
held deal's `+0x60` stamp to it (unit offset 0x0E35); stage 1 of
`run_player_turn` calls it again when the turns-remaining of the turn now
starting is in that set (`BRE.EXE` 0x3902-0x3936). Only the deals known at the
last review are watched: one sent mid-sitting waits for the next entry. IB keeps
the set as `ctx.dealTurns`; before 2026-10-01 it reviewed only at entry, so a
baron who played the whole day in one sitting never met a deal sent after the
sender's first turn, and it expired unseen.

IB also reviews at the head of a turn when a deal has arrived that the last
review did not see (`offersSentSince`, `ctx.dealsSeen`). BRE is single-node, so
nothing can be sent to a realm while it is playing; IB is multi-node, and a
realm on another node can send one mid-sitting. A deal the player answered
Ignore to is not put again until the next entry or a `dealTurns` turn, as in
BRE.

IB mirrors this with `TradeDeal.ArrivesOnTurn`, holding the sender's turn of
the day counted from 1 — the figure BRE prints — so that turns-per-day cancels
out of the comparison and an unstamped deal from an older save keeps arriving
at once. The sender is told the arrival turn in IB's own wording.

Andy's suggestion that the stagger exists to keep a recipient under the
2-billion gold cap is NOT what the code does: the branch reads only
turns-remaining and turns-per-day, no gold figure appears in it, and a
recipient reaching their sixth turn meets everything sent on turns one to six
at once — `cap/eots-ibbs-01.cap` shows two deals accepted back to back. Lower
cap exposure is a side effect. (The claim circulates because that capture also
carries a *player's* mail message asserting it; that is folklore, not BRE
output.)

**Neither the offer nor an answer is mail.** BRE carries
" accepted your trade deal." and " rejected your trade deal." side by side in
`process_trade_offer` (`BRE.OVR` 0x24D6B), each written to the other realm's
record, so the answer is waiting on the proposer's recap whenever they next
play — the same shape as a treaty answer (`notifyProposer`). IB filed only the
acceptance, and as mail: a decline returned the escrow silently, leaving the
proposer to notice their own stock coming back. The offer itself puts nothing
in the mailbox either; the recipient meets it at turn start, as with a treaty
proposal.

**A deal lasts exactly the span it was sent for, and only an acceptance ever
moves the goods — BINARY-VERIFIED.** The days prompt is not a pricing dial: BRE
adds the day count to the clock and stores the result on the offer record
(`create_trade_offer` 0x2256), and the turn-start sweep compares that stamp
against the clock, deleting the record and telling the sender its trade fleet
got no response (`process_trade_offer` 0x24E5). The prompt refuses fewer than
two days (0x21B2) and is bounded to 2..10: 0x1F7D sets the ceiling to ten,
and 0x26A39 lowers it to the days the sender's gold in hand, less any gold being
offered, can pay for. Under two affordable days the deal is refused before the
prompt. The hint prints both bounds, `(2; 10)`; IB's Enter default is the 2.

**Every unaccepted deal comes home — BINARY-VERIFIED.** The rejection branch
(+0x0d73), the lapse branch (+0x0509) and the branch for a target that can no
longer be found (+0x0564) all call one nested helper (`BRE.OVR` 0x024961
+0x00c2) before they zero the 151-byte record. The helper credits each of the
nine goods in the record back to the sender, capped at two billion, then the
carrier count at `+0x52`, provided the sender's slot still holds the same realm.
Only the fee is spent. IB returns the goods and the carriers on all three paths
(`World.returnDeal`), and tells the sender on each.

This section said the reverse from #174 until 2026-10-08: it read the helper as
part of the accept branch and missed its three other callers, and IB destroyed
the escrow on a rejection or a lapse in that time. The helper also subtracts the
record's `+0x56` from a field of the sender's record; that field is not yet
identified.

A target that has left the world — eliminated, abdicated, reaped as idle — is
settled when it leaves (`World.returnPendingDeals`, #248), where the original
waits for the next turn to sweep the record and find the target gone. The goods
are the same either way. IB returns the fee as well (see "Turned back").

**A pending deal is put again on every entry, and out of turns is asked
nothing.** `run_player_turn` calls `process_trade_offer` behind a
turns-remaining test (`BRE.EXE` 0x3842) and gates the CALL on nothing further —
the per-deal arrival test above lives inside the routine, not at this call site
— so ignoring a deal only defers it to the next entry that has a turn to play — the
second question in #175. The recap entries and the mailbox are on the other side
of that test (0x385F) and are shown either way, before "Sorry, you have used all
of your turns today." (0x3F8D); IB returned at that message and showed neither.
Both of #175's questions are now answered above.

## News files (what BRE broadcasts)

BRE keeps two planet-wide news feeds, populated from template files with random
flavor variants and placeholders `%F` (from/attacker), `%T` (target), `%N`
(empire), `%P` (planet), `%C` (captured amount):

- **Planetary news** (`game/news.dat`) — written when the event happens, seen
  by everyone on the planet. Categories: `NORMALWIN` / `NORMALLOSS` (regular
  attacks), `TOTALWIN` (an empire is destroyed), `NUKE` / `CHEM` / `BIO`
  (WMD strikes), `PIRATEWIN` / `PIRATELOSS` (pirate raids), `CIVILWAR`
  (collapse from poor leadership), `RIOTS` (an unpopular realm; written only by
  the low-support test, never by the tax riot itself). IB writes one line per
  category, with no random variant (#409).
- **Interplanetary news** (`game/ipnews.dat`) — inter-BBS attacks: individual /
  group-on-single / group-on-whole-BBS, each with a WIN and LOSS variant, plus
  the returning-strike (`IP-RET-*`) versions and `IP-RET-KILL`.
- **Interplanetary report** (`game/ipreport.dat`) — the templates for covert and
  special IP ops. The terrorist sections are private events only (#285).
  The bombing and special-operation sections are NOT all private: the resolvers
  pass some of their lines to the news writer.

**Neither feed has a cap** (BINARY-VERIFIED): the news sink appends every event
to the day's files and checks only that they opened, so a busy day's news is as
long as the day was. What bounds it is the daily rollover from today's news to
yesterday's. IB keeps every line too, up to `NewsDayMaxLines` (1000) a day, a
bound of its own against a board flooding the news through its packets. Past it
new lines are dropped: a flood cannot push out the day's earlier events, but
nothing reported later that day reaches the news either, so the planetary step
tells the sysop when it drops lines. Until 2026-11-03 IB kept only the last 20
lines a day, a figure with no source.

The clone broadcasts most of these to its planetary bulletin (original wording,
not BRE's verbatim lines):

- regular-attack wins/losses/conquests (NORMALWIN / NORMALLOSS / TOTALWIN)
- nuclear/chemical/biological strikes (NUKE / CHEM / BIO)
- pirate-raid outcomes (PIRATEWIN / PIRATELOSS)
- unrest in an unpopular realm (RIOTS)
- civil-war collapse (CIVILWAR — `postCivilWarNews`)

The pirate lines are the one part of the feed a sysop can switch off:
`PirateNews no` in `bbs.cfg` suppresses them. It is display only — the raids
happen either way, and the raider's own report is unchanged. **IB divergence:**
the original asks the same question twice, `LOCALPIRATENEWS` for a board playing
alone and `IPPIRATENEWS` for one in a league, gated on its InterBBS flag; IB asks
once (`docs/dev/bre-resource-dat.md`).

An interplanetary strike is reported on **both** planets (#108): the defending
board posts what the raid took and cost, or that it was held off, and the
attacker's board posts its return. **Every one of those lines, and the defender's
own recap, is worded from the single outcome the battle resolved to, and says
which side held the field before it counts any casualties** — a defender who
beats a strike off still loses units, and pairing a bare "repelled" with a count
of the reader's own dead reads as a contradiction (#201). The original settles
the battle first and itemises afterward (`BRE.OVR resolve_received_invasion`). An INDIVIDUAL strike is named on both sides —
the packet carries `RemoteAttack.FromEmpire`, so the defending planet reads
"Ironhold of Alpha" and not merely "Alpha" — while a GROUP attack is anonymous
on both, since it is the planet's doing and naming one of several contributors
would be a lie. A packet from a board too old to carry the field falls back to
the planet name, which is all those boards could ever say.

Not yet generated: separate returning-strike lines for a group strike on one
realm and on a whole planet (`IP-RET-GROUPSINGLE` and `IP-RET-GROUPBBS` in
`ipnews.dat`), and the `IP-RET-KILL` line.

**Keep news prose translatable.** News lines go through the PO catalogs, so each
line must be a *whole sentence* chosen by event category, with only clearly
delimited placeholder substitutions (the `%F`/`%T`/`%N`/`%P`/`%C` style). Do not
build a line by concatenating fragments, and do not interpolate a name or number
mid-clause in a way that assumes English word order or agreement — German case
and Russian gender/number make a translator rewrite the whole sentence, and a
fragment-glued line can't be reordered at all. The safest unit for a translator
is one self-contained sentence per variant with the substitutions at the edges.
Prefer more flavor *variants* (separate whole sentences) over grammatically
clever single lines.

## World Report

IB's own, on league boards only: `(7)` on the opening menu, and the `world`
bulletin file. It lists the attacks and WMD strikes fought anywhere in the
league, newest first, up to 200 (`MaxBattleLog`).

**A battle is held back for `Config.WorldReportDelay` game days (#348)**,
default 3, 0 to 10, where 0 shows it at once. Without the delay, other planets
could read that a realm had just been beaten and attack it while it was weak.
The age is counted from the date on the entry, which is the game day of the
board that fought it, to the reading board's own game day.

- It is a league rule, sent in the ruleset (`LeagueConfig.WorldReportDelay`,
  protocol 9), so every board shows the same days.
- Battles still travel to the other boards at once. The delay is applied when
  the report is drawn (`World.WorldReport`).
- It covers every battle in the report, the reading board's own included. A
  planet's own news still reports its battles right away.
- The log keeps 200 entries, and 200 more for each day of delay, so a busy
  league does not remove a battle before it can be shown. A packet still
  carries at most a board's newest 200.

## Game Bulletins

Bulletins are the sysop's noticeboard, reached from **(8) Game Bulletins** on
the opening menu. BRE keeps them all in one `game/bulletin.lst`, each section
opened by `^NAME` and closed by `^END`. **IB uses one file per bulletin
instead** — a deliberate divergence, because a league's bulletins have to travel
between boards as files anyway, and ANSI artwork does not survive being pasted
into a list file.

They live under the data directory:

    data/bull/league   the League Coordinator's, shown as "Galactic"
    data/bull/local    this board's own

A bulletin is a `.txt` or an `.ans` file, at most 64 KB, and its **title is the
first line of the file** with any ANSI escapes removed; a first line carrying no
letters or digits (a row of block art, an empty line) leaves the file name to
name it. `.ans` files are decoded from CP437, so artwork authored in PabloDraw
or Moebius renders on a CP437 door and on a UTF-8 terminal alike. Files are
listed in file-name order, which is what a `10-`/`20-` prefix is for.

The menu numbers the galactic bulletins from 1 and carries straight on into the
local ones, so a player picks by number without minding which list a bulletin
came from. A group with nothing in it draws no heading. A file that cannot be
read is named under the list, with a request to tell the sysop; the others stay
readable, and a login goes on past it.

**A bulletin added or edited is planet news**, naming the bulletin, so nobody
has to open the menu to find out whether anything moved. A withdrawn one is not
news. The first pass on a board upgrading from a version without bulletins is
silent — the files already sitting there are the baseline, not a day's worth of
news.

### League distribution

`bull/league` belongs to the League Coordinator. The Coordinator's board reads
it off disk on every planetary run and broadcasts the **complete set**, signed
with the Coordinator key like the ruleset and the roster; every other board
writes what arrives into its own `bull/league`, creating the directory if it
has none, and removes anything the league no longer carries. A board that joins
late or misses a packet is brought level by the next broadcast rather than
needing a replay, and an empty set is how the last bulletin is withdrawn from
the league.

A bulletin file that cannot be read or written is reported as a fault, and the
run goes on. While the Coordinator has an unreadable one, it broadcasts no set
at all: a set without that file would withdraw it from every board. A member's
unreadable copy is replaced when the next set arrives.

A member board's own edits to `bull/league` are neither news nor kept: the next
broadcast puts the directory back. A file deleted there by hand is restored the
same way. A board in no league has no Coordinator filling the directory, so
whatever its sysop puts there is treated as its own and does file news.

An incoming bulletin's file name is checked before it is used to build a path —
no separators, no leading dot, `.txt` or `.ans` only — and an oversized file is
refused at both ends. An unsigned set, or one from a board that is not node #1,
is refused like a forged ruleset.

### Playing by the league's rules

Every packet carries a fingerprint of the ruleset its sender was playing by,
taken over the broadcast ruleset alone — the per-board settings are meant to
differ. It is deliberately outside the origin signature, like the protocol
number: a board asserts its own rules, so signing would prove who wrote the
field and never that it is true, and a board set on playing its own game would
write the Coordinator's fingerprint just as happily. The gate is against
misconfiguration — the board that missed a broadcast, the sysop who edited the
config afterward — and not against a board that lies.

A packet whose fingerprint is not the league's is **held**: a board running its
own turns-per-day or attack limits would otherwise feed that into every other
board's game. The fingerprint describes the packet, not the board, so a packet
written while a board was out of step never applies however quickly its sysop
puts the config back — it is re-checked on each later run and expires on the
held-packet timer. Four cases are deliberately not divergent:

- a packet from the Coordinator, whose ruleset is the league's and whose packets
  carry the change that heals a board
- a packet stating no fingerprint, from a board older than the field
- every packet at all on a board that does not yet know what the league's rules
  are, which on a member is until the Coordinator has been heard from
- a bounce, which carries no game; holding one would hide its notice from the
  sysop who has to act on it

A rules change is not divergence, and neither direction of one loses traffic. A
board that has adopted the change looks divergent to one that has not, and those
packets state the rules that are about to be the league's, so they are released
and applied as soon as the receiving board catches up. The opposite direction —
packets already in flight, written under the rules that have just been replaced
— is covered by a grace window: a board keeps every ruleset the league replaced
in the last week and goes on applying packets stating one of them. Both are needed,
because round trips are measured in days and every board adopts on its own next
run, so a league always has traffic in flight at a change.

`BBSINFO.LST` reports the same thing: a board whose fingerprint differs is
marked, and a board whose own rules are not the ones the Coordinator sent says so
under the table. A held packet records its sender's fingerprint as an applied one
does, so the board whose traffic is being held entirely is named there rather
than reading as unknown.

The board being held is told as well, once per run, by the same plain-text bounce
that answers a packet from a board below the league's version floor (#187). It is
the only board that can fix the fault, and it cannot see another board's held
directory. Each packet also states a fingerprint of the settings alone, so when
the held board has the league's settings, the bounce and the holding board's log
say that the mods differ and point at `AcceptLeagueScripts` and the held board's
own `planetary.log`. Otherwise they point at the Coordinator's ruleset.

Once a later packet from that board is accepted stating the league's rules, the
board is back in step: its old held packets stay held until they expire, but
they no longer record a fingerprint, raise a notice or send a bounce. A bounce
counts; a packet held for any reason does not. Two members that joined together
hold each other's first packets, and after that their bounces may be all they
send each other (#319).

## How Immortal Barons differs right now

Now matching this reference (as of v0.0.4):

- Offense/defense split in combat, with the correct unit values
  (trooper 1/1, jet 2/0, turret 0/2, tank 4/4)
- Turrets (defense-only) and carriers (jets can only attack if carried)
- Bombers in a regular attack add no offense and bleed with the rest of the
  committed force, as the original's resolver treats them; there is no airfield
  strike and turrets shoot nothing down
- Interactive maintenance stage at turn start: pay armed-forces upkeep and
  region maintenance ("how much will you give?"), with underpayment causing
  desertion / revolts, plus optional popular-support and military-morale boosts.
  Auto-Pay Maintenance pays it silently when affordable — and, as in the
  original, only while support and morale both read exactly 100.
- Reference net-worth values and per-unit maintenance
- Bank interest ~1% per turn, with the interest cap and the money cap
- Nuclear / chemical / biological strikes and pirate raids
- Gooie Kablooie, with the original's fund-build-launch-intercept lifecycle
- SDI defense: a funded shield whose strength is its gold spread over the land it
  covers, blunting incoming interplanetary jets and bombers and intercepting
  incoming missiles
- Covert agents with spying and sabotage (success scales with agent count)
- Player mail — a BRE-style per-message reader (Reply / Delete / Ignore /
  Quit), where Ignore keeps a message for next time (it can be ignored
  indefinitely) and only Delete removes it; Reply quotes a chosen line range of
  the original. Read Messages shows mail only; the news has its own Entry-menu
  items. Choosing Play Game shows the whole inbox after the recap,
  one message at a time with the prompt after each, ignored messages included:
  BRE reads mail there once, before its turn loop (`run_player_turn` calls
  `read_local_messages` at BRE.EXE 0x3869; the loop head is 0x38D7).
  **IB addition:** a mail stop at the head of each later turn shows mail that
  arrived mid-session, passing over what the player ignored earlier in the
  session. Abandoning a reply in the editor counts as ignoring the message;
  quitting the reader does not mark the messages it never showed
- Multiple turns per day, new-realm protection, and daily maintenance
- A rising land-market price (expansion is self-limiting)
- Region types, with the reference Rate/Base pairs, and the food market
- Diplomacy: treaty offers, the one-agreement-at-a-time rule, Declaration Of
  War, and the `-*Relations*-` roster
- The covert menu, including Spy on Relations, the Spy Database, bribery,
  expose enemy ops, and the Bomb Enemy Targets submenu
- The InterBBS (interplanetary) layer: file-drop packets, group and individual
  attacks, spying another planet, a Gooie Kablooie aimed across planets, and
  league orders signed by the coordinator
- IP Messages: mail addressed to a planet, to its Coordinator, or back to one
  author, written in the same editor local mail uses
- Travel Times: the average round trip to each planet, measured by a probe the
  far board echoes back
- A daily Planetary Master, crowned as `LastMaster` when a game ends

Still missing against the reference:

- A league game that ends on a schedule across the league. Each board ends
  its own game once `GameLength` game days have passed, crowning a Planetary
  Master and starting afresh, but on its own count of days, so boards need not
  end together. Only the Coordinator's `-league-reset` resets them all.
- BRE's split of returning group-strike news into one-realm and whole-planet
  lines, and its `IP-RET-KILL` line

### Screen output that deliberately diverges

`docs/dev/bre-screens.md` is the catalog, each note beside the screen it belongs
to. These are recent enough to be worth naming here as well, since each replaces
something the original does line for line and will look like a bug to anyone
checking IB against a capture:

- **Red and blue are always the bright forms**, `91` and `94`, where BRE draws
  the rules, parentheses and some text of its red and blue screens in `31` and
  `34`; the key inside the parentheses is bright white there instead. Both
  normal forms fall under 3:1 on black. See "IB never draws `31` red or `34`
  blue" in `docs/dev/bre-screens.md`.
- **The opening menu shows a clock and a countdown to the new game day**, where
  BRE shows neither. See "IB's opening menu carries a clock" in
  `docs/dev/bre-screens.md`.
- **The opening menu has instructions on (2) and status on (E)**, the System
  menu's keys, where BRE's opening menu has status on (2) and instructions on
  (A). See "IB moves two of these keys" in `docs/dev/bre-screens.md`.
- **The Daily Bulletin is drawn live, once, before a board's first-ever
  maintenance has rolled a snapshot.** BRE builds the whole box — Totals AND
  Change — exactly once, inside daily maintenance (`run_daily_maintenance`,
  BRE.OVR 0x00851c: both "Total Population" and "Change: " are referenced from
  nowhere else), and never recomputes it; IB matches that permanently once a
  real snapshot exists (`World.TodaysBulletin`). The one exception is a board
  with no snapshot at all yet, which would otherwise read as an empty planet
  while the scoreboard beside it already shows populated realms (#109); Change
  stays zero there, since there is no yesterday to have changed from. Until
  2026-09-13 the screen recomputed Totals live EVERY day, forever, while Change
  stayed the frozen delta and the written bulletin file used neither override —
  so the screen, the file, and BRE's own model all disagreed with each other.
- **Battle casualty figures are grouped** (`2,472,438 tanks`), in the
  attacker's report and the defender's event, where BRE prints them bare at any
  size. See "IB groups the casualty figures" in `docs/dev/bre-screens.md`.
- **A trade deal cut by Bomb Trade Routes is reported to both of its parties.**
  BRE writes the strike to each planet's news only, and its success line gives
  no figure for the trade routes, so the sender and recipient of a damaged deal
  learn nothing. The recipient then receives less than it was offered with no
  reason given, which reads as the sender short-changing it. IB files an event
  with each living party naming the other and the share destroyed
  (`tellDealBombed`); a deal the strike spared, or one that lost nothing after
  rounding, tells nobody.
- **A failed S3-Sabre is reported to its firer as an event.** BRE tells the
  firer of a failed nuclear or chemical strike in person but skips that event
  for the Sabre alone (`process_sabre_return` `+0x1056`), so a failed Sabre
  shows up only in the planet news and the firer's own recap says nothing. IB
  files the event for all three missiles; the news line is unchanged.
- **The Terrorist Ops and Special Operations menus carry a (?) Help browser.**
  The original lists the ops and nothing else — nine numbered items and a Quit
  on Terrorist Ops, eight and a Quit on Special Operations, confirmed across the
  captures — while their PARENT InterPlanetary menu does have Help, so those two
  submenus are the one place the help key stops answering. IB adds one in the
  shape the Attack Type menu already uses: a browser the reader stays inside, so
  the ops can be read one after another.

  The reason is that the nine terror ops are not interchangeable. Each lands on
  a different holding at its own rate — agents 2-4%, troopers 2-4%, jets 3-7%,
  population 4-10%, food 0-29%, plus morale, support and HQ — all binary-verified
  in `TerrorOpLosses` and `applyTerrorOp`. A comment in `tree.go` called the
  labels "cosmetic flavor" until 2026-09-08, which had been wrong since that
  table landed; the menu offered a real choice and said nothing about it.

- **Every time IB prints carries its zone, and every news line carries its
  hour** (#267). The original stamps a recap rule, a message header and its own
  sysop reports with a bare `MM/DD/YYYY  HH:MM:SS`, and stamps no news line at
  all. IB appends the zone to all of them and adds a clock time to each news
  entry. A league's boards are not on one clock, and a bulletin written on one is
  read on the others, so an unmarked time is right for whoever wrote it and wrong
  for most of the people reading it. Times are stored in UTC (`game.StoredStamp`)
  and rendered on the reader's own zone, which each player sets in Preferences —
  UTC by default, the board's own clock, or any IANA zone. A stamp written before
  this is shown as it stands rather than converted, since the clock it was
  written on is not recoverable. News lines carry the hour only: the date is on
  the heading above them. The entry menu's `Planetary time` is the one exception
  and stays on the board's clock, because its whole point is the host's own
  midnight, which the countdown beside it is measuring to.
- **A cost confirmation is asked on all three attack paths**, where it was
  reached only from the individual strike until 2026-09-10. It defaults to YES,
  as the original's does — `Send this Attack? (Y/n)`, and `Accept? (Y/n)` on the
  op prompts, both captured. IB defaulted these to no for a day; matching the
  original won. See "Force prompts and confirmation" in
  `docs/dev/bre-screens.md`.
- **The LOCAL Regular Attack is confirmed too, where the original launches it
  off the last force prompt.** `Send this Attack?` belongs to the interplanetary
  `configure_attack_forces` alone (`BRE.OVR` 0x2b83c), which asks it after
  quoting a gold cost; a local attack costs nothing and
  `resolve_regular_attack` (0x00ef90) never asks. IB asks because every local
  force prompt defaults to the MAXIMUM, unlike the interplanetary ones which
  default to 0, so a held Enter commits the entire army irreversibly with no
  step in between. Same wording, same YES default. See "Force selection" in
  `docs/dev/bre-screens.md`.
- **The InterPlanetary menu's item 3 is `Trade`, a submenu**, where the
  original's is `Send Trade Deal` itself. The deal, the markets and the bids out
  are one activity and were on two unrelated-looking items. See the
  InterPlanetary menu in `docs/dev/bre-screens.md`.
- **The Join Group Attack table counts down in minutes and seconds near the
  end** (#269), where the original's `Leave` column prints whole hours however
  little is left. See "Join Group Attack" in `docs/dev/bre-screens.md`.
- **Join Group Attack carries the number of parties still forming**, as
  `(n)` after the label, where the original's item is bare.
- **A defender's invasion report names the kind of strike.** BRE names it to the
  attacker ("Extended Battle Results.") and never to the defender, whose recap
  says only that a force "attacked!". IB appends it: `Invasion from X (Quick
  Strike).` This is not cosmetic. The kind sets the attacker's strength (120 /
  100 / 85), the share of land taken (50 / 100 / 125) and — through the retreat
  fraction, which both sides share — how long the attrition race runs: a quick
  strike breaks off at 8% losses rather than 15%, which is a short enough race
  for a much weaker attacker to win it. Hiding that leaves a defender unable to
  tell a cheap probe from a committed assault even after the fact, and the
  figure is recoverable anyway by dividing the regions captured (see "the price
  of a strike"), so the original's silence hides it only from players who do not
  do the arithmetic. A group attack gets no choice of kind and reports
  `(group attack)`; `AttackKind`'s zero value is `QuickStrike`, so the group
  case is tested first (`invasionReport`).
- **A defender is told what the attacker lost.** The original tells a defender
  only its own losses, locally and in an interplanetary invasion report, so a
  realm that beat a strike off cannot tell whether it cost the attacker
  anything. IB adds the attacker's casualties to all three: the defender's event
  after a local attack, each ally's event after it helped defend, and an
  invasion report's `The attackers lost …!` line, which is the same figure the
  attacker's own returning report gives (`forceLosses`).
- **A planet-wide group attack cannot be aimed at a fully protected planet.**
  The original's `create_group_attack` and the two pickers it calls carry no
  protection refusal for the Entire Planet choice (read from their strings), so
  the strike goes out for nothing. IB refuses it at
  creation when every realm on the planet's last scores packet is protected.
  Should it still find every realm protected when it lands (the one open realm
  died meanwhile), the attackers read `Your forces found their target was in
  protection.` rather than "no such realm", and the planet's news says its
  protection held.
- **Every realm on a board reads how an individual interplanetary strike
  went** (#384). The original tells only the realms in the battle; the rest of
  the planet gets the short news line. IB files a report with every other realm
  on the board, both on the target's planet when the strike lands
  (`Invasion of X From Y (kind)`) and on the sender's when it comes home: the
  verdict, what each side lost, and the regions taken. It is an event rather
  than news because the news reaches the bulletin files, which a sysop may
  publish outside the game. A realm holds at most 500 unread events
  (`MaxEvents`), the oldest dropped, since one whose player stays away now
  receives every other realm's results. A group strike, or one on the whole planet, is not
  reported this way: its contributors or its defenders already read one.
- **A planet-wide invasion report says it was planet-wide.** The original's
  header says only `Global Invasion From X`, which reads as easily as a strike
  aimed at the reader's own realm. Every unprotected realm's defense was pooled
  into one battle, and the losses listed are this realm's share of it, so IB
  adds `It struck the whole planet.` under the header.
- **The Terrorist Ops rate on the InterPlanetary menu matches what is charged.**
  The original quotes from an integer routine that clamps its ops-today counter
  to 1..100 and bills from a Real48 one that clamps nothing, so it advertises
  the day's FIRST operation at 64 a region and bills 63, stops advertising the
  rise after the hundredth op, and can differ by a rounding on Low or High. IB
  quotes the one-agent bill. Nobody pays differently; see "A terrorist op costs
  `(opsToday + 63) × total regions` gold" for the formula and the captures
  behind it.
- **Terrorist Ops does not refuse or cap on gold before the count.** The
  original refuses before asking for a target when one agent is unaffordable,
  and bounds `Send how many?` by what the gold covers. IB bounds it by the
  agents, the allowance and 255 only, and offers the bank after the count when
  the gold falls short, as every other priced action in IB does.
- **A one-line message is quoted without asking for a line range** (#244). The
  original asks `Quote Message?`, `First Line to Quote` and `Last Line to Quote`
  whatever the message's length; with one line the last two have one possible
  answer between them, so IB skips them and opens the editor with that line
  quoted. `Quote Message?` itself stays — a reply that quotes nothing is a normal
  thing to want. Two lines still offer four ranges, so the shortcut stops at one.
  Both readers share `askQuote`, so the interplanetary one behaves the same.
- **An IP message that cannot be delivered bounces back to its sender**, where
  BRE writes it and drops it, permanently, with no report to anyone. See "A
  message to a Coordinator ... now bounces back" under IP Messages, above, for
  the disassembly finding and why it is mail rather than a recap event.
- **The played-today `+` is drawn only in a league game** (#249). It marks a
  realm that played a turn today but is not online now. Off a league the rows it
  does NOT mark tell an attacker which barons have not been on today, so it is
  drawn for nobody; `(O)` is unaffected. See "See Scores (local planet)" in
  `docs/dev/bre-screens.md`, which also records that the original's own gating is
  unsettled.
- **Dropping regions asks first, and the picker names itself** (#257). BRE goes
  straight from its regions-are-not-for-sale notice to the region table —
  confirmed in `cap/121125-666H4H_Camembert_Public.cap` and
  `cap/20240527-134Pho_Lazarus_Public.cap`, where the notice is followed
  immediately by the Key/Name/Owned list. IB puts a `Drop regions?` question
  between them, defaulting to **no**, and heads the table `-* Drop Regions *-`.
  The item sits among eight that pay gold and the drop cannot be undone, so a
  player who arrived expecting a sale leaves on one keypress.

  IB's notice is its own wording, `NOTE: Regions may not be sold, only
  dropped...`. It read as the original's line verbatim until 2026-09-05, which
  is display text and not ours to copy.
- **Ctrl-U erases a whole typed answer**, at every prompt that takes one — the
  numeric fields, `ReadLine`, and the message editor's current line. The
  original has only Backspace, so correcting a mistyped 1000000000 there is ten
  keystrokes. Ctrl-U is not among BRE's eight macro slots (D E F R I O K L), so
  reserving it costs a player nothing, and `MacroExpander` refuses to bind it for
  the same reason it refuses Backspace and Enter.

  The erase walks back to a REMEMBERED COLUMN, not over a count of what was
  typed: a `ColumnTracker` sits under the charset writer and counts what
  actually reaches the terminal (`internal/session/column.go`). Measuring the
  answer instead cannot be made right — the CP437 writer sends "…" as three
  dots, a `k`/`m`/`b` shortcut writes digits nobody typed, and `>` prefills the
  field — so the same five runes are five columns to a UTF-8 caller and eight to
  a CP437 one. Backspace shares the mechanism and was fixed by it: it had erased
  one column per rune.
- **An interplanetary trade deal is refused at the picker when its target is
  under New Realm Protection**, where the original accepts it and destroys it on
  arrival with nobody told. See "Send Trade Deal" above.
- **A trade deal lost to a dead realm is reported to its sender**, where the
  original reports only one that arrives. See "Send Trade Deal" above.
- **Manufacturing is a row of cells, not six sentences.** BRE ends each line
  with "were manufactured by Industrial Zones."; IB says that once as a label and
  lays the figures across the line as the Empire Status block's bracketed
  `[899 Troopers]` cells, between two short rules, with nothing shown for a type
  that built none.
- **Daily maintenance names IB's own tasks.** The shape is BRE's — a marked
  header, an indented line per task as it is carried out, a bright closing
  line — but the tasks are IB's, in IB's words, and only the ones with something
  to do are printed. Half of BRE's list belongs to file formats IB does not
  have.
- **A realm under New Realm Protection wears its slot letter in BRACKETS —
  `[C]` where every other realm is `(C)` (#214).** BRE flags nothing and IB used
  to withhold the letter entirely, which said a row was different without saying
  how. The bracket is the whole flag: no marker follows the name, the row keeps
  its width, and the SHAPE carries it, so it survives a monochrome terminal and
  a reader who cannot separate the two colors. Everything unshielded keeps
  BRE's own parentheses. Picking the letter is still answered with the refusal,
  so the shield is stated twice rather than mimed.

  `-*Relations*-` is the exception and is unchanged: the original brackets every
  id on that screen, so a bracket cannot mean anything else there. It is a
  standings roster rather than a picker, and the flag belongs where a realm is
  chosen.
- **An order of more than 100 jets is offered carriers to lift them.** BRE sells
  the two separately, so a realm can spend its treasury on an air force that
  cannot leave the ground. IB asks once, defaulting to no: answer yes and the
  gold the jets alone would have cost is spent on whole flights instead — one
  carrier per 100 jets, the leftover on bare jets — so the order costs the same
  and arrives able to fight. The offer quotes both exact counts before asking. It
  counts only the carriers the purchase needs, not the lift the realm already
  owns, and it is skipped for an order of 100 or fewer.
- **The carrier screen names the realm's own lift shortfall.** Before asking how
  many to buy, IB says how many more carriers the jets already held would need.
  Only the shortfall — the current holding is in the menu's own `# Owned` column
  a few lines above. BRE mentions a carrier shortage only on the Military advisor
  page, two screens from where it can be fixed. The note is information: it
  changes neither the prompt nor its default, and a realm whose lift already
  covers its jets sees nothing.
- **Abdicating posts a planet news line.** BRE's `confirm_end_game` posts none
  and `game/news.dat` has no section for it, so a realm that abdicated vanished
  from its rivals' view with no reason given. See "Elimination and restart".
- **A Planetary Master who is gone loses the title to a *claims* line**, not
  a *takes* line naming them. See "The Planetary Master's share of the purse".

None of these is an oversight to correct back.

## Sources

- Barren Realms Elite gameplay overview — The Realm of Serion BBS:
  <https://serionbbs.com/bre-info>
- Barren Realms Elite setup and config — Synchronet wiki:
  <http://wiki.synchro.net/howto:door:bre>
- Solar Realms Elite documentation (predecessor, same lineage), Amit Patel:
  <http://www-cs-students.stanford.edu/~amitp/Articles/SRE-Documentation.html>
- Barren Realms Elite — Break Into Chat BBS wiki:
  <https://breakintochat.com/wiki/Barren_Realms_Elite>
- Barren Realms Elite manual-style overview — GameBanshee (units, regions,
  covert ops, treaties, and attack descriptions):
  <https://www.gamebanshee.com/bbs/guides/barrenrealmselite.php>
- Strategy guides (GameFAQs): Barren Realms Elite FAQs —
  <https://gamefaqs.gamespot.com/bbs/574618-barren-realms-elite/faqs>
  - "Strategies and Hints" by Robert Wennagel (unit combat/maintenance/
    net-worth tables, region strategy, covert ops): faqs/1572
  - Team Guide by Anonymous (team roles; bank-interest and food-market
    money strategy): faqs/1573
  - "Hints and Tips" by Crystal Palace / CPalace (start-up gifts,
    commanders, tax cap, pirate retaliation, trade-deal tactics): faqs/1571
  - "Cash-On-Wheels FAQ" by Anonymous (interest/money caps, region income
    figures, investment cycling, pirate evasion via the Trading Market)

## Inter-BBS packet integrity (#53)

BRE guarded its league traffic with CRCs, duplicate detection and a binary
`COORD.KEY` that authenticated the League Coordinator; its own error strings name
the threats ("Invalid CRC in incoming Gooie Kablooie from BBS #", "Duplicate or
Late Attack Return Recieved - Packet Deleted", "Illegal Route Found from BBS #").
IB implements the two that still bite. Both hold across a relay: a forwarded
packet is passed on unchanged apart from its hop count, so the Coordinator's
signature and the origin's sequence number are still the ones the destination
checks.

- **Coordinator authentication.** The Coordinator's board holds an ed25519
  private key (`coord.key`, created with `-gen-coord-key`); every board holds the
  public half (`coord.pub`, installed with `-coord-key`). Everything that
  dictates to another board — the league ruleset, the roster, a league-wide reset
  — is signed, and a board that cannot verify a signature refuses the order
  rather than trusting it. A shared secret could not do this job: every member
  would hold it and could sign with it.
- **Anti-replay.** Each outbound packet carries a sequence number. A board
  records, for each sender, the highest number it has applied and the exact
  numbers applied within 4,096 below it (`ReplayWindow`). A number already
  applied is refused, and so is one 4,096 or more below the highest, so the
  record stays bounded. A packet with no number, or no sender name, is deleted
  unapplied. The numbers live in `packet-ledger.json` beside the world, which no
  reset touches: a board that reset and numbered its packets from 1 again would
  have every one dropped as stale.
  Without it a saved packet could be dropped back in to pay a strike's results
  out twice, or re-run a reset.

  **A lost packet ledger restarts the numbering.** If the file goes missing
  while the world it was saved with remains, or is older than that world
  (restored from a backup), or a reset finds `world.json` unreadable and the
  file gone, the board restarts its numbers from the clock (Unix seconds ×
  2^20), above any it has used unless the clock is wrong. A clock that reads
  earlier than the board's last maintenance run counts from the day after it
  instead. The first save after the restart says so in `planetary.log`, clock
  included. The record of packets applied here is lost or out of date with the
  file, so a packet applied before can be applied again if it is delivered
  again.

  A world and ledger put back from a backup together match each other, so the
  load cannot tell, and the board numbers its next packets again from where the
  backup left off. Every packet carries the time its number was assigned, and
  a board receiving a number it has already applied applies it anyway when it
  was sent later than the packet applied under that number; a copy keeps the
  original's time. That holds within the replay window only: a backup older
  than about 4,096 of the board's packets has its reused numbers dropped. The
  restored board also finds out itself, from the first packet that confirms a
  number past its count, and then restarts from the clock the same way and says
  so in `planetary.log`.

  **A packet that arrives behind a later one is applied.** Two routes,
  or a mailer holding a bundle back for one exchange, deliver one board's
  packets out of order across runs. Until 0.2.7 the guard kept only the highest
  number, so the earlier packet was deleted as "already seen", and its strikes,
  trades or mail were lost with nobody told. Its state is still older than what
  is here, so it is applied without the sender's scores and market, the status
  of a weapon aimed here, its version and ruleset, and every Coordinator order:
  an older roster, ruleset, reset or thaw must not undo a newer one. The
  ruleset, roster and bulletins come again on the Coordinator's next run. A
  reset or freeze does not, so each is judged by its own number instead (#398):
  a late reset is carried out when it begins a newer game than this board's,
  and a late freeze or thaw when its serial is above the last one applied and
  the board's game. A reset arriving while the board is frozen waits for the
  thaw. A ledger written before the window existed treats every number
  up to its highest as applied, since it cannot tell them apart.

  **A planetary run saves before it deletes or sends anything.** It
  applies the inbound batch, numbers and signs its own packets, and saves the
  world. Only then does it delete the inbound files, write the outbound files,
  and save again to record them as sent. Until 0.2.9 each inbound file went as
  its packet was applied and the outbound files were written before the save, so
  a run that stopped in between lost the packets it had applied, with neither
  board told, and gave the numbers it had used to its next packets.

  A numbered packet waits in `Outgoing` in `world.json`, where nothing adds to
  it, so a run that stops before the second save writes the same packets under
  the same numbers next time and the far board drops the second copy. An
  inbound file that outlives the save is deleted as already seen on the next
  run; one in transit for another board is passed on again, and that board
  drops the copy. A file that cannot be deleted is reported in `planetary.log`
  and does not stop the run, and neither does a failure to write the outbound
  files once the batch is saved: it is reported as a fault and the packets go
  out on the next run.

  The world and the ledger are saved as a pair. Both are written in full before
  either is renamed into place, the ledger first, and both carry the same save
  count. A ledger one count ahead of its world belongs to a save that stopped
  between the two renames; on load its record of applied packets is put back to
  what the world's save left, while its count of packets sent is kept.

## Inter-BBS packet routing (#106)

BRE routes a league as a tree rather than a mesh, and the Coordinator owns the
shape of it. The routing is written into the roster itself, on each board's first
line — the node number, `HOST`, then the numbers it forwards for (`2 HOST 3 5 7
8`) — and `docs/bre.doc` tells members to ask their Coordinator whether they need
routing of their own at all, "in which case you may skip this step". A board may
override the answer with its own `ROUTE.CFG`, whose rules the manual says
"override anything else assumed by the BRNODES.DAT file".

IB reads the same HOST lines out of `ibnodes.dat`. What this buys is the
reason BRE did it: a leaf board configures one link, to its uplink, whatever the
size of the league, and a board joining costs one sysop an edit instead of all of
them. `-league-routes` prints the resulting table, as BRE's `BRE TEST` does.

Divergences, all forced by the transport rather than chosen:

- **IB does not read `ROUTE.CFG`.** It did until v0.0.7. Three of that file's
  four keywords (`CRASH`, `HOLD`, `NORMAL`) set a FidoNet mailer's send
  priority, which with a file drop is configured in the transport rather than
  the game; the fourth left a board able to contradict the Coordinator's roster
  silently, in a file no other board can see. BRE's own sample says a league
  whose Coordinator keeps routing in the roster needs no such file, so the
  roster is IB's single routing table.
- **A routed broadcast is addressed per planet before it is written**, one file
  each, because the game owns the roster tree. An unrouted league still writes
  one broadcast. A transport may fan it out directly; the FTN transport carries an
  actual node route plus the set of sibling recipients already scheduled, so a
  receiver does not reflexively send a copy back along the route or across to a
  sibling that already has one pending.
- **A hop limit caps forwarding** (`MaxPacketHops`). The direct file transport
  uses the packet's legacy `Hops`; bundled FTN transport derives it from the
  route trace. A cycle typed into a roster—or formed by four or more mesh
  links—can still make independently scheduled copies meet, so exact duplicate
  detection remains part of normal inbound handling. BRE's "Illegal Route Found
  from BBS #" says it had the same underlying problem.

**What this does not do**, and BRE could not do either: stop a sysop inventing
their own board's figures. Scores and strikes are self-reported and unsigned;
signing them would imply a guarantee about the *numbers* that nothing can give.
What is implemented stops one board dictating to the others, and stops a packet
landing twice.

**Origin is checked separately, and is (#118).** Whether a packet really came
from the board it names is not the same as whether that board's figures are
honest, and the second being unfixable does not make the first so. Before this,
nothing checked the sender: a packet written into an inbound directory was
applied on the strength of a name it carried, which was enough to hand a realm
an army (a result packet's survivors) or take its regions (an attack packet's
offense figure). Sysop answers in discussion #117 are what surfaced it.

Every board now holds its own ed25519 key in `board.key` (`-gen-board-key`) and
signs every outbound packet over its whole contents, with two fields excluded:
the signature itself, and `Hops`, which each forwarding hub legitimately
increments. The Coordinator's own signature IS covered, so a genuine order
cannot be lifted out of one packet and grafted into another.

The matching public key travels in the league roster, on an optional seventh
line of each node block. That is what makes the distribution work without a new
mechanism: the roster is already signed by the Coordinator key each sysop
records once by hand, so a board never has to trust a key handed to it by the
board the key belongs to. One out-of-band step anchors every key after it.

The two key pairs answer different questions and are not interchangeable:

| | `coord.key` / `coord.pub` | `board.key` + roster `PublicKey` |
| --- | --- | --- |
| Answers | May this board dictate league rules? | Did this packet come from the board it names? |
| Held by | Coordinator (private), everyone (public) | Every board (private), roster (public) |
| Distributed | Once, by hand | Inside the signed roster |
| Covers | Ruleset, roster, league reset | The whole packet |

**A roster entry with no key is applied unsigned**, which is every league until
its Coordinator publishes keys. Refusing would break a working league on upgrade
rather than securing it, so the check reports "cannot check" and "failed the
check" as different things. That transition state is the remaining gap and it
closes as rosters gain keys; a board whose roster key IS set can no longer be
impersonated.

**Still not addressed**: withholding. A signature proves where a packet came
from and says nothing about one that never arrives, and a missing packet looks
the same as a board that did not play.

## Inter-BBS packet staleness (#104, #396)

A packet in transit when the league resets belongs to the old game: a strike
from a realm that no longer exists, scores for empires already wiped, mail for
barons who are gone. A per-board reset counter once marked this (#104), but it
compared counters that had nothing to do with each other, and a board that had
just joined had its packets discarded by its peers, so it was removed.

**IB's own: the league game number.** Every packet carries the league game it
was written in (`Packet.Game`), and every board knows the one it is playing
(`World.LeagueGame`, kept in the packet ledger, which no reset erases). The
number is the packet number of the Coordinator's reset order, so it is the
same on every board and rises with each reset. Packet numbers are each board's
own, so a board that takes over as Coordinator first raises its count past every
reset, freeze and mods order it knows of (`nextOrderSeq`).

- A packet from an **earlier** game is set aside whole and the sysop told. On
  the Coordinator it also queues the reset order for the sender again, once a
  run, since a board still writing in an earlier game has missed it.
- A packet from a **later** game, sent by a board that has reset when this one
  has not, is held and applied after this board resets. The packet carrying
  the reset order itself is never held.
- A board that has **just joined** holds nothing and takes the number from the
  first packet it applies from the Coordinator. Packets it writes before then
  carry no number, and boards already in a game set them aside. The order sent
  to it again gives it the number without resetting it.
- A board playing the current game **without its mods** — it joined after a
  modded reset, or lost its data since — gets them from the reset order,
  which the Coordinator of a modded game sends it once a run while it holds
  that board's packets for their rules. The board installs the mods without
  resetting, so its realms keep what they have (#402).
- The Coordinator can **change the mods** of the current game with
  `-league-mods` (#425). It sends the reset order again with the new mods and a
  higher mods number; a board in that game installs them without resetting, and
  a board that missed the reset resets with them. An order with a lower mods
  number is ignored.

A board's own end-of-game reset (`GameLength`) and a sysop's `-reset` do not
change the number, since the league's game goes on. The board tells the old
game's packets by the time they were sent (`World.OwnGameBegan`):

- A packet sent before the new game began is discarded, strikes and results
  alike. Its Coordinator orders still apply. A strike discarded this way gets no
  answer. If the attacker's own game is still the one it was sent in, the
  lost-forces timer returns the force; a new game there has already erased it.
- A result sent after the new game began can still answer an old strike. Strike
  numbers keep counting across a reset, so it matches nothing and is ignored.
- Every packet numbered up to the highest already applied from each board counts
  as seen, which stops a resent copy.

The sending board's clock sets the time, so a board whose clock runs behind has
what it sends discarded until its clock passes the start of the new game.

## Inter-BBS board identity (#105)

BRE keys a board on the roster's node number (`BRNODES.DAT`), not its name;
IB's packets originally carried only `FromBoard`/`ToBoard` name strings. A name
can collide between two sysops, and a board that renames itself becomes a
stranger to a league still holding its old name.

Packets now also carry `FromNode`/`ToNode`, the roster numbers of the two
ends, stamped from the sender's own roster. Wherever identity actually matters
— `VerifyBoardOrigin`'s key lookup, the Coordinator check (`fromCoordinator`,
node #1), and whether an inbound packet is addressed here
(`World.AddressedToMe`) — the node number is checked first and the board name
is the fallback, for a packet or a roster that predates node identity. The
name stays the display label everywhere else (`RemoteBoard`, the planet list).
