# Бэкенд: приложение, сервисы, события

## Точка входа (`main.go`)

- `//go:embed all:frontend/dist` — фронтенд вшивается в exe; перед сборкой нужен
  `pnpm build`.
- `var version` — версия приложения (поднимается вместе с `build/config.yml`,
  `build/windows/info.json`, `frontend/package.json` и `build/android/app/build.gradle`).
- Android пересоздаёт активность и вызывает `main` повторно в том же процессе, поэтому:
  - `registerEventsOnce` — типизированные события регистрируются один раз;
  - `runGUIOnce` — GUI-цикл запускается один раз.
- `runGUI` сначала берёт блокировку единственного экземпляра (`instance.Acquire`,
  ключ `app.doramaw.desktop`), и только потом открывает данные. Второй процесс
  уведомляет запущенный (`instance.Activate`) и завершается, не трогая БД, кэш и журнал.
- `runGUI` создаёт `application.New` с шестью сервисами, asset handler, single-instance
  (`app.doramaw.desktop`) и окном 1360×860 (минимум 1024×680, фон `#0c0c0e`).
- `resolveDataDir` — `DORAMAW_DATA_DIR` → Android `Mobile.StoragePath()` → портативно
  `<exe>/data`; при первом запуске `seedPortable` переносит БД (`-wal`, `-shm`) и
  `adrama-device` из `%APPDATA%\DoramaW`: каждый файл копируется во временное имя рядом с
  целью, переименование — только после успешного копирования всех (основная база последней);
  при сбое временные копии удаляются, и перенос повторяется на следующем запуске
  (признак переноса — наличие `db/doramaw.db`). Подробности — `storage.md`.

## Состав `App` (`internal/app/app.go`)

`New(dataDir, version)`:

1. создаёт `cache/images`, `cache/thumbs`, `cache/tmp` (tmp — для Android);
2. `logfile.Init`, `RedirectPanicLog`;
3. открывает SQLite `<dataDir>/db/doramaw.db`, читает настройки;
4. `setupPlatform()` — платформенная ветка (Android: tmp, пути ffmpeg);
5. общий `http.Client`: `ProxyFromEnvironment`, пул соединений, таймауты, HTTP/2;
6. `catalog.NewService(store, settings, httpClient, dataDir, imagesDir, version)`;
7. `media.Tools` с путями из настроек (`SetPaths`);
8. `download.NewManager(store, settings, emit)`, `SetProbe(Tools.Probe)`,
   `OnState = syncForeground`;
9. `resolve.New(catalog.Client(), httpClient)`;
10. `library.Scanner` с эмитом `scan:progress`.

`Close` останавливает загрузки, закрывает store и лог.

Настройки:

- `Settings()` возвращает копию и подмешивает актуальные `LibraryFolders` из store.
- `SetSettings()` обновляет настройки, пути ffmpeg/ffprobe (`Tools.SetPaths`) и
  `Downloads.ApplySettings()`. Пути в `media.Tools` меняются и читаются под мьютексом
  (`SetPaths`, `FFmpegBin`, `FFprobeBin`, `Available`) — их одновременно читают сканер,
  загрузчик и asset handler.

`Close` сначала дожидается фоновой проверки подписок (`stopSubscriptions`: отмена контекста,
`subWg.Wait`) и только потом останавливает загрузки и закрывает store — проверка не пишет
в закрытую базу.

Все сервисные вызовы каталога идут с таймаутом 45 с (`serviceTimeout`); probe — 60 с,
`TestProvider` — 30 с, сканирование — 30 мин.

## Asset handler (`internal/app/assets.go`)

Один `http.Handler`, раздача по префиксу:

