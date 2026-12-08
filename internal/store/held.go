package store

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/andy5995/immortal-barons/internal/game"
)

// HeldDir is where a packet waits when it speaks a protocol this build cannot
// apply. It is NOT refused: refusing destroys a roster update, mail, or a
// returning strike that would have been perfectly good once the two boards are
// level again, and the sender has no way to know it should send it twice.
//
// Held packets are re-read at the start of every planetary run, so a board that
// upgrades applies its backlog on the next run with nobody doing anything.
const HeldDir = "held"

// Config.HeldMaxAge bounds the wait (HeldPacketDays in bbs.cfg). A packet held
// because it failed its signature check may be a board that has not been given
// a key yet — which recovers — or a board forging packets, which never will, and
// whose files would otherwise pile up in the held directory for the life of the
// league. Both look the same on arrival, so the only safe distinction is time:
// keep them long enough that a Coordinator noticing and publishing a key
// rescues the backlog, and no longer. Measured from the file's modification
// time, which is when this board set it aside.

// heldPath is the data directory's held-packet folder.
func heldPath(dataDir string) string { return filepath.Join(dataDir, HeldDir) }

// MoveFile moves a file, falling back to copy-and-delete when the two paths are
// on different filesystems. os.Rename alone is not enough: an inbound or
// outbound directory is often the MAILER's, a different mount from the game's
// data directory — on Windows a different drive letter, which rename refuses
// outright ("cannot move the file to a different disk drive"). The FTN
// transport moves its packets with it for that reason.
func MoveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	return copyThenRemove(src, dst)
}

