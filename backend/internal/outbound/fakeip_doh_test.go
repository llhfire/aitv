package outbound

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestStrictFakeIPLookupOnlyFallsBackForAllFakeDNS(t *testing.T) {
	ctx := context.Background()
	calls := 0
	remote := func(_ context.Context, h string) ([]net.IP, error) {
		calls++
		if h != "example.com" {
			t.Fatal("unexpected name")
		}
		return []net.IP{net.ParseIP("8.8.8.8")}, nil
	}
	for _, tc := range []struct {
		name, host string
		ips        []net.IP
		want       bool
		remote     int
	}{
		{"fake", "example.com", []net.IP{net.ParseIP("198.18.0.1"), net.ParseIP("198.19.255.1")}, true, 1},
		{"public", "example.com", []net.IP{net.ParseIP("8.8.8.8")}, true, 0},
		{"mixed", "example.com", []net.IP{net.ParseIP("198.18.0.1"), net.ParseIP("8.8.8.8")}, false, 0},
		{"private", "example.com", []net.IP{net.ParseIP("10.1.1.1")}, false, 0},
		{"metadata", "example.com", []net.IP{net.ParseIP("169.254.169.254")}, false, 0},
		{"fake literal", "198.18.0.1", []net.IP{net.ParseIP("198.18.0.1")}, false, 0},
		{"localhost", "localhost", []net.IP{net.ParseIP("198.18.0.1")}, false, 0},
		{"local suffix", "foo.localhost", []net.IP{net.ParseIP("198.18.0.1")}, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := calls
			got, err := strictFakeIPLookup(ctx, tc.host, func(context.Context, string) ([]net.IP, error) { return tc.ips, nil }, remote)
			if (err == nil) != tc.want || calls-before != tc.remote {
				t.Fatalf("addresses=%v error=%v calls=%d", got, err, calls-before)
			}
		})
	}
	_, err := strictFakeIPLookup(ctx, "example.com", func(context.Context, string) ([]net.IP, error) { return nil, errors.New("no DNS") }, remote)
	if err == nil {
		t.Fatal("DNS failure was bypassed")
	}
}

func TestStrictFakeIPNetworkSmoke(t *testing.T) {
	if os.Getenv("RUN_FAKEIP_NETWORK_TEST") != "1" {
		t.Skip("explicit network test only")
	}
	t.Setenv("CANVAS_STRICT_FAKE_IP_DOH", "1")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ips, err := resolveStrictPublicHost(ctx, "example.com")
	if err != nil || validPublicIPs(ips) != nil {
		t.Fatalf("validated resolution: %v", err)
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://example.com/", nil)
	resp, err := StrictPublicHTTPSClient(15 * time.Second).Do(req)
	if err != nil {
		t.Fatalf("direct TLS request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
}
func TestStrictFakeIPRejectsMaliciousDoHAnswers(t *testing.T) {
	for _, body := range []string{
		`{"Status":0,"Answer":[{"type":1,"data":"10.0.0.1"}]}`,
		`{"Status":0,"Answer":[{"type":1,"data":"8.8.8.8"},{"type":1,"data":"127.0.0.1"}]}`,
		`{"Status":0,"Answer":[{"type":1,"data":"198.18.1.1"}]}`,
		`{"Status":0,"Answer":[{"type":1,"data":"169.254.169.254"}]}`,
		`{"Status":3,"Answer":[{"type":1,"data":"8.8.8.8"}]}`,
		`{"Answer":[{"type":1,"data":"8.8.8.8"}]}`,
		`{"Status":0,"Answer":[{"type":1,"data":"not-an-ip"}]}`,
		strings.Repeat("x", 65537),
	} {
		if _, err := parseDoHResponse(strings.NewReader(body)); err == nil {
			t.Fatal("unsafe DNS response accepted")
		}
	}
	ips, err := parseDoHResponse(strings.NewReader(`{"Status":0,"Answer":[{"type":5,"data":"alias.example."},{"type":1,"data":"8.8.8.8"}]}`))
	if err != nil || len(ips) != 1 {
		t.Fatal("public result rejected", err)
	}
	badRemote := func(context.Context, string) ([]net.IP, error) { return []net.IP{net.ParseIP("127.0.0.1")}, nil }
	_, err = strictFakeIPLookup(context.Background(), "example.com", func(context.Context, string) ([]net.IP, error) { return []net.IP{net.ParseIP("198.18.0.2")}, nil }, badRemote)
	if err == nil {
		t.Fatal("unsafe remote result accepted")
	}
}
func TestStrictFakeIPRequiresOptInAndDisablesProxy(t *testing.T) {
	t.Setenv("CANVAS_STRICT_FAKE_IP_DOH", "")
	if strictFakeIPEnabled() || StrictPublicHTTPSClient(0).Transport == strictFakeIPTransport {
		t.Fatal("fakeip default enabled")
	}
	t.Setenv("CANVAS_STRICT_FAKE_IP_DOH", "1")
	client := StrictPublicHTTPSClient(0)
	if client.Transport != strictFakeIPTransport || strictFakeIPTransport.Proxy != nil || fakeIPDoHClient.Transport.(*http.Transport).Proxy != nil {
		t.Fatal("proxy bypasses validated addresses")
	}
	req, _ := http.NewRequest(http.MethodGet, "https://example.com", nil)
	if fakeIPDoHClient.CheckRedirect(req, nil) != http.ErrUseLastResponse {
		t.Fatal("DNS redirect allowed")
	}
	for _, name := range []string{"localhost", "one.localhost", "127.0.0.1", "198.18.0.1", "a..b", "-foo.example", "foo.example/evil", "foo.example:443"} {
		if validDoHName(name) {
			t.Fatal("invalid name accepted", name)
		}
	}
}
