package correlate

// Text the correlator holds for messages it has not emitted yet: the brief
// of a spawn call until the call is both briefed and reported, and the last
// agent.stop text of an agent until a report from that agent is emitted.
// Once a message has carried a text, the correlator drops it, so a finished
// run keeps only its small link record. What still waits is capped in bytes
// by a textBudget: past the cap the oldest waiting text is dropped, and the
// message that would have carried it gets text_truncated and text_len
// instead (ARCHITECTURE §7.2).

// MaxHeldText caps the bytes of text one Correlator holds for messages not
// yet emitted. It fits a brief and a final message of the adapter's largest
// size (64 KiB each) for every one of 50 concurrent sub-agents (NFR-02).
const MaxHeldText = 8 << 20

// heldOverhead is the cost charged per held text on top of its bytes, about
// the size of the record that owns it. The budget queue keeps that record
// alive until the text is released or dropped, so the charge keeps the
// pinned memory, not only the text bytes, within the cap however short the
// texts are.
const heldOverhead = 512

// textBudget tracks the texts held in content values, oldest first.
type textBudget struct {
	max  int
	used int
	seq  uint64
	live int
	q    []heldRef // oldest first; entries whose seq no longer matches are stale
}

type heldRef struct {
	c   *content
	seq uint64
}

func textCost(c *content) int { return len(c.text) + heldOverhead }

// hold charges the text of c, which must be the content's own location in
// a call or agent record, never a copy. Older texts are dropped while the
// budget is over its cap; a text larger than the whole cap is dropped at
// once.
func (b *textBudget) hold(c *content) {
	if c.text == "" || c.held != 0 {
		return
	}
	if textCost(c) > b.max {
		cutText(c)
		return
	}
	b.seq++
	c.held = b.seq
	b.used += textCost(c)
	b.live++
	b.q = append(b.q, heldRef{c: c, seq: b.seq})
	for b.used > b.max && len(b.q) > 0 {
		old := b.q[0]
		b.q[0] = heldRef{}
		b.q = b.q[1:]
		if old.c.held == old.seq {
			b.forget(old.c)
			cutText(old.c)
		}
	}
	b.compact()
}

// release drops the text of c after a message carried it.
func (b *textBudget) release(c *content) {
	b.forget(c)
	c.text = ""
	b.compact()
}

// forget stops charging c, leaving its text in place.
func (b *textBudget) forget(c *content) {
	if c.held == 0 {
		return
	}
	b.used -= textCost(c)
	b.live--
	c.held = 0
}

// compact removes stale queue entries once they outnumber the live ones,
// so the queue, and the records it keeps alive, stay O(live).
func (b *textBudget) compact() {
	if len(b.q) <= 2*b.live+16 {
		return
	}
	kept := make([]heldRef, 0, b.live)
	for _, r := range b.q {
		if r.c.held == r.seq {
			kept = append(kept, r)
		}
	}
	b.q = kept
}

// cutText drops a waiting text for the budget: the message that carries c
// then says it was cut (text_truncated) and how long it was (text_len, the
// byte length, as the adapter writes K_len), like a value the adapter cuts.
func cutText(c *content) {
	if !c.hasLength {
		c.length, c.hasLength = int64(len(c.text)), true
	}
	c.text = ""
	c.truncated = true
	c.held = 0
}
