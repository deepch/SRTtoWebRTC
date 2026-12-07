package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	gosrt "github.com/datarhei/gosrt"

	"github.com/deepch/vdk/av"
	"github.com/deepch/vdk/av/relay"
)

func freeUDPPort(t *testing.T) int {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	return pc.LocalAddr().(*net.UDPAddr).Port
}

// publish plays the clip into addr like ffmpeg or OBS would: an SRT
// caller sending 7 TS packets per SRT packet. It retries until the
// listener is up.
func publish(addr, passphrase string, data []byte) <-chan error {
	done := make(chan error, 1)
	go func() {
		cfg := gosrt.DefaultConfig()
		cfg.StreamId = "live"
		cfg.Passphrase = passphrase
		var conn gosrt.Conn
		var err error
		for range 50 {
			if conn, err = gosrt.Dial("srt", addr, cfg); err == nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if err != nil {
			done <- err
			return
		}
		defer conn.Close()
		for i := 0; len(data) > 0; i++ {
			n := min(7*188, len(data))
			if _, err := conn.Write(data[:n]); err != nil {
				done <- err
				return
			}
			data = data[n:]
			if i%20 == 19 {
				time.Sleep(5 * time.Millisecond)
			}
		}
		// Let the receiver drain before the connection ends.
		time.Sleep(time.Second)
		done <- nil
	}()
	return done
}

// The OBS/ffmpeg case end to end: the server listens, a publisher pushes
// H.264 + AAC in MPEG-TS, the source delivers frames and then stops.
func TestSRTListener(t *testing.T) {
	if testing.Short() {
		t.Skip("SRT over UDP loopback")
	}
	data, err := os.ReadFile("testdata/h264_aac.ts")
	if err != nil {
		t.Fatal(err)
	}
	port := freeUDPPort(t)
	const pass = "srt-to-webrtc-test"
	published := publish(fmt.Sprintf("127.0.0.1:%d", port), pass, data)
	url := fmt.Sprintf("srt://127.0.0.1:%d?mode=listener&streamid=live&passphrase=%s&latency=120", port, pass)
	src, err := dialer(context.Background())(relay.Config{URL: url})
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	codecs := src.Codecs()
	if len(codecs) != 2 || codecs[0].Type() != av.H264 || codecs[1].Type() != av.AAC {
		t.Fatalf("codecs = %v", codecs)
	}
	var video, keys int
	deadline := time.After(10 * time.Second)
loop:
	for {
		select {
		case pkt := <-src.Packets():
			if pkt.Idx == 0 {
				video++
				if pkt.IsKeyFrame {
					keys++
				}
			}
		case sig := <-src.Signals():
			if sig == relay.SignalStop {
				break loop
			}
		case <-deadline:
			t.Fatal("no stop signal")
		}
	}
	if video < 10 || keys == 0 {
		t.Fatalf("video packets %d, key frames %d", video, keys)
	}
	if err := <-published; err != nil {
		t.Fatal(err)
	}
}

// A listener still waiting for a publisher gives up when the server stops.
func TestDialerCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	url := fmt.Sprintf("srt://127.0.0.1:%d?mode=listener", freeUDPPort(t))
	errc := make(chan error, 1)
	go func() {
		_, err := dialer(ctx)(relay.Config{URL: url})
		errc <- err
	}()
	time.Sleep(200 * time.Millisecond)
	cancel()
	select {
	case err := <-errc:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("dial did not return after cancel")
	}
}

// Streams opened by URL are named by the URL; logs must not show its
// passphrase.
func TestLogfRedacts(t *testing.T) {
	var buf strings.Builder
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	logf("stream %q: %v", "srt://cam:9000?passphrase=topsecret123&latency=200", errors.New("down"))
	if out := buf.String(); strings.Contains(out, "topsecret123") || !strings.Contains(out, "latency=200") || !strings.Contains(out, ": down") {
		t.Fatalf("log = %q", out)
	}
}
