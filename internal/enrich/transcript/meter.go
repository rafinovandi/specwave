package transcript

// Record is one transcript record of an assistant turn, as a Format's Parse
// function returns it. The counts are the turn's input-side token usage.
type Record struct {
	MessageID     string // records with the same non-empty id are one turn
	Model         string // model id, for the context window; "" when unknown
	InputTokens   int64
	CacheRead     int64 // tokens read from the prompt cache
	CacheCreation int64 // tokens written to the prompt cache
	Sidechain     bool  // the record belongs to a sub-agent, not the orchestrator
}

// Context is the turn's context size: input plus cache-read plus
// cache-creation tokens (ARCHITECTURE §7.3). Negative counts read as 0, and
// the sum saturates instead of overflowing.
func (r Record) Context() int64 {
	var sum int64
	for _, n := range [...]int64{r.InputTokens, r.CacheRead, r.CacheCreation} {
		if n <= 0 {
			continue
		}
		if sum > maxContext-n {
			return maxContext
		}
		sum += n
	}
	return sum
}

// maxContext caps a context size: 2^53 - 1, the largest integer the
// TypeScript reducer reads exactly.
const maxContext = 1<<53 - 1

// dedupeWindow is how many recent message ids a meter remembers. A
// harness writes the records of one turn next to each other, so a short
// window de-duplicates them while keeping memory per agent constant. A turn
// evicted from the window still counts toward the peak.
const dedupeWindow = 64

type turn struct {
	id  string
	ctx int64
}

// meter tracks one agent's turns: de-duplication by message id (latest
// record wins) and the peak.
type meter struct {
	recent  []turn // the last dedupeWindow turns, oldest first
	settled int64  // largest context among turns evicted from recent
	last    int64  // context of the latest record
	model   string // latest non-empty model id
	turns   int    // distinct turns counted
}

// add counts one record. A record with no context (0) is ignored.
func (m *meter) add(r Record) {
	ctx := r.Context()
	if ctx <= 0 {
		return
	}
	if r.Model != "" {
		m.model = r.Model
	}
	m.last = ctx
	if r.MessageID != "" {
		for i := range m.recent {
			if m.recent[i].id == r.MessageID {
				m.recent[i].ctx = ctx
				return
			}
		}
	}
	m.turns++
	if len(m.recent) == dedupeWindow {
		m.settled = max(m.settled, m.recent[0].ctx)
		copy(m.recent, m.recent[1:])
		m.recent = m.recent[:len(m.recent)-1]
	}
	m.recent = append(m.recent, turn{id: r.MessageID, ctx: ctx})
}

// peak is the largest turn counted, 0 before any.
func (m *meter) peak() int64 {
	p := m.settled
	for _, t := range m.recent {
		p = max(p, t.ctx)
	}
	return p
}
