package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/xiinthanh/singleton-vpn/internal/agentapi"
)

// maxResponseBytes caps what the agent reads from the API. A full node
// (1021 peers) is about 150 KB of JSON.
const maxResponseBytes = 4 << 20

// apiClient calls the agent routes of the control-plane API.
type apiClient struct {
	baseURL string // e.g. http://127.0.0.1:8080, no trailing slash
	token   string
	http    *http.Client
}

func newAPIClient(baseURL, token string) *apiClient {
	return &apiClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		token:   token,
		http:    &http.Client{Timeout: 10 * time.Second},
	}
}

// statusError is a non-2xx response from the API.
type statusError struct {
	Code int
	Msg  string // the "error" field of the body, if any
}

func (e *statusError) Error() string {
	if e.Msg == "" {
		return fmt.Sprintf("api: %d %s", e.Code, http.StatusText(e.Code))
	}
	return fmt.Sprintf("api: %d %s", e.Code, e.Msg)
}

// FetchPeers returns the peers this node should have. A body without a
// "peers" list is an error, never "remove everyone": only an explicit empty
// list means that.
func (c *apiClient) FetchPeers(ctx context.Context) ([]agentapi.Peer, error) {
	resp, err := c.do(ctx, http.MethodGet, agentapi.PeersPath, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var body struct {
		Peers *[]agentapi.Peer `json:"peers"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes)).Decode(&body); err != nil {
		return nil, fmt.Errorf("api: decode peers: %w", err)
	}
	if body.Peers == nil {
		return nil, errors.New(`api: response has no "peers" list`)
	}
	return *body.Peers, nil
}

// ReportUsage sends the raw cumulative counters. The API also marks the node
// as seen, so it is sent even with no peers.
func (c *apiClient) ReportUsage(ctx context.Context, req agentapi.UsageRequest) error {
	b, err := json.Marshal(req)
	if err != nil {
		return err
	}
	resp, err := c.do(ctx, http.MethodPost, agentapi.UsagePath, b)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

// do sends an authenticated request and turns non-2xx responses into a
// *statusError. On success the caller closes the body.
func (c *apiClient) do(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, r)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		defer resp.Body.Close()
		var e struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&e)
		return nil, &statusError{Code: resp.StatusCode, Msg: e.Error}
	}
	return resp, nil
}
