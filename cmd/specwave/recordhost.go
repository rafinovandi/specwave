package main

import (
	"errors"
	"fmt"
	"net"
	"syscall"
)

// The server record's host rule (change fix-doctor-probe-loopback, ADR-073;
// NFR-10, SEC-01). .specwave/run/server.json records the host the server
// bound, and a hand edit or an extracted archive can put any string there.
// The CLI dials a recorded host only when it is an address of this machine,
// and only by its IP literal, so no request and no DNS query ever leaves the
// machine for a record.

// errHostNotLocal is returned for a host that dialHost refuses, before
// anything is dialed. Its text never holds the host.
var errHostNotLocal = errors.New("the server record names a host that is not an address of this machine")

// interfaceAddrs lists this machine's interface addresses. Tests replace it
// so they never depend on the test host's network.
var interfaceAddrs = net.InterfaceAddrs

// errInterfacesUnlisted is returned for a host that is an IP literal of
// the kind this machine's interfaces could hold while the interface list
// cannot be read (change fix-security-nits, design D4): it cannot be
// confirmed, so it is not dialed, and serve and stop keep its record
// instead of judging it stale. It wraps errHostNotLocal, so every check
// for a refused host still holds. Its text never holds the host.
var errInterfacesUnlisted = fmt.Errorf("%w (this machine's interfaces could not be listed to confirm it)", errHostNotLocal)

// dialHost returns the IP literal to dial for a recorded host, and false
// when the host must not be dialed:
//
//   - "", 0.0.0.0, and ::ffff:0.0.0.0 (the wildcard bind) give 127.0.0.1,
//     and :: gives ::1;
//   - exactly "localhost" gives 127.0.0.1, without a resolver;
//   - an IP literal that net.ParseIP accepts and that is loopback, or an
//     address of one of this machine's interfaces that is not link-local,
//     gives its canonical String() form.
//
// Anything else (a name, a bracketed or zoned literal, a literal with a
// port, an octal or hexadecimal form, another machine's address) is
// refused. The result is always an IP literal, never a name.
func dialHost(host string) (string, bool) {
	ip, err := checkHost(host)
	return ip, err == nil
}

// checkHost is dialHost with the reason for a refusal: errInterfacesUnlisted
// when only a failed interface list refused the host, else errHostNotLocal.
func checkHost(host string) (string, error) {
	if host == "" || host == "localhost" {
		return defaultHost, nil
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return "", errHostNotLocal
	}
	if ip.IsUnspecified() {
		if ip.To4() != nil {
			return defaultHost, nil
		}
		return "::1", nil
	}
	ok, err := localIPErr(ip)
	if err != nil {
		return "", errInterfacesUnlisted
	}
	if !ok {
		return "", errHostNotLocal
	}
	return ip.String(), nil
}

// verdict is what the host rule says about a recorded host (design D4).
type verdict int

const (
	// verdictLocal: dialHost accepts the host.
	verdictLocal verdict = iota
	// verdictOff: the host is refused for good: a name or another form
	// that is not a plain IP literal, link-local, multicast, or an
	// address the interface list, read without error, does not hold.
	verdictOff
	// verdictUnknown: an IP literal that is not loopback, link-local,
	// multicast, or the wildcard, while the interface list cannot be
	// read, so it cannot be confirmed either way.
	verdictUnknown
)

// hostVerdict judges a recorded host by the rule of dialHost, telling a
// host refused only because the interface list could not be read
// (verdictUnknown) from one refused for good (verdictOff).
func hostVerdict(host string) verdict {
	_, err := checkHost(host)
	switch {
	case err == nil:
		return verdictLocal
	case errors.Is(err, errInterfacesUnlisted):
		return verdictUnknown
	}
	return verdictOff
}

// localIPErr reports whether ip is a loopback address or an address that one
// of this machine's interfaces holds, link-local excluded: without a zone the
// kernel chooses the interface for a link-local address. When it needs the
// interface list to judge ip and the list cannot be read, it returns false
// and that error (so a failed list accepts loopback only).
func localIPErr(ip net.IP) (bool, error) {
	if ip.IsLoopback() {
		return true, nil
	}
	if ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsMulticast() {
		return false, nil
	}
	addrs, err := interfaceAddrs()
	if err != nil {
		return false, err
	}
	for _, a := range addrs {
		var own net.IP
		switch v := a.(type) {
		case *net.IPNet:
			own = v.IP
		case *net.IPAddr:
			own = v.IP
		}
		if own != nil && own.Equal(ip) {
			return true, nil
		}
	}
	return false, nil
}

// refuseOffMachine is the Control function of the probe dialer and of the
// status session dialer: it runs after any resolution and before connect,
// and refuses a remote address that is not on this machine (design D3), a
// second check behind dialHost. An address it cannot confirm because the
// interface list cannot be read gives errInterfacesUnlisted.
func refuseOffMachine(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return errHostNotLocal
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return errHostNotLocal
	}
	ok, err := localIPErr(ip)
	if err != nil {
		return errInterfacesUnlisted
	}
	if !ok {
		return errHostNotLocal
	}
	return nil
}
