package loopbackhost

import (
	"strings"
	"testing"
)

func TestIsLoopbackHost(t *testing.T) {
	allowed := []string{
		"127.0.0.1",
		"::1",
		"localhost",
		"creative.localhost",
		"studio.localhost",
		"workbench.localhost",
		"creative-next.localhost",
		"creative-lab.localhost",
		"creative-lab2.localhost",
		"a.localhost",
		"a-b-c.localhost",
		"0-9.localhost",
		strings.Repeat("a", 63) + ".localhost",
	}
	for _, host := range allowed {
		if !IsLoopbackHost(host) {
			t.Errorf("expected %q to be accepted", host)
		}
	}
	rejected := []string{
		"",
		"localhost.",
		"LOCALHOST",
		"Localhost",
		"CREATIVE.localhost",
		"evil.test",
		"creative.localhost.evil.test",
		"a.b.localhost",
		"..localhost",
		".localhost",
		"-bad.localhost",
		"bad-.localhost",
		"bad_label.localhost",
		"bad label.localhost",
		"bad!label.localhost",
		"localhost:8894",
		"http://localhost",
		"127.0.0.1:8894",
		"192.168.1.10",
		"10.0.0.1",
		"169.254.169.254",
		"8.8.8.8",
		"127.1",
		"999.1.1.1",
		"::",
		"::2",
		"2001:db8::1",
		strings.Repeat("a", 64) + ".localhost",
	}
	for _, host := range rejected {
		if IsLoopbackHost(host) {
			t.Errorf("expected %q to be rejected", host)
		}
	}
}
