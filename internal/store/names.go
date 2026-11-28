package store

import (
	"strings"

	"github.com/santekno/specwave/internal/event"
)

// validSessionName reports whether id may name a session directory: it
// passes event.ValidIdent and is not a name Windows aliases to another path.
// Windows strips a trailing "." or " " (so "abc." opens "abc") and maps the
// reserved device names CON, PRN, AUX, NUL, COM0-COM9 and LPT0-LPT9 to
// devices in any directory and with any extension ("nul.txt", "Com1.log").
// The rule applies on every OS, so a log written on one system can be
// copied to another.
func validSessionName(id string) bool {
	if !event.ValidIdent(id) || strings.HasSuffix(id, ".") || strings.HasSuffix(id, " ") {
		return false
	}
	return !reservedDeviceName(id)
}

// reservedDeviceName reports whether the part of name before its first "."
// is a Windows device name, ignoring case.
func reservedDeviceName(name string) bool {
	base, _, _ := strings.Cut(name, ".")
	base = strings.ToUpper(strings.TrimRight(base, " "))
	switch base {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	if len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) {
		return base[3] >= '0' && base[3] <= '9'
	}
	return false
}
