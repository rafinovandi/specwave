package event

import (
	"bytes"
	"errors"
	"io"
	"sort"
	"sync"
	"testing"
	"time"
)

// fixedClock returns a clock that always reads t.
func fixedClock(t time.Time) func() time.Time { return func() time.Time { return t } }

// stepClock returns successive times from ts, repeating the last one.
func stepClock(ts ...time.Time) func() time.Time {
	var mu sync.Mutex
	i := 0
	return func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		t := ts[i]
		if i < len(ts)-1 {
			i++
		}
		return t
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("no entropy") }

var t0 = time.Date(2026, 11, 28, 3, 14, 15, 926_000_000, time.UTC)

func assertStrictlyIncreasing(t *testing.T, ids []string) {
	t.Helper()
	for i := 1; i < len(ids); i++ {
		if ids[i] <= ids[i-1] {
			t.Fatalf("id %d (%s) does not sort after id %d (%s)", i, ids[i], i-1, ids[i-1])
		}
	}
}

// TestSameMillisecondOrdering is the "Same-millisecond events" scenario:
// 1,000 ids in one millisecond sort in generation order with no duplicates.
func TestSameMillisecondOrdering(t *testing.T) {
	g := NewGenerator(fixedClock(t0), nil)
	ids := make([]string, 1000)
	for i := range ids {
		ids[i] = g.New()
	}
	sorted := append([]string(nil), ids...)
	sort.Strings(sorted)
	seen := map[string]bool{}
	for i := range ids {
		if sorted[i] != ids[i] {
			t.Fatalf("sorted[%d] = %s, generated %s", i, sorted[i], ids[i])
		}
		if seen[ids[i]] {
			t.Fatalf("duplicate id %s", ids[i])
		}
		seen[ids[i]] = true
		if ts, ok := IDTime(ids[i]); !ok || !ts.Equal(t0) {
			t.Fatalf("IDTime(%s) = %v, %v; want %v", ids[i], ts, ok, t0)
		}
	}
}

// TestMillionUniqueSorted covers task 2.2: 1M ids from the real clock are
// unique and already in string sort order.
func TestMillionUniqueSorted(t *testing.T) {
	n := 1_000_000
	if testing.Short() {
		n = 50_000
	}
	g := NewGenerator(nil, nil)
	ids := make([]string, n)
	for i := range ids {
		ids[i] = g.New()
	}
	if !sort.StringsAreSorted(ids) {
		t.Fatal("ids are not in string sort order")
	}
	// Sorted and strictly increasing implies unique.
	assertStrictlyIncreasing(t, ids)
	for _, id := range ids[:10] {
		if !ValidID(id) {
			t.Fatalf("invalid id %q", id)
		}
	}
}

