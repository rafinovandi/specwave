package event

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// Compatibility fixtures for NFR-07 (task 4.1). Samples live in
// testdata/events/compat/:
//
//   - old-writer.jsonl: v0 events from an older writer, missing optional
//     fields (and one missing v); they decode, validate, and re-encode
//     unchanged.
//   - new-writer.jsonl: v0 events from a newer writer, with extra top-level
//     fields, newer payload fields, unknown kinds, and a newer stage status;
//     they decode and re-encode without losing anything.
//   - non-compact.jsonl: v0 events written with whitespace inside the JSON,
//     including inside payload and an unknown field.
//   - v1.jsonl: events with v: 1; a v0 reader reports ErrUnsupportedVersion.
//
// Ids and timestamps are fixed. The tests check fixture coverage too, so a
// sample cannot be dropped without a failure.

var compatDir = filepath.Join(eventsDir, "compat")

// schemaFields are the top-level JSON names from ARCHITECTURE §5, written out
// here rather than taken from the package so the test checks the code.
var schemaFields = map[string]bool{
	"v": true, "id": true, "ts": true, "harness": true, "harness_version": true,
	"session_id": true, "change_id": true, "agent": true, "kind": true,
	"stage": true, "payload": true, "raw_ref": true,
}

var requiredFields = []string{"v", "id", "ts", "harness", "session_id", "agent", "kind"}

func topLevel(t *testing.T, data []byte) map[string]json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("fixture is not a JSON object: %v: %s", err, data)
	}
	return m
}

func compact(t *testing.T, raw []byte) string {
	t.Helper()
	var b bytes.Buffer
	if err := json.Compact(&b, raw); err != nil {
		t.Fatalf("compact %s: %v", raw, err)
	}
	return b.String()
}

// TestNFR07OldWriterSamples: logs from an older v0 writer, without fields
// added later, stay replayable and re-encode to the same JSON.
func TestNFR07OldWriterSamples(t *testing.T) {
	lines := readSampleLines(t, filepath.Join(compatDir, "old-writer.jsonl"))
	var noV, requiredOnly int
	prevID := ""
	for _, l := range lines {
		in := topLevel(t, l.Data)
		t.Run(idOf(t, in), func(t *testing.T) {
			for k := range in {
				if !schemaFields[k] {
					t.Fatalf("line %d: old-writer fixture has non-schema field %q", l.N, k)
				}
			}
			if _, ok := in["v"]; !ok {
				noV++
			}
			only := true
			for k := range in {
				if k != "v" && !contains(requiredFields, k) {
					only = false
				}
			}
			if only {
				requiredOnly++
			}

			e, err := Decode(l.Data)
			if err != nil {
				t.Fatalf("line %d: decode: %v", l.N, err)
			}
			if e.V != SchemaVersion {
				t.Errorf("line %d: v = %d, want %d", l.N, e.V, SchemaVersion)
			}
			if e.Extra != nil {
				t.Errorf("line %d: Extra = %v, want nil", l.N, e.Extra)
			}
			if !Known(e.Kind) {
				t.Errorf("line %d: kind %q is not a v0 kind", l.N, e.Kind)
			}
			if err := e.Validate(); err != nil {
				t.Errorf("line %d: validate: %v", l.N, err)
			}
			if e.ID <= prevID {
				t.Errorf("line %d: id %s does not sort after %s", l.N, e.ID, prevID)
			}
			prevID = e.ID

			// The re-encoded event equals the input; a missing v is written
			// back as 0, nothing else is added.
			want := in
			if _, ok := want["v"]; !ok {
				want["v"] = json.RawMessage(`0`)
			}
			wantJSON, err := json.Marshal(want)
			if err != nil {
				t.Fatal(err)
			}
			got, out := roundTrip(t, e)
			if !sameJSON(t, wantJSON, out) {
				t.Errorf("line %d: re-encoded JSON differs\nwant: %s\n out: %s", l.N, wantJSON, out)
			}
			if !reflect.DeepEqual(got, e) {
				t.Errorf("line %d: second decode differs\n got %+v\nwant %+v", l.N, got, e)
			}
		})
	}
	if len(lines) == 0 {
		t.Fatal("old-writer.jsonl is empty")
	}
	if noV == 0 {
		t.Error("old-writer.jsonl: no sample without v")
	}
	if requiredOnly == 0 {
		t.Error("old-writer.jsonl: no sample with only the required fields")
	}
}

// newWriterValidate lists, per sample id, the fields Validate must name. A
// reader replays these events; only the producer-side check rejects them.
var newWriterValidate = map[string][]string{
	"01JDK3W8Q2M7X4T9B6N5R0E102": {"kind"},         // unknown kind agent.handoff
	"01JDK3W8Q2M7X4T9B6N5R0E103": {"kind"},         // unknown kind review.request
	"01JDK3W8Q2M7X4T9B6N5R0E104": {"stage.status"}, // newer status "skipped"
}

