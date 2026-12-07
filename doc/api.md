# HTTP API

Signalling for your own player. The built-in player
([`web/static/js/app.js`](../web/static/js/app.js)) uses exactly these
endpoints; a complete browser example is in the
[guide](guide.md#your-own-player).

| Request | Answer |
|---|---|
| [`GET /stream/codec/{name}`](#get-streamcodecname) | tracks of a configured stream |
| [`POST /stream/receiver/{name}`](#post-streamreceivername) | SDP answer for a configured stream |
| [`POST /stream`](#post-stream) | tracks and SDP answer for any SRT URL (caller mode) |
| `GET /` | redirect to the first stream's player |
| `GET /stream/player/{name}` | player page; `?embed=1` for an `<iframe>` |
| `GET /grid` | all streams; `?streams=a,b` picks some |
| `GET /static/...` | CSS and JS of the pages |

## Flow

```mermaid
sequenceDiagram
    participant P as Your player
    participant S as srttowebrtc
    P->>S: GET /stream/codec/studio
    S-->>P: 200 [{"Type":"video"}]
    Note over P: RTCPeerConnection,<br/>addTransceiver per track (recvonly),<br/>createOffer, wait for ICE gathering
    P->>S: POST /stream/receiver/studio<br/>data=base64(offer.sdp)
    S-->>P: 200 base64(answer.sdp)
    Note over P: setRemoteDescription(answer)
    S-->>P: media over WebRTC
```

The codec request is optional when you already know the tracks, but it
also starts an on-demand stream and waits until it is ready, which makes
the offer step fast.

## GET /stream/codec/{name}

Starts the stream if it is on-demand and waits (up to 10 s) until its
codecs are known.

```bash
curl http://127.0.0.1:8083/stream/codec/studio
```

```json
[{"Type":"video"}]
```

One entry per track a browser can play, in the order the server adds them
to the answer. Add one `recvonly` transceiver per entry, in this order.
Tracks that need transcoding are left out; that includes AAC, the usual
audio of an MPEG-TS stream, so an SRT stream normally has one video track.

## POST /stream/receiver/{name}

Form field `data`: the browser's SDP offer, base64-encoded. The body of
the reply is the SDP answer, base64-encoded, `text/plain`.

```bash
curl -X POST http://127.0.0.1:8083/stream/receiver/studio \
     --data-urlencode "data=$(base64 < offer.sdp)"
```

```js
const res = await fetch('/stream/receiver/studio', {
  method: 'POST',
  body: new URLSearchParams({ data: btoa(pc.localDescription.sdp) }),
});
if (!res.ok) throw new Error(await res.text());
await pc.setRemoteDescription({ type: 'answer', sdp: atob(await res.text()) });
```

Send the offer after ICE gathering has finished (or after a short
timeout): the server does not accept trickled candidates. Its own
candidates are all in the answer.

## POST /stream

Plays any SRT URL without configuring it, in caller mode: the server
connects to the URL. `mode=listener` is refused with 400 here, so a
visitor cannot open ports on the server; listeners belong in
`config.json`. Form fields `url` and `sdp64` (the base64 offer). The reply
is JSON:

```bash
curl -X POST http://127.0.0.1:8083/stream \
     --data-urlencode "url=srt://192.168.1.10:9000?streamid=cam1&latency=200" \
     --data-urlencode "sdp64=$(base64 < offer.sdp)"
```

```json
{"tracks":["video"],"sdp64":"dj0wDQpvPS0g..."}
```

The stream is created on demand and forgotten when its last viewer
leaves. Because the client chooses the URL, the server will connect
wherever it is told: do not expose this endpoint on an untrusted network
without authentication in front.

Errors come back as JSON too: `{"error":"..."}`.

## Errors

Every error has a status code and a one-line reason in the body (plain
text for the first two endpoints, JSON for `POST /stream`). The player
shows the reason as is.

| Status | When | Example body |
|---|---|---|
| 400 | missing or invalid offer, missing or non-`srt://` `url`, `mode=listener` in `POST /stream` | `bad SDP offer` |
| 404 | no stream with this name | `stream not found` |
| 415 | no track a browser can play | `no WebRTC compatible track: need H264 video (H265 where the browser supports it); AAC audio is not sent` |
| 429 | `max_viewers` reached | `stream has the maximum number of viewers` |
| 502 | the SRT peer is unreachable, no publisher has connected to a listener yet, or no usable codecs arrived | `stream codecs are not ready: srt srt://10.0.0.5:9000: srt: dial 10.0.0.5:9000: connection timeout. server didn't respond` |
| 503 | the request was cancelled or the server is shutting down | `context canceled` |

## CORS

With `cross_origin_domains` empty, every origin may call the API, without
credentials (`Access-Control-Allow-Origin: *`). Listing origins allows
only those, with credentials, so a page on another domain can send
cookies or HTTP authentication through a reverse proxy:

```json
{ "server": { "cross_origin_domains": ["https://intranet.example.com"] } }
```

Preflight `OPTIONS` requests are answered with `204`.
