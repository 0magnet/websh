//go:build js && wasm

// installdriver runs install, an installed program, and uninstall through a
// shell, as a page would, with downloads answered from memory, and prints
// what each command line wrote.
package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"syscall/js"

	"github.com/0magnet/afero"
	"mvdan.cc/sh/v3/expand"

	"github.com/0magnet/websh/shell"
)

// served answers every request with body, and counts the requests.
type served struct {
	body  []byte
	count int
}

func (s *served) RoundTrip(r *http.Request) (*http.Response, error) {
	s.count++
	if !strings.HasSuffix(r.URL.Path, ".wasm.gz") {
		return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Body: io.NopCloser(strings.NewReader("not a program\n")), Request: r}, nil
	}
	return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Body: io.NopCloser(bytes.NewReader(s.body)), Request: r}, nil
}

func main() {
	child, err := os.ReadFile("/child.wasm")
	if err != nil {
		fmt.Println("read:", err)
		return
	}
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	_, _ = w.Write(child)
	_ = w.Close()
	srv := &served{body: gz.Bytes()}

	var out bytes.Buffer
	var installed string
	s, err := shell.New(afero.NewMemMapFs(), strings.NewReader(""), &out, &out, "PATH=/usr/local/bin:/bin")
	if err != nil {
		fmt.Println("shell:", err)
		return
	}
	s.HTTPClient = func(string, expand.Environ) *http.Client { return &http.Client{Transport: srv} }
	for _, line := range []string{
		"install http://example.invalid/hello.wasm.gz",
		"hello one two",
		"hello again",
		"install -n bad http://example.invalid/hello.wasm.gz sha256=0000000000000000000000000000000000000000000000000000000000000000",
		"install http://example.invalid/missing.txt",
		"install -l",
		"forget",
		"hello refetched",
		"uninstall hello",
		"install -l",
		"hello",
	} {
		out.Reset()
		if line == "forget" {
			// The browser lost the stored program, as clearing site data does.
			sum := regexp.MustCompile(`sha256 ([0-9a-f]{64})`).FindStringSubmatch(installed)
			js.Global().Get("proc").Call("storeRemove", "sha256:"+sum[1])
			fmt.Printf("$ forget\n")
			continue
		}
		_, _ = s.Run(context.Background(), line)
		if strings.HasPrefix(line, "install http://example.invalid/hello") {
			installed = out.String()
		}
		fmt.Printf("$ %s\n%s", line, out.String())
	}
	fmt.Printf("downloads=%d\n", srv.count)
}
