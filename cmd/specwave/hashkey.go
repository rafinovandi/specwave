package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

// hashKeyBytes is the size of the per-store HMAC-SHA-256 content-hash key
// (ARCHITECTURE §9; claudecode.MinHashKey).
const hashKeyBytes = 32

// loadHashKey returns the project's content-hash key from
// .specwave/run/hash_key, creating it on first use: 32 bytes from
// crypto/rand, stored as 64 hex digits and a newline in a 0600 file inside
// the 0700 run directory. The key is kept across restarts, so hashes stay
// comparable within the store (user decision 2026-11-28). It is never
// logged, printed, or exported, and stop never removes it.
//
// A file that is not private (symlink, foreign owner, hard link, group or
// other bits) is refused with an error and left alone; the caller then runs
// without a key, which means no hashes at all (fail closed). A private file
// whose content is not a key is replaced with a new one, which only makes
// older hashes incomparable; replaced reports that.
func loadHashKey(path string) (key []byte, replaced bool, err error) {
	return loadHashKeyOnce(path, true)
}

func loadHashKeyOnce(path string, retry bool) (key []byte, replaced bool, err error) {
	data, err := readPrivateFile(path, 2*hashKeyBytes+16)
	switch {
	case err == nil:
		if k, ok := parseHashKey(data); ok {
			return k, false, nil
		}
		replaced = true
	case !errors.Is(err, fs.ErrNotExist):
		return nil, false, fmt.Errorf("hash key %s not usable: %w", path, err)
	}
	key = make([]byte, hashKeyBytes)
	if _, err := rand.Read(key); err != nil {
		return nil, false, fmt.Errorf("generate hash key: %w", err)
	}
	text := []byte(hex.EncodeToString(key) + "\n")
	if replaced {
		err = writeFileAtomic(path, text)
	} else {
		err = createExclusive(path, text)
		if errors.Is(err, fs.ErrExist) && retry {
			// Another start created it between the read and here: use theirs.
			return loadHashKeyOnce(path, false)
		}
	}
	if err != nil {
		return nil, false, err
	}
	return key, replaced, nil
}

func parseHashKey(data []byte) ([]byte, bool) {
	s := strings.TrimSpace(string(data))
	if len(s) != 2*hashKeyBytes {
		return nil, false
	}
	k, err := hex.DecodeString(s)
	if err != nil {
		return nil, false
	}
	return k, true
}

// createExclusive creates path with mode 0600 and data, failing with
// fs.ErrExist when it is already there.
func createExclusive(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fileMode)
	if err != nil {
		return err
	}
	if err := f.Chmod(fileMode); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return fmt.Errorf("chmod %s: %w", path, err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return fmt.Errorf("write %s: %w", path, err)
	}
	return f.Close()
}
