**English** · [Русский](README.ru.md) · [简体中文](README.zh-CN.md) · [Español](README.es.md) · [Português (Brasil)](README.pt-BR.md) · [Deutsch](README.de.md) · [Français](README.fr.md)

# SRTtoWebRTC

[![Go 1.26.0](https://img.shields.io/badge/Go-1.26.0-007d9c)](go.mod) [![MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

[Guide](doc/guide.md) · [API](doc/api.md) · [Configuration](config.json) · [Compose](doc/compose.yaml) · [Source build](go.mod)

**Media path** · SRT → MPEG-TS → WebRTC · H.264 / H.265

Receive a publisher in listener mode or connect as a caller. Playback is video only.

Watch SRT streams in a browser over WebRTC. One small Go binary, no ffmpeg,
no GStreamer, no transcoding: H.264/H.265 from the MPEG-TS goes to the
browser as is, with sub-second latency. Publish straight from OBS or
ffmpeg into the server, or let it pull from any SRT server.

> The same thing for RTSP cameras is
> [RTSPtoWebRTC](https://github.com/deepch/RTSPtoWebRTC); for HLS, MSE, a
> REST API and more protocols see [RTSPtoWeb](https://github.com/deepch/RTSPtoWeb).

<p align="center">
  <img src="doc/img/desktop-player.jpg" alt="Player in a desktop browser" width="74%">
  &nbsp;
  <img src="doc/img/mobile-player.jpg" alt="Player on a phone" width="22%">
</p>

- **Caller and listener.** `mode=listener` takes a stream published by
  OBS, ffmpeg or a hardware encoder; `mode=caller` (the default) connects
  to an SRT server. Stream id, AES passphrase and latency in the URL.
- **Instant start.** Always-on streams keep their last GOP, so a new
  viewer gets a picture in a fraction of a second.
- **H.264 and H.265** video passed through without transcoding.
- **One port for the internet.** `webrtc_port` puts all media on one UDP
  and TCP port; TURN for the strictest networks.
- **Grid, embed, mobile.** All streams on one page, a bare player for
  iframes, a layout that works on phones.
- **Small.** One static binary with the UI inside, no cgo, no ffmpeg; SRT
  is [gosrt](https://github.com/datarhei/gosrt), pure Go.

| Guide | Architecture | API |
|---|---|---|
| [install, OBS/ffmpeg, network recipes, UI, embedding, troubleshooting](doc/guide.md) | [diagrams of the data flow, lifecycle and timeouts](doc/architecture.md) | [signalling endpoints with examples](doc/api.md) |

## Quick start

Requires Go 1.26 or newer (the official toolchain, not gccgo).

```bash
git clone https://github.com/deepch/SRTtoWebRTC
cd SRTtoWebRTC
go run .   # config.json listens for a publisher on UDP port 9000
```

Publish something into it, for example a test pattern with ffmpeg:

```bash
ffmpeg -re -f lavfi -i testsrc2=size=1280x720:rate=30 \
  -c:v libx264 -preset veryfast -tune zerolatency -bf 0 -g 60 -pix_fmt yuv420p \
  -f mpegts "srt://127.0.0.1:9000?latency=200000&pkt_size=1316"
```

Open <http://127.0.0.1:8083>. The web UI is embedded into the binary, so a
built binary runs from any directory:

```bash
CGO_ENABLED=0 go build -o srttowebrtc .
./srttowebrtc -config /etc/srttowebrtc.json
```

Docker:

```bash
docker build -t srttowebrtc .
docker run --network host -v $PWD/config.json:/app/config.json srttowebrtc
# or: docker compose up -d
```

WebRTC media goes over UDP ports picked at runtime, so with Docker use
`--network host`, or put every viewer on one port with `webrtc_port`, publish
it (`-p 8443:8443/udp -p 8443:8443/tcp`) and put the host's IP into
`ice_candidates`. Publish SRT listener ports as UDP (`-p 9000:9000/udp`).

## SRT sources

A stream URL is `srt://host:port?streamid=...&passphrase=...&latency=...&mode=...`.
`latency` is in milliseconds here (ffmpeg and OBS take microseconds).

### Listener: publish from OBS or ffmpeg

The server listens and takes the first publisher whose `streamid` (when
set) and `passphrase` match.

```json
{ "studio": { "url": "srt://0.0.0.0:9000?mode=listener&streamid=studio&passphrase=change-me-please&latency=200" } }
```

**OBS Studio**: *Settings → Stream*, Service *Custom…*, Server
`srt://SERVER_IP:9000?streamid=studio&passphrase=change-me-please&latency=200000`,
empty Stream Key. Encoder x264 or a hardware H.264 encoder, keyframe
interval 1–2 s.

**ffmpeg**:

```bash
ffmpeg -re -i input.mp4 -c:v libx264 -preset veryfast -tune zerolatency -bf 0 -g 50 -pix_fmt yuv420p \
  -c:a aac -f mpegts "srt://SERVER_IP:9000?streamid=studio&passphrase=change-me-please&latency=200000&pkt_size=1316"
```

H.264 already? `-c copy -f mpegts ...` publishes without re-encoding.
Hardware encoders and apps (Haivision, Magewell, Teradek, Larix, vMix):
SRT caller to `SERVER_IP:9000` with the same stream id and passphrase,
MPEG-TS, H.264.

### Caller: pull from an SRT server

The server connects to an SRT listener: `srt-live-transmit`, SRS,
mediamtx, an encoder or gateway in listener mode, or ffmpeg:

```bash
ffmpeg -re -i input.mp4 -c copy -f mpegts "srt://0.0.0.0:9001?mode=listener&latency=200000&pkt_size=1316"
# or relay a UDP/MPEG-TS feed:
srt-live-transmit udp://:5000 "srt://:9001?mode=listener&latency=200"
```

```json
{ "remote": { "url": "srt://10.0.0.5:9001?streamid=read:cam1&latency=200" } }
```

More (all URL keys, encoders, recipes): [guide](doc/guide.md#srt-urls).

## How it works

```mermaid
flowchart LR
    obs["OBS / ffmpeg"] -- "SRT, we listen" --> hub["relay.Hub<br/>one SRT session per stream"]
    hub -- "SRT, we call" --> srv["SRT server"]
    hub --> gop[("GOP cache")]
    gop --> p1["WebRTC peer"] -- "SRTP" --> b1["browser"]
    gop --> p2["WebRTC peer"] -- "SRTP" --> b2["browser"]
```

1. The player page asks `GET /stream/codec/{name}` which tracks the stream
   has. This starts an on-demand stream and waits for its codecs (for H.264,
   until SPS and PPS are known in the transport stream).
2. The browser sends its SDP offer to `POST /stream/receiver/{name}`. The
   server answers; once the peer is connected it subscribes a viewer to the
   stream and starts copying packets into the WebRTC peer.
3. A viewer of an always-on stream starts at the newest key frame (the
   stream keeps its last GOP), so the picture shows at once; an on-demand
   stream starts at the next key frame. A viewer that falls behind
   loses packets and resumes at the next key frame, so it never shows a
   broken picture and never slows down other viewers.
4. When the browser goes away the peer is closed and the viewer released.
   An on-demand stream disconnects when it has had no viewers for 20 s;
   an always-on stream reconnects (or listens again) forever.

[doc/architecture.md](doc/architecture.md) has the sequence, lifecycle and
network diagrams.

The code is three packages:

| Package | Job |
|---|---|
| `internal/config` | `config.json`: parse, defaults, validation |
| vdk `av/relay` | SRT sessions (`relay.DialSRT`, vdk `format/srt`), reconnects, fan-out to viewers (vdk `av/pubsub`) |
| `internal/server` | pages, signalling API, CORS, packets → vdk `webrtcv4` muxer |

`main.go` wires them together and handles flags and shutdown (a listener
still waiting for a publisher is abandoned at once).

## Configuration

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

| Key | Meaning |
|---|---|
| `http_port` | listen address, `:8083` or `127.0.0.1:8083` |
| `ice_servers` | STUN/TURN URLs. They are used by the server **and** sent to the player, so a TURN server only has to be set here |
| `ice_username`, `ice_credential` | TURN credentials |
| `ice_candidates` | public IPs to announce (Docker bridge, cloud VM, 1:1 NAT) |
| `webrtc_port` | one port for every viewer, UDP and TCP (ICE-TCP, for networks that block UDP). The one port to forward on a router or publish from Docker. Not together with the range |
| `webrtc_port_min`, `webrtc_port_max` | UDP port range for media, both or none, min < max |
| `cross_origin_domains` | origins allowed by CORS. Empty: any origin, without credentials |
| `url` | `srt://host:port` with `mode` (`caller` or `listener`), `streamid`, `passphrase`, `latency` (ms) and the other [srt-live-transmit keys](doc/guide.md#srt-urls). One listener per port |
| `on_demand` | connect (or listen) only while somebody watches. Keep listeners always-on, so publishers can connect at any time |
| `disable_audio` | do not demux the audio track |
| `max_viewers` | browsers watching at once, 0 for no limit; more get 429 |
| `debug` | log the SRT connection and the codecs found |

Unknown keys are reported at start-up. Without a config file the server
starts with flags: `-listen :8083 -udp_min 50000 -udp_max 50100
-ice_server stun:...`. `-config path` selects the file.

## HTTP API

| Request | Answer |
|---|---|
| `GET /` | redirect to the first stream's player |
| `GET /stream/player/{name}` | player page; `?embed=1` is the bare player for an `<iframe>` |
| `GET /grid` | every stream on one page; `?streams=a,b` picks some |
| `GET /stream/codec/{name}` | `[{"Type":"video"}]`, one entry per playable track |
| `POST /stream/receiver/{name}` form `data` = base64 SDP offer | base64 SDP answer |
| `POST /stream` form `url`, `sdp64` | `{"tracks":["video"],"sdp64":"..."}` for any SRT URL in caller mode |

Details, error codes and a browser example: [doc/api.md](doc/api.md).

Errors come back with a status code and a message: 404 unknown stream,
400 bad offer or URL, 415 no playable track, 502 source not reachable or
no publisher yet (with the SRT error). To embed a stream in your own
page, add one transceiver per track from `/stream/codec`, send the offer
to `/stream/receiver` and set the answer, as
[`web/static/js/app.js`](web/static/js/app.js) does.

`POST /stream` connects to whatever `srt://` URL the client sends
(`mode=listener` is refused there, so it cannot open ports on the
server). Do not expose it to untrusted networks.

## Limitations

- **Codecs.** Video: H.264, H.265 in MPEG-TS. Audio is not played: SRT
  streams carry AAC, which browsers do not accept over WebRTC and which
  would need transcoding; the AAC track is skipped and the video plays
  without sound. A stream with only AAC answers 415.
- **H.265 needs browser support.** Chrome/Edge (with a hardware decoder)
  and Safari play H.265 over WebRTC; Firefox and others do not. They get
  an error from the server (the stream has no other playable track), the
  same as RTSPtoWebRTC does for codecs a browser cannot play. Publish
  H.264 for every browser.
- **H.264 profile.** Browsers decode 4:2:0 only; encode without B-frames
  (`-bf 0 -pix_fmt yuv420p` in ffmpeg).
- **SRT.** MPEG-TS payload only. Caller and listener modes; no rendezvous.
  A listener takes one publisher at a time; a second publisher is
  rejected until the first leaves. Listeners must be configured in
  `config.json` (each on its own port), not via `POST /stream`.
- **Network.** WebRTC needs a UDP path between the browser and the server.
  Over the internet, behind NAT or in Docker you need STUN, often TURN, or
  `webrtc_port` forwarded on the router plus the public IP in
  `ice_candidates`.

## Development

```bash
go test -race -short ./...   # unit tests
go test -race ./...          # plus the WebRTC and SRT end-to-end tests
```

The end-to-end tests run a real pion WebRTC client against the server,
also over the single `webrtc_port`, UDP and TCP, and publish a real
H.264 + AAC MPEG-TS clip over SRT (gosrt over loopback) into a listener.

## License

MIT. Authors: [deepch](https://github.com/deepch) (streaming),
[vdalex25](https://github.com/vdalex25) (web).

## Local setup · Go 1.26.0+

Use a test source you control. Keep credentials outside the checkout. Run one server at a time. Start the listener before publishing an MPEG-TS stream over SRT.

```sh
git clone https://github.com/deepch/SRTtoWebRTC.git
cd SRTtoWebRTC
go run . -config config.json
```

### Local sample · [config.json](config.json)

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

Open the page below. Check the first keyframe, codec support and firewall rules if the player stays blank.

<http://127.0.0.1:8083/stream/player/live> · [API](doc/api.md) `GET /stream/codec/live`

Use H.264 with a short keyframe interval. For WebRTC, check ICE connectivity even when HTTP works.

### Docker Compose · Linux

Build the image locally. The Compose example uses host networking on Linux. Use a private network.

```sh
docker compose -f doc/compose.yaml up --build
```

In a container, loopback points to the container. For a source on the host, use a reachable address in a private copy of the configuration.

For bridge networking, set the following fields under server and advertise a reachable host address in ice_candidates. `webrtc_port=8443`.

```sh
docker build -t srttowebrtc:local .
docker run --rm -p 8083:8083 -p 8443:8443/udp -p 8443:8443/tcp -p 9000:9000/udp -v "$PWD/config.json:/app/config.json:ro" srttowebrtc:local
```

The UDP mapping for port 9000 is for listener mode. A caller opens an outbound connection instead.

### Verify the checkout

```sh
go test -short ./...
python3 .github/check_docs.py
```

Related projects · [RTSPtoWeb](https://github.com/deepch/RTSPtoWeb) · [RTSPtoWebRTC](https://github.com/deepch/RTSPtoWebRTC) · [vdk](https://github.com/deepch/vdk) · [MIT](LICENSE)
