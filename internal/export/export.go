package export

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strconv"

	"github.com/santekno/specwave/internal/event"
)

// DataMarker is the text the export template holds, exactly once, where
// the data block's JSON goes: inside
// <script type="application/json" id="specwave-export">…</script>.
// web/export.html carries the same literal.
const DataMarker = "__SPECWAVE_EXPORT_DATA__"

// WarnBytes is the HTML size past which the CLI warns that the export is
// large (design.md: plain JSON, no compression).
const WarnBytes = 20 << 20

// ErrTemplate is returned for a template without exactly one DataMarker.
var ErrTemplate = errors.New("export: template must hold the data marker exactly once")

// Options configures a Writer.
type Options struct {
	// IncludeContent keeps prompts, tool input and output, message bodies,
	// and note text, in their masked form (FR-71). It is the per-export
	// opt-in (--include-content, content=1); configuration never sets it.
	IncludeContent bool
}

// Writer streams one export: the HTML page and, when an events writer is
// given, the events.jsonl beside it. Add the session's events in log
// order, then Close. The output depends only on the template, the events,
// and the options, so the same input gives the same bytes (task 3.3).
// A Writer is not safe for concurrent use.
type Writer struct {
	html   io.Writer
	events io.Writer // nil: no events.jsonl
	suffix []byte
	opts   Options
	n      int
	size   int64
	err    error
	buf    []byte
}

// NewWriter writes the template up to the data block and returns the
// Writer. tmpl must hold DataMarker exactly once (ErrTemplate). events may
// be nil, as for the HTTP download, which returns the page only.
func NewWriter(html, events io.Writer, tmpl []byte, opts Options) (*Writer, error) {
	if bytes.Count(tmpl, []byte(DataMarker)) != 1 {
		return nil, ErrTemplate
	}
	i := bytes.Index(tmpl, []byte(DataMarker))
	w := &Writer{html: html, events: events, suffix: tmpl[i+len(DataMarker):], opts: opts}
	w.write(tmpl[:i])
	w.write([]byte(`{"v":0,"content":` + strconv.FormatBool(opts.IncludeContent) + `,"events":[`))
	return w, w.err
}

// Add writes one event to both outputs, sanitized by Event and re-encoded
// with MarshalJSON (the canonical form the TypeScript reducer reads).
func (w *Writer) Add(e event.Event) error {
	if w.err != nil {
		return w.err
	}
	line, err := Event(e, w.opts.IncludeContent).MarshalJSON()
	if err != nil {
		return fmt.Errorf("export: encode event %s: %w", e.ID, err)
	}
	if w.events != nil {
		if _, err := w.events.Write(append(line, '\n')); err != nil {
			w.err = fmt.Errorf("export: write events: %w", err)
			return w.err
		}
	}
	w.buf = w.buf[:0]
	if w.n > 0 {
		w.buf = append(w.buf, ',')
	}
	w.buf = appendScriptSafe(w.buf, line)
	w.write(w.buf)
	w.n++
	return w.err
}

// Close finishes the HTML page. It does not close the underlying writers.
func (w *Writer) Close() error {
	if w.err != nil {
		return w.err
	}
	w.write([]byte(`]}`))
	w.write(w.suffix)
	return w.err
}

// Count is the number of events added.
func (w *Writer) Count() int { return w.n }

// Size is the number of HTML bytes written so far.
func (w *Writer) Size() int64 { return w.size }

func (w *Writer) write(b []byte) {
	if w.err != nil {
		return
	}
	n, err := w.html.Write(b)
	w.size += int64(n)
	if err != nil {
		w.err = fmt.Errorf("export: write html: %w", err)
	}
}

// appendScriptSafe appends JSON with every '<', '>', '&', U+2028 and
// U+2029 written as a \u escape. Outside strings JSON has none of these
// bytes, so the result is the same JSON value, and the data block can never
// hold "</script", "<!--" or "<script" whatever an event says.
func appendScriptSafe(dst, src []byte) []byte {
	const hexDigits = "0123456789abcdef"
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch {
		case c == '<' || c == '>' || c == '&':
			dst = append(dst, '\\', 'u', '0', '0', hexDigits[c>>4], hexDigits[c&0xf])
		case c == 0xe2 && i+2 < len(src) && src[i+1] == 0x80 && (src[i+2] == 0xa8 || src[i+2] == 0xa9):
			dst = append(dst, '\\', 'u', '2', '0', '2', hexDigits[src[i+2]&0xf])
			i += 2
		default:
			dst = append(dst, c)
		}
	}
	return dst
}
