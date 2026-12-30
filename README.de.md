[English](README.md) · [Русский](README.ru.md) · [简体中文](README.zh-CN.md) · [Español](README.es.md) · [Português (Brasil)](README.pt-BR.md) · **Deutsch** · [Français](README.fr.md)

# SRTtoWebRTC

[![Go 1.26.0](https://img.shields.io/badge/Go-1.26.0-007d9c)](go.mod) [![MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

[Anleitung](doc/guide.md) · [API](doc/api.md) · [Konfiguration](config.json) · [Compose](doc/compose.yaml) · [Aus Quellcode bauen](go.mod)

**Medienfluss** · SRT → MPEG-TS → WebRTC · H.264 / H.265

Empfangen Sie im Listener-Modus oder verbinden Sie sich als Caller. Nur Video wird wiedergegeben.

<p align="center">
  <img src="doc/img/desktop-player.jpg" alt="Player in a desktop browser" width="74%">
  &nbsp;
  <img src="doc/img/mobile-player.jpg" alt="Player on a phone" width="22%">
</p>

## Lokaler Start · Go 1.26.0+

Verwenden Sie eine eigene Testquelle. Speichern Sie Zugangsdaten außerhalb des Repositorys. Starten Sie jeweils nur einen Server. Starten Sie den Empfänger vor der Übertragung von MPEG-TS über SRT.

```sh
git clone https://github.com/deepch/SRTtoWebRTC.git
cd SRTtoWebRTC
go run . -config config.json
```

### Konfiguration · [config.json](config.json)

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

Öffnen Sie die unten angegebene Seite. Prüfen Sie bei fehlendem Bild das erste Schlüsselbild, die Codec-Unterstützung und die Firewall.

<http://127.0.0.1:8083/stream/player/live> · [API](doc/api.md) `GET /stream/codec/live`

Verwenden Sie H.264 mit kurzen Schlüsselbildabständen. Prüfen Sie bei WebRTC auch dann ICE, wenn HTTP funktioniert.

### Docker Compose · Linux

Bauen Sie das Image lokal. Das Compose-Beispiel nutzt unter Linux das Hostnetzwerk. Verwenden Sie ein privates Netz.

```sh
docker compose -f doc/compose.yaml up --build
```

Im Container verweist die Loopback-Adresse auf den Container selbst. Für eine Quelle auf dem Host tragen Sie eine erreichbare Adresse in eine private Konfigurationskopie ein.

Setzen Sie im Bridge-Modus diese Felder unter server und tragen Sie eine erreichbare Hostadresse in ice_candidates ein. `webrtc_port=8443`.

```sh
docker build -t srttowebrtc:local .
docker run --rm -p 8083:8083 -p 8443:8443/udp -p 8443:8443/tcp -p 9000:9000/udp -v "$PWD/config.json:/app/config.json:ro" srttowebrtc:local
```

### Entwicklung

```sh
go test -short ./...
python3 .github/check_docs.py
```

Verwandte Projekte · [RTSPtoWeb](https://github.com/deepch/RTSPtoWeb) · [RTSPtoWebRTC](https://github.com/deepch/RTSPtoWebRTC) · [vdk](https://github.com/deepch/vdk) · [MIT](LICENSE)
