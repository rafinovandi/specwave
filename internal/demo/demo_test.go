package demo_test

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/santekno/specwave/internal/demo"
)

// golden is the demo log the golden tests fold (testdata/sessions/README.md).
var golden = filepath.Join("..", "..", "testdata", "sessions", "demo.events.jsonl")

// FR-73 (add-demo-session task 3.1): the embedded log stays within its size
// budget and is not empty.
func TestEmbeddedLogWithinBudget(t *testing.T) {
	n := demo.Size()
	if n == 0 {
		t.Fatal("the embedded demo log is empty")
	}
	if n > demo.MaxLogBytes {
		t.Errorf("the embedded demo log is %d bytes, over the %d-byte budget", n, demo.MaxLogBytes)
	}
	t.Logf("embedded demo log: %d bytes of %d", n, demo.MaxLogBytes)
}

// FR-73, TRD §11: the binary serves exactly the log whose fold is
// demo.expected.json, byte for byte (a CRLF checkout or a stale copy fails
// here).
func TestEmbeddedLogEqualsGoldenLog(t *testing.T) {
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(demo.Log())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("internal/demo/demo.events.jsonl (%d bytes) differs from %s (%d bytes); "+
			"regenerate both with go test ./internal/api -run TestDemoSession -update-demo", len(got), golden, len(want))
	}
	if bytes.Contains(got, []byte("\r")) {
		t.Error("the embedded demo log holds a carriage return: check .gitattributes (eol=lf)")
	}
}

// Every reader starts at the beginning, so concurrent stream requests each
// get the whole session.
func TestLogReadersAreIndependent(t *testing.T) {
	a := demo.Log()
	if _, err := io.CopyN(io.Discard, a, 100); err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(demo.Log())
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(b)) != demo.Size() {
		t.Errorf("a second reader read %d bytes, want %d", len(b), demo.Size())
	}
}
