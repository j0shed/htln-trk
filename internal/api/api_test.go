package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/j0shed/htln-trk/internal/config"
)

func seedTestData(t *testing.T) *RestService {
	t.Helper()
	cfg := config.GetDefaultConfig()
	cfg.ApplyDefaults()
	cfg.RestConfig.Enabled = true
	cfg.RestConfig.EnableTokenAuth = false
	if err := NewRestService(&cfg); err != nil {
		t.Fatal(err)
	}
	r := RestServiceInstance
	// The in-memory DB is shared across test functions in this
	// package, so seed once and reuse it.
	if servers, err := r.staticServerStore.GetStaticServers(); err == nil && len(servers) > 0 {
		return r
	}
	now := time.Now()

	if _, err := r.staticServerStore.RegisterStaticServer("10.0.0.1", 5500, "Promoted Server", "promoted", 2, 0); err != nil {
		t.Fatal(err)
	}
	if err := r.registeredServerStore.RegisterNewServer(111, "10.0.0.2", 5500, "Reg Online", "registered online", 5, 5600); err != nil {
		t.Fatal(err)
	}
	if err := r.registeredServerStore.SetRegisteredLiveness(111, true, true, 0, now); err != nil {
		t.Fatal(err)
	}
	if err := r.registeredServerStore.RegisterNewServer(222, "10.0.0.3", 5500, "Reg Unverified", "never probed", 9, 0); err != nil {
		t.Fatal(err)
	}
	if err := r.registeredServerStore.RegisterNewServer(333, "10.0.0.4", 5500, "Reg Dead", "failed probes", 4, 0); err != nil {
		t.Fatal(err)
	}
	if err := r.registeredServerStore.SetRegisteredLiveness(333, false, true, 3, now); err != nil {
		t.Fatal(err)
	}
	if _, err := r.federatedTrackerStore.RegisterFederatedTracker("tracker.bigredh.com", 5498, "BigRedH", "BigRedH aggregator (HTTP JSON source)", 0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := r.federatedServerStore.RegisterFederatedServer("tracker.bigredh.com", 5498, "10.0.0.5", 5500, "Fed Online", "federated online", 1, 0, 0); err != nil {
		t.Fatal(err)
	}
	if err := r.federatedServerStore.SetFederatedLiveness("tracker.bigredh.com", 5498, "10.0.0.5", 5500, true, true, 0, now); err != nil {
		t.Fatal(err)
	}
	// Duplicate of the registered server from the federated side:
	// dedupe must keep the better (registered) entry.
	if _, err := r.federatedServerStore.RegisterFederatedServer("tracker.bigredh.com", 5498, "10.0.0.2", 5500, "Fed Dup", "", 0, 0, 1); err != nil {
		t.Fatal(err)
	}
	if err := r.federatedServerStore.SetFederatedLiveness("tracker.bigredh.com", 5498, "10.0.0.2", 5500, true, true, 0, now); err != nil {
		t.Fatal(err)
	}
	return r
}

func testMux(r *RestService) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/servers", r.getServers)
	mux.HandleFunc("GET /api/v1/servers/{addr}", r.getServer)
	mux.HandleFunc("GET /api/v1/servers/{addr}/info", r.getServerInfo)
	mux.HandleFunc("GET /api/v1/trackers", r.getTrackers)
	mux.HandleFunc("GET /api/v1/tracker/info", r.getTrackerInfo)
	mux.HandleFunc("GET /api/v1/tracker/stats", r.getTrackerStats)
	mux.HandleFunc("GET /api/v1/health", r.getHealth)
	mux.HandleFunc("GET /api/trackers", r.getTrackersLegacy)
	return mux
}

func getJSON(t *testing.T, mux *http.ServeMux, path string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest("GET", path, nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("GET %s: bad JSON: %v (%s)", path, err, rec.Body.String())
	}
	return rec.Code, body
}

func dataServers(t *testing.T, body map[string]any) []any {
	t.Helper()
	data, ok := body["data"].(map[string]any)
	if !ok {
		t.Fatalf("envelope data is not an object: %v", body)
	}
	servers, ok := data["servers"].([]any)
	if !ok {
		t.Fatalf("data.servers is not an array: %v", data)
	}
	return servers
}

func TestV3ServersList(t *testing.T) {
	r := seedTestData(t)
	mux := testMux(r)
	code, body := getJSON(t, mux, "/api/v1/servers")
	if code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %v", code, body)
	}
	servers := dataServers(t, body)
	if len(servers) != 3 {
		t.Fatalf("expected 3 listed servers, got %d: %v", len(servers), servers)
	}
	names := make(map[string]bool)
	for _, s := range servers {
		names[s.(map[string]any)["name"].(string)] = true
	}
	for _, want := range []string{"Promoted Server", "Reg Online", "Fed Online"} {
		if !names[want] {
			t.Errorf("expected %q in the list, got %v", want, names)
		}
	}
	if names["Reg Unverified"] || names["Reg Dead"] || names["Fed Dup"] {
		t.Errorf("unverified, dead, or dup entries must not be listed: %v", names)
	}
}

