package download

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"doramaw/internal/media"
)

// ffmpegSupportsHTTPS reports whether the ffmpeg binary can open https URLs
// on its own. Builds without TLS (the bundled Android one) cannot, so the
// source has to be fetched by Go and ffmpeg gets a local file instead.
// The answer is cached per binary: the probe spawns a process.
func (m *Manager) ffmpegSupportsHTTPS(bin string) bool {
	m.protoMu.Lock()
	has, ok := m.protoCache[bin]
	m.protoMu.Unlock()
	if ok {
		return has
	}
	// A failed probe keeps the previous behaviour: ffmpeg tries the URL itself.
	has = true
	if out, err := probeProtocols(bin); err == nil {
		has = hasProtocol(out, "https")
	}
	m.protoMu.Lock()
	if m.protoCache == nil {
		m.protoCache = map[string]bool{}
	}
	m.protoCache[bin] = has
	m.protoMu.Unlock()
	return has
}

// probeProtocols runs `ffmpeg -protocols` and returns its output.
func probeProtocols(bin string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-hide_banner", "-protocols")
	applyHidden(cmd)
	if env := media.CmdEnv(); len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s -protocols: %w: %s", bin, err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

// hasProtocol reports whether the `ffmpeg -protocols` output lists the given
// protocol: every protocol is printed on a line of its own.
func hasProtocol(output, name string) bool {
	for _, line := range strings.Split(output, "\n") {
		if strings.TrimSpace(line) == name {
			return true
		}
	}
	return false
}

// isHTTPURL reports whether the URL is fetched over HTTP.
func isHTTPURL(raw string) bool {
	lower := strings.ToLower(raw)
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}
