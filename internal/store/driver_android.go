//go:build android

package store

import (
	// На Android modernc.org/sqlite падает: его linux-бэкенд вызывает lstat
	// напрямую, а seccomp это запрещает. Здесь — обычный SQLite через CGO.
	_ "github.com/mattn/go-sqlite3"
)

// driverName — имя драйвера database/sql.
const driverName = "sqlite3"

// dsn собирает строку подключения с PRAGMA (WAL, внешние ключи, busy_timeout).
func dsn(path string) string {
	return path + "?_busy_timeout=5000&_journal_mode=WAL&_foreign_keys=on"
}
