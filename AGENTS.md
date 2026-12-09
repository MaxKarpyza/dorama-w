# DoramaW — правила проекта

## Проект

Десктопный каталог дорам с загрузками: Go 1.26 (`go.mod`) + Wails v3.1.0, фронтенд React 18 + TypeScript + Vite.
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
pwsh -File scripts/build-android.ps1     # bin/doramaw.apk (debug, arm64 + x86_64)
pwsh -File scripts/release.ps1           # собрать всё и опубликовать релиз
go test ./internal/...
```

Фронтенд: `cd frontend && pnpm build` (включает `tsc`).

## Артефакты

Все сборки складываются только в `bin/` — там же портативные данные `bin/data`:

| Что              | Команда                                | Путь                              |
| ---------------- | -------------------------------------- | --------------------------------- |
| Windows exe      | `task build`                           | `bin/doramaw.exe`                 |
| Установщик NSIS  | `task package`                         | `bin/doramaw-amd64-installer.exe` |
| Android APK      | `pwsh -File scripts/build-android.ps1` | `bin/doramaw.apk`                 |
| Server (без GUI) | `task build:server`                    | `bin/doramaw-server.exe`          |

В корне репозитория exe/apk не держим: `bin/` — единственное место выдачи.

## Релизы

- Релизы собираются и публикуются **локально**: `pwsh -File scripts/release.ps1`.
  Скрипт собирает Windows exe и NSIS-установщик, Linux (`tar.gz`, `.deb`, `.rpm`),
  Android APK, ставит тег `v<версия>` и создаёт GitHub Release.
- Флаги: `-Draft`, `-SkipAndroid`, `-SkipLinux`, `-SkipWindows`, `-SkipInstaller`,
  `-NoPush`, `-DryRun`.
- Версия берётся из `main.go`; перед запуском она уже должна быть поднята во всех
  файлах, а рабочая копия — закоммичена и чистая.
- GitHub Actions (`.github/workflows/release.yml`) — только ручной фолбэк
  (`workflow_dispatch`) для сборки артефактов без публикации; по тегу не запускается.
  Основной путь релиза — локальный скрипт.

## Структура

- `main.go` — сборка приложения, окно, события.
- `internal/app` — Wails-сервисы, asset handler, склейка зависимостей.
- `internal/store` — SQLite (modernc на десктопе, mattn/go-sqlite3 на Android), миграции по `PRAGMA user_version`.
- `internal/catalog` — интерфейс провайдера, кэш, картинки; `internal/adrama` — клиент и провайдер ADrama, `internal/resolve` — интерпретатор /video/pipeline.
- `internal/download` — очередь, движки http/hls/dash/ffmpeg, ремукс.
- `internal/library`, `internal/media` — сканер и ffprobe/ffmpeg.
- `internal/instance` — единственный запущенный экземпляр (mutex/flock).
- `frontend/src` — React-интерфейс; `frontend/bindings` генерируется.

## Документация

Вся документация — в `doc/`, точка входа — `doc/README.md`. Корневой `README.md` — краткое
описание продукта, запуск и сборка; техническую документацию он не дублирует.

Правила:

- **Сначала читай, потом меняй.** Перед правкой поведения открой документ затронутого раздела
  (таблица ниже). Документация — основной источник истины об архитектуре и контрактах.
- **Обновляй в той же правке.** Если изменение поведения или контракта вошло в код, документ
  правится в том же коммите/правке. Код и `doc/` не должны расходиться.
- **Новые сущности — сразу в документ.** Новый сервис, метод биндинга, событие, таблица или
  миграция, настройка, маршрут, движок загрузки, источник видео появляются в соответствующем
  документе вместе с кодом.
- **Заменяй, а не помечай.** Устаревший текст удаляется и переписывается. Пометки «устарело»,
  дублирующие описания и мёртвые ссылки не оставляем. Замеченную ошибку в документации
  исправляй сразу.
- **`doc/changelog.md` — для пользователя.** Туда идёт, что изменилось в приложении и зачем,
  по версиям. Технические детали (схема, алгоритмы, эндпоинты) — в тематических документах.
- **Формат.** Русский язык, имена контракта в camelCase, команды и пути — в обратных кавычках
  или блоках, ссылки на код — `internal/пакет/файл.go:строка`.

Куда писать при изменении:

| Меняешь                                                                             | Документ                 |
| ----------------------------------------------------------------------------------- | ------------------------ |
| Слои, зависимости, потоки данных, платформенные ветки                               | `doc/architecture.md`    |
| Wails-сервисы, их методы, события, asset handler, автозагрузку серий, перенос папок | `doc/backend.md`         |
| API ADrama, кэш ответов, прокси, источники видео, resolve, кэш картинок             | `doc/catalog.md`         |
| Очередь и движки загрузок, HLS/DASH/ffmpeg, склейку, имена файлов, `.tmp`           | `doc/downloads.md`       |
| Схему БД и миграции, настройки, сканер библиотеки, ffprobe/миниатюры, логи          | `doc/storage.md`         |
| Страницы, диалоги, роутер, контекст, события и подписки, стили, Android-UI          | `doc/frontend.md`        |
| Сборку, артефакты, версию, упаковку и релиз                                         | `doc/build.md`           |
| Логи, папку данных, типовые сбои, тесты и live-проверки                             | `doc/troubleshooting.md` |

## Конвенции

- JSON-контракт — camelCase, даты `2006-01-02T15:04:05.000`, пути в контракте через `/`.
- Никаких новых зависимостей без необходимости; cgo запрещён, кроме Android-драйвера SQLite (`internal/store/driver_android.go`) и Android-сборки.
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
