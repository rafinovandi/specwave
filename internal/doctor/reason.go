package doctor

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// maxShownName is the most characters of a name a reason shows: the
// longest real runtime path, .specwave/sessions/ (19) plus a 128-character
// session id plus /events.jsonl (13). A shown name is therefore at most
// maxShownName+5 characters: two quotes and "...".
const maxShownName = 160

// shownName returns how a reason shows the entry rel, a path relative to
// the project directory (SEC-05, FR-05). Names under .specwave/ come from a
// cloned repository, so a reason must never print one in a form that a
// terminal reads or that a reader could take for the fix line.
//
// A name that printableName accepts (the fix's allowlist), with no space
// and at most maxShownName characters, is shown as it is: this is every
// real runtime path. Any other name is shown double-quoted with every space
// as \x20 and every ", \, control, and non-ASCII character escaped as
// strconv.QuoteToASCII escapes it (a byte that is not UTF-8 as \xXX), so it
// holds printable ASCII only and no space. Uncut, strconv.Unquote gives the
// exact name back. A body longer than maxShownName is cut before the escape
// that would pass it, never inside one, and "..." follows the closing
// quote.
func shownName(rel string) string {
	if len(rel) <= maxShownName && printableName(rel) && !strings.Contains(rel, " ") {
		return rel
	}
	return quotedName(rel)
}

// quotedName is the escaped, double-quoted form of shownName, with no bare
// case.
func quotedName(s string) string {
	body, cut := escapeName(s, maxShownName)
	if cut {
		return `"` + body + `"...`
	}
	return `"` + body + `"`
}

// escapeName escapes s one rune at a time (an invalid UTF-8 byte is one
// unit) and stops before the unit that would take the result past limit
// characters, reporting that it cut.
func escapeName(s string, limit int) (body string, cut bool) {
	var b strings.Builder
	for i := 0; i < len(s); {
		_, size := utf8.DecodeRuneInString(s[i:])
		unit := s[i : i+size]
		var esc string
		if unit == " " {
			esc = `\x20`
		} else {
			q := strconv.QuoteToASCII(unit)
			esc = q[1 : len(q)-1]
		}
		if b.Len()+len(esc) > limit {
			return b.String(), true
		}
		b.WriteString(esc)
		i += size
	}
	return b.String(), false
}

// causeText returns the cause of a walk or Lstat error without the path it
// names: for an *fs.PathError (also wrapped, also nested) its innermost
// error. The OS writes that text (for example "permission denied"), so it
// is shown as it is when it is printable ASCII; any other text, and any
// error that is not an *fs.PathError, is shown in the escaped form of
// shownName with no bare case.
func causeText(err error) string {
	if err == nil {
		return ""
	}
	var pe *fs.PathError
	if !errors.As(err, &pe) {
		return quotedName(err.Error())
	}
	for pe.Err != nil {
		var inner *fs.PathError
		if !errors.As(pe.Err, &inner) {
			break
		}
		pe = inner
	}
	if pe.Err == nil {
		return quotedName("")
	}
	cause := pe.Err.Error()
	if !plainCause(cause) {
		return quotedName(cause)
	}
	return cause
}

// plainCause reports whether an OS error text is non-empty printable ASCII
// with no run of two spaces and no space at either end, so it can be shown
// unescaped after ": " without making a run of spaces.
func plainCause(s string) bool {
	if s == "" || len(s) > maxShownName || strings.Contains(s, "  ") || s[0] == ' ' || s[len(s)-1] == ' ' {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7e {
			return false
		}
	}
	return true
}

// causeHidden stands for an error cause doctor does not print: one of
// unknown shape, whose text may hold a path or a part of the project
// directory's name.
const causeHidden = "the cause is not shown, as it could name a path"

// Fixed causes for a server record that is not valid JSON, or holds a value
// of the wrong type or form. The decoder's own text would quote the file.
const (
	causeNotJSON   = "it is not valid JSON"
	causeWrongType = "a field has a value of the wrong type or form"
)

// ErrRecordHost is the cause for a server record whose host the CLI does
// not dial: not a loopback address, the wildcard bind, or an address of
// this machine (ADR-073; NFR-10, SEC-01). Its text never holds the host.
var ErrRecordHost = errors.New("it names a host that is not an address of this machine")

// causeUnchecked is the text of ErrRecordUnchecked.
const causeUnchecked = "this machine's interfaces could not be listed to confirm its address, so it is kept"

// ErrRecordUnchecked is the cause for a server record that names an IP
// literal this machine's interfaces could not be listed to confirm, while
// its pid is a running process of this user (change fix-security-nits,
// design D4; amends ADR-073): serve and stop keep it, so its reason names
// no fix that removes a file. Its text never holds the host.
var ErrRecordUnchecked = errors.New(causeUnchecked)

// RecordUncheckedReason is the server health reason for ErrRecordUnchecked.
// `specwave status` prints it, and serve and stop print it before their
// pointer to doctor, so the three commands name the case alike.
const RecordUncheckedReason = "the server record could not be checked: " + causeUnchecked

