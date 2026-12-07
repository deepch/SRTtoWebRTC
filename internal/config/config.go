// Package config loads the server settings and the list of SRT streams.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/deepch/vdk/format/srt"
)

// Config is the content of config.json.
type Config struct {
	Server  Server            `json:"server"`
	Streams map[string]Stream `json:"streams"`
}

// Server holds the HTTP and WebRTC settings.
type Server struct {
	// HTTPPort is the listen address, ":8083" or "127.0.0.1:8083".
	// A bare port such as "8083" is accepted too.
	HTTPPort string `json:"http_port"`
	// ICEServers are STUN/TURN URLs used by the server and sent to the player.
	ICEServers    []string `json:"ice_servers"`
	ICEUsername   string   `json:"ice_username"`
	ICECredential string   `json:"ice_credential"`
	// ICECandidates are public IPs announced as host candidates (1:1 NAT,
	// Docker bridge network, cloud VMs).
	ICECandidates []string `json:"ice_candidates"`
	// WebRTCPortMin and WebRTCPortMax limit the UDP ports used for media.
	WebRTCPortMin uint16 `json:"webrtc_port_min"`
	WebRTCPortMax uint16 `json:"webrtc_port_max"`
	// WebRTCPort puts every WebRTC peer on this one port, UDP and TCP
	// (ICE-TCP for networks that block UDP). One port to forward on a
	// router or publish from Docker. Excludes the min/max range.
	WebRTCPort uint16 `json:"webrtc_port"`
	// CrossOriginDomains lists origins allowed by CORS. Empty means any
	// origin, without credentials.
	CrossOriginDomains []string `json:"cross_origin_domains"`
}

// Stream describes one SRT source.
type Stream struct {
	// URL is srt://host:port?streamid=...&passphrase=...&latency=...;
	// mode=listener waits on :port for a publisher such as OBS or ffmpeg.
	URL          string `json:"url"`
	OnDemand     bool   `json:"on_demand"`
	DisableAudio bool   `json:"disable_audio"`
	Debug        bool   `json:"debug"`
	// MaxViewers limits the browsers watching at once; 0 is no limit.
	MaxViewers int `json:"max_viewers"`
}

// DefaultAddr is used when no listen address is configured.
const DefaultAddr = ":8083"

// Load reads and validates a JSON config file. Unknown keys are not an
// error, they are returned as warnings so a typo does not go unnoticed.
func Load(path string) (*Config, []string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	return Parse(data)
}

// Parse decodes and validates config JSON.
func Parse(data []byte) (*Config, []string, error) {
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, nil, fmt.Errorf("config: %w", err)
	}
	var warnings []string
	strict := json.NewDecoder(bytes.NewReader(data))
	strict.DisallowUnknownFields()
	if err := strict.Decode(&Config{}); err != nil {
		warnings = append(warnings, "config: "+err.Error())
	}
	if err := cfg.Normalize(); err != nil {
		return nil, warnings, err
	}
	return &cfg, warnings, nil
}

// Normalize fills defaults and checks the values.
func (c *Config) Normalize() error {
	c.Server.HTTPPort = NormalizeAddr(c.Server.HTTPPort)
	if c.Streams == nil {
		c.Streams = map[string]Stream{}
	}
	lo, hi := c.Server.WebRTCPortMin, c.Server.WebRTCPortMax
	if (lo == 0) != (hi == 0) || lo > hi || (lo != 0 && lo == hi) {
		return fmt.Errorf("config: webrtc_port_min (%d) and webrtc_port_max (%d) must be set together and min < max", lo, hi)
	}
	if c.Server.WebRTCPort != 0 && lo != 0 {
		return errors.New("config: set either webrtc_port or webrtc_port_min/webrtc_port_max, not both")
	}
	var errs []error
	listeners := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(c.Streams)) {
		s := c.Streams[name]
		if strings.TrimSpace(name) == "" {
			errs = append(errs, errors.New("config: stream with empty name"))
		}
		if strings.TrimSpace(s.URL) == "" {
			errs = append(errs, fmt.Errorf("config: stream %q has no url", name))
		} else if mode, err := Mode(s.URL); err != nil {
			errs = append(errs, fmt.Errorf("config: stream %q: %w", name, err))
		} else if mode == srt.ModeListener {
			// Two listeners cannot share a port.
			u, _ := url.Parse(s.URL)
			if other, ok := listeners[u.Port()]; ok {
				errs = append(errs, fmt.Errorf("config: streams %q and %q listen on the same port %s", other, name, u.Port()))
			}
			listeners[u.Port()] = name
		}
		if s.MaxViewers < 0 {
			errs = append(errs, fmt.Errorf("config: stream %q: max_viewers must not be negative", name))
		}
	}
	return errors.Join(errs...)
}

// NormalizeAddr turns "8083" into ":8083" and "" into DefaultAddr.
func NormalizeAddr(addr string) string {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return DefaultAddr
	}
	if !strings.Contains(addr, ":") {
		return ":" + addr
	}
	return addr
}

// ErrListener is returned for a listener URL where only a caller makes
// sense: POST /stream must not open ports on the server.
var ErrListener = errors.New("mode=listener is only allowed for streams in config.json")

// Mode checks an srt:// URL and returns its connection mode, srt.ModeCaller
// or srt.ModeListener, as format/srt reads the mode= key.
func Mode(rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("%s: not a URL", srt.RedactURL(rawURL))
	}
	if u.Scheme != "srt" {
		return "", fmt.Errorf("%s is not an srt:// URL", srt.RedactURL(rawURL))
	}
	if u.Host == "" || u.Port() == "" {
		return "", fmt.Errorf("%s: need host:port, or :port for a listener", srt.RedactURL(rawURL))
	}
	switch m := u.Query().Get("mode"); m {
	case "", srt.ModeCaller, "client":
		return srt.ModeCaller, nil
	case srt.ModeListener, "server":
		return srt.ModeListener, nil
	default:
		return "", fmt.Errorf("%s: mode %q, use caller or listener", srt.RedactURL(rawURL), m)
	}
}
