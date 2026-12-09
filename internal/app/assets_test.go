package app

import (
	"encoding/base64"
	"testing"
)

func TestRimgTarget(t *testing.T) {
	const url = "https://static.adrama.tv/uploads/medium/release/poster/101837.jpg"
	encoded := base64.RawURLEncoding.EncodeToString([]byte(url))

	size, raw := rimgTarget("/rimg/w342/"+encoded, "")
	if size != "w342" || raw != url {
		t.Fatalf("вид в пути: size=%q raw=%q", size, raw)
	}

	size, raw = rimgTarget("/rimg/w185", url)
	if size != "w185" || raw != url {
		t.Fatalf("старый вид с query: size=%q raw=%q", size, raw)
	}

	if _, raw = rimgTarget("/rimg/w342/не-base64!!", ""); raw != "" {
		t.Fatalf("битый base64 должен давать пустой адрес, получено %q", raw)
	}

	if _, raw = rimgTarget("/rimg/w342/", ""); raw != "" {
		t.Fatalf("пустой сегмент должен давать пустой адрес, получено %q", raw)
	}
}
