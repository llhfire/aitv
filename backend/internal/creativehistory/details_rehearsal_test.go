package creativehistory

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestRealDetailsRehearsal(t *testing.T) {
	sourcePath, targetPath, keyDir := os.Getenv("CREATIVE_HISTORY_TEST_SOURCE"), os.Getenv("CREATIVE_HISTORY_TEST_TARGET"), os.Getenv("CREATIVE_HISTORY_TEST_KEYDIR")
	if sourcePath == "" || targetPath == "" || keyDir == "" {
		t.Skip("requires isolated rehearsal")
	}
	open := func(dsn string) *gorm.DB {
		db, e := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		if e != nil {
			t.Fatal(e)
		}
		s, _ := db.DB()
		t.Cleanup(func() { s.Close() })
		return db
	}
	src := open("file:" + sourcePath + "?mode=ro&immutable=1")
	dst := open("file:" + targetPath + "?mode=ro")
	key, e := keyBytes(keyDir)
	if e != nil {
		t.Fatal(e)
	}
	var recs []DetailRecord
	if e = dst.Find(&recs).Error; e != nil {
		t.Fatal(e)
	}
	errorsCount, logsCount, readableErrors, readableLogs := 0, 0, 0, 0
	for _, rec := range recs {
		var task sourceTask
		if e = src.Table("tasks").Select("id,user_id,error,error_code").Where("id=?", rec.TaskID).Take(&task).Error; e != nil {
			t.Fatal(e)
		}
		var original []sourceLog
		if e = src.Table("task_logs").Select("id,user_id,task_id,trace_id,request_id,level,message,payload,created_at").Where("task_id=? AND user_id=?", rec.TaskID, task.UserID).Order("created_at,id").Find(&original).Error; e != nil {
			t.Fatal(e)
		}
		plain, e := decrypt(key, rec.Ciphertext, associated(rec.Owner, rec.TaskID, rec.SourceFingerprint))
		if e != nil {
			t.Fatal(e)
		}
		var got DetailData
		if e = json.Unmarshal(plain, &got); e != nil {
			t.Fatal(e)
		}
		if got.Error != task.Error || got.ErrorCode != task.ErrorCode || len(got.Logs) != len(original) {
			t.Fatal("source detail mismatch")
		}
		for i, l := range original {
			want := DetailLog{ID: l.ID, UserID: l.UserID, TaskID: l.TaskID, TraceID: l.TraceID, RequestID: l.RequestID, Level: l.Level, Message: l.Message, Payload: l.Payload, CreatedAt: l.CreatedAt}
			if got.Logs[i].ID != want.ID || got.Logs[i].UserID != want.UserID || got.Logs[i].TaskID != want.TaskID || got.Logs[i].TraceID != want.TraceID || got.Logs[i].RequestID != want.RequestID || got.Logs[i].Level != want.Level || got.Logs[i].Message != want.Message || got.Logs[i].Payload != want.Payload || !got.Logs[i].CreatedAt.Equal(want.CreatedAt) {
				t.Fatal("source log mismatch")
			}
		}
		display, e := ReadDetails(context.Background(), dst, keyDir, rec.Owner, rec.TaskID)
		if e != nil {
			t.Fatal(e)
		}
		if task.Error != "" {
			errorsCount++
			if display.Error != "[内容可能包含敏感信息，已隐藏]" && strings.TrimSpace(strings.ReplaceAll(display.Error, "[标识已隐藏]", "")) != "" {
				readableErrors++
			}
		}
		logsCount += len(original)
		for _, l := range display.Logs {
			if l.Message != "" && l.Message != "[内容可能包含敏感信息，已隐藏]" && strings.TrimSpace(strings.ReplaceAll(l.Message, "[标识已隐藏]", "")) != "" {
				readableLogs++
			}
		}
	}
	t.Logf("verified task records=%d errors=%d logs=%d readable_errors=%d readable_logs=%d", len(recs), errorsCount, logsCount, readableErrors, readableLogs)
}
