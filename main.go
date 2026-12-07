// SRTtoWebRTC plays SRT streams in a browser over WebRTC, without ffmpeg.
package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/pion/ice/v4"

	"github.com/deepch/vdk/av/relay"
	"github.com/deepch/vdk/format/srt"

	"github.com/deepch/SRTtoWebRTC/internal/config"
	"github.com/deepch/SRTtoWebRTC/internal/server"
)

//go:embed web
var webFS embed.FS

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stderr); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, args []string, stderr io.Writer) error {
	cfg, err := loadConfig(args, stderr)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	hub := relay.NewHub(ctx, relay.Options{
		Dial: dialer(ctx),
		Logf: logf,
	})
	for name, s := range cfg.Streams {
		if err := hub.Add(name, relay.Config{URL: s.URL, OnDemand: s.OnDemand, DisableAudio: s.DisableAudio, Debug: s.Debug, MaxViewers: s.MaxViewers}); err != nil {
			return err
		}
	}

	var udpMux ice.UDPMux
	var tcpMux ice.TCPMux
	if port := int(cfg.Server.WebRTCPort); port != 0 {
		u, t, err := server.ListenICE(port)
		if err != nil {
			return err
		}
		defer u.Close()
		defer t.Close()
		udpMux, tcpMux = u, t
		log.Printf("WebRTC on port %d (UDP and TCP)", port)
	}

	web, _ := fs.Sub(webFS, "web")
	srv, err := server.New(ctx, hub, server.Options{
		ICEUDPMux:     udpMux,
		ICETCPMux:     tcpMux,
		ICEServers:    cfg.Server.ICEServers,
		ICEUsername:   cfg.Server.ICEUsername,
		ICECredential: cfg.Server.ICECredential,
		ICECandidates: cfg.Server.ICECandidates,
		PortMin:       cfg.Server.WebRTCPortMin,
		PortMax:       cfg.Server.WebRTCPortMax,
		CORSOrigins:   cfg.Server.CrossOriginDomains,
		Web:           web,
	})
	if err != nil {
		return err
	}
	httpSrv := &http.Server{Addr: cfg.Server.HTTPPort, Handler: srv, ReadHeaderTimeout: 10 * time.Second}

	errc := make(chan error, 1)
	go func() { errc <- httpSrv.ListenAndServe() }()
	log.Printf("listening on %s, %d stream(s)", cfg.Server.HTTPPort, len(cfg.Streams))

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Print("shutting down")
	cancel()
	shutdownCtx, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	err = httpSrv.Shutdown(shutdownCtx)
	hub.Wait()
	return err
}

// logf logs relay events. A stream opened by URL is named by that URL, so
// its passphrase is hidden.
func logf(format string, args ...any) {
	for i, a := range args {
		if s, ok := a.(string); ok {
			args[i] = srt.RedactURL(s)
		}
	}
	log.Printf(format, args...)
}

// dialer is relay.DialSRT that gives up when ctx ends: a listener waiting
// for a publisher would otherwise hold the shutdown for up to 30 s.
func dialer(ctx context.Context) relay.Dialer {
	return func(cfg relay.Config) (relay.Source, error) {
		type result struct {
			src relay.Source
			err error
		}
		done := make(chan result, 1)
		go func() {
			src, err := relay.DialSRT(cfg)
			done <- result{src, err}
		}()
		select {
		case r := <-done:
			return r.src, r.err
		case <-ctx.Done():
			go func() {
				if r := <-done; r.src != nil {
					r.src.Close()
				}
			}()
			return nil, ctx.Err()
		}
	}
}

// loadConfig reads -config, or builds a config from flags when the default
// config.json does not exist.
func loadConfig(args []string, stderr io.Writer) (*config.Config, error) {
	fl := flag.NewFlagSet("srttowebrtc", flag.ContinueOnError)
	fl.SetOutput(stderr)
	path := fl.String("config", "config.json", "path to the config file")
	listen := fl.String("listen", config.DefaultAddr, "HTTP listen address, used without a config file")
	udpMin := fl.Uint("udp_min", 0, "lowest WebRTC UDP port, used without a config file")
	udpMax := fl.Uint("udp_max", 0, "highest WebRTC UDP port, used without a config file")
	iceServer := fl.String("ice_server", "", "STUN/TURN URL, used without a config file")
	if err := fl.Parse(args); err != nil {
		return nil, err
	}
	explicit := false
	fl.Visit(func(f *flag.Flag) { explicit = explicit || f.Name == "config" })

	cfg, warnings, err := config.Load(*path)
	for _, w := range warnings {
		log.Print(w)
	}
	switch {
	case err == nil:
		return cfg, nil
	case explicit || !errors.Is(err, fs.ErrNotExist):
		return nil, err
	}
	if *udpMin > 65535 || *udpMax > 65535 {
		return nil, fmt.Errorf("udp ports must be below 65536")
	}
	log.Printf("%s not found, using flags", *path)
	cfg = &config.Config{Server: config.Server{
		HTTPPort:      *listen,
		WebRTCPortMin: uint16(*udpMin),
		WebRTCPortMax: uint16(*udpMax),
	}}
	if *iceServer != "" {
		cfg.Server.ICEServers = []string{*iceServer}
	}
	return cfg, cfg.Normalize()
}
