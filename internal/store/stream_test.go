package store

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// logOf encodes evs as a log, one line each.
func logOf(t *testing.T, evs ...event.Event) []byte {
	t.Helper()
	var data []byte
	for _, e := range evs {
		b, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		data = append(append(data, b...), '\n')
	}
	return data
}

func TestOpenSessionFuncStreams(t *testing.T) {
	g := idGen()
	evs := []event.Event{mkEvent(t, g, "s1", 0), mkEvent(t, g, "s1", 1), mkEvent(t, g, "s1", 2)}
	st, _ := openStore(t, Options{Dir: seedLog(t, "s1", logOf(t, evs...))})
	var got []string
	sess, rec, err := st.OpenSessionFunc("s1", func(e event.Event) error {
		got = append(got, e.ID)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, ids(evs)) {
		t.Errorf("streamed %v, want %v", got, ids(evs))
	}
	if rec.Events != nil || rec.Recovered != 3 || rec.LastID != evs[2].ID {
		t.Errorf("Recovery %+v; want no Events, Recovered 3", rec)
	}
	after, err := sess.ReadAfter(evs[0].ID)
	if err != nil || !reflect.DeepEqual(ids(after), ids(evs[1:])) {
		t.Errorf("index after streaming: %v, %v", ids(after), err)
	}
	if m := sess.Meta(); m.Events != 3 {
		t.Errorf("meta %+v", m)
	}
	if err := sess.Close(); err != nil {
		t.Fatal(err)
	}
	// A nil callback is allowed.
	sess, rec, err = st.OpenSessionFunc("s1", nil)
	if err != nil || rec.Recovered != 3 {
		t.Fatalf("nil fn: %+v, %v", rec, err)
	}
	_ = sess.Close()
}

func TestOpenSessionFuncStop(t *testing.T) {
	for _, n := range []int{1, 4} {
		t.Run(map[int]string{1: "sequential", 4: "parallel"}[n], func(t *testing.T) {
			setDecoders(t, n)
			g := idGen()
			var evs []event.Event
			for i := 0; i < 5000; i++ {
				evs = append(evs, mkEvent(t, g, "s1", i))
			}
			data := append(logOf(t, evs...), []byte(`{"torn`)...)
			dir := seedLog(t, "s1", data)
			st, _ := openStore(t, Options{Dir: dir})
			boom := errors.New("projector full")
			seen := 0
			sess, _, err := st.OpenSessionFunc("s1", func(event.Event) error {
				seen++
				if seen == 1500 {
					return boom
				}
				return nil
			})
			if !errors.Is(err, boom) || sess != nil {
				t.Fatalf("OpenSessionFunc = %v, %v; want nil, the callback's error", sess, err)
			}
			if seen != 1500 {
				t.Errorf("callback ran %d times after the stop, want 1500", seen)
			}
			if st.Degraded() {
				t.Error("a callback error must not degrade the store")
			}
			// Nothing was repaired, and the id is free again.
			if got := readFileSize(t, logPath(st, "s1")); got != int64(len(data)) {
				t.Errorf("log changed after a stopped recovery: %d bytes, want %d", got, len(data))
			}
			again, rec := mustOpenSession(t, st, "s1")
			if len(rec.Events) != 5000 || rec.TornBytes == 0 {
				t.Errorf("reopen: %d events, torn %d", len(rec.Events), rec.TornBytes)
			}
			_ = again.Close()
		})
	}
}

// TestParallelMatchesSequential checks that parallel decoding returns the
// same events, order, offsets and skip counts as the sequential path,
// across batch boundaries and with bad and long lines mixed in.
func TestParallelMatchesSequential(t *testing.T) {
	g := idGen()
	var lines []string
	for i := 0; i < 3*batchLines+17; i++ {
		e := mkEvent(t, g, "s1", i)
		if i%97 == 0 {
			e.Payload = json.RawMessage(`"` + strings.Repeat("p", batchBytes/3) + `"`) // fills batches by bytes
		}
		b, _ := json.Marshal(e)
		lines = append(lines, string(b))
		switch i % 211 {
		case 5:
			lines = append(lines, "{broken")
		case 7:
			lines = append(lines, strings.Replace(string(b), `"v":0`, `"v":2`, 1))
		case 9:
			lines = append(lines, `"`+strings.Repeat("x", MaxLineBytes)+`"`)
		}
	}
	data := strings.Join(lines, "\n") + "\npartial"

	type out struct {
		ids  []string
		ends []int64
		sk   Skipped
		res  scanResult
	}
	run := func(n int) out {
		setDecoders(t, n)
		var o out
		sk, res, err := readEvents(strings.NewReader(data), 10, "s1", func(e event.Event, end int64) error {
			o.ids = append(o.ids, e.ID)
			o.ends = append(o.ends, end)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		o.sk, o.res = sk, res
		return o
	}
	seq, par := run(1), run(6)
	if !reflect.DeepEqual(seq, par) {
		t.Fatalf("parallel differs from sequential:\nseq %d events %+v %+v\npar %d events %+v %+v",
			len(seq.ids), seq.sk, seq.res, len(par.ids), par.sk, par.res)
	}
	if len(seq.ids) != 3*batchLines+17 || seq.sk.Total() == 0 || seq.sk.TooLong == 0 {
		t.Errorf("fixture not exercised: %d events, skipped %+v", len(seq.ids), seq.sk)
	}
	if want := int64(10 + len(data) - len("partial")); seq.res.complete != want {
		t.Errorf("complete %d, want %d", seq.res.complete, want)
	}
}

func TestParallelReadError(t *testing.T) {
	setDecoders(t, 3)
	if _, _, err := readEvents(errReader{}, 0, "s1", func(event.Event, int64) error { return nil }); err == nil {
		t.Fatal("want the read error")
	}
}

func TestInternerBounded(t *testing.T) {
	in := make(interner)
	for i := 0; i < maxInterned+100; i++ {
		in.str(strings.Repeat("a", 1) + itoa(i))
	}
	if len(in) != maxInterned {
		t.Errorf("interned %d, want at most %d", len(in), maxInterned)
	}
	a := in.str("0")
	if got := in.str(string([]byte("0"))); got != a {
		t.Error("an interned value must be returned again")
	}
	if in.str("") != "" {
		t.Error("empty string")
	}
}

func TestFlushDelay(t *testing.T) {
	ms := time.Millisecond
	tests := []struct {
		interval, est, want time.Duration
	}{
		{100 * ms, 0, 100*ms - initialFsyncEstimate - fsyncMargin},
		{100 * ms, 6 * ms, 100*ms - 6*ms - fsyncMargin},
		{100 * ms, 80 * ms, 50 * ms}, // never less than half the interval
		{7 * ms, 0, 3500 * time.Microsecond},
	}
	for _, tt := range tests {
		if got := flushDelayFor(tt.interval, tt.est); got != tt.want {
			t.Errorf("flushDelayFor(%v, %v) = %v, want %v", tt.interval, tt.est, got, tt.want)
		}
	}

	sess := &Session{st: &Store{opts: Options{FlushInterval: 100 * ms}}}
	steps := []struct{ observe, want time.Duration }{
		{6 * ms, 6 * ms},        // first measurement taken as is
		{10 * ms, 10 * ms},      // a slower flush raises it at once
		{2 * ms, 8 * ms},        // a faster one lowers it by 1/4 of the gap
		{time.Second, 100 * ms}, // clamped to the interval
		{100 * ms, 100 * ms},    // equal keeps it
		{60 * ms, 90 * ms},      // (100-60)/4 = 10
		{90 * ms, 90 * ms},
	}
	for i, s := range steps {
		sess.observeFlush(s.observe)
		if sess.fsyncEst != s.want {
			t.Errorf("step %d: observe %v → estimate %v, want %v", i, s.observe, sess.fsyncEst, s.want)
		}
	}
}

func readFileSize(t *testing.T, path string) int64 {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return int64(len(b))
}

func setDecoders(t *testing.T, n int) {
	t.Helper()
	old := decoders
	decoders = func() int { return n }
	t.Cleanup(func() { decoders = old })
}
