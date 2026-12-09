package game

// ibbs_bystander.go — the result of an individual interplanetary strike, told
// to every realm on the board that was not in the battle (#384). The planet news
// carries only a short line, and stays short because the bulletin files may
// publish it outside the game, so the losses and spoils go to each realm's own
// event log instead.

// tellInvasionBystanders tells the rest of the planet how another planet's
// individual strike on target went. A group strike, or one on the whole planet,
// is not told this way.
func (w *World) tellInvasionBystanders(atk RemoteAttack, planetWide bool, target *Empire, won bool, lost UnitLoss, regions int, theirs AttackForce) {
	if atk.Group || planetWide {
		return
	}
	w.tellBystanders(bystanderInvasionReport(atk, target.Name, won, lost, regions, theirs),
		func(e *Empire) bool { return e == target })
}

// tellReturnBystanders tells the rest of our planet how one of our barons'
// individual strikes went, once it has come home.
func (w *World) tellReturnBystanders(sent InFlightStrike, res AttackResult) {
	if sent.Group {
		return
	}
	w.tellBystanders(w.bystanderReturnReport(sent, res), func(e *Empire) bool {
		for _, c := range sent.Contributors {
			if c.Owner == e.Owner {
				return true
			}
		}
		return false
	})
}

// tellBystanders files m with every bystander as an event.
func (w *World) tellBystanders(m Msg, involved func(*Empire) bool) {
	if m.IsZero() {
		return
	}
	for _, e := range w.bystanders(involved) {
		e.addEvent(m)
	}
}

// bystanders is every living human realm that involved does not name.
func (w *World) bystanders(involved func(*Empire) bool) []*Empire {
	var out []*Empire
	for _, e := range w.Empires {
		if e.Alive && e.Owner != "" && !involved(e) {
			out = append(out, e)
		}
	}
	return out
}

// bystanderInvasionReport is what the rest of the planet reads when another
// planet's baron struck one of its realms: the target realm stands where
// invasionReport says "you".
func bystanderInvasionReport(atk RemoteAttack, target string, won bool, lost UnitLoss, regions int, theirs AttackForce) Msg {
	head := say("Invasion of {target} From {from} ({kind})",
		"target", target, "from", invasionSource(atk), "kind", say(atk.Kind.String()))
	verdict := say("{target}'s forces won the battle.", "target", target)
	if won {
		verdict = say("{target}'s forces lost the battle.", "target", target)
	}
	var took Msg
	if regions > 0 {
		took = sayN("{target} lost {n} region.", "{target} lost {n} regions.", "n", "target", target, "n", regions)
	}
	return lines(head,
		indent(verdict, 2),
		indent(unitLineOr(msgid("The defenders lost {units}!"), msgid("The defenders lost nothing!"), defenseUnits(lost)), 2),
		indent(took, 2),
		indent(unitLineOr(msgid("The attackers lost {units}!"), msgid("The attackers lost nothing!"), attackUnits(theirs)), 2))
}

// bystanderReturnReport is what the rest of our planet reads when one of our
// barons' individual strikes comes home. Nothing is told when no battle was
// fought: the force found no such realm, or found it protected.
func (w *World) bystanderReturnReport(sent InFlightStrike, res AttackResult) Msg {
	o := res.outcome()
	if o != OutcomeWon && o != OutcomeRepelled {
		return Msg{}
	}
	var committed, back AttackForce
	for _, c := range sent.Contributors {
		committed = committed.plus(c.AttackForce)
		back = back.plus(survivorFor(res.Survivors, c.Owner).within(c.AttackForce))
	}
	head := say("{kind} by {who} against {target}: {result}",
		"kind", say(res.Kind), "who", strikeSender(w, sent),
		"target", strikeTarget(sent, res), "result", say(strikeVerdict(o)))
	var took Msg
	if o == OutcomeWon {
		took = sayN("It captured {n} region.", "It captured {n} regions.", "n", "n", res.LandTaken)
	}
	return lines(head,
		indent(took, 2),
		indent(unitLineOr(msgid("The attackers lost {units}!"), msgid("The attackers lost nothing!"), attackUnits(forceLosses(committed, back))), 2),
		indent(unitLineOr(msgid("The defenders lost {units}!"), msgid("The defenders lost nothing!"), defenseUnits(res.Enemy)), 2))
}

// MaxTerrorReports bounds the terror-op reports a realm holds unread: a realm
// whose player never opens them must not grow the save without limit.
const MaxTerrorReports = 100

// tellTerrorBystanders files m with every bystander apart from their events:
// the System menu shows these (#384).
func (w *World) tellTerrorBystanders(m Msg, involved func(*Empire) bool) {
	if m.IsZero() {
		return
	}
	for _, e := range w.bystanders(involved) {
		e.TerrorReports = append(e.TerrorReports, Event{When: timeNow(), Text: m.English(), Msg: &m})
		if over := len(e.TerrorReports) - MaxTerrorReports; over > 0 {
			e.TerrorReports = append([]Event(nil), e.TerrorReports[over:]...)
		}
	}
}

// bystanderTerrorReport is what the rest of a planet reads when another
// planet's terror op lands on one of its realms. It tells no more than the
// target learns: the sender is named only when agents were caught, and a spy
// that got in, or an op that met New Realm Protection, is not told at all
// (resolveRemoteTerror files nothing with the target for either).
func bystanderTerrorReport(t RemoteTerror, target string, hit, caught int) Msg {
	head := say("{op} against {target}", "op", say(t.Op.String()), "target", target)
	var who Msg
	if caught > 0 {
		who = sayN("Security caught {n} agent, sent by {board}.", "Security caught {n} agents, sent by {board}.",
			"n", "n", caught, "board", t.FromBoard)
		if t.FromEmpire != "" {
			who = sayN("Security caught {n} agent, sent by {who} of {board}.", "Security caught {n} agents, sent by {who} of {board}.",
				"n", "n", caught, "who", t.FromEmpire, "board", t.FromBoard)
		}
	}
	return lines(head,
		indent(sayN("{n} agent got through.", "{n} agents got through.", "n", "n", hit), 2),
		indent(who, 2))
}

// bystanderTerrorReturn is what the rest of our planet reads when one of our
// barons' terror ops comes home. A board that found no such realm is not told.
func bystanderTerrorReturn(sender *Empire, sent InFlightStrike, res AttackResult) Msg {
	o := res.outcome()
	if o == OutcomeNotFound {
		return Msg{}
	}
	head := say("{op} by {who} against {target} of {board}: {result}",
		"op", say(sent.TerrorOp.String()), "who", sender.Name, "target", res.TargetEmpire,
		"board", res.TargetBoard, "result", say(strikeVerdict(o)))
	if o == OutcomeProtected || res.Hit+res.Caught == 0 {
		return head
	}
	return lines(head,
		indent(sayN("{n} agent was sent.", "{n} agents were sent.", "n", "n", sent.Agents), 2),
		indent(sayN("{n} agent got through.", "{n} agents got through.", "n", "n", res.Hit), 2),
		indent(sayN("{n} agent was caught.", "{n} agents were caught.", "n", "n", res.Caught), 2))
}
