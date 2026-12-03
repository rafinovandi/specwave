package web

import (
	"bytes"
	"os"
	"os/exec"
	"testing"
)

// release-artifacts › Only the placeholder was seen (FR-70, SEC-08, ADR-061):
// in strict mode (-require-built-export, `make test-built`) TestExportTemplate
// fails on the placeholder and tells the reader to run the web build; without
// the flag the same test passes, so `go test ./...` keeps working without
// Node. It runs this test binary again for TestExportTemplate alone, so it
// can only run where the placeholder is what is embedded (a checkout without
// the web build, the go.mod minimum Go job); with the bundle built it skips.
func TestExportTemplateStrictModeOnPlaceholder(t *testing.T) {
	if _, built := ExportTemplate(); built {
		t.Skip("export bundle built: the strict run is checked where only the placeholder is embedded")
	}
	if *requireBuiltExport {
		t.Skip("this is already the strict run")
	}
	run := func(args ...string) ([]byte, error) {
		cmd := exec.Command(os.Args[0], append([]string{"-test.run=^TestExportTemplate$", "-test.count=1"}, args...)...)
		return cmd.CombinedOutput()
	}
	out, err := run("-require-built-export")
	if err == nil {
		t.Fatalf("strict run passed on the placeholder:\n%s", out)
	}
	if !bytes.Contains(out, []byte("export bundle not built: run pnpm --dir web build")) {
		t.Fatalf("strict run failed without the build hint (%v):\n%s", err, out)
	}
	if out, err := run(); err != nil {
		t.Fatalf("default run failed on the placeholder: %v\n%s", err, out)
	}
}
