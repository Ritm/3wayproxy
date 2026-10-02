# Детекция VPN-туннеля: пошаговая инструкция (Wireshark + Burp Suite)

Цель — проверить **каждый известный способ обнаружения туннеля** на нашем
3wayproxy и убедиться, что каждая «нога» выглядит как обычный браузер/игра, а
не как VPN. Документ — runbook: запускать **во время работающего туннеля**.

> Стек на этой машине (проверено): `tcpdump 4.99`, `tshark/Wireshark 4.2.2`
> (есть поля `tls.handshake.ja3`, `ja4`, `ja4_r`), туннель — `wss://` (TLS 1.3).
> Захват требует **sudo**. Wireshark-GUI может быть не установлен — все команды
> ниже работают через `tshark` из консоли, GUI-шаги даны рядом.

---

## 0. Главное, что видит наблюдатель (и что мы прячем)

| Что видит провайдер/DPI | Наша позиция |
|---|---|
| 3 TCP-потока к 2–3 «игровым» доменам | каждая нога = отдельный сайт-игра |
| TLS ClientHello каждой ноги | **генерирует реальный Chrome** (фаза 3) → JA3 = JA3 Chrome |
| Payload внутри WS | бинарные фрагменты (высокая энтропия) |
| Заголовок `Sec-WebSocket-Protocol` | `snake-game-v1` — **кастомный**, сигнал (см. §8.1) |
| Поведение: корреляция 3 ног, длительность, MTU | главное, что реально выдаёт VPN |

**Ключевой само-тест для JA3:** JA3 туннельной ноги **должен быть идентичен**
JA3 обычного Chrome на том же relay. Оба использует один и тот же браузер,
так что совпадение — ожидаемо и проверяемо (шаг 4).

Relay-хосты (для фильтров захвата):

| Нога | Хост | IP |
|---|---|---|
| 0 | `relay-ritm.amvera.io` | `81.26.184.189` |
| 2 | `rel4-ritm.amvera.io` | `81.26.184.189` (**тот же edge**) |
| 1 | `rel2-ritm.waw0.amvera.tech` | `82.40.62.35` (Warsaw) |

> **⚠ Ограничение этого деплоя (важно для анализа):**
> 1. Все relay на **443 (WSS)** → ноги **нельзя разделить по порту**.
> 2. Ноги 0 и 2 — **один IP** (`81.26.184.189`).
>
> Поэтому провайдер видит **2 различных dst-IP** (не 3), а `pcap-analysis.sh
> --ports` (делит по порту) здесь **не разложит 3 ноги** — всё уйдёт в один
> бакет `:443`. Для честной 3-ноговой корреляции нужны **3 разных IP** — это и
> есть фаза 4 («3 хоста/провайдера»). Пока что анализировать можно по
> **dst-IP (2 группы)** + смотреть SNI внутри, либо временно поднять relay на
> разных портах/хостах для теста.

---

## 1. Что и где снимать

Снимаем **на клиенте** (то, что видит провайдер) — это основной контур.
Отдельно — эталон обычного Chrome (туннель ВЫКЛЮЧЕН).

Подготовка:
```bash
sudo apt install -y tcpdump tshark          # если нет
IFACE=$(ip -o route get 8.8.8.8 | awk '{print $5; exit}')   # наш eth, напр. enp4s0
echo "Интерфейс: $IFACE"
```

### 1.1 Захват туннеля (включи клиент `carrier: browser` и гони трафик)
```bash
cd ~/Nextcloud/3wayproxy
sudo tcpdump -ni "$IFACE" \
  "host 81.26.184.189 or host 82.40.62.35" \
  -w tunnel-client.pcap
```
Гони трафик 2–10 минут (желательно с HTTPS/сёрфингом), затем `Ctrl+C`.