// TestNFR07NewWriterSamples: events from a newer v0 writer (extra top-level
// fields, newer payload fields, unknown kinds) decode, keep every unknown
// field, and re-encode to the same JSON.
func TestNFR07NewWriterSamples(t *testing.T) {
	lines := readSampleLines(t, filepath.Join(compatDir, "new-writer.jsonl"))
	var withExtra, unknownKind, both int
	seenIDs := map[string]bool{}
	prevID := ""
	for _, l := range lines {
		in := topLevel(t, l.Data)
		var unknown []string
		for k := range in {
			if !schemaFields[k] {
				unknown = append(unknown, k)
			}
		}
		sort.Strings(unknown)

		e, err := Decode(l.Data)
		if err != nil {
			t.Fatalf("line %d: decode must accept a newer writer's event: %v", l.N, err)
		}
		seenIDs[e.ID] = true
		t.Run(e.ID, func(t *testing.T) {
			if len(unknown) > 0 {
				withExtra++
			}
			if !Known(e.Kind) {
				unknownKind++
				if len(unknown) > 0 {
					both++
				}
			}
			if e.V != SchemaVersion {
				t.Errorf("line %d: v = %d", l.N, e.V)
			}
			if e.ID <= prevID {
				t.Errorf("line %d: id %s does not sort after %s", l.N, e.ID, prevID)
			}
			prevID = e.ID

			// Extra holds exactly the unknown top-level fields, values intact.
			var gotKeys []string
			for k := range e.Extra {
				gotKeys = append(gotKeys, k)
			}
			sort.Strings(gotKeys)
			if !reflect.DeepEqual(gotKeys, unknown) {
				t.Errorf("line %d: Extra keys = %q, want %q", l.N, gotKeys, unknown)
			}
			for _, k := range unknown {
				if v, ok := e.Extra[k]; !ok || compact(t, v) != compact(t, in[k]) {
					t.Errorf("line %d: Extra[%q] = %s, want %s", l.N, k, v, in[k])
				}
			}
			// The payload, newer fields included, is kept as raw JSON.
			if p, ok := in["payload"]; ok && compact(t, e.Payload) != compact(t, p) {
				t.Errorf("line %d: payload = %s, want %s", l.N, e.Payload, p)
			}

			got, out := roundTrip(t, e)
			if !sameJSON(t, l.Data, out) {
				t.Errorf("line %d: re-encoded JSON differs\n in: %s\nout: %s", l.N, l.Data, out)
			}
			if p, ok := in["payload"]; ok && !strings.Contains(string(out), compact(t, p)) {
				t.Errorf("line %d: payload text not preserved in %s", l.N, out)
			}
			if !reflect.DeepEqual(got, e) {
				t.Errorf("line %d: second decode differs\n got %+v\nwant %+v", l.N, got, e)
			}

			// Producer-side validation: only the listed fields fail.
			var gotFields []string
			if err := e.Validate(); err != nil {
				var ve *ValidationError
				if !errors.As(err, &ve) {
					t.Fatalf("line %d: validate err = %v", l.N, err)
				}
				for _, f := range ve.Fields {
					gotFields = append(gotFields, f.Field)
				}
			}
			if want := newWriterValidate[e.ID]; !reflect.DeepEqual(gotFields, want) {
				t.Errorf("line %d: Validate failing fields = %q, want %q", l.N, gotFields, want)
			}
		})
	}
	if withExtra == 0 || unknownKind == 0 || both == 0 {
		t.Errorf("new-writer.jsonl coverage: %d with extra fields, %d unknown kinds, %d both; want each >= 1",
			withExtra, unknownKind, both)
	}
	for id := range newWriterValidate {
		if !seenIDs[id] {
			t.Errorf("new-writer.jsonl: sample %s is missing", id)
		}
	}
}

// TestNFR07NewWriterEscapedKey: an unknown key written with JSON escapes is
// kept under its decoded name.
func TestNFR07NewWriterEscapedKey(t *testing.T) {
	lines := readSampleLines(t, filepath.Join(compatDir, "new-writer.jsonl"))
	for _, l := range lines {
		if !bytes.Contains(l.Data, []byte(`"x_été"`)) {
			continue
		}
		e, err := Decode(l.Data)
		if err != nil {
			t.Fatal(err)
		}
		if got := string(e.Extra["x_été"]); got != `"summer"` {
			t.Errorf("Extra[x_été] = %q, want %q (Extra %v)", got, `"summer"`, e.Extra)
		}
		out, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(out), `12345678901234567890`) {
			t.Errorf("large payload number lost precision: %s", out)
		}
		return
	}
	t.Fatal(`new-writer.jsonl: no sample with the escaped key "x_été"`)
}

