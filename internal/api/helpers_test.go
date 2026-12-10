package api_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/xiinthanh/singleton-vpn/internal/agentapi"
	"github.com/xiinthanh/singleton-vpn/internal/api"
	"github.com/xiinthanh/singleton-vpn/internal/subscriptions"
	"github.com/xiinthanh/singleton-vpn/migrations"
)

const adminToken = "test-admin-token-0123456789abcdef0123"

// testAPI is the real API, served by httptest, on an emptied test database.
type testAPI struct {
	t    *testing.T
	url  string
	pool *pgxpool.Pool
}

// newTestAPI starts the API against TEST_DATABASE_URL with every table emptied
// (plans reset to the seeded "personal" plan). Tests share one database, so
// they must not call t.Parallel.
func newTestAPI(t *testing.T) *testAPI {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	// The reset below deletes everything: never run against a real database.
	if !strings.HasSuffix(cfg.ConnConfig.Database, "_test") {
		t.Fatalf("TEST_DATABASE_URL must name a database ending in _test, got %q", cfg.ConnConfig.Database)
	}

	ctx := context.Background()
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	if err := migrations.Up(ctx, pool); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `
		TRUNCATE usage_samples, peer_assignments, devices, subscriptions, users, nodes RESTART IDENTITY;
		DELETE FROM plans WHERE name <> 'personal';
		UPDATE plans SET max_devices = 10 WHERE name = 'personal';`)
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(api.New(pool, subscriptions.Postgres{}, adminToken).Routes())
	t.Cleanup(srv.Close)
	return &testAPI{t: t, url: srv.URL, pool: pool}
}

// call sends one request and returns the status code and body. It only uses
// t.Errorf, so it is safe from goroutines and subtests.
func (a *testAPI) call(method, path, token string, body any) (int, []byte) {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			a.t.Errorf("marshal request: %v", err)
			return 0, nil
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, a.url+path, r)
	if err != nil {
		a.t.Errorf("new request: %v", err)
		return 0, nil
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Errorf("%s %s: %v", method, path, err)
		return 0, nil
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, out
}

// mustCall is call plus a status check, decoding the body into out if out isn't nil.
// It stops the test on failure, so call it only from the test's own goroutine.
func (a *testAPI) mustCall(want int, method, path, token string, body, out any) {
	a.t.Helper()
	got, raw := a.call(method, path, token, body)
	if got != want {
		a.t.Fatalf("%s %s: status %d, want %d; body: %s", method, path, got, want, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			a.t.Fatalf("%s %s: decode response: %v", method, path, err)
		}
	}
}

// newKey returns a random key in WireGuard's format (32 bytes, base64).
func newKey() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.StdEncoding.EncodeToString(b)
}

// nodeBody is a valid POST /v1/admin/nodes request with a fresh server key.
func nodeBody(name, cidr4, cidr6 string) map[string]any {
	return map[string]any{
		"name": name, "region": "us-central", "public_ip4": "203.0.113.10",
		"wg_public_key": newKey(), "ipv4_cidr": cidr4, "ipv6_cidr": cidr6,
	}
}

// addNode registers us-1 (node 1's ranges from D-016) and returns its agent token.
func (a *testAPI) addNode() string {
	a.t.Helper()
	var resp struct {
		AgentToken string `json:"agent_token"`
	}
	a.mustCall(201, "POST", "/v1/admin/nodes", adminToken, nodeBody("us-1", "10.8.0.0/22", "fdcd:4e3c:591b:1::/64"), &resp)
	return resp.AgentToken
}

func (a *testAPI) addUser(email string) {
	a.t.Helper()
	a.mustCall(201, "POST", "/v1/admin/users", adminToken, map[string]any{"email": email, "plan": "personal"}, nil)
}

// deviceConfig mirrors the response of POST /v1/admin/devices, the way vpnctl will read it.
type deviceConfig struct {
	DeviceID        int64    `json:"device_id"`
	Addresses       []string `json:"addresses"`
	DNS             []string `json:"dns"`
	Endpoint        string   `json:"endpoint"`
	ServerPublicKey string   `json:"server_public_key"`
}

func deviceBody(email, name, key string) map[string]any {
	return map[string]any{"email": email, "name": name, "public_key": key}
}

func (a *testAPI) addDevice(email, name, key string) deviceConfig {
	a.t.Helper()
	var cfg deviceConfig
	a.mustCall(201, "POST", "/v1/admin/devices", adminToken, deviceBody(email, name, key), &cfg)
	return cfg
}

// peerKeys asks for the node's desired peers, as the agent will, and returns their keys sorted.
func (a *testAPI) peerKeys(agentToken string) []string {
	a.t.Helper()
	var resp agentapi.PeersResponse
	a.mustCall(200, "GET", agentapi.PeersPath, agentToken, nil, &resp)
	keys := make([]string, 0, len(resp.Peers))
	for _, p := range resp.Peers {
		keys = append(keys, p.PublicKey)
	}
	slices.Sort(keys)
	return keys
}

func sorted(s ...string) []string {
	slices.Sort(s)
	return s
}
