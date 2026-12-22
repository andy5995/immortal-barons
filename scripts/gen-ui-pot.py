#!/usr/bin/env python3
"""Extract translatable UI strings from the Go source into a gettext .pot
template (po/ui/immortal-barons.pot).

The game localizes UI strings through a small set of call sites, so we scan for
their string-literal arguments:

  - tr(s, "...")                      direct-print helper
  - plural(s, n, "one", "many")       both wordings of a counted figure
  - ok / okNoPause(s, "..." / fail via errors     feedback
  - prompt / promptInt / promptSuggested(Tight) / AskYesNo / askYesNoHere
  - i18n.T(lang, "...")               explicit lookups (menu draw)
  - menu item Label:/Title: literals  menu chrome
  - errors.New("...") in internal/game, internal/menu and internal/play
    (surfaced to the player via fail())
  - typed op constants in internal/game whose value IS a menu label

This is a translation-time helper only — not part of the build. Run it after
adding new strings, then fill in msgstr in internal/i18n/locale/<lang>.po.
Untranslated strings fall back to English at runtime, so the .pot is a
convenience for translators, not a build gate.
"""
import re
import os
import glob

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))

# A Go interpreted string literal (no raw backtick strings; those aren't used
# for UI text). Captures the inner bytes with escapes intact.
STR = r'"((?:[^"\\]|\\.)*)"'

CALL_PATTERNS = [
    re.compile(r'\btr\(s,\s*' + STR),
    re.compile(r'\bi18n\.T\([^,]+,\s*' + STR),
    re.compile(r'\bok\(s,\s*' + STR),
    re.compile(r'\bokNoPause\(s,\s*' + STR),
    re.compile(r'\bprompt\(s,\s*' + STR),
    re.compile(r'\bpromptInt\(s,\s*' + STR),
    re.compile(r'\bpromptSuggested\(s,\s*' + STR),
    re.compile(r'\bpromptSuggestedTight\(s,\s*' + STR),
    re.compile(r'\bAskYesNo\(s,\s*' + STR),
    re.compile(r'\baskYesNoHere\(s,\s*' + STR),
    re.compile(r'\baskYesNoKeys\(s,\s*' + STR),
    re.compile(r'\bstatLine\(s,\s*[^,]+,\s*' + STR),
    # Wrappers whose CALLER writes the msgid. Found by listing the funcs with a
    # string parameter that reaches tr()/i18n.T and diffing that against this
    # list -- the check the release guide asks for, which caught five strings
    # nobody had ever been shown.
    re.compile(r'\bbuildTradeBasket\(s,\s*[^,]+,\s*' + STR),
    re.compile(r'\bstatusRowPrefix\(s,\s*' + STR),
    re.compile(r'\brefuseInProtection\(s,\s*[^,]+,\s*' + STR),
    re.compile(r'\bperDayCap\(\d+,\s*' + STR),  # the config editor's per-day caps
    # The bank's deposit/withdraw prompt: money() hands its first argument
    # straight to promptSuggested, so the caller writes the msgid.
    re.compile(r'\bmoney\(' + STR),
    # Game Setup's names of the weapons that are switched off.
    re.compile(r'\bweaponName\{[^,}]+,\s*' + STR),
    re.compile(r'\btitled\(' + STR),  # bulletin page headings not drawn from a table
    re.compile(r'\b(?:Label|Title):\s*' + STR),
    re.compile(r'\bEcho:\s*' + STR),
    # A literal error handed straight to fail(): fail translates err.Error().
    re.compile(r'\bfail(?:NoPause)?\(s,\s*fmt\.Errorf\(' + STR),  # the word a bracketed-key prompt echoes (keyOpt)
    # Preferences toggle labels. They live in the toggleRow table rather than in
    # the onOff() call, because the value column is sized from the whole group
    # and onOff is handed the group plus a field off the row -- so no literal
    # reaches it. Name: is unique to that table outside tests, which are skipped.
    re.compile(r'\bName:\s*' + STR),
    # The two answers those rows show. Consts, so nothing calls i18n.T on a
    # literal; the declaration is the msgid (as for CovertOp below).
    re.compile(r'\btoggle(?:Yes|No)\s*=\s*' + STR),
    re.compile(r'\bwithPrice\(' + STR),  # menu items that carry their own price
    # The Attack Type help's three topics: the browser translates them through
    # tr(s, t.name), which reads a variable, so the table's own fields are the
    # msgids. The field names are unique to that table.
    re.compile(r'\b(?:name|body):\s*' + STR),
    # Table column heads ([]tableColumn rows): printTableHead translates c.head.
    re.compile(r'^\s*\{' + STR + r',\s*(?:\d+|gaWidth\w+)\},'),
]
ERR_PATTERN = re.compile(r'errors\.New\(' + STR + r'\)')

