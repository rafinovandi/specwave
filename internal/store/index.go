package store

import (
	"sort"

	"github.com/santekno/specwave/internal/event"
)

// indexChunk is the number of entries per index chunk. Chunks are fixed
// size, so the index grows without ever copying what it already holds.
const indexChunk = 1024

// indexEntry maps an event id to the file offset just past its line. The
// id is stored inline, so the index holds no pointers (the GC does not scan
// it) and keeps no event alive: 40 bytes per event.
type indexEntry struct {
	id  [event.IDLen]byte
	end int64
}

// idIndex is the in-memory id → offset index of one log (design.md: built
// during recovery and append, no sidecar file).
type idIndex struct {
	chunks [][]indexEntry
	n      int
	sorted bool // ids strictly increasing, so binary search works
}

func newIDIndex() idIndex { return idIndex{sorted: true} }

func (x *idIndex) at(i int) *indexEntry { return &x.chunks[i/indexChunk][i%indexChunk] }

// add records the end offset of id, which must be a valid id (IDLen bytes).
func (x *idIndex) add(id string, end int64) {
	if x.n > 0 && id <= string(x.at(x.n - 1).id[:]) {
		x.sorted = false
	}
	if x.n%indexChunk == 0 {
		x.chunks = append(x.chunks, make([]indexEntry, indexChunk))
	}
	e := x.at(x.n)
	copy(e.id[:], id)
	e.end = end
	x.n++
}

// offsetAfter returns the offset just past id's line, or 0 when id is empty
// or unknown. When an id appears more than once the first is used.
func (x *idIndex) offsetAfter(id string) int64 {
	if len(id) != event.IDLen {
		return 0
	}
	if x.sorted {
		i := sort.Search(x.n, func(i int) bool { return string(x.at(i).id[:]) >= id })
		if i < x.n && string(x.at(i).id[:]) == id {
			return x.at(i).end
		}
		return 0
	}
	for i := 0; i < x.n; i++ {
		if string(x.at(i).id[:]) == id {
			return x.at(i).end
		}
	}
	return 0
}
