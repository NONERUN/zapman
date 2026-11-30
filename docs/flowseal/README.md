# Заметки о Flowseal

Здесь — разборы изменений в [Flowseal/zapret-discord-youtube](https://github.com/Flowseal/zapret-discord-youtube), из которого взяты стратегии `strategies/flowseal-z1/`: что поменялось upstream, кто и почему это предложил, что из этого стоит перенести в zapman.

Это заметки для разработчика, а не описание того, как работает zapman сейчас. Как работает — [`docs/dev.md`](../dev.md), синхронизация с upstream — [«Синхронизация с Flowseal»](../dev.md#синхронизация-с-flowseal). Папки нет в архиве релиза (как и `docs/dev.md`).

| Файл | О чём |
|---|---|
| [`zapret2-migration.md`](zapret2-migration.md) | PR [#18202](https://github.com/Flowseal/zapret-discord-youtube/pull/18202) «Переход на zapret2» (слит 2026-11-26): замечания из обсуждения и ревью, таблица zapret1 → zapret2, что это значит для zapman |
| [`2.0.0-rc2.md`](2.0.0-rc2.md) | Тег `2.0.0-rc2` (2026-11-28): коммиты после `2.0.0-rc`, YouTube WS/WS2 с `wssize`, `--wf-tcp-empty`, что взять в тесты стратегий |
