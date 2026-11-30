package correlate

// fifo is a map bounded by insertion order: once it holds more than max
// entries, the oldest inserted entry is evicted. Deleting and re-inserting a
// key makes it the newest. With the text budget (text.go) it keeps the
// correlator's memory bounded however long a session runs (a hostile or
// runaway session cannot grow it).
type fifo[K comparable, V any] struct {
	max   int
	seq   uint64
	m     map[K]fifoEntry[V]
	order []fifoKey[K]
}

type fifoEntry[V any] struct {
	v   V
	seq uint64
}

type fifoKey[K comparable] struct {
	k   K
	seq uint64
}

func newFIFO[K comparable, V any](max int) *fifo[K, V] {
	return &fifo[K, V]{max: max, m: make(map[K]fifoEntry[V])}
}

func (f *fifo[K, V]) get(k K) (V, bool) {
	e, ok := f.m[k]
	return e.v, ok
}

// put stores v under k. A new key becomes the newest entry; an existing key
// keeps its place.
func (f *fifo[K, V]) put(k K, v V) {
	if e, ok := f.m[k]; ok {
		e.v = v
		f.m[k] = e
		return
	}
	f.seq++
	f.m[k] = fifoEntry[V]{v: v, seq: f.seq}
	f.order = append(f.order, fifoKey[K]{k: k, seq: f.seq})
	for len(f.m) > f.max && len(f.order) > 0 {
		old := f.order[0]
		f.order = f.order[1:]
		if e, ok := f.m[old.k]; ok && e.seq == old.seq {
			delete(f.m, old.k)
		}
	}
	// Deleted keys leave stale order entries behind; compact once they
	// outnumber the live ones, so order stays O(max).
	if len(f.order) > 2*f.max+16 {
		live := make([]fifoKey[K], 0, len(f.m))
		for _, o := range f.order {
			if e, ok := f.m[o.k]; ok && e.seq == o.seq {
				live = append(live, o)
			}
		}
		f.order = live
	}
}

func (f *fifo[K, V]) del(k K) { delete(f.m, k) }

func (f *fifo[K, V]) len() int { return len(f.m) }
