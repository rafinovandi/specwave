package store

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/event"
)

// TestHas_FR83 checks the resume-point lookup /v1/stream uses before it
// replays: an id in the log is found, an unknown or malformed one is not,
// for an open, a closed, and a missing session.
func TestHas_FR83(t *testing.T) {
	st, _ := openStore(t, Options{})
	g := idGen()
	open, _ := mustOpenSession(t, st, "open")
	closed, _ := mustOpenSession(t, st, "closed")
	var openIDs, closedIDs []string
	for i := range 3 {
		e := mkEvent(t, g, "open", i)
		mustAppend(t, open, e)
		openIDs = append(openIDs, e.ID)
		c := mkEvent(t, g, "closed", i)
		mustAppend(t, closed, c)
		closedIDs = append(closedIDs, c.ID)
	}
	if err := closed.Close(); err != nil {
		t.Fatal(err)
	}
	unknown := g.New()

	tests := []struct {
		name    string
		session string
		id      string
		want    bool
		wantErr error
	}{
		{"open first", "open", openIDs[0], true, nil},
		{"open last", "open", openIDs[2], true, nil},
		{"open unknown", "open", unknown, false, nil},
		{"open other session's id", "open", closedIDs[1], false, nil},
		{"open empty id", "open", "", false, nil},
		{"open malformed id", "open", "not-an-id", false, nil},
		{"closed first", "closed", closedIDs[0], true, nil},
		{"closed last", "closed", closedIDs[2], true, nil},
		{"closed unknown", "closed", unknown, false, nil},
		{"closed malformed id", "closed", strings.ToLower(closedIDs[0]), false, nil},
		{"missing session", "nope", unknown, false, ErrNotFound},
		{"invalid session", "../x", unknown, false, ErrInvalidSessionID},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := st.Has(tt.session, tt.id)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Has(%q, %q) error = %v, want %v", tt.session, tt.id, err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("Has(%q, %q) = %v, want %v", tt.session, tt.id, got, tt.want)
			}
		})
	}
}

// TestHasDegradedSessionReadsDisk checks that a degraded open session is
// answered from its log on disk, like ReadAfterFunc.
func TestHasDegradedSessionReadsDisk(t *testing.T) {
	st, _ := openStore(t, Options{})
	g := idGen()
	sess, _ := mustOpenSession(t, st, "s1")
	e := mkEvent(t, g, "s1", 0)
	mustAppend(t, sess, e)
	sess.fail("write", errors.New("disk on fire"))
	got, err := st.Has("s1", e.ID)
	if err != nil || !got {
		t.Fatalf("Has on degraded session = %v, %v; want true, nil", got, err)
	}
}

// TestHasClosedSessionWithoutLog checks a session directory with no log.
func TestHasClosedSessionWithoutLog(t *testing.T) {
	st, _ := openStore(t, Options{})
	sess, _ := mustOpenSession(t, st, "empty")
	if err := sess.Close(); err != nil {
		t.Fatal(err)
	}
	// The open created events.jsonl; an empty log holds no id.
	got, err := st.Has("empty", idGen().New())
	if err != nil || got {
		t.Fatalf("Has on empty log = %v, %v; want false, nil", got, err)
	}
}

// TestHasAfterSessionClosed checks the index path refuses a closed handle.
func TestHasAfterSessionClosed(t *testing.T) {
	st, _ := openStore(t, Options{})
	sess, _ := mustOpenSession(t, st, "s1")
	if err := sess.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := sess.has(idGen().New()); !errors.Is(err, ErrClosed) {
		t.Fatalf("has on closed session: %v, want ErrClosed", err)
	}
}

func withChange(e event.Event, change string) event.Event {
	e.ChangeID = change
	return e
}

// TestMetaChangeIDs checks that meta.json lists the log's distinct change
// ids in first-seen order, skips empty and invalid ones, is rebuilt from
// the log on reopen, and reaches List (TRD §7.2 /v1/sessions).
func TestMetaChangeIDs(t *testing.T) {
	st, _ := openStore(t, Options{})
	g := idGen()
	sess, _ := mustOpenSession(t, st, "s1")
	mustAppend(t, sess,
		mkEvent(t, g, "s1", 0),
		withChange(mkEvent(t, g, "s1", 1), "add-b"),
		withChange(mkEvent(t, g, "s1", 2), "add-b"),
		withChange(mkEvent(t, g, "s1", 3), "add-a"),
		withChange(mkEvent(t, g, "s1", 4), "add-b"),
	)
	// A change id that fails ValidIdent can only arrive through a log line
	// (Append's callers validate); observe must still leave it out.
	m := sess.Meta()
	m.observeChange("../etc")
	m.observeChange("")
	want := []string{"add-b", "add-a"}
	if !reflect.DeepEqual(m.ChangeIDs, want) {
		t.Fatalf("ChangeIDs = %q, want %q", m.ChangeIDs, want)
	}
	if got := sess.Meta().ChangeIDs; !reflect.DeepEqual(got, want) {
		t.Fatalf("Session.Meta ChangeIDs = %q, want %q", got, want)
	}
	if err := sess.Close(); err != nil {
		t.Fatal(err)
	}
	if got := st.mustMeta(t, "s1").ChangeIDs; !reflect.DeepEqual(got, want) {
		t.Fatalf("meta.json ChangeIDs = %q, want %q", got, want)
	}
	list, err := st.List()
	if err != nil || len(list) != 1 || !reflect.DeepEqual(list[0].ChangeIDs, want) {
		t.Fatalf("List = %+v, %v", list, err)
	}

	// Reopen rebuilds the cache from the log.
	sess, _ = mustOpenSession(t, st, "s1")
	if got := sess.Meta().ChangeIDs; !reflect.DeepEqual(got, want) {
		t.Fatalf("recovered ChangeIDs = %q, want %q", got, want)
	}
}

// TestMetaChangeIDsCap checks the MaxMetaChanges bound.
func TestMetaChangeIDsCap(t *testing.T) {
	var m Meta
	for i := range MaxMetaChanges + 10 {
		m.observeChange(fmt.Sprintf("c%d", i))
	}
	if len(m.ChangeIDs) != MaxMetaChanges {
		t.Fatalf("len(ChangeIDs) = %d, want %d", len(m.ChangeIDs), MaxMetaChanges)
	}
	if m.ChangeIDs[MaxMetaChanges-1] != fmt.Sprintf("c%d", MaxMetaChanges-1) {
		t.Fatalf("last kept = %q", m.ChangeIDs[MaxMetaChanges-1])
	}
}

// TestMetaCopyIsIndependent checks that a Meta handed out does not share
// the backing array later appends write to.
func TestMetaCopyIsIndependent(t *testing.T) {
	st, _ := openStore(t, Options{})
	g := idGen()
	sess, _ := mustOpenSession(t, st, "s1")
	mustAppend(t, sess, withChange(mkEvent(t, g, "s1", 0), "a"))
	m := sess.Meta()
	m.ChangeIDs[0] = "mutated"
	if got := sess.Meta().ChangeIDs[0]; got != "a" {
		t.Fatalf("Session.Meta shares memory: %q", got)
	}
	var zero Meta
	if zero.clone().ChangeIDs != nil {
		t.Fatal("clone of nil ChangeIDs is not nil")
	}
}
