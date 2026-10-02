# Фаза 3 — Chromium carrier (без игры)

**Цель:** WebSocket-трафик идёт только через headless Chromium (TLS/JA3 как Chrome).  
Игра-змейка — позже; сейчас stub-страница `/play.html`.

## Что сделано

- `game/carrier/ws_carrier.js` — handshake, fragment, resume в браузере
- `game/stub/play.html` — минимальная страница-обложка
- Relay отдаёт `/play.html` и `/game/*`
- `client/browser/` — Playwright, 3 browser context (по одному на relay)
- `carrier: browser` в конфиге клиента; aggregator остаётся на native WS

## Установка Chromium

```bash
./scripts/install-chromium.sh
```

Требуется: `go`, зависимости Playwright (скачивает Chromium ~150MB).

## Конфиг клиента

```yaml
carrier: browser

browser:
  headless: true
  profile_dir: ~/.3wayproxy/chrome   # опционально

session_id: 9000012345678901
relays:
  - ws: ws://127.0.0.1:8001/ws/play
    shard_id: 0
  # ...
```

`carrier: native` (по умолчанию) — прежний Go `gorilla/websocket`.

## Запуск (dev)

```bash
./scripts/setup-dev.sh
./scripts/run-relays.sh          # или один relay
./scripts/run-aggregator.sh      # sudo
sudo ./bin/3wayproxy-client -config config/client.dev.browser.yaml
```

Пример конфига: скопируйте `config/client.example.yaml` и задайте `carrier: browser`.

## Проверка

1. Откройте в обычном браузере: `http://127.0.0.1:8001/play.html?ws=ws://127.0.0.1:8001/ws/play&shard=0&session=9000012345678901` — статус «Carrier ready».
2. Клиент с `carrier: browser` — ping через TUN как в фазе 2.
3. Wireshark: TLS Client Hello от Chromium, не от Go.

## Дальше (в этой фазе)

- [x] Шахматы на `/` — анонимное лобби (active probing), см. [RUNBOOK.md](RUNBOOK.md)
- [x] playwright-stealth / меньше headless-отпечатков — `StealthInitScript`
      (webdriver/chrome.runtime/permissions/WebGL) + CDP `Network.setUserAgentOverride`
      (убирает "HeadlessChrome" из UA). Тест: `go test -run TestStealthVerification ./browser/`
- [x] Decoy fetch `/api/score` — zмейка на `/play.html` шлёт heartbeat-телеметрию
      (4–10 с) в in-memory лидерборд relay (GET/POST/OPTIONS, без логов).
      Тесты: `TestSnakeTelemetry`, `TestCarrierPageE2E`

## Фаза 3 — статус (2026-10-02)

- [x] Змейка на `/play.html` (автоплей, HUD, game over) — видимая обложка вкладки-карьера
- [x] Stealth-отпечатки headless Chrome
- [x] E2E-тесты карьера: WS handshake + tunDeliver через реальный relay
- [ ] Wireshark: JA3-сравнение Chromium vs обычный Chrome (ручной чек) —
      инструкция: [DETECTION.md](DETECTION.md) §3
- [ ] 24-часовая стабильность с реальным трафиком

## Архитектура

```
TUN → Go fragmenter → Playwright Evaluate(sendBase64)
                              ↓
                    ws_carrier.js → WebSocket → relay
                              ↑
                    ExposeBinding(tunDeliver) → Go → TUN
```

Aggregator **не** использует Chromium — только клиент.
