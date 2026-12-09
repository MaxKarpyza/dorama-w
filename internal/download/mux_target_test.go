package download

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestTargetPathSeasonDir(t *testing.T) {
	if got, want := TargetPath("/dl", "Название", 1, 7), filepath.Join("/dl", "Название", "Сезон 1", "Название - Серия 07.mp4"); got != want {
		t.Errorf("TargetPath(/dl, Название, 1, 7) = %q, want %q", got, want)
	}
	if got, want := TargetPath("/dl", "Название", 2, 3), filepath.Join("/dl", "Название", "Сезон 2", "Название - S02 - Серия 03.mp4"); got != want {
		t.Errorf("TargetPath(/dl, Название, 2, 3) = %q, want %q", got, want)
	}
	if got, prefix := TargetPath("", "Название", 1, 1), filepath.Join("Название", "Сезон 1"); !strings.HasPrefix(got, prefix) {
		t.Errorf("TargetPath(\"\", Название, 1, 1) = %q, want prefix %q", got, prefix)
	}
}

func TestSeasonDir(t *testing.T) {
	if got, want := seasonDir("/x", 0), "/x"; got != want {
		t.Errorf("seasonDir(/x, 0) = %q, want %q", got, want)
	}
}
