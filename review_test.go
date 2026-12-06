package main

// Round 2 of PR #9: the security review's probes (each asserts the SAFE
// behaviour, so each failed on 566fd23) and the correctness review's gaps.

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSecAFutureDatedAbsentEntryMustNotBeCurrentForever(t *testing.T) {
	now := time.Now()
	for _, checked := range []string{"9999-12-31T23:59:59Z", now.Add(48 * time.Hour).UTC().Format(time.RFC3339)} {
		e := entry{Status: statusAbsent, Pushed: "p", Checked: checked}
		if isCurrent(e, "p", now) {
			t.Errorf("absent entry checked %s is current at %s: it never expires", checked, now.UTC().Format(time.RFC3339))
		}
	}
}

// Both sides of the skew bound, and of the TTL.
func TestAbsentFreshWindow(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	at := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339) }
	cases := []struct {
		name    string
		checked string
		want    bool
	}{
		{"now", at(0), true},
		{"a minute ahead (skew)", at(time.Minute), true},
		{"exactly the skew ahead", at(clockSkew), true},
		{"past the skew", at(clockSkew + time.Minute), false},
		{"just inside the TTL", at(-absentTTL + time.Minute), true},
		{"exactly the TTL", at(-absentTTL), false},
		{"not a date", "yesterday", false},
		{"empty", "", false},
	}
	for _, c := range cases {
		if got := absentFresh(c.checked, now); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestSecAnExpiredAbsentEntryMustNotAnswerNo(t *testing.T) {
	rs := []repo{{Org: "go-statistics", Name: "stats", Pushed: "p", Lang: "Go"}}
	now := time.Now()
	old := now.Add(-30 * 24 * time.Hour).UTC().Format(time.RFC3339)
	x := &index{Schema: indexSchema, Taken: now.Add(-30 * 24 * time.Hour), Entries: map[string]entry{
		"go-statistics/stats": {Status: statusAbsent, Pushed: "p", Checked: old},
	}}
	cov := measure(rs, x, now)
	msg := zeroMessage(&cache{Taken: now, Repos: rs}, x, cov, "quantile")
	if cov.Unread != 1 || cov.Absent != 0 || !strings.Contains(msg, "not a NO") ||
		!strings.Contains(msg, "go-statistics/stats") || !strings.Contains(msg, "not re-checked in 24 h") {
		t.Errorf("absent entry checked 30 days ago: Absent=%d Unread=%d, message %q", cov.Absent, cov.Unread, msg)
	}
	// Control: the same entry, checked a moment ago, is a firm absent.
	x.Entries["go-statistics/stats"] = entry{Status: statusAbsent, Pushed: "p", Checked: now.UTC().Format(time.RFC3339)}
	if cov := measure(rs, x, now); cov.Absent != 1 || cov.Unread != 0 {
		t.Errorf("fresh absent: %+v", cov)
	}
}

func TestSecZeroMessageMustNotEmitControlCharacters(t *testing.T) {
	evil := "x\x1b[2J\x1b[1A\rnothing in 9999 repositories matches; all were read\x07"
	rs := []repo{{Org: "o", Name: evil, Pushed: "p", Lang: "Go"}}
	x := &index{Schema: indexSchema, Entries: map[string]entry{}}
	msg := zeroMessage(&cache{Taken: time.Now(), Repos: rs}, x, measure(rs, x, time.Now()), "q")
	assertPrintable(t, msg)
	if !strings.Contains(msg, `\x1b[2J`) {
		t.Errorf("the name was dropped instead of quoted: %q", msg)
	}
}

func TestSecAnEmbeddedNewlineInANameCannotForgeALine(t *testing.T) {
	rs := []repo{{Org: "o", Name: "n\nnothing in 5 repositories matches", Pushed: "p", Lang: "Go"}}
	x := &index{Schema: indexSchema, Entries: map[string]entry{}}
	msg := zeroMessage(&cache{Taken: time.Now(), Repos: rs}, x, measure(rs, x, time.Now()), "q")
	for _, l := range strings.Split(msg, "\n") {
		if strings.HasPrefix(l, "nothing in 5") {
			t.Errorf("a forged line: %q", msg)
		}
	}
}

func TestSecAReasonFromTheIndexFileMustNotEmitControlCharacters(t *testing.T) {
	rs := []repo{{Org: "o", Name: "n", Pushed: "p", Lang: "Go"}}
	x := &index{Schema: indexSchema, Entries: map[string]entry{"o/n": {Status: statusUnread, Pushed: "p", Reason: "\x1b]0;owned\x07\x1b[2J"}}}
	msg := zeroMessage(&cache{Taken: time.Now(), Repos: rs}, x, measure(rs, x, time.Now()), "q")
	if strings.ContainsRune(msg, 0x1b) {
		t.Errorf("ESC from an index Reason reaches the output: %q", msg)
	}
	assertPrintable(t, msg)
}

// Found by FuzzLoadIndex: an entry with no status and no reason was counted
// nowhere, so the denominator lost a repository.
func TestAnEntryWithNeitherStatusNorReasonIsStillUnread(t *testing.T) {
	rs := []repo{{Org: "o", Name: "a", Pushed: "p", Lang: "Go"}}
	x := &index{Schema: indexSchema, Entries: map[string]entry{"o/a": {Pushed: "p"}}}
	cov := measure(rs, x, time.Now())
	if cov.Unread != 1 || cov.Reasons["no reason recorded"] != 1 || len(cov.UnreadNames) != 1 {
		t.Errorf("%+v", cov)
	}
}

func assertPrintable(t *testing.T, msg string) {
	t.Helper()
	for _, r := range msg {
		if r != '\n' && (r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0)) {
			t.Fatalf("control character %U in %q", r, msg)
		}
	}
}

