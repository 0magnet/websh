package shell

import "testing"

func TestAppletsText(t *testing.T) {
	cases := []struct{ script, want string }{
		{"seq 5 | tail -n +4", "4\n5\n"},
		{"printf abcdef | head -c 2", "ab"},
		{"seq 5 | head -2", "1\n2\n"},
		{"printf 'a\\nb\\n' > f; wc -l f", "2 f\n"},
		{"echo 'a(b)' | grep 'a(b)'", "a(b)\n"},
		{"echo 'x1y22z' | grep -oE '[0-9]+'", "1\n22\n"},
		{"mkdir -p d/e; echo hit > d/e/f; echo miss > d/g; grep -r hit d", "d/e/f:hit\n"},
		{"echo hit > a; echo no > b; grep -l hit a b", "a\n"},
		{"printf 'b\\na\\nb\\n' | sort -u", "a\nb\n"},
		{"printf 'a,10\\nb,9\\n' | sort -t, -k2 -n", "b,9\na,10\n"},
		{"printf 'a\\na\\nb\\n' | uniq -d", "a\n"},
		{"echo 'Hello 1' | tr '[:lower:]' '[:upper:]'", "HELLO 1\n"},
		{"echo aaabbb | tr -s ab", "ab\n"},
		{"mkdir -p a/b/c; find a -maxdepth 1", "a\na/b\n"},
		{"basename /a/b/c.txt .txt", "c\n"},
		{"printf 'a b c\\n' | xargs -n 1 echo", "a\nb\nc\n"},
	}
	for _, test := range cases {
		if got := run(t, "cd /tmp", test.script); got != test.want {
			t.Errorf("%s: got %q, want %q", test.script, got, test.want)
		}
	}
}
