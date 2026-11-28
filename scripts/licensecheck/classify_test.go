package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func templateText(t *testing.T, name string) string {
	t.Helper()
	b, err := templateFS.ReadFile("templates/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(b), "{W:1}", "http")
}

// apacheFull is a complete Apache-2.0 LICENSE as most projects ship it.
func apacheFull(t *testing.T) string {
	return templateText(t, "apache-2.0.txt") + "\n   END OF TERMS AND CONDITIONS\n\n" +
		templateText(t, "apache-2.0-appendix.txt") + "\n   Copyright [yyyy] [name of copyright owner]\n\n" +
		templateText(t, "apache-2.0-header.txt")
}

func TestClassify(t *testing.T) {
	apache := apacheFull(t)
	tests := []struct {
		name      string
		kind      FileKind
		text      string
		licences  []string
		clean     bool
		forbidden bool
	}{
		{name: "MIT", text: fixture(t, "mit.txt"), licences: []string{"MIT"}, clean: true},
		{name: "ISC", text: fixture(t, "isc.txt"), licences: []string{"ISC"}, clean: true},
		{name: "BSD-2-Clause", text: fixture(t, "bsd2.txt"), licences: []string{"BSD-2-Clause"}, clean: true},
		{name: "BSD-3-Clause (Go)", text: fixture(t, "go-bsd3.txt"), licences: []string{"BSD-3-Clause"}, clean: true},
		{name: "Apache-2.0 full", text: apache, licences: []string{"Apache-2.0"}, clean: true},
		{name: "Apache-2.0 without END line", text: strings.Replace(apache, "END OF TERMS AND CONDITIONS", "", 1),
			licences: []string{"Apache-2.0"}, clean: true},
		{name: "Apache-2.0 without list markers", text: strings.NewReplacer("(a) ", "", "(b) ", "", "(c) ", "", "(d) ", "").Replace(apache),
			licences: []string{"Apache-2.0"}, clean: true},
		{name: "Apache-2.0 header with https", text: "Copyright 2020 Example\n\n" +
			strings.Replace(templateText(t, "apache-2.0-header.txt"), "http://", "https://", 1),
			licences: []string{"Apache-2.0"}, clean: true},
		{name: "Apache-2.0 body edited", text: strings.Replace(apache, "irrevocable", "revocable", 1),
			licences: []string{"Apache-2.0"}, clean: false}, // header still matches; edited body is leftover
		{name: "MIT plus prose (yaml v3)", text: fixture(t, "yaml-v3.txt"), licences: []string{"Apache-2.0", "MIT"}, clean: false},
		{name: "MIT with an added clause (JSON licence)", text: fixture(t, "json.txt"), licences: nil, clean: false},
		{name: "GPL-3.0", text: fixture(t, "gpl3.txt"), licences: nil, clean: false, forbidden: true},
		{name: "MPL-2.0 names the GPL", text: fixture(t, "mpl2.txt"), licences: nil, clean: false, forbidden: true},
		{name: "MIT and GPL in one file", text: fixture(t, "mit.txt") + "\n" + fixture(t, "gpl3.txt"),
			licences: []string{"MIT"}, clean: false, forbidden: true},
		{name: "SPDX allowed", text: "SPDX-License-Identifier: MIT OR Apache-2.0\n", licences: []string{"Apache-2.0", "MIT"}, clean: true},
		{name: "SPDX forbidden", text: "<!-- SPDX-License-Identifier: MIT OR GPL-2.0-only -->\n", licences: []string{"MIT"}, clean: false, forbidden: true},
		{name: "empty", text: "", clean: false},
		{name: "public domain prose", text: "This is free and unencumbered software released into the public domain.\n", clean: false},
		{name: "NOTICE prose", kind: KindNotice, text: "This product includes software developed at Example Corp.\n", clean: true},
		{name: "NOTICE naming LGPL", kind: KindNotice, text: "Portions are under the GNU Lesser General Public License.\n", clean: false, forbidden: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := Classify("LICENSE", tt.kind, tt.text)
			if tt.kind == KindLicence && !reflect.DeepEqual(nonNil(r.Licences), nonNil(tt.licences)) {
				t.Errorf("licences = %v, want %v", r.Licences, tt.licences)
			}
			if r.Clean() != tt.clean {
				t.Errorf("Clean() = %v, want %v (unrecognised %q, forbidden %q)", r.Clean(), tt.clean, r.Unrecognised, r.Forbidden)
			}
			if (len(r.Forbidden) > 0) != tt.forbidden {
				t.Errorf("forbidden = %q, want forbidden %v", r.Forbidden, tt.forbidden)
			}
		})
	}
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func TestClassifyReportsLeftoverLines(t *testing.T) {
	r := Classify("LICENSE", KindLicence, fixture(t, "json.txt"))
	found := false
	for _, u := range r.Unrecognised {
		if strings.Contains(u, "Good, not Evil") {
			found = true
		}
	}
	if !found {
		t.Errorf("unrecognised = %q, want the added clause listed", r.Unrecognised)
	}
}

func TestCopyrightContinuation(t *testing.T) {
	text := "Copyright (c) 2020 Alice Example,\nBob Example and\nCarol Example\n\n" + fixture(t, "mit.txt")
	if r := Classify("LICENSE", KindLicence, text); !r.Clean() {
		t.Errorf("multi-line copyright not accepted: %q", r.Unrecognised)
	}
	text = "Copyright (c) 2020 Alice\nline two\nline three\nline four is too many\n\n" + fixture(t, "mit.txt")
	if r := Classify("LICENSE", KindLicence, text); r.Clean() {
		t.Error("three continuation lines accepted; want at most two")
	}
}

func TestTemplatesParse(t *testing.T) {
	if len(templates) != len(templateFiles) {
		t.Fatalf("loaded %d templates, want %d", len(templates), len(templateFiles))
	}
	for _, tpl := range templates {
		if tpl.spdx != "" && !Allowed[tpl.spdx] {
			t.Errorf("template %s maps to %s, which is not allowed", tpl.name, tpl.spdx)
		}
	}
	if _, err := parseTemplate("bad", "", "{W:3} leading gap"); err == nil {
		t.Error("template starting with a gap accepted")
	}
	if _, err := parseTemplate("bad", "", "word {W:0} word"); err == nil {
		t.Error("zero-width gap accepted")
	}
}

func TestSPDXIDs(t *testing.T) {
	ok, bad := spdxIDs("(MIT OR Apache-2.0) AND BSD-3-Clause */")
	if !reflect.DeepEqual(ok, []string{"MIT", "Apache-2.0", "BSD-3-Clause"}) || len(bad) != 0 {
		t.Errorf("ok=%v bad=%v", ok, bad)
	}
	_, bad = spdxIDs("Apache-2.0 WITH LLVM-exception")
	if !reflect.DeepEqual(bad, []string{"LLVM-exception"}) {
		t.Errorf("bad=%v, want the exception rejected", bad)
	}
}
