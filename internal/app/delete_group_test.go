package app

import (
	"path/filepath"
	"testing"

	"doramaw/internal/models"
)

func TestShowFolderPeelsSeasonDirs(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Dorama")
	files := []models.LocalFile{
		{Path: filepath.Join(root, "S01", "e01.mp4")},
		{Path: filepath.Join(root, "S02", "e01.mp4")},
		{Path: filepath.Join(root, "special.mp4")},
	}
	dir, err := showFolder(files)
	if err != nil {
		t.Fatal(err)
	}
	if dir != root {
		t.Fatalf("showFolder = %q, want %q", dir, root)
	}
}

func TestShowFolderRejectsDifferentFolders(t *testing.T) {
	files := []models.LocalFile{
		{Path: filepath.Join(t.TempDir(), "Show", "e01.mp4")},
		{Path: filepath.Join(t.TempDir(), "Other", "e01.mp4")},
	}
	if _, err := showFolder(files); err == nil {
		t.Fatal("different folders must not be group-deleted")
	}
}
