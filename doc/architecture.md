# Architecture

How SRTtoWebRTC turns one SRT session per stream into any number of
WebRTC peers, and why it is built this way. For setup see the
[guide](guide.md), for the HTTP endpoints the [API reference](api.md).

- [The big picture](#the-big-picture)
- [Packages](#packages)
- [Starting playback](#starting-playback)
- [Stream lifecycle](#stream-lifecycle)
- [Fan-out and the GOP cache](#fan-out-and-the-gop-cache)
- [A viewer's life](#a-viewers-life)
- [Network paths](#network-paths)
- [Timeouts](#timeouts)
- [Design rules](#design-rules)

## The big picture

```mermaid
flowchart LR
    subgraph cams["SRT sources"]
        direction TB
        c1["OBS, ffmpeg, encoder<br/>publishing to us<br/>(mode=listener)"]
        c2["SRT server, gateway,<br/>srt-live-transmit<br/>(mode=caller)"]
    end

    subgraph srv["srttowebrtc: one Go binary"]
        direction LR
        hub["relay.Hub<br/>one SRT session<br/>per stream"]
        q[("GOP cache<br/>vdk av/pubsub")]
        mux1["viewer +<br/>webrtcv4 muxer"]
        mux2["viewer +<br/>webrtcv4 muxer"]
        mux3["viewer +<br/>webrtcv4 muxer"]
        hub --> q
        q --> mux1
        q --> mux2
        q --> mux3
    end

    subgraph browsers["Browsers"]
        direction TB
        b1["desktop"]
        b2["phone"]
        b3["iframe in<br/>your page"]
    end

    c1 -- "SRT caller → us" --> hub
    hub -- "SRT caller → them" --> c2
    mux1 -- "SRTP" --> b1
    mux2 -- "SRTP" --> b2
    mux3 -- "SRTP" --> b3
```

Signalling (the SDP offer and answer) goes over the HTTP port, see
[Starting playback](#starting-playback). The server never decodes or
re-encodes video. The MPEG-TS that arrives over SRT is demuxed into whole
frames (access units), kept in a small per-stream buffer and packetized
into RTP again for every browser. CPU use is
dominated by SRTP encryption, which is per viewer.

## Packages

```mermaid
flowchart TD
    main["main.go<br/>flags, signals, wiring"]
    config["internal/config<br/>config.json: parse, defaults, validation"]
    source["internal/source<br/>SRT source for av/relay"]
    server["internal/server<br/>pages, signalling API, CORS, Forward"]
    web["web/<br/>templates, app.js, Tailwind CSS<br/>(embedded with go:embed)"]

    subgraph vdk["github.com/deepch/vdk"]
        stream["av/relay<br/>Hub, Stream, Viewer"]
        srt["format/srt<br/>SRT caller/listener (gosrt),<br/>MPEG-TS demuxer"]
        pubsub["av/pubsub<br/>GOP-aware packet queue"]
        webrtc["format/webrtcv4<br/>pion/webrtc v4 muxer"]
        codec["codec/h264parser, h265parser"]
    end

    main --> config
    main --> stream
    main --> source
    config --> source
    source --> stream
    source --> srt
    main --> server
    server --> stream
    server --> web
    server --> webrtc
    stream --> pubsub
    srt --> codec
    webrtc --> codec
```

| Package | Owns | Does not know about |
|---|---|---|
| `internal/config` | the JSON file, defaults, validation (srt:// URLs, one listener per port), unknown-key warnings | streams, HTTP |
| `internal/source` | dialing or listening with vdk `format/srt`, mapping it onto `relay.Source`, passphrase redaction | WebRTC, HTTP |
| vdk `av/relay` | sessions, reconnects, on-demand start and stop, the GOP cache, viewers | SRT, WebRTC, HTTP |
| `internal/server` | routes, templates, CORS, one muxer per peer, the viewer limit | SRT |
| `main.go` | flags, the single-port ICE listener, graceful shutdown | — |

`av/relay` hands out `av.Packet`s and `av.CodecData`; any muxer that
accepts them could replace WebRTC, and any source that implements
`relay.Source` could replace SRT. RTSPtoWebRTC uses the same package with
its built-in RTSP source; this project only plugs in a different `Dial`.

## Starting playback

What happens between opening `/stream/player/studio` and the first
picture:

```mermaid
sequenceDiagram
    autonumber
    participant B as Browser (app.js)
    participant S as HTTP server
    participant H as relay.Hub
    participant C as SRT peer
    participant M as webrtcv4 muxer

    B->>S: GET /stream/codec/studio
    S->>H: Codecs(studio)
    alt on-demand stream, not running
        H->>C: SRT handshake (caller), or wait for a publisher (listener)
        C-->>H: MPEG-TS: PAT, PMT, PES
    end
    H-->>S: H.264 (SPS+PPS known), AAC
    S-->>B: [{"Type":"video"}] (AAC needs transcoding, left out)

    B->>B: one recvonly transceiver per track,<br/>createOffer, gather ICE
    B->>S: POST /stream/receiver/studio (data = base64 offer)
    S->>M: NewMuxer, WriteHeader(codecs, offer)
    M-->>S: answer (host candidates within 1 s)
    S-->>B: base64 answer
    B->>M: ICE checks, DTLS handshake
    M-->>S: Connected
    S->>H: Subscribe viewer
    H-->>M: cached GOP from the last key frame, then live packets
    M-->>B: SRTP: key frame first
    B->>B: first frame on screen
```

Two choices keep the first frame fast:

1. **The answer does not wait for slow ICE gathering.** The muxer returns
   after the host candidates (and any STUN results that came within 1 s).
2. **The viewer is subscribed only after the peer is connected**, and an
   always-on stream starts it at the newest cached key frame. The browser
   gets a decodable picture in its first packets instead of waiting up to a
   whole GOP.

## Stream lifecycle

Each configured stream has one worker goroutine. `on_demand` decides when
it runs.

```mermaid
stateDiagram-v2
    [*] --> Idle: on_demand true
    [*] --> Connecting: on_demand false

    Idle --> Connecting: first viewer asks for codecs
    Connecting --> Running: SRT connected,<br/>SPS/PPS known
    Connecting --> Waiting: dial failed, no publisher<br/>within 30 s, or no codecs
    Waiting --> Connecting: after 1 s

    Running --> Waiting: EOF, error, or<br/>no packets for 20 s
    Running --> Draining: last viewer left<br/>(on-demand only)
    Draining --> Running: a viewer came back
    Draining --> Idle: no viewers for 20 s

    Idle --> [*]: stream opened by POST /stream<br/>is forgotten
```

- An **always-on** stream (`on_demand: false`) connects at start-up,
  reconnects forever and keeps the last GOP in memory, so a viewer sees
  a picture at once.
- An **on-demand** stream (`on_demand: true`) costs nothing while nobody
  watches. The first viewer waits for the SRT handshake and the next key
  frame. With `mode=listener` the port is open only while the stream
  runs, so a publisher can connect only while somebody watches; use an
  always-on stream for OBS and similar publishers.
- A stream opened by URL (`POST /stream`) is on-demand and is removed when
  idle, so arbitrary URLs do not accumulate.

## Fan-out and the GOP cache

```mermaid
flowchart LR
    src["SRT source<br/>whole frames"] --> W["stream worker"]
    W --> Q[("pubsub.Queue<br/>starts at a key frame<br/>max 1024 packets")]

    Q --> c1["cursor A<br/>at newest key frame"]
    Q --> c2["cursor B<br/>live"]
    Q --> c3["cursor C<br/>fell behind"]

    c1 --> p1["peer A"]
    c2 --> p2["peer B"]
    c3 -. "skips to the next<br/>key frame" .-> p3["peer C"]
```

- The worker writes every packet once into a `vdk av/pubsub` queue; each
  viewer reads it with its own cursor. Writing never waits for a viewer,
  so a slow browser cannot stall the source or the other viewers.
- The queue always begins at a key frame and holds the current GOP. A new
  viewer of an always-on stream starts there; if that key frame is older
  than 3 s the viewer starts at the next one instead, so it does not get a
  long burst that keeps it behind live.
- A viewer whose cursor is overtaken loses packets and resumes at the next
  key frame. It never decodes a picture with missing references, which is
  what makes green or smeared frames.

## A viewer's life

```mermaid
flowchart TD
    start(["POST /stream/receiver/name"]) --> lim{"max_viewers<br/>reached?"}
    lim -- yes --> r429["429 Too Many Requests"]
    lim -- no --> ans["muxer answers the offer"]
    ans --> conn{"peer connected<br/>within 30 s?"}
    conn -- no --> close
    conn -- yes --> sub["subscribe at a key frame"]
    sub --> fwd["Forward: copy packets<br/>skip tracks the browser<br/>cannot play"]
    fwd --> why{"stops when"}
    why --> e1["browser closed the peer"]
    why --> e2["no packet for 30 s"]
    why --> e3["source changed its track layout"]
    why --> e4["server shutdown"]
    e1 & e2 & e3 & e4 --> close["close muxer,<br/>release viewer slot"]
```

When the source only changes its parameter sets (new SPS/PPS after a
resolution change), they are handed to the muxer and the peer continues.
If the set of tracks changes, the peer is closed and the player
reconnects, which negotiates again.

## Network paths

WebRTC media does not go through the HTTP port. Pick the setup that
matches where the browsers are:

```mermaid
flowchart LR
    subgraph lan["Same LAN"]
        b1["browser"] -- "UDP, random port" --> s1["server"]
    end
```

```mermaid
flowchart LR
    subgraph inet["Internet, one forwarded port"]
        b2["browser"] -- "UDP or TCP 8443" --> nat["router<br/>forwards 8443"] --> s2["server<br/>webrtc_port: 8443<br/>ice_candidates: public IP"]
    end
```

```mermaid
flowchart LR
    subgraph relay["Strict networks"]
        b3["browser"] -- "TURN (UDP, TCP, TLS)" --> t["TURN server"] -- "UDP" --> s3["server<br/>ice_servers: turn:..."]
    end
```

- **LAN.** Nothing to configure. The server announces its interface
  addresses and the browser connects to one of them.
- **One port.** `webrtc_port` serves every peer on one UDP port and the
  same TCP port (ICE-TCP, for networks that block UDP). Forward that port
  and announce the public IP with `ice_candidates`. This is also the
  easiest Docker setup.
- **TURN.** For mobile carriers and corporate networks that allow neither.
  The TURN server in `ice_servers` is used by the server and sent to the
  player, so the browser uses it too.

HTTP tunnels such as ngrok or Cloudflare Tunnel carry the signalling, not
the media.

## Timeouts

| What | Value | Where |
|---|---|---|
| SRT handshake as a caller | 3 s | `internal/source.DialTimeout` |
| listener waits for a publisher, then listens again | 30 s | `internal/source.ListenTimeout` |
| SRT read; wait for SPS/PPS after connecting | 10 s | `internal/source.ReadTimeout` |
| reconnect after a failure | 1 s | `relay.Options.RetryDelay` |
| source silent, reconnect | 20 s | `relay.Options.PacketTimeout` |
| on-demand stream idle, disconnect | 20 s | `relay.Options.IdleTimeout` |
| a viewer waits for codecs | 10 s | `relay.Options.CodecTimeout` |
| answer waits for ICE candidates | 1 s | vdk `webrtcv4.DefaultGatherTimeout` |
| peer must connect | 30 s | vdk `webrtcv4.Options.ConnectTimeout` |
| viewer gets no packets, close | 30 s | `server.Options.NoPacketTimeout` |
| player retries after an error | 3 s | `web/static/js/app.js` |

## Design rules

- **No transcoding, no cgo.** The binary is static (`CGO_ENABLED=0`) and
  cross-compiles everywhere Go does. Codecs a browser cannot play are
  reported (415) instead of converted.
- **The source is never slowed down by a viewer.** Fan-out is a ring
  buffer with independent cursors; nothing on the hot path blocks on a
  peer.
- **Errors reach the user.** Every failure has an HTTP status and a
  message that the player shows: 404, 415, 429, 502 with the SRT
  error.
- **Small on purpose.** Recording, snapshots on the server, HLS, user
  accounts and the like belong to
  [RTSPtoWeb](https://github.com/deepch/RTSPtoWeb), a media server or a
  reverse proxy.
