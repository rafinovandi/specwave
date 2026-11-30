package transcript

import (
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// TestIdleParksAndResumes: a tail with no new bytes and no events for
// DefaultIdle (10 min) is parked (file closed, nothing emitted, the peak
// stays shown), and the agent's next event re-arms it where it stopped.
func TestIdleParksAndResumes(t *testing.T) {
	r := newRig(t)
	path := r.agentPath("a1")
	r.spawn("a1", path)
	appendFile(t, path, lineOf(testLine{ID: "a", In: 10})+`{"id":"half`)
	r.poll(0)
	if evs := r.take(); len(evs) != 1 || peakOf(t, evs[0]) != 10 {
		t.Fatalf("first reading: %s", describe(evs))
	}
	for elapsed := time.Duration(0); elapsed < DefaultIdle-time.Minute; elapsed += time.Minute {
		r.poll(time.Minute)
	}
	if st := r.tl.Stats(); st.Parked != 0 {
		t.Fatalf("parked before the idle timeout: %+v", st)
	}
	r.poll(time.Minute) // 10 min without bytes or events
	tl := r.tl.tails[key{testSession, "a1"}]
	if st := r.tl.Stats(); st.Parked != 1 || st.Tails != 1 || tl.f != nil || tl.partial != nil {
		t.Fatalf("not parked after %v idle: %+v", DefaultIdle, st)
	}
	if evs := r.take(); len(evs) != 0 {
		t.Fatalf("parking emitted %s; want nothing (the peak stays shown)", describe(evs))
	}
	// While parked the file is not read at all.
	appendFile(t, path, `","in":5}`+"\n"+lineOf(testLine{ID: "b", In: 40}))
	r.poll(time.Hour)
	if evs := r.take(); len(evs) != 0 {
		t.Fatalf("parked tail read the file: %s", describe(evs))
	}
	// Any event for the agent re-arms it; the unfinished line is read whole.
	r.observe(event.KindToolPre, "a1", map[string]any{"tool": "Bash"})
	r.poll(DefaultPoll)
	evs := r.take()
	if len(evs) != 1 || peakOf(t, evs[0]) != 40 {
		t.Fatalf("after re-arm: %s", describe(evs))
	}
	if st := r.tl.Stats(); st.Parked != 0 || st.SkippedLines != 0 {
		t.Fatalf("after re-arm: %+v (the cut line must parse once whole)", st)
	}
}

// TestActivityKeepsTailOpen: events for the agent reset the idle clock even
// when its file does not grow, and the tailer's own usage.tokens does not.
func TestActivityKeepsTailOpen(t *testing.T) {
	r := newRig(t)
	path := r.agentPath("a1")
	r.spawn("a1", path)
	appendFile(t, path, lineOf(testLine{ID: "a", In: 10}))
	r.poll(0)
	for range 4 {
		r.observe(event.KindApprovalRequest, "a1", nil)
		r.poll(5 * time.Minute)
	}
	if st := r.tl.Stats(); st.Parked != 0 {
		t.Fatalf("parked although the agent was active: %+v", st)
	}
	for range 3 {
		r.observe(event.KindUsageTokens, "a1", nil)
		r.poll(5 * time.Minute)
	}
	if st := r.tl.Stats(); st.Parked != 1 {
		t.Fatalf("usage.tokens counted as activity: %+v", st)
	}
}

// TestParkedTailStops: agent.stop on a parked tail reads the rest, emits
// the final peak, and releases it; session.end does the same for every
// parked tail of the session.
func TestParkedTailStops(t *testing.T) {
	r := newRig(t)
	p1, p2 := r.agentPath("a1"), r.agentPath("a2")
	r.spawn("a1", p1)
	r.spawn("a2", p2) // never written: a parked missing file
	appendFile(t, p1, lineOf(testLine{ID: "a", In: 10}))
	r.poll(0)
	r.take()
	r.poll(DefaultIdle)
	if st := r.tl.Stats(); st.Parked != 2 {
		t.Fatalf("parked %d, want 2", st.Parked)
	}
	appendFile(t, p1, lineOf(testLine{ID: "b", In: 20}))
	r.observe(event.KindAgentStop, "a1", nil)
	r.poll(DefaultPoll)
	r.poll(DefaultLinger)
	evs := r.take()
	if len(evs) != 1 || peakOf(t, evs[0]) != 20 {
		t.Fatalf("final peak of a parked tail: %s", describe(evs))
	}
	r.observe(event.KindSessionEnd, event.MainAgentID, nil)
	r.poll(DefaultPoll)
	r.poll(DefaultLinger)
	evs = r.take()
	if len(evs) != 1 || evs[0].Agent.ID != "a2" || *decodeUsage(t, evs[0]).Reason != ReasonMissing {
		t.Fatalf("session.end on a parked missing file: %s", describe(evs))
	}
	if st := r.tl.Stats(); st.Tails != 0 || st.Parked != 0 {
		t.Fatalf("not released: %+v", st)
	}
}

// TestParkedCap: beyond maxParked the least recently active parked tail is
// forgotten; parked tails do not count toward MaxTails.
func TestParkedCap(t *testing.T) {
	old := maxParked
	maxParked = 2
	t.Cleanup(func() { maxParked = old })
	r := newRig(t)
	for _, id := range []string{"a1", "a2", "a3"} {
		r.spawn(id, r.agentPath(id))
		r.poll(time.Minute)
	}
	r.poll(DefaultIdle) // a1, a2, a3 idle: a1 (least recently active) is forgotten
	st := r.tl.Stats()
	if st.Tails != 2 || st.Parked != 2 || r.tl.tails[key{testSession, "a1"}] != nil {
		t.Fatalf("stats %+v; want a2 and a3 parked, a1 forgotten", st)
	}
	r.spawn("a4", r.agentPath("a4"))
	r.poll(0)
	if r.tl.tails[key{testSession, "a4"}] == nil {
		t.Fatal("a new tail was refused while only parked tails exist")
	}
}

// TestParkedCapEvictsLaterKeyDuringPoll (QA stage 5, F1): parking a tail
// beyond maxParked forgets the least recently active parked tail while poll
// is still walking its sorted key list. When the forgotten tail sorts after
// the one being parked, poll must skip it, not step a nil tail.
func TestParkedCapEvictsLaterKeyDuringPoll(t *testing.T) {
	old := maxParked
	maxParked = 1
	t.Cleanup(func() { maxParked = old })
	r := newRig(t)
	r.spawn("z1", r.agentPath("z1")) // older activity, parked first
	r.poll(0)
	r.poll(DefaultIdle)
	if st := r.tl.Stats(); st.Parked != 1 {
		t.Fatalf("setup: %+v; want z1 parked", st)
	}
	r.spawn("a1", r.agentPath("a1")) // sorts before z1
	r.poll(time.Second)
	r.now = r.now.Add(DefaultIdle)
	func() {
		defer func() {
			if p := recover(); p != nil {
				t.Fatalf("poll panicked when the parked cap forgot a tail later in the key order: %v", p)
			}
		}()
		r.tl.poll() // a1 parked; the cap forgets z1 (older) mid-iteration
	}()
	if st := r.tl.Stats(); st.Tails != 1 || st.Parked != 1 ||
		r.tl.tails[key{testSession, "z1"}] != nil || r.tl.tails[key{testSession, "a1"}] == nil {
		t.Fatalf("after the cap: %+v; want a1 parked, z1 (least recently active) forgotten", st)
	}
	if evs := r.take(); len(evs) != 0 {
		t.Fatalf("parking emitted events:%s", describe(evs))
	}
}
