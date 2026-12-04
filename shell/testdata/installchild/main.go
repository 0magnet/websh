//go:build js && wasm

// installchild is the program the install test installs: it prints its
// arguments.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Printf("child ran with %q\n", os.Args[1:])
}