# internal/game writes some player-visible text itself (battle reports, the
# events it files on the other player's recap). It cannot import internal/menu,
# so it translates through a local tr() closure or i18n.T keyed on the empire's
# own Language — neither of which the menu-side patterns above match.
# A menu item whose label comes from the constant it dispatches on (the covert
# ops) has no literal left in internal/menu for the Label: pattern to find, so
# the constant's own declaration is the msgid.
# The unit table's own names are the other case: internal/menu translates a
# good by the name it reads off the row (marketDisplayName, marketBuy), so no
# literal is left on the menu side for the patterns above to find. The seven
# singulars reached the market screens untranslated for that reason.
GAME_PATTERNS = [
    re.compile(r'\bCovertOp\s*=\s*' + STR),
    re.compile(r'\b(?:Singular|Plural):\s*' + STR),
    # The region table's names, for the same reason as the goods' above: every
    # screen translates a region by the name it reads off the row, so nothing
    # on the menu side is a literal. All nine reached the status screen, the
    # region table and the buy/sell lists untranslated until this was added.
    re.compile(r'&Region\{Name:\s*' + STR),
    re.compile(r'\btr\(' + STR),
    re.compile(r'\bi18n\.T\([^,]+,\s*' + STR),
]

# The engine's own messages (#297): events and interplanetary reports are a
# template plus values, put into words when shown. say("...") and msgid("...")
# carry a template; sayN and msgidN carry a counted pair. These are matched over the whole
# file, since a pair's two halves often sit on separate lines.
# The marker names live in engine-msg-markers.json, which the Go catalog test
# reads too, so the two cannot disagree about what a template is.
import json
_MARKERS = json.load(open(os.path.join(os.path.dirname(os.path.abspath(__file__)),
                                       "engine-msg-markers.json"), encoding="utf-8"))
GAME_MSG_PATTERNS = [
    re.compile(r'\b(?:' + "|".join(_MARKERS["single"]) + r')\(\s*' + STR),
]
GAME_MSG_PAIRS = [
    re.compile(r'\b(?:' + "|".join(_MARKERS["pair"]) + r')\(\s*' + STR + r',\s*' + STR, re.S),
]

# plural(s, n, "one", "many") carries BOTH wordings, and the count argument may
# itself contain commas (math.Max(1, ...)), so match the last two literals in
# the call rather than counting arguments. The pair is ONE catalog entry, a
# msgid with its msgid_plural, so a language can give it more than two forms.
PLURAL_PATTERN = re.compile(r'\bplural\(s,.*?' + STR + r',\s*' + STR + r'\)')
# pluralOf(s, "one", "many", n, args...) takes the two wordings first, because
# its template holds other values too.
PLURALOF_PATTERN = re.compile(r'\bpluralOf\(s,\s*' + STR + r',\s*' + STR)

# Game Setup's and the news totals' own helpers, whose labels are arguments in
# known places. A pair() runs over two lines and its values hold commas and
# strings of their own, so the arguments are split rather than matched.
LABEL_CALLS = {"row": (0,), "offRow": (0,), "group": (0,), "pair": (0, 2),
               "countOr": (1,), "daysOr": (1,)}
LABEL_CALL = re.compile(r'\b(' + "|".join(LABEL_CALLS) + r')\(')

def call_args(src, start):
    """The arguments of the call whose opening bracket ends at start."""
    args, depth, cur, i = [], 0, start, start
    while i < len(src):
        c = src[i]
        if c == '"':
            i = re.compile(STR).match(src, i).end()
            continue
        if c in "([{":
            depth += 1
        elif c in ")]}":
            if depth == 0:
                return args + [src[cur:i].strip()]
            depth -= 1
        elif c == "," and depth == 0:
            args.append(src[cur:i].strip())
            cur = i + 1
        i += 1
    return args

def label_args(src):
    """The literal labels passed to LABEL_CALLS, with where each call starts."""
    for m in LABEL_CALL.finditer(src):
        if src[src.rfind("\n", 0, m.start()) + 1:m.start()].lstrip().startswith("//"):
            continue
        args = call_args(src, m.end())
        for n in LABEL_CALLS[m.group(1)]:
            lit = re.fullmatch(STR, args[n]) if n < len(args) else None
            # A row() that takes a format rather than a label is not one.
            if lit and "%" not in lit.group(1):
                yield lit.group(1), m.start()

