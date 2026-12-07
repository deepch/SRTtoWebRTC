package source

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	gosrt "github.com/datarhei/gosrt"

	"github.com/deepch/vdk/av"
	"github.com/deepch/vdk/av/relay"
)

func TestMode(t *testing.T) {
	for in, want := range map[string]string{
		"srt://cam:9000":                       "caller",
		"srt://cam:9000?mode=caller":           "caller",
		"srt://cam:9000?mode=client":           "caller",
		"srt://:9000?mode=listener":            "listener",
		"srt://0.0.0.0:9000?mode=server":       "listener",
		"srt://cam:9000?streamid=a&latency=80": "caller",
	} {
		if got, err := Mode(in); err != nil || got != want {
			t.Errorf("Mode(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"rtsp://cam/1", "srt://cam", "srt://cam:9000?mode=rendezvous", "::"} {
		if _, err := Mode(in); err == nil {
			t.Errorf("Mode(%q): no error", in)
		}
	}
}

func TestRedact(t *testing.T) {
	got := Redact("srt://cam:9000?streamid=a&passphrase=topsecret123")
	if strings.Contains(got, "topsecret123") || !strings.Contains(got, "streamid=a") {
		t.Fatalf("Redact = %q", got)
	}
}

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
func publish(t *testing.T, addr, passphrase string, data []byte) <-chan error {
	t.Helper()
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

// TestListener is the OBS/ffmpeg case: the server listens, a publisher
// pushes H.264 + AAC in MPEG-TS, the relay source delivers frames and
// then the stop signal.
func TestListener(t *testing.T) {
	if testing.Short() {
		t.Skip("SRT over UDP loopback")
	}
	data, err := os.ReadFile("testdata/h264_aac.ts")
	if err != nil {
		t.Fatal(err)
	}
	port := freeUDPPort(t)
	const pass = "srt-to-webrtc-test"
	published := publish(t, fmt.Sprintf("127.0.0.1:%d", port), pass, data)
	url := fmt.Sprintf("srt://127.0.0.1:%d?mode=listener&streamid=live&passphrase=%s&latency=120", port, pass)
	src, err := Dial(context.Background(), relay.Config{URL: url})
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
	for {
		select {
		case pkt := <-src.Packets():
			if pkt.Idx == 0 {
				video++
				if pkt.IsKeyFrame {
					keys++
				}
			}
			continue
		case sig := <-src.Signals():
			if sig != relay.SignalStop {
				continue
			}
		case <-deadline:
			t.Fatal("no stop signal")
		}
		break
	}
	if video < 10 || keys == 0 {
		t.Fatalf("video packets %d, key frames %d", video, keys)
	}
	if err := <-published; err != nil {
		t.Fatal(err)
	}
}

// A listener still waiting for a publisher gives up when the server stops.
func TestDialCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	url := fmt.Sprintf("srt://127.0.0.1:%d?mode=listener", freeUDPPort(t))
	errc := make(chan error, 1)
	go func() {
		_, err := Dial(ctx, relay.Config{URL: url})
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
		t.Fatal("Dial did not return after cancel")
	}
}

func TestDialCallerRefused(t *testing.T) {
	if testing.Short() {
		t.Skip("SRT over UDP loopback")
	}
	url := fmt.Sprintf("srt://127.0.0.1:%d?passphrase=secret1234567", freeUDPPort(t))
	_, err := Dial(context.Background(), relay.Config{URL: url})
	if err == nil || strings.Contains(err.Error(), "secret1234567") {
		t.Fatalf("err = %v", err)
	}
}
