// Package loopbackhost centralizes the loopback host allowlist shared by the
// isolated preview servers.
package loopbackhost

import (
	"net"
	"strings"
)

const maxLabelLength = 63

// IsLoopbackHost reports whether host is a loopback IP address, "localhost",
// or a single lowercase DNS-label subdomain under ".localhost". It rejects
// ports, schemes, uppercase, lookalike public domains and nested labels.
func IsLoopbackHost(host string) bool {
	if host == "" {
		return false
	}
	if host == "localhost" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	label, ok := strings.CutSuffix(host, ".localhost")
	if !ok || len(label) == 0 || len(label) > maxLabelLength {
		return false
	}
	if label[0] == '-' || label[len(label)-1] == '-' {
		return false
	}
	for i := 0; i < len(label); i++ {
		c := label[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' {
			continue
		}
		return false
	}
	return true
}