func TestGeneratorClockAndEntropy(t *testing.T) {
	later := t0.Add(5 * time.Millisecond)
	tests := []struct {
		name    string
		clock   func() time.Time
		entropy io.Reader
		n       int
		check   func(t *testing.T, ids []string)
	}{
		{
			name:  "new millisecond draws fresh randomness",
			clock: stepClock(t0, later),
			entropy: bytes.NewReader([]byte{
				0, 0, 0, 0, 0, 0, 0, 0, 0, 5,
				0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0x00,
			}),
			n: 2,
			check: func(t *testing.T, ids []string) {
				if want := encodeULID(uint64(t0.UnixMilli())<<16, 5); ids[0] != want {
					t.Errorf("first = %s, want %s", ids[0], want)
				}
				if want := encodeULID(uint64(later.UnixMilli())<<16|0xFFFF, 0xFFFFFFFFFFFFFF00); ids[1] != want {
					t.Errorf("second = %s, want %s", ids[1], want)
				}
			},
		},
		{
			name:    "same millisecond adds one",
			clock:   fixedClock(t0),
			entropy: bytes.NewReader([]byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 7}),
			n:       3,
			check: func(t *testing.T, ids []string) {
				for i, id := range ids {
					if want := encodeULID(uint64(t0.UnixMilli())<<16, uint64(7+i)); id != want {
						t.Errorf("id %d = %s, want %s", i, id, want)
					}
				}
			},
		},
		{
			name:  "clock going backwards keeps order",
			clock: stepClock(later, t0, t0.Add(-time.Hour)),
			n:     3,
			check: func(t *testing.T, ids []string) {
				assertStrictlyIncreasing(t, ids)
				for _, id := range ids {
					if ts, _ := IDTime(id); !ts.Equal(later) {
						t.Errorf("IDTime(%s) = %v, want %v", id, ts, later)
					}
				}
			},
		},
		{
			name:    "random overflow carries into the millisecond",
			clock:   fixedClock(t0),
			entropy: bytes.NewReader(bytes.Repeat([]byte{0xFF}, 10)),
			n:       2,
			check: func(t *testing.T, ids []string) {
				assertStrictlyIncreasing(t, ids)
				if want := encodeULID(uint64(t0.UnixMilli()+1)<<16, 0); ids[1] != want {
					t.Errorf("after overflow = %s, want %s", ids[1], want)
				}
			},
		},
		{
			name:    "low word overflow carries into the high random bits",
			clock:   fixedClock(t0),
			entropy: bytes.NewReader([]byte{0, 1, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF}),
			n:       2,
			check: func(t *testing.T, ids []string) {
				if want := encodeULID(uint64(t0.UnixMilli())<<16|2, 0); ids[1] != want {
					t.Errorf("got %s, want %s", ids[1], want)
				}
			},
		},
		{
			name:    "entropy failure on first id starts from zero",
			clock:   stepClock(t0, later),
			entropy: failingReader{},
			n:       3,
			check: func(t *testing.T, ids []string) {
				if want := encodeULID(uint64(t0.UnixMilli())<<16, 0); ids[0] != want {
					t.Errorf("first = %s, want %s", ids[0], want)
				}
				if want := encodeULID(uint64(later.UnixMilli())<<16, 1); ids[1] != want {
					t.Errorf("second = %s, want %s", ids[1], want)
				}
				assertStrictlyIncreasing(t, ids)
			},
		},
		{
			name:  "pre-1970 clock clamps to zero",
			clock: fixedClock(time.Unix(-10, 0)),
			n:     2,
			check: func(t *testing.T, ids []string) {
				if ids[0][:10] != "0000000000" {
					t.Errorf("time part = %s", ids[0][:10])
				}
				assertStrictlyIncreasing(t, ids)
			},
		},
		{
			name:  "far-future clock clamps to the 48-bit maximum",
			clock: fixedClock(time.UnixMilli(1 << 50)),
			n:     1,
			check: func(t *testing.T, ids []string) {
				if ids[0][:10] != "7ZZZZZZZZZ" {
					t.Errorf("time part = %s", ids[0][:10])
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := NewGenerator(tt.clock, tt.entropy)
			ids := make([]string, tt.n)
			for i := range ids {
				ids[i] = g.New()
			}
			for _, id := range ids {
				if !ValidID(id) {
					t.Errorf("invalid id %q", id)
				}
			}
			tt.check(t, ids)
		})
	}
}

func TestGeneratorConcurrent(t *testing.T) {
	g := NewGenerator(nil, nil)
	const workers, per = 8, 2000
	var mu sync.Mutex
	seen := make(map[string]bool, workers*per)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			local := make([]string, per)
			for i := range local {
				local[i] = g.New()
			}
			mu.Lock()
			defer mu.Unlock()
			for _, id := range local {
				if seen[id] {
					t.Errorf("duplicate id %s", id)
				}
				seen[id] = true
			}
		}()
	}
	wg.Wait()
	if len(seen) != workers*per {
		t.Errorf("got %d unique ids, want %d", len(seen), workers*per)
	}
}

func TestNewID(t *testing.T) {
	a, b := NewID(), NewID()
	if !ValidID(a) || !ValidID(b) || b <= a {
		t.Errorf("NewID() = %s then %s", a, b)
	}
	if ts, ok := IDTime(b); !ok || time.Since(ts) > time.Minute || time.Until(ts) > time.Minute {
		t.Errorf("IDTime(NewID()) = %v, %v", ts, ok)
	}
}

func TestEncodeULID(t *testing.T) {
	tests := []struct {
		name   string
		hi, lo uint64
		want   string
	}{
		{"zero", 0, 0, "00000000000000000000000000"},
		{"max", ^uint64(0), ^uint64(0), "7ZZZZZZZZZZZZZZZZZZZZZZZZZ"},
		{"one", 0, 1, "00000000000000000000000001"},
		{"bit 64", 1, 0, "0000000000000G000000000000"},
		// ulid/javascript README example: ulid(1469918176385) starts 01ARYZ6S41.
		{"spec time part", uint64(1469918176385) << 16, 0, "01ARYZ6S410000000000000000"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := encodeULID(tt.hi, tt.lo); got != tt.want {
				t.Errorf("encodeULID(%#x, %#x) = %s, want %s", tt.hi, tt.lo, got, tt.want)
			}
		})
	}
}

