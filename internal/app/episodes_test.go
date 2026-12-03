package app

import "testing"

func TestTranslationKind(t *testing.T) {
	cases := []struct {
		title, kind, want string
	}{
		{"Оригинал", "voice", "original"},
		{"Original", "voice", "original"},
		{"MikaSalidle", "voice", "voice"},
		{"Русские субтитры", "subtitles", "subtitles"},
		{"Автоперевод", "auto_subtitles", "auto_subtitles"},
	}
	for _, c := range cases {
		if got := translationKind(c.title, c.kind); got != c.want {
			t.Errorf("translationKind(%q, %q) = %q, want %q", c.title, c.kind, got, c.want)
		}
	}
}

func TestKindOrder(t *testing.T) {
	want := []string{"original", "voice", "subtitles", "auto_subtitles"}
	last := -1
	for _, kind := range want {
		if n := kindOrder(kind); n <= last {
			t.Fatalf("kindOrder(%q)=%d, expected after %d", kind, n, last)
		} else {
			last = n
		}
	}
}
