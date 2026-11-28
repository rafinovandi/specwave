package brand

import (
	"strings"
	"testing"
)

func TestNames(t *testing.T) {
	tests := []struct {
		name  string
		value string
		check func(string) bool
	}{
		{"Name is lowercase and non-empty", Name, func(s string) bool { return s != "" && s == strings.ToLower(s) }},
		{"Name has no path separators or spaces", Name, func(s string) bool { return !strings.ContainsAny(s, `/\ `) }},
		{"DirName is a dot directory of Name", DirName, func(s string) bool { return s == "."+Name }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !tt.check(tt.value) {
				t.Errorf("unexpected value %q", tt.value)
			}
		})
	}
}
