package localapi

import (
	"strings"
	"testing"
)

func TestBaseLineIsReadStrictly(t *testing.T) {
	c := strings.Repeat("ab", 20)
	cases := []struct{ name, body, want string }{
		{"appended", withBase("do it", c), c},
		{"only the line", withBase("", c), c},
		{"trailing newlines", "text\n\n" + BaseLabel + c + "\n\n", c},
		{"not last", BaseLabel + c + "\nmore text", ""},
		{"short hash", "x\n" + BaseLabel + "abc123", ""},
		{"upper case", "x\n" + BaseLabel + strings.ToUpper(c), ""},
		{"extra text", "x\n" + BaseLabel + c + " and more", ""},
		{"option-like", "x\n" + BaseLabel + "--upload-pack=evil", ""},
		{"none", "just text", ""},
		{"empty", "", ""},
	}
	for _, tc := range cases {
		if got := baseOf(tc.body); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	if got := keepBase(withBase("old", c), "new text"); baseOf(got) != c || !strings.HasPrefix(got, "new text") {
		t.Errorf("keepBase: %q", got)
	}
	if got := keepBase("old", "new"); got != "new" {
		t.Errorf("keepBase without a base: %q", got)
	}
}

func TestRemoteLineIsReadStrictly(t *testing.T) {
	c := strings.Repeat("ab", 20)
	body := withRemote("Fix the parser.", "https://github.com/a/b.git", c)
	if remoteOf(body) != "https://github.com/a/b.git" || baseOf(body) != c {
		t.Fatalf("%q: remote %q base %q", body, remoteOf(body), baseOf(body))
	}
	for _, bad := range []string{
		"imece-remote: https://github.com/a/b.git",                 // no base line
		"imece-remote: file:///etc\nimece-base: " + c,              // a local path
		"imece-remote: ext::sh -c id\nimece-base: " + c,            // a command
		"imece-remote: https://u:p@h/x\nimece-base: " + c,          // a password
		"imece-remote: https://h/x\n\nsomething\nimece-base: " + c, // not just before the base
	} {
		if u := remoteOf(bad); u != "" {
			t.Errorf("%q gave %q", bad, u)
		}
	}
	// A reopened text keeps both lines.
	if got := keepBase(body, "Fix the parser; keep the API."); remoteOf(got) == "" || baseOf(got) != c {
		t.Fatalf("keepBase: %q", got)
	}
}
