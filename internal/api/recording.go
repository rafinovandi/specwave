package api

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"time"

	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/hub"
	"github.com/santekno/specwave/internal/project"
	"github.com/santekno/specwave/internal/store"
)

// span locates one valid line of the recording file: its offset and its
// length without the line end. 16 bytes per event, so a 100k-event recording
// costs 1.6 MB however large its payloads are (NFR-02).
type span struct {
	off int64
	n   int32  // line length; canonicalBit set when the line is its own frame data
	crc uint32 // CRC-32C of the line at the scan
}

const canonicalBit = 1 << 30

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

// fallbackSlots bounds the streams that decode and encode at once: a file
// that is not canonical (or was changed after the scan) costs garbage per
// event, so ten clients must not all pay it together (NFR-02).
var fallbackSlots = make(chan struct{}, 2)

// canonicalPrefix is how every canonical encoding starts; the id follows.
var canonicalPrefix = []byte(`{"v":0,"id":"`)

// Recording is a recorded session served by replay mode (FR-72, ADR-058).
// It holds the file's offset index, the fold of the recording, and the
// identity of the session; never the events or their frames. The stream
// re-reads, decodes, and encodes each indexed line per request, the way the
// store streams recovery (NFR-02: RSS < 150 MB at 100k events and 10 SSE
// clients, whatever the size of the payloads).
type Recording struct {
	src   io.ReaderAt
	size  int64
	lines []span // valid lines in file order: canonical id, encodable as one message

	state          project.State // the fold of every valid line
	sessionID      string
	harness        string
	harnessVersion string
	firstTS, last  time.Time
}

// Len is the number of events the recording sends.
func (r *Recording) Len() int { return len(r.lines) }

// ScanRecording reads src (size bytes of one event per line) once and builds
// the Recording. A line that does not decode with event.Decode, has an
// unsupported schema version, has a non-canonical id or an encoding that is
// not one line (it could not be sent as a stream message), or is longer than
// store.MaxLineBytes is skipped and counted; unknown kinds are kept, which
// the reducers treat as notes (NFR-07). src must stay readable for as long
// as the Recording is served; the caller closes it afterwards.
func ScanRecording(src io.ReaderAt, size int64) (rec *Recording, skipped int, err error) {
	rec = &Recording{src: src, size: size, state: project.New()}
	r := bufio.NewReaderSize(io.NewSectionReader(src, 0, size), 64<<10)
	var pos int64
	for {
		start := pos
		line, tooLong, consumed, rerr := readRawLine(r)
		pos += int64(consumed)
		if len(line) > 0 || tooLong {
			if tooLong {
				skipped++
			} else if e, f, ok := sendable(line); !ok {
				skipped++
			} else {
				sp := span{off: start, n: int32(len(line)), crc: crc32.Checksum(line, castagnoli)}
				if bytes.Equal(frameData(f.Data), line) && bytes.HasPrefix(line, canonicalPrefix) {
					sp.n |= canonicalBit
				}
				rec.lines = append(rec.lines, sp)
				if len(rec.lines) == 1 {
					rec.sessionID, rec.harness, rec.harnessVersion, rec.firstTS = e.SessionID, e.Harness, e.HarnessVersion, e.TS
				}
				rec.last = e.TS
				rec.state = project.Apply(rec.state, e)
			}
		}
		if rerr != nil {
			if !errors.Is(rerr, io.EOF) {
				return nil, 0, rerr
			}
			return rec, skipped, nil
		}
	}
}

// sendable decodes line and encodes it as the crew message replay sends; ok
// is false for a line replay skips.
func sendable(line []byte) (e event.Event, f hub.Frame, ok bool) {
	e, err := event.Decode(line)
	if err != nil {
		return event.Event{}, hub.Frame{}, false
	}
	f, err = hub.Encode(e)
	if err != nil {
		return event.Event{}, hub.Frame{}, false // not a canonical id, or not one line
	}
	return e, f, true
}

// readRawLine returns the next line without its line end ("\n" or "\r\n") and
// the number of bytes the line took in the file, line end included. A line
// over store.MaxLineBytes is drained and reported as tooLong. At the end of
// the file it returns the last, unterminated line (if any) with io.EOF.
func readRawLine(r *bufio.Reader) (line []byte, tooLong bool, consumed int, err error) {
	for {
		chunk, rerr := r.ReadSlice('\n')
		consumed += len(chunk)
		if !tooLong {
			if len(line)+len(chunk) > store.MaxLineBytes+2 {
				tooLong, line = true, nil
			} else {
				line = append(line, chunk...)
			}
		}
		if errors.Is(rerr, bufio.ErrBufferFull) {
			continue
		}
		if !tooLong {
			if n := len(line); n > 0 && line[n-1] == '\n' {
				line = line[:n-1]
			}
			if n := len(line); n > 0 && line[n-1] == '\r' {
				line = line[:n-1]
			}
			if len(line) > store.MaxLineBytes {
				tooLong, line = true, nil
			}
		}
		return line, tooLong, consumed, rerr
	}
}

// frameData is the event JSON inside a crew frame.
func frameData(f []byte) []byte {
	const head = len("id: ") + 26 + len("\nevent: crew\ndata: ")
	if len(f) < head+2 {
		return nil
	}
	return f[head : len(f)-2]
}

// eachFrame calls fn with every event of the recording as a crew message, in
// file order, read from the file again. A line that is canonical and still has
// the CRC it had at the scan (store logs, exports, and goldens are) is framed
// from its own bytes in one reused buffer, without decoding; any other line
// is decoded and encoded again, so a line changed on disk is still judged by
// its content, and a line that no longer decodes is skipped. Frame.Data is
// valid until fn returns. fn returns false to stop.
func (r *Recording) eachFrame(fn func(hub.Frame) bool) error {
	br := bufio.NewReaderSize(io.NewSectionReader(r.src, 0, r.size), 64<<10)
	var pos int64
	var buf, out []byte
	for _, s := range r.lines {
		sp := s
		canonical := sp.n&canonicalBit != 0
		sp.n &^= canonicalBit
		if sp.off < pos {
			return fmt.Errorf("recording: index out of order at offset %d", sp.off)
		}
		if _, err := br.Discard(int(sp.off - pos)); err != nil {
			return err
		}
		if cap(buf) < int(sp.n) {
			buf = make([]byte, sp.n)
		}
		buf = buf[:sp.n]
		if _, err := io.ReadFull(br, buf); err != nil {
			return err
		}
		pos = sp.off + int64(sp.n)
		if canonical && crc32.Checksum(buf, castagnoli) == sp.crc {
			// Unchanged since the scan and already canonical: the frame is
			// the line itself, built without decoding (no garbage per event).
			id := buf[len(canonicalPrefix) : len(canonicalPrefix)+26]
			out = append(out[:0], "id: "...)
			out = append(out, id...)
			out = append(out, "\nevent: crew\ndata: "...)
			out = append(out, buf...)
			out = append(out, "\n\n"...)
			if !fn(hub.Frame{Data: out}) {
				return nil
			}
			continue
		}
		fallbackSlots <- struct{}{}
		_, f, ok := sendable(buf)
		<-fallbackSlots
		if !ok {
			continue
		}
		if !fn(f) {
			return nil
		}
	}
	return nil
}
