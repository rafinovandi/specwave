package main

import (
	"bufio"
	"context"
	"encoding/csv"
	"fmt"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// portOwner is the process holding a TCP port, as far as the OS will say.
type portOwner struct {
	PID  int
	Name string
}

func (o portOwner) String() string {
	if o.Name == "" {
		return fmt.Sprintf("pid %d", o.PID)
	}
	return fmt.Sprintf("%s (pid %d)", o.Name, o.PID)
}

const ownerLookupTimeout = time.Second

// lookupOwner finds the process listening on port, best effort: lsof on
// Unix (ss as a Linux fallback), netstat and tasklist on Windows. Any failure
// returns ok=false and the caller prints a generic message (design.md).
var lookupOwner = func(ctx context.Context, port int) (portOwner, bool) {
	ctx, cancel := context.WithTimeout(ctx, ownerLookupTimeout)
	defer cancel()
	if runtime.GOOS == "windows" {
		out, err := exec.CommandContext(ctx, "netstat", "-ano", "-p", "TCP").Output()
		if err != nil {
			return portOwner{}, false
		}
		pid, ok := parseNetstatWindows(string(out), port)
		if !ok {
			return portOwner{}, false
		}
		o := portOwner{PID: pid}
		if list, err := exec.CommandContext(ctx, "tasklist", "/FI", fmt.Sprintf("PID eq %d", pid), "/FO", "CSV", "/NH").Output(); err == nil {
			o.Name = parseTasklist(string(list))
		}
		return o, true
	}
	if out, err := exec.CommandContext(ctx, "lsof", "-nP", fmt.Sprintf("-iTCP:%d", port), "-sTCP:LISTEN", "-Fpc").Output(); err == nil {
		if o, ok := parseLsof(string(out)); ok {
			return o, true
		}
	}
	if runtime.GOOS == "linux" {
		if out, err := exec.CommandContext(ctx, "ss", "-Hltnp", fmt.Sprintf("sport = :%d", port)).Output(); err == nil {
			return parseSS(string(out))
		}
	}
	return portOwner{}, false
}

// parseLsof reads `lsof -F pc` output: "p<pid>" then "c<command>" lines.
func parseLsof(out string) (portOwner, bool) {
	var o portOwner
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}
		switch line[0] {
		case 'p':
			if o.PID != 0 {
				return o, true // first process only
			}
			pid, err := strconv.Atoi(line[1:])
			if err != nil || pid <= 0 {
				return portOwner{}, false
			}
			o.PID = pid
		case 'c':
			if o.PID != 0 && o.Name == "" {
				o.Name = line[1:]
			}
		}
	}
	return o, o.PID != 0
}

var ssUsers = regexp.MustCompile(`\(\("([^"]+)",pid=(\d+)`)

// parseSS reads `ss -Hltnp` output: users:(("name",pid=123,fd=3)).
func parseSS(out string) (portOwner, bool) {
	m := ssUsers.FindStringSubmatch(out)
	if m == nil {
		return portOwner{}, false
	}
	pid, err := strconv.Atoi(m[2])
	if err != nil {
		return portOwner{}, false
	}
	return portOwner{PID: pid, Name: m[1]}, true
}

// parseNetstatWindows finds the LISTENING row for port in `netstat -ano`.
func parseNetstatWindows(out string, port int) (int, bool) {
	suffix := ":" + strconv.Itoa(port)
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 5 || !strings.EqualFold(f[0], "TCP") || !strings.HasSuffix(f[1], suffix) || f[3] != "LISTENING" {
			continue
		}
		pid, err := strconv.Atoi(f[len(f)-1])
		if err != nil || pid <= 0 {
			continue
		}
		return pid, true
	}
	return 0, false
}

// parseTasklist returns the image name from `tasklist /FO CSV /NH` output.
func parseTasklist(out string) string {
	rec, err := csv.NewReader(strings.NewReader(out)).Read()
	if err != nil || len(rec) < 2 {
		return ""
	}
	return rec[0]
}
