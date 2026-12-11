// Command progdemo is the progressive-terminal demo (package progdemo). Run
// it natively with go run ./cmd/progdemo, or build it for js/wasm and run it
// from websh's filesystem.
package main

import (
	"fmt"
	"os"

	"github.com/0magnet/websh/progdemo"
)

func main() {
	// Run returns only when the screen cannot start; quitting exits.
	fmt.Fprintln(os.Stderr, "progdemo:", progdemo.Run())
	os.Exit(1)
}
