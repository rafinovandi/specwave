// Command fakebin stands in for a released binary in the launcher tests.
//
// "version" prints the same first two fields as the real binary's version
// line. Any other invocation records its arguments and working directory in
// $PLUGINTEST_FAKE_LOG (plus all of stdin for "hook", like the real
// forwarder), prints a marker on stdout, and exits with $PLUGINTEST_FAKE_EXIT
// (default 0). A build with -X main.slow=<duration> sleeps that long before
// answering "version", like a hung binary on PATH.
// Name, version, and a filler string (which makes "tampered" builds differ
// byte for byte) are set with -ldflags -X.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"runtime"
	"strconv"
	"time"
)

var (
	name    = "fake"
	version = "0.0.0"
	filler  = ""
	slow    = ""
)

func main() {
	args := os.Args[1:]
	if len(args) == 1 && args[0] == "version" {
		if d, err := time.ParseDuration(slow); err == nil {
			time.Sleep(d)
		}
		fmt.Printf("%s %s (commit fake%s, built -, %s %s/%s)\n", name, version, filler, runtime.Version(), runtime.GOOS, runtime.GOARCH)
		return
	}
	var stdin []byte
	if len(args) > 0 && args[0] == "hook" {
		stdin, _ = io.ReadAll(os.Stdin)
	}
	cwd, _ := os.Getwd()
	if p := os.Getenv("PLUGINTEST_FAKE_LOG"); p != "" {
		f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err == nil {
			line, _ := json.Marshal(map[string]any{"args": args, "version": version, "cwd": cwd, "stdin": string(stdin)})
			_, _ = f.Write(append(line, '\n'))
			_ = f.Close()
		}
	}
	fmt.Println("fakebin ran")
	code, _ := strconv.Atoi(os.Getenv("PLUGINTEST_FAKE_EXIT"))
	os.Exit(code)
}
