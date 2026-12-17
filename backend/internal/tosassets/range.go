package tosassets

import (
	"context"
	"errors"
	"fmt"
	"infinite-canvas/backend/internal/model"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// OpenRange proxies a single validated byte range from the private bucket. It
// never exposes signed URLs and never follows an object-store redirect.
func (s *Store) OpenRange(ctx context.Context, owner, id, header string) (*model.Resource, io.ReadCloser, int, int64, string, error) {
	res, url, err := s.PresignDownloadURL(ctx, owner, id, "inline")
	if err != nil {
		return nil, nil, 0, 0, "", err
	}
	start, end := int64(0), res.Size-1
	partial := false
	if header != "" {
		if !strings.HasPrefix(header, "bytes=") || strings.Contains(header, ",") {
			return nil, nil, 0, 0, "", errors.New("无效的读取范围")
		}
		left, right, ok := strings.Cut(strings.TrimPrefix(header, "bytes="), "-")
		if !ok {
			return nil, nil, 0, 0, "", errors.New("无效的读取范围")
		}
		if left == "" {
			n, e := strconv.ParseInt(right, 10, 64)
			if e != nil || n <= 0 {
				return nil, nil, 0, 0, "", errors.New("无效的读取范围")
			}
			if n < res.Size {
				start = res.Size - n
			}
		} else {
			var e error
			start, e = strconv.ParseInt(left, 10, 64)
			if e != nil || start < 0 || start >= res.Size {
				return nil, nil, 0, 0, "", errors.New("无效的读取范围")
			}
			if right != "" {
				end, e = strconv.ParseInt(right, 10, 64)
				if e != nil || end < start {
					return nil, nil, 0, 0, "", errors.New("无效的读取范围")
				}
				if end >= res.Size {
					end = res.Size - 1
				}
			}
		}
		partial = true
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, nil, 0, 0, "", errors.New("TOS 读取请求无效")
	}
	contentRange := ""
	if partial {
		contentRange = fmt.Sprintf("bytes %d-%d/%d", start, end, res.Size)
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))
	}
	response, err := s.client.Do(req)
	if err != nil {
		return nil, nil, 0, 0, "", errors.New("TOS 素材读取失败")
	}
	status := http.StatusOK
	if partial {
		status = http.StatusPartialContent
	}
	length := end - start + 1
	if response.StatusCode != status || (response.ContentLength >= 0 && response.ContentLength != length) || (partial && response.Header.Get("Content-Range") != contentRange) {
		response.Body.Close()
		return nil, nil, 0, 0, "", errors.New("TOS 素材返回不匹配")
	}
	return res, response.Body, status, length, contentRange, nil
}
