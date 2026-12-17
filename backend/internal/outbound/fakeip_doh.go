package outbound

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"
)

// This opt-in is for local Fake-IP/TUN development only. It never enables
// private targets or sends user traffic through the local proxy.
func strictFakeIPEnabled() bool { return os.Getenv("CANVAS_STRICT_FAKE_IP_DOH") == "1" }

var fakeIPPrefix = netip.MustParsePrefix("198.18.0.0/15")

func validPublicIPs(ips []net.IP) error {
	if len(ips) == 0 || len(ips) > 32 {
		return BadAuthRequest("外部服务域名没有可用地址")
	}
	for _, ip := range ips {
		if blockedLinkLocalOrSpecialIP(ip) || blockedOutboundIP(ip) || blockedCustomRelayIP(ip) {
			return BadAuthRequest("不允许访问本机、内网或保留地址")
		}
	}
	return nil
}
func allFakeIPs(ips []net.IP) bool {
	if len(ips) == 0 || len(ips) > 32 {
		return false
	}
	for _, ip := range ips {
		addr, ok := netip.AddrFromSlice(ip)
		if !ok || !fakeIPPrefix.Contains(addr.Unmap()) {
			return false
		}
	}
	return true
}
func validDoHName(host string) bool {
	if host == "" || len(host) > 253 || net.ParseIP(host) != nil || host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return false
	}
	parts := strings.Split(host, ".")
	if len(parts) < 2 {
		return false
	}
	for _, p := range parts {
		if len(p) == 0 || len(p) > 63 || p[0] == '-' || p[len(p)-1] == '-' {
			return false
		}
		for _, r := range p {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

type dohAnswer struct {
	Status *int `json:"Status"`
	Answer []struct {
		Type int    `json:"type"`
		Data string `json:"data"`
	} `json:"Answer"`
}

func parseDoHResponse(r io.Reader) ([]net.IP, error) {
	b, err := io.ReadAll(io.LimitReader(r, 65537))
	if err != nil || len(b) > 65536 {
		return nil, errors.New("DNS response unavailable")
	}
	var result dohAnswer
	if json.Unmarshal(b, &result) != nil || result.Status == nil || *result.Status != 0 || len(result.Answer) > 64 {
		return nil, errors.New("invalid DNS response")
	}
	var ips []net.IP
	for _, a := range result.Answer {
		if a.Type == 1 {
			ip := net.ParseIP(a.Data)
			if ip == nil || ip.To4() == nil {
				return nil, errors.New("invalid DNS address")
			}
			ips = append(ips, ip)
		}
	}
	if err = validPublicIPs(ips); err != nil {
		return nil, err
	}
	return ips, nil
}
func resolveDoH(ctx context.Context, host string) ([]net.IP, error) {
	if !validDoHName(host) {
		return nil, BadAuthRequest("外部服务域名无效")
	}
	u := url.URL{Scheme: "https", Host: "dns.alidns.com", Path: "/resolve"}
	v := url.Values{"name": {host}, "type": {"A"}}
	u.RawQuery = v.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := fakeIPDoHClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("DNS lookup failed")
	}
	return parseDoHResponse(resp.Body)
}

var fakeIPDoHClient = &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: &http.Transport{Proxy: nil, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
	if address != "dns.alidns.com:443" {
		return nil, errors.New("invalid DNS endpoint")
	}
	return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", "223.5.5.5:443")
}, TLSHandshakeTimeout: 5 * time.Second, DisableKeepAlives: true}}

type strictLookup func(context.Context, string) ([]net.IP, error)

func strictFakeIPLookup(ctx context.Context, host string, lookup, remote strictLookup) ([]net.IP, error) {
	host = normalizeOutboundHost(host)
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return nil, BadAuthRequest("不允许访问本机地址")
	}
	ips, err := lookup(ctx, host)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &DNSResolutionError{Cause: err}
	}
	if allFakeIPs(ips) && validDoHName(host) {
		ips, err = remote(ctx, host)
		if err != nil {
			return nil, err
		}
	}
	if err = validPublicIPs(ips); err != nil {
		return nil, err
	}
	return ips, nil
}
func resolveStrictWithFakeIP(ctx context.Context, host string) ([]net.IP, error) {
	return strictFakeIPLookup(ctx, host, func(ctx context.Context, h string) ([]net.IP, error) {
		return net.DefaultResolver.LookupIP(ctx, "ip", h)
	}, resolveDoH)
}

// This transport never uses a proxy, custom allowlist, or a second unchecked
// DNS lookup; TLS verification and SNI continue to use the request hostname.
var strictFakeIPTransport = &http.Transport{Proxy: nil, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := resolveStrictWithFakeIP(ctx, host)
	if err != nil {
		return nil, err
	}
	d := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	return dialValidatedAddresses(ctx, network, port, ips, d.DialContext)
}, ForceAttemptHTTP2: true, MaxIdleConns: 100, MaxIdleConnsPerHost: 20, IdleConnTimeout: 90 * time.Second, TLSHandshakeTimeout: 15 * time.Second, ExpectContinueTimeout: time.Second}
