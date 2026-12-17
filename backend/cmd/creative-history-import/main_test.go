package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRejectUnmergedSnapshotWAL(t *testing.T) {
	p := filepath.Join(t.TempDir(), "source.db")
	if err := rejectWAL(p); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p+"-wal", nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := rejectWAL(p); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p+"-wal", []byte("pending"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := rejectWAL(p); err == nil {
		t.Fatal("accepted unmerged WAL")
	}
}
