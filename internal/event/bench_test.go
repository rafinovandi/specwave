package event

import (
	"encoding/json"
	"testing"
)

// Budget (design.md): encode and decode under 5 µs per event.

var benchLine = []byte(`{"v":0,"id":"01JDK3W8Q2M7X4T9B6N5R0C1ZA","ts":"2026-11-28T03:14:15.926Z","harness":"claude-code",` +
	`"harness_version":"2.1.332","session_id":"5f0c2a9e-1b7d-4c3e-9a10-2d4e6f8a0b1c","change_id":"add-auth",` +
	`"agent":{"id":"a1cf72e0","type":"backend-engineer","parent_id":"main","parent_source":"inferred","model":"claude-sonnet"},` +
	`"kind":"tool.post","stage":{"id":"apply","status":"running"},` +
	`"payload":{"tool":"Bash","summary":"go test ./...","duration_ms":4180},"raw_ref":"session.jsonl#L4182"}`)

var benchLineExtra = append(append([]byte(nil), benchLine[:len(benchLine)-1]...),
	[]byte(`,"x_future":{"a":[1,2,3]},"x_other":"value"}`)...)

func BenchmarkEncode(b *testing.B) {
	e, err := Decode(benchLine)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := json.Marshal(e); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkEncodeExtra(b *testing.B) {
	e, err := Decode(benchLineExtra)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := json.Marshal(e); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDecode(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := Decode(benchLine); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDecodeExtra(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := Decode(benchLineExtra); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkValidate(b *testing.B) {
	e, err := Decode(benchLine)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := e.Validate(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkNewID(b *testing.B) {
	g := NewGenerator(nil, nil)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = g.New()
	}
}