func TestV3ServersSearchAndPaging(t *testing.T) {
	r := seedTestData(t)
	mux := testMux(r)
	_, body := getJSON(t, mux, "/api/v1/servers?q=reg")
	if len(dataServers(t, body)) != 1 {
		t.Errorf("search q=reg should return 1, got %v", body)
	}
	_, body = getJSON(t, mux, "/api/v1/servers?protocol=kdx")
	if len(dataServers(t, body)) != 0 {
		t.Errorf("protocol kdx should return 0, got %v", body)
	}
	_, body = getJSON(t, mux, "/api/v1/servers?online=true")
	if len(dataServers(t, body)) != 3 {
		t.Errorf("online=true should return 3, got %v", body)
	}
	_, body = getJSON(t, mux, "/api/v1/servers?page=1&limit=2")
	servers := dataServers(t, body)
	if len(servers) != 2 {
		t.Errorf("page 1 limit 2 should return 2, got %d", len(servers))
	}
	data := body["data"].(map[string]any)
	if data["total"].(float64) != 3 || data["page"].(float64) != 1 || data["limit"].(float64) != 2 {
		t.Errorf("paging fields wrong: %v", data)
	}
}

func TestV3ServerByAddress(t *testing.T) {
	r := seedTestData(t)
	mux := testMux(r)
	code, body := getJSON(t, mux, "/api/v1/servers/10.0.0.2:5500")
	if code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %v", code, body)
	}
	data := body["data"].(map[string]any)
	if data["name"] != "Reg Online" {
		t.Errorf("expected Reg Online, got %v", data)
	}
	if data["tls"] != true {
		t.Errorf("registered server with reserved TLS port should report tls true: %v", data)
	}
	code, _ = getJSON(t, mux, "/api/v1/servers/10.9.9.9:5500")
	if code != http.StatusNotFound {
		t.Errorf("unknown server should 404, got %d", code)
	}
	code, body = getJSON(t, mux, "/api/v1/servers/10.0.0.2:5500/info")
	if code != http.StatusOK {
		t.Fatalf("info should 200, got %d", code)
	}
	if body["data"].(map[string]any)["descriptor"] != nil {
		t.Errorf("info descriptor should be null in v1: %v", body)
	}
}

func TestV3TrackersInfoStatsHealth(t *testing.T) {
	r := seedTestData(t)
	mux := testMux(r)
	_, body := getJSON(t, mux, "/api/v1/trackers")
	data, ok := body["data"].([]any)
	if !ok || len(data) != 1 {
		t.Fatalf("expected 1 tracker, got %v", body)
	}
	trk := data[0].(map[string]any)
	if trk["name"] != "BigRedH" || trk["host"] != "tracker.bigredh.com" {
		t.Errorf("tracker wrong: %v", trk)
	}
	if trk["server_count"].(float64) != 2 || trk["online_count"].(float64) != 2 {
		t.Errorf("tracker counts wrong: %v", trk)
	}
	_, body = getJSON(t, mux, "/api/v1/tracker/info")
	info := body["data"].(map[string]any)
	if info["name"] != "htln-trk" || info["version"] != "0.1.0" || info["federation_enabled"] != false {
		t.Errorf("tracker info wrong: %v", info)
	}
	_, body = getJSON(t, mux, "/api/v1/tracker/stats")
	stats := body["data"].(map[string]any)
	if stats["local_servers"].(float64) != 2 || stats["federated_servers"].(float64) != 1 || stats["total_servers"].(float64) != 3 {
		t.Errorf("stats wrong: %v", stats)
	}
	_, body = getJSON(t, mux, "/api/v1/health")
	if body["data"].(map[string]any)["ok"] != true {
		t.Errorf("health should report ok: %v", body)
	}
}

func TestLegacyTrackersAlias(t *testing.T) {
	r := seedTestData(t)
	mux := testMux(r)
	req := httptest.NewRequest("GET", "/api/trackers", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if _, ok := body["updated"].(string); !ok {
		t.Errorf("legacy alias needs an updated timestamp: %v", body)
	}
	servers, ok := body["servers"].([]any)
	if !ok || len(servers) != 3 {
		t.Fatalf("legacy alias should list 3 servers, got %v", body)
	}
	first := servers[0].(map[string]any)
	for _, field := range []string{"name", "address", "port", "description", "users", "online", "tracker"} {
		if _, ok := first[field]; !ok {
			t.Errorf("legacy server missing field %q: %v", field, first)
		}
	}
	if first["online"] != true {
		t.Errorf("legacy list should sort online first: %v", first)
	}
}
