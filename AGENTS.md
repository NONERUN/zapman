# Инструкции для агентов

**Zapret Manager** (`zapman`) запускает [zapret](https://github.com/bol-van/zapret) (`winws.exe`) и [zapret2](https://github.com/bol-van/zapret2) (`winws2.exe`) из `bin/`. Программа на Go: GUI и трей на Wails v3 в одном `zapman.exe`. PowerShell-версия (GUI, CLI, служба, трей) — только в истории git, последний её релиз — тег `v0.1.1`. Workflow Release собирает `zapman.exe` с версией из git-тега ([`docs/dev.md`](docs/dev.md#релиз)).

Какие поля JSON дают какие флаги — [`docs/dev.md`](docs/dev.md). [`CHANGELOG.md`](CHANGELOG.md) — дельты, не описание «как сейчас». Документация — на русском.

## Раскладка

| Путь | Роль |
|---|---|
| `internal/spec/` | Каталог стратегий: загрузка, проверка, сборка argv winws / winws2 (`Build`). Golden-файлы — `testdata/golden/` в корне репозитория (редкие случаи — `internal/spec/testdata/edge.*`) |
| `internal/config/` | `user/config.json`: загрузка с дефолтами, проверка полей, атомарная запись |
| `internal/engine/` | Папки, сверка `bin/` с `versions.json`, командная строка движка, запуск на переднем плане |
| `internal/service/` | Служба `zapret`: установка, удаление, старт, стоп, статус и «устарела ли»; SCM и реестр — за интерфейсом `Host`, в тестах подделка |
| `cmd/zapman/` | GUI на Wails: окна, трей, страницы `frontend/` — [`docs/dev.md`](docs/dev.md#gui-wails) |
| `internal/gui/` | Логика окон GUI без Wails; `backend/` — интерфейс бэкенда и фейк, `i18n/` — строки |
| `internal/app/` | Настоящий бэкенд GUI поверх `config`, `engine`, `service`; задача трея `zapman-tray`; `Tools` — сеть, hosts, загрузки, диагностика и тесты из `internal/tools` (`NewTools`, подключён в `cmd/zapman`) |
| `internal/update/` | Обновление в той же папке: `manifest-<тег>.json`, очистка старых файлов при старте (`Clean`), установка из другой папки (`Install`, `zapman.exe -install-to`) |
| `internal/webview2/` | `ClearEnv`: при старте удаляет переменные среды `WEBVIEW2_*` (их может задать пользователь без прав администратора) |
| `internal/tools/` | `command` (запуск программ без окна), `netreset`, `web` (последний релиз GitHub, IPSet, hosts), `diag`, `stratest` (тесты стратегий) |
| `strategies/` | Сток-каталог: `catalog.json`, `lists.json`, `targets.json`, `actions.json`; `flowseal-z1/` — стратегии Flowseal для zapret1 (winws, диалект `desync`); `flowseal-z2/` — стратегии Flowseal для zapret2 (winws2, диалект `lua`); `games/` — игровые модули; `fakes/` — fake и паттерны `.bin`; `lua/` — свои Lua-файлы для winws2, каждый с pin в `catalog.json` `lua`; `schema/` — JSON Schema (генерируется) |
| `lists/` | Сток-списки (`list-*.txt`, `ipset-*.txt`, `*.default.txt`) |
| `bin/` | Только файлы движков: `winws.exe`, `winws2.exe`, `cygwin1.dll`, WinDivert, `lua/`. Теги и SHA256 — [`bin/versions.json`](bin/versions.json) |
| `.service/` | Данные для «Сверить hosts» (`hosts`) и «Скачать ipset» (`ipset-service.txt`). Программа берёт их с GitHub из ветки `main`, и старые релизы тоже: пути не менять |
| `assets/` | Иконки (синяя `app.ico`; серая `app-idle.ico`, жёлтая `app-warn.ico`, красная `app-error.ico`) и их лицензия |
| `docs/` | Документация: `usage.md`, `troubleshooting.md`, `ui/` — для пользователя (в архиве релиза), `dev.md` и `flowseal/` (разборы изменений Flowseal) — для разработчика (не в архиве) |
| `dev/` | Инструменты разработки (ниже) |
| `tools/` | Отдельный модуль Go с инструментами: `golangci-lint`, `govulncheck`, `go-winres` |
| `user/` | Данные пользователя (gitignore) |

## Не делать

- Не читать `lists/*-user.txt`, старый `lists/ipset-all.txt` и корневой `config.json`. Свои списки и настройки — только `user/`.
- Не держать второй JSON игры «для winws2»: у игры один JSON и два argv из `internal/spec`. Стратегия привязана к движку полем `dialect` (`desync` — winws, `lua` — winws2); стратегию для winws2 пишут сразу на `lua`, а не переводят из z1.
- Не разбирать строку флагов вне `internal/spec`.
- Не добавлять чтение второго файла «если первого нет», тихий fallback на другой `engine`, предупреждение об устаревании, которое оставляет оба поведения.
- Не писать атаки вне списка в [`docs/dev.md`](docs/dev.md).
- Не ставить относительные ссылки на `docs/dev.md` и `AGENTS.md` в файлах архива релиза (`README.md`, `docs/usage.md`, `docs/troubleshooting.md`, `docs/ui/`, `CHANGELOG.md`): этих файлов в архиве нет. Только полный адрес GitHub (`blob/main`; в `CHANGELOG.md` для удалённых файлов — `blob/<тег>`).
- Не делать `git push`: пушит человек.

Новые стратегии не выдумывать. Смысл атак брать из [Flowseal/zapret-discord-youtube](https://github.com/Flowseal/zapret-discord-youtube). Свой набор файлов — только после явного решения в чате или issue.

Смена имени стратегии — строка в CHANGELOG Changed (`старое` → `новое`). Удаление стратегии без преемника — Breaking. Документацию (`README.md`, этот файл, `docs/`, `lists/`, JSON стратегий) править в том же изменении, что и код.

`bin/` всегда содержит и `winws.exe`, и `winws2.exe`. Нет exe выбранного `engine` — ошибка, не переход на другой exe.

Комментарии в коде — [ASD-STE100](https://www.asd-ste100.org/) Simplified Technical English.

## Проверки

Перед каждым коммитом все четыре без ошибок:

```text
go tool -modfile=tools/go.mod golangci-lint run ./...
go tool -modfile=tools/go.mod govulncheck ./...
go vet ./...
go test ./...
```

В PowerShell флаг брать в кавычки: `'-modfile=tools/go.mod'`.

Линтеры — отдельный модуль [`tools/go.mod`](tools/go.mod), их зависимости не смешиваются с зависимостями программы. Версия Go — `toolchain` в `go.mod`; govulncheck нашёл уязвимость в стандартной библиотеке — поднять `toolchain` в `go.mod` и `tools/go.mod`. golangci-lint (настройки — [`.golangci.yml`](.golangci.yml)) проверяет и gofmt / goimports. `//nolint` — только с именем линтера и причиной: `//nolint:gosec // причина`.

То же делает workflow [Go](.github/workflows/go.yml). Тесты не ходят в сеть.

После любой правки каталога (`strategies/`, типы в `internal/spec`):

```text
go generate ./internal/spec
```

Он пишет `strategies/schema/` и список `files` (SHA256) в `catalog.json`; без него тест падает.

Argv стратегии или игры поменялся — поднять `rev` (Flowseal) или `version` (свои стратегии, игры). Первая строка golden-файла (`# version: …`) — страж: argv другой, а версия та же — `TestGolden` падает с `argv changed: bump rev/version`. Порядок: поднять версию → обновить golden → проверить diff:

```text
go test ./internal/spec -run "Golden|Edge" -update
```

`TestGolden` ещё проверяет правила argv (нет `--dpi-desync` на winws2 и `--lua-desync` на winws, `--blob=name:value` и т.д.); `TestGames` — свойства профилей Sky / Photon. `-update` их не обходит.

## Инструменты (`dev/`)

| Команда | Роль |
|---|---|
| `go run ./dev/update-zapret` | Официальные zip zapret / zapret2 → `bin/` + `bin/versions.json`; сверка с `sha256sum.txt` релиза. `-dry-run`, `-zapret-tag`, `-zapret2-tag`, `-force`. Останавливает службу `zapret`, winws и WinDivert |
| `go run ./dev/import-flowseal` | `general*.bat` из git-ref upstream → `strategies/<origin>/*.json` (`-write`); `-origin flowseal-z1` (по умолчанию, `winws.exe`, `upstream/zapret1`) или `flowseal-z2` (`winws2.exe`, тег `2.0.0-rc2`) |
| `go run ./dev/upstream-versions` | Сверка `upstream`-тегов стратегий Flowseal с upstream, обоих происхождений или одного (`-origin`, `-write`) |
| `go run ./dev/dist` | Папка релизного архива из закоммиченного HEAD → `.local/dist/` (`-zip`, `-tag`, `-ref`); список файлов — как в `release.yml`; `-install <папка>` обновляет рабочую папку до сборки через `<папка>\.update` (UAC) |
| `go run ./dev/manifest` | `manifest-<тег>.json` папки релиза (`-dir`, `-version`); вызывается из `release.yml` |
| `dev/schemagen`, `dev/catalogfiles` | Вызываются из `go generate ./internal/spec` |
| `dev/iconvariants` | Серая, жёлтая и красная иконки (`assets/app-idle.ico`, `app-warn.ico`, `app-error.ico`) из `assets/app.ico`; вызывается из `go generate ./assets` после правки `app.ico` |
| `dev/commitmsg` | Хук commit-msg (ниже) |

Флаги и коды выхода — [`docs/dev.md`](docs/dev.md) и комментарий в начале `main.go`.

## Коммиты

- Ветки: каждая задача — в своей ветке от `dev`. Готовую ветку мержат в `dev` локально (человек или агент, `git merge --no-ff`), без PR. В `dev` проверяют сразу несколько задач; проверенный `dev` идёт в `main` через PR, который делает человек. В `dev` и `main` напрямую не коммитить.
- Тема — по-английски, в повелительном наклонении, как в `git log` (`Add …`, `Port …`, `Fix …`). Мелкие коммиты.
- Хук: `git config core.hooksPath .githooks`. [`.githooks/commit-msg`](.githooks/commit-msg) запускает `go run ./dev/commitmsg`: `Co-authored-by: Cursor <cursoragent@cursor.com>` → `Assisted-by: Cursor <cursoragent@cursor.com>`.
- Хуки не пропускать (`--no-verify`).
