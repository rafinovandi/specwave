package main

import (
	"errors"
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
	if host == "" || host == "localhost" {
		return defaultHost, true
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return "", false
	}
	if ip.IsUnspecified() {
		if ip.To4() != nil {
			return defaultHost, true
		}
		return "::1", true
	}
	if !localIP(ip) {
		return "", false
	}
	return ip.String(), true
}

// hostLocal reports whether dialHost accepts the record's host.
func (s serverInfo) hostLocal() bool {
	_, ok := dialHost(s.Host)
	return ok
}

// localIP reports whether ip is a loopback address or an address that one of
// this machine's interfaces holds, link-local excluded: without a zone the
// kernel chooses the interface for a link-local address. A failed interface
// list accepts loopback only.
func localIP(ip net.IP) bool {
	if ip.IsLoopback() {
		return true
	}
	if ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsMulticast() {
		return false
	}
	addrs, err := interfaceAddrs()
	if err != nil {
		return false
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
			return true
		}
	}
	return false
}

// refuseOffMachine is the probe dialer's Control function: it runs after
// any resolution and before connect, and refuses a remote address that is
// not on this machine (design D3), a second check behind dialHost.
func refuseOffMachine(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return errHostNotLocal
	}
	ip := net.ParseIP(host)
	if ip == nil || !localIP(ip) {
		return errHostNotLocal
	}
	return nil
}
