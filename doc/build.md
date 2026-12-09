# Сборка, артефакты, релиз

## Что нужно

- Go 1.26+ (`go.mod`).
- Wails CLI v3.1.0: `go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0`.
- Node.js + pnpm (фронтенд).
- [go-task](https://taskfile.dev/) — все команды `task ...`.
- Windows: WebView2 (обычно уже установлен), `makensis` — только для установщика.
  Для встроенного плеера нужен LibVLC: установленный VLC или portable в `bin/vlc`
  (`libvlc.dll`, `libvlccore.dll`, `plugins`).
- Android: JDK, Android SDK, NDK, `adb`; ffmpeg/ffprobe для Android — скрипт
  `scripts/fetch-ffmpeg-android.ps1`; LibVLC подтягивается Gradle-зависимостью
  `org.videolan.android:libvlc-all`.

## Первый запуск и биндинги

```
wails3 generate bindings -ts -i -clean   # после изменения методов сервисов
task dev                                 # vite на 9246 + приложение
```

`frontend/bindings` — генерируемый код; в git он лежит, но руками не правится. После
добавления/переименования публичного метода сервиса биндинги обязательно
перегенерируются, иначе `tsc` в `pnpm build` упадёт.

## Windows

```
task build     # bin/doramaw.exe
task package   # bin/doramaw-amd64-installer.exe (NSIS; нужен makensis)
task run       # запустить собранный exe
```

`task build`:

1. `go mod tidy`;
2. `common:build:frontend` — `pnpm build` (`tsc && vite build --mode production`);
3. `generate:icons`;
4. `wails3 generate syso` (иконка, манифест, версия из `build/windows/info.json`);
5. `go build` с тегами `production`, `CGO_ENABLED=0`, `-trimpath`,
   `-ldflags="-w -s -H windowsgui"` → `bin/doramaw.exe`.

Важно: фронтенд вшивается через `//go:embed frontend/dist`, а `frontend/dist` в
`.gitignore`. Поэтому `go build .` без предварительного `pnpm build` соберёт exe со
старым/пустым фронтендом.

Установщик: `build/windows/nsis/project.nsi`, `OutFile` →
`bin/doramaw-amd64-installer.exe`.

## Server (без GUI)

```
task build:server   # bin/doramaw-server.exe
task run:server
```

Тот же Go-код с тегом `server`; платформенные файлы используют десктопные ветки.
Для обычной работы не нужен.

## Linux

Linux не обязательно иметь локально — сборка идёт в GitHub Actions на
`ubuntu-24.04` (`.github/workflows/release.yml`).

```
task build                        # bin/doramaw (нативная сборка на Linux)
VERSION=0.3.51 GOARCH=amd64 task linux:generate:dotdesktop
VERSION=0.3.51 GOARCH=amd64 task linux:generate:deb
VERSION=0.3.51 GOARCH=amd64 task linux:generate:rpm
```

Пакеты описывает `build/linux/nfpm/nfpm.yaml`: версия берётся из `VERSION`,
зависимости — GTK4 и WebKitGTK 6.0. Иконка и `.desktop` генерируются
`generate:dotdesktop`.

С Windows без Linux можно собрать только CGO-free вариант (экспериментальный
бэкенд Wails; GUI всё равно требует установленных GTK4/WebKitGTK 6.0):

```
$env:GOOS="linux"; $env:CGO_ENABLED="0"; go build -tags production,purego -o bin/doramaw
```

Полноценные `.deb`/`.rpm` и AppImage делаются на Linux-раннере.

## Android

```
pwsh -File scripts/fetch-ffmpeg-android.ps1     # один раз: build/android/ffmpeg/<abi>
pwsh -File scripts/build-android.ps1            # debug APK: arm64 + x86_64
pwsh -File scripts/build-android.ps1 -Arch arm64        # только устройство
pwsh -File scripts/build-android.ps1 -Arch amd64        # только эмулятор
pwsh -File scripts/build-android.ps1 -Install           # собрать и установить через adb
pwsh -File scripts/build-android.ps1 -SkipFrontend      # не пересобирать фронтенд
```

Скрипт повторяет POSIX-шаги Wails на PowerShell:

1. `wails3 android overlay:gen`;
2. `wails3 generate bindings -f '-tags=android' -clean=true -ts -i` — на хосте, без
   `GOOS=android`, иначе wails3 теряет сервисы;
3. `pnpm build`;
4. `go build -buildmode=c-shared` под NDK clang: `arm64-v8a` (aarch64, доп.
   `-extldflags=-Wl,-z,max-page-size=16384` для Android 15+) и `x86_64`; теги
   `android,debug`;
5. копирование `ffmpeg/*.so` в `jniLibs`;
6. `gradlew assembleDebug` → `bin/doramaw.apk`.

Переменные окружения (`CC`, `CXX`, `GOOS`, `GOARCH`, `CGO_ENABLED`) восстанавливаются в
`finally`, чтобы не сломать последующие десктопные сборки.

`build/android/app/build.gradle` содержит `versionCode` и `versionName` — их надо
синхронизировать с версией приложения вручную при каждом релизе (`versionCode`
целочисленный: `0.2.48` → `48`).

## Иконки

- Источник — `build/appicon.png`.
- `task generate:icons` собирает `.ico` (Windows) и `.icns` (macOS).
- Android-иконки — `pwsh -File scripts/make-icons.ps1` (адаптивная иконка + растровые
  `ic_launcher` по плотностям).

## Версия

Версия хранится в нескольких местах и поднимается **в одной правке** с изменением:

| Файл                             | Что менять                                                         |
| -------------------------------- | ------------------------------------------------------------------ |
| `main.go`                        | `var version = "0.2.48"`                                           |
| `build/config.yml`               | `info.version`                                                     |
| `build/windows/info.json`        | `file_version`, `product_version`, `FileVersion`, `ProductVersion` |
| `frontend/package.json`          | `version`                                                          |
| `build/android/app/build.gradle` | `versionName`, `versionCode`                                       |
| `doc/changelog.md`               | новая запись сверху                                                |

Правило проекта: после каждой решённой задачи patch-версия увеличивается на 1
(`0.2.48` → `0.2.49`), добавляется запись в `doc/changelog.md`, и приложение
собирается. Задача не считается выполненной без `bin/doramaw.exe`.

## Артефакты

Все сборки — только в `bin/`; портативные данные — `bin/data`.

| Что             | Команда                                              | Путь                                 |
| --------------- | ---------------------------------------------------- | ------------------------------------ |
| Windows exe     | `task build`                                         | `bin/doramaw.exe`                    |
| Установщик NSIS | `task package`                                       | `bin/doramaw-amd64-installer.exe`    |
| Android APK     | `pwsh -File scripts/build-android.ps1`               | `bin/doramaw.apk`                    |
| Server          | `task build:server`                                  | `bin/doramaw-server.exe`             |
| Linux бинарник  | `task build` (на Linux)                              | `bin/doramaw`                        |
| Linux пакеты    | `task linux:generate:deb`, `task linux:generate:rpm` | `bin/doramaw.deb`, `bin/doramaw.rpm` |

В корне репозитория exe/apk не держим.

Рядом с `bin/doramaw.exe` должна лежать папка `bin/vlc` с portable VLC
(`libvlc.dll`, `libvlccore.dll`, `plugins`): встроенный плеер загружает её.
Если VLC установлен в систему, папка не обязательна. Отдельный процесс `vlc.exe`
не запускается — видео рисуется внутри окна приложения.

## Проверки

```
go test ./internal/...
go vet . ./internal/...
cd frontend && pnpm build
```

Особенности:

- `go build ./...` падает на `build/ios` (служебный пакет без `main`) — используйте
  `go build . ./internal/...`.
- E2E загрузок требует ffmpeg/ffprobe в PATH (иначе тест пропускается):
  `go test ./internal/download -run TestDownloadHLSPlainAndAES -v`.
- Live-тесты каталога (нужна сеть): `ADRAMA_LIVE=1 go test ./internal/adrama ./internal/resolve`.
- UI-проверка через встроенный MCP:
  `go build -tags mcp -o bin/doramaw-mcp.exe .`, запуск с `WAILS_MCP_PORT=9099`,
  инструменты `js_eval`, `dom_query`, `call_bound_method`, `screenshot_dom`.

Подробнее — `troubleshooting.md`.

## Релизный чеклист

1. Код и тесты: `go test ./internal/...`, `pnpm build`.
2. Поднять версию во всех файлах из таблицы «Версия».
3. Записать изменения в `doc/changelog.md` (пользовательским языком: что и зачем).
4. Обновить затронутые документы `doc/*.md` (правила — в `AGENTS.md`).
5. `task build` → проверить, что `bin/doramaw.exe` запускается.
6. При необходимости `task package` и/или `pwsh -File scripts/build-android.ps1`.
7. Проверить, что в `bin/` лежат только актуальные артефакты.

## Релиз

Релизы собираются и публикуются локально:

```
pwsh -File scripts/release.ps1            # всё: APK, Linux, Windows, тег, релиз
pwsh -File scripts/release.ps1 -Draft     # черновик релиза
pwsh -File scripts/release.ps1 -SkipAndroid
```

Скрипт идёт по шагам: Android APK → Linux (`tar.gz`, `.deb`, `.rpm`) → Windows
exe и NSIS, собирает файлы в `dist/`, проверяет их, ставит тег `v<версия>` и
создаёт GitHub Release с заметками из `doc/changelog.md`.

Требования: чистая рабочая копия (всё закоммичено), `gh` с доступом к
репозиторию, `makensis` для установщика (без него — `-SkipInstaller`).
Версия берётся из `main.go` и заранее поднимается во всех файлах.

CI (`.github/workflows/release.yml`) — только ручной фолбэк `workflow_dispatch`:
собирает артефакты Windows/Linux/Android, но релиз не публикует. По тегу не
запускается.
