// Package forward carries one hook payload from a command hook's stdin to the
// local Specwave server and decides whether the server's answer may be
// printed on the hook's stdout (TRD §7.1, R1; ARCHITECTURE §10).
//
// It is harness-neutral: it knows nothing about hook field names. The
// harness-specific parts (which events the server may hold, which response
// fields are forbidden) come from the adapter through internal/api.
//
// Every function here reports problems as errors; the caller turns every
// error into "print nothing, exit 0" (FR-06, NFR-05).
package forward

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/santekno/specwave/internal/brand"
)

// MaxBytes is the largest payload forwarded and the largest response body
// accepted (SEC-04).
const MaxBytes = 1 << 20

// Host is the only address the forwarder connects to (SEC-01, SEC-04). A host
// found in the runtime file is never used.
const Host = "127.0.0.1"

// HarnessVersionHeader carries the harness version the forwarder learned
// from its environment (FR-14, ADR-033): X-Specwave-Harness-Version. The hook
// handler passes it to the adapter as adapter.Meta.HarnessVersion. HTTP
// hooks never send it.
var HarnessVersionHeader = http.CanonicalHeaderKey("x-" + brand.Name + "-harness-version")

// maxHarnessVersion bounds the header value.
const maxHarnessVersion = 64

// ErrTooLarge reports a payload or response body over MaxBytes.
var ErrTooLarge = errors.New("larger than 1 MiB")

// ReadLimited reads r to EOF and returns ErrTooLarge, with no data, when it
// holds more than limit bytes. It reads at most limit+1 bytes.
func ReadLimited(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, ErrTooLarge
	}
	return data, nil
}

// Request is one forwarded hook call.
type Request struct {
	Port    int    // server port from the runtime file
	Path    string // for example /v1/hooks/claude-code
	Payload []byte // sent unchanged
	// UserAgent is sent as the User-Agent header when not empty.
	UserAgent string
	// HarnessVersion is sent as HarnessVersionHeader when it is a short
	// version string (digits and dots, at most 64 bytes); anything else is
	// not sent.
	HarnessVersion string
}

// Post sends req to http://127.0.0.1:<port><path> and returns the response
// body unchanged. It fails on a non-2xx status, a redirect, or a body over
// MaxBytes. The deadline comes from ctx.
func Post(ctx context.Context, req Request) ([]byte, error) {
	if req.Port < 1 || req.Port > 65535 {
		return nil, fmt.Errorf("port %d is out of range 1-65535", req.Port)
	}
	if len(req.Path) == 0 || req.Path[0] != '/' {
		return nil, fmt.Errorf("path %q is not absolute", req.Path)
	}
	u := "http://" + net.JoinHostPort(Host, strconv.Itoa(req.Port)) + req.Path
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(req.Payload))
	if err != nil {
		return nil, err
	}
	hr.Header.Set("Content-Type", "application/json")
	if req.UserAgent != "" {
		hr.Header.Set("User-Agent", req.UserAgent)
	}
	if versionLike(req.HarnessVersion) {
		hr.Header.Set(HarnessVersionHeader, req.HarnessVersion)
	}
	res, err := client.Do(hr)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return nil, fmt.Errorf("status %d", res.StatusCode)
	}
	body, err := ReadLimited(res.Body, MaxBytes)
	if err != nil {
		return nil, fmt.Errorf("response body: %w", err)
	}
	return body, nil
}

// versionLike reports whether v is 1 to maxHarnessVersion digits and dots,
// so it can never break the request's header block.
func versionLike(v string) bool {
	if v == "" || len(v) > maxHarnessVersion {
		return false
	}
	for i := 0; i < len(v); i++ {
		if c := v[i]; c != '.' && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// client never uses a proxy, never follows a redirect (which could carry the
// payload elsewhere), never reuses a connection, and can dial only Host.
var client = &http.Client{
	Transport: &http.Transport{
		Proxy:              nil,
		DialContext:        dialLoopback,
		DisableKeepAlives:  true,
		DisableCompression: true,
	},
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

var dialer = &net.Dialer{Timeout: time.Second}

// dialLoopback refuses any address but Host, whatever the URL said.
func dialLoopback(ctx context.Context, network, addr string) (net.Conn, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if host != Host {
		return nil, fmt.Errorf("refusing to dial %s: only %s is allowed", addr, Host)
	}
	return dialer.DialContext(ctx, "tcp4", addr)
}

// Classify sorts a response body for a command hook's stdout.
//
// An empty body, or one of JSON whitespace only, prints nothing. A body that
// is exactly one JSON object, optionally surrounded by JSON whitespace
// (space, tab, CR, LF), prints unchanged. Anything else is rejected, because
// a harness reads non-JSON stdout as plain text (context for some events) or
// as a hook error.
func Classify(body []byte) (print bool, err error) {
	trimmed := bytes.TrimLeft(body, jsonSpace)
	if len(bytes.TrimRight(trimmed, jsonSpace)) == 0 {
		return false, nil
	}
	if trimmed[0] != '{' || !json.Valid(body) {
		return false, errors.New("response is not empty and not one JSON object")
	}
	return true, nil
}

// jsonSpace is the whitespace JSON allows between tokens (RFC 8259 §2).
const jsonSpace = " \t\r\n"
