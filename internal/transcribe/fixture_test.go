package transcribe

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

type httpFixture struct {
	URL    string
	client *http.Client
}

func (f *httpFixture) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	return f.client.Transport.(*http.Transport).DialContext(ctx, network, addr)
}

func fixtureServer(t *testing.T, handler http.Handler) *httpFixture {
	t.Helper()
	// Darwin's Nix sandbox denies TCP binds. Keep HTTP framing, streaming,
	// and WebSocket upgrades real using a private Unix socket instead.
	dir, err := os.MkdirTemp(".", ".http-fixture-") // Relative path fits sockaddr_un even in a long build path.
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	path := filepath.Join(dir, "http.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: handler}
	done := make(chan error, 1)
	go func() { done <- server.Serve(ln) }()
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", path)
	}}
	t.Cleanup(func() {
		transport.CloseIdleConnections()
		server.Close()
		if err := <-done; err != http.ErrServerClosed {
			t.Error(err)
		}
	})
	return &httpFixture{URL: "http://fixture.test", client: &http.Client{Transport: transport}}
}
