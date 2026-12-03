# DoramaW — правила проекта

## Проект

Десктопный каталог дорам с загрузками: Go 1.27 + Wails v3.1.0, фронтенд React 18 + TypeScript + Vite.
Windows x64, данные в `%APPDATA%\DoramaW` (портативно — `<exe>\data`).

## Границы

- Каталог — публичный API ADrama (метаданные, серии, источники видео), без токена пользователя.
- Никакого регионального скрытия контента; единственный фильтр — пользовательский «скрывать 18+».

## Сборка и запуск

```
wails3 generate bindings -ts -i -clean   # после изменения методов сервисов
task dev                                 # порт 9246
task build                               # bin/doramaw.exe
task package                             # NSIS (нужен makensis)
go test ./internal/...
```

Фронтенд: `cd frontend && pnpm build` (включает `tsc`).

## Структура

- `main.go` — сборка приложения, окно, события.
- `internal/app` — Wails-сервисы, asset handler, склейка зависимостей.
- `internal/store` — SQLite (modernc, без cgo), миграции по `PRAGMA user_version`.
- `internal/catalog` — интерфейс провайдера, кэш, картинки; `internal/adrama` — клиент и провайдер ADrama, `internal/resolve` — интерпретатор /video/pipeline.
- `internal/download` — очередь, движки http/hls/dash/ffmpeg, ремукс.
- `internal/library`, `internal/media` — сканер и ffprobe/ffmpeg.
- `frontend/src` — React-интерфейс; `frontend/bindings` генерируется.

## Конвенции

- JSON-контракт — camelCase, даты `2006-01-02T15:04:05.000`, пути в контракте через `/`.
- Никаких новых зависимостей без необходимости; cgo запрещён.
- `log.Fatal` только в `main`; логи — `internal/logfile`.
- Долгие задачи не привязываются к контексту вызова из фронтенда: вызов возвращает id, прогресс идёт событиями.
- События: `download:progress`, `download:state`, `scan:progress`, `scan:done`, `library:changed`, `subscription:queued`.
- Версия: `main.go` (`var version`), `build/config.yml`, `build/windows/info.json`, `frontend/package.json` + запись в `doc/changelog.md`.
- После каждой решённой задачи версия поднимается на 1 пункт (patch: 0.2.10 → 0.2.11) и приложение обязательно собирается (`task build` → `bin/doramaw.exe`). Задача не считается выполненной без сборки; версия и запись в `doc/changelog.md` обновляются в той же правке.
- После правок: `go test ./internal/...`, `pnpm build`, `wails3 build`.

## Проверка UI

`go build -tags mcp -o bin/doramaw-mcp.exe .` — встроенный MCP Wails на `http://127.0.0.1:9099/mcp`.

## Проверки (уточнение)
- `go build ./...` падает на `build/ios` (служебный пакет без main). Используйте `go build . ./internal/...` и `go vet . ./internal/...`.
- E2E-тест загрузок требует ffmpeg/ffprobe в PATH (иначе skip): `go test ./internal/download -run TestDownloadHLSPlainAndAES -v`.
- Live-тесты каталога (нужен сеть): `ADRAMA_LIVE=1 go test ./internal/adrama ./internal/resolve`.
- MCP для UI: `go build -tags mcp -o bin/doramaw-mcp.exe .`, запуск с `WAILS_MCP_PORT=9099`, инструменты `js_eval`, `dom_query`, `call_bound_method`, `screenshot_dom`.