| Путь                            | Что отдаёт                                                                                                                                                                       |
| ------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `/img/{size}/{src}`             | кэш картинок TMDB-путей (оригинал не кэшируется)                                                                                                                                 |
| `/rimg/{size}/{base64url(url)}` | кэш миниатюр сторонних CDN (ADrama); адрес едет в пути, а не в query — Android-мост ассетов query-строку отбрасывает. Старый вид `/rimg/{size}?u={url}` тоже принимается         |
| `/thumb/{fileID}`               | миниатюра `cache/thumbs/<id>.jpg`; если нет — ffmpeg (60 с) пишет во временный файл рядом и `os.Rename` — параллельные запросы одного id не портят файл и не отдают недописанный |
| всё остальное                   | `frontend/dist` из `embed.FS`                                                                                                                                                    |

REST-API `/api` нет: UI↔Go общается через Wails bindings и события. Локальное видео
открывается нативным LibVLC по файловому пути (встроенное окно на десктопе, Activity
на Android); HTTP-раздача медиа в WebView больше не используется.

Кэш картинок и защита от SSRF описаны в `catalog.md`.

## Сервисы

Все сервисы зарегистрированы в `main.go`; фронтенд обращается к ним через
`frontend/bindings`. После изменения публичных методов нужно перегенерировать биндинги
(`wails3 generate bindings -ts -i -clean`).

### `SettingsService` — «Настройки»

`Get`, `Save`, `SaveCatalogFilters`, `TestProvider`, `ClearCache`, `Provider`, `Version`,
`PickFolder`, `OpenDataDir`, `ListFolders` (в `folders.go`).

`Save` (и идущая через неё смена папки) во время переноса папки загрузок (`movingDir`)
отклоняет другое значение `downloadDir` («идёт перенос папки загрузок, подождите»); сам
перенос сохраняет настройки через внутренний `save(in, moving=true)`.
Сохранение остальных настроек блокировкой не затрагивается.

`Save` валидирует:

- `language` — `ru-RU`/`en-US`, `theme` — `system`/`dark`/`light`; неверное значение
  сохраняет текущее;
- `maxJobs` 1…6, `segmentsPerJob` 1…16, `speedLimitKBps` 0…1 000 000, `maxHeight` 0…2160,
  `imageCacheMB` 64…8192;
- пустые `ffmpegPath`/`ffprobePath`/`downloadDir` заменяются значениями по умолчанию;
- создаёт папку загрузок, чистит дубли и несуществующие библиотечные папки.

### `CatalogService` — «Каталог»

`Search`, `Discover`, `Title`, `Season`, `Person`, `Genres`, `Countries`, `Tags`, `Sorts`,
`DubbedEpisodes`, `Refresh`. Все, кроме `Refresh`, идут через `catalog.Service` с таймаутом 45 с;
`DubbedEpisodes` — со своим таймаутом 2 мин (пачка карточек опрашивается по очереди).

`Genres(provider)`, `Countries(provider)`, `Tags(group, provider)` и `Sorts(provider)`
адресуют конкретный каталог (`adrama`/`serialy`); `Discover` берёт провайдера из
`DiscoverQuery.Provider`, `Title`/`Season`/`Person` — из префикса ID.

`DubbedEpisodes(ids)` возвращает `map[titleID]число` — сколько серий тайтла вышли с озвучкой
(бейдж на карточках каталога). Это один запрос `releases/{id}/episodes` на тайтл, параллельно
не больше трёх, число кэшируется в SQLite на сутки (`internal/catalog/dub.go`). Каждый
посчитанный тайтл сразу эмитится событием `catalog:dubbed` (`{id: число}`), поэтому бейджи
появляются по мере готовности. Тайтлы чужого провайдера и ошибшиеся тайтлы в ответ не
попадают — у карточки просто не будет бейджа.

`Refresh` сбрасывает только листинги (главная, поиск, discover) и счётчики озвучки — кнопка
«Обновить». Сведения о провайдере отдаёт только `SettingsService.Provider`.

### `LibraryService` — «Библиотека»

- Прогресс: `MarkEpisode`, `SetPosition`, `Progress`, `WatchedEpisodes`,
  `ResetHistory(titleId)` — удаляет все отметки просмотра и сохранённые позиции сериала.
