package store

import (
	"io"
	"runtime"
	"sync"

	"github.com/santekno/specwave/internal/event"
)

// Parallel decoding. event.Decode dominates replay time (each line is
// scanned several times by encoding/json), so readEvents spreads it over a
// few goroutines while keeping the log order the caller sees:
//
//	producer:  scanLines → fill batch → send to work, then to order
//	workers:   decode every line of a batch, then close batch.done
//	caller:    take batches from order, wait for done, call fn per event
//
// Memory is bounded by a byte budget, never by the log size: the producer
// waits before dispatching a batch while the batches in flight (dispatched
// and not yet consumed) weigh more than maxInflight, counting each batch's
// raw lines twice for their decoded copies. On top of that come the batch
// being filled (batchBytes plus at most one MaxLineBytes line), the scan
// buffer (readBufSize) and one assembled long line (MaxLineBytes). At most
// maxBatches batch structs exist; each is cleared before it is reused.

const (
	maxDecoders = 8
	batchBytes  = 256 << 10 // raw line bytes per batch
	batchLines  = 1024      // lines per batch, whichever limit comes first
	maxInflight = 16 << 20  // budget for batches in flight (raw + decoded)
)

// decoders is the number of decoding goroutines: GOMAXPROCS, at most
// maxDecoders. A variable so tests can force the sequential path.
var decoders = func() int { return min(runtime.GOMAXPROCS(0), maxDecoders) }

type lineRef struct {
	start, end int   // the line in batch.buf
	off        int64 // file offset just past the line
}

type batch struct {
	buf    []byte
	lines  []lineRef
	events []event.Event
	faults []lineFault
	done   chan struct{}
}

// weight is the batch's charge against the in-flight budget: its raw
// lines plus about as much again for the decoded events.
func (b *batch) weight() int { return 2 * len(b.buf) }

// clearForReuse drops everything the consumed batch references (decoded
// payloads, a buffer grown for a long line) before it goes back to the
// free list.
func (b *batch) clearForReuse() {
	if cap(b.buf) > 2*batchBytes {
		b.buf = nil
	}
	b.buf = b.buf[:0]
	b.lines = b.lines[:0]
	clear(b.events)
	b.events = b.events[:0]
	b.faults = b.faults[:0]
}

// byteBudget is a counting semaphore over bytes.
type byteBudget struct {
	mu      sync.Mutex
	cond    sync.Cond
	used    int
	limit   int
	stopped bool
}

func newByteBudget(limit int) *byteBudget {
	b := &byteBudget{limit: limit}
	b.cond.L = &b.mu
	return b
}

// acquire waits until n more bytes fit (one batch is always admitted when
// nothing is in flight, however large) and reports false once stopped.
func (b *byteBudget) acquire(n int) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	for !b.stopped && b.used > 0 && b.used+n > b.limit {
		b.cond.Wait()
	}
	if b.stopped {
		return false
	}
	b.used += n
	return true
}

func (b *byteBudget) release(n int) {
	b.mu.Lock()
	b.used -= n
	b.mu.Unlock()
	b.cond.Broadcast()
}

func (b *byteBudget) stop() {
	b.mu.Lock()
	b.stopped = true
	b.mu.Unlock()
	b.cond.Broadcast()
}

// start prepares a cleared batch for filling.
func (b *batch) start() {
	b.clearForReuse()
	b.done = make(chan struct{})
}

func (b *batch) decode(sessionID string) {
	for _, l := range b.lines {
		e, f := decodeLine(b.buf[l.start:l.end], sessionID)
		b.events = append(b.events, e)
		b.faults = append(b.faults, f)
	}
	close(b.done)
}

// readEventsParallel is readEvents with n decoding goroutines.
func readEventsParallel(r io.Reader, base int64, sessionID string, n int, fn func(e event.Event, end int64) error) (Skipped, scanResult, error) {
	maxBatches := 3 * n
	work := make(chan *batch, n)
	order := make(chan *batch, maxBatches)
	free := make(chan *batch, maxBatches)
	stop := make(chan struct{})
	budget := newByteBudget(maxInflight)

	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for b := range work {
				b.decode(sessionID)
			}
		}()
	}

	// Producer: scan lines into batches.
	var res scanResult
	var scanErr error
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer close(order)
		defer close(work)
		allocated := 0
		get := func() *batch {
			var b *batch
			select {
			case b = <-free:
			default:
				if allocated < maxBatches {
					allocated++
					b = &batch{}
				} else {
					select {
					case b = <-free:
					case <-stop:
						return nil
					}
				}
			}
			b.start()
			return b
		}
		// send charges the budget, then hands b to a worker and to the
		// consumer, in that order, so the consumer's head is always being
		// decoded.
		send := func(b *batch) bool {
			if !budget.acquire(b.weight()) {
				return false
			}
			select {
			case work <- b:
			case <-stop:
				return false
			}
			select {
			case order <- b:
				return true
			case <-stop:
				return false
			}
		}
		cur := get()
		res, scanErr = scanLines(r, base, MaxLineBytes, func(line []byte, end int64) error {
			if cur == nil {
				return errStopped
			}
			start := len(cur.buf)
			cur.buf = append(cur.buf, line...)
			cur.lines = append(cur.lines, lineRef{start: start, end: len(cur.buf), off: end})
			if len(cur.buf) >= batchBytes || len(cur.lines) >= batchLines {
				if !send(cur) {
					cur = nil
					return errStopped
				}
				cur = get()
			}
			return nil
		})
		if cur != nil && len(cur.lines) > 0 {
			send(cur)
		}
	}()

	// Caller: consume in order.
	var sk Skipped
	var fnErr error
	in := make(interner)
	for b := range order {
		<-b.done
		if fnErr == nil {
			for i, l := range b.lines {
				if f := b.faults[i]; f != faultNone {
					sk.add(f)
					continue
				}
				e := b.events[i]
				b.events[i] = event.Event{} // the caller owns it now
				in.event(&e, sessionID)
				if err := fn(e, l.off); err != nil {
					fnErr = err
					close(stop)
					budget.stop()
					break
				}
			}
		}
		w := b.weight()
		b.clearForReuse()
		budget.release(w)
		select {
		case free <- b:
		default:
		}
	}
	wg.Wait()
	sk.TooLong = res.tooLong
	if fnErr != nil {
		return sk, res, fnErr
	}
	return sk, res, scanErr
}
