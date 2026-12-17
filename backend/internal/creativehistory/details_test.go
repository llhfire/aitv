package creativehistory

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestDetailEncryptedOwnerAndFiltering(t *testing.T) {
	open := func() *gorm.DB {
		d, e := gorm.Open(sqlite.Open("file:"+filepath.Join(t.TempDir(), "x.db")), &gorm.Config{})
		if e != nil {
			t.Fatal(e)
		}
		return d
	}
	src, dst := open(), open()
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(dir, ".settings-key"), []byte(strings.Repeat("k", 32)), 0600); e != nil {
		t.Fatal(e)
	}
	for _, q := range []string{`create table resources(user_id text)`, `insert into resources values ('source-a')`, `create table tasks(id text,user_id text,error text,error_code text)`, `insert into tasks values ('t1','source-a','请求失败 token: short','timeout')`, `create table task_logs(id text,user_id text,task_id text,trace_id text,request_id text,level text,message text,payload text,created_at datetime)`, `insert into task_logs values ('l1','source-a','t1','trace','req','error','生成失败','{"api_key":"x"}','2026-01-01 00:00:00')`, `insert into task_logs values ('l2','foreign','t1','trace2','req2','info','private','{}','2026-01-01 00:00:01')`} {
		if e := src.Exec(q).Error; e != nil {
			t.Fatal(e)
		}
	}
	if e := dst.AutoMigrate(&Task{}); e != nil {
		t.Fatal(e)
	}
	fp := strings.Repeat("a", 64)
	if e := dst.Create(&Task{ID: "t1", Owner: "owner-a", SourceFingerprint: fp, CreatedAt: time.Now(), UpdatedAt: time.Now()}).Error; e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 2; i++ {
		matched, excluded, e := ImportDetails(context.Background(), src, dst, dir, fp, "owner-a")
		if e != nil || matched != 1 || excluded != 1 {
			t.Fatalf("import: %d %d %v", matched, excluded, e)
		}
	}
	var rec DetailRecord
	if e := dst.Take(&rec).Error; e != nil {
		t.Fatal(e)
	}
	if strings.Contains(rec.Ciphertext, "生成失败") || strings.Contains(rec.Ciphertext, "short") {
		t.Fatal("plaintext persisted")
	}
	data, e := ReadDetails(context.Background(), dst, dir, "owner-a", "t1")
	if e != nil || len(data.Logs) != 1 || data.Logs[0].Message != "生成失败" || data.Logs[0].Payload != "" || strings.Contains(data.Error, "short") {
		t.Fatal("unsafe detail")
	}
	if _, e = ReadDetails(context.Background(), dst, dir, "owner-b", "t1"); e == nil {
		t.Fatal("foreign owner read")
	}
	if _, e = decrypt([]byte(strings.Repeat("k", 32)), rec.Ciphertext, associated("owner-b", "t1", fp)); e == nil {
		t.Fatal("AAD did not bind owner")
	}
	if e := src.Exec(`update task_logs set message='changed' where id='l1'`).Error; e != nil {
		t.Fatal(e)
	}
	if _, _, e = ImportDetails(context.Background(), src, dst, dir, fp, "owner-a"); e == nil {
		t.Fatal("source conflict accepted")
	}
}
func TestSensitiveTextFailsClosed(t *testing.T) {
	for _, s := range []string{`{"token":"abc"}`, `Authorization: Bearer short`, `https://x.test/p?sig=x`, `C:\\private\\file`, `\\\\server\\share`, `request_id: x`, `some prompt: private`, `ok\ntoken=short`, `/private/tmp/a`, `密钥：短值`, `密码：短值`, `令牌：短值`, `凭证：短值`, `签名：短值`, `请求编号：短值`, `上游任务 ID：短值`, `提示词：私人`, `上游地址：内网`} {
		if !strings.Contains(safeText(s), "隐藏") {
			t.Fatalf("unsafe accepted: %q", s)
		}
	}
	if safeText("生成视频失败") != "生成视频失败" {
		t.Fatal("safe message lost")
	}
}

func TestLongIdentifierRedactionRetainsSafeContext(t *testing.T) {
	opaque := strings.Repeat("a", 24)
	if got := safeText("视频生成失败，编号 " + opaque + " 处理超时"); got != "视频生成失败，编号 [标识已隐藏] 处理超时" {
		t.Fatalf("failed to preserve safe context: %q", got)
	}
	if got := safeText("视频失败 " + strings.Repeat("a", 23)); got != "视频失败 "+strings.Repeat("a", 23) {
		t.Fatalf("changed text below redaction threshold: %q", got)
	}
	for _, input := range []string{
		`{"token":"` + opaque + `"}`,
		"request_id: " + opaque,
		"https://example.test/path?sig=" + opaque,
		"密钥：" + opaque,
		"Authorization: Bearer " + opaque,
		"视频失败 sk-" + opaque,
	} {
		if got := safeText(input); got != "[内容可能包含敏感信息，已隐藏]" {
			t.Fatal("unsafe context must remain fully hidden")
		}
	}
}
func TestDetailKeyMustExistPrivately(t *testing.T) {
	d := t.TempDir()
	if _, e := keyBytes(d); e == nil {
		t.Fatal("created missing key")
	}
	os.WriteFile(filepath.Join(d, ".settings-key"), []byte(strings.Repeat("k", 32)), 0644)
	if _, e := keyBytes(d); e == nil {
		t.Fatal("public key accepted")
	}
	os.Remove(filepath.Join(d, ".settings-key"))
	target := filepath.Join(d, "key")
	os.WriteFile(target, []byte(strings.Repeat("k", 32)), 0600)
	os.Symlink(target, filepath.Join(d, ".settings-key"))
	if _, e := keyBytes(d); e == nil {
		t.Fatal("symlink key accepted")
	}
}