// TestNFR07UnsupportedVersionSamples: a v0 reader reports every v: 1 event as
// unsupported, whether or not its shape would also parse as v0.
func TestNFR07UnsupportedVersionSamples(t *testing.T) {
	lines := readSampleLines(t, filepath.Join(compatDir, "v1.jsonl"))
	var v0Shaped, reshaped int
	for _, l := range lines {
		t.Run(idOf(t, topLevel(t, l.Data)), func(t *testing.T) {
			e, err := Decode(l.Data)
			if !errors.Is(err, ErrUnsupportedVersion) {
				t.Fatalf("line %d: err = %v, want ErrUnsupportedVersion", l.N, err)
			}
			var uv *UnsupportedVersionError
			if !errors.As(err, &uv) || uv.V != 1 {
				t.Fatalf("line %d: err = %#v, want V=1", l.N, err)
			}
			if !reflect.DeepEqual(e, Event{}) {
				t.Errorf("line %d: event = %+v, want zero", l.N, e)
			}
			var viaStd Event
			if err := json.Unmarshal(l.Data, &viaStd); !errors.Is(err, ErrUnsupportedVersion) {
				t.Errorf("line %d: json.Unmarshal err = %v, want ErrUnsupportedVersion", l.N, err)
			}

			// Classify the sample: is it the version alone that is rejected?
			asV0 := bytes.Replace(l.Data, []byte(`"v":1`), []byte(`"v":0`), 1)
			e0, err0 := Decode(asV0)
			switch {
			case err0 == nil && e0.Validate() == nil:
				v0Shaped++
			case err0 != nil && !errors.Is(err0, ErrUnsupportedVersion):
				reshaped++
			}
		})
	}
	if v0Shaped == 0 || reshaped == 0 {
		t.Errorf("v1.jsonl coverage: %d v0-shaped, %d reshaped; want each >= 1", v0Shaped, reshaped)
	}
}

// TestNFR07MixedLogReplay: one log holding old-writer, new-writer, and v: 1
// lines replays line by line; v0 lines all decode, in id order, and only the
// v: 1 lines are reported, as unsupported.
func TestNFR07MixedLogReplay(t *testing.T) {
	var log []sampleLine
	var v0Lines, v1Lines int
	for _, name := range []string{"old-writer.jsonl", "new-writer.jsonl", "non-compact.jsonl", "v1.jsonl"} {
		lines := readSampleLines(t, filepath.Join(compatDir, name))
		if name == "v1.jsonl" {
			v1Lines += len(lines)
		} else {
			v0Lines += len(lines)
		}
		log = append(log, lines...)
	}
	var decoded []Event
	unsupported := 0
	for i, l := range log {
		e, err := Decode(l.Data)
		switch {
		case err == nil:
			decoded = append(decoded, e)
		case errors.Is(err, ErrUnsupportedVersion):
			unsupported++
		default:
			t.Errorf("log line %d: unexpected error: %v", i+1, err)
		}
	}
	if len(decoded) != v0Lines || unsupported != v1Lines {
		t.Errorf("replayed %d v0 events and %d unsupported, want %d and %d", len(decoded), unsupported, v0Lines, v1Lines)
	}
	for i := 1; i < len(decoded); i++ {
		if decoded[i].ID <= decoded[i-1].ID {
			t.Errorf("event %d id %s does not sort after %s", i, decoded[i].ID, decoded[i-1].ID)
		}
	}
}

// TestNFR07NonCompactWriterRoundTrip: a v0 writer that puts whitespace in
// its JSON (Python's json.dumps does by default) still writes valid events.
// Decoding one, re-encoding it, and decoding again must give an event equal
// field for field to the first decode (spec "Round trip"); the values in
// Payload and Extra are raw JSON and are compared as stored.
func TestNFR07NonCompactWriterRoundTrip(t *testing.T) {
	lines := readSampleLines(t, filepath.Join(compatDir, "non-compact.jsonl"))
	var spacedPayload, spacedExtra int
	for _, l := range lines {
		in := topLevel(t, l.Data)
		t.Run(idOf(t, in), func(t *testing.T) {
			e, err := Decode(l.Data)
			if err != nil {
				t.Fatalf("line %d: decode: %v", l.N, err)
			}
			if err := e.Validate(); err != nil {
				t.Errorf("line %d: validate: %v", l.N, err)
			}
			if p, ok := in["payload"]; ok && bytes.ContainsAny(p, " \t") {
				spacedPayload++
			}
			for k, v := range in {
				if !schemaFields[k] && bytes.ContainsAny(v, " \t") {
					spacedExtra++
				}
			}
			got, out := roundTrip(t, e)
			if !sameJSON(t, l.Data, out) {
				t.Errorf("line %d: re-encoded JSON differs\n in: %s\nout: %s", l.N, l.Data, out)
			}
			if !reflect.DeepEqual(got, e) {
				t.Errorf("line %d: second decode differs from first\n payload %q -> %q\n extra %q -> %q",
					l.N, e.Payload, got.Payload, e.Extra, got.Extra)
			}
		})
	}
	if spacedPayload == 0 || spacedExtra == 0 {
		t.Errorf("non-compact.jsonl coverage: %d spaced payloads, %d spaced extra values; want each >= 1", spacedPayload, spacedExtra)
	}
}

// idOf returns a fixture's id for use as a subtest name.
func idOf(t *testing.T, m map[string]json.RawMessage) string {
	t.Helper()
	var id string
	if err := json.Unmarshal(m["id"], &id); err != nil {
		t.Fatalf("fixture id %s: %v", m["id"], err)
	}
	return id
}

func contains(set []string, s string) bool {
	for _, v := range set {
		if v == s {
			return true
		}
	}
	return false
}
