package tosassets

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type testTransport func(*http.Request) (*http.Response, error)

func (f testTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestRangeReadRequiresOwnerAndChecksUpstream(t *testing.T) {
	s, _ := fixture(t)
	id, err := put(s, "user-a", "range-key", []byte("0123456789"))
	if err != nil {
		t.Fatal(err)
	}
	s.client = &http.Client{Transport: testTransport(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("Range") != "bytes=2-5" {
			t.Fatal("wrong range")
		}
		return &http.Response{StatusCode: 206, Header: http.Header{"Content-Range": []string{"bytes 2-5/10"}}, Body: io.NopCloser(strings.NewReader("2345")), ContentLength: 4}, nil
	})}
	_, body, status, size, cr, err := s.OpenRange(context.Background(), "user-a", *id, "bytes=2-5")
	if err != nil || status != 206 || size != 4 || cr != "bytes 2-5/10" {
		t.Fatalf("range: %v", err)
	}
	b, _ := io.ReadAll(body)
	body.Close()
	if string(b) != "2345" {
		t.Fatal("incorrect bytes")
	}
	if _, _, _, _, _, err = s.OpenRange(context.Background(), "user-b", *id, ""); err == nil {
		t.Fatal("foreign read succeeded")
	}
	if _, _, _, _, _, err = s.OpenRange(context.Background(), "user-a", *id, "bytes=0-1,4-6"); err == nil {
		t.Fatal("multiple ranges accepted")
	}
	s.client = &http.Client{Transport: testTransport(func(*http.Request) (*http.Response, error) { return nil, errors.New("secret in upstream URL") })}
	if _, _, _, _, _, err = s.OpenRange(context.Background(), "user-a", *id, ""); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatal("upstream URL leaked")
	}
}