- Ссылки: `Sources`, `SaveSource` (kind `voice`/`subs`), `DeleteSource`.
- Файлы: `Files`, `FilesForTitle`, `Scan`
  (асинхронно; после успешного скана автоматически запускается синхронизация
  с каталогом — см. «Синхронизация библиотеки с каталогом»), `AttachFile`, `DetachFile`, `DeleteFile(id, deleteFromDisk)`,
  `DeleteGroup(fileIDs)` — удаляет папку тайтла целиком вместе с файлами.
- Папки: `Folders`, `AddFolder` (системный диалог), `RemoveFolder`.

`Files` удаляет записи, чей файл исчез с диска, только если его родительский каталог
существует и не идёт перенос папки загрузок: недоступный внешний диск не стирает ручные
привязки.

`Files` и `FilesForTitle` дополняют файл состоянием просмотра из `episode_progress`:
`watched`, `positionMs`, `progressUpdatedAt`. `Progress` выбирает последнюю точку по
`progress_updated_at`, а не по максимальному номеру серии.

`DeleteGroup` снимает папку сезона (`S01`, `Season 2`, `Сезон 3`) и удаляет каталог
тайтла вместе с содержимым. Отказывает, если файлы карточки лежат в разных папках
(удалять по одному) или если каталог совпадает с папкой наблюдения/загрузок либо
содержит её: корни библиотеки так не удаляются.

### `DownloadService` — «Загрузки»

`ServiceStartup` запускает `Downloads.Start` и `startSubscriptions`; `ServiceShutdown`
останавливает их и обновляет foreground-сервис.

Методы: `Probe`, `Add`, `Jobs`, `Pause`, `Resume`, `PauseAll`, `ResumeAll`, `Cancel`,
`Remove`, `Clear`, `Reveal`, `PickDownloadDir`, `OpenDownloadsFolder`, `MoveDownloadDir`,
`DeleteOldFolder`.

`Add`, `PickDownloadDir` и постановка серий (`queueEpisode` — а значит автозагрузка,
`DownloadEpisodes`) блокируются, пока идёт перенос папки (`movingDir`, ошибка «идёт перенос
папки загрузок, подождите»). После мутаций вызывается `syncForeground` (Android).

### `PlayerService` — «Плеер»

`OpenNative(playlistJSON)` — встроенный плеер на десктопе: находит `libvlc.dll`
(`DORAMAW_VLC`, `bin/vlc` рядом с exe, установленный VLC), создаёт дочернее окно
поверх WebView и запускает выбранную серию. `SetNativeRect(x, y, w, h)` двигает
окно видео по CSS-координатам с поправкой на DPI, `SetNativeFullscreen(on)`
разворачивает главное окно. `NativeCommand(action, value)` выполняет `toggle`,
`play`, `pause`, `seek` (секунды), `next`, `prev`, `rate`, `volume`,
`subtitle_next`, `subtitle_off`, `audio_next`. `NativeState()` отдаёт
`models.NativePlayerState`: позицию, длительность, паузу, скорость, громкость и
дорожки. Фоновый тикер (500 мс) доигрывает отложенную перемотку, повторно применяет
громкость и скорость после создания вывода, раз в 5 секунд сохраняет текущую позицию
и по концу серии включает следующую. Громкость и скорость в состоянии — значения приложения, а не
опрос VLC: так слайдер не откатывается назад, пока аудиовыход догоняет команду. `CloseNative()` сохраняет позиции,
эмитит `player:return` и `library:changed`. На Android эти методы — заглушки:
плеер открывается Activity через `window.wails.openNativePlayer`.
`PlayExternal(fileID)` — системное открытие, `OpenURL(url)` — открыть ссылку.

### `EpisodeService` — «Серии» (`episodes.go`)

- `EpisodeTranslations(titleID, season, episode)` — ровно одна серия (для фильма —
  источники релиза).
- `Overview(titleID, season)` — агрегированная статистика озвучек/субтитров: кэш 1 мин,
  не более 64 записей (при записи удаляются протухшие и самые старые), для фильма — тоже
  кэшируется; для сериала — параллельный обход серий (семафор 4) и повтор запроса.
