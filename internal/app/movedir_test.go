package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRelUnder(t *testing.T) {
	base := filepath.Join("C:", "dorama")
	for _, c := range []struct {
		path string
		want string
		ok   bool
	}{
		{filepath.Join(base, "a", "b.mp4"), filepath.Join("a", "b.mp4"), true},
		{filepath.Join(base, "b.mp4"), "b.mp4", true},
		{base, "", false},
		{filepath.Join(base, "..", "b.mp4"), "", false},
		{filepath.Join("C:", "other", "b.mp4"), "", false},
	} {
		rel, ok := relUnder(base, c.path)
		if rel != c.want || ok != c.ok {
			t.Errorf("relUnder(%q, %q) = %q, %v; want %q, %v", base, c.path, rel, ok, c.want, c.ok)
		}
	}
}

func TestMoveFile(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "old", "Title", "ep1.mp4")
	if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(root, "new", "Title", "ep1.mp4")
	if err := moveFile(src, dst); err != nil {
		t.Fatalf("moveFile: %v", err)
	}
	if got, err := os.ReadFile(dst); err != nil || string(got) != "video" {
		t.Errorf("содержимое %q, %v", got, err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Errorf("источник должен исчезнуть, stat err = %v", err)
	}

	if err := moveFile(src, dst); err == nil {
		t.Error("moveFile с отсутствующим источником должен вернуть ошибку")
	}
}
