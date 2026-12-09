# Хранение данных, библиотека и медиа

## Папка данных

Вычисляется в `main.go:resolveDataDir()`:

1. `DORAMAW_DATA_DIR` — если задан, используется как есть.
2. Android — `application.Mobile.StoragePath()`.
3. Десктоп — портативный каталог `<каталог exe>/data`. При первом запуске, если там нет
   `db/doramaw.db`, `seedPortable` копирует базу (`-wal`, `-shm`) и `adrama-device` из
   легаси-каталога `%APPDATA%\DoramaW`. Каждый файл пишется под временным именем и
   переименовывается после успешного копирования всех (база — последней); при сбое временные
   копии удаляются, и перенос повторяется при следующем запуске. Кэши не копируются —
   они пересоздаются.

Структура:

```
<dataDir>/
  db/doramaw.db          SQLite (+ -wal, -shm)
  adrama-device          стабильный UUID для заголовков ADrama
  cache/images/          кэш картинок каталога
  cache/thumbs/          <fileID>.jpg — миниатюры локальных видео
  cache/tmp/             TMPDIR для ffmpeg на Android
  logs/doramaw.log       журнал; doramaw.log.1 — предыдущий
  logs/go-panic.log      stderr/паники Go на Android
  webview/               профиль WebView2 (десктоп)
```

Настройки `DownloadDir` по умолчанию:

- десктоп — `~/Videos/DoramaW` (при ошибке — `~/Downloads`);
- Android — `/storage/emulated/0/Android/data/<pkg>/files/Downloads`, `<pkg>` из
  `/proc/self/cmdline`, fallback `ru.doramaw.app`.

## SQLite

### Драйвер и PRAGMA

| Платформа | Драйвер                                    | DSN                                                                                        |
| --------- | ------------------------------------------ | ------------------------------------------------------------------------------------------ |
| Десктоп   | `sqlite` (`modernc.org/sqlite`, чистый Go) | `file:<path>?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)` |
| Android   | `sqlite3` (`mattn/go-sqlite3`, cgo)        | `<path>?_busy_timeout=5000&_journal_mode=WAL&_foreign_keys=on`                             |

На Android modernc-драйвер не используется: его linux-бэкенд вызывает `lstat`, который
блокируется seccomp. Это единственное место, где cgo допустим, — платформенный драйвер.

`SetMaxOpenConns(4)`, `SetMaxIdleConns(2)`. Метки времени — `2006-01-02T15:04:05.000`
(`store.NowStamp`).

### Таблицы

**`settings`** — `key TEXT PRIMARY KEY`, `value TEXT NOT NULL`. Одна строка: ключ
`'settings'`, значение — JSON `models.Settings`.

**`catalog_cache`** — `key TEXT PRIMARY KEY`, `body BLOB`, `fetched_at TEXT`,
`expires_at TEXT`. Кэш ответов каталога; ключ и TTL описаны в `catalog.md`.

**`titles`** — локальный снапшот тайтлов:

| Колонка                                     | Тип                           |
| ------------------------------------------- | ----------------------------- |
| `id`                                        | TEXT PK, формат `provider:id` |
| `provider`, `provider_id`                   | TEXT                          |
| `name`, `original_name`, `overview`         | TEXT                          |
| `poster_path`, `backdrop_path`              | TEXT                          |
| `first_air_date`, `last_air_date`, `status` | TEXT                          |
| `countries`, `genres`                       | TEXT, JSON-массивы            |
| `adult`                                     | INTEGER                       |
| `vote_average`                              | REAL                          |
| `vote_count`, `seasons`, `episodes`         | INTEGER                       |
| `updated_at`                                | TEXT                          |

Индексы: `titles(name)`, `titles(original_name)`. Поля `year` и `kind` в таблице не
хранятся.

**`episode_progress`** — `title_id`, `season`, `episode`, `watched`, `position_ms`,
`duration_ms`, `watched_at`, `progress_updated_at` (когда позиция/отметка менялись
последний раз; по нему `Progress` выбирает точку продолжения); PK
`(title_id, season, episode)`.

