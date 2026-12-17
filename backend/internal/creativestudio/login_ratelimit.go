package creativestudio

import (
	"container/list"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	defaultLoginRateLimitFailures = 10
	defaultLoginRateLimitWindow   = 5 * time.Minute
	defaultLoginRateLimitEntries  = 4096
	loginRateLimitMessage         = "登录尝试过于频繁，请稍后再试"
)

type loginFailureEntry struct {
	ip       string
	failures []time.Time
}

// loginRateLimiter is a bounded, per-client-IP sliding-window limiter for
// failed login attempts. Only failed authentications consume quota and a
// successful login clears the IP's failure history. The entry map is capped
// with LRU eviction so an IP spray cannot grow memory without bound.
type loginRateLimiter struct {
	mu          sync.Mutex
	maxFailures int
	window      time.Duration
	maxEntries  int
	now         func() time.Time
	entries     map[string]*list.Element
	order       *list.List
}

func newLoginRateLimiter(maxFailures int, window time.Duration) *loginRateLimiter {
	if maxFailures <= 0 {
		maxFailures = defaultLoginRateLimitFailures
	}
	if window <= 0 {
		window = defaultLoginRateLimitWindow
	}
	return &loginRateLimiter{
		maxFailures: maxFailures,
		window:      window,
		maxEntries:  defaultLoginRateLimitEntries,
		now:         func() time.Time { return time.Now() },
		entries:     map[string]*list.Element{},
		order:       list.New(),
	}
}

func (l *loginRateLimiter) pruneLocked(entry *loginFailureEntry, now time.Time) {
	cutoff := now.Add(-l.window)
	kept := entry.failures[:0]
	for _, ts := range entry.failures {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	entry.failures = kept
}

func (l *loginRateLimiter) removeLocked(ip string, element *list.Element) {
	delete(l.entries, ip)
	l.order.Remove(element)
}

func (l *loginRateLimiter) evictLocked() {
	if l.maxEntries <= 0 {
		l.maxEntries = defaultLoginRateLimitEntries
	}
	for l.order.Len() >= l.maxEntries {
		back := l.order.Back()
		if back == nil {
			return
		}
		entry := back.Value.(*loginFailureEntry)
		l.removeLocked(entry.ip, back)
	}
}

// allow reports whether ip may attempt to authenticate. It is a pure check:
// callers must invoke recordFailure only after a failed credential check.
func (l *loginRateLimiter) allow(ip string) bool {
	if l == nil || ip == "" {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	element, ok := l.entries[ip]
	if !ok {
		return true
	}
	entry := element.Value.(*loginFailureEntry)
	l.pruneLocked(entry, l.now())
	if len(entry.failures) == 0 {
		l.removeLocked(ip, element)
		return true
	}
	l.order.MoveToFront(element)
	return len(entry.failures) < l.maxFailures
}

func (l *loginRateLimiter) recordFailure(ip string) {
	if l == nil || ip == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	element, ok := l.entries[ip]
	var entry *loginFailureEntry
	if ok {
		entry = element.Value.(*loginFailureEntry)
		l.pruneLocked(entry, now)
		l.order.MoveToFront(element)
	} else {
		l.evictLocked()
		entry = &loginFailureEntry{ip: ip}
		element = l.order.PushFront(entry)
		l.entries[ip] = element
	}
	entry.failures = append(entry.failures, now)
	if len(entry.failures) > l.maxFailures {
		entry.failures = entry.failures[len(entry.failures)-l.maxFailures:]
	}
}

func (l *loginRateLimiter) recordSuccess(ip string) {
	if l == nil || ip == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if element, ok := l.entries[ip]; ok {
		l.removeLocked(ip, element)
	}
}

// loginClientIP resolves the client address used for login throttling. It only
// trusts X-Forwarded-For when the direct peer is a loopback or private reverse
// proxy, and reads the last valid hop (the one appended by that proxy).
func loginClientIP(r *http.Request) string {
	if r == nil {
		return ""
	}
	peer := strings.TrimSpace(r.RemoteAddr)
	if host, _, err := net.SplitHostPort(peer); err == nil {
		peer = host
	}
	peer = strings.Trim(peer, "[]")
	peerIP := net.ParseIP(peer)
	if peerIP != nil && (peerIP.IsLoopback() || peerIP.IsPrivate()) {
		if raw := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); raw != "" {
			parts := strings.Split(raw, ",")
			for i := len(parts) - 1; i >= 0; i-- {
				if ip := net.ParseIP(strings.TrimSpace(parts[i])); ip != nil {
					return ip.String()
				}
			}
		}
	}
	if peerIP != nil {
		return peerIP.String()
	}
	if peer == "" {
		return "unknown"
	}
	return peer
}
