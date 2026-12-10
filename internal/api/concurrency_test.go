package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
)

// Many users add a device on the same node at the same moment: every request
// must succeed, and no address may be handed out twice.
func TestConcurrentAddsDifferentUsers(t *testing.T) {
	a := newTestAPI(t)
	a.addNode()
	const n = 30
	for i := range n {
		a.addUser(fmt.Sprintf("user%d@example.com", i))
	}

	statuses := make([]int, n)
	addrs := make([]string, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			status, body := a.call("POST", "/v1/admin/devices", adminToken, deviceBody(fmt.Sprintf("user%d@example.com", i), "phone", newKey()))
			statuses[i] = status // each goroutine writes only its own index
			var cfg deviceConfig
			if json.Unmarshal(body, &cfg) == nil && len(cfg.Addresses) > 0 {
				addrs[i] = cfg.Addresses[0]
			}
		}()
	}
	wg.Wait()

	seen := map[string]bool{}
	for i := range n {
		if statuses[i] != 201 {
			t.Errorf("request %d: status %d, want 201", i, statuses[i])
			continue
		}
		if seen[addrs[i]] {
			t.Errorf("address %s handed out twice", addrs[i])
		}
		seen[addrs[i]] = true
	}
}

// One user sends many adds at once: exactly max_devices may succeed.
func TestConcurrentAddsSameUser(t *testing.T) {
	a := newTestAPI(t)
	a.addNode()
	if _, err := a.pool.Exec(context.Background(), `UPDATE plans SET max_devices = 3 WHERE name = 'personal'`); err != nil {
		t.Fatal(err)
	}
	a.addUser(me)

	const n = 10
	statuses := make([]int, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses[i], _ = a.call("POST", "/v1/admin/devices", adminToken, deviceBody(me, fmt.Sprintf("d%d", i), newKey()))
		}()
	}
	wg.Wait()

	count := map[int]int{}
	for _, s := range statuses {
		count[s]++
	}
	if count[201] != 3 || count[409] != n-3 {
		t.Errorf("status counts %v, want 3×201 and %d×409", count, n-3)
	}
}
