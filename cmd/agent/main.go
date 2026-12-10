// Command agent runs on each VPN node and applies the peers the API says
// should exist (IMPLEMENTATION.md, Step 5). It needs Linux and CAP_NET_ADMIN.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/xiinthanh/singleton-vpn/internal/wg"
)

func main() {
	if err := run(); err != nil {
		slog.Error("agent stopped", "err", err)
		os.Exit(1)
	}
}

type config struct {
	apiURL    string
	token     string
	iface     string
	statePath string
	interval  time.Duration
}

func loadConfig() (config, error) {
	c := config{
		apiURL:    envOr("API_URL", "http://127.0.0.1:8080"),
		token:     os.Getenv("AGENT_TOKEN"),
		iface:     envOr("WG_INTERFACE", "wg0"),
		statePath: os.Getenv("STATE_FILE"),
		interval:  30 * time.Second,
	}
	if c.token == "" {
		return c, errors.New("AGENT_TOKEN is not set")
	}
	u, err := url.Parse(c.apiURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return c, fmt.Errorf("API_URL %q must be an http(s) URL", c.apiURL)
	}
	if c.statePath == "" {
		// systemd sets STATE_DIRECTORY from StateDirectory=vpn-agent.
		c.statePath = filepath.Join(envOr("STATE_DIRECTORY", "/var/lib/vpn-agent"), "state.json")
	}
	if s := os.Getenv("POLL_INTERVAL"); s != "" {
		d, err := time.ParseDuration(s)
		if err != nil || d < time.Second {
			return c, fmt.Errorf("POLL_INTERVAL %q must be a duration of at least 1s", s)
		}
		c.interval = d
	}
	return c, nil
}

func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := loadConfig()
	if err != nil {
		return err
	}

	iface, err := wg.Open(cfg.iface)
	if err != nil {
		return err
	}
	defer iface.Close()

	a := &agent{
		api:       newAPIClient(cfg.apiURL, cfg.token),
		iface:     iface,
		statePath: cfg.statePath,
		log:       slog.Default(),
		now:       time.Now,
	}
	slog.Info("agent started", "api", cfg.apiURL, "interface", cfg.iface, "state", cfg.statePath, "interval", cfg.interval)

	ticker := time.NewTicker(cfg.interval)
	defer ticker.Stop()
	for {
		// Each round must finish well before the next one starts.
		tickCtx, cancel := context.WithTimeout(ctx, cfg.interval*2/3)
		a.tick(tickCtx)
		cancel()

		select {
		case <-ctx.Done():
			slog.Info("agent stopping")
			return nil
		case <-ticker.C:
		}
	}
}
