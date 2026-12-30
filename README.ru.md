[English](README.md) · **Русский** · [简体中文](README.zh-CN.md) · [Español](README.es.md) · [Português (Brasil)](README.pt-BR.md) · [Deutsch](README.de.md) · [Français](README.fr.md)

# SRTtoWebRTC

[![Go 1.26.0](https://img.shields.io/badge/Go-1.26.0-007d9c)](go.mod) [![MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

[Руководство](doc/guide.md) · [API](doc/api.md) · [Конфигурация](config.json) · [Compose](doc/compose.yaml) · [Сборка из исходников](go.mod)

**Путь медиаданных** · SRT → MPEG-TS → WebRTC · H.264 / H.265

Принимайте поток в режиме listener или подключайтесь как caller. Воспроизводится только видео.

Смотрите SRT-потоки в браузере через WebRTC. Один небольшой бинарный файл
на Go, без ffmpeg, без GStreamer и без перекодирования: H.264/H.265 из
MPEG-TS уходит в браузер как есть, с задержкой меньше секунды. Публикуйте
прямо из OBS или ffmpeg в сервер или забирайте поток с любого SRT-сервера.

> То же самое для RTSP-камер —
> [RTSPtoWebRTC](https://github.com/deepch/RTSPtoWebRTC); HLS, MSE, REST API
> и другие протоколы есть в [RTSPtoWeb](https://github.com/deepch/RTSPtoWeb).

<p align="center">
  <img src="doc/img/desktop-player.jpg" alt="Player in a desktop browser" width="74%">
  &nbsp;
  <img src="doc/img/mobile-player.jpg" alt="Player on a phone" width="22%">
</p>

- **Caller и listener.** `mode=listener` принимает поток, который
  публикует OBS, ffmpeg или аппаратный энкодер; `mode=caller` (по
  умолчанию) подключается к SRT-серверу. Stream id, AES-пароль и latency
  задаются в URL.
- **Мгновенный старт.** Постоянные потоки хранят последний GOP, поэтому
  новый зритель видит картинку за доли секунды.
- **H.264 и H.265** без перекодирования.
- **Один порт для интернета.** `webrtc_port` пускает всё медиа через один
  UDP- и TCP-порт; TURN для самых строгих сетей.
- **Сетка, встраивание, телефоны.** Все потоки на одной странице, голый
  плеер для iframe, вёрстка для телефонов.
- **Компактно.** Один статический бинарник со встроенным интерфейсом, без
  cgo и ffmpeg; SRT — это [gosrt](https://github.com/datarhei/gosrt) на
  чистом Go.

| Руководство | Архитектура | API |
|---|---|---|
| [установка, OBS/ffmpeg, сетевые рецепты, интерфейс, встраивание, неполадки](doc/guide.md) | [схемы потока данных, жизненного цикла и тайм-аутов](doc/architecture.md) | [эндпоинты сигнализации с примерами](doc/api.md) |

## Быстрый старт

Нужен Go 1.26 или новее (официальный тулчейн, не gccgo).

```bash
git clone https://github.com/deepch/SRTtoWebRTC
cd SRTtoWebRTC
go run .   # config.json ждёт публикацию на UDP-порту 9000
```

Опубликуйте в него что-нибудь, например тестовую картинку из ffmpeg:

```bash
ffmpeg -re -f lavfi -i testsrc2=size=1280x720:rate=30 \
  -c:v libx264 -preset veryfast -tune zerolatency -bf 0 -g 60 -pix_fmt yuv420p \
  -f mpegts "srt://127.0.0.1:9000?latency=200000&pkt_size=1316"
```

Откройте <http://127.0.0.1:8083>. Веб-интерфейс встроен в бинарный файл,
поэтому собранный бинарник запускается из любого каталога:

```bash
CGO_ENABLED=0 go build -o srttowebrtc .
./srttowebrtc -config /etc/srttowebrtc.json
```

Docker:

```bash
docker build -t srttowebrtc .
docker run --network host -v $PWD/config.json:/app/config.json srttowebrtc
# или: docker compose up -d
```

Медиа WebRTC идёт через UDP-порты, выбираемые во время работы, поэтому в
Docker используйте `--network host` или посадите всех зрителей на один
порт через `webrtc_port`, опубликуйте его (`-p 8443:8443/udp -p
8443:8443/tcp`) и укажите IP хоста в `ice_candidates`. Порты SRT-listener
публикуйте как UDP (`-p 9000:9000/udp`).

## Источники SRT

URL потока: `srt://host:port?streamid=...&passphrase=...&latency=...&mode=...`.
`latency` здесь в миллисекундах (ffmpeg и OBS принимают микросекунды).

### Listener: публикация из OBS или ffmpeg

Сервер слушает порт и принимает первого публикующего, у которого
совпадают `streamid` (если задан) и `passphrase`.

```json
{ "studio": { "url": "srt://0.0.0.0:9000?mode=listener&streamid=studio&passphrase=change-me-please&latency=200" } }
```

**OBS Studio**: *Настройки → Трансляция*, сервис *Настраиваемый…*, сервер
`srt://IP_СЕРВЕРА:9000?streamid=studio&passphrase=change-me-please&latency=200000`,
ключ потока пустой. Кодировщик x264 или аппаратный H.264, интервал
ключевых кадров 1–2 с.

**ffmpeg**:

```bash
ffmpeg -re -i input.mp4 -c:v libx264 -preset veryfast -tune zerolatency -bf 0 -g 50 -pix_fmt yuv420p \
  -c:a aac -f mpegts "srt://IP_СЕРВЕРА:9000?streamid=studio&passphrase=change-me-please&latency=200000&pkt_size=1316"
```

Уже H.264? `-c copy -f mpegts ...` публикует без перекодирования.
Аппаратные энкодеры и приложения (Haivision, Magewell, Teradek, Larix,
vMix): SRT caller на `IP_СЕРВЕРА:9000` с тем же stream id и паролем,
MPEG-TS, H.264.

### Caller: забрать поток с SRT-сервера

Сервер подключается к SRT-listener: `srt-live-transmit`, SRS, mediamtx,
энкодеру или шлюзу в режиме listener, или к ffmpeg:

```bash
ffmpeg -re -i input.mp4 -c copy -f mpegts "srt://0.0.0.0:9001?mode=listener&latency=200000&pkt_size=1316"
# или переслать UDP/MPEG-TS:
srt-live-transmit udp://:5000 "srt://:9001?mode=listener&latency=200"
```

```json
{ "remote": { "url": "srt://10.0.0.5:9001?streamid=read:cam1&latency=200" } }
```

Подробнее (все ключи URL, энкодеры, рецепты): [руководство](doc/guide.md#srt-urls).

## Как это работает

```mermaid
flowchart LR
    obs["OBS / ffmpeg"] -- "SRT, мы слушаем" --> hub["relay.Hub<br/>одна SRT-сессия на поток"]
    hub -- "SRT, мы звоним" --> srv["SRT-сервер"]
    hub --> gop[("кэш GOP")]
    gop --> p1["WebRTC peer"] -- "SRTP" --> b1["браузер"]
    gop --> p2["WebRTC peer"] -- "SRTP" --> b2["браузер"]
```

1. Страница плеера запрашивает `GET /stream/codec/{name}`, чтобы узнать,
   какие дорожки есть у потока. Это запускает поток по требованию и ждёт
   его кодеки (для H.264 — пока в транспортном потоке не найдутся SPS и PPS).
2. Браузер отправляет SDP-offer на `POST /stream/receiver/{name}`. Сервер
   отвечает; когда peer подключён, он подписывает зрителя на поток и
   начинает копировать пакеты в WebRTC.
3. Зритель постоянного потока начинает с последнего ключевого кадра (поток
   хранит последний GOP), поэтому картинка появляется сразу; поток по
   требованию начинает со следующего ключевого кадра. Отставший зритель
   теряет пакеты и продолжает со следующего ключевого кадра, поэтому никогда
   не показывает битую картинку и не тормозит других зрителей.
4. Когда браузер уходит, peer закрывается, а зритель освобождается. Поток
   по требованию отключается через 20 с без зрителей; постоянный поток
   переподключается (или снова слушает порт) бесконечно.

Схемы последовательности, жизненного цикла и сети — в
[doc/architecture.md](doc/architecture.md).

Код состоит из трёх пакетов:

| Пакет | Задача |
|---|---|
| `internal/config` | `config.json`: разбор, значения по умолчанию, проверка |
| vdk `av/relay` | SRT-сессии (`relay.DialSRT`, vdk `format/srt`), переподключения, раздача зрителям (vdk `av/pubsub`) |
| `internal/server` | страницы, API сигнализации, CORS, пакеты → муксер vdk `webrtcv4` |

`main.go` связывает их, разбирает флаги и корректно завершает работу.

## Настройка

```json
{
  "server": {
    "http_port": ":8083",
    "ice_servers": ["stun:stun.l.google.com:19302"],
    "ice_username": "",
    "ice_credential": "",
    "ice_candidates": [],
    "webrtc_port": 0,
    "webrtc_port_min": 0,
    "webrtc_port_max": 0,
    "cross_origin_domains": []
  },
  "streams": {
    "studio": {
      "url": "srt://0.0.0.0:9000?mode=listener&streamid=studio&passphrase=change-me-please&latency=200",
      "on_demand": false,
      "disable_audio": false,
      "max_viewers": 0,
      "debug": false
    }
  }
}
```

| Ключ | Значение |
|---|---|
| `http_port` | адрес для прослушивания, `:8083` или `127.0.0.1:8083` |
| `ice_servers` | URL STUN/TURN. Используются сервером **и** передаются плееру, поэтому TURN достаточно указать здесь |
| `ice_username`, `ice_credential` | учётные данные TURN |
| `ice_candidates` | публичные IP для анонса (Docker bridge, облачная ВМ, NAT 1:1) |
| `webrtc_port` | один порт для всех зрителей, UDP и TCP (ICE-TCP для сетей, где UDP закрыт). Его пробрасывают на роутере или публикуют из Docker. Не вместе с диапазоном |
| `webrtc_port_min`, `webrtc_port_max` | диапазон UDP-портов для медиа, оба или ни одного, min < max |
| `cross_origin_domains` | источники, разрешённые CORS. Пусто — любой источник, без credentials |
| `url` | `srt://host:port` с `mode` (`caller` или `listener`), `streamid`, `passphrase`, `latency` (мс) и другими [ключами srt-live-transmit](doc/guide.md#srt-urls). Один listener на порт |
| `on_demand` | подключаться (или слушать) только пока кто-то смотрит. Listener лучше держать постоянным, чтобы публиковать можно было в любой момент |
| `disable_audio` | не демультиплексировать аудиодорожку |
| `max_viewers` | сколько браузеров могут смотреть одновременно, 0 — без ограничения; остальные получают 429 |
| `debug` | логировать SRT-соединение и найденные кодеки |

Неизвестные ключи выводятся в лог при старте. Без файла настроек сервер
запускается с флагами: `-listen :8083 -udp_min 50000 -udp_max 50100
-ice_server stun:...`. `-config path` задаёт файл.

## HTTP API

| Запрос | Ответ |
|---|---|
| `GET /` | редирект на плеер первого потока |
| `GET /stream/player/{name}` | страница плеера; `?embed=1` — голый плеер для `<iframe>` |
| `GET /grid` | все потоки на одной странице; `?streams=a,b` — выбранные |
| `GET /stream/codec/{name}` | `[{"Type":"video"}]`, по записи на воспроизводимую дорожку |
| `POST /stream/receiver/{name}` форма `data` = SDP-offer в base64 | SDP-answer в base64 |
| `POST /stream` форма `url`, `sdp64` | `{"tracks":["video"],"sdp64":"..."}` для любого SRT URL в режиме caller |

Подробности, коды ошибок и пример для браузера: [doc/api.md](doc/api.md).

Ошибки возвращаются с кодом статуса и сообщением: 404 неизвестный поток,
400 неверный offer или URL, 415 нет воспроизводимой дорожки, 502 источник
недоступен или ещё никто не публикует (с ошибкой SRT). Чтобы встроить
поток в свою страницу, добавьте по transceiver на дорожку из
`/stream/codec`, отправьте offer на `/stream/receiver` и установите answer,
как это делает [`web/static/js/app.js`](web/static/js/app.js).

`POST /stream` подключается к любому `srt://` URL, который пришлёт клиент
(`mode=listener` там запрещён, открыть порты на сервере так нельзя). Не
открывайте его в недоверенные сети.

## Ограничения

- **Кодеки.** Видео: H.264, H.265 в MPEG-TS. Звук не воспроизводится:
  SRT-потоки несут AAC, который браузеры не принимают по WebRTC и который
  пришлось бы перекодировать; дорожка AAC пропускается, видео играет без
  звука. Поток только с AAC отвечает 415.
- **H.265 нужна поддержка браузера.** Chrome/Edge (с аппаратным
  декодером) и Safari воспроизводят H.265 по WebRTC; Firefox и другие —
  нет. Они получают ошибку от сервера (другой воспроизводимой дорожки в
  потоке нет) — так же, как RTSPtoWebRTC поступает с кодеками, которые
  браузер не умеет. Для всех браузеров публикуйте H.264.
- **Профиль H.264.** Браузеры декодируют только 4:2:0; кодируйте без
  B-кадров (`-bf 0 -pix_fmt yuv420p` в ffmpeg).
- **SRT.** Только MPEG-TS. Режимы caller и listener, без rendezvous.
  Listener принимает одного публикующего; второй отклоняется, пока первый
  не отключится. Listener настраивается только в `config.json` (каждый на
  своём порту), не через `POST /stream`.
- **Сеть.** WebRTC нужен UDP-путь между браузером и сервером. Через
  интернет, за NAT или в Docker нужен STUN, часто TURN, или проброшенный
  `webrtc_port` и публичный IP в `ice_candidates`.

## Разработка

```bash
go test -race -short ./...   # модульные тесты
go test -race ./...          # плюс сквозные тесты WebRTC и SRT
```

Сквозные тесты подключают настоящий WebRTC-клиент pion к серверу, в том
числе через единый `webrtc_port` по UDP и TCP, и публикуют настоящий
клип H.264 + AAC в MPEG-TS по SRT (gosrt через loopback) в listener.

## Лицензия

MIT. Авторы: [deepch](https://github.com/deepch) (стриминг),
[vdalex25](https://github.com/vdalex25) (веб).

## Локальный запуск · Go 1.26.0+

Используйте свой тестовый источник. Храните пароли вне рабочей копии. Запускайте по одному серверу. Запустите сервер до отправки потока MPEG-TS по SRT.

```sh
git clone https://github.com/deepch/SRTtoWebRTC.git
cd SRTtoWebRTC
go run . -config config.json
```

### Конфигурация · [config.json](config.json)

```json
{
  "server": {
    "http_port": ":8083",
    "ice_servers": [
      "stun:stun.l.google.com:19302"
    ]
  },
  "streams": {
    "live": {
      "on_demand": false,
      "disable_audio": true,
      "url": "srt://0.0.0.0:9000?mode=listener&latency=200"
    }
  }
}
```

```sh
ffmpeg -re -f lavfi -i testsrc2=size=640x360:rate=25 -c:v libx264 -bf 0 -g 25 -f mpegts "srt://127.0.0.1:9000?mode=caller&pkt_size=1316"
```

Откройте страницу ниже. Если нет изображения, проверьте первый ключевой кадр, поддержку кодека и правила брандмауэра.

<http://127.0.0.1:8083/stream/player/live> · [API](doc/api.md) `GET /stream/codec/live`

Выберите H.264 с коротким интервалом ключевых кадров. Для WebRTC проверьте ICE, даже если HTTP работает.

### Docker Compose · Linux

Соберите образ локально. Пример Compose использует сеть хоста в Linux. Работайте в частной сети.

```sh
docker compose -f doc/compose.yaml up --build
```

В контейнере локальный адрес ведёт в сам контейнер. Для источника на хосте укажите доступный адрес в отдельной копии конфигурации.

Для сети bridge задайте эти поля в server и укажите доступный адрес хоста в ice_candidates. `webrtc_port=8443`.

```sh
docker build -t srttowebrtc:local .
docker run --rm -p 8083:8083 -p 8443:8443/udp -p 8443:8443/tcp -p 9000:9000/udp -v "$PWD/config.json:/app/config.json:ro" srttowebrtc:local
```

### Разработка

```sh
go test -short ./...
python3 .github/check_docs.py
```

Связанные проекты · [RTSPtoWeb](https://github.com/deepch/RTSPtoWeb) · [RTSPtoWebRTC](https://github.com/deepch/RTSPtoWebRTC) · [vdk](https://github.com/deepch/vdk) · [MIT](LICENSE)
