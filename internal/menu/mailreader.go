package menu

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/andy5995/immortal-barons/internal/ansi"
	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/help"
	"github.com/andy5995/immortal-barons/internal/session"
)

// Message-box geometry, measured off a live BRE capture: the top rule runs 76
// columns, and the rule under the headers is a short 41 — it does not span the
// box.
const (
	mailBoxWidth = 76
	mailSepWidth = 41
)

type mailReply struct {
	// toNames are the local realms a reply goes to: whoever localReplyTo
	// settled on, or whoever the player picked when answering their own copy.
	// On an interplanetary reply the one name is the author there.
	toNames []string
	// board names the planet an interplanetary reply goes back to, and is empty
	// for local mail. The author of an IP message is not a realm anyone here can
	// look up, so without it the reply would quietly go nowhere.
	board string
	// public sends an interplanetary reply to the whole of that planet rather
	// than to its author — BRE's "Public Reply?".
	public bool
	body   string
}

// mailReader shows the player's inbox one message at a time in a BRE-style box
// and acts on a single keypress each: [R]eply, [D]elete, [I]gnore, [Q]uit.
// Ignore keeps the message for next time — BRE lets a message be ignored
// indefinitely — and only Delete removes it. Deletions and replies are
// collected during the read and applied under the world lock afterward, so the
// lock is never held while waiting on the player and a message that arrives
// mid-read survives (issues #2, #5).
// skipIgnored is true for the stop at the head of a later turn, which passes
// over what this session has already ignored, and false for Read Messages and
// the stop made on choosing Play Game, which show the whole inbox (see
// ctx.ignoredMail). sent picks the player's own copies of what they sent, read
// from View Sent Messages, instead of the mail they received.
func mailReader(s session.Session, w *ctx, skipIgnored, sent bool) {
	mail := unreadMail(w, skipIgnored, sent)
	if len(mail) == 0 {
		return
	}

	var deleted []game.Message
	var replies []mailReply
	for _, m := range mail {
		renderMessage(s, m)
		switch mailChoice(s) {
		case 'Q':
			applyMailActions(w, deleted, replies)
			return
		case 'D':
			deleted = append(deleted, m)
		case 'R':
			if (m.Sent && m.FromBoard != "") || m.From == "" {
				// Nobody to answer here. A copy of the player's own interplanetary
				// message would need the planet picker to readdress. A notice from
				// the planet itself (deliverIPMessage's bounce for a message that
				// could not be delivered) is from no baron, and an empty ToEmpire
				// would otherwise read as a planet-wide reply and broadcast it. Mail
				// from a save old enough to hold bare strings has no sender at all.
				// Treat each like any other unhandled key.
				w.ignoreMail(m)
				break
			}
			// Both questions come before the editor opens, as the original asks
			// them: who the reply is addressed to, then how much of the message it
			// carries over. Answering the player's own copy asks who to send it to,
			// as Send Message does; the picker never offers the player themselves.
			to := []string{m.From}
			public := false
			switch {
			case m.Sent:
				to = pickReplyNames(s, w)
				if len(to) == 0 {
					w.ignoreMail(m)
					continue
				}
			case m.FromBoard != "":
				public = AskYesNo(s, "Public Reply?", false)
			default:
				var ok bool
				if to, ok = localReplyTo(s, w, m); !ok {
					applyMailActions(w, deleted, replies)
					return
				}
			}
			body, send := composeMessageFrom(s, askQuote(s, m))
			if send && strings.TrimSpace(body) != "" {
				replies = append(replies, mailReply{toNames: to, board: m.FromBoard, public: public, body: body})
				// Only once the reply actually went out is the original offered for
				// deletion (#122); aborting the editor leaves it in the inbox. Kept, it
				// counts as passed over, like Ignore.
				if deleteAfterReply(s) {
					deleted = append(deleted, m)
				} else {
					w.ignoreMail(m)
				}
				break
			}
			// The editor was abandoned. The message stays — nothing was sent — but
			// opening it and backing out is still a decision not to deal with it
			// now, so it counts as ignored and the rest of this session's turns
			// leave it alone (docs/dev/bre-screens.md).
			w.ignoreMail(m)
		default:
			// 'I' (and any unrecognized key): keep the message, note it for the
			// rest of this session, and advance.
			w.ignoreMail(m)
		}
	}
	applyMailActions(w, deleted, replies)
}

