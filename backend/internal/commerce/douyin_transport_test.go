package commerce

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type cancelledDouyinBody struct{}

func (cancelledDouyinBody) Read([]byte) (int, error) { return 0, context.Canceled }
func (cancelledDouyinBody) Close() error             { return nil }

func TestDouyinTransportPreservesCancellationAndTimeout(t *testing.T) {
	client := NewDouyinGoodsClient(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})})
	t.Run("cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := client.getJSON(ctx, "https://example.test/?token=secret-fixture", nil, time.Second)
		if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "secret-fixture") {
			t.Fatalf("unexpected error: %v", err)
		}
	})
	t.Run("deadline", func(t *testing.T) {
		_, err := client.getJSON(context.Background(), "https://example.test/?token=secret-fixture", nil, time.Millisecond)
		if !errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "secret-fixture") {
			t.Fatalf("unexpected error: %v", err)
		}
	})
	t.Run("body read", func(t *testing.T) {
		client := NewDouyinGoodsClient(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: cancelledDouyinBody{}, Header: make(http.Header)}, nil
		})})
		_, err := client.getJSON(context.Background(), "https://example.test", nil, time.Second)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("unexpected error: %v", err)
		}
	})
	t.Run("ordinary upstream response", func(t *testing.T) {
		client := NewDouyinGoodsClient(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusBadGateway, Body: io.NopCloser(strings.NewReader("failed")), Header: make(http.Header)}, nil
		})})
		_, err := client.getJSON(context.Background(), "https://example.test", nil, time.Second)
		if !errors.Is(err, ErrDouyinUpstream) {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}

func TestMallShortLinkNeverFallsBackToVideoProvider(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		target  string
		failure error
		want    error
	}{
		{"missing redirect", 200, "", nil, ErrDouyinResolve},
		{"expired", 404, "", nil, ErrDouyinResolve},
		{"foreign redirect", 302, "https://example.org/?url=https://www.douyin.com/video/12345", nil, ErrDouyinResolve},
		{"unknown product", 302, "https://haohuo.jinritemai.com/detail?id=invalid", nil, ErrDouyinResolve},
		{"upstream", 502, "", nil, ErrDouyinUpstream},
		{"cancelled", 0, "", context.Canceled, context.Canceled},
		{"timeout", 0, "", context.DeadlineExceeded, context.DeadlineExceeded},
		{"connection", 0, "", errors.New("sensitive-fixture"), ErrDouyinUpstream},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := NewDouyinGoodsClient(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host != "v.douyin.com" || r.Header.Get("Authorization") != "" {
					t.Fatal("unexpected authenticated request or destination")
				}
				if tc.failure != nil {
					return nil, tc.failure
				}
				return &http.Response{Request: r, StatusCode: tc.status, Header: http.Header{"Location": []string{tc.target}}, Body: http.NoBody}, nil
			})})
			client.ResolveTikHub = func(context.Context) (string, string, error) {
				t.Fatal("unresolved short link requested TikHub credentials")
				return "", "", nil
			}
			_, err := client.FetchGoods(context.Background(), "【抖音商城】v.douyin.com/mall-example/")
			if !errors.Is(err, tc.want) || strings.Contains(err.Error(), "sensitive-fixture") {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
