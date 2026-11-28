package download

import (
	"bufio"
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// runFFmpeg is the fallback engine: ffmpeg reads the source itself and writes a
// progressive MP4. Progress is parsed from `-progress pipe:1`.
func (m *Manager) runFFmpeg(ctx context.Context, job *Job, c *counters, workDir, srcURL string) (*produced, error) {
	bin := m.ffmpegPath()
	if _, err := exec.LookPath(bin); err != nil {
		return nil, fmt.Errorf("ffmpeg не найден (%s): укажите путь в настройках", bin)
	}
	out := filepath.Join(workDir, "ffmpeg.mp4")
	args := []string{
		"-hide_banner", "-nostdin", "-y", "-progress", "pipe:1",
		"-i", srcURL,
		"-c", "copy", "-movflags", "+faststart",
		out,
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	applyHidden(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr limitedBuffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	var lastTimeUs int64
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch key {
		case "out_time_us":
			if v, err := strconv.ParseInt(value, 10, 64); err == nil {
				lastTimeUs = v
			}
		case "total_size":
			if v, err := strconv.ParseInt(value, 10, 64); err == nil {
				c.bytesDone.Store(v)
			}
		}
	}
	waitErr := cmd.Wait()
	if waitErr != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("ffmpeg: %w: %s", waitErr, stderr.String())
	}
	if lastTimeUs > 0 {
		c.bytesTotal.Store(max64(c.bytesTotal.Load(), c.bytesDone.Load()))
	}
	return &produced{VideoPath: out, DurationMs: lastTimeUs / 1000}, nil
}

type limitedBuffer struct {
	data []byte
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	const limit = 4000
	if len(b.data) < limit {
		room := limit - len(b.data)
		if len(p) > room {
			b.data = append(b.data, p[:room]...)
		} else {
			b.data = append(b.data, p...)
		}
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string { return strings.TrimSpace(string(b.data)) }

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
