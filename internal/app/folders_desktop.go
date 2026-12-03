//go:build !android

package app

import (
	"os"

	"doramaw/internal/models"
)

func storageRoots() []models.FolderEntry {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	return []models.FolderEntry{{Name: "Домашняя папка", Path: home}}
}
