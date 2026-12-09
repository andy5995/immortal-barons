package store

import (
	"errors"
	"fmt"
	"io"
	"os"
)

// The largest packet a league sends is a reset carrying its mods, and one mod
// is at most 16 MiB of files (mod.MaxModFiles of mod.MaxModFileSize). Real
// traffic is a few kilobytes. Every inbound file is read whole into memory and
// then decoded, so these caps are what keep one oversized or hostile file from
// exhausting a small host before the run can save (#340).
const (
	// MaxPacketSize caps one packet, as written and as read.
	MaxPacketSize = 32 << 20
	// MaxInboundFile caps any file read from an inbound directory: a packet, or
	// a transport bundle holding up to MaxBundleSize of packets.
	MaxInboundFile = MaxBundleSize + 16<<20
	// MaxBundleSize caps what one transport bundle expands to.
	MaxBundleSize = 2 * MaxPacketSize
)

// ReadInboundFile reads a file from an inbound directory under its cap:
// MaxInboundFile for a transport bundle, MaxPacketSize for anything else. The
// bundle test reads only the first bytes, so a plain packet is never read past
// its own cap.
func ReadInboundFile(path string) ([]byte, error) {
	limit := int64(MaxPacketSize)
	if IsBundleFile(path) {
		limit = MaxInboundFile
	}
	return ReadCapped(path, limit)
}

// ErrTooLarge is the refusal of a file over its cap.
var ErrTooLarge = errors.New("file is over the size limit")

// ReadCapped reads a file of at most limit bytes, refusing a larger one
// without reading it.
func ReadCapped(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Size() > limit {
		return nil, fmt.Errorf("%w: %d bytes, limit %d", ErrTooLarge, info.Size(), limit)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%w: limit %d", ErrTooLarge, limit)
	}
	return data, nil
}