// replyOpts are the local reader's three answers to who a reply goes to.
var replyOpts = []keyOpt{
	{Key: 'P', Label: "Public Reply,", Echo: "Public Reply"},
	{Key: 'A', Label: "Author only, or", Echo: "Author Only"},
	{Key: 'S', Label: "Select Destinations?", Echo: "Select Empires"},
}

// localReplyTo asks BRE's three-way question for a reply to local mail and
// returns who it goes to. The author is always among them, whatever the
// answer: BRE adds the author after every choice (read_local_messages, BRE.OVR
// unit 0x1d75d +0x10fc). Public adds every realm the message went to that still
// stands, less the reader, checked by name where BRE checks the letter
// (Message.WentTo); Select adds whoever the picker chooses, and choosing
// nobody leaves the author alone, as in BRE. Enter is not an answer — the key
// set is P, A and S only. ok is false once input has ended, and the reader
// stops as it does on Quit.
func localReplyTo(s session.Session, w *ctx, m game.Message) (to []string, ok bool) {
	fmt.Fprint(s, "\n")
	drawInitialKeys(s, replyOpts)
	choice := readKeys(s, replyOpts, 0, 0)
	fmt.Fprint(s, ansi.Reset)
	to = []string{m.From}
	switch choice {
	case 0:
		return nil, false
	case 'P':
		w.Read(func() {
			p := w.Player()
			for _, e := range w.Empires {
				if e.Alive && e != p && e.Name != m.From && m.WentTo(e) {
					to = append(to, e.Name)
				}
			}
		})
	case 'S':
		for _, name := range pickReplyNames(s, w) {
			if name != m.From {
				to = append(to, name)
			}
		}
	}
	return to, true
}

// pickReplyNames runs Send Message's picker for a reply and returns the names
// chosen.
func pickReplyNames(s session.Session, w *ctx) []string {
	return pickedNames(w, pickRecipients(s, w, pickOpts{prompt: "Send to:", allowAll: true}))
}

// pickedNames is the names of the realms the picker returned, read under the
// lock since the rows are live world pointers.
func pickedNames(w *ctx, picked []*game.Empire) []string {
	var names []string
	w.Read(func() {
		for _, e := range picked {
			names = append(names, e.Name)
		}
	})
	return names
}

// ignoreMail marks m passed over for the rest of this session.
func (w *ctx) ignoreMail(m game.Message) {
	if w.ignoredMail == nil {
		w.ignoredMail = map[string]bool{}
	}
	w.ignoredMail[m.Key()] = true
}

// mailCount is Read Messages' count: the received mail the stop at the head of
// a turn would still show, less what this session has passed over. Mail stays
// until it is deleted, so an ignored message counts again next session, as it
// is offered again. Must run under the world lock.
func mailCount(w *ctx) int {
	p := w.Player()
	if p == nil {
		return 0
	}
	n := 0
	for _, m := range p.Mail {
		if !m.Sent && !w.ignoredMail[m.Key()] {
			n++
		}
	}
	return n
}

// unreadMail copies the player's received mail, or with sent their own sent
// copies, less what this session has ignored when the caller asked to skip
// those.
func unreadMail(w *ctx, skipIgnored, sent bool) []game.Message {
	var mail []game.Message
	withPlayer(w, func(p *game.Empire) {
		for _, m := range p.Mail {
			if m.Sent != sent || (skipIgnored && w.ignoredMail[m.Key()]) {
				continue
			}
			mail = append(mail, m)
		}
	})
	return mail
}

// applyMailActions removes the deleted messages from the player's live inbox
// (by value, first match, so concurrently-arrived mail is untouched) and mails
// any replies to their re-resolved recipients.
func applyMailActions(w *ctx, deleted []game.Message, replies []mailReply) {
	if len(deleted) == 0 && len(replies) == 0 {
		return
	}
	when := game.StoredStamp(game.Now())
	w.mutatePlayer(func(p *game.Empire) error {
		for _, d := range deleted {
			key := d.Key()
			for i, m := range p.Mail {
				if m.Key() == key {
					p.Mail = append(p.Mail[:i], p.Mail[i+1:]...)
					break
				}
			}
		}
		for _, r := range replies {
			if r.board != "" {
				w.World.ReplyIPMessage(p, r.board, r.toNames[0], r.body, r.public)
				continue
			}
			// A recipient who has gone since is dropped, as Send Message drops one.
			_ = mailRealms(w, p, r.toNames, when, r.body)
		}
		return nil
	})
}

