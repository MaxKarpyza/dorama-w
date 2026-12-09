package adrama

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
)

func TestHostAllowed(t *testing.T) {
	for _, raw := range []string{"https://img.example/a.jpg", "http://8.8.8.8/x", "https://cdn.example:8443/x"} {
		if !HostAllowed(raw) {
			t.Errorf("HostAllowed(%q) = false", raw)
		}
	}
	for _, raw := range []string{
		"", "/relative", "ftp://8.8.8.8/x", "file:///etc/passwd", "http:///no-host",
		"http://localhost/", "http://LOCALHOST./", "http://a.localhost/", "http://127.0.0.1/", "http://127.1/",
		"http://10.0.0.1/", "http://172.16.0.1/", "http://192.168.1.1/", "http://169.254.169.254/latest",
		"http://0.0.0.0/", "http://[::1]/", "http://[::ffff:127.0.0.1]/", "http://[fe80::1%eth0]/",
		"http://[::]/",
	} {
		if HostAllowed(raw) {
			t.Errorf("HostAllowed(%q) = true", raw)
		}
	}
}

// recordingDialer answers without a network and remembers the address it was
// asked to connect to.
type recordingDialer struct {
	c    net.Conn
	addr string
}

func (d *recordingDialer) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	d.addr = addr
	if d.c == nil {
		d.c, _ = net.Pipe()
	}
	return d.c, nil
}

func TestGuardDial(t *testing.T) {
	d := &recordingDialer{}
	guard := GuardDial(d.dial)
	for _, addr := range []string{"127.0.0.1:80", "[::1]:443", "192.168.0.5:80", "169.254.169.254:80"} {
		if c, err := guard(context.Background(), "tcp", addr); !errors.Is(err, ErrLocalHost) || c != nil {
			t.Errorf("%s: conn=%v err=%v", addr, c, err)
		}
	}
	// Публичный IP-литерал проходит без изменений.
	if c, err := guard(context.Background(), "tcp", "8.8.8.8:443"); err != nil {
		t.Fatal(err)
	} else {
		c.Close()
	}
	if d.addr != "8.8.8.8:443" {
		t.Fatalf("диалер вызван с %q", d.addr)
	}
	// Имя, разрешающееся в петлевой адрес, отклоняется до соединения.
	if _, err := guard(context.Background(), "tcp", "localhost:80"); !errors.Is(err, ErrLocalHost) {
		t.Fatalf("localhost: %v", err)
	}
	if _, err := guard(context.Background(), "tcp", "bad:port"); err == nil {
		t.Fatal("неверный адрес принят")
	}
}

// deadlineTransport records whether the outgoing request context is bounded.
type deadlineTransport struct{ bounded bool }

func (d *deadlineTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	_, d.bounded = req.Context().Deadline()
	body := `{"success":true,"data":{"items":[],"page":1,"total":0}}`
	if req.URL.Path == "config" {
		body = `{"success":true,"data":{}}`
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
}

// A call made without a deadline still gets one from the client.
func TestRequestHasOwnDeadline(t *testing.T) {
	tr := &deadlineTransport{}
	c := NewClient(&http.Client{Transport: tr}, t.TempDir())
	c.base = "https://api.example/"
	var out PageData
	if err := c.Get(context.Background(), "releases", nil, &out); err != nil || !tr.bounded {
		t.Fatalf("Request: %v bounded=%v", err, tr.bounded)
	}
	tr.bounded = false
	if err := c.PostRaw(context.Background(), "video/pipeline/execute", map[string]any{}, &out, nil); err != nil || !tr.bounded {
		t.Fatalf("PostRaw: %v bounded=%v", err, tr.bounded)
	}
	tr.bounded = false
	if _, err := c.PublicConfig(context.Background()); err != nil || !tr.bounded {
		t.Fatalf("PublicConfig: %v bounded=%v", err, tr.bounded)
	}
}
