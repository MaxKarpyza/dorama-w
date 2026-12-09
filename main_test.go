package main

import (
	"os"
	"path/filepath"
	"testing"
)

// seedPortable must leave no half-copied database behind: the next start
// decides by db/doramaw.db whether to retry the move.
func TestSeedPortable(t *testing.T) {
	legacy := filepath.Join(t.TempDir(), "DoramaW")
	portable := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(filepath.Join(legacy, "db"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		filepath.Join(legacy, "db", "doramaw.db"):     "db",
		filepath.Join(legacy, "db", "doramaw.db-wal"): "wal",
		filepath.Join(legacy, "adrama-device"):        "device",
	}
	for path, body := range files {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	seedPortable(legacy, portable)
	for _, c := range []struct{ path, want string }{
		{filepath.Join(portable, "db", "doramaw.db"), "db"},
		{filepath.Join(portable, "db", "doramaw.db-wal"), "wal"},
		{filepath.Join(portable, "adrama-device"), "device"},
	} {
		if got, err := os.ReadFile(c.path); err != nil || string(got) != c.want {
			t.Errorf("%s = %q, %v; want %q", c.path, got, err, c.want)
		}
	}

	// A copy that fails in the middle leaves no final files and no temp
	// leftovers, so the move is retried; the source stays untouched.
	portable2 := filepath.Join(t.TempDir(), "data")
	shm := filepath.Join(legacy, "db", "doramaw.db-shm")
	if err := os.Mkdir(shm, 0o755); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(shm)
	seedPortable(legacy, portable2)
	if _, err := os.Stat(filepath.Join(portable2, "db", "doramaw.db")); !os.IsNotExist(err) {
		t.Errorf("обрезанная база должна отсутствовать, stat err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(portable2, "adrama-device")); !os.IsNotExist(err) {
		t.Errorf("id устройства не должен быть перенесён при сбое, stat err = %v", err)
	}
	left, _ := filepath.Glob(filepath.Join(portable2, "db", "*"))
	if len(left) != 0 {
		t.Errorf("остались временные файлы: %v", left)
	}
	for path, want := range files {
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Errorf("источник %s повреждён: %q, %v", path, got, err)
		}
	}
}
