package resolve

import "testing"

func TestDecodeKodik(t *testing.T) {
	enc := "Tg9rjO91HLQck29aj2ZrHO4cG29bT3DhHFR1kOfdGEZhT2G1HrI3VLIeTBQ1UBQbVLlrGq1pVOY3TEMgV2NpUhG4WBI1HA81UhshHOHpGhlrVBI0WBNsGhUhHLJuULU1ULQ0VuG1ULwgULQ2UBMhULIeThU2UK5bkLY6iOfhWu1pjutuHFV0Tu0hlBo"
	got, err := decodeKodik(enc)
	if err != nil {
		t.Fatal(err)
	}
	want := "//cloud2.solodcdn.com/useruploads/f5f07400-2512-47cb-a4d7-a27aa368905e/5393dfac7c50491dc33d0f0350246f50:2026113000/360.mp4:hls:manifest.m3u8"
	if got != want {
		t.Fatalf("got %q", got)
	}
}

func TestNextEmbedEpisodes(t *testing.T) {
	page := `<html><script>st: { seasons: [{"season":1,"blocked":false,"episodes":[{"episode":"1","id":1,"hls":"https://a/x/master.m3u8","dash":"https://a/x.mpd"}]}]},</script></html>`
	eps, err := nextEmbedEpisodes(page)
	if err != nil {
		t.Fatal(err)
	}
	if len(eps) != 1 || eps[0].HLS == "" {
		t.Fatalf("parse failed: %+v", eps)
	}
}
