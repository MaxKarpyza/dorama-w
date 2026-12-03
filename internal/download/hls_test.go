package download

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/hex"
	"strings"
	"testing"

	"doramaw/internal/models"
)

func TestParseHLSMaster(t *testing.T) {
	body := `#EXTM3U
#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="aud",NAME="Russian",LANGUAGE="ru",DEFAULT=YES,URI="audio/ru.m3u8"
#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID="subs",NAME="Russian",LANGUAGE="ru",DEFAULT=YES,URI="subs/ru.m3u8"
#EXT-X-STREAM-INF:BANDWIDTH=800000,RESOLUTION=640x360,CODECS="avc1.4d401e,mp4a.40.2",AUDIO="aud",SUBTITLES="subs"
360/index.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=2000000,RESOLUTION=1920x1080,CODECS="avc1.640028,mp4a.40.2",AUDIO="aud"
1080/index.m3u8
`
	base := "https://cdn.example.com/show/master.m3u8"
	pl, err := parseHLS(body, base)
	if err != nil {
		t.Fatal(err)
	}
	if !pl.Master || len(pl.Variants) != 2 {
		t.Fatalf("master=%v variants=%d", pl.Master, len(pl.Variants))
	}
	if got := pl.Variants[0].URL; got != "https://cdn.example.com/show/360/index.m3u8" {
		t.Errorf("variant url = %q", got)
	}
	if pl.Variants[0].Height != 360 || pl.Variants[0].Bandwidth != 800000 {
		t.Errorf("variant meta = %+v", pl.Variants[0])
	}
	audio, _ := pl.renditionURLs("aud")
	if audio != "https://cdn.example.com/show/audio/ru.m3u8" {
		t.Errorf("audio url = %q", audio)
	}
	sub := firstSubtitle(pl, "subs")
	if sub != "https://cdn.example.com/show/subs/ru.m3u8" {
		t.Errorf("subtitle url = %q", sub)
	}
	variants := hlsVariants(pl)
	if len(variants) != 2 || variants[0].AudioURL != audio || variants[0].SubtitleURL != sub {
		t.Errorf("hlsVariants = %+v", variants)
	}
}

func TestParseHLSMedia(t *testing.T) {
	body := `#EXTM3U
#EXT-X-VERSION:7
#EXT-X-TARGETDURATION:6
#EXT-X-MEDIA-SEQUENCE:10
#EXT-X-MAP:URI="init.mp4"
#EXT-X-KEY:METHOD=AES-128,URI="key.bin",IV=0x000102030405060708090a0b0c0d0e0f
#EXTINF:5.5,
seg10.m4s
#EXT-X-BYTERANGE:1000@500
#EXTINF:5.5,
all.m4s
#EXT-X-KEY:METHOD=NONE
#EXTINF:4.0,
seg12.m4s
#EXT-X-ENDLIST
`
	base := "https://cdn.example.com/v/index.m3u8"
	pl, err := parseHLS(body, base)
	if err != nil {
		t.Fatal(err)
	}
	if pl.Master {
		t.Fatal("expected media playlist")
	}
	if !pl.EndList {
		t.Error("expected endlist")
	}
	if pl.Duration < 14.9 || pl.Duration > 15.1 {
		t.Errorf("duration = %v", pl.Duration)
	}
	if len(pl.Segments) != 3 {
		t.Fatalf("segments = %d", len(pl.Segments))
	}
	first := pl.Segments[0]
	if first.URL != "https://cdn.example.com/v/seg10.m4s" || first.Seq != 10 {
		t.Errorf("first = %+v", first)
	}
	if first.Map == nil || first.Map.URL != "https://cdn.example.com/v/init.mp4" {
		t.Errorf("map = %+v", first.Map)
	}
	if first.Key == nil || first.Key.Method != "AES-128" || first.Key.URI != "https://cdn.example.com/v/key.bin" {
		t.Fatalf("key = %+v", first.Key)
	}
	if len(first.Key.IV) != 16 || first.Key.IV[15] != 0x0f {
		t.Errorf("iv = %x", first.Key.IV)
	}
	second := pl.Segments[1]
	if second.RangeStart != 500 || second.RangeEnd != 1499 {
		t.Errorf("range = %d-%d", second.RangeStart, second.RangeEnd)
	}
	if pl.Segments[2].Key != nil {
		t.Errorf("METHOD=NONE must clear the key")
	}
	if hasMap(pl.Segments) != true {
		t.Error("hasMap should be true")
	}
}

