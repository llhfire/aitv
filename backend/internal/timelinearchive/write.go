package timelinearchive

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"infinite-canvas/backend/internal/canvas"
)

// Write streams each original once, verifying its full length before continuing.
// The caller publishes only a closed, successful archive.
func (p Plan) Write(ctx context.Context, dst io.Writer, source canvas.ArchiveSource, progress func(int64)) error {
	archive := zip.NewWriter(dst)
	written := int64(0)
	buf := make([]byte, 128<<10)
	for _, file := range p.Files {
		if err := ctx.Err(); err != nil {
			return err
		}
		entry, err := archive.CreateHeader(&zip.FileHeader{Name: file.Path, Method: zip.Store})
		if err != nil {
			return errors.New("无法写入素材包")
		}
		media, err := source.OpenArchiveMedia(ctx, file.ID)
		if err != nil || media.Body == nil || media.Bytes != file.Size {
			if media.Body != nil {
				_ = media.Body.Close()
			}
			return fmt.Errorf("无法读取原文件「%s」，请检查素材后重试", file.Path)
		}
		reader := io.LimitReader(media.Body, file.Size+1)
		var count int64
		for {
			if err = ctx.Err(); err != nil {
				break
			}
			var n int
			n, err = reader.Read(buf)
			if n > 0 {
				if _, writeErr := entry.Write(buf[:n]); writeErr != nil {
					_ = media.Body.Close()
					return errors.New("写入素材包失败，请检查临时存储空间")
				}
				count += int64(n)
				if progress != nil {
					progress(written + count)
				}
			}
			if err != nil {
				break
			}
		}
		_ = media.Body.Close()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != io.EOF || count != file.Size {
			return fmt.Errorf("原文件「%s」读取不完整，请重试", file.Path)
		}
		written += count
	}
	for _, item := range []struct{ name, data string }{
		{"字幕/完整字幕.srt", p.SRT},
		{"字幕/完整文案.txt", p.Text},
		{"素材清单.csv", p.Manifest},
	} {
		if item.data == "" {
			continue
		}
		entry, err := archive.Create(item.name)
		if err != nil {
			return errors.New("无法创建字幕或清单")
		}
		if _, err = io.Copy(entry, strings.NewReader(item.data)); err != nil {
			return errors.New("无法写入字幕或清单")
		}
	}
	if err := archive.Close(); err != nil {
		return errors.New("素材包保存失败")
	}
	return ctx.Err()
}
