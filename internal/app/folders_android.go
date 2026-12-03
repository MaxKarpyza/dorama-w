//go:build android

package app

import "doramaw/internal/models"

func storageRoots() []models.FolderEntry {
	return []models.FolderEntry{{Name: "Память устройства", Path: "/storage/emulated/0"}}
}
