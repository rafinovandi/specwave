package event

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"
)

// IDLen is the length of an event id: a ULID in Crockford base32.
const IDLen = 26

// crockford is the ULID alphabet: Crockford base32, upper case, no I L O U.
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

const maxMs = 1<<48 - 1

// Generator makes ULIDs (48-bit Unix milliseconds + 80 random bits, ulid/spec)
// that are strictly increasing as strings for the life of the generator:
//
//   - a new millisecond draws fresh randomness;
//   - the same millisecond, or a clock that went backwards, reuses the last
//     millisecond and adds one to the random part;
//   - if the random part would overflow, the millisecond advances by one;
//   - at the maximum ULID (7ZZZZZZZZZZZZZZZZZZZZZZZZZ) it saturates: New
//     keeps returning that id, equal to the previous one but never lower.
//
// New never fails: if the entropy source errors, the generator increments as
// for the same millisecond. A Generator is safe for concurrent use.
type Generator struct {
	mu      sync.Mutex
	now     func() time.Time
	entropy io.Reader

	started bool
	ms      uint64 // 48 bits
	hi      uint16 // top 16 bits of the random part
	lo      uint64 // low 64 bits of the random part
}

// NewGenerator returns a Generator reading time from now and randomness from
// entropy. A nil now means time.Now; a nil entropy means crypto/rand.Reader.
// Tests inject a fixed clock to get deterministic, ordered ids.
func NewGenerator(now func() time.Time, entropy io.Reader) *Generator {
	if now == nil {
		now = time.Now
	}
	if entropy == nil {
		entropy = rand.Reader
	}
	return &Generator{now: now, entropy: entropy}
}

// New returns the next id.
func (g *Generator) New() string {
	g.mu.Lock()
	defer g.mu.Unlock()

	ms := clampMs(g.now().UnixMilli())
	if !g.started || ms > g.ms {
		if g.fresh() {
			g.started = true
			g.ms = ms
			return g.encode()
		}
		if !g.started {
			// No entropy on the very first id: start from zero randomness.
			g.started = true
			g.ms, g.hi, g.lo = ms, 0, 0
			return g.encode()
		}
		g.ms = ms
	}
	g.increment()
	return g.encode()
}

// fresh draws 80 random bits. It reports false, leaving state unchanged, if
// the entropy source fails.
func (g *Generator) fresh() bool {
	var b [10]byte
	if _, err := io.ReadFull(g.entropy, b[:]); err != nil {
		return false
	}
	g.hi = uint16(b[0])<<8 | uint16(b[1])
	g.lo = 0
	for _, c := range b[2:] {
		g.lo = g.lo<<8 | uint64(c)
	}
	return true
}

// increment adds one to the random part, carrying into the millisecond on
// overflow so ids stay strictly increasing.
func (g *Generator) increment() {
	if g.ms == maxMs && g.hi == ^uint16(0) && g.lo == ^uint64(0) {
		return // saturated at the maximum ULID; never wrap below it
	}
	g.lo++
	if g.lo != 0 {
		return
	}
	g.hi++
	if g.hi != 0 {
		return
	}
	if g.ms < maxMs {
		g.ms++
	}
}

// MaxFloorAhead is how far past the generator's clock a Floor id may lie.
const MaxFloorAhead = 24 * time.Hour

// ErrFloorAhead is matched (errors.Is) by the error Floor returns for an id
// more than MaxFloorAhead ahead of the generator's clock.
var ErrFloorAhead = errors.New("event: floor id too far ahead of the clock")

// Floor makes every later id from g sort after id, typically the last id in
// an existing log, so a restarted process keeps the log in order even if the
// clock is now behind it. It never moves g backwards: a floor below the last
// id g issued is ignored. id must be a valid id (ValidID). An id whose time
// part is more than MaxFloorAhead ahead of g's clock (a corrupt or hostile
// log line) is refused with an error matching ErrFloorAhead and g keeps its
// current floor, so one bad line cannot pin every later id near the maximum.
func (g *Generator) Floor(id string) error {
	ms, hi, lo, ok := parseULID(id)
	if !ok {
		return fmt.Errorf("event: floor: %q is not a ULID", id)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if limit := clampMs(g.now().Add(MaxFloorAhead).UnixMilli()); ms > limit {
		return fmt.Errorf("%w: %s is more than %v ahead", ErrFloorAhead, id, MaxFloorAhead)
	}
	if !g.started || ms > g.ms || ms == g.ms && (hi > g.hi || hi == g.hi && lo > g.lo) {
		g.started = true
		g.ms, g.hi, g.lo = ms, hi, lo
	}
	return nil
}

// parseULID splits a valid id into its millisecond and random parts.
func parseULID(id string) (ms uint64, hi uint16, lo uint64, ok bool) {
	if !ValidID(id) {
		return 0, 0, 0, false
	}
	var h, l uint64 // 128-bit value h:l
	for i := 0; i < IDLen; i++ {
		v := uint64(crockfordValue(id[i]))
		h = h<<5 | l>>59
		l = l<<5 | v
	}
	return h >> 16, uint16(h), l, true
}

func (g *Generator) encode() string {
	return encodeULID(g.ms<<16|uint64(g.hi), g.lo)
}

// encodeULID writes the 128-bit value hi:lo as 26 Crockford base32 chars.
// The 130 bits of output carry two leading zero bits, so the first char is
// 0-7.
func encodeULID(hi, lo uint64) string {
	var out [IDLen]byte
	for i := range out {
		shift := uint(125 - 5*i)
		var v uint64
		if shift >= 64 {
			v = hi >> (shift - 64)
		} else {
			v = hi<<(64-shift) | lo>>shift
		}
		out[i] = crockford[v&31]
	}
	return string(out[:])
}

func clampMs(ms int64) uint64 {
	if ms < 0 {
		return 0
	}
	if ms > maxMs {
		return maxMs
	}
	return uint64(ms)
}

// ValidID reports whether s is a canonical ULID: 26 upper-case Crockford
// base32 characters whose first is 0-7.
func ValidID(s string) bool {
	if len(s) != IDLen || s[0] > '7' {
		return false
	}
	for i := 0; i < len(s); i++ {
		if crockfordValue(s[i]) < 0 {
			return false
		}
	}
	return true
}

// IDTime returns the millisecond timestamp encoded in a valid id.
func IDTime(id string) (time.Time, bool) {
	if !ValidID(id) {
		return time.Time{}, false
	}
	var ms int64
	for i := 0; i < 10; i++ { // first 10 chars = 50 bits, top 2 are zero
		ms = ms<<5 | int64(crockfordValue(id[i]))
	}
	return time.UnixMilli(ms).UTC(), true
}

func crockfordValue(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'A' && c <= 'Z':
		for i := 10; i < len(crockford); i++ {
			if crockford[i] == c {
				return i
			}
		}
	}
	return -1
}

var defaultGenerator = NewGenerator(nil, nil)

// NewID returns the next event id from the process-wide generator, which uses
// the wall clock and crypto/rand. Ids from one process sort in call order.
func NewID() string { return defaultGenerator.New() }

// FloorID applies Generator.Floor to the process-wide generator NewID uses.
// The store calls it with the last id of a recovered log.
func FloorID(id string) error { return defaultGenerator.Floor(id) }