- `DownloadEpisodes(BatchDownload)` — постановка пачки в фоне: синхронно проверяется
  только запрос (пустой `titleId` → «не указан тайтл», пустой `episodes` → «не выбраны
  серии», повторный запуск для того же тайтла → «серии этого тайтла уже добавляются в
  очередь», защита `batchMu`/`batchActive`), затем цикл уходит в горутину, и вызов
  возвращает пустой `BatchResult`. Горутина учтена в `subWg` и работает от `subCtx`
  с таймаутом 10 минут: `App.Close` её отменяет и дожидается. Итог приходит последним
  событием `episodes:progress` с `final = true`.
- `CheckExisting(titleID, season, episodes)` — какие целевые файлы уже есть
  (`download.TargetPath`).
- Подписки: `Subscription`, `Subscriptions`, `Subscribe`, `Unsubscribe`, `SetEnabled`,
  `CheckNow` (фоновый запуск, возвращает управление сразу).

## Постановка серии в очередь (`queueEpisode`)

0. Идёт перенос папки загрузок (`movingDir`) → «идёт перенос папки загрузок, подождите».
1. `JobForEpisode` — та же серия уже в работе (`queued/probing/downloading/muxing/paused`)
   → `errAlreadyQueued` («уже в очереди»); вызывающие проверяют `errors.Is`.
2. Переводы сортируются по числу источников; выбранный `translationId` — первым.
3. Источники фильтруются `usableSources` (непустой URL); выбранный `sourceId` — первым.
4. Каждый источник проходит `resolveSource` (см. ниже); ошибка/пусто → следующий.
5. Выбранное медиа проверяется `verifyMedia` — 200/206, при `400` повтор
   обычным GET.
6. Только после проверки вызывается `Downloads.Add`.

Если все попытки неудачны — возвращается последняя ошибка, иначе «источники не найдены».

`verifyMedia` дополнительно не даёт поставить в очередь заведомо мёртвую ссылку.

## Прокси (`proxies.go`)

`resolveSource` выбирает маршрут для источника:

- памятка «хост → рабочий прокси» и кулдаун неудачи 2 минуты;
- **VK** — сначала одна прямая попытка (35 с), без веера прокси: VK лимитирует по IP;
- остальные источники — гонка «direct + прокси» с семафором 5 и таймаутом 35 с на
  попытку; каждый результат проверяется `verifyMedia` (CDN вроде voidboost привязывают
  токен к IP);
- первый рабочий маршрут выигрывает, остальные отменяются; прокси запоминается для хоста
  и передаётся в задачу (`Job.Proxy`, в JSON не сериализуется).

Список прокси — `Config().videoProxies`, кэш 30 мин; отказ сервера прокси кэшируется на
2 минуты (`proxiesErrAt`), чтобы каждый `resolveSource` не ходил в сеть заново.

## Автозагрузка серий (`subscriptions.go`)

- Первый проход — через 1 минуту после старта (чтобы UI успел открыться), затем каждые
  30 минут. `CheckNow` запускает проверку в фоне и сразу возвращает `nil`; повторный вызов
  во время проверки возвращает ошибку «проверка подписок уже идёт».
- Одновременно идёт одна проверка (`subMu.TryLock`): фоновый проход и `CheckNow` не
  дублируют друг друга. Цикл и фоновая проверка учитываются в `subWg` (`Add` до `go`),
  `App.Close` их дожидается; контекст проверки — `subCtx`, отмена обрывает опрос.
- По каждой включённой подписке — `pollSubscription` с таймаутом 5 мин:
  - серии с `number > max(lastEpisode, fromEpisode-1)` и `>= fromEpisode` ставятся в
    очередь через `queueEpisode`;
  - `errAlreadyQueued` не ошибка, но двигает `lastEpisode`;
  - результат пишется один раз — внутри `pollSubscription`
    (`SetSubscriptionCheck(titleID, stamp, highest, err)`, с новым `highest`); ошибка
    `episodeRefs` тоже пишется в подписку; `pollSubscriptions` только логирует ошибку;
  - если поставлено хотя бы что-то — эмитится `subscription:queued {titleId, count}`.
