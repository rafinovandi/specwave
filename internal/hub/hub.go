package hub

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/santekno/specwave/internal/event"
)

// DefaultBuffer is the per-client frame buffer (ARCHITECTURE §6).
const DefaultBuffer = 256

// ErrClosed is returned by Subscribe and SubscribeCurrent after Close.
var ErrClosed = errors.New("hub: closed")

// Options configures New.
type Options struct {
	// Buffer is the number of frames a client may fall behind before it is
	// evicted. Zero or less means DefaultBuffer.
	Buffer int
}

// CloseReason says why a client's frame channel was closed.
type CloseReason int

const (
	// Open: the channel has not been closed.
	Open CloseReason = iota
	// Unsubscribed: the client called Close.
	Unsubscribed
	// Evicted: the client's buffer was full when a frame arrived.
	Evicted
	// SessionChanged: the client followed the current session and another
	// session became current.
	SessionChanged
	// Closed: the hub was closed (server shutdown).
	Closed
)

func (r CloseReason) String() string {
	switch r {
	case Open:
		return "open"
	case Unsubscribed:
		return "unsubscribed"
	case Evicted:
		return "evicted"
	case SessionChanged:
		return "session-changed"
	case Closed:
		return "closed"
	}
	return "CloseReason(" + strconv.Itoa(int(r)) + ")"
}

// Frame is one encoded SSE message. Data is shared by every client that
// receives the frame and must not be modified.
type Frame struct {
	ID   string // the event id
	Data []byte // the whole message, ending in a blank line
}

// Stats counts what the hub has done since New.
type Stats struct {
	Published uint64 // events handed to Publish that had at least one client
	Evicted   uint64 // clients removed because their buffer was full
	Rejected  uint64 // events Publish could not encode (never sent)
}

// Hub is the SSE fan-out. The zero value is not usable; call New.
type Hub struct {
	buffer int

	mu       sync.Mutex
	sessions map[string]map[*Client]struct{} // bound session → clients
	current  string
	viewers  int
	changed  chan struct{} // closed and replaced at each viewer change
	closed   bool

	published, evicted, rejected atomic.Uint64
}

// New returns an empty hub.
func New(opts Options) *Hub {
	b := opts.Buffer
	if b <= 0 {
		b = DefaultBuffer
	}
	return &Hub{
		buffer:   b,
		sessions: map[string]map[*Client]struct{}{},
		changed:  make(chan struct{}),
	}
}

// Client is one subscriber. Its methods are safe for concurrent use.
type Client struct {
	h       *Hub
	session string
	follow  bool
	ch      chan Frame
	reason  CloseReason // set under h.mu before ch is closed
}

// Session returns the session the client is bound to; "" when it follows
// the current session and none is known yet.
func (c *Client) Session() string { return c.session }

// Frames returns the client's frame channel. It is closed when the client
// is evicted, unsubscribed, switched away from, or the hub closes; Reason
// then says which.
func (c *Client) Frames() <-chan Frame { return c.ch }

// Reason returns why Frames was closed, or Open while it is not.
func (c *Client) Reason() CloseReason {
	c.h.mu.Lock()
	defer c.h.mu.Unlock()
	return c.reason
}

// Close unsubscribes the client. It is idempotent and safe after eviction.
func (c *Client) Close() {
	c.h.mu.Lock()
	defer c.h.mu.Unlock()
	c.h.drop(c, Unsubscribed)
}

// Subscribe registers a client bound to session.
func (h *Hub) Subscribe(session string) (*Client, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, ErrClosed
	}
	return h.add(session, false), nil
}

// SubscribeCurrent registers a client that follows the current session.
// When no session is current yet, fallback (the newest recorded session,
// or "") becomes current, so the hub and the caller agree on it. The client
// is bound to the session that is current at this moment: read it with
// Session, which is where a resume must replay from.
func (h *Hub) SubscribeCurrent(fallback string) (*Client, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, ErrClosed
	}
	if h.current == "" {
		h.current = fallback
	}
	return h.add(h.current, true), nil
}

// Seed makes session current when no session is current yet; otherwise,
// and after Close, it does nothing. serve seeds the newest recorded session
// (store.List order) before it accepts requests, so after a restart the
// current session is that one until a session.start arrives, whichever
// session sends the first event (ARCHITECTURE §8). The rule that the first
// session published becomes current then applies only when nothing is
// recorded. An empty session does nothing.
func (h *Hub) Seed(session string) {
	if session == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || h.current != "" {
		return
	}
	h.switchTo(session)
}

// add registers a client; h.mu is held.
func (h *Hub) add(session string, follow bool) *Client {
	c := &Client{h: h, session: session, follow: follow, ch: make(chan Frame, h.buffer)}
	set := h.sessions[session]
	if set == nil {
		set = map[*Client]struct{}{}
		h.sessions[session] = set
	}
	set[c] = struct{}{}
	h.viewers++
	h.notify()
	return c
}

