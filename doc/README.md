# Документация DoramaW

DoramaW — десктопный (и Android) каталог дорам с загрузками: Go 1.26 + Wails v3.1.0,
фронтенд React 18 + TypeScript + Vite. Каталог и источники видео — два провайдера: публичный
API ADrama и сайт serialy-novinki.vip; все пользовательские данные хранятся локально в SQLite.

Это индекс. Читайте документы в указанном порядке: сначала общая картина, затем тот
раздел, который затрагивает задача.

## Карта документов

| Документ                                 | О чём                                                                                                                           | Когда открывать                                               |
| ---------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------- |
| [architecture.md](architecture.md)       | Слои, зависимости, потоки данных, жизненный цикл приложения, платформы                                                          | Первое знакомство; любая задача, меняющая границы слоёв       |
| [backend.md](backend.md)                 | `internal/app`: сервисы Wails, их методы, события, asset handler, автозагрузка серий, перенос папок                             | Правка сервисов, контракта биндингов, событий                 |
| [catalog.md](catalog.md)                 | `internal/catalog`, `internal/adrama`, `internal/serialy`, `internal/resolve`: API ADrama, кэш, прокси, источники, кэш картинок | Работа с каталогом, поиском, метаданными, ссылками на видео   |
| [downloads.md](downloads.md)             | `internal/download`: очередь, движки HTTP/HLS/DASH/ffmpeg, склейка, имена файлов, `.tmp`                                        | Любая задача про скачивание, возобновление, размеры, субтитры |
| [storage.md](storage.md)                 | `internal/store`, `internal/library`, `internal/media`, `internal/logfile`: схема БД, миграции, сканер, ffprobe, логи           | Изменение схемы, библиотеки, настроек, путей данных           |
| [frontend.md](frontend.md)               | `frontend/src`: роутер, страницы, диалоги, контекст, события, темы, платформенные отличия                                       | Правка UI, добавление страницы/диалога, работа с биндингами   |
| [build.md](build.md)                     | Сборка Windows/Android/server, артефакты в `bin/`, версия и релизный чеклист                                                    | Сборка, упаковка, поднятие версии, выпуск                     |
| [troubleshooting.md](troubleshooting.md) | Логи, папку данных, типовые сбои, тесты, live-тесты, MCP для UI                                                                 | Что-то не работает или нужно прогнать проверки                |
| [todo.md](todo.md)                       | Открытые пункты после ревью 0.3.0: что осознанно не сделано и почему                                                            | Выбор следующей задачи; после выполнения пункт удаляется      |

## Как устроен репозиторий

```
main.go                 точка входа: embed frontend/dist, окно, регистрация событий, data dir
internal/app            Wails-сервисы и склейка зависимостей (App), asset handler, Android-специфика
internal/catalog        интерфейс провайдера каталога, кэш ответов, кэш изображений
internal/adrama         клиент публичного API ADrama и provider каталога
internal/serialy        каталог serialy-novinki.vip (DLE): антибот, листинг, поиск, страница сериала, плееры CDNVideoHub/Alloha/Obrut
internal/resolve        интерпретатор серверного /video/pipeline: источники Kodik/Rezka/NextEmbed/VK/CDNVideoHub/Alloha
internal/download       очередь загрузок, движки http/hls/dash/ffmpeg, ремукс в MP4
internal/library        сканер локальных видео и разбор имён файлов
internal/media          обёртки ffmpeg/ffprobe, миниатюры, поиск бинарников
internal/store          SQLite (modernc на десктопе, mattn/go-sqlite3 на Android), миграции PRAGMA user_version
internal/models         структуры JSON-контракта (camelCase)
internal/logfile        файловый журнал и перехват паник
internal/instance       единственный запущенный экземпляр (mutex/flock)
frontend/src            React-интерфейс
frontend/bindings       сгенерированные TypeScript-биндинги (не править руками)
build/                  шаблоны Wails: windows, android, иконки, config.yml
scripts/                build-android.ps1, fetch-ffmpeg-android.ps1, make-icons.ps1
doc/                    эта документация + changelog.md
```

## Главные инварианты

- JSON-контракт — camelCase; даты — `2006-01-02T15:04:05.000`; пути в контракте через `/`.
- cgo запрещён, кроме Android-драйвера SQLite и Android-сборки; новые зависимости — только при необходимости.
- `log.Fatal` — только в `main`; остальные логи — через `internal/logfile`.
- Долгие операции не держат контекст вызова из фронтенда: метод возвращает id/стартует
  работу, прогресс приходит событиями.
- Все артефакты сборки — только в `bin/`.
- Версия и `doc/changelog.md` обновляются в той же правке, что и изменение; задача не
  считается выполненной без собранного `bin/doramaw.exe`.
