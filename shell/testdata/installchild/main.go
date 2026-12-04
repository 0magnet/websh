//go:build js && wasm

// installchild is the program the install test installs: it prints its
// arguments, and with "stdin" what fstat says its stdin is.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Printf("child ran with %q\n", os.Args[1:])
	if len(os.Args) > 1 && os.Args[1] == "stdin" {
		fi, err := os.Stdin.Stat()
		switch {
		case err != nil:
			fmt.Println("stdin:", err)
		case fi.Mode()&os.ModeCharDevice != 0:
			fmt.Println("stdin: terminal")
		case fi.Mode()&os.ModeNamedPipe != 0:
			fmt.Println("stdin: pipe")
		default:
			fmt.Println("stdin:", fi.Mode())
		}
	}
}
