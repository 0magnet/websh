//go:build js && wasm

// installdriver runs install, an installed program, the store mount, a
// verify, and uninstall through a shell, as a page would, with downloads
// answered from memory, and prints what each command line wrote.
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

	"github.com/0magnet/afero"
	"github.com/0magnet/bottle/proc"
	"mvdan.cc/sh/v3/expand"

	"github.com/0magnet/websh/shell"
)

// served answers a .wasm.gz request with body and anything else with text,
// and counts the requests.
type served struct {
	body  []byte
	count int
}

func (s *served) RoundTrip(r *http.Request) (*http.Response, error) {
	s.count++
	body := io.NopCloser(strings.NewReader("not a program\n"))
	if strings.HasSuffix(r.URL.Path, ".wasm.gz") {
		body = io.NopCloser(bytes.NewReader(s.body))
	}
	return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Body: body, Request: r}, nil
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
	fmt.Printf("child size=%d\n", len(child))

	var out bytes.Buffer
	s, err := shell.New(afero.NewOsFs(), strings.NewReader(""), &out, &out, "PATH=/usr/local/bin:/bin")
	if err != nil {
		fmt.Println("shell:", err)
		return
	}
	s.HTTPClient = func(string, expand.Environ) *http.Client { return &http.Client{Transport: srv} }
	var key string
	for _, line := range []string{
		"install http://example.invalid/hello.wasm.gz",
		"which hello",
		"hello one two",
		"hello again",
		"install -n bad http://example.invalid/hello.wasm.gz sha256=0000000000000000000000000000000000000000000000000000000000000000",
		"install http://example.invalid/missing.txt",
		"install -l --verify",
		"#mount",
		"ls /opt/wasm",
		"wc -c < /opt/wasm/hello",
		"/opt/wasm/hello mounted",
		"#forget",
		"ls /opt/wasm",
		"install -l",
		"hello refetched",
		"#corrupt",
		"install --verify hello",
		"hello repaired",
		"#tty",
		"hello stdin",
		"echo x | hello stdin",
		"uninstall hello",
		"install -l",
		"ls /opt/wasm",
		"hello",
		"mkdir -p /disk",
		"install -d /disk -n ondisk http://example.invalid/hello.wasm.gz",
		"ls -a /disk",
		"ondisk fromdisk",
		"install -l --verify",
		"rm /disk/ondisk",
		"install -l",
		"ondisk gone",
		"uninstall ondisk",
	} {
		out.Reset()
		switch line {
		case "#mount":
			fmt.Printf("$ %s\nerr=%v\n", line, proc.StoreMount("/opt/wasm"))
			continue
		case "#forget":
			// The browser lost the stored program, as clearing site data does.
			fmt.Printf("$ %s\nerr=%v\n", line, proc.StoreRemove(key))
			continue
		case "#corrupt":
			// Other bytes under the program's key.
			_, err := proc.StorePut(key, strings.NewReader("junk"), false)
			fmt.Printf("$ %s\nerr=%v\n", line, err)
			continue
		case "#tty":
			// From here the output is the terminal, so programs get a tty.
			s.Size = func() (int, int) { return 80, 24 }
			s.IsTerminal = func(w io.Writer) bool { return w == io.Writer(&out) }
			fmt.Printf("$ %s\n", line)
			continue
		}
		_, _ = s.Run(context.Background(), line)
		if m := regexp.MustCompile(`sha256 ([0-9a-f]{64})`).FindStringSubmatch(out.String()); m != nil && key == "" {
			key = "sha256:" + m[1]
		}
		fmt.Printf("$ %s\n%s", line, out.String())
	}
	fmt.Printf("downloads=%d\n", srv.count)
}
