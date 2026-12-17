package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/crypto/pbkdf2"
)

func TestImportUsesNewTargetAndLeavesSourceUnchanged(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source.sqlite")
	target := filepath.Join(dir, "target.sqlite")
	db, err := sql.Open("sqlite3", source)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE User (id TEXT PRIMARY KEY,credits INTEGER); CREATE TABLE LoginCredential (userId TEXT,username TEXT,secretHash TEXT,role TEXT,disabled BOOLEAN,version INTEGER,createdAt TEXT,updatedAt TEXT); CREATE TABLE CreditLedger (id TEXT,userId TEXT,delta INTEGER,reason TEXT,ref TEXT,createdAt TEXT); CREATE TABLE AdminAudit(id TEXT,actorId TEXT,action TEXT,targetId TEXT,detail TEXT,createdAt TEXT);`)
	if err != nil {
		t.Fatal(err)
	}
	salt := []byte("0123456789abcdef")
	sum := pbkdf2.Key([]byte("fixture-secret-12345"), salt, 600000, 32, sha256.New)
	hash := "pbkdf2-sha256$600000$" + hex.EncodeToString(salt) + "$" + hex.EncodeToString(sum)
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = db.Exec(`INSERT INTO User VALUES(?,?); INSERT INTO LoginCredential VALUES(?,?,?,?,?,?,?,?)`, "fixture-user", 12, "fixture-user", "user@example.test", hash, "admin", false, 0, stamp, stamp)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := fingerprint(source)
	if err != nil {
		t.Fatal(err)
	}
	if err = run(context.Background(), source, target); err != nil {
		t.Fatal(err)
	}
	after, err := fingerprint(source)
	if err != nil || after != before {
		t.Fatal("source snapshot changed")
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0077 != 0 {
		t.Fatalf("target permissions = %o", info.Mode().Perm())
	}
	if err = run(context.Background(), source, target); err == nil {
		t.Fatal("existing target overwritten")
	}
	if err = run(context.Background(), source, source); err == nil {
		t.Fatal("same source and target accepted")
	}
	if err = os.WriteFile(source+"-wal", []byte("pending"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = run(context.Background(), source, filepath.Join(dir, "other.sqlite")); err == nil {
		t.Fatal("snapshot with live WAL accepted")
	}
}
