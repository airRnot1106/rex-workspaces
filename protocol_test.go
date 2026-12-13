package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite testdata/protocol.golden")

func TestProtocol(t *testing.T) {
	call := func(args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := run(args, &stdout, &stderr)
		return code, stdout.String(), stderr.String()
	}

	// The same number: the command runs as without it
	if code, out, _ := call("--protocol", "1", "version"); code != 0 || !strings.HasPrefix(out, "rex-workspaces ") {
		t.Errorf("--protocol 1 version: exit %d, %q", code, out)
	}
	// Another number: refused before a command or flag this CLI doesn't know
	for _, args := range [][]string{
		{"--protocol", "2", "version"},
		{"--protocol", "2", "list", "--not-a-flag"},
		{"--protocol", "2", "not-a-command"},
		{"--protocol", "0", "list"},
	} {
		code, _, errs := call(args...)
		if code != exitProto || !strings.Contains(errs, "speaks protocol 1") {
			t.Errorf("%v: exit %d, %q", args, code, errs)
		}
	}
	// Without a command
	if code, _, _ := call("--protocol", "1"); code != exitUsage {
		t.Errorf("--protocol 1: exit %d", code)
	}
	// Without --protocol: not checked, as the watcher and the plugin of
	// v0.1.0 call it
	if code, _, _ := call("version"); code != 0 {
		t.Errorf("version: exit %d", code)
	}
}

// What the plugin relies on, as far as it can be listed: the commands, their
// flags and the exit codes. A change here is a reminder to think about raising
// protocol, not proof that it needs to be, nor that nothing else changed: what
// the commands print and what they mean are not listed. Rewrite it with
// go test -run TestProtocolGolden -update.
func TestProtocolGolden(t *testing.T) {
	var b strings.Builder
	fmt.Fprintf(&b, "protocol %d\n\ncommands:\n", protocol)
	_, list, _ := strings.Cut(usage, "Commands:\n")
	list, _, _ = strings.Cut(list, "\n\n")
	for line := range strings.SplitSeq(list, "\n") {
		fmt.Fprintf(&b, "  %s\n", strings.Fields(line)[0])
	}

	// Every command shares one set of flags
	var stderr bytes.Buffer
	if code := run([]string{"list", "-h"}, &bytes.Buffer{}, &stderr); code != 0 {
		t.Fatalf("list -h: exit %d", code)
	}
	b.WriteString("\nflags:\n")
	for _, m := range regexp.MustCompile(`(?m)^  -(\S+)`).FindAllStringSubmatch(stderr.String(), -1) {
		fmt.Fprintf(&b, "  -%s\n", m[1])
	}

	b.WriteString("\nexit codes:\n")
	for _, c := range []struct {
		code int
		name string
	}{
		{exitError, "error"}, {exitUsage, "usage"}, {exitTaken, "taken"},
		{exitBusy, "busy"}, {exitNotOur, "not ours"}, {exitProto, "protocol"},
	} {
		fmt.Fprintf(&b, "  %d %s\n", c.code, c.name)
	}

	path := filepath.Join("testdata", "protocol.golden")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if b.String() != string(want) {
		t.Errorf("the commands, flags or exit codes changed; if the plugin sees the change, raise protocol, "+
			"then rewrite %s with -update.\ngot:\n%s\nwant:\n%s", path, b.String(), want)
	}
}
