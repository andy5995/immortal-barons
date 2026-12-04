package store

import (
	"bufio"
	"crypto/ed25519"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/andy5995/immortal-barons/internal/game"
)

// ParseNodeList reads a roster and drops any block it cannot use. Callers that
// have to TELL the sysop what was dropped — the setup checkup — want
// ParseNodeListReport instead: a board missing from the roster is unreachable
// and its packets are refused, which is not a thing to learn from a board count
// that is one lower than expected.
func ParseNodeList(path string) ([]game.LeagueNode, error) {
	nodes, _, err := ParseNodeListReport(path)
	return nodes, err
}

// ParseNodeListReport reads a BRNODES-style league node list. Each node is a block of
// six lines — number, name, FidoNet address, city, state, country — separated
// by one or more blank lines (matching docs/brnodes.sam in the original), with
// an OPTIONAL seventh line carrying that board's packet-signing public key
// (#118). Nodes with an unparseable number are skipped.
//
// The key line is seventh rather than woven in so a roster written before it
// existed still parses unchanged, and one written with it is ignored gracefully
// by an older board: the block is read by index, and index six is simply absent.
//
// Every one of the six lines must carry a value. The format cannot express an
// empty field: a blank line is what ends a block, so a roster written with one
// missing (no city, say) loses that board here. That is deliberate — the loss
// happens on the Coordinator's own board, where they notice, rather than
// silently on everyone else's.
func ParseNodeListReport(path string) (nodes []game.LeagueNode, problems []string, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()

	var block []string
	flush := func() {
		if len(block) >= 6 {
			n, hosts, relay, err := parseNodeNumber(block[0])
			if err != nil {
				problems = append(problems, fmt.Sprintf("%q (%s) was skipped: a node number must be 1 to %d",
					strings.TrimSpace(block[1]), strings.TrimSpace(block[0]), game.MaxNodeNumber))
			}
			if err == nil {
				var key string
				if len(block) >= 7 {
					key = strings.TrimSpace(block[6])
				}
				name := strings.TrimSpace(block[1])
				// Kept as written: the board meant to be checked, so a key that
				// does not decode refuses its packets (World.BoardPublicKey)
				// rather than leaving them unchecked. Named here so the sysop
				// learns why.
				if raw, err := hex.DecodeString(key); key != "" && (err != nil || len(raw) != ed25519.PublicKeySize) {
					problems = append(problems, fmt.Sprintf("%s's public key does not read as a key, so its packets are refused",
						name))
				}
				if len(name) > game.MaxNodeNameLen {
					problems = append(problems, fmt.Sprintf("node %d's name is %d bytes and was cut to %d",
						n, len(name), game.MaxNodeNameLen))
					name = name[:game.MaxNodeNameLen]
				}
				nodes = append(nodes, game.LeagueNode{
					Number:    n,
					Hosts:     hosts,
					Name:      name,
					Address:   strings.TrimSpace(block[2]),
					City:      strings.TrimSpace(block[3]),
					State:     strings.TrimSpace(block[4]),
					Country:   strings.TrimSpace(block[5]),
					PublicKey: key,
					Relay:     relay,
				})
			}
		}
		block = nil
	}

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		block = append(block, line)
	}
	flush()
	return nodes, problems, sc.Err()
}

// parseNodeNumber reads a roster block's first line: a node number, optionally
// followed by "HOST" and the numbers this board forwards for ("2 HOST 3 4 8"),
// and "RELAY" for a board with no players ("1 HOST 2 3 4 RELAY").
func parseNodeNumber(line string) (int, []int, bool, error) {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return 0, nil, false, strconv.ErrSyntax
	}
	n, err := strconv.Atoi(fields[0])
	if err != nil {
		return 0, nil, false, err
	}
	// Node numbers are 1-based. A 0 here would be looked up by every board
	// whose own name is absent from the roster, since NodeNumber answers 0 for
	// a name it cannot find — handing that board a stranger's roster entry as
	// its own origin, silently.
	if n < 1 || n > game.MaxNodeNumber {
		// game.MaxNodeNumber says why the ceiling is where it is.
		return 0, nil, false, strconv.ErrRange
	}
	var hosts []int
	relay := false
	for i := 1; i < len(fields); i++ {
		if strings.EqualFold(fields[i], "HOST") {
			continue
		}
		if strings.EqualFold(fields[i], "RELAY") {
			relay = true
			continue
		}
		if h, err := strconv.Atoi(fields[i]); err == nil && h >= 1 && h <= game.MaxNodeNumber {
			hosts = append(hosts, h)
		}
	}
	return n, hosts, relay, nil
}

// BoardConfig is an original BRE BBS.CFG, read to import a board's settings
// (see importBoardConfig). Its seven positional fields identify the board and
// its mailer: IncomingFileDir and OutgoingNetmailDir are the mailer's
// directories, not the game's own packet directories.
type BoardConfig struct {
	Sysop              string
	PlanetName         string
	Address            string
	IncomingFileDir    string
	OutgoingNetmailDir string
	League             int
	Mailer             string
}

// ParseBoardConfig reads a BBS.CFG-style file: seven lines, in order — sysop
// name, planet name, node address, incoming file dir, netmail dir, league
// number, mailer. Missing trailing lines are left blank.
func ParseBoardConfig(path string) (BoardConfig, error) {
	f, err := os.Open(path)
	if err != nil {
		return BoardConfig{}, err
	}
	defer f.Close()

	var lines []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		lines = append(lines, strings.TrimSpace(sc.Text()))
		if len(lines) == 7 {
			break
		}
	}
	if err := sc.Err(); err != nil {
		return BoardConfig{}, err
	}
	get := func(i int) string {
		if i < len(lines) {
			return lines[i]
		}
		return ""
	}
	league, _ := strconv.Atoi(get(5))
	return BoardConfig{
		Sysop:              get(0),
		PlanetName:         get(1),
		Address:            get(2),
		IncomingFileDir:    get(3),
		OutgoingNetmailDir: get(4),
		League:             league,
		Mailer:             get(6),
	}, nil
}

// WriteNodeList writes the roster back in the same block format ParseNodeList
// reads. A member board calls this after adopting the Coordinator's broadcast
// (#64), so the roster survives a restart — World.LeagueNodes is not part of the
// saved world, it is loaded from this file.
func WriteNodeList(path string, nodes []game.LeagueNode) error {
	var b strings.Builder
	for i, n := range nodes {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "%d", n.Number)
		if len(n.Hosts) > 0 {
			b.WriteString(" HOST")
			for _, h := range n.Hosts {
				fmt.Fprintf(&b, " %d", h)
			}
		}
		if n.Relay {
			b.WriteString(" RELAY")
		}
		fmt.Fprintf(&b, "\n%s\n%s\n%s\n%s\n%s\n", n.Name, n.Address, n.City, n.State, n.Country)
		// Only written when set, so a keyless roster round-trips byte for byte.
		if n.PublicKey != "" {
			fmt.Fprintf(&b, "%s\n", n.PublicKey)
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(b.String()), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
