package event

// Payload content keys (ARCHITECTURE §5 Payload keys). They are the same for
// every kind, so a new kind or note type is covered without an edit.
//
// A content key K holds agent or tool content: a prompt, tool input or
// output, error text, a task subject or description, or a message body.
// Producers may add K_hash (keyed hash), K_len (byte length) and
// K_truncated beside it. With store.capture_content off only K_hash and
// K_len are written.
//
// file is the path a file-writing tool call names (crew-card-liveliness,
// ADR-077): the model writes it, so it is content like a command.
var contentKeys = [...]string{
	"input", "output", "raw", // JSON values
	"error", "prompt", "command", "subject", "text", "args", "raw_text", "file", // strings
}

// derivedKeys hold text derived from content (summary is the first line of
// a tool argument), so they are dropped with the content keys when content
// cannot be masked.
var derivedKeys = [...]string{"summary"}

// ContentKeys returns the payload keys that hold content, in ARCHITECTURE §5
// order. The slice is a copy.
func ContentKeys() []string { return append([]string(nil), contentKeys[:]...) }

// DerivedContentKeys returns the payload keys whose value is cut from
// content (today only summary). The slice is a copy.
func DerivedContentKeys() []string { return append([]string(nil), derivedKeys[:]...) }

// Payload keys written by secret redaction (internal/redact, SEC-06).
const (
	// PayloadRedacted is the number of masked spans in the event, present
	// only when it is at least 1. It never says what was masked.
	PayloadRedacted = "redacted"
	// PayloadRedactionFailed is true when masking failed and the content
	// keys were replaced by their hash and length.
	PayloadRedactionFailed = "redaction_failed"
)
