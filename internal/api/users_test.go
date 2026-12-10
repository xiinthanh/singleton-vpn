package api_test

import (
	"testing"
	"time"
)

func TestCreateUser(t *testing.T) {
	a := newTestAPI(t)
	future := time.Now().Add(30 * 24 * time.Hour).UTC().Format(time.RFC3339)
	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)

	// The cases run in order and build on each other.
	tests := []struct {
		name string
		body map[string]any
		want int
	}{
		{"new user", map[string]any{"email": "me@example.com", "plan": "personal"}, 201},
		{"duplicate email", map[string]any{"email": "me@example.com", "plan": "personal"}, 409},
		{"duplicate email, other case and spaces", map[string]any{"email": " ME@Example.com ", "plan": "personal"}, 409},
		{"unknown plan", map[string]any{"email": "x@example.com", "plan": "gold"}, 400},
		{"unknown plan was rolled back", map[string]any{"email": "x@example.com", "plan": "personal"}, 201},
		{"invalid email", map[string]any{"email": "not-an-email", "plan": "personal"}, 400},
		{"email with a display name", map[string]any{"email": "Me <y@example.com>", "plan": "personal"}, 400},
		{"missing plan", map[string]any{"email": "z@example.com"}, 400},
		{"expires in the future", map[string]any{"email": "f@example.com", "plan": "personal", "expires_at": future}, 201},
		{"expires in the past", map[string]any{"email": "p@example.com", "plan": "personal", "expires_at": past}, 400},
		{"expires_at not a timestamp", map[string]any{"email": "q@example.com", "plan": "personal", "expires_at": "next week"}, 400},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, body := a.call("POST", "/v1/admin/users", adminToken, tt.body); got != tt.want {
				t.Errorf("status %d, want %d; body: %s", got, tt.want, body)
			}
		})
	}
}
