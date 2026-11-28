package main

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// maxTokenFile bounds what readTokenFile accepts; a real token is 43 bytes.
const maxTokenFile = 256

// The token file (.specwave/run/token, 0600 inside the 0700 run directory)
// lets a second "serve --open", and the foreground parent of "serve
// --detach --open", rebuild the dashboard link without the token ever
// passing through server.log, argv, or the environment (SEC-02, SEC-05;
// user decision 2026-11-28). server.json keeps only the hash, which is how a
// reader checks the file belongs to the live server.

// writeTokenFile writes token to path atomically with mode 0600.
func writeTokenFile(path, token string) error {
	return writeFileAtomic(path, []byte(token))
}

// readTokenFile returns the token stored at path.
func readTokenFile(path string) (string, error) {
	b, err := readFileChecked(path, maxTokenFile+1)
	if err != nil {
		return "", err
	}
	if len(b) > maxTokenFile {
		return "", fmt.Errorf("%s is too large to be a token", path)
	}
	tok := strings.TrimSpace(string(b))
	if tok == "" {
		return "", fmt.Errorf("%s is empty", path)
	}
	return tok, nil
}

// tokenMatches reports whether token hashes to want (server.json token_hash).
func tokenMatches(token, want string) bool {
	if token == "" || want == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(hashToken(token)), []byte(want)) == 1
}

// tokenForServer reads the token file and checks it against the server's
// recorded hash, so a leftover file from an earlier start is never used.
func tokenForServer(path string, s serverInfo) (string, error) {
	tok, err := readTokenFile(path)
	if err != nil {
		return "", err
	}
	if !tokenMatches(tok, s.TokenHash) {
		return "", errors.New("the token file does not belong to the running server")
	}
	return tok, nil
}

// afterTokenSetAside runs between moving the token file aside and checking
// it. Tests use it to write a successor's file in that window.
var afterTokenSetAside = func() {}

// removeTokenFileIf deletes the token file only if it holds the token whose
// hash is tokenHash, so a stopping server never removes its successor's file.
//
// Reading, comparing, and then removing by name would race with a new
// server writing its own file in between. Instead the file is first renamed
// to a private name, which atomically takes exactly one file; that file is
// checked and unlinked. A file that is not ours is linked back only if the
// name is still free, so a successor's newer file is never overwritten.
func removeTokenFileIf(path, tokenHash string) error {
	// Missing, or not an owned regular file (a symlink, say): not ours to
	// remove, and never something to move around.
	if err := checkPath(path, false); err != nil {
		return nil
	}
	aside, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-remove-*")
	if err != nil {
		return fmt.Errorf("remove %s: %w", path, err)
	}
	tmp := aside.Name()
	_ = aside.Close()
	if err := os.Rename(path, tmp); err != nil {
		_ = os.Remove(tmp)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("remove %s: %w", path, err)
	}
	afterTokenSetAside()
	tok, rerr := readTokenFile(tmp)
	if rerr == nil && tokenMatches(tok, tokenHash) {
		if err := os.Remove(tmp); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove %s: %w", tmp, err)
		}
		return nil
	}
	// Not ours: put it back unless a newer file took the name meanwhile.
	// os.Link fails rather than replacing an existing name.
	if err := os.Link(tmp, path); err != nil && !errors.Is(err, fs.ErrExist) {
		if rerr := os.Rename(tmp, path); rerr != nil {
			return fmt.Errorf("restore %s: %w", path, rerr)
		}
		return nil
	}
	_ = os.Remove(tmp)
	return nil
}

// dashboardLink is the URL that opens the dashboard with the token in the
// fragment, which browsers never send to the server (SEC-02). The host is
// always 127.0.0.1, one of the two Host values the guard accepts.
func dashboardLink(port int, token string) string {
	return "http://" + defaultHost + ":" + strconv.Itoa(port) + "/#token=" + token
}
