package game

import "fmt"

// realm_identity.go — telling one realm from the next one its caller founds
// (#436). A handle and a realm name are both free for reuse once a realm is
// gone, so what a realm has out on another planet records its RealmID, and
// comes home to that realm or to nobody.

// realmGone stands for a realm that had already left when an item saved before
// RealmID existed was matched to its sender. No realm carries it.
const realmGone = -1

// nextRealmID numbers a realm. A number is never reused within a game.
func (w *World) nextRealmID() int {
	w.LastRealmID++
	return w.LastRealmID
}

// belongsTo reports whether something recorded under this handle and realm ID
// is e's. An ID of 0 was not recorded, which leaves the handle.
func belongsTo(owner string, realm int, e *Empire) bool {
	if realm != 0 && e.RealmID != 0 {
		return realm == e.RealmID
	}
	return owner != "" && owner == e.Owner
}

// From reports whether c is e's detachment.
func (c Contribution) From(e *Empire) bool { return belongsTo(c.Owner, c.Realm, e) }

// SentBy reports whether e sent f or has a detachment in it.
func (f InFlightStrike) SentBy(e *Empire) bool {
	if belongsTo(f.Owner, f.Realm, e) {
		return true
	}
	for _, c := range f.Contributors {
		if c.From(e) {
			return true
		}
	}
	return false
}

// SenderRealm is the realm recorded under this handle and realm ID, dead or
// alive, or nil once it has left the planet.
func (w *World) SenderRealm(owner string, realm int) *Empire {
	for _, e := range w.Empires {
		if belongsTo(owner, realm, e) {
			return e
		}
	}
	return nil
}

// realmNamed is the realm of this name and realm ID, dead or alive, or nil when
// the name belongs to nobody or to a later realm. An ID of 0 was not recorded,
// which leaves the name.
func (w *World) realmNamed(name string, realm int) *Empire {
	if e := w.FindByName(name); e != nil && (realm == 0 || e.RealmID == realm) {
		return e
	}
	return nil
}

// homeFor is the realm something returning goes to: the one that sent it, while
// it lives. What comes back for a realm that has ended is lost with it.
func (w *World) homeFor(owner string, realm int) *Empire {
	if e := w.SenderRealm(owner, realm); e != nil && e.Alive {
		return e
	}
	return nil
}

// sendersGone reports whether every realm with a detachment in f has ended.
func (w *World) sendersGone(f InFlightStrike) bool {
	if len(f.Contributors) == 0 {
		return false
	}
	for _, c := range f.Contributors {
		if w.homeFor(c.Owner, c.Realm) != nil {
			return false
		}
	}
	return true
}

// orphanNews is the planet's line for a strike none of whose senders is left to
// take it home. realm is what it was aimed at, as strikeTarget words it.
func orphanNews(realm string) string {
	return fmt.Sprintf("A strike sent against %s has no realm left to come home to, and is lost.", realm)
}

// withdrawFromAttacks takes e's detachments out of the group attacks still
// assembling here. They are lost with the realm.
func (w *World) withdrawFromAttacks(e *Empire) {
	w.dropContributions(func(c Contribution) bool { return c.From(e) })
}

// dropContributions removes the detachments gone selects from every group
// attack still assembling. A party left with none is called off, and a target
// watching it is told so.
func (w *World) dropContributions(gone func(Contribution) bool) {
	var kept []GroupAttack
	for _, g := range w.GroupAttacks {
		var stay []Contribution
		for _, c := range g.Contributors {
			if !gone(c) {
				stay = append(stay, c)
			}
		}
		if len(stay) == 0 && len(g.Contributors) > 0 {
			w.reportToSpy(g.TargetBoard, calledOffSpyLine(w.Config.BoardID, g))
			w.reportThreatGone(g.TargetBoard, ThreatAttack, g.ID)
			continue
		}
		g.Contributors = stay
		kept = append(kept, g)
	}
	w.GroupAttacks = kept
}

// calledOffSpyLine is what a watcher sends home when a strike he reported
// (groupAttackSpyLine) will not leave after all.
func calledOffSpyLine(from string, g GroupAttack) string {
	if g.TargetEmpire == "" {
		return fmt.Sprintf("Our agent on %s reports the strike on our planet has been called off.", from)
	}
	return fmt.Sprintf("Our agent on %s reports the strike on %s has been called off.", from, g.TargetEmpire)
}

// EnsureRealmIDs numbers the realms of a world saved before RealmID, and settles
// which realm sent each item it has out. The handle's present holder is taken
// as the sender unless that realm was founded on a later day than the item
// left; with no such holder the sender is gone. Idempotent.
func (w *World) EnsureRealmIDs() {
	for _, e := range w.Empires {
		if e.RealmID == 0 {
			e.RealmID = w.nextRealmID()
		}
	}
	settle := func(owner string, realm *int, day int) {
		if owner == "" || *realm != 0 {
			return
		}
		*realm = realmGone
		if e := w.FindByOwner(owner); e != nil && e.CreatedDay <= day {
			*realm = e.RealmID
		}
	}
	for i := range w.InFlight {
		f := &w.InFlight[i]
		settle(f.Owner, &f.Realm, f.LaunchedDay)
		for j := range f.Contributors {
			settle(f.Contributors[j].Owner, &f.Contributors[j].Realm, f.LaunchedDay)
		}
	}
	if d := w.Annihilator; d != nil {
		settle(d.Creator, &d.Realm, d.StartedDay)
	}
	for _, g := range w.GroupAttacks {
		for j := range g.Contributors {
			settle(g.Contributors[j].Owner, &g.Contributors[j].Realm, w.GameDay)
		}
	}
	w.dropContributions(func(c Contribution) bool { return c.Realm == realmGone })
}
