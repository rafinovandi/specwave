package event

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"
	"time"
	"unicode/utf8"
)

// FuzzDecode checks Decode on arbitrary input: anything Decode accepts must
// encode, decode again, and re-encode to the same bytes, with no raw <, > or
// & in the output. For valid UTF-8 input the second decode must also equal
// the first field for field (ts compared as an instant). Seeds are every
// sample line under testdata/events.
//
//	go test -run '^$' -fuzz '^FuzzDecode$' -fuzztime 30s ./internal/event
func FuzzDecode(f *testing.F) {
	files, err := filepath.Glob(filepath.Join(eventsDir, "*.jsonl"))
	if err != nil {
		f.Fatal(err)
	}
	more, err := filepath.Glob(filepath.Join(eventsDir, "*", "*.jsonl"))
	if err != nil {
		f.Fatal(err)
	}
	files = append(files, more...)
	if len(files) == 0 {
		f.Fatal("no seed files under testdata/events")
	}
	for _, name := range files {
		for _, l := range readSampleLines(f, name) {
			f.Add(l.Data)
		}
	}
	f.Add([]byte(`{"v":0,"kind":"note","Kind":"x","payload":{ "a" : "<&>" },"x_f":[1, 2]}`))
	f.Add([]byte(`{"v":1,"agent":"main"}`))
	f.Add([]byte(`{"v":0,"ts":"2026-11-28T03:14:15+07:00"}`))

	f.Fuzz(func(t *testing.T, data []byte) {
		first, err := Decode(data)
		if err != nil {
			return
		}
		out1, err := json.Marshal(first)
		if err != nil {
			t.Fatalf("marshal after a successful decode: %v\ninput %q", err, data)
		}
		if bytes.ContainsAny(out1, "<>&") {
			t.Fatalf("raw markup in output %q", out1)
		}
		second, err := Decode(out1)
		if err != nil {
			t.Fatalf("decode of our own output: %v\ninput %q\noutput %q", err, data, out1)
		}
		out2, err := json.Marshal(second)
		if err != nil {
			t.Fatalf("second marshal: %v", err)
		}
		if !bytes.Equal(out1, out2) {
			t.Fatalf("encoding not stable\ninput %q\n out1 %q\n out2 %q", data, out1, out2)
		}
		if !utf8.Valid(data) {
			return
		}
		if !first.TS.Equal(second.TS) {
			t.Fatalf("ts changed: %v -> %v", first.TS, second.TS)
		}
		first.TS, second.TS = time.Time{}, time.Time{}
		if !reflect.DeepEqual(first, second) {
			t.Fatalf("second decode differs\ninput %q\n first %+v\nsecond %+v", data, first, second)
		}
	})
}
