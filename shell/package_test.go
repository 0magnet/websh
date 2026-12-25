//go:build !noinstall

package shell

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

// packageTestTar builds a tar of the given members, in order.
func packageTestTar(t *testing.T, members []tar.Header, data map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, h := range members {
		h.Size = int64(len(data[h.Name]))
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(data[h.Name])); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// The tree's entries carry offsets at which the tar holds their bytes, the
// files outside the tree come back whole, and programs are hashed.
func TestPackageTarRead(t *testing.T) {
	long := "usr/lib/go/src/" + strings.Repeat("d", 120) + "/f.go" // a PAX header
	data := map[string]string{
		"usr/lib/go/bin/go":                   "\x00asm go program",
		"usr/lib/go/VERSION":                  "go1.27.4\n",
		long:                                  "package f\n",
		"usr/share/licenses/go/LICENSE":       "BSD\n",
		"usr/lib/go/pkg/tool/js_wasm/compile": "\x00asm compile",
	}
	tb := packageTestTar(t, []tar.Header{
		{Name: "./", Typeflag: tar.TypeDir, Mode: 0o755},
		{Name: "usr/lib/go/", Typeflag: tar.TypeDir, Mode: 0o755},
		{Name: "usr/lib/go/bin/go", Typeflag: tar.TypeReg, Mode: 0o755},
		{Name: "usr/lib/go/VERSION", Typeflag: tar.TypeReg, Mode: 0o644},
		{Name: long, Typeflag: tar.TypeReg, Mode: 0o644},
		{Name: "usr/lib/go/pkg/tool/js_wasm/compile", Typeflag: tar.TypeReg, Mode: 0o755},
		{Name: "usr/bin/go", Typeflag: tar.TypeSymlink, Linkname: "../lib/go/bin/go"},
		{Name: "usr/share/licenses/go/LICENSE", Typeflag: tar.TypeReg, Mode: 0o644},
	}, data)
	got, err := packageTarRead(bytes.NewReader(tb), "go", map[string]string{"go": "usr/lib/go/bin/go"})
	if err != nil {
		t.Fatal(err)
	}
	if got.TarLength != int64(len(tb)) {
		t.Errorf("tar length %d, want %d", got.TarLength, len(tb))
	}
	byPath := map[string]packageTreeEntry{}
	for _, e := range got.Entries {
		byPath[e.Path] = e
		if e.Type != "f" {
			continue
		}
		if b := string(tb[e.Offset : e.Offset+e.Size]); b != data["usr/lib/go/"+e.Path] {
			t.Errorf("%s at offset %d reads %q, want %q", e.Path, e.Offset, b, data["usr/lib/go/"+e.Path])
		}
	}
	if !byPath["bin/go"].Program || !byPath["pkg/tool/js_wasm/compile"].Program || byPath["VERSION"].Program {
		t.Errorf("programs found wrong: %+v", got.Entries)
	}
	if _, ok := byPath[strings.TrimPrefix(long, "usr/lib/go/")]; !ok {
		t.Errorf("the long-named member is missing: %+v", got.Entries)
	}
	if string(got.Files["usr/share/licenses/go/LICENSE"]) != "BSD\n" || len(got.Files) != 1 {
		t.Errorf("files outside the tree: %q", got.Files)
	}
	sum := sha256.Sum256([]byte(data["usr/lib/go/bin/go"]))
	if got.Sums["usr/lib/go/bin/go"] != hex.EncodeToString(sum[:]) {
		t.Errorf("program sum %q", got.Sums["usr/lib/go/bin/go"])
	}
	m := &packageManifest{Files: []string{"usr/lib/go/bin/go", "usr/lib/go/nope"}}
	if missing := packageMissing(m, got); len(missing) != 1 || missing[0] != "usr/lib/go/nope" {
		t.Errorf("missing %q", missing)
	}
}

// An archive that climbs out of its root, puts a large file outside the
// tree, or names a program that is not one is refused.
func TestPackageTarReadRefuses(t *testing.T) {
	cases := map[string]struct {
		h    tar.Header
		data string
	}{
		"escape":     {tar.Header{Name: "usr/lib/go/../../../etc/passwd", Typeflag: tar.TypeReg, Mode: 0o644}, "x"},
		"large":      {tar.Header{Name: "usr/share/big", Typeflag: tar.TypeReg, Mode: 0o644}, strings.Repeat("x", packageSmallFileMax+1)},
		"notprogram": {tar.Header{Name: "usr/lib/go/bin/go", Typeflag: tar.TypeReg, Mode: 0o644}, "\x00asm"},
		"device":     {tar.Header{Name: "usr/lib/go/dev", Typeflag: tar.TypeChar, Mode: 0o644}, ""},
	}
	for name, c := range cases {
		tb := packageTestTar(t, []tar.Header{c.h}, map[string]string{c.h.Name: c.data})
		if _, err := packageTarRead(bytes.NewReader(tb), "go", map[string]string{"go": "usr/lib/go/bin/go"}); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestPackageManifestCheck(t *testing.T) {
	good := packageManifest{Name: "go", Archive: "go.tar.gz", SHA256: strings.Repeat("ab", 32), Programs: map[string]string{"go": "usr/lib/go/bin/go"}}
	if err := packageManifestCheck(&good); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(m *packageManifest){
		"name":    func(m *packageManifest) { m.Name = "../x" },
		"sha":     func(m *packageManifest) { m.SHA256 = "abc" },
		"archive": func(m *packageManifest) { m.Archive = "" },
		"outside": func(m *packageManifest) { m.Programs = map[string]string{"sh": "usr/bin/sh"} },
		"none":    func(m *packageManifest) { m.Programs = nil },
	} {
		m := good
		change(&m)
		if err := packageManifestCheck(&m); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// A package program's link carries its package through a write and a read.
func TestProgramLinkPackage(t *testing.T) {
	l := programLink{URL: "https://x/go.json", SHA256: strings.Repeat("0f", 32), Size: 3, Wasm: 2, Gzip: true, Path: "/usr/lib/go/bin/go", PathSHA256: strings.Repeat("aa", 32), Package: "go"}
	got, ok := programLinkParse([]byte(l.String()))
	if !ok || got != l {
		t.Fatalf("got %+v %v, want %+v", got, ok, l)
	}
}