// copyThenRemove is MoveFile's cross-filesystem half, split out so a test can
// reach it without staging two mounts.
func copyThenRemove(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	// Closed before the source is removed, NOT deferred: Windows refuses to
	// delete a file that is still open, so a deferred close leaves the copy
	// made and the original in place — a packet delivered twice on the one
	// platform this path matters most on, since the copy runs when inbound is a
	// different mount from the data directory. The close is repeated on every
	// error return below rather than deferred for that reason.
	// Written under a temporary name and renamed into place, so a run
	// interrupted mid-copy cannot leave a half-packet that later reads as a
	// corrupt one. The rename is within one directory, so it cannot hit EXDEV.
	tmp := dst + ".part"
	out, err := os.Create(tmp)
	if err != nil {
		in.Close()
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		in.Close()
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := in.Close(); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	// The copy carries the source's modification time with it. Config.HeldMaxAge is
	// measured from that stamp, and a ruleset-held packet is released to inbound
	// and held again on every run (#264) — so a fresh mtime per copy would restart
	// its clock every time and it would never age out. os.Rename keeps the stamp;
	// this path has to be made to.
	if info, err := os.Stat(src); err == nil {
		_ = os.Chtimes(tmp, info.ModTime(), info.ModTime())
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Remove(src)
}

// holdPacket moves an inbound packet file aside to wait — for a build that can
// read it, or for the roster key that would let its signature verify (#185). A
// failure to move it is reported to the caller: silently leaving the file in the
// inbound directory would have it re-read, re-held and re-announced on every run
// for as long as the mismatch lasts.
func holdPacket(dataDir, path string) error {
	dir := heldPath(dataDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return MoveFile(path, filepath.Join(dir, filepath.Base(path)))
}

// releaseHeld moves every held packet this build can now read back into the
// inbound directory, and reports how many moved. The ones it still cannot read
// stay put, until they are older than maxAge; those are deleted and named in
// expired, so the sysop learns what was never applied.
//
// Moving them back rather than applying them here is deliberate: they then go
// through the ordinary inbound path, so the league check, the duplicate check,
// the addressing check and both signature checks all apply exactly as they would
// have on the day the packet arrived. A second, shorter path into the world is
// how a check gets skipped by accident.
func releaseHeld(dataDir, inboundDir string, maxAge time.Duration) (moved int, expired []string, err error) {
	err = eachHeldPacket(dataDir, func(path string, e os.DirEntry, p *game.Packet) {
		// Age it out first, so a packet that will never verify cannot be
		// released, re-refused and re-held on every run forever.
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > maxAge {
			if os.Remove(path) == nil {
				expired = append(expired, e.Name())
			}
			return
		}
		if p == nil || !game.SpeaksOurProtocol(p.Protocol) {
			return
		}
		if err := MoveFile(path, filepath.Join(inboundDir, e.Name())); err != nil {
			return
		}
		moved++
	})
	return moved, expired, err
}

// protocolHeldBoards names the boards whose traffic this board is holding for a
// protocol difference right now: a packet from them waits in the held directory
// for that reason, and nothing applied from them since says the link has moved
// on (game.World.ProtocolHoldCurrent). The lost-forces timer stops for items
// aimed at these boards (#190). Packets held for any other reason are left out:
// a ruleset or signature hold is never released into an answer the timer would
// be waiting for.
func protocolHeldBoards(w *game.World) map[string]bool {
	var held map[string]bool
	eachHeldPacket(w.Config.DataDir, func(_ string, e os.DirEntry, p *game.Packet) {
		if p == nil || p.FromBoard == "" || game.SpeaksOurProtocol(p.Protocol) {
			return
		}
		var arrived time.Time
		if info, err := e.Info(); err == nil {
			arrived = info.ModTime()
		}
		if !w.ProtocolHoldCurrent(p.FromBoard, arrived) {
			return
		}
		if held == nil {
			held = map[string]bool{}
		}
		held[p.FromBoard] = true
	})
	return held
}

// eachHeldPacket calls fn for every packet file in the held directory, with the
// packet it holds, or nil when the file cannot be read or decoded. A missing
// held directory holds nothing.
func eachHeldPacket(dataDir string, fn func(path string, e os.DirEntry, p *game.Packet)) error {
	entries, err := os.ReadDir(heldPath(dataDir))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !IsPacketFile(e.Name()) {
			continue
		}
		path := filepath.Join(heldPath(dataDir), e.Name())
		var p *game.Packet
		if data, err := os.ReadFile(path); err == nil {
			var decoded game.Packet
			if json.Unmarshal(data, &decoded) == nil {
				p = &decoded
			}
		}
		fn(path, e, p)
	}
	return nil
}

// HeldPacket is one file in the held directory, as the sysop panel lists it.
type HeldPacket struct {
	File      string
	FromBoard string // "" when the file cannot be read
	Type      string // game.Packet.PacketType; "" when the file cannot be read
	Reason    HeldReason
	// Arrived is the file's modification time: when it was written or reached
	// this board. Holding moves the file without touching it, and Config.HeldMaxAge
	// counts from it, so a packet released and held again keeps its first one.
	Arrived time.Time
	Expires time.Time // when Config.HeldMaxAge deletes it
	// PausesLostForces is a protocol hold that is stopping the lost-forces
	// timer for strikes sent to FromBoard (#190).
	PausesLostForces bool
}

// HeldReason is why a packet is waiting in the held directory.
type HeldReason string

const (
	HeldUnreadable HeldReason = "unreadable"
	HeldProtocol   HeldReason = "protocol"
	HeldSignature  HeldReason = "signature"
	HeldRules      HeldReason = "rules"
	// HeldGame is a packet from a league game this board has not begun: its
	// sender has carried out a Coordinator reset this board has not had yet
	// (#396). It clears when this board resets.
	HeldGame HeldReason = "game"
	// HeldClear is a packet no check would hold today: the next planetary run
	// releases a protocol hold on its own, and a signature hold clears once the
	// file goes back through inbound. A rules hold rarely gets here: the packet
	// states the rules it was written under, so it clears only inside the grace
	// after a ruleset change (RulesetGraceDays) and otherwise waits to expire.
	HeldClear HeldReason = "clear"
)

// holdReason is why applyStagedPacket holds p, or HeldClear when it would apply
// it. It is the one copy of that decision: applyStagedPacket acts on it, and
// HeldPackets reports it, so a new hold cannot be listed as clear. It reads w
// and changes nothing.
func holdReason(w *game.World, p game.Packet) HeldReason {
	switch {
	case !game.SpeaksOurProtocol(p.Protocol):
		return HeldProtocol
	// Asked BEFORE the rules, so the fingerprint has been through the sending
	// board's own signature wherever the roster carries a key for it.
	case w.OriginRefused(p):
		return HeldSignature
	// Before the rules: a later game usually plays other rules, and the cure is
	// this board's reset, not the sender's.
	case w.FromLaterGame(p):
		return HeldGame
	case w.RulesetDivergent(p):
		return HeldRules
	}
	return HeldClear
}

// HeldPackets lists the held directory. Nothing records why a packet was held,
// so the reason is asked again of holdReason; it changes nothing in w or on
// disk.
func HeldPackets(w *game.World) ([]HeldPacket, error) {
	var out []HeldPacket
	paused := protocolHeldBoards(w)
	err := eachHeldPacket(w.Config.DataDir, func(_ string, e os.DirEntry, p *game.Packet) {
		h := HeldPacket{File: e.Name(), Reason: HeldUnreadable}
		if info, err := e.Info(); err == nil {
			h.Arrived = info.ModTime()
			h.Expires = h.Arrived.Add(w.Config.HeldMaxAge())
		}
		if p != nil {
			h.FromBoard, h.Type = p.FromBoard, p.PacketType()
			h.Reason = holdReason(w, *p)
			h.PausesLostForces = h.Reason == HeldProtocol && paused[p.FromBoard]
		}
		out = append(out, h)
	})
	return out, err
}
