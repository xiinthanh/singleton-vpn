package main

import (
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/xiinthanh/singleton-vpn/internal/agentapi"
)

func TestStateRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	in := savedState{
		SavedAt: time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC),
		Peers: []agentapi.Peer{{
			PublicKey:  "k",
			AllowedIPs: []netip.Prefix{netip.MustParsePrefix("10.8.0.2/32"), netip.MustParsePrefix("fdcd:4e3c:591b:1::2/128")},
		}},
	}
	if err := saveState(path, in); err != nil {
		t.Fatal(err)
	}
	out, err := loadState(path)
	if err != nil {
		t.Fatal(err)
	}
	if !out.SavedAt.Equal(in.SavedAt) || len(out.Peers) != 1 || !samePeer(out.Peers[0], in.Peers[0]) {
		t.Errorf("loaded %+v, want %+v", out, in)
	}

	// Overwriting leaves no temporary files behind.
	if err := saveState(path, savedState{Peers: []agentapi.Peer{}}); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("directory has %d entries, want only state.json", len(entries))
	}
}

func TestStateEmptyListSurvives(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := saveState(path, savedState{Peers: []agentapi.Peer{}}); err != nil {
		t.Fatal(err)
	}
	s, err := loadState(path)
	if err != nil || s.Peers == nil || len(s.Peers) != 0 {
		t.Errorf("peers = %#v, err = %v; want an empty non-nil list", s.Peers, err)
	}
}

func TestLoadStateMissing(t *testing.T) {
	_, err := loadState(filepath.Join(t.TempDir(), "state.json"))
	if !errors.Is(err, errNoState) {
		t.Errorf("err = %v, want errNoState", err)
	}
}

func TestLoadStateCorrupt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	for _, body := range []string{`{"peers":`, `{}`, `{"peers":null}`} {
		os.WriteFile(path, []byte(body), 0o600)
		if _, err := loadState(path); err == nil || errors.Is(err, errNoState) {
			t.Errorf("body %q: err = %v, want a load error", body, err)
		}
	}
}

func TestSaveStateMissingDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing", "state.json")
	if err := saveState(path, savedState{Peers: []agentapi.Peer{}}); err == nil {
		t.Error("want an error when the directory doesn't exist")
	}
}