- Ошибка проверки пишется в `last_error` подписки.

## Синхронизация библиотеки с каталогом (`library_sync.go`)

После успешного скана `ScanAsync` запускает фоновый проход `runLibrarySync`
(`libSyncMu.TryLock` — проходы не пересекаются, таймаут 15 мин):

1. Непривязанные файлы (`title_id` пуст) группируются по сериалу
   (`groupUnmatched`): файлы в сезонных папках — по папке тайтла
   (`library.TitleFolder`), файлы с разбором имени — по имени из файла
   (разные сериалы в одной папке не слипаются), файлы без имени — по имени
   папки (как у сканера). Файлы, отвязанные пользователем
   (`matched_by = "detached"`), не перебираются.
2. Для каждой группы имя ищется в каталоге нечётким сравнением
   (`library.BestTitle`/`library.Similarity`: Левенштейн по нормализованным
   строкам плюс сортировка слов; порог `library.FuzzyThreshold` = 0.95).
   Кандидаты: сначала локальный снапшот `titles` (`Store.AllTitles`, офлайн),
   затем поиск каталога (`Catalog.Search`, до двух страниц на имя, ранний
   выход при совпадении ≥ порога). Сравниваются `Name` и `OriginalName`
   тайтла со всеми именами группы (из имён файлов и из имени папки).
3. У совпадения проверяются серии: `Catalog.Season(id, 0)` отдаёт все сезоны;
   пары `(сезон, серия)` сверяются с файлами группы — сколько серий есть и
   каких не хватает (список до 12 штук вида `S02E05`). Фильмы не проверяются.
   Ошибку каталога логирует и пропускает — привязка всё равно выполняется.
4. Все файлы группы привязываются `AttachLocalFile(..., "fuzzy")` и эмитится
   `library:changed` по тайтлу. Привязку `fuzzy` сканер не пересматривает —
   она стоит между ручной и автоматической.
5. По итогам прохода при хотя бы одном совпадении эмитится `library:sync`
   с отчётом `models.LibrarySyncResult` (группы, совпадения, по каждому:
   имя, тайтл, постер, оценка, серии, недостающие, привязано).

Сетевой поиск вынесен в интерфейс `catalogFinder` (`Search`/`Season`) — проход
тестируется заглушкой провайдера (`library_sync_test.go`).

## Перенос папки загрузок (`movedir.go`)

`MoveDownloadDir(newDir)`:

1. проверяет путь (не пустой, не текущий), создаёт каталог, ставит CAS-флаг `movingDir`
   (блокируются `Add`, `queueEpisode`, `PickDownloadDir`, смена `downloadDir` в `Save`,
   чистка отсутствующих файлов в `LibraryService.Files`);
2. перенос идёт в фоне, метод сразу возвращает новый путь.

`moveDownloads`:

1. `download:move {phase: preparing}`, `PauseAllAndWait()` — очередь приостановлена до
   конца переноса;
2. собирает пути из `LocalFiles` и `OutputPath` задач под старым каталогом, дедуп;
3. `phase: moving` с `done/total`;
4. переносит дерево `<old>/.tmp` (незавершённые задачи можно продолжить);
5. `os.Rename`, при неудаче — copy + delete (междисковый перенос);
6. обновляет `local_files.path` и `download_jobs.output_path`;
   ошибки переноса и обновления путей пишутся в журнал (`logfile.Errorf`);
7. сохраняет настройки (пути читаются непосредственно перед сохранением), `ApplySettings`,
   затем фоном `CleanupStaleTemp` и
   `NormalizeDownloads`;
8. `phase: done` (с ошибкой, если часть файлов не перенесена) или `phase: error`.

`DeleteOldFolder` удаляет **только пустую** папку и не текущую папку загрузок.

## События

Типизированно зарегистрированы в `main.go` (и попадают в `frontend/bindings/events`):

