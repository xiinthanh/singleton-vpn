package api_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xiinthanh/singleton-vpn/internal/db"
	"github.com/xiinthanh/singleton-vpn/internal/subscriptions"
)

const me = "me@example.com"

func TestDeviceLifecycle(t *testing.T) {
	a := newTestAPI(t)
	agentToken := a.addNode()
	a.addUser(me)

	// Add: addresses are allocated in order, and the config has what vpnctl needs.
	phoneKey, laptopKey := newKey(), newKey()
	phone := a.addDevice(me, "phone", phoneKey)
	laptop := a.addDevice(me, "laptop", laptopKey)
	checks := []struct{ what, got, want string }{
		{"phone addresses", strings.Join(phone.Addresses, ","), "10.8.0.2/32,fdcd:4e3c:591b:1::2/128"},
		{"laptop addresses", strings.Join(laptop.Addresses, ","), "10.8.0.3/32,fdcd:4e3c:591b:1::3/128"},
		{"DNS", strings.Join(phone.DNS, ","), "10.8.0.1,fdcd:4e3c:591b:1::1"},
		{"endpoint", phone.Endpoint, "203.0.113.10:443"},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %q, want %q", c.what, c.got, c.want)
		}
	}
	if phone.ServerPublicKey == "" {
		t.Error("server_public_key is empty")
	}
	if got, want := a.peerKeys(agentToken), sorted(phoneKey, laptopKey); !slices.Equal(got, want) {
		t.Errorf("peers = %v, want %v", got, want)
	}

	// Conflicts.
	a.mustCall(409, "POST", "/v1/admin/devices", adminToken, deviceBody(me, "phone", newKey()), nil)
	a.mustCall(409, "POST", "/v1/admin/devices", adminToken, deviceBody(me, "tablet", phoneKey), nil)
	a.mustCall(404, "POST", "/v1/admin/devices", adminToken, deviceBody("nobody@example.com", "x", newKey()), nil)
	a.mustCall(400, "POST", "/v1/admin/devices", adminToken, deviceBody(me, "x", "nope"), nil)

	// Revoke: the peer disappears, the address and the name become free.
	path := fmt.Sprintf("/v1/admin/devices/%d", phone.DeviceID)
	a.mustCall(204, "DELETE", path, adminToken, nil, nil)
	a.mustCall(404, "DELETE", path, adminToken, nil, nil)
	a.mustCall(400, "DELETE", "/v1/admin/devices/abc", adminToken, nil, nil)
	if got, want := a.peerKeys(agentToken), sorted(laptopKey); !slices.Equal(got, want) {
		t.Errorf("peers after revoke = %v, want %v", got, want)
	}
	phone2 := a.addDevice(me, "phone", newKey())
	if phone2.Addresses[0] != "10.8.0.2/32" {
		t.Errorf("new phone got %s, want the freed 10.8.0.2/32", phone2.Addresses[0])
	}
	// A revoked device's key stays taken (soft revoke, D-017).
	a.mustCall(409, "POST", "/v1/admin/devices", adminToken, deviceBody(me, "tablet", phoneKey), nil)

	// List: the revoked device is still there, without an address.
	var list struct {
		Devices []struct {
			ID        int64      `json:"id"`
			RevokedAt *time.Time `json:"revoked_at"`
			IPv4      *string    `json:"ipv4"`
		} `json:"devices"`
	}
	a.mustCall(200, "GET", "/v1/admin/devices", adminToken, nil, &list)
	if len(list.Devices) != 3 {
		t.Fatalf("listed %d devices, want 3", len(list.Devices))
	}
	for _, d := range list.Devices {
		revoked := d.ID == phone.DeviceID
		if (d.RevokedAt != nil) != revoked || (d.IPv4 == nil) != revoked {
			t.Errorf("device %d: revoked_at=%v ipv4=%v, want revoked=%v", d.ID, d.RevokedAt, d.IPv4, revoked)
		}
	}
}

func TestSubscriptionGates(t *testing.T) {
	a := newTestAPI(t)
	agentToken := a.addNode()
	a.addUser(me) // subscription 1
	a.addDevice(me, "phone", newKey())

	// Change state through the billing boundary, as a payment webhook will later.
	setStatus := func(s subscriptions.Status) {
		t.Helper()
		if err := (subscriptions.Postgres{}).SetStatus(context.Background(), db.New(a.pool), 1, s); err != nil {
			t.Fatal(err)
		}
	}

	setStatus(subscriptions.Expired)
	if n := len(a.peerKeys(agentToken)); n != 0 {
		t.Errorf("expired subscription: %d peers, want 0", n)
	}
	a.mustCall(403, "POST", "/v1/admin/devices", adminToken, deviceBody(me, "laptop", newKey()), nil)

	setStatus(subscriptions.Active)
	if n := len(a.peerKeys(agentToken)); n != 1 {
		t.Errorf("active again: %d peers, want 1", n)
	}
}

func TestDeviceLimit(t *testing.T) {
	a := newTestAPI(t)
	a.addNode()
	if _, err := a.pool.Exec(context.Background(), `UPDATE plans SET max_devices = 2 WHERE name = 'personal'`); err != nil {
		t.Fatal(err)
	}
	a.addUser(me)
	first := a.addDevice(me, "a", newKey())
	a.addDevice(me, "b", newKey())
	a.mustCall(409, "POST", "/v1/admin/devices", adminToken, deviceBody(me, "c", newKey()), nil)

	// Revoking frees a slot.
	a.mustCall(204, "DELETE", fmt.Sprintf("/v1/admin/devices/%d", first.DeviceID), adminToken, nil, nil)
	a.addDevice(me, "c", newKey())
}
