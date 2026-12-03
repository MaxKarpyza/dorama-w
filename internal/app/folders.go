package app

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"doramaw/internal/models"
)

// ListFolders returns the subdirectories of a folder for the in-app folder
// browser (Android has no native directory dialog); an empty path lists
// the storage roots.
func (s *SettingsService) ListFolders(path string) (models.FolderListing, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return models.FolderListing{Dirs: storageRoots()}, nil
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return models.FolderListing{}, err
	}
	parent := filepath.Dir(path)
	for _, r := range storageRoots() {
		if r.Path == path {
			parent = ""
			break
		}
	}
	dirs := make([]models.FolderEntry, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		dirs = append(dirs, models.FolderEntry{Name: e.Name(), Path: filepath.Join(path, e.Name())})
	}
	sort.Slice(dirs, func(i, j int) bool { return strings.ToLower(dirs[i].Name) < strings.ToLower(dirs[j].Name) })
	return models.FolderListing{Path: path, Parent: parent, Dirs: dirs}, nil
}