// drop removes c and closes its channel with reason; h.mu is held. It does
// nothing for a client already removed.
func (h *Hub) drop(c *Client, reason CloseReason) {
	set := h.sessions[c.session]
	if _, ok := set[c]; !ok {
		return
	}
	delete(set, c)
	if len(set) == 0 {
		delete(h.sessions, c.session)
	}
	c.reason = reason
	close(c.ch)
	h.viewers--
	h.notify()
}

// notify wakes every ViewerState waiter; h.mu is held.
func (h *Hub) notify() {
	close(h.changed)
	h.changed = make(chan struct{})
}

// Current returns the current session id, or "" before any is known.
func (h *Hub) Current() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.current
}

// Viewers returns the number of subscribed clients, over all sessions.
func (h *Hub) Viewers() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.viewers
}

// ViewerState returns the number of subscribed clients and a channel that
// is closed at the next change of that number (FR-60, FR-61 seam). Taking
// both in one call means no change can fall between them.
func (h *Hub) ViewerState() (int, <-chan struct{}) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.viewers, h.changed
}

// Stats returns the hub's counters.
func (h *Hub) Stats() Stats {
	return Stats{Published: h.published.Load(), Evicted: h.evicted.Load(), Rejected: h.rejected.Load()}
}

// Close closes every client with Closed. Later Subscribe calls fail and
// Publish does nothing. It is idempotent.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	h.closed = true
	for _, set := range h.sessions {
		for c := range set {
			h.drop(c, Closed)
		}
	}
}

// Publish hands e to every client of its session. It never blocks: a
// client whose buffer is full is evicted instead. A session.start for
// another session makes that session current (see the package doc).
//
// data is e's canonical JSON encoding as the pipeline already holds it (the
// log line without its newline, event.Event.MarshalJSON), so the event is
// not encoded twice; nil makes the hub encode e itself. The hub never
// modifies data. Events without a session id, or whose id or data cannot
// form one SSE message, are not sent.
//
// The method set matches the ingest pipeline's Publisher, so a *Hub is
// passed to it as is.
func (h *Hub) Publish(e event.Event, data []byte) {
	if e.SessionID == "" {
		h.rejected.Add(1)
		return
	}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	if h.current == "" || (e.Kind == event.KindSessionStart && e.SessionID != h.current) {
		h.switchTo(e.SessionID)
	}
	listening := len(h.sessions[e.SessionID]) > 0
	h.mu.Unlock()
	if !listening {
		return
	}

	// Encode outside the lock, once for every client. A client that
	// subscribes meanwhile also gets the frame; its replay holds the same
	// event (it is already in the log) and /v1/stream drops the copy.
	var f Frame
	var err error
	if data == nil {
		f, err = Encode(e)
	} else {
		f, err = frame(e.ID, data)
	}
	if err != nil {
		h.rejected.Add(1)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.sessions[e.SessionID] {
		select {
		case c.ch <- f:
		default:
			h.drop(c, Evicted)
			h.evicted.Add(1)
		}
	}
	h.published.Add(1)
}

// switchTo makes id current and closes the clients that followed another
// session; h.mu is held.
func (h *Hub) switchTo(id string) {
	h.current = id
	for session, set := range h.sessions {
		if session == id {
			continue
		}
		for c := range set {
			if c.follow {
				h.drop(c, SessionChanged)
			}
		}
	}
}

// Ping is the keep-alive comment /v1/stream sends every 15 s.
var Ping = []byte(": ping\n\n")

// Resync reasons, the "reason" member of a resync message's data.
const (
	ResyncBehind    = "behind"     // more than the replay limit to catch up
	ResyncUnknownID = "unknown_id" // Last-Event-ID is not in the session's log
	ResyncSession   = "session"    // the followed current session changed
)

// Resync returns the resync message for reason, one of the Resync*
// constants. It has no id line, so the client's Last-Event-ID is kept.
func Resync(reason string) []byte {
	return []byte("event: resync\ndata: {\"reason\":" + strconv.Quote(reason) + "}\n\n")
}

// Encode returns e as a crew SSE message. It refuses an event whose id is
// not a canonical ULID or whose encoding is not one line, because either
// would let event content end the message or forge an id.
func Encode(e event.Event) (Frame, error) {
	if !event.ValidID(e.ID) {
		return Frame{}, fmt.Errorf("hub: event id %q is not canonical", e.ID)
	}
	data, err := e.MarshalJSON()
	if err != nil {
		return Frame{}, fmt.Errorf("hub: encode %s: %w", e.ID, err)
	}
	return frame(e.ID, data)
}

// frame builds the crew message for id and its encoded event data.
func frame(id string, data []byte) (Frame, error) {
	if !event.ValidID(id) {
		return Frame{}, fmt.Errorf("hub: event id %q is not canonical", id)
	}
	if len(data) == 0 || bytes.ContainsAny(data, "\r\n") {
		return Frame{}, fmt.Errorf("hub: encoding of %s is empty or spans lines", id)
	}
	b := make([]byte, 0, len(data)+len(id)+len("id: \nevent: crew\ndata: \n\n"))
	b = append(b, "id: "...)
	b = append(b, id...)
	b = append(b, "\nevent: crew\ndata: "...)
	b = append(b, data...)
	b = append(b, "\n\n"...)
	return Frame{ID: id, Data: b}, nil
}
