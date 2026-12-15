//go:build unix

package console

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A line typed in one session comes back with Up in the next.
func TestHistoryKeptAcrossSessions(t *testing.T) {
	home := t.TempDir()
	s := startIn(t, home, 80, "$ ")
	s.send("echo kept-$((2+3))\r")
	s.expect("kept-5")
	s.send("exit\r")
	s.exit()

	s = startIn(t, home, 80, "$ ")
	s.send("\x1b[A\x1b[A\r") // exit, then the echo
	s.expect("kept-5")
}

func TestHistoryFileTrimmed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history")
	var lines []string
	for i := range 25 {
		lines = append(lines, fmt.Sprint("line ", i))
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := historyFile{path: path, size: 10}
	got := h.load()
	if len(got) != 10 || got[0] != "line 15" || got[9] != "line 24" {
		t.Fatalf("loaded %q, want the last 10 lines", got)
	}
	b, err := os.ReadFile(path) //nolint:gosec // the test's own file
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(b), "\n"); n != 10 {
		t.Errorf("the file kept %d lines past twice its size, want 10", n)
	}
	h.add("line 25")
	h.add("two\nlines")
	if got := h.load(); len(got) != 10 || got[9] != "line 25" {
		t.Errorf("after add, loaded %q", got)
	}
}