func TestValidID(t *testing.T) {
	tests := []struct {
		id   string
		want bool
	}{
		{"01ARZ3NDEKTSV4RRFFQ69G5FAV", true},
		{"01JDK3W8Q2M7X4T9B6N5R0C1ZA", true},
		{"7ZZZZZZZZZZZZZZZZZZZZZZZZZ", true},
		{"00000000000000000000000000", true},
		{"", false},
		{"01ARZ3NDEKTSV4RRFFQ69G5FA", false},   // 25 chars
		{"01ARZ3NDEKTSV4RRFFQ69G5FAVV", false}, // 27 chars
		{"81ARZ3NDEKTSV4RRFFQ69G5FAV", false},  // overflows 128 bits
		{"01arz3ndektsv4rrffq69g5fav", false},  // lower case is not canonical
		{"01ARZ3NDEKTSV4RRFFQ69G5FAI", false},  // I is not in the alphabet
		{"01ARZ3NDEKTSV4RRFFQ69G5FAL", false},
		{"01ARZ3NDEKTSV4RRFFQ69G5FAO", false},
		{"01ARZ3NDEKTSV4RRFFQ69G5FAU", false},
		{"01ARZ3NDEKTSV4RRFFQ69G5FA-", false},
	}
	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			if got := ValidID(tt.id); got != tt.want {
				t.Errorf("ValidID(%q) = %v, want %v", tt.id, got, tt.want)
			}
		})
	}
}

func TestIDTime(t *testing.T) {
	ts, ok := IDTime("01ARYZ6S41TSV4RRFFQ69G5FAV")
	if !ok || ts.UnixMilli() != 1469918176385 || ts.Location() != time.UTC {
		t.Errorf("IDTime = %v, %v", ts, ok)
	}
	if _, ok := IDTime("nope"); ok {
		t.Error("IDTime(invalid) ok = true")
	}
}

// TestFloor (loop round 2, item 7): after Floor(last id of a log), new ids
// sort after it even when the clock is behind the log.
func TestFloor(t *testing.T) {
	past, logTime := t0.Add(-time.Hour), t0
	last := NewGenerator(fixedClock(logTime), nil).New()

	t.Run("clock behind the log", func(t *testing.T) {
		g := NewGenerator(fixedClock(past), nil)
		if err := g.Floor(last); err != nil {
			t.Fatal(err)
		}
		ids := []string{last, g.New(), g.New()}
		assertStrictlyIncreasing(t, ids)
		if ts, _ := IDTime(ids[1]); !ts.Equal(logTime) {
			t.Errorf("IDTime = %v, want the floor's time %v", ts, logTime)
		}
	})
	t.Run("clock ahead of the log", func(t *testing.T) {
		later := logTime.Add(time.Minute)
		g := NewGenerator(fixedClock(later), nil)
		if err := g.Floor(last); err != nil {
			t.Fatal(err)
		}
		id := g.New()
		if id <= last {
			t.Errorf("%s does not sort after %s", id, last)
		}
		if ts, _ := IDTime(id); !ts.Equal(later) {
			t.Errorf("IDTime = %v, want %v", ts, later)
		}
	})
	t.Run("lower floor is ignored", func(t *testing.T) {
		g := NewGenerator(fixedClock(logTime), nil)
		issued := g.New()
		for _, low := range []string{"00000000000000000000000000", NewGenerator(fixedClock(past), nil).New(), issued} {
			if err := g.Floor(low); err != nil {
				t.Fatal(err)
			}
		}
		if next := g.New(); next <= issued {
			t.Errorf("%s does not sort after %s", next, issued)
		}
	})
	t.Run("same millisecond, higher random part", func(t *testing.T) {
		g := NewGenerator(fixedClock(logTime), bytes.NewReader(make([]byte, 10)))
		first := g.New() // random part 0
		high := first[:10] + "ZZZZZZZZZZZZZZZY"
		if err := g.Floor(high); err != nil {
			t.Fatal(err)
		}
		if next := g.New(); next != first[:10]+"ZZZZZZZZZZZZZZZZ" {
			t.Errorf("next = %s", next)
		}
	})
	t.Run("same millisecond and high random, lower low word", func(t *testing.T) {
		g := NewGenerator(fixedClock(logTime), bytes.NewReader([]byte{0, 1, 0, 0, 0, 0, 0, 0, 0, 9}))
		first := g.New() // hi=1, lo=9
		lower := encodeULID(uint64(logTime.UnixMilli())<<16|1, 3)
		higher := encodeULID(uint64(logTime.UnixMilli())<<16|1, 20)
		if err := g.Floor(lower); err != nil {
			t.Fatal(err)
		}
		if next := g.New(); next != encodeULID(uint64(logTime.UnixMilli())<<16|1, 10) {
			t.Errorf("lower floor moved the generator: %s after %s", next, first)
		}
		if err := g.Floor(higher); err != nil {
			t.Fatal(err)
		}
		if next := g.New(); next != encodeULID(uint64(logTime.UnixMilli())<<16|1, 21) {
			t.Errorf("higher floor not applied: %s", next)
		}
	})
	t.Run("invalid id", func(t *testing.T) {
		g := NewGenerator(nil, nil)
		for _, bad := range []string{"", "nope", "81ARZ3NDEKTSV4RRFFQ69G5FAV", "01arz3ndektsv4rrffq69g5fav"} {
			if err := g.Floor(bad); err == nil {
				t.Errorf("Floor(%q): want error", bad)
			}
		}
	})
	t.Run("parse inverts encode", func(t *testing.T) {
		for _, v := range [][2]uint64{{0, 0}, {^uint64(0), ^uint64(0)}, {0x0123456789ABCDEF, 0xFEDCBA9876543210}} {
			ms, hi, lo, ok := parseULID(encodeULID(v[0], v[1]))
			if !ok || ms<<16|uint64(hi) != v[0] || lo != v[1] {
				t.Errorf("parseULID(encodeULID(%#x, %#x)) = %#x %#x %#x %v", v[0], v[1], ms, hi, lo, ok)
			}
		}
	})
	t.Run("process-wide FloorID", func(t *testing.T) {
		// Only slightly ahead: the generator is shared with TestNewID, which
		// expects ids near the wall clock.
		future := NewGenerator(fixedClock(time.Now().Add(10*time.Millisecond)), nil).New()
		if err := FloorID(future); err != nil {
			t.Fatal(err)
		}
		if id := NewID(); id <= future {
			t.Errorf("NewID() = %s, want after %s", id, future)
		}
		if err := FloorID("bad"); err == nil {
			t.Error("FloorID(bad): want error")
		}
	})
}