### 1.2 Эталон обычного Chrome (туннель ВЫКЛЮЧЕН)
```bash
# туннель остановлен (pkill 3wayproxy-client; ip link del tun3way)
sudo tcpdump -ni "$IFACE" host 81.26.184.189 -w chrome-baseline.pcap &
# в ОБЫЧНОМ Chrome открой https://relay-ritm.amvera.io/ (шахматы) и подвигай пару минут
kill %1
```
Этот pcap = «как выглядит просто человек, играющий в шахматы». Его JA3 мы
сравниваем с JA3 туннеля.

---

## 2. Wireshark (GUI) — пошагово

1. `wireshark tunnel-client.pcap` (или File → Open).
2. В строке фильтра: `tls.handshake.type == 1` — только ClientHello.
3. Правой кнопкой по любому ClientHello → **Information** (или двойной клик) →
   раскрой `TLS 1.3 → Handshake Type: Client Hello`.
4. **JA3 в GUI:** выбери ClientHello → правый клик → **Compute JA3 Fingerprint**
   (в 4.x это есть в контекстном меню). Сравни показанный JA3 с JA3 из эталона.
5. Для H2 (если WSS по HTTP/2): фильтр `http2`, правый клик по stream →
   **Information** → посмотри SETTINGS/HEADERS-фреймы (размеры и порядок).
6. Файл → **Export** → сохрани таблицу потоков (Statistics → Conversation) для
   сравнения длительностей ног.

> Если JA3 в GUI не считает (старая сборка) — используй `tshark` из §3, там
> поле `tls.handshake.ja3` уже расчётное.

---

## 3. Wireshark / tshark (CLI) — JA3, JA4, H2

### 3.1 JA3 каждой ноги (ClientHello)
```bash
sudo tshark -r tunnel-client.pcap -Y 'tls.handshake.type == 1' \
  -T fields -e ip.dst -e tls.handshake.extensions_server_name -e tls.handshake.ja3 \
  -E separator=',' | sort -u
```
Вывод: `dst,SNI,JA3`. У всех ног к relay **один и тот же JA3** = JA3 Chrome.

### 3.2 JA4 (новее, несколько хэшей: Client/Server/H2)
```bash
sudo tshark -r tunnel-client.pcap -Y 'tls.handshake.type == 1' \
  -T fields -e ip.dst -e tls.handshake.ja4 -e tls.handshake.ja4_r \
  -E separator=',' | sort -u
```
`ja4` = хэш ClientHello, `ja4_r` = «canonical»-форма (легче googlится по базе).

### 3.3 Сравнение JA3 туннель vs обычный Chrome (самый важный чек)
```bash
TUN=$(sudo tshark -r tunnel-client.pcap   -Y 'tls.handshake.type==1' -T fields -e tls.handshake.ja3 | sort -u)
BASE=$(sudo tshark -r chrome-baseline.pcap -Y 'tls.handshake.type==1' -T fields -e tls.handshake.ja3 | sort -u)
echo "tunnel : $TUN"; echo "chrome : $BASE"
[ "$TUN" = "$BASE" ] && echo "OK: JA3 совпадает — нога не отличима от Chrome" \
                     || echo "DIFF: JA3 отличается — смотреть почему (версия Chrome, args, headless-флаги)"
```

### 3.4 HTTP/2 (AKAMAI-фреймворк) — сырые данные фреймов
Точный AKAMAI-хэш из pcap считает внешний инструмент, но вот сырьё для анализа
(размеры/порядок H2-фреймов — то, из чего строится H2-отпечаток):
```bash
# только если WSS идёт по h2 (узнать: фильтр http2 показал фреймы)
sudo tshark -r tunnel-client.pcap -Y 'http2' \
  -T fields -e http2.frame_type -e http2.length -e http2.streamid | head -40
```
Для готового значения H2-отпечатка проще живой сервис (§5) или
`git clone https://github.com/Akamai/http2-fingerprinter` (если домен-чекер
недоступен, инструмент считает по pcap самому).

