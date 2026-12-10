package redact

import (
	"bytes"
	"testing"

	"github.com/santekno/specwave/internal/event"
)

// TestFileKeyIsContent is crew-card-liveliness task 3.1 (SEC-06): the
// file-writing tool's path in payload key file is content. A secret inside
// it is masked and file_len is the masked length; on a masking failure it
// leaves only as file_hash and file_len.
func TestFileKeyIsContent(t *testing.T) {
	path := "/work/app/" + anthropicKey + ".env"
	t.Run("masked", func(t *testing.T) {
		in := ev(event.KindToolPost, `{"tool":"Write","call_id":"toolu_1","file":`+jsonString(path)+
			`,"file_hash":"ab12","file_len":120}`)
		out, res := New(Options{HashKey: testKey}).Event(in)
		if res.Failed || res.Spans != 1 {
			t.Fatalf("result %+v, want 1 span", res)
		}
		if bytes.Contains(out.Payload, []byte(anthropicKey[:20])) {
			t.Fatalf("key survived: %s", out.Payload)
		}
		p := payloadOf(t, out)
		want := "/work/app/[redacted].env"
		if p["file"] != want {
			t.Errorf("file = %v, want %q", p["file"], want)
		}
		if p["file_len"] != float64(len(want)) || p["file_hash"] != "ab12" {
			t.Errorf("file_len %v file_hash %v, want %d and the producer's hash", p["file_len"], p["file_hash"], len(want))
		}
		if err := out.Validate(); err != nil {
			t.Errorf("Validate: %v", err)
		}
	})
	t.Run("fail closed", func(t *testing.T) {
		for _, tt := range []struct {
			name string
			key  []byte
		}{{"with key", testKey}, {"without key", nil}} {
			t.Run(tt.name, func(t *testing.T) {
				failpoint = func() { panic("injected") }
				defer func() { failpoint = nil }()
				in := ev(event.KindToolPost, `{"tool":"Edit","call_id":"toolu_2","file":`+jsonString(path)+`}`)
				r := New(Options{HashKey: tt.key})
				out, res := r.Event(in)
				if !res.Failed {
					t.Fatal("not failed")
				}
				p := payloadOf(t, out)
				if _, ok := p["file"]; ok {
					t.Errorf("file kept on failure: %s", out.Payload)
				}
				if p["file_len"] != float64(len(path)) {
					t.Errorf("file_len = %v, want %d", p["file_len"], len(path))
				}
				h, ok := p["file_hash"]
				if len(tt.key) >= MinHashKey {
					if want := r.mac([]byte(path)); h != want {
						t.Errorf("file_hash = %v, want %s", h, want)
					}
				} else if ok {
					t.Errorf("file_hash %v written without a key", h)
				}
				if bytes.Contains(out.Payload, []byte("/work/app")) {
					t.Errorf("path text left: %s", out.Payload)
				}
			})
		}
	})
}