// askQuote runs BRE's "Quote Message?" and its line range, returning the lines
// to open the editor with (nil for none). The range is asked in the message's
// own line numbers and defaults to the whole of it.
//
// A line past the end needs no guard here: promptSuggestedTight caps at the
// message's length, and does it the way BRE does everywhere (#9) — the entry is
// rewritten to the maximum on screen and a SECOND Enter commits it. Only the low
// end can come back out of range, as 0 for an empty or unparseable answer.
func askQuote(s session.Session, m game.Message) []string {
	if strings.TrimSpace(m.Body) == "" {
		return nil
	}
	if !AskYesNo(s, "Quote Message?", true) {
		return nil
	}
	n := len(strings.Split(m.Body, "\n"))
	// A one-line message has one possible range, so IB does not ask for it (#244).
	// The original asks all three questions whatever the length; here the second
	// and third can only be answered 1 and 1, and a reader who wanted no quote at
	// all has already said so at the prompt above. Two lines still offer four
	// ranges, so the shortcut stops at one.
	if n == 1 {
		return quoteLines(m, 1, 1)
	}
	first := max(1, promptSuggestedTight(s, "First Line to Quote", 1, n))
	last := promptSuggestedTight(s, "Last Line to Quote", n, n)
	if last < first {
		return nil
	}
	return quoteLines(m, first, last)
}

// quoteLines builds the quoted block a reply opens with: a "Quote From" header
// and lines first..last of m, each marked "> ". The interplanetary reader names
// the planet as well, as BRE's does ("Quote From <realm> Of <planet>").
//
// Lines that were themselves quoted are carried over like any other, nesting as
// "> > ". Choosing the range is what keeps a thread from growing without bound,
// which is the job BRE gives it.
func quoteLines(m game.Message, first, last int) []string {
	header := fmt.Sprintf("> Quote From %s", m.From)
	if m.FromBoard != "" {
		header = fmt.Sprintf("> Quote From %s Of %s", m.From, m.FromBoard)
	}
	out := []string{header}
	body := strings.Split(m.Body, "\n")
	for _, line := range body[first-1 : last] {
		out = append(out, "> "+line)
	}
	return out
}

// bounceLines puts a bounce's reason into words above the message it hands
// back: in the reader's language, and with the send time on the reader's clock
// like the stamp in the box's header (#313). Nil for any other message, and for
// a bounce stored before bounces carried their reason as data, whose Body
// already says it.
func bounceLines(s session.Session, m game.Message) []string {
	b := m.Bounce
	if b == nil {
		return nil
	}
	var why string
	switch b.Reason {
	case game.BounceNoRealm:
		why = fmt.Sprintf(tr(s, "Your message to %s of %s could not be delivered. There is no such realm there."), b.Realm, m.FromBoard)
	case game.BounceNoCoordinator:
		why = fmt.Sprintf(tr(s, "Your message to the Coordinator of %s could not be delivered. No Coordinator has been elected there."), m.FromBoard)
	case game.BounceNobodyAlive:
		why = fmt.Sprintf(tr(s, "Your message to %s could not be delivered. No realm is alive there."), m.FromBoard)
	default:
		why = fmt.Sprintf(tr(s, "Your message to %s could not be delivered."), m.FromBoard)
	}
	lines := []string{why, fmt.Sprintf(tr(s, "Sent %s."), game.StampIn(b.Sent, sessionZone(s)))}
	if len(b.To) > 0 {
		lines = append(lines, fmt.Sprintf(tr(s, "To: %s."), strings.Join(b.To, ", ")))
	}
	return append(lines, "")
}

// mailOpts are the message reader's four actions.
var mailOpts = []keyOpt{
	{Key: 'R', Label: "Reply,"},
	{Key: 'D', Label: "Delete,", Echo: "Delete"},
	{Key: 'I', Label: "Ignore, or", Echo: "Ignore"},
	{Key: 'Q', Label: "Quit", Echo: "Quit"},
}