### 3.5 Файловый JA3 → что это за клиент (дешифровка)
- **Живой:** `https://tls.peet.ws/` — вставь значение JA3 (страница есть в сети,
  проверена доступна).
- **Базы:** поиск строки `ja4_r` / `JA3` по базе Scyllable
  (зеркало в GitHub, домен `ja4.scyllable.net` может быть недоступен из RU-сетей):
  `https://github.com/Fox-IT/ja4` → таблица `fingerprint_db/`.
- Ожидаемо: строка помечена как `Mozilla Firefox/Chrome … (Windows/Linux, ChromeNN)`.

> Проверено из этой сети: `tls.peet.ws` → 200; `ja4.scyllable.net`,
> `akamai-fp.io`, `ja3er.com` → NXDOMAIN (серевера мертвы/заблокированы).
> Если все три домена недоступны — остаётся локальная база Scyllable из GitHub.

---

## 4. Что означает результат JA3/JA4

| Наблюдение | Вывод |
|---|---|
| JA3 туннеля == JA3 Chrome (эталон) | **OK.** TLS-нога не отличима от браузера |
| У всех 3 ног один JA3 | **OK.** Единый браузер |
| Одна нога с «чужим» JA3 (Go/curl) | **УТЕЧКА.** Это нога aggregator (`/ws/spectator`) — см. §8.2 |
| JA3 «headless-подобный» (отличается от Chrome) | Проверь запуск: `channel: chrome`, нет `--headless=new`-артефактов, stealth-скрипт (фаза 3) |

---

## 5. Живые online-чекеры (для сверки значений)

| Сервис | Что даёт | Статус (проверено) |
|---|---|---|
| `https://tls.peet.ws/` | JA3 + H2 AKAMAI + TLS-детали подключения | **работает** |
| `https://browserleaks.com/http2` | H2-отпечаток браузера вживую | **работает** |
| Scyllable JA4 DB (GitHub) | дешифровка `ja4_r` → клиент/версия | доступный GitHub |
| `ja4.scyllable.net` / `akamai-fp.io` / `ja3er.com` | онлайн-дешифровка | **NXDOMAIN** из RU-сети |

`tls.peet.ws` проверяет fingerprint **подключившегося к нему** клиента — удобно,
чтобы увидеть, как твоё Chrome выглядит снаружи:
```bash
curl -s https://tls.peet.ws/api/all | python3 -m json.tool | \
  sed -n '/"http2"/,/"JA3/p'
```

---

## 6. Burp Suite — отдельно (H1-заголовки, WS-содержимое)

**Важное ограничение:** Burp — MITM-прокси. Он **пересобирает TLS-конец**,
поэтому JA3/JA4 через Burp **не измеряются** (relay увидит отпечаток Burp,
не Chrome). Burp используется для **HTTP/1.1 заголовков и содержимого WS**,
а не для TLS-отпечатка. Не смешивай: JA3 → только пассивный Wireshark (§3).

### 6.1 Настройка (встроенный браузер — самый простой путь)
1. Burp → **Proxy** → **Intercept** → **Open Browser**. Откроется Chrome,
   проксированный через Burp (CA уже доверен, сертификаты не нужны).
2. Перейди на `https://relay-ritm.amvera.io/play.html?ws=wss://relay-ritm.amvera.io/ws/play&shard=0&session=1`.
3. **Proxy → Intercept: Off** (чтобы трафик шёл, но логировался).

### 6.2 Что смотреть в **HTTP History**
- **WS upgrade:** найди `GET /ws/play` → вкладка **WebSocket**. Burp покажет
  upgrade-заголовок и **все WS-фреймы** (бинарные). Проверь:
  - `Upgrade: websocket`, `Connection: Upgrade`
  - `Sec-WebSocket-Version: 13`
  - `Sec-WebSocket-Protocol: snake-game-v1` ← **кастомный** (риск, §8.1)
  - `User-Agent` = Chrome (не HeadlessChrome), `Accept-Language: ru-RU,...`