**`collections`** — `id INTEGER PK AUTOINCREMENT`, `name`, `created_at`;
**`collection_items`** — `collection_id`, `title_id`, `added_at`, PK
`(collection_id, title_id)`. Таблицы создаются миграцией, но методов Store для них
нет — подборки в приложении пока не используются.

**`sources`** — ручные ссылки на озвучки/субтитры: `id`, `title_id`, `season`, `episode`,
`kind` (`voice`), `label`, `url`, `priority`, `created_at`, `last_ok_at`, `fail_count`.
Индекс `(title_id, season, episode)`.

**`download_jobs`** — состояние задач:

`id TEXT PK`, `title_id`, `title_name`, `season`, `episode`, `label`, `url`, `kind`,
`variant_id`, `variant_json`, `status`, `error`, `bytes_done`, `bytes_total`, `speed_bps`,
`segments_done`, `segments_total`, `output_path`, `tmp_dir`, `source_id`, `headers_json`,
`episode_id`, `created_at`, `updated_at`, `proxy`, `translation`, `conflict`.

**`download_segments`** — `job_id`, `idx`, `url`, `range_start` (-1), `range_end` (-1),
`bytes`, `status` (`pending`), PK `(job_id, idx)`. Используется для докачки HLS.

**`local_files`** — найденные и скачанные файлы:

`id INTEGER PK AUTOINCREMENT`, `path TEXT UNIQUE`, `title_id`, `season`, `episode`,
`size`, `mtime` (Unix-секунды), `duration_ms`, `width`, `height`, `vcodec`, `acodec`,
`container`, `created_at`, `matched_by` (`auto` | `download` | `manual` — ручная привязка |
`fuzzy` — автоподбор после скана по нечёткому совпадению ≥95 % | `detached` после отвязки).
Индекс `(title_id)`.

**`library_folders`** — `path TEXT PK`, `added_at`.

**`subscriptions`** — автозагрузка серий:

`title_id TEXT PK`, `title_name`, `poster_path`, `translation_id`, `source_id`, `season`
(1), `from_episode` (1), `max_quality`, `enabled` (1), `last_episode`, `created_at`,
`updated_at`, `last_check_at`, `last_error`.

### Миграции

Версия хранится в `PRAGMA user_version`; каждая миграция — отдельная транзакция.

| Версия                     | Содержание                                                                                                                                              |
| -------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- |
| начальная (`version == 0`) | создаёт все таблицы и индексы; в `download_jobs` сразу есть `headers_json`, `episode_id`, `proxy`, `translation`, `conflict`; ставит `user_version = 7` |
| V2                         | создаёт `subscriptions`; добавляет `headers_json`, `episode_id`; `user_version = 2`                                                                     |
| V3                         | `download_jobs.proxy`; `user_version = 3`                                                                                                               |
| V4                         | `download_jobs.translation`, `download_jobs.conflict`; `user_version = 4`                                                                               |
| V5                         | починка `local_files.mtime`: текстовые метки (старый `NowStamp()`) переводятся в Unix-секунды; `user_version = 5`                                       |
| V6                         | `episode_progress.progress_updated_at`; `user_version = 6`                                                                                              |
| V7                         | удаление таблицы `library_entries` (функция «Мои списки» убрана); `user_version = 7`                                                                    |

Особенности:

- ALTER-миграции терпимы к повторному запуску: ошибка `duplicate column` игнорируется.
- Свежая база создаётся сразу с полной схемой и `user_version = 7`.
- Новая миграция: добавить ветку в `migrate()`, тело `migrateVN()`, обновить таблицу
  «Таблицы» в этом документе и запись в `doc/changelog.md`.

### Методы Store

