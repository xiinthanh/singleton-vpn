package api_test

import "testing"

func TestCreateNode(t *testing.T) {
	a := newTestAPI(t)
	first := nodeBody("us-1", "10.8.0.0/22", "fdcd:4e3c:591b:1::/64")
	a.mustCall(201, "POST", "/v1/admin/nodes", adminToken, first, nil)

	// second returns a valid us-2 request with the given fields changed.
	second := func(changes map[string]any) map[string]any {
		b := nodeBody("us-2", "10.8.4.0/22", "fdcd:4e3c:591b:2::/64")
		for k, v := range changes {
			b[k] = v
		}
		return b
	}

	// The cases run in order; only the last one succeeds.
	tests := []struct {
		name string
		body map[string]any
		want int
	}{
		{"duplicate name", second(map[string]any{"name": "us-1"}), 409},
		{"duplicate WireGuard key", second(map[string]any{"wg_public_key": first["wg_public_key"]}), 409},
		{"overlapping IPv4 range", second(map[string]any{"ipv4_cidr": "10.8.0.0/22"}), 409},
		{"overlapping IPv6 range", second(map[string]any{"ipv6_cidr": "fdcd:4e3c:591b:1::/64"}), 409},
		{"IPv4 range outside the fleet", second(map[string]any{"ipv4_cidr": "10.9.0.0/22"}), 400},
		{"IPv4 range not a /22", second(map[string]any{"ipv4_cidr": "10.8.4.0/24"}), 400},
		{"IPv4 range with host bits", second(map[string]any{"ipv4_cidr": "10.8.4.1/22"}), 400},
		{"IPv6 range not a /64", second(map[string]any{"ipv6_cidr": "fdcd:4e3c:591b:2::/80"}), 400},
		{"IPv6 address as public_ip4", second(map[string]any{"public_ip4": "2001:db8::1"}), 400},
		{"malformed WireGuard key", second(map[string]any{"wg_public_key": "nope"}), 400},
		{"missing name", second(map[string]any{"name": " "}), 400},
		{"unknown JSON field", second(map[string]any{"typo": 1}), 400},
		{"valid second node", second(nil), 201},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, body := a.call("POST", "/v1/admin/nodes", adminToken, tt.body); got != tt.want {
				t.Errorf("status %d, want %d; body: %s", got, tt.want, body)
			}
		})
	}
}
