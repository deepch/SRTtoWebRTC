# User guide

Everything needed to run SRTtoWebRTC: install, publish from OBS or
ffmpeg, configure for your network, use the web UI, embed a stream in
your own page and fix common problems. How it works inside is in
[architecture.md](architecture.md), the HTTP endpoints in [api.md](api.md).

- [Install](#install)
- [First run with ffmpeg](#first-run-with-ffmpeg)
- [SRT URLs](#srt-urls)
- [Publishing from OBS, ffmpeg and encoders](#publishing-from-obs-ffmpeg-and-encoders)
- [Configuration recipes](#configuration-recipes)
- [The web UI](#the-web-ui)
- [Embedding a stream](#embedding-a-stream)
- [Running in production](#running-in-production)
- [Troubleshooting](#troubleshooting)

## Install

### From source

Go 1.26 or newer, the official toolchain (gccgo does not work).

```bash
git clone https://github.com/deepch/SRTtoWebRTC
cd SRTtoWebRTC
go run .                      # uses ./config.json
```

The web UI is embedded, so the built binary runs from any directory and
needs nothing next to it:

```bash
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o srttowebrtc .
./srttowebrtc -config /etc/srttowebrtc/config.json
```

Cross-compile for a Raspberry Pi, a NAS or Windows the usual Go way:

```bash
GOOS=linux   GOARCH=arm64 CGO_ENABLED=0 go build -o srttowebrtc-arm64 .
GOOS=linux   GOARCH=arm   GOARM=7 CGO_ENABLED=0 go build -o srttowebrtc-armv7 .
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o srttowebrtc.exe .
```

On Windows `build.cmd` builds both `windows/386` and `windows/amd64`.

### Docker

```bash
docker build -t srttowebrtc .
docker run -d --name srttowebrtc --network host \
  -v $PWD/config.json:/app/config.json srttowebrtc
```

`--network host` is the simplest choice: WebRTC picks UDP ports at
runtime, and SRT listeners open the ports in `config.json`. With a bridge
network, put all peers on one port and publish the SRT listener ports
too:

```json
{
  "server": { "http_port": ":8083", "webrtc_port": 8443, "ice_candidates": ["192.168.1.20"] },
  "streams": { "live": { "url": "srt://0.0.0.0:9000?mode=listener&latency=200" } }
}
```

```bash
docker run -d --name srttowebrtc \
  -p 8083:8083 -p 8443:8443/udp -p 8443:8443/tcp -p 9000:9000/udp \
  -v $PWD/config.json:/app/config.json srttowebrtc
```

`ice_candidates` is the address browsers can reach: the Docker host's LAN
IP, or the public IP when watching from the internet. SRT is UDP: publish
listener ports with `/udp`.

Docker Compose: [`docker-compose.yml`](../docker-compose.yml) in the
repository uses host networking and has the bridge variant in comments.

### Without a config file

When `config.json` does not exist (and `-config` is not given), the server
starts from flags with no configured streams; any SRT URL can still be
played in caller mode from the URL bar.

```bash
./srttowebrtc -listen :8083 -udp_min 50000 -udp_max 50100 -ice_server stun:stun.l.google.com:19302
```

## First run with ffmpeg

The shipped `config.json` has one always-on stream, `live`, that listens
on UDP port 9000. Start the server and publish a test pattern into it:

```bash
go run . &
ffmpeg -re -f lavfi -i testsrc2=size=1280x720:rate=30 -f lavfi -i sine=frequency=440 \
  -c:v libx264 -preset veryfast -tune zerolatency -bf 0 -g 60 -pix_fmt yuv420p \
  -c:a aac -f mpegts "srt://127.0.0.1:9000?latency=200000&pkt_size=1316"
```

Open <http://127.0.0.1:8083>. The AAC audio is carried in the transport
stream but not sent to the browser (see [Limitations](../README.md#limitations)).

Note that ffmpeg takes `latency` in **microseconds**; the server's URL
takes milliseconds, like `srt-live-transmit`.

## SRT URLs

```
srt://host:port?streamid=...&passphrase=...&latency=...&mode=caller|listener
```

| Key | Meaning |
|---|---|
| `mode` | `caller` (default): the server connects to `host:port`. `listener`: the server listens on `host:port` (`0.0.0.0:9000`, or `:9000`) and takes the first publisher |
| `streamid` | caller: sent to the peer, which often uses it to pick a stream (`read:cam1`, `#!::r=live/cam1,m=request`). Listener: only a publisher with exactly this stream id is accepted; empty accepts any |
| `passphrase` | AES encryption, 10 to 79 characters. A listener with a passphrase rejects unencrypted publishers and the other way round |
| `pbkeylen` | key length with a passphrase: 16, 24 or 32 |
| `latency` | receive latency in milliseconds (default 120). Raise it on lossy or long-distance links |
| `conntimeo` | caller handshake timeout in milliseconds |

Other keys of `srt-live-transmit` (as read by
[gosrt](https://github.com/datarhei/gosrt)) work too. Percent-encode
special characters in values: `&` → `%26`, `#` → `%23`, `=` → `%3D`.
Passphrases are hidden in logs and in the player title.

**Which mode?** Use `listener` when the source pushes to you: OBS,
ffmpeg, a hardware encoder, a phone app. Use `caller` when the source
waits for you to connect: an SRT server (`srt-live-transmit`, SRS,
mediamtx, Nimble, Wowza), a gateway or an encoder set to listener mode.

A listener accepts **one** publisher at a time; another one is rejected
until the first disconnects. Every listener needs its own port. Two
streams in `config.json` cannot listen on the same port.

## Publishing from OBS, ffmpeg and encoders

The examples publish to a server at `192.168.1.20` with this stream:

```json
{ "streams": { "studio": { "url": "srt://0.0.0.0:9000?mode=listener&streamid=studio&passphrase=change-me-please&latency=200" } } }
```

**OBS Studio.** *Settings → Stream*: Service *Custom…*, Server
`srt://192.168.1.20:9000?streamid=studio&passphrase=change-me-please&latency=200000`,
Stream Key empty. *Settings → Output → Streaming*: encoder x264 (or a
hardware H.264 encoder), keyframe interval 1–2 s, profile *main* or
*baseline*, tune *zerolatency*. OBS sends AAC audio, which is not played
(the video is).

**ffmpeg** from a file, a capture device or another stream:

```bash
ffmpeg -re -i input.mp4 -c:v libx264 -preset veryfast -tune zerolatency -bf 0 -g 50 -pix_fmt yuv420p \
  -c:a aac -f mpegts "srt://192.168.1.20:9000?streamid=studio&passphrase=change-me-please&latency=200000&pkt_size=1316"
```

Already H.264? Copy it, no re-encoding: `-c:v copy -c:a copy -f mpegts ...`.

**Hardware encoders and apps** (Haivision, Magewell, Teradek, Larix
Broadcaster, vMix and so on): output *SRT*, mode *caller*, destination
`192.168.1.20` port `9000`, the same stream id, passphrase and latency,
container MPEG-TS, video H.264.

**Pulling from an SRT server** (caller mode). With ffmpeg or
`srt-live-transmit` as the listener:

```bash
ffmpeg -re -i input.mp4 -c copy -f mpegts "srt://0.0.0.0:9001?mode=listener&latency=200000&pkt_size=1316"
# or: srt-live-transmit udp://:5000 "srt://:9001?mode=listener&latency=200"
```

```json
{ "streams": { "remote": { "url": "srt://10.0.0.5:9001?latency=200" } } }
```

## Configuration recipes

The full key reference is in the [README](../README.md#configuration).

### Studio and remote sources

```json
{
  "server": { "http_port": ":8083" },
  "streams": {
    "studio": { "url": "srt://0.0.0.0:9000?mode=listener&streamid=studio&passphrase=change-me-please&latency=200" },
    "stage":  { "url": "srt://0.0.0.0:9001?mode=listener&latency=200" },
    "remote": { "url": "srt://10.0.0.5:9001?streamid=read:cam1&latency=500", "on_demand": true }
  }
}
```

`studio` and `stage` wait for OBS or an encoder on their own ports and
open instantly once something is published. `remote` connects to an SRT
server only while someone watches.

Keep listeners always-on (`on_demand: false`, the default): an on-demand
listener opens its port only while somebody watches, so a publisher
cannot connect in advance.

### Watching from the internet

1. Forward TCP 8083 (the page) and UDP+TCP 8443 (media) on the router to
   the server; forward the UDP listener ports too if publishers are
   outside. Better: put the page behind a reverse proxy with TLS and a
   password, see [below](#behind-a-reverse-proxy).
2. Configure the one media port and the public address:

```json
{
  "server": {
    "http_port": ":8083",
    "webrtc_port": 8443,
    "ice_candidates": ["203.0.113.7"]
  }
}
```

With a dynamic public IP, use a TURN server instead, or update
`ice_candidates` when it changes. Protect listeners reachable from the
internet with a `passphrase` and a `streamid`.

### Mobile networks and strict firewalls

Some carriers and offices allow neither inbound UDP nor arbitrary TCP.
Run a TURN server ([coturn](https://github.com/coturn/coturn)) reachable
on 443 and add it:

```json
{
  "server": {
    "ice_servers": ["stun:turn.example.com:3478", "turn:turn.example.com:443?transport=tcp"],
    "ice_username": "viewer",
    "ice_credential": "long-random-password"
  }
}
```

The same servers are sent to the player, so the TURN server only has to
be configured here.

### Many viewers on a weak uplink

Each viewer receives its own copy of the stream. Limit the busiest
streams, and publish them at a bitrate the uplink can carry several
times:

```json
{
  "streams": {
    "lobby": {
      "url": "srt://0.0.0.0:9002?mode=listener&latency=200",
      "max_viewers": 5
    }
  }
}
```

The sixth browser gets `429` and the player says *Too many viewers*.

### Skipping the audio

```json
{ "streams": { "studio": { "url": "srt://...", "disable_audio": true } } }
```

The AAC track of the transport stream is not even demuxed. Browsers do
not get AAC over WebRTC either way, so this only saves a little CPU.

## The web UI

<p align="center">
  <img src="img/desktop-player.jpg" alt="Player with the stream list" width="100%">
</p>

**Player** (`/stream/player/{name}`, and `/` redirects to the first
stream). The stream list is on the left (a scrolling row on phones). The
badge shows `CONNECTING`, `LIVE` or `OFFLINE`; under the picture are the
resolution, the tracks, the bitrate and the ICE state. Hovering the
picture shows three buttons: save a snapshot (PNG, taken in the browser),
picture-in-picture and fullscreen. *Connection log* lists every step of
the connection, useful when something fails.

The URL bar plays any SRT URL in caller mode without adding it to the
config (press `/` to focus it). Such streams are on-demand and forgotten
when closed. `mode=listener` is refused there: listeners are configured
in `config.json` only.

<p align="center">
  <img src="img/desktop-grid.jpg" alt="All streams on one page" width="100%">
</p>

**Grid** (`/grid`, the *All streams* link). Every stream at once, two per
row on laptops, three on large screens. `/grid?streams=studio,stage`
shows only those. Each tile is an independent player; *Open* goes to the
full player.

<p align="center">
  <img src="img/mobile-player.jpg" alt="Player on a phone" width="32%">
  &nbsp;
  <img src="img/mobile-grid.jpg" alt="Grid on a phone" width="32%">
</p>

**Phones.** The layout collapses to one column. The player buttons are
always visible (there is no hover), and the video plays inline, muted, so
mobile browsers allow autoplay.

<p align="center">
  <img src="img/desktop-error.jpg" alt="The player showing a stream error" width="100%">
</p>

**Errors** are shown in the player with the server's message (here: an
SRT source that carries only AAC audio, which a browser cannot play over
WebRTC). The player retries every 3 seconds;
*Retry now* skips the wait.

## Embedding a stream

### An iframe

The bare player, without header, list and log:

```html
<iframe src="http://192.168.1.20:8083/stream/player/studio?embed=1"
        style="width: 640px; aspect-ratio: 16 / 9; border: 0"
        allow="autoplay; fullscreen; picture-in-picture"></iframe>
```

### Your own player

A minimal page that plays a stream with the [HTTP API](api.md). Serve it
from another origin by listing that origin in `cross_origin_domains`.

```html
<video id="v" autoplay muted playsinline controls></video>
<script>
const server = 'http://192.168.1.20:8083';
const name = 'studio';

async function play() {
  // 1. Which tracks does the stream have?
  const tracks = await (await fetch(`${server}/stream/codec/${name}`)).json();

  // 2. Receive-only peer with one transceiver per track.
  const pc = new RTCPeerConnection();
  for (const t of tracks) pc.addTransceiver(t.Type, { direction: 'recvonly' });
  pc.ontrack = (e) => {
    const v = document.getElementById('v');
    v.srcObject ??= new MediaStream();
    v.srcObject.addTrack(e.track);
  };

  // 3. Offer, wait for ICE gathering, send it base64-encoded.
  await pc.setLocalDescription(await pc.createOffer());
  await new Promise((ok) => {
    if (pc.iceGatheringState === 'complete') return ok();
    pc.onicegatheringstatechange = () => pc.iceGatheringState === 'complete' && ok();
    setTimeout(ok, 2000);
  });
  const res = await fetch(`${server}/stream/receiver/${name}`, {
    method: 'POST',
    body: new URLSearchParams({ data: btoa(pc.localDescription.sdp) }),
  });
  if (!res.ok) throw new Error(`${res.status}: ${await res.text()}`);

  // 4. Apply the answer; media starts flowing.
  await pc.setRemoteDescription({ type: 'answer', sdp: atob(await res.text()) });
}
play().catch(console.error);
</script>
```

[`web/static/js/app.js`](../web/static/js/app.js) is the full version with
retries, statistics and error display.

## Running in production

### systemd

```ini
# /etc/systemd/system/srttowebrtc.service
[Unit]
Description=SRTtoWebRTC
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=/usr/local/bin/srttowebrtc -config /etc/srttowebrtc/config.json
Restart=always
RestartSec=2
DynamicUser=yes
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes

[Install]
WantedBy=multi-user.target
```

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now srttowebrtc
journalctl -u srttowebrtc -f
```

The server shuts down cleanly on `SIGINT`/`SIGTERM`: it stops accepting
requests, closes the peers and the SRT sessions (and listener ports)
within 5 seconds.

### Behind a reverse proxy

SRTtoWebRTC has no user accounts. To publish it, put it behind a proxy
that adds TLS and authentication, and keep `http_port` on localhost. Only
signalling goes through the proxy; media still uses `webrtc_port`.

```nginx
server {
    listen 443 ssl;
    server_name live.example.com;
    ssl_certificate     /etc/letsencrypt/live/live.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/live.example.com/privkey.pem;

    auth_basic           "Streams";
    auth_basic_user_file /etc/nginx/live.htpasswd;

    location / {
        proxy_pass http://127.0.0.1:8083;
        proxy_set_header Host $host;
    }
}
```

Caddy does the same in three lines:

```
live.example.com {
    basicauth { admin <bcrypt-hash> }
    reverse_proxy 127.0.0.1:8083
}
```

`POST /stream` connects to any URL a client sends. Behind a proxy with
authentication that is fine; never expose it on an untrusted network
without one.

## Troubleshooting

Open *Connection log* under the player first: it shows which step
failed. Set `"debug": true` on a stream to log the SRT connection and the
codecs found in the transport stream.

| Symptom | Cause | Fix |
|---|---|---|
| `502` *... srt: dial ...: connection timeout* | caller: wrong IP or port, nothing listening there, UDP blocked | check with `ffprobe "srt://host:port?..."` from the server |
| `502` *... no caller on ... within 30s* | listener: nobody published yet | start OBS/ffmpeg; check the port, firewall (UDP) and `streamid` |
| publisher says *rejected* / *connection rejected* | `streamid` or `passphrase` differs, or the listener already has a publisher | use the same values; one publisher per listener |
| `502` *... no supported stream in the transport stream* | no H.264/H.265/AAC in the TS, or no SPS/PPS within 10 s | publish H.264 in MPEG-TS; repeat SPS/PPS on key frames (x264 does) |
| `415` *no WebRTC compatible track* | only AAC audio, or H.265 to a browser without it | publish H.264 video |
| `429` *Too many viewers* | `max_viewers` reached | raise the limit or lower the bitrate |
| ICE state stays `checking`, then `failed` | no network path for media | LAN: firewall on the server; internet: `webrtc_port` + `ice_candidates`, or TURN |
| works on the LAN, not over the internet or ngrok | media does not go through HTTP tunnels | see [Watching from the internet](#watching-from-the-internet) |
| black picture | browser cannot decode the profile (4:4:4, 10-bit) | H.264 Main/High 4:2:0; ffmpeg: `-pix_fmt yuv420p` |
| stutter, frames out of order | B-frames | ffmpeg: `-bf 0`; OBS: profile *baseline* or tune *zerolatency* |
| long wait before the first picture | long GOP, or an on-demand stream | keyframe interval of 1–2 s; `on_demand: false` |
| H.265 plays in Chrome or Safari, not in Firefox | Firefox has no H.265 over WebRTC | publish H.264 |
| picture freezes on a bad network | packets lost beyond the SRT latency | raise `latency` on both ends |

Still stuck? Open an issue with the *Connection log*, the server log
(with `debug`), and the publisher and its settings.