- Настройки: `GetSettings`, `SaveSettings`.
- Кэш: `CacheGet`, `CachePut`, `CachePurge`, `CachePurgeExcept`.
- Тайтлы: `UpsertTitle`, `GetTitle`, `TitlesByIDs`, `AllTitles` (весь снапшот для
  нечёткого подбора в библиотеке), `FindTitlesByName` (поиск
  подстроки без учёта регистра по `name`/`original_name`, в том числе для кириллицы;
  сравниваются нормализованные имена — нижний регистр, `ё → е`, только буквы и цифры.
  `LIKE` SQLite сворачивает регистр лишь для ASCII, поэтому фильтр идёт на стороне Go
  по всем тайтлам; `ORDER BY vote_count DESC`, по умолчанию 10).
- Задачи: `CreateJob`, `SetJobStatus`, `SetJobProgress`, `SetJobEpisode`,
  `SetJobOutput`, `Job`, `Jobs`, `UnfinishedJobs`, `DeleteJob` (задача и её сегменты
  удаляются одной транзакцией), `ReplaceSegments`, `Segments`, `MarkSegment`,
  `SetJobOutputPath`.
- Файлы: `UpsertLocalFile` (сам делает `os.Stat`, пишет `size` и `mtime`; один
  оператор `INSERT ... ON CONFLICT(path) DO UPDATE ... RETURNING id`, поэтому скан и
  завершение загрузки могут индексировать один путь одновременно; при конфликте
  обновляются `title_id`, `season`, `episode`, метаданные, а `created_at` и
  `matched_by` остаются — новая строка с тайтлом получает `matched_by = "download"`),
  `LocalFiles`,
  `LocalFile`, `LocalFileByPath`, `LocalFilesForTitle`, `DeleteLocalFile`,
  `AttachLocalFile`, `SetLocalFilePath`; папки: `Folders`, `AddFolder`, `RemoveFolder`,
  `SetFolders`.
- Библиотека: `MarkEpisode`, `SetPosition`, `GetProgress`,
  `WatchedEpisodes` (ключи `"season:episode"`).
- Ссылки: `Sources`, `SaveSource`, `DeleteSource`.
- Подписки: `Subscriptions`, `Subscription`, `SaveSubscription` (перезаписывает только
  настройки; `last_episode`, `last_check_at`, `last_error` пишет один `SetSubscriptionCheck`),
  `DeleteSubscription`,
  `SetSubscriptionCheck`, `JobForEpisode`.

## Сканер библиотеки (`internal/library`)

### Обход

- Папки — `library_folders` (настройка `libraryFolders`) плюс папка загрузок
  (`settings.downloadDir`): она обходится всегда, без записи в `library_folders`,
  иначе ранее скачанные серии не попадают в библиотеку. Дубликаты корней
  отбрасываются.
- `filepath.WalkDir`, глубина не больше 6; пропускаются каталоги, начинающиеся с `.`,
  `.tmp`, `node_modules` (в папке загрузок лежат временные файлы незавершённых
  загрузок в `.tmp/<id>`).
- Расширения: `.mp4`, `.mkv`, `.avi`, `.webm`, `.mov`, `.m4v`, `.ts` (регистр не важен).
- Дедупликация по `filepath.Clean`, результат сортируется.
- 4 воркера; прогресс `scan:progress` — не чаще 4 раз в секунду.

### Что считается изменением

- Существующая запись с тем же размером файла пропускается: сравнивается только `size`,
  `mtime` для решения не используется.
- `ScanResult.Removed` в контракте есть, но сканер его не заполняет: пропавшие с диска
  записи не удаляются. Их убирает `LibraryService.Files()` — при заходе в библиотеку
  запись удаляется, только если сам файл отсутствует, а его родительский каталог существует
  (недоступный внешний диск привязки не стирает) и не идёт перенос папки загрузок.
- Пользовательская отвязка (`matched_by = "detached"`) считается ручной: сканер не привязывает
  такой файл заново.
- Ручная привязка (`matched_by != "auto"`) не пересматривается.

### Парсинг имён (`parse.go`)

Результат — `Parsed{Title, Season, Episode, Year}`; ненайденные числа = 0.
Если маркер серии найден, но сезона в имени нет, сезон считается первым:
каноническое имя загрузки первого сезона — «Название - Серия 07» без «S01».

