package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/xiinthanh/singleton-vpn/internal/agentapi"
)

// savedState is the last peer list the API returned, kept on disk so the
// node keeps its peers while the API is down, even across agent restarts
// (IMPLEMENTATION.md, Step 5.1).
type savedState struct {
	SavedAt time.Time       `json:"saved_at"`
	Peers   []agentapi.Peer `json:"peers"`
}

// saveState replaces path atomically: it writes a temporary file in the same
// directory, flushes it to disk and renames it over the old one, so a crash
// or power loss leaves either the old file or the new one, never half of one.
func saveState(path string, s savedState) (err error) {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*") // mode 0600
	if err != nil {
		return fmt.Errorf("save state: %w", err)
	}
	defer func() {
		if err != nil {
			_ = os.Remove(tmp.Name())
		}
	}()
	if _, err = tmp.Write(b); err != nil {
		tmp.Close()
		return fmt.Errorf("save state: %w", err)
	}
	if err = tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("save state: %w", err)
	}
	if err = tmp.Close(); err != nil {
		return fmt.Errorf("save state: %w", err)
	}
	if err = os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("save state: %w", err)
	}
	syncDir(dir) // make the rename itself durable
	return nil
}

// syncDir flushes a directory entry on Linux. Elsewhere (Windows) opening a
// directory for sync fails; that only matters on the node, which is Linux.
func syncDir(dir string) {
	d, err := os.Open(dir)
	if err != nil {
		return
	}
	_ = d.Sync()
	_ = d.Close()
}

// errNoState means no state was ever saved, e.g. the first boot of a node.
var errNoState = errors.New("no saved state")

func loadState(path string) (savedState, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return savedState{}, errNoState
	}
	if err != nil {
		return savedState{}, fmt.Errorf("load state: %w", err)
	}
	var s savedState
	if err := json.Unmarshal(b, &s); err != nil {
		return savedState{}, fmt.Errorf("load state %s: %w", path, err)
	}
	if s.Peers == nil {
		return savedState{}, fmt.Errorf("load state %s: no peers list", path)
	}
	return s, nil
}