// mailChoice reads a single-key command at the message prompt. Unlike every
// other prompt in the game, Enter does NOTHING here: a message is read once and
// then gone, and a player holding Enter through the pre-turn stops would skip
// past it before it registered. Unrecognized keys are ignored until a valid one
// arrives; a dead session quits.
func mailChoice(s session.Session) rune { return readKeys(s, mailOpts, 0, 'Q') }

// mailKey draws one of the reader's action keys: bright cyan in blue brackets.
func mailKey(k string) string {
	return fmt.Sprintf("%s[%s%s%s]%s", dim(ansi.FgBrightBlue), ansi.FgBrightCyan, k, dim(ansi.FgBrightBlue), ansi.Reset)
}

// keepOpts answer what happens to a message once it has been replied to.
var keepOpts = []keyOpt{
	{Key: 'D', Label: "Delete or", Echo: "Delete"},
	{Key: 'K', Label: "Keep original message?", Echo: "Keep"},
}

// deleteAfterReply asks whether the message just replied to goes or stays.
// Enter keeps it, and so does input that has ended, so a dropped caller loses
// nothing.
func deleteAfterReply(s session.Session) bool {
	drainInput(s) // the editor's closing Enter must not answer this
	fmt.Fprint(s, "\n")
	drawKeys(s, keepOpts)
	return readKeys(s, keepOpts, 'K', 'K') == 'D'
}

// renderMessage draws one message in BRE's boxed layout and colors (cyan frame,
// white labels/body, bright-cyan sender, bright-green recipients, bright-blue
// quotes, bright-white date), then the [R]/[D]/[I]/[Q] prompt.
func renderMessage(s session.Session, m game.Message) {
	messageBox(s, m)
	drawKeys(s, mailOpts)
}

// messageBox draws the message itself, without the reader's prompt, so the
// Coordinator's directives are shown in the same box as mail.
func messageBox(s session.Session, m game.Message) {
	// The stamp was stored in UTC by whoever sent it; the reader sees it on their
	// own clock (#267).
	when := game.StampIn(m.When, sessionZone(s))
	fill := mailBoxWidth - 1 - len([]rune(when)) - 5
	if fill < 0 {
		fill = 0
	}
	fmt.Fprintf(s, "\n%s┌%s%s%s%s%s%s\n",
		ansi.FgCyan, strings.Repeat("─", fill),
		ansi.FgBrightWhite, when,
		ansi.FgCyan, strings.Repeat("─", 5), ansi.Reset)
	from := m.From
	switch {
	case m.From == "" && m.FromBoard != "":
		// A notice from the planet itself — deliverIPMessage's bounce for a
		// message that could not be delivered — rather than from any one baron
		// there, so the board's own name stands in for a sender.
		from = m.FromBoard
	case m.FromBoard != "":
		from = fmt.Sprintf(tr(s, "%s on %s"), m.From, m.FromBoard)
	}
	fmt.Fprintf(s, "%s│ %s%s%s%s%s\n",
		ansi.FgCyan, ansi.FgWhite, tr(s, "Message From: "), ansi.FgBrightCyan, from, ansi.Reset)
	// Wrapped inside the box: a sent copy's address can be a list of planets,
	// which runs past the edge where a run of realm letters never did.
	label := tr(s, "Message To  : ")
	pad := strings.Repeat(" ", utf8.RuneCountInString(label))
	for i, line := range strings.Split(help.Wrap(m.To, mailBoxWidth-2-utf8.RuneCountInString(label)), "\n") {
		if i > 0 {
			label = pad
		}
		fmt.Fprintf(s, "%s│ %s%s%s%s%s\n", ansi.FgCyan, ansi.FgWhite, label, ansi.FgBrightGreen, line, ansi.Reset)
	}
	fmt.Fprintf(s, "%s├%s%s\n", ansi.FgCyan, insetRule(mailSepWidth-1, 8), ansi.Reset)
	for _, line := range append(bounceLines(s, m), strings.Split(m.Body, "\n")...) {
		body := ansi.FgWhite
		if strings.HasPrefix(line, ">") {
			body = ansi.FgBrightBlue
		}
		// A bounce notice, or a line quoted a few replies deep, runs past the box,
		// and the terminal would break it mid-word at column 80 with no bar.
		for _, l := range strings.Split(wrapLongLines(line, mailBoxWidth-2, "> "), "\n") {
			fmt.Fprintf(s, "%s│ %s%s%s\n", ansi.FgCyan, body, l, ansi.Reset)
		}
	}
}
