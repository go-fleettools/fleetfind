package main

import (
	"strings"
	"testing"
	"time"
	"unicode"
)

// Finding 1: the quoted form must not carry a refused rune raw.
func TestQuotedFormEscapesEveryRefusedRune(t *testing.T) {
	for _, r := range []rune{0x115f, 0x1160, 0x3164, 0xffa0, 0x34f, 0x17b4, 0x17b5, 0x202f, 0x2000, 0x200a, 0x3000, 0x2800, 0xfffe, 0xfdd0, 0x378, 0xfe0f, 0xe0100} {
		s := "a" + string(r) + "b"
		for what, got := range map[string]string{"safe": safe(s), "safePath": safePath("o", s)} {
			if strings.ContainsRune(got, r) {
				t.Errorf("%s(%U) left the rune raw: %q", what, r, got)
			}
			if !strings.HasPrefix(got, `"`) || !strings.Contains(got, `\u`) && !strings.Contains(got, `\U`) {
				t.Errorf("%s(%U) = %s, want a quoted \\u escape", what, r, got)
			}
		}
	}
	if a, b := safePath("o", "aᅟb"), safePath("o", "aㅤb"); a == b {
		t.Errorf("two different names show the same: %s", a)
	}
}

// Finding 3: every refused class, and what stays.
func TestSafeRefusesNonGraphicAndNonASCIISpaces(t *testing.T) {
	for _, r := range []rune{0x202f, 0x2000, 0x2007, 0x200a, 0x205f, 0x1680, 0x3000, 0x2800, 0x378, 0x2fe0, 0xfffe, 0xffff, 0xfdd0, 0x1fffe, 0xfe0f, 0xfe00, 0xe0100, 0x180b} {
		if !unprintable(r) {
			t.Errorf("%U passes", r)
		}
	}
	for _, s := range []string{"plain text with spaces", "é à ü", "名前 repo", "é", "❤"} {
		if got := safe(s); got != s {
			t.Errorf("safe(%q) refused legitimate text: %q", s, got)
		}
	}
	if unprintable(' ') || !unicode.IsGraphic('é') {
		t.Fatal("ASCII space refused")
	}
}

// Finding 2: the path column is an allowlist.
func TestSafePathAllowlist(t *testing.T) {
	for _, c := range [][2]string{{"go-fleettools", "fleetfind"}, {"a.b_c-d", "X9"}} {
		if got := safePath(c[0], c[1]); got != c[0]+"/"+c[1] {
			t.Errorf("%v changed to %q", c, got)
		}
	}
	for _, c := range [][2]string{
		{"gо-fleettools", "fleetfind"}, // Cyrillic o
		{"o", "fleetfind "}, {"o", "a b"}, {"o", ""}, {"", "x"}, {"o", "a/b"}, {"o", "é"},
		{"o", "a∕b"}, {"o", "́"}, {"o", "a,b"}, {"o", "a;b"},
	} {
		got := safePath(c[0], c[1])
		if !strings.HasPrefix(got, `"`) || got == c[0]+"/"+c[1] {
			t.Errorf("%q was not quoted: %q", c, got)
		}
		for _, r := range strings.TrimSuffix(strings.TrimPrefix(got, `"`), `"`) {
			if r > 0x7e || r < 0x20 || r == ' ' || r == ',' || r == ';' {
				t.Errorf("%q leaves %U raw in %q", c, r, got)
			}
		}
	}
}

// Finding 4: a hostile name cannot forge a list member or a coverage entry.
func TestHostileNamesCannotForgeSeparators(t *testing.T) {
	rs := []repo{{Org: "evil", Name: "a, go-fleettools/fleetfind, go-fft/fft", Lang: "Go"}}
	c := measure(rs, &index{Schema: indexSchema, Entries: map[string]entry{}}, time.Now())
	list := nameList(c.UnreadNames, maxNamed)
	if strings.ContainsAny(list, ", ") {
		t.Errorf("one repository forged members: %s", list)
	}

	rs = []repo{{Org: "o", Name: "x", Lang: "Go", Pushed: "p"}}
	x := &index{Schema: indexSchema, Entries: map[string]entry{"o/x": {Status: statusUnread, Pushed: "p", Reason: "timeout ×3; all others read"}}}
	c = measure(rs, x, time.Now())
	s := c.String()
	if i := strings.Index(s, "(unread: "); i < 0 || strings.Count(s[i:], "; ") != 0 || strings.Count(s[i:], "×") != 1 {
		t.Errorf("a reason forged a coverage entry: %s", s)
	}
	for _, name := range []string{"x; ×9", "a, b", "a ×3"} {
		rs = []repo{{Org: "o", Name: name, Lang: "Go"}}
		c = measure(rs, nil, time.Now())
		if strings.ContainsAny(c.UnreadNames[0], ", ;×") {
			t.Errorf("name %q kept a separator: %s", name, c.UnreadNames[0])
		}
	}
}
