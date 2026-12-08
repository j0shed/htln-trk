package hotline

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

const sampleServersJSON = `{
 "104.200.25.130:5500": {
  "description": "All the small apps I have created",
  "first_seen": "2026-09-29",
  "host": "104.200.25.130",
  "last_seen": "2026-12-08",
  "listed_by": ["hotline.kicks-ass.net", "saddle.dyndns.org"],
  "name": "Marisa's Apps Hotline Server",
  "port": 5500
 },
 "129.146.246.38:5500": {
  "description": "Hotline 2.0 server - hl.htln.fyi",
  "first_seen": "2026-11-24",
  "host": "129.146.246.38",
  "last_seen": "2026-12-08",
  "listed_by": ["hotline.kicks-ass.net"],
  "name": "Hotline 2.0",
  "port": 5500
 },
 "10.0.0.9:5500": {
  "description": "",
  "first_seen": "2026-12-01",
  "host": "",
  "last_seen": "2026-12-08",
  "listed_by": [],
  "name": "",
  "port": 5500
 }
}`

const sampleLiveJSON = `{
 "checked_at": "2026-12-08T09:07:40Z",
 "servers": {
  "104.200.25.130:5500": {"listed": true, "online": true, "users": 0},
  "129.146.246.38:5500": {"listed": true, "online": true, "users": 1}
 }
}`

func TestBigRedHFetch(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/data/servers.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(sampleServersJSON))
	})
	mux.HandleFunc("/data/live.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(sampleLiveJSON))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	client := &BigRedHClient{
		ServersURL: srv.URL + "/data/servers.json",
		LiveURL:    srv.URL + "/data/live.json",
		HTTPClient: srv.Client(),
	}
	records, checkedAt, err := client.Fetch()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 {
		t.Fatalf("expected 2 records (hostless entry dropped), got %d", len(records))
	}
	byAddr := make(map[string]int)
	for i, rec := range records {
		byAddr[rec.Address] = i
	}
	idx, ok := byAddr["129.146.246.38:5500"]
	if !ok {
		t.Fatal("Hotline 2.0 record missing")
	}
	hl := records[idx]
	if hl.Name != "Hotline 2.0" || hl.Description != "Hotline 2.0 server - hl.htln.fyi" {
		t.Errorf("wrong name or description: %+v", hl)
	}
	if !hl.Online || !hl.UsersKnown || hl.Users != 1 {
		t.Errorf("live status wrong: online=%v users=%d known=%v", hl.Online, hl.Users, hl.UsersKnown)
	}
	if !hl.Federated || hl.Protocol != "hotline" {
		t.Errorf("record should be federated hotline: %+v", hl)
	}
	if len(hl.Sources) != 1 || hl.Sources[0] != "hotline.kicks-ass.net" {
		t.Errorf("sources wrong: %v", hl.Sources)
	}
	if hl.FirstSeen.Format("2006-01-02") != "2026-11-24" {
		t.Errorf("first seen wrong: %v", hl.FirstSeen)
	}
	if checkedAt.Format(time.RFC3339) != "2026-12-08T09:07:40Z" {
		t.Errorf("checked_at wrong: %v", checkedAt)
	}
}

func TestBigRedHFetchServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "gone", http.StatusGone)
	}))
	defer srv.Close()
	client := &BigRedHClient{
		ServersURL: srv.URL + "/data/servers.json",
		LiveURL:    srv.URL + "/data/live.json",
		HTTPClient: srv.Client(),
	}
	if _, _, err := client.Fetch(); err == nil {
		t.Error("expected an error when servers.json returns 410")
	}
}
