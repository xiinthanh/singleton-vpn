package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/xiinthanh/singleton-vpn/internal/agentapi"
)

func serve(t *testing.T, h http.HandlerFunc) *apiClient {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return newAPIClient(srv.URL+"/", "tok") // trailing slash is trimmed
}

func TestFetchPeers(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != agentapi.PeersPath {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer tok" {
			t.Errorf("Authorization = %q", got)
		}
		w.Write([]byte(`{"peers":[{"public_key":"k","allowed_ips":["10.8.0.2/32","fdcd:4e3c:591b:1::2/128"]}]}`))
	})
	peers, err := c.FetchPeers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(peers) != 1 || peers[0].PublicKey != "k" || len(peers[0].AllowedIPs) != 2 {
		t.Errorf("peers = %+v", peers)
	}
}

func TestFetchPeersEmptyListIsNotAnError(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"peers":[]}`)) })
	peers, err := c.FetchPeers(context.Background())
	if err != nil || peers == nil || len(peers) != 0 {
		t.Errorf("peers = %#v, err = %v; want an empty non-nil list", peers, err)
	}
}

// Anything but an explicit list must not be read as "remove every peer".
func TestFetchPeersRejectsMissingList(t *testing.T) {
	for _, body := range []string{`{}`, `{"peers":null}`, `not json`, ``} {
		c := serve(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) })
		if peers, err := c.FetchPeers(context.Background()); err == nil {
			t.Errorf("body %q: peers = %#v, want an error", body, peers)
		}
	}
}

func TestFetchPeersStatusError(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error":"unauthorized"}`))
	})
	_, err := c.FetchPeers(context.Background())
	var se *statusError
	if !errors.As(err, &se) || se.Code != 401 || se.Msg != "unauthorized" {
		t.Errorf("err = %v, want a 401 statusError", err)
	}
}

func TestReportUsage(t *testing.T) {
	var got agentapi.UsageRequest
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != agentapi.UsagePath {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("Content-Type = %q", ct)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	req := agentapi.UsageRequest{Peers: []agentapi.PeerUsage{{PublicKey: "k", RxBytes: 1, TxBytes: 2}}}
	if err := c.ReportUsage(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if len(got.Peers) != 1 || got.Peers[0] != req.Peers[0] {
		t.Errorf("server got %+v", got)
	}
}

func TestReportUsageStatusError(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	if err := c.ReportUsage(context.Background(), agentapi.UsageRequest{}); err == nil {
		t.Error("want an error for a 500")
	}
}
