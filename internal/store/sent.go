package store

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/andy5995/immortal-barons/internal/game"
)

// SentDir, under the data directory, holds a copy of every packet of answers
// this board wrote (game.Packet.CarriesAnswers), named by its number, so one a
// receipt shows was lost can be sent again byte for byte (#393). Copies are deleted after game.ReceiptAge, timed
// on the game's clock like the receipts they wait for.
const SentDir = "sent"

func sentCopyPath(dataDir string, seq uint64) string {
	return filepath.Join(dataDir, SentDir, strconv.FormatUint(seq, 10)+PacketExt)
}

// saveSentCopy keeps data, the bytes of this board's packet seq as written.
// A copy that cannot be written is not an error for the send: the packet has
// gone, and if it is ever reported missing the sysop is told no copy was kept.
func saveSentCopy(dataDir string, seq uint64, data []byte, now time.Time) {
	if seq == 0 {
		return
	}
	path := sentCopyPath(dataDir, seq)
	if os.MkdirAll(filepath.Join(dataDir, SentDir), 0o755) == nil && writePacketAtomic(path, data) == nil {
		_ = os.Chtimes(path, now, now)
	}
}

// pruneSentCopies deletes copies older than game.ReceiptAge. A copy is kept
// until then even after one board gave up on it, since an unrouted broadcast
// has one copy for every board it went to.
func pruneSentCopies(dataDir string, now time.Time) {
	dir := filepath.Join(dataDir, SentDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && now.Sub(info.ModTime()) > game.ReceiptAge {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// resendLost sends again the answers receipts showed were lost, as
// World.PlanResends decides, through the next hop the roster gives now, which
// is the first copy's unless the roster changed. A copy that is gone, or that
// was never addressed to that board, cannot be resent and is given up on. One
// that cannot be written is tried again on the next run, and still counts
// against ReceiptAge, whose expiry tells the sysop. Run before the world is
// saved, so a run whose save fails sends the copy again on the next run
// without having counted this one; the receiver drops the extra copy as seen.
func resendLost(w *game.World, dir string, now time.Time) {
	resend, giveUp := w.PlanResends(now)
	dataDir := w.Config.DataDir
	var log []string
	for _, board := range slices.Sorted(maps.Keys(resend)) {
		var noCopy []uint64
		for _, seq := range resend[board] {
			data, err := os.ReadFile(sentCopyPath(dataDir, seq))
			var p game.Packet
			if err != nil || json.Unmarshal(data, &p) != nil || p.Seq != seq ||
				(p.ToBoard != "" && p.ToBoard != board) {
				noCopy = append(noCopy, seq)
				continue
			}
			target, hop := packetTarget(w, p, dir)
			name := packetFilename(p, data)
			if os.MkdirAll(target, 0o755) != nil || writePacketAtomic(filepath.Join(target, name), data) != nil {
				continue // tried again on the next run, uncounted
			}
			w.NoteResent(board, seq)
			log = append(log, PacketLogLine("out", "#%d to %s (sent again: a receipt shows it never arrived): %s",
				seq, viaHop(board, hop), name))
		}
		w.NoteGivenUp(board, noCopy, true)
	}
	for _, board := range slices.Sorted(maps.Keys(giveUp)) {
		w.NoteGivenUp(board, giveUp[board], false)
	}
	AppendPacketLog(dataDir, log, time.Now())
}
