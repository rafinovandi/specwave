package store

import (
	"errors"
	"sync"
	"testing"
)

// TestConcurrentReadersAndWriter runs one writer per session (the pipeline
// model) against readers of the same sessions, for the race detector.
func TestConcurrentReadersAndWriter(t *testing.T) {
	st, err := Open(Options{Dir: t.TempDir() + "/store", FlushEvents: 16})
	if err != nil {
		t.Fatal(err)
	}
	const perSession = 300
	var wg sync.WaitGroup
	for _, id := range []string{"s1", "s2"} {
		sess, _ := mustOpenSession(t, st, id)
		wg.Add(2)
		go func() {
			defer wg.Done()
			g := idGen()
			for i := 0; i < perSession; i++ {
				if err := sess.Append(mkEvent(t, g, sess.ID(), i)); err != nil {
					t.Error(err)
					return
				}
			}
		}()
		go func() {
			defer wg.Done()
			last := ""
			for i := 0; i < 50; i++ {
				evs, err := st.ReadAfter(sess.ID(), last)
				if err != nil {
					t.Error(err)
					return
				}
				if len(evs) > 0 {
					if evs[0].ID <= last {
						t.Errorf("ReadAfter(%s) returned %s first", last, evs[0].ID)
					}
					last = evs[len(evs)-1].ID
				}
				if _, err := st.List(); err != nil {
					t.Error(err)
				}
				_ = sess.Meta()
			}
		}()
	}
	wg.Wait()
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"s1", "s2"} {
		evs, err := st.ReadAfter(id, "")
		if err != nil || len(evs) != perSession {
			t.Errorf("%s: %d events, %v", id, len(evs), err)
		}
	}
}

// TestConcurrentCaseVariants opens ids differing only in case at once:
// exactly one wins, the others get ErrCaseConflict or ErrSessionOpen.
func TestConcurrentCaseVariants(t *testing.T) {
	st, _ := openStore(t, Options{})
	variants := []string{"abc", "ABC", "Abc", "aBc", "abc"}
	var mu sync.Mutex
	opened := 0
	var wg sync.WaitGroup
	for _, id := range variants {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sess, _, err := st.OpenSession(id)
			switch {
			case err == nil:
				mu.Lock()
				opened++
				mu.Unlock()
				_ = sess
			case errors.Is(err, ErrCaseConflict), errors.Is(err, ErrSessionOpen):
			default:
				t.Errorf("%s: %v", id, err)
			}
		}()
	}
	wg.Wait()
	if opened != 1 {
		t.Fatalf("%d sessions opened, want 1", opened)
	}
	got, err := filepathGlob(st.SessionsDir())
	if err != nil || len(got) != 1 {
		t.Errorf("session dirs %v, %v", got, err)
	}
}
