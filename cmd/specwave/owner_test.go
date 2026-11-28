package main

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"testing"
)

func TestParseLsof(t *testing.T) {
	tests := []struct {
		name   string
		out    string
		want   portOwner
		wantOK bool
	}{
		{"one process", "p37265\ncPython\nf3\n", portOwner{37265, "Python"}, true},
		{"two processes, first wins", "p10\ncnode\nf20\np11\ncother\nf3\n", portOwner{10, "node"}, true},
		{"no command field", "p42\nf3\n", portOwner{PID: 42}, true},
		{"empty", "", portOwner{}, false},
		{"bad pid", "pabc\ncx\n", portOwner{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parseLsof(tt.out)
			if got != tt.want || ok != tt.wantOK {
				t.Errorf("got %+v %v, want %+v %v", got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

func TestParseSS(t *testing.T) {
	got, ok := parseSS(`LISTEN 0      4096       127.0.0.1:4777      0.0.0.0:*    users:(("node",pid=1234,fd=20))` + "\n")
	if !ok || got != (portOwner{1234, "node"}) {
		t.Errorf("got %+v %v", got, ok)
	}
	if _, ok := parseSS("LISTEN 0 4096 127.0.0.1:4777 0.0.0.0:*\n"); ok {
		t.Error("no users field: want not found")
	}
}

func TestParseNetstatWindows(t *testing.T) {
	out := `
Active Connections

  Proto  Local Address          Foreign Address        State           PID
  TCP    0.0.0.0:135            0.0.0.0:0              LISTENING       1000
  TCP    127.0.0.1:47770        0.0.0.0:0              LISTENING       2000
  TCP    127.0.0.1:4777         127.0.0.1:50000        ESTABLISHED     3000
  TCP    127.0.0.1:4777         0.0.0.0:0              LISTENING       4321
`
	tests := []struct {
		port   int
		want   int
		wantOK bool
	}{
		{4777, 4321, true},
		{135, 1000, true},
		{9999, 0, false},
	}
	for _, tt := range tests {
		got, ok := parseNetstatWindows(out, tt.port)
		if got != tt.want || ok != tt.wantOK {
			t.Errorf("port %d: got %d %v, want %d %v", tt.port, got, ok, tt.want, tt.wantOK)
		}
	}
}

func TestParseTasklist(t *testing.T) {
	tests := []struct{ out, want string }{
		{`"node.exe","4321","Console","1","45,000 K"` + "\r\n", "node.exe"},
		{"INFO: No tasks are running which match the specified criteria.\r\n", ""},
		{"", ""},
	}
	for _, tt := range tests {
		if got := parseTasklist(tt.out); got != tt.want {
			t.Errorf("parseTasklist(%q) = %q, want %q", tt.out, got, tt.want)
		}
	}
}

func TestPortOwnerString(t *testing.T) {
	if got := (portOwner{PID: 7}).String(); got != "pid 7" {
		t.Errorf("got %q", got)
	}
	if got := (portOwner{PID: 7, Name: "nginx"}).String(); got != "nginx (pid 7)" {
		t.Errorf("got %q", got)
	}
}

// ownerToolAvailable reports whether this OS has a tool lookupOwner uses.
func ownerToolAvailable() bool {
	switch runtime.GOOS {
	case "windows":
		_, err := exec.LookPath("netstat")
		return err == nil
	case "linux":
		if _, err := exec.LookPath("ss"); err == nil {
			return true
		}
	}
	_, err := exec.LookPath("lsof")
	return err == nil
}

func TestLookupOwnerFindsThisProcess(t *testing.T) {
	if !ownerToolAvailable() {
		t.Skip("no lsof/ss/netstat on this machine")
	}
	_, port := holdPort(t)
	o, ok := lookupOwner(context.Background(), port)
	if !ok {
		t.Skip("owner lookup returned nothing (tool may lack permission)")
	}
	if o.PID != os.Getpid() {
		t.Errorf("owner pid = %d, want this test process %d", o.PID, os.Getpid())
	}
}

func TestLookupOwnerFreePort(t *testing.T) {
	if _, ok := lookupOwner(context.Background(), freePort(t)); ok {
		t.Error("free port: want no owner")
	}
}
