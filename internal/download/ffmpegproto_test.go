package download

import "testing"

func TestHasProtocol(t *testing.T) {
	out := `Supported file protocols:
Input:
  async
  file
  http
  https
  pipe
Output:
  file
  http
  https
  pipe
`
	if !hasProtocol(out, "https") {
		t.Error("https must be found")
	}
	if !hasProtocol(out, "http") {
		t.Error("http must be found")
	}
	if hasProtocol(out, "hls") {
		t.Error("hls must not be found")
	}
	if hasProtocol("", "https") {
		t.Error("empty output has no protocols")
	}
}

func TestHasProtocolIgnoresSimilarNames(t *testing.T) {
	out := "  https\n  httpsomething\n  libhttps\n"
	if !hasProtocol(out, "https") {
		t.Error("https must be found")
	}
	if hasProtocol(out, "HTTPS") {
		t.Error("protocol names are case sensitive")
	}
}

func TestIsHTTPURL(t *testing.T) {
	cases := map[string]bool{
		"http://example.com/a.mp4":  true,
		"https://example.com/a.mp4": true,
		"HTTPS://example.com/a.mp4": true,
		"ftp://example.com/a.mp4":   false,
		"/storage/a.mp4":            false,
		"file:///storage/a.mp4":     false,
		"":                          false,
	}
	for raw, want := range cases {
		if got := isHTTPURL(raw); got != want {
			t.Errorf("isHTTPURL(%q) = %v, want %v", raw, got, want)
		}
	}
}
