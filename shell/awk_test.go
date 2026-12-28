//go:build unix

package shell

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAwkStaysInTheShellsFiles(t *testing.T) {
	dir := t.TempDir()
	secret := filepath.Join(dir, "secret")
	if err := os.WriteFile(secret, []byte("hostfile\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	made := filepath.Join(dir, "made")
	t.Setenv("WEBSH_AWK_HOST", "hostvariable")
	for name, program := range map[string]string{
		"getline":  `BEGIN { getline x < "` + secret + `"; print x }`,
		"argv":     `BEGIN { ARGV[1] = "` + secret + `"; ARGC = 2 } { print }`,
		"write":    `BEGIN { print "x" > "` + made + `" }`,
		"append":   `BEGIN { print "x" >> "` + made + `" }`,
		"system":   `BEGIN { system("echo x > ` + made + `") }`,
		"pipe out": `BEGIN { print "x" | "cat > ` + made + `" }`,
		"pipe in":  `BEGIN { "cat ` + secret + `" | getline x; print x }`,
		"environ":  `BEGIN { print ENVIRON["WEBSH_AWK_HOST"] }`,
	} {
		out := run(t, "awk '"+program+"'")
		if strings.Contains(out, "host") && !strings.Contains(out, "can't") {
			t.Errorf("%s: got %q", name, out)
		}
		if _, err := os.Stat(made); err == nil {
			t.Errorf("%s: wrote a file of the OS", name)
			os.Remove(made) //nolint:errcheck,gosec
		}
	}
}

func TestAwkInTheShell(t *testing.T) {
	if got := run(t, "echo 'a b' > f", "awk '{ print $2 }' f", "echo 'c d' | awk '{ print $1 }'"); got != "b\nc\n" {
		t.Errorf("files and pipes: got %q", got)
	}
	if got := run(t, "export V=shell", `awk 'BEGIN { print ENVIRON["V"] }'`); got != "shell\n" {
		t.Errorf("exported variable: got %q", got)
	}
	if got, code := runOS(t, `awk 'BEGIN { system("echo ran") }'`); got != "ran\n" || code != 0 {
		t.Errorf("a shell on the OS: got %q, %d", got, code)
	}
}
