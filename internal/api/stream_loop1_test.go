package api

import (
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// Spec: State snapshot, scenario "Unknown session" (TRD §7.2: 404 for an
// unknown id), and Resync instead of an unsafe replay, scenario "Unknown
// id". A session id the store refuses is not recorded: a variant of a
// recorded id differing only in letter case (store.ErrCaseConflict) and a
// reserved device name (store.ErrInvalidSessionID). /v1/state answers 404,
// a stream with Last-Event-ID gets resync unknown_id, and one without it
// goes live (stage 5 finding Q1, gate probe
// TestQAGateProbeCaseVariantSession_FR83).
func TestUnrecordedSessionIDs_FR83(t *testing.T) {
	for _, id := range []string{"S1", "CON"} {
		t.Run(id, func(t *testing.T) {
			env := newLiveEnv(t, liveOpt{})
			env.emit(ev("s1", event.KindSessionStart, ""))

			res := env.get("/v1/state?session="+id, auth())
			body, _ := io.ReadAll(res.Body)
			if res.StatusCode != 404 || string(body) != `{"error":"not found"}` {
				t.Errorf("/v1/state?session=%s = %d %s, want 404 not found", id, res.StatusCode, body)
			}

			c := env.stream("/v1/stream?session="+id, lastID(event.NewID()))
			m, ok := c.next(5 * time.Second)
			if !ok || m.event != "resync" || m.data != `{"reason":"unknown_id"}` || m.id != "" {
				t.Errorf("stream with Last-Event-ID: first message %+v (open %v), want resync unknown_id", m, ok)
			}
			if !c.ended(5 * time.Second) {
				t.Error("stream with Last-Event-ID not closed after resync")
			}

			// Without Last-Event-ID nothing is recorded to replay: live.
			waitFor(t, "resync stream gone", func() bool { return env.hub.Viewers() == 0 })
			live := env.stream("/v1/stream?session="+id, auth())
			waitFor(t, "viewer", func() bool { return env.hub.Viewers() == 1 })
			e := ev(id, event.KindToolPre, "") // published by an in-memory pipeline
			env.hub.Publish(e, nil)
			if got := live.crewIDs(1); got[0] != e.ID {
				t.Errorf("live stream sent %q, want %q", got[0], e.ID)
			}
		})
	}
}

// unloggedStore publishes, after the stream subscribed and before its
// replay reads the log, a logged event, one published without being logged
// (the pipeline after a recovered store.Append panic), and another logged
// event, in id order.
type unloggedStore struct {
	sessionStore
	env  *liveEnv
	once sync.Once
	ids  []string // logged, unlogged, logged
}

func (u *unloggedStore) Has(session, id string) (bool, error) {
	u.once.Do(func() {
		x1 := ev("s1", event.KindToolPre, "")
		un := ev("s1", event.KindNote, "")
		x2 := ev("s1", event.KindToolPost, "")
		u.ids = []string{x1.ID, un.ID, x2.ID}
		u.env.emit(x1)
		u.env.hub.Publish(un, nil)
		u.env.emit(x2)
	})
	return u.sessionStore.Has(session, id)
}

// Spec: Resume from Last-Event-ID, "no event missing or repeated" (FR-83).
// A buffered frame that is not in the log does not end the duplicate skip:
// the replayed event published after it is not sent twice (stage 5 finding
// Q5).
func TestResumeSkipsReplayedAfterUnloggedFrame_FR83(t *testing.T) {
	var us *unloggedStore
	env := newLiveEnv(t, liveOpt{wrap: func(s sessionStore) sessionStore {
		us = &unloggedStore{sessionStore: s}
		return us
	}})
	us.env = env
	start := ev("s1", event.KindSessionStart, "")
	env.emit(start)

	c := env.stream("/v1/stream?session=s1", lastID(start.ID))
	got := c.crewIDs(3)
	x1, un, x2 := us.ids[0], us.ids[1], us.ids[2]
	// Replay sends the logged two; the unlogged one follows from the buffer.
	if want := []string{x1, x2, un}; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("received\n %q\nwant\n %q", got, want)
	}
	next := ev("s1", event.KindToolPre, "")
	env.emit(next)
	if got := c.crewIDs(1); got[0] != next.ID {
		t.Fatalf("after the replay the stream sent %q, want %q (x2 = %q repeated?)", got[0], next.ID, x2)
	}
}
