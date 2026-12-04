package shell

import "testing"

func TestProgramLinkRoundTrip(t *testing.T) {
	l := programLink{URL: "http://pk.skynet:8080/crush.wasm.gz", SHA256: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", Size: 34251971, Wasm: 210269173, Gzip: true}
	got, ok := programLinkParse([]byte(l.String() + "anything after the first line\n"))
	if !ok || got != l {
		t.Fatalf("parse(%q) = %+v, %v", l.String(), got, ok)
	}
	if got.programLinkStoreKey() != "sha256:"+l.SHA256 {
		t.Errorf("key %q", got.programLinkStoreKey())
	}
}

func TestProgramLinkParseRefuses(t *testing.T) {
	for _, s := range []string{
		"\x00asm\x01\x00\x00\x00",
		"#!/bin/sh\necho hi\n",
		"#!wasm-url \n",
		"#!wasm-url http://x/y.wasm\n",
		"#!wasm-url http://x/y.wasm sha256=abc\n",
	} {
		if l, ok := programLinkParse([]byte(s)); ok {
			t.Errorf("parse(%q) = %+v, want no link", s, l)
		}
	}
}