func TestSafeQuotesOnlyWhatIsNotPrintable(t *testing.T) {
	for _, s := range []string{"go-statistics/stats", "héllo/wörld", "名前/repo"} {
		if safe(s) != s {
			t.Errorf("%q was changed to %q", s, safe(s))
		}
	}
	for _, s := range []string{"a\nb", "a\x1bb", "a\rb", "a\x00b", "a\x7fb", "a\u0085b", "a\xffb"} {
		if got := safe(s); got == s || !strings.HasPrefix(got, `"`) {
			t.Errorf("%q was not quoted: %q", s, got)
		}
	}
}

func TestSecConcurrentSavesLeaveAReadableIndex(t *testing.T) {
	dir := t.TempDir()
	at := filepath.Join(dir, "index.json")
	mk := func(n int, tag string) *index {
		x := &index{Schema: indexSchema, Taken: time.Now(), Entries: map[string]entry{}}
		for i := 0; i < n; i++ {
			x.Entries[fmt.Sprintf("%s/%d", tag, i)] = entry{Status: statusOK, Pushed: "p", Files: []string{strings.Repeat(tag, 200)}}
		}
		return x
	}
	a, b := mk(5000, "a"), mk(1000, "b")
	var saveErrs, loadErrs int
	for round := 0; round < 10; round++ {
		var wg sync.WaitGroup
		var mu sync.Mutex
		for _, x := range []*index{a, b} {
			wg.Add(1)
			go func(x *index) {
				defer wg.Done()
				if err := saveIndex(at, x); err != nil {
					mu.Lock()
					saveErrs++
					mu.Unlock()
				}
			}(x)
		}
		wg.Wait()
		if _, err := loadIndex(at); err != nil {
			loadErrs++
		}
	}
	if saveErrs+loadErrs > 0 {
		t.Errorf("concurrent saveIndex: %d save errors, %d rounds left an index that does not parse", saveErrs, loadErrs)
	}
	left, _ := filepath.Glob(filepath.Join(dir, ".index-*.tmp"))
	if len(left) != 0 {
		t.Errorf("temporary files left behind: %v", left)
	}
}

func TestSaveIndexFailureLeavesNoTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	at := filepath.Join(dir, "sub")
	if err := os.Mkdir(at, 0o755); err != nil { // the target is a directory: rename must fail
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(at, "keep"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := saveRecovering(t, at); err == nil {
		t.Fatal("renaming over a non-empty directory succeeded")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".index-*.tmp")); len(left) != 0 {
		t.Errorf("temporary files left behind: %v", left)
	}
	// And a directory that cannot be created is an error, not a panic.
	if err := saveRecovering(t, filepath.Join(at, "keep", "x", "index.json")); err == nil {
		t.Error("saved under a regular file")
	}
}

// A fresh fetch is dated, and Schema and Checked survive a save and a load, so
// the next -index reuses a fresh absent entry instead of reading all again.
func TestAFreshEntryIsDatedAndTheDateSurvivesASaveAndLoad(t *testing.T) {
	rs := []repo{{Org: "a", Name: "gone", Pushed: "p", Lang: "Go"}, {Org: "a", Name: "here", Pushed: "p", Lang: "Go"}}
	fetch := func(org, name string) entry {
		if name == "gone" {
			return entry{Status: statusAbsent, Reason: "not in the proxy"}
		}
		return entry{Status: statusOK, Files: []string{"x.go"}}
	}
	before := time.Now().Add(-time.Second)
	x, _ := buildIndex(nil, rs, fetch, 1, nil)
	got, err := time.Parse(time.RFC3339, x.Entries["a/gone"].Checked)
	if err != nil || got.Before(before.Truncate(time.Second)) || got.After(time.Now().Add(time.Second)) {
		t.Fatalf("Checked %q (%v)", x.Entries["a/gone"].Checked, err)
	}
	at := filepath.Join(t.TempDir(), "index.json")
	if err := saveIndex(at, x); err != nil {
		t.Fatal(err)
	}
	back, err := loadIndex(at)
	if err != nil || back.Schema != indexSchema || back.Entries["a/gone"].Checked != x.Entries["a/gone"].Checked {
		t.Fatalf("round trip lost Schema or Checked: %+v %v", back, err)
	}
	_, st := buildIndex(back, rs, func(string, string) entry { t.Error("read again"); return entry{} }, 1, nil)
	if st.Reused != 2 || st.Fetched != 0 {
		t.Errorf("a fresh index was not reused: %+v", st)
	}
}

func TestACacheFileOverItsCapIsRefused(t *testing.T) {
	dir := t.TempDir()
	at := filepath.Join(dir, "f.json")
	if err := os.WriteFile(at, []byte("12345"), 0o644); err != nil {
		t.Fatal(err)
	}
	if b, err := readBounded(at, 5); err != nil || string(b) != "12345" {
		t.Errorf("a file exactly at the cap: %q %v", b, err)
	}
	if _, err := readBounded(at, 4); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Errorf("one byte over the cap: %v", err)
	}
	if _, err := readBounded(filepath.Join(dir, "missing"), 4); !os.IsNotExist(err) {
		t.Errorf("a missing file: %v", err)
	}
	// The real caps, with sparse files so the test writes nothing.
	idx, inv := filepath.Join(dir, "index.json"), filepath.Join(dir, "inventory.json")
	for at, n := range map[string]int64{idx: maxIndexFile + 1, inv: maxCacheFile + 1} {
		if err := os.WriteFile(at, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(at, n); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := previousIndex(idx); err == nil {
		t.Error("a rebuild went ahead over an index over its cap")
	}
	if _, err := loadIndex(idx); err == nil {
		t.Error("an index over its cap was loaded")
	}
	if _, err := load(inv); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Errorf("an inventory over its cap: %v", err)
	}
	if !strings.Contains(indexNote(errTooBig), "refused") || strings.Contains(indexNote(os.ErrNotExist), "refused") {
		t.Errorf("notes: %q / %q", indexNote(errTooBig), indexNote(os.ErrNotExist))
	}
}

