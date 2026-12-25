package menu

import (
	"time"

	"github.com/andy5995/immortal-barons/internal/i18n"
	"github.com/andy5995/immortal-barons/internal/session"
)

// menu_lang.go — which language and clock a caller is shown, and the session
// wrapper that carries both to the output helpers.

// cp437SafeLangs records, per language code, whether that whole catalog maps to
// CP437 — computed once at startup (catalogs are static). A CP437 door can then
// render the catalogs that fit the code page (e.g. German) and fall back to
// English only for the ones that don't (Cyrillic, CJK, Central-European Latin).
// English ("") is trivially safe.
var cp437SafeLangs = func() map[string]bool {
	m := map[string]bool{"": true}
	for _, l := range i18n.Languages {
		// The endonym is vetted along with the catalog: the picker prints it, so
		// a language whose own name can't be shown in CP437 isn't safe either.
		m[l.Code] = session.CP437Encodable(l.Name) &&
			session.AllCP437Encodable(i18n.Strings(l.Code))
	}
	return m
}()

// cp437SafeLang reports whether lang's catalog can be shown on a CP437 terminal.
func cp437SafeLang(lang string) bool { return cp437SafeLangs[lang] }

// asciiSafeLangs is the same test for an ASCII session (-ascii). A letter that
// merely loses its accent still reads, so German qualifies; a catalog that would
// come out as question marks (Cyrillic, CJK) does not.
var asciiSafeLangs = func() map[string]bool {
	m := map[string]bool{"": true}
	for _, l := range i18n.Languages {
		m[l.Code] = session.ASCIIEncodable(l.Name) &&
			session.AllASCIIEncodable(i18n.Strings(l.Code))
	}
	return m
}()

// FittingLang is lang if t can render its catalog, otherwise "" (English): the
// guard playerLang applies, for a caller the menu engine does not have yet.
func FittingLang(t Term, lang string) string {
	if lang != "" && langFits(t, lang) {
		return lang
	}
	return ""
}

// langFits reports whether lang's catalog can be shown on this session's
// charset — every language on a UTF-8 session, and only what survives the
// transcoding on a CP437 or ASCII one.
func langFits(t Term, lang string) bool {
	switch {
	case t.UTF8:
		return true
	case t.ASCII:
		return asciiSafeLangs[lang]
	default:
		return cp437SafeLang(lang)
	}
}

// playerLang is the active caller's UI language ("" = English), used to
// localize menu chrome at render time.
func playerLang(c *ctx) string {
	if c == nil {
		return ""
	}
	lang := c.lang // the first-run pick, for a session with no empire yet
	if p := c.Player(); p != nil && p.Language != "" {
		lang = p.Language
	}
	if lang == "" {
		return ""
	}
	// A UTF-8 session renders any language. A CP437 or ASCII session renders only
	// a catalog that survives the transcoding (e.g. German); anything else
	// (Cyrillic, CJK) falls back to English rather than mojibake. This one render-time guard
	// also keeps a language set on a UTF-8 session from breaking when the same
	// empire is later reached through a CP437 door.
	if langFits(c.Term, lang) {
		return lang
	}
	return ""
}

// playerZone is the active caller's zone, from their Preferences ("" = UTC).
// Times are stored in UTC and rendered here, so two barons on boards an ocean
// apart each read a stamp on their own clock (#267).
func playerZone(c *ctx) *time.Location {
	if c == nil {
		return time.UTC
	}
	return c.Player().Location()
}

// langSession wraps a Session so downstream output helpers can learn the
// caller's language from the Session alone (they receive s but not the World).
// The language is read live from the active empire, so a mid-session change in
// Preferences takes effect immediately. This is per-session state, so it stays
// correct for a front-end running concurrent sessions in one process.
type langSession struct {
	session.Session
	c *ctx
}

func (l *langSession) Lang() string { return playerLang(l.c) }

// NotePause records that a Paused bar was just dismissed; see ctx.justPaused.
func (l *langSession) NotePause() { l.c.justPaused = true }

// Zone is read live from the active empire, for the same reason Lang is: a
// change in Preferences shows on the next screen drawn.
func (l *langSession) Zone() *time.Location { return playerZone(l.c) }

// SetInputLine forwards the prompt-restore hook down to the inner session so an
// idle/time warning can reprint the caller's current input line.
func (l *langSession) SetInputLine(line string) {
	if s, ok := l.Session.(session.InputLineSetter); ok {
		s.SetInputLine(line)
	}
}

// DrainInput forwards the single-key trailing-terminator drain to the inner
// session; the embedded Session promotes ReadKey but not this optional method.
func (l *langSession) DrainInput() { session.Drain(l.Session) }

// UTF8, ASCII and ANSI forward the caller's charset and ANSI markers down to the
// inner session. Embedding promotes only the Session interface's own methods, so
// without these session.IsASCII answers "not ASCII" for every caller inside the
// menu engine — and answers it silently, because it has a default. That is what
// kept the pirate raider's ASCII mark from ever being chosen (7e2e5630).
func (l *langSession) UTF8() bool  { return session.IsUTF8(l.Session) }
func (l *langSession) ASCII() bool { return session.IsASCII(l.Session) }
func (l *langSession) ANSI() bool  { return session.HasANSI(l.Session) }

// Column forwards the cursor column from the tracker below, which is what lets
// a prompt inside the menu engine erase back to where its answer began.
func (l *langSession) Column() int { n, _ := session.Column(l.Session); return n }

// sessionLang extracts the caller's language from a wrapped Session, or "" for
// a plain Session (e.g. tests) — which renders English.
func sessionLang(s session.Session) string {
	if lp, ok := s.(interface{ Lang() string }); ok {
		return lp.Lang()
	}
	return ""
}

// sessionZone extracts the caller's zone from a wrapped Session, or UTC for a
// plain Session (e.g. tests and the bulletin files, which have no reader).
func sessionZone(s session.Session) *time.Location {
	if z, ok := s.(interface{ Zone() *time.Location }); ok {
		return z.Zone()
	}
	return time.UTC
}

// tr translates msgid to the session's language, for direct-print call sites
// that don't go through a prompt/ok/fail helper. Keep color codes and layout
// whitespace outside the msgid so the catalog holds clean, translatable text.
func tr(s session.Session, msgid string) string {
	return i18n.T(sessionLang(s), msgid)
}
