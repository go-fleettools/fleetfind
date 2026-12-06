package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSaveIndexIntoAFileInsteadOfADirectoryFailsAndLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	// "blocker" is a file: neither MkdirAll nor CreateTemp can use it as a directory.
	if err := saveRecovering(t, filepath.Join(blocker, "index.json")); err == nil {
		t.Fatal("saving under a regular file was reported as a success")
	}
}

// saveRecovering turns a crash of saveIndex into a test failure, so that a
// missing error check is caught by an assertion and not by luck.
func saveRecovering(t *testing.T, at string) (err error) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("saveIndex crashed instead of returning an error: %v", r)
			err = errors.New("crashed")
		}
	}()
	return saveIndex(at, &index{Schema: indexSchema})
}

func TestSaveIndexLeavesNoTemporaryFileAndTheIndexReadsBack(t *testing.T) {
	dir := t.TempDir()
	at := filepath.Join(dir, "sub", "index.json")
	if err := saveIndex(at, &index{Schema: indexSchema, Entries: map[string]entry{"o/a": {Status: "ok"}}}); err != nil {
		t.Fatal(err)
	}
	got, err := loadIndex(at)
	if err != nil || got.Entries["o/a"].Status != "ok" {
		t.Fatalf("read back %+v, %v", got, err)
	}
	left, _ := filepath.Glob(filepath.Join(dir, "sub", ".index-*.tmp"))
	if len(left) != 0 {
		t.Errorf("temporary files left behind: %v", left)
	}
}

func TestSaveIndexOverADirectoryNamedLikeTheIndexRemovesItsTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	at := filepath.Join(dir, "index.json")
	// A non-empty directory at the target makes Rename fail after the write.
	if err := os.MkdirAll(filepath.Join(at, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := saveIndex(at, &index{Schema: indexSchema}); err == nil {
		t.Fatal("renaming over a non-empty directory was reported as a success")
	}
	left, _ := filepath.Glob(filepath.Join(dir, ".index-*.tmp"))
	if len(left) != 0 {
		t.Errorf("a failed save left %v behind", left)
	}
}

// The sync and the close are each called, and a failure of either is a failed
// save that leaves the old index in place and no temporary file.
func TestSaveIndexReportsASyncOrCloseFailureAndKeepsTheOldIndex(t *testing.T) {
	realSync, realClose := syncFile, closeFile
	t.Cleanup(func() { syncFile, closeFile = realSync, realClose })
	errBoom := errors.New("boom")
	cases := []struct {
		name string
		set  func()
	}{
		{"sync", func() { syncFile = func(f *os.File) error { return errBoom } }},
		{"close", func() {
			closeFile = func(f *os.File) error { f.Close(); return errBoom }
		}},
	}
	for _, c := range cases {
		syncFile, closeFile = realSync, realClose
		dir := t.TempDir()
		at := filepath.Join(dir, "index.json")
		if err := saveIndex(at, &index{Schema: indexSchema, Entries: map[string]entry{"o/old": {Status: "ok"}}}); err != nil {
			t.Fatal(err)
		}
		c.set()
		if err := saveIndex(at, &index{Schema: indexSchema, Entries: map[string]entry{"o/new": {Status: "ok"}}}); !errors.Is(err, errBoom) {
			t.Errorf("%s failure: got %v, want boom", c.name, err)
		}
		got, err := loadIndex(at)
		if err != nil || got.Entries["o/old"].Status != "ok" || len(got.Entries) != 1 {
			t.Errorf("%s failure replaced the old index: %+v, %v", c.name, got, err)
		}
		if left, _ := filepath.Glob(filepath.Join(dir, ".index-*.tmp")); len(left) != 0 {
			t.Errorf("%s failure left %v behind", c.name, left)
		}
	}
}

func TestSaveIndexSyncsTheFileOnce(t *testing.T) {
	realSync := syncFile
	t.Cleanup(func() { syncFile = realSync })
	n := 0
	syncFile = func(f *os.File) error { n++; return f.Sync() }
	if err := saveIndex(filepath.Join(t.TempDir(), "index.json"), &index{Schema: indexSchema}); err != nil || n != 1 {
		t.Errorf("syncs = %d, err = %v", n, err)
	}
}

// Both sides of the CreateTemp guard, asserted as values: an unusable
// directory is an error (not a nil-file crash), a usable one is a success.
func TestSaveIndexCreateTempFailureIsAnErrorValueNotACrash(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := saveRecovering(t, filepath.Join(blocker, "index.json")); err == nil {
		t.Error("an unusable directory was reported as a success")
	}
	if err := saveIndex(filepath.Join(t.TempDir(), "index.json"), &index{Schema: indexSchema}); err != nil {
		t.Errorf("a usable directory failed: %v", err)
	}
}
