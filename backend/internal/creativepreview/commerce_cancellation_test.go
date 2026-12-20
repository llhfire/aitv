package creativepreview

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"testing"
)

func TestCommerceParseGoodsReportsTransportCancellation(t *testing.T) {
	env := newCommerceTestEnv(t)
	env.enableExternalConfigs()
	projectID := commerceProjectID(t, env.createProject(env.f.at, env.f.a.ID, ""))
	tests := []struct {
		name   string
		cause  error
		status int
		reason string
	}{
		{"cancelled", context.Canceled, http.StatusRequestTimeout, "request_cancelled"},
		{"deadline", context.DeadlineExceeded, http.StatusGatewayTimeout, "goods_fetch_timeout"},
		{"ordinary upstream error", errors.New("private-token-fixture"), http.StatusBadGateway, "goods_fetch_failed"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env.f.server.commerceHTTPClient = &http.Client{Transport: commerceRoundTripFunc(func(*http.Request) (*http.Response, error) {
				return nil, tc.cause
			})}
			rec := env.parseGoods(env.f.at, env.f.a.ID, projectID, "3672003964410397034")
			if rec.Code != tc.status || canvasBindErrorReason(t, rec) != tc.reason {
				t.Fatalf("response = %d %s; want %d %s", rec.Code, rec.Body, tc.status, tc.reason)
			}
			if strings.Contains(rec.Body.String(), "private-token-fixture") {
				t.Fatalf("response leaked transport error: %s", rec.Body)
			}
		})
	}
}

func TestCommerceGoodsFailureDiagnostics(t *testing.T) {
	env := newCommerceTestEnv(t)
	env.enableExternalConfigs()
	id := commerceProjectID(t, env.createProject(env.f.at, env.f.a.ID, ""))
	var diagnostics bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&diagnostics)
	t.Cleanup(func() { log.SetOutput(previous) })

	for _, tc := range []struct {
		input                    string
		httpCode                 int
		body                     string
		status                   int
		reason, provider, detail string
	}{
		{"https://www.douyin.com/video/12345", 401, "", 503, "goods_auth_failed", "TikHub", "HTTP 401"},
		{"3672003964410397034", 403, "", 503, "goods_auth_failed", "JustOneAPI", "HTTP 403"},
		{"3672003964410397034", 429, "", 429, "goods_rate_limited", "JustOneAPI", "HTTP 429"},
		{"3672003964410397034", 503, "private-fixture", 502, "goods_fetch_failed", "JustOneAPI", "HTTP 503"},
		{"3672003964410397034", 200, `{"data":{"name":"private-fixture"}}`, 502, "goods_fetch_failed", "JustOneAPI", "业务码异常"},
		{"3672003964410397034", 200, `{"code":601,"message":"private-fixture"}`, 503, "goods_quota_exhausted", "JustOneAPI", "code=601"},
		{"https://www.douyin.com/video/12345", 200, `{"code":500,"message":"private-fixture"}`, 502, "goods_fetch_failed", "TikHub", "code=500"},
		{"3672003964410397034", 0, "", 502, "goods_fetch_failed", "JustOneAPI", "请求失败"},
	} {
		diagnostics.Reset()
		env.f.server.commerceHTTPClient = &http.Client{Transport: commerceRoundTripFunc(func(*http.Request) (*http.Response, error) {
			if tc.httpCode == 0 {
				return nil, errors.New("private-fixture")
			}
			return &http.Response{StatusCode: tc.httpCode, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})}
		rec := env.parseGoods(env.f.at, env.f.a.ID, id, tc.input)
		if rec.Code != tc.status || canvasBindErrorReason(t, rec) != tc.reason {
			t.Fatalf("expected %s, got %d %s", tc.reason, rec.Code, rec.Body)
		}
		if !strings.Contains(diagnostics.String(), tc.provider) || !strings.Contains(diagnostics.String(), tc.detail) {
			t.Fatalf("missing %s %s diagnostic", tc.provider, tc.detail)
		}
		for _, secret := range []string{"private-fixture", "secret-token", tc.input, "token="} {
			if strings.Contains(diagnostics.String()+rec.Body.String(), secret) {
				t.Fatal("upstream detail leaked")
			}
		}
	}
}
