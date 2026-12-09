package media

import (
	"encoding/json"
	"testing"
)

func TestProbeSkipsAttachedCover(t *testing.T) {
	// Обложка идёт первым видеопотоком: реальные размеры и кодек — у второго.
	var raw probeOutput
	if err := json.Unmarshal([]byte(`{"format":{"format_name":"matroska,webm","duration":"1400.5"},
		"streams":[
			{"codec_type":"video","codec_name":"mjpeg","width":1920,"height":1080,
			 "disposition":{"attached_pic":1}},
			{"codec_type":"video","codec_name":"hevc","width":3840,"height":2160,
			 "disposition":{"attached_pic":0}},
			{"codec_type":"audio","codec_name":"aac"},
			{"codec_type":"audio","codec_name":"ac3"}
		]}`), &raw); err != nil {
		t.Fatal(err)
	}
	info, err := infoFromProbe(raw, "a.mkv")
	if err != nil {
		t.Fatal(err)
	}
	if info.VCodec != "hevc" || info.Width != 3840 || info.Height != 2160 {
		t.Fatalf("video = %s %dx%d, want hevc 3840x2160", info.VCodec, info.Width, info.Height)
	}
	if info.ACodec != "aac" || info.DurationMs != 1400500 || info.Container != "matroska,webm" {
		t.Fatalf("info = %+v", info)
	}
}

func TestProbeCoverOnlyFallsBackToIt(t *testing.T) {
	var raw probeOutput
	if err := json.Unmarshal([]byte(`{"format":{"format_name":"mp4","duration":"90"},
		"streams":[
			{"codec_type":"video","codec_name":"mjpeg","width":640,"height":360,
			 "disposition":{"attached_pic":1}},
			{"codec_type":"audio","codec_name":"aac"}
		]}`), &raw); err != nil {
		t.Fatal(err)
	}
	info, err := infoFromProbe(raw, "a.mp4")
	if err != nil {
		t.Fatal(err)
	}
	if info.VCodec != "mjpeg" || info.Width != 640 || info.Height != 360 {
		t.Fatalf("video = %s %dx%d, want the cover", info.VCodec, info.Width, info.Height)
	}
}
