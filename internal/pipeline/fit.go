package pipeline

import (
	"encoding/json"
	"sort"

	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/store"
)

// MaxLine is the longest canonical event line Fit lets through: the store's
// own limit (store.MaxLineBytes, 2 MiB).
const MaxLine = store.MaxLineBytes

// fitValueBudget is the size, in encoded bytes, below which Fit never
// touches a payload value.
const fitValueBudget = 4 << 10

// Fit returns e and its canonical JSON (event.Event.MarshalJSON, the bytes
// the store writes), shrunk to at most max bytes when needed. Adapters
// already cap each content value at 64 KiB, so this is a backstop for
// enrichers and future producers; JSON escaping can grow a value up to six
// times. Shrinking, in order, until the line fits:
//
//  1. payload members longer than 4 KiB encoded, largest first (ties by key),
//     are removed and replaced by K_truncated: true;
//  2. Extra is dropped;
//  3. the payload becomes {"truncated": true} (plus its "type" when that is
//     a short string, so a note keeps its type).
//
// changed reports whether e was altered. An event that cannot be encoded at
// all (an invalid payload) gets the payload {"encode_failed": true} and no
// Extra.
func Fit(e event.Event, max int) (out event.Event, data []byte, changed bool) {
	data, err := json.Marshal(e)
	if err != nil {
		e.Payload = json.RawMessage(`{"encode_failed":true}`)
		e.Extra = nil
		data, err = json.Marshal(e)
		if err != nil { // the envelope itself cannot fail; keep a safe value
			return e, nil, true
		}
		changed = true
	}
	if len(data) <= max {
		return e, data, changed
	}

	var members map[string]json.RawMessage
	if json.Unmarshal(e.Payload, &members) == nil && members != nil {
		keys := make([]string, 0, len(members))
		for k, v := range members {
			if len(v) > fitValueBudget {
				keys = append(keys, k)
			}
		}
		sort.Slice(keys, func(i, j int) bool {
			if li, lj := len(members[keys[i]]), len(members[keys[j]]); li != lj {
				return li > lj
			}
			return keys[i] < keys[j]
		})
		for _, k := range keys {
			delete(members, k)
			members[k+"_truncated"] = json.RawMessage("true")
			if e, data, err = remarshal(e, members); err == nil && len(data) <= max {
				return e, data, true
			}
		}
	}
	if len(e.Extra) > 0 {
		e.Extra = nil
		if data, err = json.Marshal(e); err == nil && len(data) <= max {
			return e, data, true
		}
	}
	small := map[string]json.RawMessage{"truncated": json.RawMessage("true")}
	if t, ok := members["type"]; ok && len(t) <= 258 && len(t) > 0 && t[0] == '"' {
		small["type"] = t
	}
	e, data, _ = remarshal(e, small)
	return e, data, true
}

func remarshal(e event.Event, members map[string]json.RawMessage) (event.Event, []byte, error) {
	p, err := json.Marshal(members)
	if err != nil {
		return e, nil, err
	}
	e.Payload = p
	data, err := json.Marshal(e)
	return e, data, err
}
