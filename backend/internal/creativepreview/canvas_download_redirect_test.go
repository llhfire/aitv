package creativepreview

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCanvasDownloadFollowsSafeRedirectAndRejectsPrivateDestination(t *testing.T) {
	t.Setenv("CREATIVE_ALLOW_LOOPBACK_MODELS", "1")
	download := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, header := range []string{"Authorization", "Proxy-Authorization", "Cookie", "Referer"} {
			if r.Header.Get(header) != "" {
				t.Errorf("redirect forwarded %s", header)
			}
		}
		_, _ = w.Write([]byte("media"))
	}))
	defer download.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/private" {
			http.Redirect(w, r, "http://169.254.169.254/metadata", http.StatusFound)
			return
		}
		http.Redirect(w, r, download.URL+"/media", http.StatusFound)
	}))
	defer redirect.Close()
	s := &Server{}
	resp, err := s.canvasOpenDownload(context.Background(), redirect.URL+"/media", 1024)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || string(body) != "media" {
		t.Fatalf("download = %q, error = %v", body, err)
	}
	if resp, err := s.canvasOpenDownload(context.Background(), redirect.URL+"/private", 1024); err == nil {
		resp.Body.Close()
		t.Fatal("unsafe redirect was accepted")
	}
}
