//go:build !js

package shell

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/0magnet/bottle"
)

// installNodePrelude reads the programs before jsfs replaces node's process
// and fs.
const installNodePrelude = `
const nodefs = require('fs');
const CHILD = new Uint8Array(nodefs.readFileSync(process.env.CHILD_WASM));
const DRIVER = new Uint8Array(nodefs.readFileSync(process.env.DRIVER_WASM));
`

// installNodeScript runs installdriver as a page runs its own program.
const installNodeScript = `
jsfs.writeFile('/child.wasm', CHILD);
(async () => {
	const go = new Go();
	go.argv = ['installdriver'];
	const resume = go._resume.bind(go);
	go._resume = () => { if (!go.exited) { resume(); return; } for (const h of go._scheduledTimeouts.values()) clearTimeout(h); go._scheduledTimeouts.clear(); };
	await go.run(await WebAssembly.instantiate(DRIVER, go.importObject).then((r) => r.instance));
})().catch((e) => { console.log('FAIL ' + (e.stack || e)); });
`

// install fetches a program into bottle's program store and writes a link to
// it; the link runs from the store, the first download only; a wrong sha256
// and a file that is not wasm are refused; uninstall removes the link.
func TestInstallUnderNode(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	dir := t.TempDir()
	build := func(name string) string {
		out := filepath.Join(dir, name+".wasm")
		cmd := exec.Command("go", "build", "-o", out, "./testdata/"+name) //nolint:gosec // a fixed package of this repo
		cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0")
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build %s: %v\n%s", name, err, b)
		}
		return out
	}
	child, driver := build("installchild"), build("installdriver")
	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	wasmExec, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(root)), "lib", "wasm", "wasm_exec.js")) //nolint:gosec // the toolchain's own loader
	if err != nil {
		t.Skip("no wasm_exec.js in this GOROOT:", err)
	}
	var s []byte
	for _, part := range [][]byte{[]byte(installNodePrelude), bottle.JSFS(), wasmExec, bottle.ProcJS(), []byte(installNodeScript)} {
		s = append(append(s, part...), '\n')
	}
	script := filepath.Join(dir, "install.js")
	if err := os.WriteFile(script, s, 0o600); err != nil { //nolint:gosec // a file in the test's temp dir
		t.Fatal(err)
	}
	cmd := exec.Command(node, script) //nolint:gosec // the script this test wrote
	cmd.Env = append(os.Environ(), "CHILD_WASM="+child, "DRIVER_WASM="+driver)
	b, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, b)
	}
	got := string(b)
	for _, want := range []string{
		`(?m)^installed /usr/bin/hello: [0-9.]+ MB, sha256 [0-9a-f]{64}$`,
		`(?m)^the browser has not agreed to keep stored programs`,
		`(?m)^\$ which hello\n/usr/bin/hello$`,
		`(?m)^child ran with \["one" "two"\]$`,
		`(?m)^child ran with \["again"\]$`,
		`(?m)^install: sha256 is [0-9a-f]{64}, want 0{64}$`,
		`(?m)^install: not a wasm program`,
		`(?m)^hello +[0-9.]+ MB  verified +http://example.invalid/hello.wasm.gz$`,
		`(?m)^\$ #mount\nerr=<nil>\n+\$ ls /opt/wasm\nhello\n`,
		`(?m)^child ran with \["mounted"\]$`,
		`(?m)^\$ #forget\nerr=<nil>\n+\$ ls /opt/wasm\n+\$ install -l\nhello +[0-9.]+ MB  fetched on next run`,
		`(?m)^\$ hello refetched\nfetching http://example.invalid/hello.wasm.gz\nchild ran with \["refetched"\]$`,
		`(?m)^hello: CORRUPT, dropped from the store$`,
		`(?m)^\$ hello repaired\nfetching http://example.invalid/hello.wasm.gz\nchild ran with \["repaired"\]$`,
		`(?m)^\$ hello stdin\nchild ran with \["stdin"\]\nstdin: terminal$`,
		`(?m)^\$ echo x \| hello stdin\nchild ran with \["stdin"\]\nstdin: pipe$`,
		`(?m)^\$ uninstall hello\n+\$ install -l\n(oldprog .*\n)?\n*\$ ls /opt/wasm\n+\$ hello\n.*not found`,
		`(?m)^installed /usr/bin/ondisk: [0-9.]+ MB in /disk/ondisk, sha256 [0-9a-f]{64}$`,
		`(?m)^\$ ls -a /disk\n(\.\n\.\.\n)?ondisk\n+\$ ondisk fromdisk`,
		`(?m)^\$ ondisk fromdisk\nchild ran with \["fromdisk"\]$`,
		`(?m)^ondisk +[0-9.]+ MB  on disk, verified +http://example.invalid/hello.wasm.gz$`,
		`(?m)^\$ install -l\n(oldprog .*\n)?ondisk +[0-9.]+ MB  missing, fetched on next run`,
		`(?m)^\$ ondisk gone\nondisk: /disk/ondisk is missing, using the browser store\nfetching http://example.invalid/hello.wasm.gz\n(.*MB\n)?child ran with \["gone"\]$`,
		// A link left in /usr/local/bin was moved to /usr/bin.
		`(?m)^\$ ls /usr/local/bin\n+\$ ls /usr/bin\noldprog\n`,
		// A package: the tree mounted, its file outside the tree written,
		// its program linked and run from the tree.
		`(?m)^fetching greet http://example.invalid/greet-1.0-1-wasm.tar.gz\n(.*MB\n)?installed greet 1.0-1: [0-9.]+ MB, 2 files in /usr/lib/greet, programs greet, sha256 [0-9a-f]{64}$`,
		`(?m)^\$ greet pkg\nchild ran with \["pkg"\]$`,
		`(?m)^\$ ls /usr/lib/greet\nbin/?\nshare/?\n`,
		`(?m)^\$ cat /usr/lib/greet/share/data.txt\ndata in the tree\n`,
		`(?m)^\$ cat /usr/share/licenses/greet/LICENSE\na license\n`,
		`(?m)^greet +[0-9.]+ MB  stored +package greet 1\.0-1 in /usr/lib/greet: greet$`,
		`(?m)^greet +[0-9.]+ MB  on disk, verified, package greet +http://example.invalid/greet.json$`,
		// Cleared from the store and unmounted, as after a reload: the
		// program fetches its package again.
		`(?m)^\$ greet again\npackage greet left the browser store, fetching http://example.invalid/greet.json\nfetching greet .*\n(.*MB\n)?installed greet .*\n(.*\n)?child ran with \["again"\]$`,
		`(?m)^\$ uninstall greet\nremoved greet 1\.0-1: 1 links, 1 files, /usr/lib/greet\n+\$ greet\n.*not found`,
		`(?mi)^\$ ls /usr/lib/greet\n.*(no such|not exist)`,
		`(?mi)^\$ cat /usr/share/licenses/greet/LICENSE\n.*(no such|not exist)`,
		`(?m)^install: manifest names sha256 [0-9a-f]{64}, want 0{64}$`,
		`(?m)^downloads=12$`,
	} {
		if !regexp.MustCompile(want).MatchString(got) {
			t.Errorf("no match for %s in:\n%s", want, got)
		}
	}
	if m := regexp.MustCompile(`(?m)^child size=([0-9]+)$`).FindStringSubmatch(got); m == nil || !strings.Contains(got, "$ wc -c < /opt/wasm/hello\n"+m[1]+"\n") {
		t.Errorf("the mount did not read the whole module:\n%s", got)
	}
}