func TestByteRangeDefaults(t *testing.T) {
	start, end := parseByteRange("1000@500", 0)
	if start != 500 || end != 1499 {
		t.Fatalf("explicit = %d-%d", start, end)
	}
	start, end = parseByteRange("100", 5000)
	if start != 5000 || end != 5099 {
		t.Fatalf("default start = %d-%d", start, end)
	}
}

func TestChooseHLSVariant(t *testing.T) {
	pl := &hlsPlaylist{Variants: []hlsVariant{
		{Bandwidth: 300000, Height: 240},
		{Bandwidth: 900000, Height: 720},
		{Bandwidth: 4000000, Height: 2160},
	}}
	v, err := chooseHLSVariant(pl, models.Variant{}, 1080)
	if err != nil || v.Height != 720 {
		t.Fatalf("v=%+v err=%v", v, err)
	}
	v, _ = chooseHLSVariant(pl, models.Variant{ID: "hls-2"}, 1080)
	if v.Height != 2160 {
		t.Fatalf("explicit variant = %+v", v)
	}
	v, _ = chooseHLSVariant(pl, models.Variant{}, 100)
	if v.Height != 240 {
		t.Fatalf("fallback to smallest = %+v", v)
	}
}

func TestDecryptAES128(t *testing.T) {
	key := make([]byte, 16)
	for i := range key {
		key[i] = byte(i)
	}
	iv := make([]byte, 16)
	for i := range iv {
		iv[i] = byte(0x10 + i)
	}
	plaintext := []byte("the quick brown fox jumps over the lazy dog")
	// PKCS7 padding to the AES block size.
	pad := aes.BlockSize - len(plaintext)%aes.BlockSize
	padded := append(append([]byte{}, plaintext...), bytes.Repeat([]byte{byte(pad)}, pad)...)
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	encrypted := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(encrypted, padded)

	out, err := decryptAES128(encrypted, key, iv)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, plaintext) {
		t.Fatalf("got %q", out)
	}
}

func TestSegmentIVFromSequence(t *testing.T) {
	iv := segmentIV(hlsSegment{Seq: 258})
	hexIV := hex.EncodeToString(iv)
	if !strings.HasSuffix(hexIV, "0000000000000102") {
		t.Fatalf("iv = %s", hexIV)
	}
	var explicit [16]byte
	explicit[15] = 9
	iv = segmentIV(hlsSegment{Seq: 1, Key: &hlsKey{IV: explicit[:]}})
	if iv[15] != 9 {
		t.Fatalf("explicit iv = %x", iv)
	}
}

func TestExpandDASHTemplate(t *testing.T) {
	rep := mpdRep{ID: "v1", Bandwidth: 2500000}
	got := expandTemplate("video/$RepresentationID$/seg-$Number%05d$-$Time$.m4s", rep, 42, 9000)
	want := "video/v1/seg-00042-9000.m4s"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestParseISODuration(t *testing.T) {
	cases := map[string]int64{
		"PT1H2M3.5S": 3723500,
		"PT45S":      45000,
		"PT10M":      600000,
		"P1DT1S":     86401000,
		"":           0,
	}
	for input, want := range cases {
		if got := parseISODuration(input); got != want {
			t.Errorf("%q = %d, want %d", input, got, want)
		}
	}
}

func TestJobBaseName(t *testing.T) {
	job := &models.Job{TitleName: "Лунный чай", Season: 2, Episode: 7}
	if got := jobBaseName(job); got != "Лунный чай - S02 - Серия 07" {
		t.Fatalf("got %q", got)
	}
	job = &models.Job{Label: "movie", URL: "https://x/y/film.m3u8"}
	if got := jobBaseName(job); got != "movie" {
		t.Fatalf("got %q", got)
	}
	if got := urlBaseName("https://x/y/film%20one.m3u8?token=1"); got != "film one" {
		t.Fatalf("got %q", got)
	}
}
