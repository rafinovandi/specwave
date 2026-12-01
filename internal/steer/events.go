package steer

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// MinHashKey is the shortest hash key Recorder uses, in bytes; a shorter key
// counts as no key (no text_hash at all, never an unkeyed hash), as in the
// adapters (ARCHITECTURE §9).
const MinHashKey = 32

// RecorderOptions configures NewRecorder.
type RecorderOptions struct {
	// CaptureContent mirrors store.capture_content: when false, steer.queued
	// carries text_hash and text_len instead of text.
	CaptureContent bool
	// HashKey is the per-store HMAC-SHA-256 key for text_hash.
	HashKey []byte
	// Now is the clock for event times. Nil means time.Now.
	Now func() time.Time
	// NewID returns event ids. Nil means event.NewID.
	NewID func() string
}

// Recorder builds the steer.* events and the pause events agent.pause and
// agent.resume (ARCHITECTURE §5). Each event names
// the note's session, harness, and target agent; the payload holds
// note_id, and per kind text (queued), via (delivered, expired), and to
// (delivered in Relay mode, the agent whose hook carried it).
type Recorder struct {
	capture bool
	key     []byte
	now     func() time.Time
	newID   func() string
}

// NewRecorder returns a Recorder. It copies opts.HashKey.
func NewRecorder(opts RecorderOptions) Recorder {
	r := Recorder{capture: opts.CaptureContent, now: opts.Now, newID: opts.NewID}
	if len(opts.HashKey) >= MinHashKey {
		r.key = append([]byte(nil), opts.HashKey...)
	}
	if r.now == nil {
		r.now = time.Now
	}
	if r.newID == nil {
		r.newID = event.NewID
	}
	return r
}

// Queued is the steer.queued event of n.
func (r Recorder) Queued(n Note) event.Event {
	p := map[string]any{"note_id": n.ID}
	if r.capture {
		p["text"] = n.Text
	} else {
		if len(r.key) > 0 {
			m := hmac.New(sha256.New, r.key)
			m.Write([]byte(n.Text))
			p["text_hash"] = hex.EncodeToString(m.Sum(nil))
		}
		p["text_len"] = len(n.Text)
	}
	return r.build(event.KindSteerQueued, n, p)
}

// Delivered is the steer.delivered event of d.
func (r Recorder) Delivered(d Delivery) event.Event {
	p := map[string]any{"note_id": d.ID, "via": d.Via}
	if d.To != d.AgentID {
		p["to"] = d.To
	}
	return r.build(event.KindSteerDelivered, d.Note, p)
}

// Expired is the steer.expired event of n, expired by the hook named via
// (ViaAgentStop or ViaSessionEnd). An empty via, for a note found queued in
// the log of a reopened session (Queue.Recover), leaves via out: no hook
// expired it, and absent payload keys are omitted, never empty.
func (r Recorder) Expired(n Note, via string) event.Event {
	p := map[string]any{"note_id": n.ID}
	if via != "" {
		p["via"] = via
	}
	return r.build(event.KindSteerExpired, n, p)
}

// Withdrawn is the steer.withdrawn event of n.
func (r Recorder) Withdrawn(n Note) event.Event {
	return r.build(event.KindSteerWithdrawn, n, map[string]any{"note_id": n.ID})
}

// Paused is the agent.pause event of p, reason user (FR-6C).
func (r Recorder) Paused(p Pause) event.Event {
	return r.pauseEvent(event.KindAgentPause, p, ReasonUser)
}

// Resumed is the agent.resume event of p with reason ReasonUser or
// ReasonExpired (FR-6C).
func (r Recorder) Resumed(p Pause, reason string) event.Event {
	return r.pauseEvent(event.KindAgentResume, p, reason)
}

func (r Recorder) pauseEvent(k event.Kind, p Pause, reason string) event.Event {
	data, err := json.Marshal(map[string]string{"reason": reason})
	if err != nil { // a string map: cannot happen
		data = []byte(`{}`)
	}
	return r.event(k, p.SessionID, p.Harness, p.AgentID, data)
}

func (r Recorder) build(k event.Kind, n Note, p map[string]any) event.Event {
	data, err := json.Marshal(p)
	if err != nil { // only strings and ints: cannot happen
		data = []byte(`{"note_id":` + strconv.Quote(n.ID) + `}`)
	}
	return r.event(k, n.SessionID, n.Harness, n.AgentID, data)
}

func (r Recorder) event(k event.Kind, sessionID, harness, agentID string, data []byte) event.Event {
	return event.Event{
		V:         event.SchemaVersion,
		ID:        r.newID(),
		TS:        r.now().UTC().Truncate(time.Millisecond),
		Harness:   harness,
		SessionID: sessionID,
		Agent:     event.Agent{ID: agentID},
		Kind:      k,
		Payload:   data,
	}
}
