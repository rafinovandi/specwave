package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// MetaVersion is the version of the meta.json format.
const MetaVersion = 0

// maxMetaBytes caps a meta.json read. The file is a few hundred bytes plus
// at most MaxMetaChanges change ids of up to event.MaxIdentLen bytes each
// (about 33 KiB at worst).
const maxMetaBytes = 64 << 10

// MaxMetaChanges caps Meta.ChangeIDs, matching the projector's MaxChanges:
// change ids past it are not listed.
const MaxMetaChanges = 256

const (
	logName     = "events.jsonl"
	metaName    = "meta.json"
	metaTmpName = "meta.json.tmp"
)

// Meta is the per-session summary kept in meta.json and returned by List.
// Timestamps are the ts of the first and last event in log order, never the
// wall clock.
type Meta struct {
	V              int       `json:"v"`
	SessionID      string    `json:"session_id"`
	Harness        string    `json:"harness,omitempty"`
	HarnessVersion string    `json:"harness_version,omitempty"` // the last non-empty one seen
	SchemaVersion  int       `json:"schema_version"`            // event.SchemaVersion of the writer
	FirstTS        time.Time `json:"first_ts"`
	LastTS         time.Time `json:"last_ts"`
	Events         int       `json:"events"`
	LastID         string    `json:"last_id,omitempty"`
	// ChangeIDs are the distinct non-empty change_id values of the log, in
	// first-seen order, at most MaxMetaChanges; ids that fail
	// event.ValidIdent are left out. /v1/sessions lists them.
	ChangeIDs []string `json:"change_ids,omitempty"`
}

// clone returns m with its own ChangeIDs, so a copy handed out never shares
// the backing array observe appends to.
func (m Meta) clone() Meta {
	if m.ChangeIDs != nil {
		m.ChangeIDs = append([]string(nil), m.ChangeIDs...)
	}
	return m
}

// observe folds one appended or recovered event into m.
func (m *Meta) observe(e event.Event) {
	if m.Events == 0 {
		m.FirstTS = e.TS
	}
	m.Events++
	m.LastTS = e.TS
	m.LastID = e.ID
	if e.Harness != "" {
		m.Harness = e.Harness
	}
	if e.HarnessVersion != "" {
		m.HarnessVersion = e.HarnessVersion
	}
	m.observeChange(e.ChangeID)
}

// observeChange adds id to ChangeIDs when it is new. Most events repeat the
// previous change id, so the last entry is checked first.
func (m *Meta) observeChange(id string) {
	n := len(m.ChangeIDs)
	if id == "" || (n > 0 && m.ChangeIDs[n-1] == id) || n >= MaxMetaChanges || !event.ValidIdent(id) {
		return
	}
	for _, c := range m.ChangeIDs {
		if c == id {
			return
		}
	}
	m.ChangeIDs = append(m.ChangeIDs, id)
}

func newMeta(sessionID string) Meta {
	return Meta{V: MetaVersion, SessionID: sessionID, SchemaVersion: event.SchemaVersion}
}

// readMeta reads dir/meta.json. The file must be a private regular file
// owned by this user (no symlink, one hard link).
func readMeta(dir string) (Meta, error) {
	f, err := openChecked(filepath.Join(dir, metaName), os.O_RDONLY|oNonBlock, 0, false)
	if err != nil {
		return Meta{}, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxMetaBytes+1))
	if err != nil {
		return Meta{}, fmt.Errorf("store: read %s: %w", f.Name(), err)
	}
	if len(b) > maxMetaBytes {
		return Meta{}, fmt.Errorf("store: %s is larger than %d bytes", f.Name(), maxMetaBytes)
	}
	var m Meta
	if err := json.Unmarshal(b, &m); err != nil {
		return Meta{}, fmt.Errorf("store: parse %s: %w", f.Name(), err)
	}
	return m, nil
}

// writeMeta replaces dir/meta.json atomically: a 0600 temporary file created
// with O_EXCL and O_NOFOLLOW, then renamed over the old one (a rename
// replaces a symlink at the target instead of following it). meta.json is a
// cache of the log: OpenSession rebuilds it from the log, so it is not
// fsynced.
func writeMeta(dir string, m Meta) error {
	b, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("store: encode meta: %w", err)
	}
	tmp := filepath.Join(dir, metaTmpName)
	if err := os.Remove(tmp); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("store: remove stale %s: %w", tmp, err)
	}
	f, err := openChecked(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fileMode, false)
	if err != nil {
		return err
	}
	if err := chmodFile(f, tmp, fileMode); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("store: chmod %s: %w", tmp, err)
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("store: write %s: %w", tmp, err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("store: close %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, filepath.Join(dir, metaName)); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("store: replace meta: %w", err)
	}
	return nil
}
