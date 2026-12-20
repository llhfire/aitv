package referencestorage

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOwnedStorageScopesKeysAndDoesNotExposeCredentials(t *testing.T) {
	path := filepath.Join(t.TempDir(), "media.png")
	content := []byte("fixture image bytes for object store test")
	if err := os.WriteFile(path, content, 0600); err != nil {
		t.Fatal(err)
	}
	// Signing validates both hosts. Use loopback literals so this mocked storage
	// test never depends on DNS for nonexistent subdomains of example.com.
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	cfg := Config{Enabled: true, Endpoint: "https://127.0.0.1:9443", PublicBaseURL: "https://127.0.0.1:9444", Bucket: "fixture", Region: "cn-beijing", AccessKeyID: "fixture-access", SecretAccessKey: "fixture-private-secret", SignedRead: true}
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodPut {
			data, err := io.ReadAll(r.Body)
			if err != nil || !bytes.Equal(data, content) {
				t.Fatal("wrong bytes")
			}
			if !strings.Contains(r.URL.Path, "/creative-studio/users/") {
				t.Fatal("missing owner namespace")
			}
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(content)), Header: make(http.Header), Request: r}, nil
	})}
	a, err := uploadOwned(context.Background(), cfg, path, "user-a", client)
	if err != nil {
		t.Fatal(err)
	}
	b, err := uploadOwned(context.Background(), cfg, path, "user-b", client)
	if err != nil {
		t.Fatal(err)
	}
	if a.Key == b.Key || a.SHA256 != b.SHA256 || a.Size != int64(len(content)) {
		t.Fatal("objects were not separated by account")
	}
	if strings.Contains(a.Key, "user-a") || strings.Contains(a.Key, cfg.SecretAccessKey) || strings.Contains(a.Key, "?") {
		t.Fatal("object key exposes identity or credentials")
	}
	link, err := SignedOwnedRead(context.Background(), cfg, "user-a", a.Key)
	if err != nil || !strings.Contains(link, "X-Amz-Signature=") || !strings.Contains(link, "X-Amz-Expires=900") {
		t.Fatal("missing signed link")
	}
	if _, err = SignedOwnedRead(context.Background(), cfg, "user-b", a.Key); err == nil {
		t.Fatal("cross-account signing permitted")
	}
	link, err = SignedOwnedModelRead(context.Background(), cfg, "user-a", a.Key)
	if err != nil || !strings.Contains(link, "X-Amz-Expires=43200") {
		t.Fatal("wrong model input expiry")
	}
	if _, err = SignedOwnedModelRead(context.Background(), cfg, "user-b", a.Key); err == nil {
		t.Fatal("cross-account model signing permitted")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, content) {
		t.Fatal("original changed")
	}
}