Порядок:

1. Убрать расширение.
2. Маркер серии, первое совпадение: `S01E05` / `s1e2` → `1x02` →
   `S02 - Серия 07` (сезон + «серия/выпуск/эпизод/episode») → `EP02` / `E2` →
   `Серия 2` / `Выпуск 2`.
3. Год `19xx/20xx` в скобках или отдельным токеном.
4. Название — всё до самого левого маркера, очищенное от скобок, тегов качества и
   пунктуации.
5. Если название пустое (файл начинается с маркера), маркеры заменяются пробелами, а
   затем сканер берёт название из имени родительской папки (папку сезона пропускает,
   см. «Папки сезонов»).

Релиз-теги (`1080p`, `WEB-DL`, `x265`, `HDR`, `Rus`, `Dub`, …) выбрасываются. Скобки с
тегом — тоже; скобки с обычным текстом сохраняют содержимое.

Примеры:

| Файл                                  | Title           | S   | E   | Year |
| ------------------------------------- | --------------- | --- | --- | ---- |
| `Дорама.2023.S01E05.1080p.WEB-DL.mkv` | Дорама          | 1   | 5   | 2023 |
| `Дорама s1e2 (2021) [1080p].mkv`      | Дорама          | 1   | 2   | 2021 |
| `Дорама.1x02.WEBRip.720p.mp4`         | Дорама          | 1   | 2   | 0    |
| `Истина в костях - Серия 14.mp4`      | Истина в костях | 1   | 14  | 0    |
| `Путешествие 2 - S02 - Серия 01.mp4`  | Путешествие 2   | 2   | 1   | 0    |
| `Моя.Дорама.EP02.avi`                 | Моя Дорама      | 1   | 2   | 0    |
| `Сериал.выпуск 2.webm`                | Сериал          | 1   | 2   | 0    |
| `[Rus] Дорама 2024 S02E07.ts`         | Дорама          | 2   | 7   | 2024 |
| `Серия 7.mkv`                         | (из папки)      | 1   | 7   | 0    |
| `E2E.mp4`                             | E2E             | 0   | 0   | 0    |

### Папки сезонов

Папка, названная только номером сезона — `S01`, `Season 2`, `Сезон 3`, `1 сезон`
(регистр и разделители не важны), — тайтлом не считается:

- если имя файла не даёт названия (`S01E01.mkv`, `Серия 07.mkv`), название берётся
  из родительской папки, а не из папки сезона (вложенные папки сезонов пропускаются
  все);
- если в имени файла есть номер серии, но нет сезона, сезон берётся из ближайшей
  папки сезона: `Сезон 2\Серия 07.mkv` → сезон 2. Сезон в имени файла всегда важнее
  папки;
- без номера серии сезон из папки не подставляется.

### Привязка к тайтлу

- `normalize`: нижний регистр, `ё → е`, только буквы/цифры, остальное — один пробел.
- Кандидаты — `FindTitlesByName`, до 10.
- `scoreTitle`: точное совпадение нормализованного имени (Name или OriginalName) — `1.0`;
  вхождение подстроки (от 3 символов) — `0.7`.
- Порог `attachThreshold = 0.8`, поэтому фактически привязывается только точное
  совпадение.
- При успехе `AttachLocalFile(..., "auto")`; при скачивании — `"download"`.

### ffprobe

При наличии `media.Tools` заполняются `durationMs`, `width`, `height`, `vcodec`,
`acodec`, `container`. Ошибка probe не фатальна — запись сохраняется с нулевыми полями.

## Медиа (`internal/media`)