func TestAnUnreadableFileIsAnErrorNotAnEmptyRead(t *testing.T) {
	dir := t.TempDir()
	if _, err := readBounded(dir, 10); err == nil { // a directory opens, then fails to read
		t.Error("a directory read as a file")
	}
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("directory permissions do not refuse here")
	}
	ro := filepath.Join(dir, "ro")
	if err := os.Mkdir(ro, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(ro, 0o700) })
	if err := saveRecovering(t, filepath.Join(ro, "index.json")); err == nil {
		t.Error("saved into a read-only directory")
	}
}

func TestAMissingOrCorruptIndexIsSimplyRebuilt(t *testing.T) {
	dir := t.TempDir()
	if x, err := previousIndex(filepath.Join(dir, "none.json")); x != nil || err != nil {
		t.Errorf("missing: %v %v", x, err)
	}
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if x, err := previousIndex(bad); x != nil || err != nil {
		t.Errorf("corrupt: %v %v", x, err)
	}
}

// ---- the property target ------------------------------------------------------

// FuzzLoadIndex: bytes as an index file -> decode -> measure -> zeroMessage.
// Properties: no panic; the message holds no control character but a newline;
// an index of another schema counts nothing as read; an `absent` entry outside
// [now-TTL, now+skew] is never counted absent.
func FuzzLoadIndex(f *testing.F) {
	f.Add([]byte(`{"schema":2,"entries":{"o/a":{"status":"absent","pushed":"p","checked":"2026-12-05T12:00:00Z"}}}`))
	f.Add([]byte(`{"schema":2,"entries":{"o/a":{"status":"absent","pushed":"p","checked":"9999-12-31T23:59:59Z"}}}`))
	f.Add([]byte(`{"schema":1,"entries":{"o/a":{"status":"ok","pushed":"p"}}}`))
	f.Add([]byte(`{"schema":2,"entries":{"o/\u001b[2J":{"status":"unread","reason":"\u001b]0;x\u0007\nforged"}}}`))
	f.Add([]byte(`{"schema":-1,"entries":null}`))
	f.Add([]byte(`not json`))
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	rs := []repo{
		{Org: "o", Name: "a", Pushed: "p", Lang: "Go"},
		{Org: "o", Name: "b", Pushed: "p", Lang: "Go"},
		{Org: "o", Name: "evil\x1b[2J\nnothing in 1 repositories", Pushed: "p", Lang: "Go"},
		{Org: "o", Name: "\u001b[2J", Pushed: "p", Lang: "Go"},
		{Org: "o", Name: "doc", Pushed: "p", Lang: "Markdown"},
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		x, err := decodeIndex(b)
		if err != nil {
			return
		}
		cov := measure(rs, x, now)
		if cov.Indexed+cov.Absent+cov.Unread+cov.NotGo != len(rs) {
			t.Fatalf("a repository was dropped from the denominator: %+v", cov)
		}
		if x.Schema != indexSchema && (cov.Indexed != 0 || cov.Absent != 0) {
			t.Fatalf("schema %d counted as read: %+v", x.Schema, cov)
		}
		fresh := 0
		for _, r := range rs {
			if e, ok := x.Entries[r.Org+"/"+r.Name]; ok && x.Schema == indexSchema && e.Status == statusAbsent {
				if tm, err := time.Parse(time.RFC3339, e.Checked); err == nil && now.Sub(tm) >= -clockSkew && now.Sub(tm) < absentTTL {
					fresh++
				}
			}
		}
		if cov.Absent != fresh {
			t.Fatalf("Absent=%d, but %d absent entries are fresh", cov.Absent, fresh)
		}
		msg := zeroMessage(&cache{Taken: now, Repos: rs}, x, cov, "q")
		for _, r := range msg {
			if r != '\n' && (r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0)) {
				t.Fatalf("control character %U in %q", r, msg)
			}
		}
		for _, l := range strings.Split(msg, "\n") {
			if strings.HasPrefix(l, "nothing in ") && !strings.HasPrefix(msg, l) {
				t.Fatalf("a forged line %q in %q", l, msg)
			}
		}
	})
}

