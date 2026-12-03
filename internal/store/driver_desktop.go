//go:build !android

package store

import (
	"path/filepath"

	// Чистый Go-драйвер: на десктопе не нужен CGO, поэтому линковка внутренняя
	// и ресурсы Windows (иконка, версия) встраиваются без конфликта манифестов.
	_ "modernc.org/sqlite"
)

// driverName — имя драйвера database/sql.
const driverName = "sqlite"

// dsn собирает строку подключения с PRAGMA (WAL, внешние ключи, busy_timeout).
func dsn(path string) string {
	return "file:" + filepath.ToSlash(path) + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
}