- `Tools{FFmpeg, FFprobe}`: пустой путь — поиск в `PATH`, абсолютный — как есть.
- `Exists`, `Run` (таймаут через контекст, stderr в тексте ошибки до 2000 байт).
- Windows: дочерний процесс скрыт (`HideWindow`, `CREATE_NO_WINDOW`).
- Android:
  - `DefaultFFmpeg`/`DefaultFFprobe` → `<nativeLibDir>/libffmpeg.so` / `libffprobe.so`;
    `nativeLibDir` определяется по `/proc/self/maps` (строка с `libwails.so`);
  - `EnsureExecutable` ставит `0755` (пакетный менеджер снимает бит);
  - `CmdEnv` добавляет `LD_LIBRARY_PATH=<nativeLibDir>` и `TMPDIR=<dataDir>/cache/tmp`;
  - `normalizeToolPaths` перепривязывает настройки к встроенным бинарникам.
- `Probe` — `ffprobe -v error -print_format json -show_format -show_streams`, таймаут 30 с. Видеопоток обложки (`disposition.attached_pic = 1`) пропускается;
  если другого видео нет, берётся он.
- `Thumbnail` — кадр на 10-й секунде, при ошибке повтор с 0-й:
  `ffmpeg -hide_banner -nostdin -y -ss <seek> -i <src> -frames:v 1 -vf scale=400:-2 -q:v 3`.
  Таймаут 60 с. Миниатюры кладутся в `cache/thumbs/<fileID>.jpg` и отдаются по
  `/thumb/<id>` с `Cache-Control: max-age=86400`.

## Логи (`internal/logfile`)

- Файл `<dataDir>/logs/doramaw.log`, `0644`, дописывание.
- Формат: `YYYY-MM-DD HH:MM:SS.mmm LEVEL текст`; уровень выровнен по 5 символов
  (`INFOf`, `WARNf`, `ERRORf`).
- Пишется и в файл, и в `os.Stderr`, под мьютексом.
- Ротация только при старте: файл больше 5 МиБ переименовывается в `doramaw.log.1`
  (предыдущий `.1` перезаписывается).
- Android: `RedirectPanicLog` перенаправляет stderr в `<dataDir>/logs/go-panic.log`,
  чтобы паники Go не терялись в logcat. На десктопе — no-op.
- `log.Fatal` разрешён только в `main`.

## Контракт (`internal/models`)

Все JSON-поля — camelCase. Полные структуры — `internal/models/models.go` и
`subscriptions.go`. Наиболее важные:

- `Settings` — `language`, `includeAdult`, `theme`, `downloadDir`, `maxJobs`,
  `segmentsPerJob`, `speedLimitKBps`, `maxHeight`, `ffmpegPath`, `ffprobePath`, `browserPath`,
  `libraryFolders`, `imageCacheMB`, `autoResume`, `catalogFilters`.
- `Title`, `TitleDetails` (встраивает `Title`), `Page`, `Home`, `Season`, `Episode`,
  `Translation`, `TranslationSource`, `SeasonOverview`, `Person`, `Tag`,
  `DiscoverQuery`.
- `Progress`, `Source`, `LocalFile`, `ScanResult`, `ScanProgress`,
  `LibraryChanged`, `FolderListing`.
- `Variant`, `ProbeResult`, `AddDownload`, `Job`, `DownloadProgress`, `DownloadState`,
  `ExistingFile`, `DirMoveProgress`.
- `Subscription`, `SubscriptionInput`, `BatchDownload`, `BatchResult`, `EpisodeRef`,
  `QueueProgress`.

### Настройки по умолчанию

| Поле                         | Значение                      |
| ---------------------------- | ----------------------------- |
| `language`                   | `ru-RU`                       |
| `includeAdult`               | `true`                        |
| `theme`                      | `dark`                        |
| `maxJobs`                    | 2                             |
| `segmentsPerJob`             | 6                             |
| `speedLimitKBps`             | 0 (без лимита)                |
| `maxHeight`                  | 1080                          |
| `ffmpegPath` / `ffprobePath` | `ffmpeg` / `ffprobe`          |
| `browserPath`                | пусто (автопоиск Chrome/Edge) |
| `libraryFolders`             | `[]`                          |
| `imageCacheMB`               | 512                           |
| `autoResume`                 | `true`                        |

`GetSettings` восстанавливает `libraryFolders` и `downloadDir`, если они пусты/`nil`.
