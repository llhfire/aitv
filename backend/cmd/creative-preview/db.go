package main

import (
	"errors"
	"net/url"
	"os"
	"strings"

	_ "infinite-canvas/backend/internal/database/pgdriver"
	"infinite-canvas/backend/internal/loopbackhost"
)

const (
	previewDatabaseURLEnv = "CREATIVE_DATABASE_URL"
	previewProdModeEnv    = "CREATIVE_PROD_MODE"
	previewOriginEnv      = "CREATIVE_ORIGIN"
	previewListenHostEnv  = "CREATIVE_LISTEN_HOST"
)

func previewOriginDefault() string {
	if origin := strings.TrimSpace(os.Getenv(previewOriginEnv)); origin != "" {
		return origin
	}
	return strings.TrimSpace(os.Getenv("CANVAS_WEB_PUBLIC_ORIGIN"))
}

func previewProdModeEnabled(flagValue bool, getenv func(string) string) bool {
	if flagValue {
		return true
	}
	value := strings.ToLower(strings.TrimSpace(getenv(previewProdModeEnv)))
	return value == "1" || value == "true"
}

func validateProdEnvironment(getenv func(string) string) error {
	if strings.TrimSpace(getenv("CREATIVE_ALLOW_LOOPBACK_MODELS")) == "1" {
		return errors.New("生产模式禁止启用 CREATIVE_ALLOW_LOOPBACK_MODELS")
	}
	if strings.TrimSpace(getenv("CANVAS_STRICT_FAKE_IP_DOH")) == "1" {
		return errors.New("生产模式禁止启用 CANVAS_STRICT_FAKE_IP_DOH")
	}
	return nil
}

func isPostgresURL(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(lower, "postgres://") || strings.HasPrefix(lower, "postgresql://")
}

// validatePreviewDatabaseURL accepts an optional PostgreSQL connection string
// and fails closed on malformed or non-PostgreSQL values. Empty input keeps the
// isolated SQLite preview behavior unchanged.
func validatePreviewDatabaseURL(raw string) (string, bool, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false, nil
	}
	if !isPostgresURL(trimmed) {
		return "", false, errors.New("数据库连接串必须以 postgres:// 或 postgresql:// 开头")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed == nil || parsed.Host == "" {
		return "", false, errors.New("数据库连接串无效")
	}
	return trimmed, true, nil
}

// validateProdOrigin requires a public HTTPS origin in production mode; loopback
// HTTP origins are only accepted for the isolated local preview.
func validateProdOrigin(origin string) error {
	parsed, err := url.Parse(strings.TrimSpace(origin))
	if err != nil || parsed == nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil ||
		parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return errors.New("生产模式必须配置非回环 HTTPS 来源地址（-origin 或 CREATIVE_ORIGIN）")
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "" || loopbackhost.IsLoopbackHost(host) {
		return errors.New("生产模式来源地址不能使用回环主机")
	}
	return nil
}
