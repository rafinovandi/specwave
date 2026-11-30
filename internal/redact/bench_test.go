package redact

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/event"
)

// corpus returns about n bytes of agent-like text: code, shell output, and
// prose, with the trigger words that cost the most (key, token, auth,
// ://, Bearer, sk-) and a secret every 64 KiB.
func corpus(n int) string {
	lines := []string{
		"func (s *Server) handle(w http.ResponseWriter, r *http.Request) { // token bucket",
		"2026-11-30T10:00:00Z INFO request path=/v1/state status=200 dur=1.2ms author=ann",
		"See https://example.com/docs/api#keys for the key rotation guide and the auth flow.",
		"  \"max_tokens\": 4096, \"model\": \"claude-haiku\", \"cache_key\": \"abc\",",
		"The bearer of this change is the risk-assessment owner; sk-learn is unrelated.",
		"$ go test -race ./internal/... ok github.com/santekno/specwave/internal/redact 0.5s",
	}
	var b strings.Builder
	b.Grow(n + 256)
	secrets := []string{"export GITHUB_TOKEN=" + githubToken, "Authorization: Bearer " + bearerTok, anthropicKey}
	next := 0
	for i := 0; b.Len() < n; i++ {
		if b.Len()/(64<<10) >= next {
			b.WriteString(secrets[next%len(secrets)])
			b.WriteByte('\n')
			next++
		}
		b.WriteString(lines[i%len(lines)])
		b.WriteByte('\n')
	}
	return b.String()[:n]
}

// BenchmarkText1MiB is task 2.3: masking one 1 MiB text (budget < 5 ms/op).
func BenchmarkText1MiB(b *testing.B) {
	s := corpus(1 << 20)
	b.SetBytes(int64(len(s)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Text(s)
	}
}

// BenchmarkTextNoTrigger1MiB: 1 MiB with no trigger at all.
func BenchmarkTextNoTrigger1MiB(b *testing.B) {
	s := strings.Repeat("lorem ipsum dolor sit amet 0123456789\n", (1<<20)/38)
	b.SetBytes(int64(len(s)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Text(s)
	}
}

// BenchmarkEvent1MiB: one event whose payload is 1 MiB of JSON content
// (16 strings of 64 KiB, the adapter's per-value cap), masked end to end.
func BenchmarkEvent1MiB(b *testing.B) {
	text := corpus(64<<10 - 512)
	parts := make([]string, 16)
	for i := range parts {
		parts[i] = text
	}
	input, _ := json.Marshal(map[string]any{"command": parts[0], "lines": parts[1:]})
	payload, _ := json.Marshal(map[string]any{"tool": "Bash", "call_id": "toolu_1", "input": json.RawMessage(input), "summary": "go test"})
	e := ev(event.KindToolPre, string(payload))
	r := New(Options{HashKey: testKey})
	b.SetBytes(int64(len(payload)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, res := r.Event(e); res.Failed {
			b.Fatal("failed")
		}
	}
}

// BenchmarkEventTypical: a typical tool.pre (a short Bash command).
func BenchmarkEventTypical(b *testing.B) {
	e := ev(event.KindToolPre, `{"tool":"Bash","call_id":"toolu_01","summary":"go test ./...","input":{"command":"go test ./...","description":"Run tests"},"input_hash":"ab","input_len":60}`)
	r := New(Options{})
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		r.Event(e)
	}
}
