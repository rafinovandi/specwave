package web

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"flag"
	"regexp"
	"strings"
	"testing"
)

// The data marker internal/export fills; internal/export cannot be imported
// here (it would not cycle, but web stays free of session code), so the
// literal is repeated and checked against the template.
const exportDataMarker = "__SPECWAVE_EXPORT_DATA__"

var (
	scriptRE  = regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script>`)
	styleRE   = regexp.MustCompile(`(?is)<style\b[^>]*>(.*?)</style>`)
	cspMetaRE = regexp.MustCompile(`(?i)<meta\s+http-equiv="Content-Security-Policy"\s+content="([^"]*)"`)
	dataType  = regexp.MustCompile(`(?i)\btype\s*=\s*["']?application/json`)
)

// requireBuiltExport turns "only the placeholder was seen" into a failure:
// `make test-built` and CI pass it after the web build, so the check that
// matters (one executable script, a matching CSP hash) cannot silently fall
// back to the committed placeholder. Without the flag the test still passes on
// the placeholder, so `go test ./...` works on a checkout without Node.
var requireBuiltExport = flag.Bool("require-built-export", false,
	"fail TestExportTemplate unless the built export page (pnpm --dir web build) is embedded")

func cspHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
}

// session-export › Strict policy in the exported page (SEC-08, ADR-061),
// task 2.1: the template has exactly one executable script, the CSP meta
// tag allows exactly that script by hash and no other script source, styles
// are allowed by hash, and the data marker appears once.
func TestExportTemplate(t *testing.T) {
	tmpl, built := ExportTemplate()
	if *requireBuiltExport && !built {
		t.Fatal("export bundle not built: run pnpm --dir web build")
	}
	if c := bytes.Count(tmpl, []byte(exportDataMarker)); c != 1 {
		t.Fatalf("data marker appears %d times, want 1", c)
	}
	m := cspMetaRE.FindSubmatch(tmpl)
	if m == nil {
		t.Fatal("no Content-Security-Policy meta tag")
	}
	policy := string(m[1])
	if !strings.HasPrefix(policy, "default-src 'none'") {
		t.Errorf("policy %q must start from default-src 'none'", policy)
	}
	for _, bad := range []string{"unsafe-inline", "unsafe-eval", "http:", "https:", "*", "'self'"} {
		if strings.Contains(policy, bad) {
			t.Errorf("policy %q allows %s", policy, bad)
		}
	}
	var exec []string
	for _, s := range scriptRE.FindAllSubmatch(tmpl, -1) {
		if !dataType.Match(s[1]) {
			exec = append(exec, string(s[2]))
		}
	}
	directive := func(name string) (string, bool) {
		for _, d := range strings.Split(policy, ";") {
			d = strings.TrimSpace(d)
			if v, ok := strings.CutPrefix(d, name+" "); ok {
				return v, true
			}
		}
		return "", false
	}
	if !built {
		// The placeholder: no script at all, and no script source.
		if len(exec) != 0 {
			t.Errorf("placeholder has %d executable scripts, want 0", len(exec))
		}
		if _, ok := directive("script-src"); ok {
			t.Errorf("placeholder policy %q has a script-src", policy)
		}
		t.Log("export bundle not built; checked the placeholder (run pnpm --dir web build for the full check)")
		return
	}
	t.Log("checked the built export page")
	if len(exec) != 1 {
		t.Fatalf("built export has %d executable scripts, want exactly 1", len(exec))
	}
	if got, _ := directive("script-src"); got != cspHash(exec[0]) {
		t.Errorf("script-src = %q, want exactly %s", got, cspHash(exec[0]))
	}
	styles, _ := directive("style-src")
	for _, s := range styleRE.FindAllSubmatch(tmpl, -1) {
		if !strings.Contains(styles, cspHash(string(s[1]))) {
			t.Error("an inline <style> is not allowed by its hash")
		}
	}
	if bytes.Contains(tmpl, []byte("\r")) {
		t.Error("template holds a carriage return; the HTML parser rewrites it and the hash would not match")
	}
}

// The export template is never served as a dashboard file.
func TestExportTemplateNotServed(t *testing.T) {
	fsys, _ := Assets()
	for _, name := range []string{"export.html", "export/dist/export.html", "export/placeholder/export.html"} {
		if _, ok := etags(fsys)[name]; ok {
			t.Errorf("%s is served by the dashboard handler", name)
		}
	}
}