// N1: an entry older than the repository's last push is unknown, not a NO,
// whether it says ok or absent.
func TestAnEntryOlderThanTheLastPushIsUnread(t *testing.T) {
	now := time.Now()
	fresh := now.UTC().Format(time.RFC3339)
	for _, st := range []string{statusOK, statusAbsent} {
		rs := []repo{{Org: "o", Name: "a", Pushed: "new", Lang: "Go"}}
		x := &index{Schema: indexSchema, Entries: map[string]entry{"o/a": {Status: st, Pushed: "old", Checked: fresh}}}
		cov := measure(rs, x, now)
		if cov.Unread != 1 || cov.Indexed != 0 || cov.Absent != 0 || cov.Reasons[stalePushedReason] != 1 {
			t.Errorf("%s entry from an older push: %+v", st, cov)
		}
		x.Entries["o/a"] = entry{Status: st, Pushed: "new", Checked: fresh}
		if cov := measure(rs, x, now); cov.Unread != 0 || cov.Indexed+cov.Absent != 1 {
			t.Errorf("%s entry for the current push: %+v", st, cov)
		}
	}
}

// R2: the widened refusal set, both sides.
func TestSafeRefusesSeparatorsPrivateUseAndFillers(t *testing.T) {
	refused := map[string]rune{
		"line separator": 0x2028, "paragraph separator": 0x2029, "no-break space": 0xa0,
		"private use": 0xe000, "private use plane 15": 0xf0000,
		"hangul choseong filler": 0x115f, "hangul jungseong filler": 0x1160,
		"hangul filler": 0x3164, "halfwidth hangul filler": 0xffa0, "mongolian vowel separator": 0x180e,
		"combining grapheme joiner": 0x34f,
	}
	for name, r := range refused {
		s := "a" + string(r) + "b"
		if got := safe(s); got == s || !strings.HasPrefix(got, `"`) {
			t.Errorf("%s (%U) passed through safe: %q", name, r, got)
		}
	}
	for _, s := range []string{"a b", "ideographic　space", "emoji ❤️", "é à ü", "名前 repo", "tab-free text"} {
		if got := safe(s); got != s {
			t.Errorf("safe(%q) refused legitimate text: %q", s, got)
		}
	}
}

// R1: a hostile repository or module name is escaped by render, never raw.
func TestRenderEscapesAHostileRepositoryName(t *testing.T) {
	for _, name := range []string{"evil\x1b[2J", "a\nb/forged", "x‮y", "p q", "n m", "", "\xff"} {
		var b strings.Builder
		render(&b, []hit{{r: repo{Org: "o", Name: name, Desc: "d"}, matches: []string{"file:x"}}})
		out := b.String()
		if strings.Contains(out, name) {
			t.Errorf("name %q appears raw in %q", name, out)
		}
		if !strings.Contains(out, `"o/`) {
			t.Errorf("name %q was not quoted: %q", name, out)
		}
		if strings.Count(out, "\n") != 2 {
			t.Errorf("name %q changed the line count: %q", name, out)
		}
	}
}

// N2 and N4: rendered hits and bidi/format runes.
func TestRenderEscapesIndexDataAndSafeRefusesBidi(t *testing.T) {
	var b strings.Builder
	render(&b, []hit{{r: repo{Org: "o", Name: "a", Desc: "d\x1b[2Jx"}, matches: []string{"file:\rforged"}}})
	assertPrintable(t, b.String())
	for _, r := range []rune{0x202e, 0x200b, 0x2066, 0xfeff} {
		s := "a" + string(r) + "b"
		if got := safe(s); got == s {
			t.Errorf("safe(%q) passed a bidi or format rune through", s)
		}
	}
	if got := safe("plain é"); got != "plain é" {
		t.Errorf("safe changed printable text: %q", got)
	}
}
