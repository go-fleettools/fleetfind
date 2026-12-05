package main

import (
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
	if err := saveIndex(filepath.Join(blocker, "index.json"), &index{Schema: indexSchema}); err == nil {
		t.Fatal("saving under a regular file was reported as a success")
	}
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
