package stage

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// update rewrites the golden output: go test ./internal/enrich/stage -run Golden -update
var update = flag.Bool("update", false, "rewrite testdata/openspec/stage-detection/*.out.jsonl")

const goldenDir = "../../../testdata/openspec/stage-detection"

// zeroReader gives the id generator fixed entropy so ids are reproducible.
type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 0
	}
	return len(p), nil
}

// TestGoldenFullRun feeds one recorded-shape session, from explore to
// archive, through the detector and compares the stream the pipeline would
// append (each input event followed by what it derived) to the golden file,
// as parsed JSON (ARCHITECTURE §5 compatibility rule).
func TestGoldenFullRun(t *testing.T) {
	in, err := os.ReadFile(filepath.Join(goldenDir, "full-run.in.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	gen := event.NewGenerator(func() time.Time { return time.Date(2026, 11, 30, 3, 15, 0, 0, time.UTC) }, zeroReader{})
	d := New(Options{NewID: gen.New, ReadDir: nilReadDir, Home: "/home/u"})
	defer d.Wait()

	var out bytes.Buffer
	sc := bufio.NewScanner(bytes.NewReader(in))
	sc.Buffer(make([]byte, 0, 64<<10), math.MaxInt32)
	derived := 0
	for sc.Scan() {
		e, err := event.Decode(sc.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		out.Write(sc.Bytes())
		out.WriteByte('\n')
		for _, de := range d.Observe(e) {
			line, err := json.Marshal(de)
			if err != nil {
				t.Fatal(err)
			}
			out.Write(line)
			out.WriteByte('\n')
			derived++
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if derived != 10 {
		t.Errorf("derived %d events, want 10 (8 stage.enter, 1 stage.exit, 1 note)", derived)
	}
	path := filepath.Join(goldenDir, "full-run.out.jsonl")
	if *update {
		if err := os.WriteFile(path, out.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	if !equalJSONLines(t, out.Bytes(), want) {
		t.Errorf("output differs from %s; rerun with -update and review the diff", path)
	}
}

func equalJSONLines(t *testing.T, a, b []byte) bool {
	t.Helper()
	parse := func(data []byte) []any {
		var out []any
		sc := bufio.NewScanner(bytes.NewReader(data))
		sc.Buffer(make([]byte, 0, 64<<10), math.MaxInt32)
		for sc.Scan() {
			var v any
			if err := json.Unmarshal(sc.Bytes(), &v); err != nil {
				t.Fatalf("not JSON: %v: %s", err, sc.Bytes())
			}
			out = append(out, v)
		}
		return out
	}
	return reflect.DeepEqual(parse(a), parse(b))
}
