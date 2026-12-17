package mcpserver

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHostAllowed(t *testing.T) {
	loop := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 7480}
	lan := &net.TCPAddr{IP: net.IPv4(192, 168, 1, 5), Port: 7480}
	hosts := []string{"my-laptop.tailnet-example.ts.net", "docs.example.com:8443"}
	cases := []struct {
		local net.Addr
		host  string
		want  bool
	}{
		{loop, "localhost:7480", true},
		{loop, "127.0.0.1:7480", true},
		{loop, "[::1]:7480", true},
		{loop, "my-laptop.tailnet-example.ts.net", true}, // Tailscale serve/Funnel
		{loop, "MY-LAPTOP.tailnet-example.ts.net:443", true},
		{loop, "docs.example.com", true},
		{loop, "evil.example", false},   // DNS rebinding
		{lan, "anything.example", true}, // not a loopback listener
	}
	for _, c := range cases {
		r := httptest.NewRequest("POST", "/mcp", nil)
		r.Host = c.host
		r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, c.local))
		if got := hostAllowed(r, hosts); got != c.want {
			t.Errorf("%v %q: got %v, want %v", c.local, c.host, got, c.want)
		}
	}
}
