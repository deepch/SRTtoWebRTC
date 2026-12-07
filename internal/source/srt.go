// Package source connects a relay stream to an SRT peer with the vdk
// format/srt client: MPEG-TS over SRT, demuxed into whole frames.
package source

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/deepch/vdk/av"
	"github.com/deepch/vdk/av/relay"
	"github.com/deepch/vdk/format/srt"
)

// SRT timeouts.
const (
	// DialTimeout bounds the handshake of a caller.
	DialTimeout = 3 * time.Second
	// ListenTimeout is how long a listener waits for a publisher before
	// the relay retries. It also bounds how long the port stays open
	// after an on-demand stream lost its last viewer.
	ListenTimeout = 30 * time.Second
	// ReadTimeout ends a session that sends nothing, and bounds the wait
	// for codec data (H.264 SPS/PPS) after the connection is up.
	ReadTimeout = 10 * time.Second
)

// Mode returns the connection mode of an srt:// URL: srt.ModeCaller or
// srt.ModeListener, as format/srt reads the mode= key.
func Mode(rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	if u.Scheme != "srt" {
		return "", fmt.Errorf("%s is not an srt:// URL", Redact(rawURL))
	}
	if u.Host == "" || u.Port() == "" {
		return "", fmt.Errorf("%s: need host:port, or :port for a listener", Redact(rawURL))
	}
	switch m := u.Query().Get("mode"); m {
	case "", srt.ModeCaller, "client":
		return srt.ModeCaller, nil
	case srt.ModeListener, "server":
		return srt.ModeListener, nil
	default:
		return "", fmt.Errorf("%s: mode %q, use caller or listener", Redact(rawURL), m)
	}
}

// Dialer returns the relay.Dialer for SRT streams. A dial still waiting
// (a listener without a publisher) is abandoned when ctx ends, so the
// server shuts down at once.
func Dialer(ctx context.Context) relay.Dialer {
	return func(cfg relay.Config) (relay.Source, error) {
		return Dial(ctx, cfg)
	}
}

// Dial connects (caller) or waits for a publisher (listener) and returns
// once the codecs are known.
func Dial(ctx context.Context, cfg relay.Config) (relay.Source, error) {
	mode, err := Mode(cfg.URL)
	if err != nil {
		return nil, err
	}
	opts := srt.SRTClientOptions{
		URL:              cfg.URL,
		DialTimeout:      DialTimeout,
		ReadWriteTimeout: ReadTimeout,
		DisableAudio:     cfg.DisableAudio,
		Debug:            cfg.Debug,
	}
	if mode == srt.ModeListener {
		opts.DialTimeout = ListenTimeout
	}
	type result struct {
		c   *srt.SRTClient
		err error
	}
	done := make(chan result, 1)
	go func() {
		c, err := srt.Dial(opts)
		done <- result{c, err}
	}()
	var r result
	select {
	case r = <-done:
	case <-ctx.Done():
		go func() {
			if r := <-done; r.c != nil {
				r.c.Close()
			}
		}()
		return nil, ctx.Err()
	}
	if r.err != nil {
		return nil, fmt.Errorf("srt %s: %w", Redact(cfg.URL), r.err)
	}
	s := &srtSource{
		c:       r.c,
		codecs:  r.c.CodecData,
		packets: make(chan *av.Packet, 64),
		signals: make(chan int, 4),
		done:    make(chan struct{}),
	}
	go s.read()
	return s, nil
}

// srtSource maps the format/srt client onto relay.Source. The signal
// values differ: format/srt uses the rtspv2 numbering.
type srtSource struct {
	c *srt.SRTClient

	mu     sync.Mutex
	codecs []av.CodecData

	packets chan *av.Packet
	signals chan int
	done    chan struct{}
	once    sync.Once
}

func (s *srtSource) read() {
	for {
		select {
		case <-s.done:
			return
		case sig := <-s.c.Signals:
			switch sig {
			case srt.SignalCodecUpdate:
				codecs, _ := s.c.Streams()
				s.mu.Lock()
				s.codecs = codecs
				s.mu.Unlock()
				s.signal(relay.SignalCodecUpdate)
			case srt.SignalStreamRTPStop:
				// Packets queued before the end are still delivered.
				for {
					select {
					case pkt := <-s.c.OutgoingPacketQueue:
						if !s.send(pkt) {
							return
						}
						continue
					default:
					}
					break
				}
				s.signal(relay.SignalStop)
				return
			}
		case pkt := <-s.c.OutgoingPacketQueue:
			if !s.send(pkt) {
				return
			}
		}
	}
}

func (s *srtSource) send(pkt *av.Packet) bool {
	select {
	case s.packets <- pkt:
		return true
	case <-s.done:
		return false
	}
}

func (s *srtSource) signal(sig int) {
	select {
	case s.signals <- sig:
	case <-s.done:
	}
}

func (s *srtSource) Codecs() []av.CodecData {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.codecs)
}

func (s *srtSource) Packets() <-chan *av.Packet { return s.packets }
func (s *srtSource) Signals() <-chan int        { return s.signals }

// Close ends the connection, and the listener in listener mode, so the
// port is free for the next session.
func (s *srtSource) Close() {
	s.once.Do(func() {
		close(s.done)
		s.c.Close()
	})
}

// Redact hides the passphrase of an SRT URL for logs and errors.
func Redact(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "srt URL"
	}
	q := u.Query()
	if q.Has("passphrase") {
		q.Set("passphrase", "xxxxx")
		u.RawQuery = q.Encode()
	}
	return u.Redacted()
}

// ErrListener is returned for a listener URL where only a caller makes
// sense: POST /stream must not open ports on the server.
var ErrListener = errors.New("mode=listener is only allowed for streams in config.json")