// errorCause returns the cause of err, an error about a runtime entry or
// the server record, without the path it names (SEC-05). ErrRecordHost or
// ErrRecordUnchecked anywhere in the chain gives its own fixed text. An *fs.PathError
// anywhere in the chain gives causeText. A JSON or time decoding error
// gives a fixed text. Any other error is shown only by its tail after the
// last ": ", and only when that tail is one of the fixed texts the runtime
// tree check writes (fixedCause); else causeHidden. Nothing of the error's
// own text that a file or a directory name could choose is printed.
func errorCause(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, ErrRecordHost) {
		return ErrRecordHost.Error()
	}
	if errors.Is(err, ErrRecordUnchecked) {
		return causeUnchecked
	}
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return causeText(err)
	}
	var se *json.SyntaxError
	if errors.As(err, &se) {
		return causeNotJSON
	}
	var te *json.UnmarshalTypeError
	var tp *time.ParseError
	if errors.As(err, &te) || errors.As(err, &tp) {
		return causeWrongType
	}
	msg := err.Error()
	if i := strings.LastIndex(msg, ": "); i >= 0 {
		msg = msg[i+2:]
	}
	if fixedCause(msg) {
		return msg
	}
	return causeHidden
}

// Cause returns the cause of err without the path it names, by the same
// rule doctor's reasons use (errorCause), for the lines `specwave status`
// prints (change fix-security-nits, SEC-05).
func Cause(err error) string { return errorCause(err) }

// probeCause returns why a `<tool> --version` probe failed without the
// path of the tool (change fix-security-nits, design D2; SEC-05): the exit
// status or signal of a process that ran, which the standard library
// builds from the process state only; the timeout of RunVersion; else
// errorCause, so a start failure (an *fs.PathError such as "fork/exec
// <path>: permission denied") shows only the OS cause and an error of
// unknown shape shows causeHidden.
func probeCause(err error) string {
	var vt *versionTimeout
	if errors.As(err, &vt) {
		return "did not answer within " + vt.after.String()
	}
	// Any other exit text (none is known) falls to errorCause, which
	// hides it.
	var ee *exec.ExitError
	if errors.As(err, &ee) && plainCause(ee.Error()) {
		return ee.Error()
	}
	return errorCause(err)
}

// fixedCause reports whether tail is one of the texts after the path that
// the runtime tree check in cmd/specwave writes for a refused entry, or
// that the token read of `specwave status` writes for a token file that is
// too large: fixed words, a uid of digits, or a four-digit octal mode.
func fixedCause(tail string) bool {
	switch tail {
	case "it is a symbolic link; remove it and try again",
		"it is not a directory; remove it and try again",
		"it is not a regular file; remove it and try again",
		"it has more than one hard link",
		"it is too large to be a token":
		return true
	}
	if n, ok := strings.CutPrefix(tail, "it is owned by uid "); ok {
		n, ok = strings.CutSuffix(n, ", not by you")
		return ok && digitsIn(n, '9') && len(n) <= 10
	}
	if m, ok := strings.CutPrefix(tail, "its mode "); ok {
		m, ok = strings.CutSuffix(m, " lets other users read or change it")
		return ok && digitsIn(m, '7') && len(m) == 4
	}
	return false
}

// digitsIn reports whether s is non-empty and every byte is a digit from 0
// to top.
func digitsIn(s string, top byte) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > top {
			return false
		}
	}
	return true
}

// refusedReason is the server health reason for a runtime entry that the
// server refuses: the entry's name through shownName and the cause through
// errorCause, so neither the raw name nor the project path is printed.
func refusedReason(e Entry, err error) string {
	if e.Path == "" {
		return "the runtime directory cannot be used: " + errorCause(err)
	}
	return "the runtime directory cannot be used: " + shownName(e.Path) + ": " + errorCause(err)
}

// squeezeSpaces turns every run of white space in s, a space or any other
// Unicode space character such as a no-break space, into one ASCII space.
// runOne applies it to every reason after oneLine has turned each control
// and layout character into a space, so no reason, whatever a probe or a
// file put in it, holds the run of blank columns a wrapped row would need
// to start like a fix line (six spaces, then "fix: "). Fix lines are not
// changed.
func squeezeSpaces(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	prev := false
	for _, r := range s {
		if r == ' ' || unicode.IsSpace(r) || unicode.Is(unicode.Zs, r) {
			if !prev {
				b.WriteByte(' ')
			}
			prev = true
			continue
		}
		prev = false
		b.WriteRune(r)
	}
	return b.String()
}

// projectRelative returns s, a hook wiring source path or warning, with the
// project directory removed where it ends at a path boundary: "<project>"
// followed by a separator loses both, and "<project>" at the end of s
// becomes ".", so a settings file of the project reads as
// .claude/settings.json and the project directory's name, which an
// extracted archive chooses, reaches the hooks reason only as the start of
// another path (SEC-05): a match followed by any other character, such as
// the sibling directory "<project>-claude", is kept as it is. Separators are "/" and, when goos is
// windows, also "\". An empty project, or a project that is a file system
// root, changes nothing.
func projectRelative(project, s string) string {
	if project == "" {
		return s
	}
	p := filepath.Clean(project)
	if filepath.Dir(p) == p {
		return s
	}
	var b strings.Builder
	for {
		i := strings.Index(s, p)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i])
		rest := s[i+len(p):]
		switch {
		case rest == "":
			b.WriteString(".")
			return b.String()
		case pathSep(rest[0]):
			s = rest[1:]
		default:
			// Not a boundary: keep the first byte and look again from the
			// next one, so a match that starts inside this one is found.
			b.WriteString(s[i : i+1])
			s = s[i+1:]
		}
	}
}

// pathSep reports whether c separates path elements: "/" everywhere, and
// "\" when goos is windows.
func pathSep(c byte) bool {
	return c == '/' || (c == '\\' && goos == "windows")
}
