package creativestudio

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLoginRateLimitHTTPBlocksAfterTenFailuresAndResets(t *testing.T) {
	store, _ := fixture(t)
	ctx := context.Background()
	secret := "fixture-login-secret-123"
	if err := store.BootstrapAdmin(ctx, "admin@example.test", secret); err != nil {
		t.Fatal(err)
	}
	const origin = "http://127.0.0.1:8893"
	h, err := HTTPHandler(store, origin, true)
	if err != nil {
		t.Fatal(err)
	}
	login := func(remoteAddr, username, password string) *httptest.ResponseRecorder {
		t.Helper()
		var body bytes.Buffer
		if err := json.NewEncoder(&body).Encode(map[string]string{"username": username, "secret": password}); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, origin+"/creative-auth/login", &body)
		req.RemoteAddr = remoteAddr
		req.Header.Set("Origin", origin)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	const blockedIP = "203.0.113.7:4001"
	// An invalid username short-circuits before PBKDF2 while still taking the
	// failed-authentication branch in the handler.
	for i := 0; i < 10; i++ {
		if res := login(blockedIP, "ab", "wrong-secret"); res.Code != http.StatusUnauthorized {
			t.Fatalf("failure %d = %d %s", i+1, res.Code, res.Body)
		}
	}
	blocked := login(blockedIP, "admin@example.test", secret)
	if blocked.Code != http.StatusTooManyRequests {
		t.Fatalf("11th attempt = %d %s", blocked.Code, blocked.Body)
	}
	if !strings.Contains(blocked.Body.String(), "登录尝试过于频繁，请稍后再试") {
		t.Fatalf("rate limit message missing: %s", blocked.Body)
	}

	// A different client IP is isolated from the blocked IP's failure window.
	if res := login("203.0.113.8:4001", "admin@example.test", secret); res.Code != http.StatusOK {
		t.Fatalf("isolated IP login = %d %s", res.Code, res.Body)
	}

	// A successful login clears the IP's failure history: nine failures, one
	// success, then ten more failures must still return 401 rather than 429.
	const resetIP = "203.0.113.9:4001"
	for i := 0; i < 9; i++ {
		if res := login(resetIP, "ab", "wrong-secret"); res.Code != http.StatusUnauthorized {
			t.Fatalf("pre-success failure %d = %d", i+1, res.Code)
		}
	}
	if res := login(resetIP, "admin@example.test", secret); res.Code != http.StatusOK {
		t.Fatalf("success before reset = %d %s", res.Code, res.Body)
	}
	for i := 0; i < 10; i++ {
		if res := login(resetIP, "ab", "wrong-secret"); res.Code != http.StatusUnauthorized {
			t.Fatalf("post-success failure %d = %d (counter was not reset)", i+1, res.Code)
		}
	}
	if res := login(resetIP, "admin@example.test", secret); res.Code != http.StatusTooManyRequests {
		t.Fatalf("post-success 11th attempt = %d %s", res.Code, res.Body)
	}
}

func TestLoginRateLimitWindowEvictionIsolationAndConcurrency(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	l := newLoginRateLimiter(10, 5*time.Minute)
	l.maxEntries = 4
	l.now = func() time.Time { return now }

	if !l.allow("198.51.100.1") {
		t.Fatal("fresh IP blocked")
	}
	for i := 0; i < 10; i++ {
		l.recordFailure("198.51.100.1")
	}
	if l.allow("198.51.100.1") {
		t.Fatal("10th failure did not block IP")
	}
	if !l.allow("198.51.100.2") {
		t.Fatal("distinct IP was not isolated")
	}
	l.recordSuccess("198.51.100.1")
	if !l.allow("198.51.100.1") {
		t.Fatal("successful login did not reset failure counter")
	}

	// Sliding window expiry restores access after five minutes.
	l.recordFailure("198.51.100.3")
	for i := 0; i < 9; i++ {
		l.recordFailure("198.51.100.3")
	}
	if l.allow("198.51.100.3") {
		t.Fatal("window limit not enforced")
	}
	now = now.Add(5*time.Minute + time.Second)
	if !l.allow("198.51.100.3") {
		t.Fatal("expired failures still block IP")
	}

	// The bounded map evicts oldest entries under IP spray.
	for i := 0; i < 200; i++ {
		l.recordFailure(fmt.Sprintf("10.%d.%d.1", i/250, i%250))
	}
	l.mu.Lock()
	if len(l.entries) > l.maxEntries || l.order.Len() > l.maxEntries {
		t.Fatalf("limiter map grew unbounded: entries=%d order=%d", len(l.entries), l.order.Len())
	}
	l.mu.Unlock()

	// Concurrent checks and updates must remain race-free.
	var wg sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			ip := "192.0.2.10"
			for i := 0; i < 200; i++ {
				_ = l.allow(ip)
				if i%3 == 0 {
					l.recordFailure(ip)
				} else if i%7 == 0 {
					l.recordSuccess(ip)
				}
			}
		}(worker)
	}
	wg.Wait()
}

func TestLoginRateLimitClientIPTrust(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8893/creative-auth/login", nil)
	req.RemoteAddr = "198.51.100.20:4321"
	req.Header.Set("X-Forwarded-For", "1.2.3.4")
	if got := loginClientIP(req); got != "198.51.100.20" {
		t.Fatalf("public peer trusted X-Forwarded-For: %s", got)
	}
	req.RemoteAddr = "127.0.0.1:4321"
	req.Header.Set("X-Forwarded-For", "1.2.3.4, 198.51.100.9")
	if got := loginClientIP(req); got != "198.51.100.9" {
		t.Fatalf("trusted proxy client IP = %s", got)
	}
	req.Header.Del("X-Forwarded-For")
	if got := loginClientIP(req); got != "127.0.0.1" {
		t.Fatalf("loopback peer without header = %s", got)
	}
}
