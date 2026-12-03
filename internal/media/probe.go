package media

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"time"
)

const probeTimeout = 30 * time.Second

// Info is the subset of ffprobe metadata the library needs.
type Info struct {
	DurationMs int64
	Width      int
	Height     int
	VCodec     string
	ACodec     string
	Container  string
}

type probeOutput struct {
	Streams []probeStream `json:"streams"`
	Format  probeFormat   `json:"format"`
}

type probeStream struct {
	CodecType string `json:"codec_type"`
	CodecName string `json:"codec_name"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
}

type probeFormat struct {
	FormatName string `json:"format_name"`
	Duration   string `json:"duration"`
}

// Probe reads container, duration and the first video/audio stream.
func (t *Tools) Probe(ctx context.Context, path string) (Info, error) {
	if t == nil || !Exists(t.FFprobe) {
		return Info{}, errNotFound("ffprobe")
	}
	name := filepath.Base(path)
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()

	out, err := Run(ctx, t.FFprobe, "-v", "error", "-print_format", "json", "-show_format", "-show_streams", path)
	if err != nil {
		return Info{}, fmt.Errorf("ffprobe %s: %w", name, err)
	}
	var raw probeOutput
	if err := json.Unmarshal(out, &raw); err != nil {
		return Info{}, fmt.Errorf("ffprobe %s: не удалось разобрать ответ: %w", name, err)
	}

	var info Info
	info.Container = raw.Format.FormatName
	if d, err := strconv.ParseFloat(raw.Format.Duration, 64); err == nil && d > 0 {
		info.DurationMs = int64(d * 1000)
	}
	for _, st := range raw.Streams {
		switch st.CodecType {
		case "video":
			if info.VCodec == "" {
				info.VCodec = st.CodecName
				info.Width = st.Width
				info.Height = st.Height
			}
		case "audio":
			if info.ACodec == "" {
				info.ACodec = st.CodecName
			}
		}
	}
	if len(raw.Streams) == 0 && info.DurationMs == 0 {
		return Info{}, fmt.Errorf("ffprobe %s: пустой или повреждённый файл", name)
	}
	return info, nil
}