| Событие             | Payload                    | Источник                     |
| ------------------- | -------------------------- | ---------------------------- |
| `download:progress` | `models.DownloadProgress`  | `download.Manager`           |
| `download:state`    | `models.DownloadState`     | `download.Manager`           |
| `scan:progress`     | `models.ScanProgress`      | `library.Scanner`            |
| `scan:done`         | `models.ScanResult`        | `app.ScanAsync`              |
| `library:changed`   | `models.LibraryChanged`    | загрузчик, нормализация имён |
| `library:sync`      | `models.LibrarySyncResult` | `app.runLibrarySync`         |

Эмитятся, но **не** зарегистрированы типизированно (фронтенд объявляет payload
локально):

| Событие               | Payload                  | Источник                                              |
| --------------------- | ------------------------ | ----------------------------------------------------- |
| `episodes:progress`   | `models.QueueProgress`   | `EpisodeService.DownloadEpisodes`                     |
| `subscription:queued` | `{titleId, count}`       | `pollSubscription`                                    |
| `download:move`       | `models.DirMoveProgress` | `MoveDownloadDir`                                     |
| `player:return`       | `{items:[...]}`          | `PlayerService.CloseNative` / `MainActivity.onResume` |

`episodes:progress` идёт по одному событию на серию (`done`, `episode`, `ok`, `error`), а
последнее событие пачки имеет `final = true` и итоги: `queued` — id поставленных задач,
`failed` — `{episode, error}` серий, которые не встали (в промежуточных событиях эти поля
пусты). Если season-список не загрузился целиком, приходит только финальное событие с
`error` и без `queued`/`failed`.

Если событие начинает потребляться новым кодом, лучше зарегистрировать его в `main.go`,
чтобы появился типизированный биндинг.

## Android-специфика

Платформенные файлы выбираются тегами сборки (`!android` / `android`; серверный режим
`server` считается десктопом).

- `setupPlatform`: `cache/tmp`, `media.SetTempDir`, нормализация путей ffmpeg/ffprobe на
  встроенные `libffmpeg.so`/`libffprobe.so` (`isBundledTool` перепривязывает пустые,
  `ffmpeg`/`ffprobe` и устаревшие пути).
- `openPath`: только http(s) через `Mobile.OpenURL`; локальные файлы/папки открыть нельзя.
- `foreground_android.go`: `syncForeground` сравнивает `Store.UnfinishedJobs()` с
  предыдущим состоянием и запускает/останавливает `StartForegroundService` только при
  смене. Java-сервис — `WailsForegroundService` (`FOREGROUND_SERVICE_TYPE_DATA_SYNC`).
- `folders_android.go`: корень in-app браузера — `/storage/emulated/0`;
  `SettingsService.ListFolders` отдаёт подкаталоги (скрывает `.`-папки) и `Parent`.
- Доступ ко всем файлам запрашивается через `WailsJSBridge.hasAllFilesAccess` /
  `requestAllFilesAccess`; внешний плеер — `openVideoExternal` (FileProvider).
- Нативный плеер — `WailsJSBridge.openNativePlayer(playlistJson)` → `PlayerActivity`
  (LibVLC, карточка-диалог поверх приложения, видео 16:9, свои контролы): плейлист
  `{items:[{id,path,title,titleId,season,episode,positionMs,subtitlePath}],startIndex}`.
  Серии переключаются кнопками и автоматически по `EndReached`; на последней —
  `finish()`. Позиции пишутся в `player_return.json`
  (`{items:[{id,titleId,season,episode,path,positionMs,durationMs,finished}],currentIndex}`,
  атомарно через `.tmp` + rename) один раз на уход из активности; `MainActivity.onResume`
  читает файл, удаляет его и эмитит `player:return`.

## Как добавить сервис или метод

1. Добавить метод в существующий сервис (или новый `NewXService`).
2. Зарегистрировать сервис в `main.go` (`application.NewService`).
3. Перегенерировать биндинги: `wails3 generate bindings -ts -i -clean`.
4. Если метод долгий — вернуть id и слать прогресс событием, а не держать вызов.
5. Обновить `doc/backend.md` и `doc/changelog.md`.