- **Порядок H1-заголовков** (HTTP/1.1 fingerprint): выделенный запрос →
  вкладка **Raw** (или Decoder). Chrome имеет характерный порядок
  (`:method/host` для H2; для H1 — `Host, Connection, Upgrade, ...`).
  Сравни с эталоном (тот же запрос в обычном Chrome через Burp).
- **Cover-запросы:** убедись, что рядом с WS идут «игровые» запросы
  (`/` шахматы, `POST /api/score`) — это размывает картину «только бинарный WS».

### 6.3 Decoder / Comparer
- **Decoder:** base64/hex-декод фреймов WS, чтобы убедиться, что это фрагменты
  (тип `0x04`), а не читаемый VPN-трафик.
- **Comparer:** сравнить WS-upgrade запрос туннеля и обычного Chrome
  побайтово — покажет расхождения в заголовках.

### 6.4 Чего Burp НЕ даст (не трать время)
- JA3/JA4 (MITM-эффект, §6 выше).
- H2 AKAMAI-хэш «как его видит relay» (тоже MITM). Для H2 — только пассивно.

---

## 7. Полная чек-лист детекции (все известные методы) + наш статус

### A. TLS/протокольные отпечатки (нога клиент→relay)
| # | Метод | Как проверить | Ожидаемо OK | Комментарий |
|---|---|---|---|---|
| 1 | **JA3** (ClientHello) | §3.1 + сравнение §3.3 | = Chrome | главное |
| 2 | **JA3S** (server-side) | `tls.handshake.ja3s` в pcap relay | ровный | виден только при инспекции inbound relay |
| 3 | **JA4 / JA4_r** | §3.2 | = Chrome | новее JA3 |
| 4 | **PQc** | по pcap (инструмент pqc) | ≈ JA3 | протокол-агностичный |
| 5 | **H2 AKAMAI** | §3.4 / tls.peet.ws | = Chrome | только если WSS=h2 |
| 6 | **H1 header FP** (порядок/набор заголовков) | Burp §6.2 Raw | = Chrome | WS-upgrade заголовки |
| 7 | **ALPN / SNI** | §3.1 (`tls.handshake.extensions_server_name`) | SNI=игра, ALPN h2/http1.1 как у Chrome | норма |

### B. Traffic/flow-анализ (реальный детектор VPN)
| # | Метод | Как проверить | Ожидаемо OK | Комментарий |
|---|---|---|---|---|
| 8 | **Корреляция ног** | `./scripts/pcap-analysis.sh tunnel-client.pcap --host <dst-IP>` → среднее \|r\| | **< 0.55** | главный сигнал; снижать jitter/padding/asymmetry |
| 9 | **Длительность потоков** | там же «потоков >=60s» | мало | ⚠ в browser-режиме churn выключен → WS живут долго |
| 10 | **Распределение размеров / MTU** | там же min/p50/p95/max | не идеально ровные | padding-buckets (фаза 5) |
| 11 | **Симметрия up/down** | там же share по ногам | ~равно, <15% разброс | |
| 12 | **Синхронный старт 3 ног** | там же «sync3» | **0** | запуск 3 browser-ног разом — видно |
| 13 | **Enтропия payload** | `tshark -Y 'data'` → энтропия | не чистый шум, есть структура | фрагменты = шум (риск) |

### C. Поведенческий / DPI
| # | Метод | Как проверить | Ожидаемо OK | Комментарий |
|---|---|---|---|---|
| 14 | **Бинарные WS без HTTP-тела** | Burp §6.2 (opcode 0x2) | есть + есть «игровые» HTTP | cover размывает |
| 15 | **Кастомный subprotocol** | Burp §6.2 `Sec-WebSocket-Protocol` | innocuous | ⚠ `snake-game-v1` — сигнал, §8.1 |
| 16 | **Отсутствие «браузерности»** | HTTP History: есть ли шрифты/картинки/XHR к CDN | есть (chess CDN, /api/score) | cover |
| 17 | **Churn/rotate паттерн** | pcap: периодичность reconnect | неровная | rotate 5s — регулярность (риск) |

