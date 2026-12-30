[English](README.md) · [Русский](README.ru.md) · [简体中文](README.zh-CN.md) · **Español** · [Português (Brasil)](README.pt-BR.md) · [Deutsch](README.de.md) · [Français](README.fr.md)

# SRTtoWebRTC

[![Go 1.26.0](https://img.shields.io/badge/Go-1.26.0-007d9c)](go.mod) [![MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

[Guía](doc/guide.md) · [API](doc/api.md) · [Configuración](config.json) · [Compose](doc/compose.yaml) · [Compilación local](go.mod)

**Flujo multimedia** · SRT → MPEG-TS → WebRTC · H.264 / H.265

Recibe en modo listener o conecta como caller. Solo se reproduce vídeo.

<p align="center">
  <img src="doc/img/desktop-player.jpg" alt="Player in a desktop browser" width="74%">
  &nbsp;
  <img src="doc/img/mobile-player.jpg" alt="Player on a phone" width="22%">
</p>

## Inicio local · Go 1.26.0+

Usa una fuente de prueba propia. Guarda las credenciales fuera del repositorio. Ejecuta un solo servidor a la vez. Inicia el receptor antes de enviar MPEG-TS por SRT.

```sh
git clone https://github.com/deepch/SRTtoWebRTC.git
cd SRTtoWebRTC
go run . -config config.json
```

### Configuración · [config.json](config.json)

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

Abre la página indicada. Si no hay imagen, comprueba el primer fotograma clave, el códec y el cortafuegos.

<http://127.0.0.1:8083/stream/player/live> · [API](doc/api.md) `GET /stream/codec/live`

Usa H.264 con fotogramas clave frecuentes. Con WebRTC comprueba ICE aunque HTTP funcione.

### Docker Compose · Linux

Construye la imagen localmente. El ejemplo de Compose usa la red del anfitrión en Linux. Usa una red privada.

```sh
docker compose -f doc/compose.yaml up --build
```

La dirección de bucle local dentro del contenedor apunta al propio contenedor. Para una fuente del anfitrión, indica una dirección accesible en una copia privada de la configuración.

En la red bridge, añade estos campos a server e indica una dirección accesible del anfitrión en ice_candidates. `webrtc_port=8443`.

```sh
docker build -t srttowebrtc:local .
docker run --rm -p 8083:8083 -p 8443:8443/udp -p 8443:8443/tcp -p 9000:9000/udp -v "$PWD/config.json:/app/config.json:ro" srttowebrtc:local
```

### Desarrollo

```sh
go test -short ./...
python3 .github/check_docs.py
```

Proyectos relacionados · [RTSPtoWeb](https://github.com/deepch/RTSPtoWeb) · [RTSPtoWebRTC](https://github.com/deepch/RTSPtoWebRTC) · [vdk](https://github.com/deepch/vdk) · [MIT](LICENSE)
