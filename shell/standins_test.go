package shell

import (
	"context"
	"strings"
	"testing"
)

func TestHistoryStandIn(t *testing.T) {
	var out strings.Builder
	sh, err := New(nil, strings.NewReader(""), &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := sh.Run(ctx, "history"); err == nil || !strings.Contains(out.String(), "no history list") {
		t.Fatalf("history with no list: err %v, out %q", err, out.String())
	}
	list := []string{"ls", "echo a", "history"}
	if err := sh.UseHistory(func() []string { return list }, func() { list = nil }); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if _, err := sh.Run(ctx, "history 2 | cat"); err != nil {
		t.Fatal(err)
	}
	if want := "    2  echo a\n    3  history\n"; out.String() != want {
		t.Fatalf("history 2 = %q, want %q", out.String(), want)
	}
	if _, err := sh.Run(ctx, "history -c"); err != nil || list != nil {
		t.Fatalf("history -c: err %v, list %q", err, list)
	}
}

func TestCompgenStandIn(t *testing.T) {
	for _, tc := range []struct {
		line, want string
	}{
		{"alias gg=grep gh='git log'; compgen -a g", "gg\ngh\n"},
		{"f1() { :; }; f2() { :; }; compgen -A function f", "f1\nf2\n"},
		{"compgen -b hi", "history\n"},
		{"compgen -b fg", "fg\n"},
		{"compgen -k whi", "while\n"},
		{"FOOBAR=1; export FOOBAZ=2; compgen -v FOOBA", "FOOBAR\nFOOBAZ\n"},
		{"FOOBAR=1; export FOOBAZ=2; compgen -e FOOBA", "FOOBAZ\n"},
		{"compgen -W 'one two three' t", "two\nthree\n"},
		{"compgen -P '<' -S '>' -W 'a b' a", "<a>\n"},
		{"mkdir -p d1/sub; touch d1/x d1/.h; compgen -f d1/", "d1/sub\nd1/x\n"},
		{"mkdir -p d1/sub; touch d1/x; compgen -d d1/", "d1/sub\n"},
		{"compgen -c ech", "echo\n"},
		{"compgen -A signal SIGTER", "SIGTERM\n"},
		{"compgen -W 'a b' zz; echo $?", "1\n"},
		{"compgen -W 'it'\"'\"'s' it", "it's\n"},
		{"builtin compgen -W x x", "x\n"},
	} {
		if got := run(t, tc.line); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.line, got, tc.want)
		}
	}
}

func TestJobControlStandIns(t *testing.T) {
	if got := run(t, "(exit 3) &", "fg %1; echo $?"); got != "3\n" {
		t.Errorf("fg: got %q, want the job's status", got)
	}
	if got := run(t, "sleep 30 &", "bg; echo $?", "kill %1; wait"); !strings.Contains(got, "[1]+") || !strings.Contains(got, "sleep 30 &") || !strings.HasSuffix(got, "0\n") {
		t.Errorf("bg: got %q", got)
	}
	if got := run(t, "fg; echo $?"); !strings.Contains(got, "no such job") || strings.HasSuffix(got, "\n0\n") {
		t.Errorf("fg with no job: got %q", got)
	}
}

func TestLogoutEndsTheSession(t *testing.T) {
	var out strings.Builder
	sh, err := New(nil, strings.NewReader(""), &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = sh.Run(context.Background(), "logout 4") //nolint:errcheck // the status is the point
	if !sh.Exited() {
		t.Fatal("logout did not end the shell")
	}
}
