//go:build android

package download

import "errors"

// Reveal is not supported on Android: there is no Explorer to select the file
// in.
func (m *Manager) Reveal(id string) error {
	return errors.New("не поддерживается на Android")
}
