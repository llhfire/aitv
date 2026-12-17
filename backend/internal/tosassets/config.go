package tosassets

import (
	"bufio"
	"errors"
	"infinite-canvas/backend/internal/referencestorage"
	"os"
	"path/filepath"
	"strings"
)

// LoadPrivateConfig reads a server-only TOS env file without placing keys on
// the command line. The caller must not include its contents in logs.
func LoadPrivateConfig(path string) (referencestorage.Config, error) {
	if !filepath.IsAbs(path) {
		return referencestorage.Config{}, errors.New("TOS 配置文件路径无效")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return referencestorage.Config{}, errors.New("TOS 配置文件必须为私有文件")
	}
	f, err := os.Open(path)
	if err != nil {
		return referencestorage.Config{}, errors.New("TOS 配置文件不可读取")
	}
	defer f.Close()
	fields := map[string]string{}
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		line = strings.TrimPrefix(line, "export ")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch k {
		case "TOS_BUCKET", "TOS_REGION", "TOS_ENDPOINT", "TOS_ACCESS_KEY_ID", "TOS_SECRET_ACCESS_KEY":
			fields[k] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	if scanner.Err() != nil {
		return referencestorage.Config{}, errors.New("TOS 配置无法读取")
	}
	c := referencestorage.Config{Enabled: true, Bucket: fields["TOS_BUCKET"], Region: fields["TOS_REGION"], Endpoint: fields["TOS_ENDPOINT"], PublicBaseURL: fields["TOS_ENDPOINT"], AccessKeyID: fields["TOS_ACCESS_KEY_ID"], SecretAccessKey: fields["TOS_SECRET_ACCESS_KEY"], SignedRead: true}
	if err = c.Validate(); err != nil {
		return referencestorage.Config{}, errors.New("TOS 配置无效")
	}
	return c, nil
}
