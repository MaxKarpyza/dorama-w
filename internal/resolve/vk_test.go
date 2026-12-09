package resolve

import "testing"

func TestVKVideoID(t *testing.T) {
	oid, vid, hash := vkVideoID("https://vk.com/video_ext.php?oid=-208132445&id=456260450&hash=abc123")
	if oid != -208132445 || vid != 456260450 || hash != "abc123" {
		t.Fatalf("embed: %d %d %q", oid, vid, hash)
	}
	oid, vid, _ = vkVideoID("https://vkvideo.ru/video-208132445_456260450")
	if oid != -208132445 || vid != 456260450 {
		t.Fatalf("page: %d %d", oid, vid)
	}
	oid, vid, _ = vkVideoID("https://vk.com/video205387401_165548505")
	if oid != 205387401 || vid != 165548505 {
		t.Fatalf("user page: %d %d", oid, vid)
	}
}

func TestIsVK(t *testing.T) {
	for _, raw := range []string{
		"https://vk.com/video_ext.php?oid=1&id=2",
		"https://m.vk.com/video-1_2",
		"https://vkvideo.ru/video-1_2",
		"https://vk.ru/video-1_2",
	} {
		if !IsVK(raw) {
			t.Errorf("IsVK(%q) = false", raw)
		}
	}
	if IsVK("https://ok.ru/video/1") {
		t.Error("IsVK(ok.ru) = true")
	}
}

func TestVKFilesPrefetch(t *testing.T) {
	page := `<html><script>window.cur.apiPrefetchCache = [{"method":"video.get","response":{"items":[{"files":{"mp4_360":"https://cdn/360.mp4","mp4_720":"https://cdn/720.mp4","hls":"https://cdn/master.m3u8","failover_host":["https://other"]}}]}}];</script></html>`
	files := vkFilesFromPage([]byte(page))
	media := vkMedia(files)
	if len(media) != 3 {
		t.Fatalf("media: %+v", media)
	}
	// HLS несёт качество лучшего MP4, но при равенстве файл идёт первым.
	if media[2].Quality != 720 || media[2].Kind != "hls" || media[2].URL != "https://cdn/master.m3u8" {
		t.Fatalf("hls: %+v", media)
	}
	if media[1].Kind != "file" || media[1].Quality != 720 || media[0].Quality != 360 {
		t.Fatalf("порядок: %+v", media)
	}
	// При равном качестве все виды потоков идут после файлов: hls, затем dash.
	mixed := vkMedia(map[string]any{"mp4_480": "https://cdn/480.mp4", "hls": "https://cdn/master.m3u8",
		"dash_uni": "https://cdn/x.mpd", "url720": "https://cdn/720.mp4"})
	// url720 не входит в mp4_/cache_ и игнорируется.
	if len(mixed) != 4 || mixed[0].Quality != 480 || mixed[1].Kind != "file" || mixed[1].Quality != 720 ||
		mixed[2].Kind != "hls" || mixed[3].Kind != "dash" {
		t.Fatalf("смешанный список: %+v", mixed)
	}
	// Манифест без MP4 получает 1080 и, значит, строго лучше любых файлов.
	hi := vkMedia(map[string]any{"mp4_480": "https://cdn/480.mp4", "hls": "https://cdn/master.m3u8"})
	if hi[0].Kind != "file" || hi[1].Kind != "hls" || hi[1].Quality != 480 {
		t.Fatalf("hls равен лучшему MP4: %+v", hi)
	}
}

func TestVKFilesLegacy(t *testing.T) {
	page := "<html><script>var playerParams = {\"params\":[{\"url240\":\"https://cdn/240.mp4\",\"url480\":\"https://cdn/480.mp4\",\"hls\":\"https://cdn/x.m3u8\"}]};\n</script></html>"
	media := vkMedia(vkFilesFromPage([]byte(page)))
	if len(media) != 3 {
		t.Fatalf("media: %+v", media)
	}
	if media[2].Quality != 480 || media[2].Kind != "hls" || media[1].Kind != "file" {
		t.Fatalf("sort: %+v", media)
	}
	// Без MP4-вариантов манифест получает 1080; при равенстве hls раньше dash.
	only := vkMedia(map[string]any{"hls": "https://cdn/x.m3u8", "dash_uni": "https://cdn/x.mpd"})
	if len(only) != 2 || only[0].Quality != 1080 || only[0].Kind != "hls" || only[1].Kind != "dash" || only[1].Quality != 1080 {
		t.Fatalf("только манифесты: %+v", only)
	}
}

func TestVKFileURLShapes(t *testing.T) {
	if got := vkFileURL([]any{map[string]any{"url": "https://cdn/a.mp4"}}); got != "https://cdn/a.mp4" {
		t.Fatalf("list: %q", got)
	}
	if got := vkFileURL(map[string]any{"url": "https://cdn/b.mp4"}); got != "https://cdn/b.mp4" {
		t.Fatalf("object: %q", got)
	}
	if got := vkFileURL(""); got != "" {
		t.Fatalf("empty: %q", got)
	}
}