def go_files(*subdirs):
    for sub in subdirs:
        for path in glob.glob(os.path.join(ROOT, sub, "**", "*.go"), recursive=True):
            if path.endswith("_test.go"):
                continue
            yield path

def extract():
    seen = {}  # msgid -> first "file:line"
    plurals = {}  # msgid -> msgid_plural
    def add(mid, loc):
        if mid and mid not in seen:
            seen[mid] = loc
    def add_plural(one, many, loc):
        add(one, loc)
        plurals[one] = many
    # internal/menu is the bulk of the UI; internal/play holds the first-run
    # onboarding text; cmd holds the -help/usage strings (flag descriptions wrapped
    # in i18n.T so they translate to the locale).
    for path in go_files("internal/menu", "internal/play", "cmd"):
        rel = os.path.relpath(path, ROOT)
        for n, line in enumerate(open(path, encoding="utf-8"), 1):
            for pat in CALL_PATTERNS:
                for m in pat.finditer(line):
                    add(m.group(1), f"{rel}:{n}")
            for m in PLURAL_PATTERN.finditer(line):
                add_plural(m.group(1), m.group(2), f"{rel}:{n}")
            for m in PLURALOF_PATTERN.finditer(line):
                add_plural(m.group(1), m.group(2), f"{rel}:{n}")
            # The menu's own sentinel errors reach the player through fail(),
            # as internal/game's do. cmd's are for the sysop and stay English.
            if not rel.startswith("cmd"):
                for m in ERR_PATTERN.finditer(line):
                    add(m.group(1), f"{rel}:{n}")
    for path in go_files("internal/menu"):
        rel = os.path.relpath(path, ROOT)
        src = open(path, encoding="utf-8").read()
        for label, at in label_args(src):
            add(label, f"{rel}:{src.count(chr(10), 0, at) + 1}")
    # The help browser's category names: it translates them through
    # tr(s, help.CategoryName(c)), which reads the map, so the map's own values
    # are the msgids. All reached the browser untranslated until this was added.
    help_go = os.path.join(ROOT, "internal", "help", "help.go")
    inside = False
    for n, line in enumerate(open(help_go, encoding="utf-8"), 1):
        if line.startswith("var categoryNames"):
            inside = True
        elif inside and line.startswith("}"):
            inside = False
        elif inside:
            m = re.search(r':\s*' + STR, line)
            if m:
                add(m.group(1), f"internal/help/help.go:{n}")
    for path in go_files("internal/game"):
        rel = os.path.relpath(path, ROOT)
        for n, line in enumerate(open(path, encoding="utf-8"), 1):
            for m in ERR_PATTERN.finditer(line):
                add(m.group(1), f"{rel}:{n}")
            for pat in GAME_PATTERNS:
                for m in pat.finditer(line):
                    add(m.group(1), f"{rel}:{n}")
        src = open(path, encoding="utf-8").read()
        def loc(m):
            return f"{rel}:{src.count(chr(10), 0, m.start()) + 1}"
        for pat in GAME_MSG_PAIRS:
            for m in pat.finditer(src):
                add_plural(m.group(1), m.group(2), loc(m))
        for pat in GAME_MSG_PATTERNS:
            for m in pat.finditer(src):
                if m.group(1) not in plurals:
                    add(m.group(1), loc(m))
    return seen, plurals

def main():
    seen, plurals = extract()
    out = os.path.join(ROOT, "po", "ui", "immortal-barons.pot")
    os.makedirs(os.path.dirname(out), exist_ok=True)
    with open(out, "w", encoding="utf-8") as f:
        f.write('# Immortal Barons UI strings — extraction template.\n')
        f.write('# Generated by scripts/gen-ui-pot.py. Fill msgstr in\n')
        f.write('# internal/i18n/locale/<lang>.po (same msgid).\n')
        f.write('msgid ""\nmsgstr ""\n'
                '"Content-Type: text/plain; charset=UTF-8\\n"\n\n')
        for mid in sorted(seen):
            f.write(f'#: {seen[mid]}\n')
            f.write(f'msgid "{mid}"\n')
            if mid in plurals:
                f.write(f'msgid_plural "{plurals[mid]}"\n')
                f.write('msgstr[0] ""\nmsgstr[1] ""\n\n')
            else:
                f.write('msgstr ""\n\n')
    print(f"wrote {out} ({len(seen)} strings)")

if __name__ == "__main__":
    main()