const maxULID = "7ZZZZZZZZZZZZZZZZZZZZZZZZZ"

// TestGeneratorSaturates (loop round 3, item 1): at the maximum ULID the
// generator stays there instead of wrapping to a lower id.
func TestGeneratorSaturates(t *testing.T) {
	endOfTime := fixedClock(time.UnixMilli(maxMs))
	t.Run("floor at the maximum", func(t *testing.T) {
		g := NewGenerator(endOfTime, nil)
		if err := g.Floor(maxULID); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 3; i++ {
			if id := g.New(); id != maxULID {
				t.Fatalf("New() = %s, want the saturated %s", id, maxULID)
			}
		}
	})
	t.Run("increment into the maximum", func(t *testing.T) {
		g := NewGenerator(endOfTime, nil)
		almost := maxULID[:IDLen-1] + "Y"
		if err := g.Floor(almost); err != nil {
			t.Fatal(err)
		}
		ids := []string{almost, g.New(), g.New(), g.New()}
		if ids[1] != maxULID || ids[2] != maxULID || ids[3] != maxULID {
			t.Errorf("ids = %v", ids)
		}
		if !sort.StringsAreSorted(ids) {
			t.Errorf("ids sort lower after saturation: %v", ids)
		}
	})
	t.Run("random overflow at the last millisecond", func(t *testing.T) {
		g := NewGenerator(endOfTime, bytes.NewReader(bytes.Repeat([]byte{0xFF}, 10)))
		first := g.New()
		if first != maxULID {
			t.Fatalf("first = %s", first)
		}
		if next := g.New(); next != maxULID {
			t.Errorf("next = %s, want %s", next, maxULID)
		}
	})
}

// TestFloorRejectsFarFuture (loop round 3, item 1): a floor more than
// MaxFloorAhead past the clock is refused and the current floor is kept.
func TestFloorRejectsFarFuture(t *testing.T) {
	g := NewGenerator(fixedClock(t0), nil)
	issued := g.New()
	edge := encodeULID(uint64(t0.Add(MaxFloorAhead).UnixMilli())<<16, 0)
	for _, far := range []string{
		maxULID,
		encodeULID(uint64(t0.Add(MaxFloorAhead).UnixMilli()+1)<<16, 0),
	} {
		err := g.Floor(far)
		if !errors.Is(err, ErrFloorAhead) {
			t.Errorf("Floor(%s) = %v, want ErrFloorAhead", far, err)
		}
	}
	next := g.New()
	if next <= issued {
		t.Errorf("%s does not sort after %s", next, issued)
	}
	if ts, _ := IDTime(next); !ts.Equal(t0) {
		t.Errorf("rejected floor moved the generator: IDTime = %v, want %v", ts, t0)
	}
	// Exactly MaxFloorAhead ahead is still accepted.
	if err := g.Floor(edge); err != nil {
		t.Fatalf("Floor(edge) = %v", err)
	}
	if id := g.New(); id <= edge {
		t.Errorf("%s does not sort after %s", id, edge)
	}
}
