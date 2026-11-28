package store

import (
	"bufio"
	"errors"
	"io"
	"sync"

	"github.com/santekno/specwave/internal/event"
)

// MaxLineBytes caps one log line, newline excluded: the 1 MiB hook body
// limit (SEC-04) plus a 1 MiB margin for the JSON escaping a normalized event
// may add. Append refuses a longer event (ErrEventTooLarge), and readers skip
// a longer line before event.Decode sees it, so a hostile or corrupt log
// cannot make replay hold an unbounded line in memory.
const MaxLineBytes = 1<<20 + 1<<20

// readBufSize is the read buffer for scanning a log: large sequential reads
// keep the syscall count low (a 100k-event log is ~1300 reads at 1 KiB per
// event). Lines longer than the buffer are assembled in a separate slice, up
// to MaxLineBytes.
const readBufSize = 1 << 20

// readers pools the scan buffers, so a replay or a resume read does not
// allocate a fresh megabyte each time.
var readers = sync.Pool{New: func() any { return bufio.NewReaderSize(nil, readBufSize) }}

// scanResult summarises one pass over a log.
type scanResult struct {
	complete int64 // offset just past the last '\n' seen
	tooLong  int   // complete lines skipped for exceeding the cap
}

// scanLines reads r sequentially, r starting at file offset base, and calls
// fn with each complete line (without its '\n') and the file offset just
// past it. The line slice is valid only during the call. Lines longer than
// max are skipped and counted. Bytes after the last '\n' are a torn line:
// they are not passed to fn, and the caller sees them as size - complete.
// An error from fn stops the scan and is returned.
func scanLines(r io.Reader, base int64, max int, fn func(line []byte, end int64) error) (scanResult, error) {
	br := readers.Get().(*bufio.Reader)
	br.Reset(r)
	defer func() {
		br.Reset(nil)
		readers.Put(br)
	}()
	res := scanResult{complete: base}
	pos := base
	var long []byte // assembled line when it spans buffer fills
	skipping := false
	for {
		chunk, err := br.ReadSlice('\n')
		pos += int64(len(chunk))
		switch {
		case err == nil: // chunk ends with '\n'
			line := chunk[:len(chunk)-1]
			if long != nil {
				if len(long)+len(line) > max {
					skipping = true
				} else {
					line = append(long, line...)
				}
			} else if len(line) > max {
				skipping = true
			}
			if skipping {
				res.tooLong++
			} else if ferr := fn(line, pos); ferr != nil {
				return res, ferr
			}
			long, skipping = nil, false
			res.complete = pos
		case errors.Is(err, bufio.ErrBufferFull):
			if !skipping {
				if len(long)+len(chunk) > max {
					skipping, long = true, nil
				} else {
					if long == nil {
						long = make([]byte, 0, 2*len(chunk))
					}
					long = append(long, chunk...)
				}
			}
		case errors.Is(err, io.EOF):
			return res, nil
		default:
			return res, err
		}
	}
}

// lineFault says why a complete line was not returned as an event.
type lineFault int

const (
	faultNone        lineFault = iota
	faultCorrupt               // not a JSON event object
	faultUnsupported           // valid JSON with a v this reader does not know
	faultForeign               // not written by this store for this session
)

// decodeLine decodes one log line for session id. A line from another
// session, or one without a canonical id, was not written by this store's
// Append, which refuses both, so it is skipped like a corrupt line.
func decodeLine(line []byte, sessionID string) (event.Event, lineFault) {
	e, err := event.Decode(line)
	switch {
	case errors.Is(err, event.ErrUnsupportedVersion):
		return event.Event{}, faultUnsupported
	case err != nil:
		return event.Event{}, faultCorrupt
	case e.SessionID != sessionID || !event.ValidID(e.ID):
		return event.Event{}, faultForeign
	}
	return e, faultNone
}

// Skipped counts complete log lines that a read did not return, by reason.
// None of them is fatal; each is left in the file as it is.
type Skipped struct {
	TooLong     int // longer than MaxLineBytes
	Corrupt     int // not a JSON event object (including blank lines)
	Unsupported int // a schema version other than event.SchemaVersion
	Foreign     int // another session's event, or an id that is not a canonical ULID
}

// Total is the number of skipped lines.
func (s Skipped) Total() int { return s.TooLong + s.Corrupt + s.Unsupported + s.Foreign }

func (s *Skipped) add(f lineFault) {
	switch f {
	case faultCorrupt:
		s.Corrupt++
	case faultUnsupported:
		s.Unsupported++
	case faultForeign:
		s.Foreign++
	}
}

// maxInterned bounds the strings one read interns, so a hostile log with a
// distinct agent id per line cannot grow the table without limit.
const maxInterned = 4096

// interner shares the copies of identifier strings that repeat on almost
// every line (harness, versions, agent ids and types, kinds), so a caller
// that keeps many events holds each value once instead of once per event.
type interner map[string]string

func (in interner) str(s string) string {
	if s == "" {
		return ""
	}
	if v, ok := in[s]; ok {
		return v
	}
	if len(in) < maxInterned {
		in[s] = s
	}
	return s
}

func (in interner) event(e *event.Event, sessionID string) {
	e.SessionID = sessionID // equal by decodeLine; share the session's copy
	e.Harness = in.str(e.Harness)
	e.HarnessVersion = in.str(e.HarnessVersion)
	e.ChangeID = in.str(e.ChangeID)
	e.Kind = event.Kind(in.str(string(e.Kind)))
	e.Agent.ID = in.str(e.Agent.ID)
	e.Agent.Type = in.str(e.Agent.Type)
	e.Agent.ParentID = in.str(e.Agent.ParentID)
	e.Agent.ParentSource = in.str(e.Agent.ParentSource)
	e.Agent.Model = in.str(e.Agent.Model)
}

// readEvents scans r (starting at base) and calls fn, in log order and on
// the calling goroutine, with each of the session's events and its end
// offset. An error from fn stops the read. Decoding runs on up to
// maxDecoders goroutines (see readEventsParallel).
func readEvents(r io.Reader, base int64, sessionID string, fn func(e event.Event, end int64) error) (Skipped, scanResult, error) {
	if n := decoders(); n > 1 {
		return readEventsParallel(r, base, sessionID, n, fn)
	}
	var sk Skipped
	in := make(interner)
	res, err := scanLines(r, base, MaxLineBytes, func(line []byte, end int64) error {
		e, fault := decodeLine(line, sessionID)
		if fault != faultNone {
			sk.add(fault)
			return nil
		}
		in.event(&e, sessionID)
		return fn(e, end)
	})
	sk.TooLong = res.tooLong
	return sk, res, err
}
