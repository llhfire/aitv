package creativehistory

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gorm.io/gorm"
)

type DetailRecord struct {
	TaskID            string `gorm:"primaryKey;size:128"`
	Owner             string `gorm:"not null;index;size:128"`
	SourceFingerprint string `gorm:"not null;size:64"`
	Ciphertext        string `gorm:"not null;type:text"`
}

func (DetailRecord) TableName() string { return "creative_beeftv_history_details" }

type DetailLog struct {
	ID        string    `json:"id"`
	UserID    string    `json:"userId,omitempty"`
	TaskID    string    `json:"taskId,omitempty"`
	TraceID   string    `json:"traceId,omitempty"`
	RequestID string    `json:"requestId,omitempty"`
	Level     string    `json:"level"`
	Message   string    `json:"message"`
	Payload   string    `json:"payload,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}
type DetailData struct {
	Error     string      `json:"error"`
	ErrorCode string      `json:"errorCode,omitempty"`
	Logs      []DetailLog `json:"logs"`
}
type sourceLog struct {
	ID, UserID, TaskID, TraceID, RequestID, Level, Message, Payload string
	CreatedAt                                                       time.Time
}
type sourceTask struct{ ID, UserID, Error, ErrorCode string }

func keyBytes(dir string) ([]byte, error) {
	if !filepath.IsAbs(dir) {
		return nil, errors.New("invalid key directory")
	}
	d, e := os.Lstat(dir)
	if e != nil || !d.IsDir() || d.Mode()&os.ModeSymlink != 0 || d.Mode().Perm()&0077 != 0 {
		return nil, errors.New("insecure encryption key directory")
	}
	info, e := os.Lstat(filepath.Join(dir, ".settings-key"))
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("existing private encryption key unavailable")
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		return nil, errors.New("existing encryption key unavailable")
	}
	defer root.Close()
	f, e := root.Open(".settings-key")
	if e != nil {
		return nil, errors.New("existing encryption key unavailable")
	}
	defer f.Close()
	opened, e := f.Stat()
	if e != nil || !os.SameFile(info, opened) {
		return nil, errors.New("encryption key changed")
	}
	b, e := io.ReadAll(io.LimitReader(f, 33))
	if e != nil || len(b) != 32 {
		return nil, errors.New("existing encryption key unavailable")
	}
	return b, nil
}

func CheckDetailKey(dir string) error { _, err := keyBytes(dir); return err }
func encrypt(key, plain, aad []byte) (string, error) {
	b, e := aes.NewCipher(key)
	if e != nil {
		return "", e
	}
	g, e := cipher.NewGCM(b)
	if e != nil {
		return "", e
	}
	n := make([]byte, g.NonceSize())
	if _, e = io.ReadFull(rand.Reader, n); e != nil {
		return "", e
	}
	return base64.RawStdEncoding.EncodeToString(g.Seal(n, n, plain, aad)), nil
}
func decrypt(key []byte, encoded string, aad []byte) ([]byte, error) {
	raw, e := base64.RawStdEncoding.DecodeString(encoded)
	if e != nil {
		return nil, errors.New("invalid history ciphertext")
	}
	b, e := aes.NewCipher(key)
	if e != nil {
		return nil, e
	}
	g, e := cipher.NewGCM(b)
	if e != nil || len(raw) < g.NonceSize() {
		return nil, errors.New("invalid history ciphertext")
	}
	p, e := g.Open(nil, raw[:g.NonceSize()], raw[g.NonceSize():], aad)
	if e != nil {
		return nil, errors.New("history decryption failed")
	}
	return p, nil
}
func associated(owner, id, fingerprint string) []byte {
	return []byte("creative-history-detail-v1\x00" + owner + "\x00" + id + "\x00" + fingerprint)
}

// ImportDetails only imports logs joining both verified task identity and the
// original owner; unrelated/orphaned records are counted and left in source.
func ImportDetails(ctx context.Context, source, target *gorm.DB, keyDir, fingerprint, owner string) (int, int, error) {
	key, e := keyBytes(keyDir)
	if e != nil {
		return 0, 0, e
	}
	if source == nil || target == nil || len(fingerprint) != 64 || !safeID.MatchString(owner) {
		return 0, 0, errors.New("invalid history source")
	}
	var owners []string
	if e = source.WithContext(ctx).Table("resources").Distinct("user_id").Pluck("user_id", &owners).Error; e != nil || len(owners) != 1 || !safeID.MatchString(owners[0]) {
		return 0, 0, errors.New("source owner ambiguous")
	}
	var projected []Task
	if e = target.WithContext(ctx).Where("source_fingerprint = ?", fingerprint).Find(&projected).Error; e != nil || len(projected) == 0 {
		return 0, 0, errors.New("verified task archive missing")
	}
	var st []sourceTask
	if e = source.WithContext(ctx).Table("tasks").Select("id,user_id,error,error_code").Find(&st).Error; e != nil {
		return 0, 0, e
	}
	tasks := map[string]sourceTask{}
	for _, t := range st {
		if t.UserID == owners[0] {
			tasks[t.ID] = t
		}
	}
	var logs []sourceLog
	if e = source.WithContext(ctx).Table("task_logs").Select("id,user_id,task_id,trace_id,request_id,level,message,payload,created_at").Order("created_at,id").Find(&logs).Error; e != nil {
		return 0, 0, e
	}
	valid := map[string]bool{}
	for _, p := range projected {
		if _, ok := tasks[p.ID]; !ok || p.Owner != owner {
			return 0, 0, errors.New("task mapping mismatch")
		}
		valid[p.ID] = true
	}
	grouped := map[string][]DetailLog{}
	excluded := 0
	count := 0
	for _, l := range logs {
		if l.UserID != owners[0] || !valid[l.TaskID] {
			excluded++
			continue
		}
		if !safeID.MatchString(l.ID) || len(l.Message) > 1<<20 || len(l.Payload) > 1<<20 {
			return 0, 0, errors.New("invalid source log")
		}
		grouped[l.TaskID] = append(grouped[l.TaskID], DetailLog{ID: l.ID, UserID: l.UserID, TaskID: l.TaskID, TraceID: l.TraceID, RequestID: l.RequestID, Level: l.Level, Message: l.Message, Payload: l.Payload, CreatedAt: l.CreatedAt})
		count++
	}
	if e = target.AutoMigrate(&DetailRecord{}); e != nil {
		return 0, 0, e
	}
	e = target.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, p := range projected {
			t := tasks[p.ID]
			d := DetailData{Error: t.Error, ErrorCode: t.ErrorCode, Logs: grouped[p.ID]}
			if d.Logs == nil {
				d.Logs = []DetailLog{}
			}
			plain, err := json.Marshal(d)
			if err != nil || len(plain) > 8<<20 {
				return errors.New("invalid source detail")
			}
			var prev DetailRecord
			err = tx.Where("task_id = ?", p.ID).Take(&prev).Error
			if err == nil {
				if prev.Owner != p.Owner || prev.SourceFingerprint != fingerprint {
					return errors.New("history detail owner conflict")
				}
				old, err := decrypt(key, prev.Ciphertext, associated(p.Owner, p.ID, fingerprint))
				if err != nil || string(old) != string(plain) {
					return errors.New("history detail conflict")
				}
				continue
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			encrypted, err := encrypt(key, plain, associated(p.Owner, p.ID, fingerprint))
			if err != nil {
				return err
			}
			if err = tx.Create(&DetailRecord{TaskID: p.ID, Owner: p.Owner, SourceFingerprint: fingerprint, Ciphertext: encrypted}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	return count, excluded, e
}

var unsafeText = regexp.MustCompile(`(?i)(https?\s*://|file\s*://|[\\]|(?:^|\s)/[^\s]|[?&][a-z0-9_-]+=|\b(?:[a-z0-9-]+\.)+(?:com|net|cn|io|org|cloud)\b|\b(?:[0-9]{1,3}\.){3}[0-9]{1,3}\b|\b(?:authorization|bearer|key|api[_-]?key|access[_-]?key|secret|token|password|cookie|signature|credential|prompt|request[_-]?id|task[_-]?id|trace[_-]?id|idempotency|x[-_]tos|x[-_]amz)\b|请求.?id|任务.?id|追踪.?id|密钥|口令|密码|鉴权|令牌|凭证|签名|提示词|用户输入|请求编号|请求标识|上游任务|上游地址|任务编号|追踪编号|[{}\[\]]|\b(?:sk|ak|pk)[_-][a-z0-9]{4,}\b)`)
var longIdentifier = regexp.MustCompile(`\b[A-Za-z0-9_-]{24,}\b`)

func safeText(s string) string {
	if unsafeText.MatchString(s) {
		return "[内容可能包含敏感信息，已隐藏]"
	}
	// Preserve surrounding error context while never returning opaque IDs or
	// unlabelled long tokens. All other unsafe patterns fail closed above.
	s = longIdentifier.ReplaceAllString(s, "[标识已隐藏]")
	s = strings.Map(func(r rune) rune {
		if r < 32 && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s)
	r := []rune(s)
	if len(r) > 4000 {
		s = string(r[:4000]) + "…"
	}
	return s
}
func ReadDetails(ctx context.Context, db *gorm.DB, keyDir, owner, id string) (*DetailData, error) {
	if !safeID.MatchString(owner) || !safeID.MatchString(id) {
		return nil, errors.New("not found")
	}
	var row DetailRecord
	if e := db.WithContext(ctx).Where("owner = ? AND task_id = ?", owner, id).Take(&row).Error; e != nil {
		return nil, errors.New("not found")
	}
	key, e := keyBytes(keyDir)
	if e != nil {
		return nil, e
	}
	plain, e := decrypt(key, row.Ciphertext, associated(owner, id, row.SourceFingerprint))
	if e != nil {
		return nil, e
	}
	var data DetailData
	if e = json.Unmarshal(plain, &data); e != nil {
		return nil, errors.New("invalid history detail")
	}
	data.Error = safeText(data.Error)
	switch data.ErrorCode {
	case "timeout", "provider_error", "upstream_error", "generation_failed", "request_failed", "task_failed", "chat_stream_incomplete":
	default:
		data.ErrorCode = ""
	}
	for i := range data.Logs {
		data.Logs[i].ID = fmt.Sprintf("%d", i+1)
		data.Logs[i].Message = safeText(data.Logs[i].Message)
		data.Logs[i].Payload = ""
		data.Logs[i].UserID = ""
		data.Logs[i].TaskID = ""
		data.Logs[i].TraceID = ""
		data.Logs[i].RequestID = ""
		if data.Logs[i].Level != "info" && data.Logs[i].Level != "warn" && data.Logs[i].Level != "error" {
			data.Logs[i].Level = "info"
		}
	}
	return &data, nil
}
