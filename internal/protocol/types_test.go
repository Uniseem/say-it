package protocol

import (
	"strings"
	"testing"
)

func TestAddress(t *testing.T) {
	for input, want := range map[string]string{" 127.0.0.1：8443/ ": "https://127.0.0.1:8443", "http://example.org:8001/foo/": "http://example.org:8001/foo", "https://[::1]:8899///": "https://[::1]:8899", "example.org": "https://example.org"} {
		if got, e := Address(input); e != nil || got != want {
			t.Errorf("%q: %s %v", input, got, e)
		}
	}
	for _, bad := range []string{"ftp://example.org", "http://user@example.org", "example.org:99999", "example.org:", "https://example.org/../api", "https://example.org/?a=b", "http://host:0", "https://"} {
		if _, e := Address(bad); e == nil {
			t.Error(bad)
		}
	}
}
func TestSelection(t *testing.T) {
	s := Start{ID: "session", Mode: "edit", Format: "Markdown", Selection: strings.Repeat("👩‍🔬", 2000)}
	if s.Validate() != nil {
		t.Fatal("grapheme limit")
	}
	s.Selection += "a"
	if s.Validate() == nil {
		t.Fatal("oversize selection")
	}
	s.Mode = "dictate"
	s.Selection = "selected"
	if s.Validate() == nil {
		t.Fatal("unexpected selection")
	}
}
