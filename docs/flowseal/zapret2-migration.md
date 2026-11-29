# Flowseal: переход на zapret2 (PR #18202)

PR [#18202 «Переход на zapret2»](https://github.com/Flowseal/zapret-discord-youtube/pull/18202). Автор — SnAnVl, помогал kinlay0 (`service.bat`, тест-скрипт, `blobs.lua`). Flowseal одобрил («LGTM») и слил 2026-11-26 коммитом [`cdaf1b6`](https://github.com/Flowseal/zapret-discord-youtube/commit/cdaf1b6a81da1c424eea744995281e4636ee3b9a). Следом он добавил ещё 4 коммита (см. [«Доработки Flowseal»](#доработки-flowseal-после-слияния)). Состояние до перехода — ветка upstream `zapret1`.

Источники: описание PR, комментарии обсуждения и ревью, коммиты PR (`git fetch upstream pull/18202/head`) и [руководство zapret2](https://github.com/bol-van/zapret2/blob/master/docs/manual.md).

Отметки в тексте:

- **принято** — есть в слитом коде;
- **не принято** — в слитом коде этого нет;
- **открыто** — обсуждали, но не решили.

Ссылки вида `#issuecomment-…` и `#discussion_r…` ведут на комментарий в PR. Числа «у нас» взяты из golden-файлов `testdata/golden/winws2/`.

## Коротко

- `winws.exe` заменён на `winws2.exe`, а `WinDivert.dll` — на сборку из zapret2. Lua-файлы лежат в своей папке `lua/`, их грузит `--lua-init`.
- Все `general*.bat` переписаны на `--lua-desync`. Автор пишет, что переводила нейросеть и ошибки возможны. Порядок аргументов внутри `--lua-desync`: blob и моды, аргументы функции, fooling, repeats, payload.
- Fake грузятся одним файлом `lua/blobs.lua` (имя → файл), а не десятками `--blob=` в командной строке.
- `altorder` в zapret2 нет ([bol-van/zapret2#203](https://github.com/bol-van/zapret2/discussions/203)), поэтому `nofake1`/`nofake2` выкинуты.
- Списки исключений собраны в шаблоны `--template` / `--import`, пути — относительно `--chdir`.
- Upstream выпускает zapret2 v1.0.7, у нас — v1.0.8.

## Замечания по темам

### Командная строка и её длина

| Замечание | Кто | Итог |
|---|---|---|
| Абсолютные пути к fake упираются в лимит длины командной строки; `blobs.lua` её сокращает | kinlay0, [#issuecomment-6268513407](https://github.com/Flowseal/zapret-discord-youtube/pull/18202#issuecomment-6268513407) | **принято** ([`fd22f2c`](https://github.com/Flowseal/zapret-discord-youtube/pull/18202/commits/fd22f2c576fe330aaaac9443d51da14a847a9158)) |
| Почему не относительные пути? | FunsyMe, [#issuecomment-6268561467](https://github.com/Flowseal/zapret-discord-youtube/pull/18202#issuecomment-6268561467); ответ kinlay0: можно и так, `blobs.lua` короче и аккуратнее, [#issuecomment-6268679911](https://github.com/Flowseal/zapret-discord-youtube/pull/18202#issuecomment-6268679911) | **принято** оба варианта: `blobs.lua` и `--chdir` с относительными путями ([`ffce917`](https://github.com/Flowseal/zapret-discord-youtube/commit/ffce9179b2b1f2aeb961f4d17274ada3b6d6bea5)) |
| Автозагрузка всех `.bin` в `blobs.lua` | FunsyMe, [#issuecomment-6263037058](https://github.com/Flowseal/zapret-discord-youtube/pull/18202#issuecomment-6263037058) | **не принято**: `blobs.lua` — явная таблица; новый fake надо вписать руками (FunsyMe, [#issuecomment-6268733366](https://github.com/Flowseal/zapret-discord-youtube/pull/18202#issuecomment-6268733366); SnAnVl: не проблема, [#issuecomment-6268841105](https://github.com/Flowseal/zapret-discord-youtube/pull/18202#issuecomment-6268841105)) |
| Не грузить все blob подряд: двойной и тройной фейкинг может только ухудшить обход | TheFirstNoob, [#issuecomment-6344803198](https://github.com/Flowseal/zapret-discord-youtube/pull/18202#issuecomment-6344803198) | **принято** по сути: грузятся только перечисленные blob; если файла нет, `blobs.lua` падает с ошибкой |
| `winws2.exe @"preset.conf"` (аргументы из файла) снимает лимит длины | TheFirstNoob, [#issuecomment-6345235427](https://github.com/Flowseal/zapret-discord-youtube/pull/18202#issuecomment-6345235427) | **не принято**: аргументы остались в `.bat` |

`blobs.lua` ищет файл в `""`, `bin/`, `EXEDIR`, `EXEDIR/bin`. В нём есть и старые имена (`tls_onetrust` = `max_ru`), чтобы старые профили не ломались.

### Аргументы по умолчанию

| Замечание | Кто | Итог |
|---|---|---|
| `--wf-tcp-empty=0 --ctrack-disable=0` — значения по умолчанию, писать их не нужно | Flowseal, [#discussion_r4378764997](https://github.com/Flowseal/zapret-discord-youtube/pull/18202#discussion_r4378764997) | **принято** ([`0ec6416`](https://github.com/Flowseal/zapret-discord-youtube/pull/18202/commits/0ec6416c46e995a3832bf36bbbb9492c47cd8312)) |

Руководство zapret2 добавляет: с `--wf-tcp-empty=0` ломается счётчик `n` (cutoff `-nN`), а значения по умолчанию nfqws2 совпадают с nfqws1 с `--dpi-desync-any-protocol`. Поэтому `--payload` по умолчанию — `all`. У Lua-функций свой фильтр: без `payload=` они работают только на известных payload (`known`, `payload_check` в `zapret-lib.lua`).

### Fooling и fake

| Замечание | Кто | Итог |
|---|---|---|
| `tcp_ts_up` у fake с `tcp_seq`/`tcp_ack` (бывший badseq). Linux отбрасывает пакет с верным seq и неверным ack, только если опция timestamp стоит первой; nfqws1 всегда ставил её первой, nfqws2 — нет | SnAnVl, [`1bccbb0`](https://github.com/Flowseal/zapret-discord-youtube/pull/18202/commits/1bccbb0ab5cc57273cb61b935d06e0f0a9e4332d) «fix badseq fooling»; объяснение — руководство zapret2 (`tcp_ts_up`) | **принято**: ALT4, ALT8, SIMPLE FAKE ALT, FAKE TLS AUTO ALT |
| Fake `tls_onetrust` (`max_ru`, 664 байта) заменён на `tls_sferum` (661 байт), seqovl 664 → 661. `seqovl` должен быть равен размеру шаблона | SnAnVl, [`7c6fe8a`](https://github.com/Flowseal/zapret-discord-youtube/pull/18202/commits/7c6fe8afc6e3d60c08524c39ebada97b0f3727d0), вслед за Flowseal [`93ebbbf`](https://github.com/Flowseal/zapret-discord-youtube/commit/93ebbbfd305b8f16469e923cba5b60410028c28b) | **принято**: ALT11, ALT12, EXP. В ветке `zapret1` у ALT11 до сих пор `seqovl=664` при шаблоне sferum (661) |
| Моды `tls_mod=rnd,sni=…` у fake в блоках `unknown`, по мотивам PR [#15640](https://github.com/Flowseal/zapret-discord-youtube/pull/15640) | SnAnVl, [`34cdf09`](https://github.com/Flowseal/zapret-discord-youtube/pull/18202/commits/34cdf098146c0fbfe55dfad3bcc5f4d27bedf604) | **принято**: ALT3, FAKE TLS AUTO* |
| `--dpi-desync-fake-tls=!` (встроенный hello nfqws1) → стандартный blob `fake_default_tls` (Firefox, SNI `www.microsoft.com`) | описание PR, слитые `.bat` | **принято**: FAKE TLS AUTO* |
| В `multidisorder` FAKE TLS AUTO fooling нет: в zapret1 fooling шёл только на fake, а не на настоящие сегменты | слитые `.bat` | **принято** |
| Lua даст много новых методов | V3nilla, [#issuecomment-6304461124](https://github.com/Flowseal/zapret-discord-youtube/pull/18202#issuecomment-6304461124) | идея; в PR методы те же, что в zapret1 |

### Порядок атак: altorder и hostfakesplit

| Замечание | Кто | Итог |
|---|---|---|
| Что делать с `hostfakesplit`/`altorder` и с подстановкой аргументов в службу? | SnAnVl, [#issuecomment-6385667486](https://github.com/Flowseal/zapret-discord-youtube/pull/18202#issuecomment-6385667486) | см. ниже |
| Убрать `altorder` и оставить комментарий в коде; службу Flowseal посмотрит после слияния | Flowseal, [#issuecomment-6394337883](https://github.com/Flowseal/zapret-discord-youtube/pull/18202#issuecomment-6394337883) | **принято**: `nofake1`/`nofake2` выкинуты; служба — [`ffce917`](https://github.com/Flowseal/zapret-discord-youtube/commit/ffce9179b2b1f2aeb961f4d17274ada3b6d6bea5) |
| Такой переход — не PR, а новый проект | MaccKOT, [#issuecomment-6386335336](https://github.com/Flowseal/zapret-discord-youtube/pull/18202#issuecomment-6386335336) | **не принято**: слито в тот же репозиторий |

### Профили и payload

- Domain TLS и IP TLS: `--payload=tls_client_hello,http_req` без `--filter-l7`, то есть HTTP на порту 80 тоже обрабатывается. **Принято**.
- Game Filter TCP: `--payload=all`, у `multisplit` / `fakedsplit` — `payload=all`. Без этого Lua-функция берёт `known` и неизвестный трафик игры не режет. По [bol-van/zapret2#233](https://github.com/bol-van/zapret2/discussions/233#discussioncomment-17204021). **Принято**.
- Game Filter TCP у ALT, ALT2, ALT3, ALT8, FAKE TLS AUTO*: три блока — `--payload=tls_client_hello`, `--payload=http_req`, `--payload=unknown`. В каждом свои fake и split. **Принято**.
- Game Filter UDP: `fake:blob=ACTIVE_GAME:repeats=12:payload=all`. **Принято**.
- cutoff `--out-range=<n4` → `-n4`: `<` в cmd — перенаправление ввода, и `.bat` падал (SnAnVl, [`513e20b`](https://github.com/Flowseal/zapret-discord-youtube/pull/18202/commits/513e20b475de78b9a718a920e80b4f169075e36e)). **Принято**.

### Служба и тесты

| Замечание | Кто | Итог |
|---|---|---|
| Заголовок в `service.bat` — ZAPRET2 | Tiluma23, [#discussion_r4364264443](https://github.com/Flowseal/zapret-discord-youtube/pull/18202#discussion_r4364264443) | мелочь |
| Останавливать и старый `winws.exe`: в тестах и в службе | Flowseal, [#discussion_r4378776059](https://github.com/Flowseal/zapret-discord-youtube/pull/18202#discussion_r4378776059) | **принято** ([`f2e332b`](https://github.com/Flowseal/zapret-discord-youtube/pull/18202/commits/f2e332b94d0f7892088d2d5174affb220397e410)): `taskkill /IM winws.exe /IM winws2.exe` |
| Пришлось глушить ошибку в `service.bat`, иначе он пишет «winws не найден», когда работает winws2 | kinlay0, [#discussion_r4380031788](https://github.com/Flowseal/zapret-discord-youtube/pull/18202#discussion_r4380031788) | **принято** |
| Тест-скрипт не мог прочитать аргументы winws2, чтобы вернуть их после тестов: в командной строке переводы строк от пустых строк после `^` | SnAnVl, [#issuecomment-6836359632](https://github.com/Flowseal/zapret-discord-youtube/pull/18202#issuecomment-6836359632) | **принято** ([`8511a71`](https://github.com/Flowseal/zapret-discord-youtube/pull/18202/commits/8511a718126d93c9fd1ff6bec3a560a7cb4e6867): regex с `(?s)`) |
| Диагностика VPN: добавлен `HappService` | kinlay0, [`c31de03`](https://github.com/Flowseal/zapret-discord-youtube/pull/18202/commits/c31de03c5dba19f2fde391a10b3058f783a7ee48) | **принято** |

### Версии zapret2 и WinDivert

- SnAnVl пересказал изменения zapret2 v1.0.5.2 → v1.0.6 → v1.0.7 ([#issuecomment-6708728149](https://github.com/Flowseal/zapret-discord-youtube/pull/18202#issuecomment-6708728149)). Важное для нас из v1.0.7:
  - локальные исключения в hostlist через `!`;
  - один и тот же файл списка дважды в одном профиле — теперь ошибка;
  - `--wf-priority`;
  - фильтр WinDivert — до 16K.
- Вышла v1.0.8 (uu7710, [#issuecomment-7196332305](https://github.com/Flowseal/zapret-discord-youtube/pull/18202#issuecomment-7196332305)). Flowseal: «обновлю бинарник перед релизом» ([#issuecomment-7197333721](https://github.com/Flowseal/zapret-discord-youtube/pull/18202#issuecomment-7197333721)). **Открыто**: upstream пока на v1.0.7.
- `WinDivert.dll` — из zapret2 (WinDivert 2.2.2-A с `peflags --dynamicbase=true`, строка 485 `build.yml` zapret2). Драйвер `.sys` тот же. **Принято**.

Остальные комментарии (Kail-225, V3nilla, remba321, uu7710, kinlay0) — шутки и «когда релиз».

## Доработки Flowseal после слияния

- [`f26287e`](https://github.com/Flowseal/zapret-discord-youtube/commit/f26287e665208195f524967aaf8653e27c3fe741): `*.lua text eol=crlf` в `.gitattributes`, папка `lua/` в архиве релиза.
- [`6bbd67e`](https://github.com/Flowseal/zapret-discord-youtube/commit/6bbd67ed16af32ec40843dbaa5bd415403f0236f): короткие имена профилей (`Domain Quic`, `IP TLS`, `GameFilter TCP` и т. д.).
- [`2e9cbf4`](https://github.com/Flowseal/zapret-discord-youtube/commit/2e9cbf45a5bab116b027b57414e7961273c85083): шаблоны `--template=i` (ipset-exclude) и `--template=h` (hostlist-exclude + `--import=i`); профили берут их через `--import=h` или `--import=i`. По руководству простые параметры шаблона перезаписываются, списочные — добавляются.
- [`ffce917`](https://github.com/Flowseal/zapret-discord-youtube/commit/ffce9179b2b1f2aeb961f4d17274ada3b6d6bea5): `service.bat` собирает аргументы для `--chdir` без пути (то есть `EXEDIR` = `bin`). Он заменяет `%BIN%` → `.\`, `%LISTS%` → `..\lists\`, `%LUA%` → `..\lua\`, раскрывает переменные Game Filter и экранирует кавычки. Если команду winws2 прочитать не удалось — ошибка. Дальше `sc create … binPath= "\"!BIN_PATH!winws2.exe\" !ARGS!"`.

## zapret1 → zapret2

Как PR переводит флаги nfqws1/winws в nfqws2/winws2. Наш `internal/spec` строит argv winws2 из тех же полей JSON; если перевод у нас другой, это сказано в последнем столбце.

| zapret1 (`winws`) | zapret2 (`winws2`) в PR | У нас |
|---|---|---|
| `--wf-tcp=` / `--wf-udp=` | `--wf-tcp-out=` / `--wf-udp-out=` | так же |
| `--wf-tcp-empty=0`, `--ctrack-disable=0` | не пишутся (по умолчанию) | не пишутся |
| `--dpi-desync=fake,multisplit` | два атома: `--lua-desync=fake:… --lua-desync=multisplit:…` | так же |
| `--dpi-desync-fake-tls="%BIN%x.bin"` | `blobs.lua` (имя → файл), `fake:blob=tls_x` | `--blob=<файл>:@"<абсолютный путь>"` в argv |
| `--dpi-desync-fake-tls=!` | `blob=fake_default_tls` | файл `tls_clienthello_www_google_com`; в `flowseal-z2` — как в PR |
| `--dpi-desync-fake-tls-mod=rnd,dupsid,sni=…` | `:tls_mod=rnd,dupsid,sni=…` | так же |
| `--dpi-desync-repeats=N` | `:repeats=N` | так же |
| `--dpi-desync-fooling=ts` | `:tcp_ts=-600000` | так же |
| `--dpi-desync-fooling=badseq` | `:tcp_seq=-10000:tcp_ack=-66000:tcp_ts_up` | без `tcp_ts_up`; в `flowseal-z2` — как в PR |
| fooling у `multidisorder` | только у fake | и у `multidisorder` (FAKE TLS AUTO); в `flowseal-z2` — как в PR |
| `--dpi-desync-split-pos=` | `:pos=` | так же |
| `--dpi-desync-split-seqovl=N` + `-pattern=` | `:seqovl=N:seqovl_pattern=<blob>`, N = размер blob | 664 при sferum (661) в ALT11, ALT12, EXP; в `flowseal-z2` — как в PR |
| `--dpi-desync-fakedsplit-pattern=0x00` | `fakedsplit:pattern=0x00` | так же |
| `--dpi-desync-cutoff=n4` | `--out-range=-n4` | так же (`-nN`, см. [`dev.md`](../dev.md#почему-cutoff-на-winws2--nn)) |
| `--ip-id=zero` | `:ip_id=zero` | так же |
| `--dpi-desync-any-protocol=1` | `--payload=all` и `payload=all` у split / fake | так же (было: у split / fakedsplit нет `payload=all`, у UDP fake — список payload вместо `all`) |
| `--dpi-desync-fake-unknown-udp=` | `fake:blob=ACTIVE_GAME:payload=all` | `fake:payload=all:blob=ACTIVE_GAME_UDP`, если других UDP-слотов fake нет |
| без `--filter-l7` на портах 80, 443 | `--payload=tls_client_hello,http_req` | так же (было `--filter-l7=tls` и только `tls_client_hello` в general, ALT2, ALT5, ALT6, ALT7, ALT9) |
| `--dpi-desync-hostfakesplit-mod=altorder=N` (`nofake1`/`nofake2`) | нет аналога, выкинуто | этих стратегий у нас нет |
| повтор `--hostlist-exclude`/`--ipset-exclude` в каждом профиле | `--template` + `--import` | повтор в каждом профиле |
| `%BIN%`, `%LISTS%` (абсолютные) | `--chdir` и относительные пути (служба) | `--chdir="<bin>"` и абсолютные пути |
| — | `--lua-init=@lua\…` (`blobs.lua`, `zapret-lib.lua`, `zapret-antidpi.lua`) | `--lua-init=@"<bin>\lua\…"` (только стоковые lua) |
| `WinDivert.dll` zapret1 | `WinDivert.dll` zapret2 (dynamicbase) | DLL от zapret1 (SHA256 `C1E060EE…`; у zapret2 — `16ABD6A0…`) |

## Что это значит для zapman

Мы сравнили слитые `.bat` с нашим argv winws2 (golden `testdata/golden/winws2/`). Все 22 стратегии совпадают по смыслу, кроме пунктов ниже. Перенесённые пункты помечены **Перенесено**.

### Расхождения argv

1. **HTTP не режется на порту 80.** В general, ALT2, ALT5, ALT6, ALT7, ALT9 у нас `--filter-l7=tls` и `--payload=tls_client_hello`; у upstream — `tls_client_hello,http_req`. Причина — строка таблицы `derive.go` («порт 80 без `fake.http` → `tls`», [«Две добавки для winws2»](../dev.md#две-добавки-для-winws2)). Golden показывает тот же `--filter-l7=tls` и в argv winws, хотя `.bat` zapret1 фильтра не имел и его `multisplit` резал и HTTP. Так что HTTP теряется на обоих движках. **Перенесено**: цели `web-general` и `web-ipset` — без `--filter-l7`, на winws2 `--payload=tls_client_hello,http_req`.
2. **Game Filter: нет `payload=all` у split.** У нас `--payload=all` на профиле, но у `multisplit`/`fakedsplit` нет `payload=all`, а Lua по умолчанию берёт `known`. Значит, неизвестный TCP игры не режется. UDP fake у нас — на списке payload (`~empty,quic_initial,…`), у upstream — на `all`. **Перенесено**: в группе `all` каждая Lua-атака, кроме `syndata`, получает `payload=all`; UDP fake из одного слота `unknownUdp` — тоже `all`.
3. **Game Filter TCP: нет отдельных блоков TLS / HTTP / unknown** в ALT, ALT2, ALT3, ALT8, FAKE TLS AUTO*. У нас fake с фильтрами payload по слотам и один общий split. В `flowseal-z2` — как в upstream.
4. **`seqovl=664` при шаблоне sferum (661)** в ALT11, ALT12, EXP. Это унаследовано от ветки `zapret1`; в PR исправлено. В `flowseal-z2` — как в upstream.
5. **Нет `tcp_ts_up`** у badseq-fake в ALT4, ALT8, SIMPLE FAKE ALT, FAKE TLS AUTO ALT. В `flowseal-z2` — как в upstream.
6. **FAKE TLS AUTO\*: fooling у `multidisorder`** (`tcp_seq=-10000:tcp_ack=-66000`). У upstream fooling только у fake. У нас его получают настоящие сегменты, и сервер может их отбросить. В `flowseal-z2` — как в upstream.
7. **`!` → hello Google, а не `fake_default_tls`.** Upstream берёт стандартный blob zapret2 — тот же Firefox-hello с SNI `www.microsoft.com`, что был встроен в winws. Наш перевод даёт fake с другим отпечатком. В `flowseal-z2` — как в upstream.
8. **Версии.** У нас zapret2 v1.0.8 (lua и `winws2.exe`), у upstream — v1.0.7. `WinDivert.dll` у нас от zapret1.

### Рекомендации

**JSON стратегий** (`strategies/flowseal-z1/*.json`, каждая правка — `rev` + 1 и новые golden):

- Вернуть HTTP на порт 80 для general, ALT2, ALT5, ALT6, ALT7, ALT9: на winws2 `--payload=tls_client_hello,http_req` (или `--filter-l7=tls,http`), на winws — без `--filter-l7`, как в `.bat`. **Перенесено**.
- ALT11, ALT12, EXP: `seqovl` 661 для шаблона sferum. В `flowseal-z2` — как в upstream.
- Game Filter у ALT, ALT2, ALT3, ALT8, FAKE TLS AUTO*: перейти на три блока payload, как в upstream, или хотя бы добавить `payload=all` атому split. `payload=all` у split **перенесено**; три блока — нет. В `flowseal-z2` — как в upstream.

**Генератор `internal/spec`:**

- `fooling: badseq` на winws2 → добавлять `tcp_ts_up` (поведение nfqws1, см. руководство zapret2). В `flowseal-z2` — как в upstream: `tcp_ts_up` записан в JSON.
- Fooling только на атомах fake, не на `multidisorder`/`multisplit`/`fakedsplit`, если в `.bat` fooling был общим. Так делал winws. В `flowseal-z2` — как в upstream.
- `anyProtocol` → `payload=all` и у split-атома, и у UDP fake (`unknownUdp`), а не список payload. **Перенесено**.
- Проверка при сборке: `seqovl` ≤ размера `seqovl_pattern` (лучше — равен), ошибка с именем стратегии. Размеры: sferum 661, max_ru 664, 4pda 284, google 681.

**Fake:** на winws2 переводить `!` в стандартный blob `fake_default_tls` (без `--blob=`, он есть в winws2) вместо файла Google. Добавить новые fake upstream `2f2d3c1`: `quic_initial_www_google_com_2/3`, `tls_clienthello_www_google_com_2/3`. В `flowseal-z2` — как в upstream: `builtin:fake_default_tls`; 4 новых fake лежат в `strategies/fakes/`.

**Списки и длина командной строки:** сейчас пути абсолютные, лимит ImagePath — 32766 символов. Запас есть, но с играми и длинными путями он тает. Варианты по возрастанию риска:

- относительные пути после `--chdir` (как `ffce917`);
- `--template`/`--import` для исключений;
- `@файл` с аргументами (TheFirstNoob).

`blobs.lua` нам не подходит: импорт `-origin flowseal-z2` читает его и пишет в JSON явные blob, а в argv идут `--blob=` с абсолютными путями. Свой Lua-файл upstream (`quic-upgrade.lua`) лежит в `strategies/lua/` с pin в `catalog.json`. Учесть правило v1.0.7: один файл списка дважды в профиле — ошибка; `user:` и стоковый список не должны указывать на один путь.

**Движки (`bin/`):** взять `WinDivert.dll` из zapret2 (dynamicbase) и обновить `bin/versions.json`. `.sys` не меняется.

**Служба (`internal/service`):** останавливать и `winws.exe`, и `winws2.exe` — у нас уже так: служба, GUI и диагностика смотрят оба процесса (`engineExes` в `host_windows.go`, `ProcessRunning("winws.exe", "winws2.exe")` в `diag.go`). Поэтому ошибки kinlay0 «winws не найден, хотя работает winws2» у нас нет. Мелочь: текст проверки `windivert` в диагностике говорит «winws.exe is not running», хотя проверяет оба exe.

**Тесты стратегий (`internal/tools/stratest`):** баг upstream с чтением аргументов (переводы строк) нас не касается: мы не парсим `.bat` и возвращаем службу из своего ключа. Стоит добавить цель HTTP на порт 80 — без неё регресс из пункта 1 не виден.

**Диагностика (`internal/tools/diag`):** добавить `HappService` в проверку VPN, как `c31de03`.

**Импорт (`dev/import-flowseal`):** **Перенесено**.

- `-origin flowseal-z1` (по умолчанию) сверяет старые стратегии с веткой `upstream/zapret1`;
- `-origin flowseal-z2` читает `.bat` zapret2 (`--lua-desync` → поля JSON) из тега `2.0.0-rc2`: 26 стратегий `strategies/flowseal-z2/*.json` для winws2, с ALT14, FAKE TLS AUTO ALT4, YouTube WS и YouTube WS2 ([`dev.md`](../dev.md#zapret2--origin-flowseal-z2)).

Таблицу `derive.go` поправить вместе с пунктом про HTTP.

### Сверка с upstream после слияния

После слияния, 2026-11-27, upstream уже ушёл вперёд:

- [`2f2d3c1`](https://github.com/Flowseal/zapret-discord-youtube/commit/2f2d3c1c53d5d23c13bb31b43edb572a7c75f4ef) «new blobs»: `quic_initial_www_google_com_2/3`, `tls_clienthello_www_google_com_2/3`, 4 строки в `blobs.lua`.
- [`f6e7223`](https://github.com/Flowseal/zapret-discord-youtube/commit/f6e722372173005b658ee9f9df0a1f05083428c8) «strategies update»: новые ALT14 и FAKE TLS AUTO ALT4; изменены ALT, ALT4, ALT5, ALT11, ALT13, FAKE TLS AUTO*; строка в `list-general.txt`; новый `lua/quic-upgrade.lua` (не стоковый — нужен отдельный разбор).
- [`bf16828`](https://github.com/Flowseal/zapret-discord-youtube/commit/bf168284d61aca3ed4e4b4146399b3673c43c6cb): pre-release, тег `2.0.0-rc`.

Эти три коммита вошли в `flowseal-z2` (тег `2.0.0-rc`), с `quic-upgrade.lua`. Тег `upstream` у `flowseal-z1/*.json` (сейчас 1.10.x) считается по ветке `upstream/zapret1`, у `flowseal-z2/*.json` — по тегу `2.0.0-rc2` (следующий pre-release, разбор — [`2.0.0-rc2.md`](2.0.0-rc2.md)): `dev/upstream-versions` берёт ref по происхождению (`-origin`).