### D. Сеть / мета
| # | Метод | Как проверить | Ожидаемо OK | Комментарий |
|---|---|---|---|---|
| 18 | **DNS-утечка** | `dig +short relay-ritm.amvera.io` — кто резолвит | DNS через туннель (8.8.8.8) | иначе провайдер видит домен |
| 19 | **Репутация/geo exit-IP** | внешний `ifconfig.me` через туннель | IP serv2 (по дизайну) | ⚠ exit = datacenter serv2 — виден снаружи |
| 20 | **Aggregator-нога (Go TLS)** | pcap **inbound на relay**: JA3 `/ws/spectator` | = Chrome | ⚠ Go-фingerprint, §8.2 |

### E. Сторона клиента (дetection на устройстве)
| # | Метод | Актуально | Комментарий |
|---|---|---|---|
| 21 | TUN-интерфейс / VPN-иконка | **только Android** | Linux-туннель не детектится как VPN; Android — фаза 6 (browser-only) |

---

## 8. Известные утечки в текущей сборке (что закрыть)

1. **`Sec-WebSocket-Protocol: snake-game-v1`** (§6.2/15) — кастомный строковый
   подпротокол в открытую. Реальные браузеры к «играм» так не делают.
   → сделать innocuous (пустой или как у обычного сайта). **Код: не меняю без твоего
   решения** (влияет на relay-accept).
2. **Aggregator-нога** (§4/20) — connects serv2→relay `/ws/spectator` на **Go**
   (JA3=Go, SNI=amvera). Если провайдер/Amvera инспектирует inbound relay — это
   единственный «не-Chrome» TLS на стороне relay. → рассмотреть: aggregator тоже
   через Chromium, или принять риск.
3. **Browser-режим без churn** (чек-лист B/9) — WS-ноги живут долго и ровно (rotate 5s).
   Длительность + периодичность = классический VPN-сигнал. → jitter rotate,
   случайные idle-паузы, reconnect-джиттер.
4. **Datacenter exit-IP** (§19) — exit = IP serv2. Снаружи туннель «уходит в
   дата-центр». → residential-выход (фаза 4).
5. **Ровный rotate_interval_sec=5** (§17) — регулярный метр. → случайный диапазон.

> Пункты 1–5 — рекомендации. **Изменений в коде не вношу**, пока не скажешь.

---

## 9. Быстрый «пакет» на один прогон

```bash
# 1) снять туннель
sudo tcpdump -ni "$IFACE" "host 81.26.184.189 or host 82.40.62.35" -w tunnel-client.pcap &
# ... гони 3-5 мин трафика ...
kill %1
# 2) JA3/JA4
sudo tshark -r tunnel-client.pcap -Y 'tls.handshake.type==1' \
  -T fields -e tls.handshake.ja3 -e tls.handshake.ja4_r | sort -u
# 3) flow-анализ (корреляция/длительность/MTU)
#    ВАЖНО: ноги нельзя делить по порту (все 443) — делим по dst-IP:
./scripts/pcap-analysis.sh tunnel-client.pcap --host 81.26.184.189   # ноги 0+2 (один edge)
./scripts/pcap-analysis.sh tunnel-client.pcap --host 82.40.62.35    # нога 1
# 4) H1-заголовки + WS — Burp §6 (встроенный браузер)
```

Пока 2 из 3 ног на одном IP, «3-ноговая корреляция» честно меряется не будет —
это ограничение деплоя, а не анализатора (фаза 4 решит: 3 разных хоста).

Критерий «чисто»: **JA3/JA4 ног == Chrome** (§3.3) **и** среднее **|r| < 0.55**
с **0 синхронных стартов** и мало потоков >60s (§8). Если JA3 совпадает, а
|r| высокий — проблема не в отпечатке, а в **flow-корреляции** (jitter/padding).
