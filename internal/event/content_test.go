package event

import (
	"reflect"
	"testing"
)

// TestContentKeys pins the ARCHITECTURE §5 content-key list that redaction
// falls back on, and checks the accessors return copies.
func TestContentKeys(t *testing.T) {
	want := []string{"input", "output", "raw", "error", "prompt", "command", "subject", "text", "args", "raw_text", "file"}
	got := ContentKeys()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ContentKeys() = %v, want %v", got, want)
	}
	got[0] = "x"
	if ContentKeys()[0] != "input" {
		t.Error("ContentKeys shares its backing array")
	}
	d := DerivedContentKeys()
	if !reflect.DeepEqual(d, []string{"summary"}) {
		t.Fatalf("DerivedContentKeys() = %v", d)
	}
	d[0] = "x"
	if DerivedContentKeys()[0] != "summary" {
		t.Error("DerivedContentKeys shares its backing array")
	}
	if PayloadRedacted != "redacted" || PayloadRedactionFailed != "redaction_failed" {
		t.Error("payload key names changed")
	}
}
