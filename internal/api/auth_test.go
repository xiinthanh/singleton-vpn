package api_test

import (
	"testing"

	"github.com/xiinthanh/singleton-vpn/internal/agentapi"
)

func TestAuth(t *testing.T) {
	a := newTestAPI(t)
	agentToken := a.addNode()

	tests := []struct {
		name, method, path, token string
		want                      int
	}{
		{"admin route, no token", "GET", "/v1/admin/devices", "", 401},
		{"admin route, wrong token", "GET", "/v1/admin/devices", "nope", 401},
		{"admin route, agent token", "GET", "/v1/admin/devices", agentToken, 401},
		{"admin route, admin token", "GET", "/v1/admin/devices", adminToken, 200},
		{"agent route, no token", "GET", agentapi.PeersPath, "", 401},
		{"agent route, admin token", "GET", agentapi.PeersPath, adminToken, 401},
		{"agent route, agent token", "GET", agentapi.PeersPath, agentToken, 200},
		{"healthz needs no token", "GET", "/healthz", "", 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, body := a.call(tt.method, tt.path, tt.token, nil); got != tt.want {
				t.Errorf("status %d, want %d; body: %s", got, tt.want, body)
			}
		})
	}
}
