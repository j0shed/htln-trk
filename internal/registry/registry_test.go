package registry

import (
	"encoding/binary"
	"net"
	"testing"
	"time"

	"github.com/j0shed/htln-trk/internal/config"
	"github.com/j0shed/htln-trk/internal/proto/client"
)

func TestApplyProbeResultSuccess(t *testing.T) {
	online, verified, failures := applyProbeResult(true, false, false, 2, 3)
	if !online || !verified || failures != 0 {
		t.Errorf("success should clear failures and verify: online=%v verified=%v failures=%d", online, verified, failures)
	}
}

func TestApplyProbeResultFirstFailureKeepsOnline(t *testing.T) {
	online, verified, failures := applyProbeResult(false, true, true, 0, 3)
	if !online || !verified || failures != 1 {
		t.Errorf("first failure should keep the server listed: online=%v verified=%v failures=%d", online, verified, failures)
	}
}

func TestApplyProbeResultThirdFailureDelists(t *testing.T) {
	online, verified, failures := applyProbeResult(false, true, true, 2, 3)
	if online || !verified || failures != 3 {
		t.Errorf("third failure should delist but keep verified: online=%v verified=%v failures=%d", online, verified, failures)
	}
}

func TestApplyProbeResultUnverifiedFailureStaysOffline(t *testing.T) {
	online, verified, failures := applyProbeResult(false, false, false, 0, 3)
	if online || verified || failures != 1 {
		t.Errorf("unverified failure should stay offline: online=%v verified=%v failures=%d", online, verified, failures)
	}
}

func testConfig() *config.Config {
	cfg := config.GetDefaultConfig()
	cfg.ApplyDefaults()
	return &cfg
}

// TestHTRKListingFiltersUnverified starts the real TCP listing server
// and checks that only verified and online servers are listed.
func TestHTRKListingFiltersUnverified(t *testing.T) {
	cfg := &config.Config{
		ClientHost:       "127.0.0.1:25498",
		ServerHost:       "127.0.0.1:25499",
		ServerExpiration: 10 * time.Minute,
		TrackerFederation: config.TrackerFederationConfig{
			Enabled: false,
			Header:  "--=Federated Servers=--",
		},
		BigRedH: config.BigRedHConfig{Enabled: false},
	}
	cfg.ApplyDefaults()
	if err := NewRegistry(cfg, nil); err != nil {
		t.Fatal(err)
	}
	r := RegistryInstance
	now := time.Now()
	if err := r.registeredServerStore.RegisterNewServer(111, "10.0.0.2", 5500, "Reg Online", "verified", 5, 0); err != nil {
		t.Fatal(err)
	}
	if err := r.registeredServerStore.SetRegisteredLiveness(111, true, true, 0, now); err != nil {
		t.Fatal(err)
	}
	if err := r.registeredServerStore.RegisterNewServer(222, "10.0.0.3", 5500, "Reg Unverified", "never probed", 9, 0); err != nil {
		t.Fatal(err)
	}

	go r.serveClients()

	var conn net.Conn
	var err error
	for i := 0; i < 50; i++ {
		conn, err = net.DialTimeout("tcp", "127.0.0.1:25498", time.Second)
		if err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("could not connect to listing server: %v", err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(5 * time.Second))

	if msgErr := client.SendTrackerHeaderMsg(client.BuildHeaderMessage(), conn); msgErr != nil {
		t.Fatal(msgErr)
	}
	if _, msgErr := client.ReceiveTrackerHeaderMsg(conn); msgErr != nil {
		t.Fatal(msgErr)
	}
	update, msgErr := client.ReceiveUpdateMessage(conn)
	if msgErr != nil {
		t.Fatal(msgErr)
	}
	count := int(binary.BigEndian.Uint16(update.SrvCount[:]))
	names := make([]string, 0, count)
	for i := 0; i < count; i++ {
		rec, msgErr := client.ReceiveServerRegistry(conn)
		if msgErr != nil {
			t.Fatal(msgErr)
		}
		names = append(names, string(rec.Name))
	}
	// Send the closing header so the server side finishes cleanly.
	client.SendTrackerHeaderMsg(client.BuildHeaderMessage(), conn)

	found := func(name string) bool {
		for _, n := range names {
			if n == name {
				return true
			}
		}
		return false
	}
	if !found("Reg Online") {
		t.Errorf("verified server should be listed, got %v", names)
	}
	if found("Reg Unverified") {
		t.Errorf("unverified server must not be listed, got %v", names)
	}
}

func TestProbeDue(t *testing.T) {
	reg := &Registry{cfg: testConfig()}
	if !reg.probeDue(false, 0, time.Time{}) {
		t.Error("a server never probed should be due")
	}
	if reg.probeDue(false, 0, time.Now()) {
		t.Error("an unverified server probed just now should not be due yet")
	}
	if reg.probeDue(false, 0, time.Now().Add(-2*time.Minute)) != true {
		t.Error("an unverified server probed 2 minutes ago should be due on the 1m interval")
	}
	if reg.probeDue(true, 0, time.Now().Add(-2*time.Minute)) {
		t.Error("a verified server probed 2 minutes ago should not be due on the 1h interval")
	}
	if !reg.probeDue(true, 0, time.Now().Add(-2*time.Hour)) {
		t.Error("a verified server probed 2 hours ago should be due")
	}
	if reg.probeDue(false, 3, time.Now().Add(-2*time.Minute)) {
		t.Error("an unverified server at max failures should back off to the hourly interval")
	}
}
