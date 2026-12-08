//go:build js && wasm

package web

import (
	"testing"
	"time"

	"github.com/0magnet/websh/shell"
)

// Tab completion reads a directory, and on the page's jsfs that read finishes
// on a later JS callback. Run on the callback that delivered the key, it never
// finished and the page froze. Typing must be taken at once, and what follows
// the Tab must land after the completion.
func TestEditorTabDoesNotBlockTyping(t *testing.T) {
	release := make(chan struct{})
	submitted := make(chan string, 1)
	s := &Session{typed: newEditorQueue()}
	s.Editor = &shell.LineEditor{
		Echo:   func(string) {},
		Submit: func(l string) { submitted <- l },
		Complete: func(word string, _ bool) []string {
			<-release // the directory read, waiting on the event loop
			return []string{"/opt/"}
		},
	}
	go s.editorLoop()
	defer s.typed.close()

	taken := make(chan struct{})
	go func() {
		s.editorInput("ls /o")
		s.editorInput("\t")
		s.editorInput("x\r")
		close(taken)
	}()
	select {
	case <-taken:
	case <-time.After(5 * time.Second):
		t.Fatal("typing blocked on a completion that was still waiting")
	}
	close(release)
	select {
	case got := <-submitted:
		if got != "ls /opt/x" {
			t.Errorf("submitted %q, want %q", got, "ls /opt/x")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the line was never submitted")
	}
}
