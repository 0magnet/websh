//go:build js && wasm

// installdriver runs install, an installed program, the store mount, a
// verify, and uninstall through a shell, as a page would, with downloads
// answered from memory, and prints what each command line wrote.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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

// served answers a .wasm.gz request with body, a .json one with manifest, a
// .tar.gz one with archive and anything else with text, and counts the
// requests.
type served struct {
	body, manifest, archive []byte
	count                   int
}

func (s *served) RoundTrip(r *http.Request) (*http.Response, error) {
	s.count++
	body := io.NopCloser(strings.NewReader("not a program\n"))
	switch {
	case strings.HasSuffix(r.URL.Path, ".wasm.gz"):
		body = io.NopCloser(bytes.NewReader(s.body))
	case strings.HasSuffix(r.URL.Path, ".json"):
		body = io.NopCloser(bytes.NewReader(s.manifest))
	case strings.HasSuffix(r.URL.Path, ".tar.gz"):
		body = io.NopCloser(bytes.NewReader(s.archive))
	}
	return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Body: body, Request: r}, nil
}

// greetPackage is a package named greet whose program is child, as a
// PKGBUILD lays one out, and its manifest.
func greetPackage(child []byte) (manifest, archive []byte) {
	var tb bytes.Buffer
	tw := tar.NewWriter(&tb)
	add := func(name string, mode int64, typ byte, link string, data []byte) {
		_ = tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Typeflag: typ, Linkname: link, Size: int64(len(data))})
		_, _ = tw.Write(data)
	}
	add("usr/lib/greet/", 0o755, tar.TypeDir, "", nil)
	add("usr/lib/greet/bin/greet", 0o755, tar.TypeReg, "", child)
	add("usr/lib/greet/share/data.txt", 0o644, tar.TypeReg, "", []byte("data in the tree\n"))
	add("usr/bin/greet", 0o777, tar.TypeSymlink, "../lib/greet/bin/greet", nil)
	add("usr/share/licenses/greet/LICENSE", 0o644, tar.TypeReg, "", []byte("a license\n"))
	_ = tw.Close()
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	_, _ = w.Write(tb.Bytes())
	_ = w.Close()
	sum := sha256.Sum256(gz.Bytes())
	manifest, _ = json.Marshal(map[string]any{
		"name": "greet", "version": "1.0-1", "archive": "greet-1.0-1-wasm.tar.gz",
		"sha256": hex.EncodeToString(sum[:]), "size": gz.Len(),
		"programs": map[string]string{"greet": "usr/lib/greet/bin/greet"},
		"files":    []string{"usr/bin/greet", "usr/lib/greet/bin/greet", "usr/lib/greet/share/data.txt", "usr/share/licenses/greet/LICENSE"},
	})
	return manifest, gz.Bytes()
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
	srv.manifest, srv.archive = greetPackage(child)
	fmt.Printf("child size=%d\n", len(child))

	// A link where install made them before /usr/bin, moved by the shell.
	_ = os.MkdirAll("/usr/local/bin", 0o755)
	_ = os.WriteFile("/usr/local/bin/oldprog", []byte("#!wasm-url http://example.invalid/old.wasm.gz sha256="+strings.Repeat("ab", 32)+" size=1 wasm=1 gzip=true\n"), 0o755)

	var out bytes.Buffer
	s, err := shell.New(afero.NewOsFs(), strings.NewReader(""), &out, &out, "PATH=/usr/bin:/bin")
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
		"ls /usr/local/bin",
		"ls /usr/bin",
		"install http://example.invalid/greet.json",
		"greet pkg",
		"ls /usr/lib/greet",
		"cat /usr/lib/greet/share/data.txt",
		"cat /usr/share/licenses/greet/LICENSE",
		"install -l --verify",
		"uninstall greet/x",
		"#forgetpkg",
		"greet again",
		"uninstall greet",
		"greet",
		"ls /usr/lib/greet",
		"cat /usr/share/licenses/greet/LICENSE",
		"install http://example.invalid/greet.json sha256=" + strings.Repeat("0", 64),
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
		case "#forgetpkg":
			// A reload after the browser cleared the store: the tree is not
			// mounted and its bytes are gone.
			uerr := proc.StoreTreeUnmount("/usr/lib/greet")
			sum := sha256.Sum256(srv.archive)
			fmt.Printf("$ %s\nerr=%v %v\n", line, uerr, proc.StoreRemove("pkg:sha256:"+hex.EncodeToString(sum[:])))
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
