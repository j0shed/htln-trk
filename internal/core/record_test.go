package core

import (
	"testing"
	"time"
)

func TestScore(t *testing.T) {
	fake := ServerRecord{Protocol: "hotline", Host: "10.0.0.1", Port: 5500}
	if fake.Score() != 0 {
		t.Errorf("fake entry should score 0, got %d", fake.Score())
	}
	real := ServerRecord{Protocol: "hotline", Host: "10.0.0.1", Port: 5500, Online: true, UsersKnown: true, Description: "a server"}
	if real.Score() != 7 {
		t.Errorf("online server with count and description should score 7, got %d", real.Score())
	}
	offlineReal := ServerRecord{Protocol: "hotline", Host: "10.0.0.1", Port: 5500, UsersKnown: true, Description: "a server"}
	if offlineReal.Score() != 3 {
		t.Errorf("offline server with count and description should score 3, got %d", offlineReal.Score())
	}
}

func TestDedupeBestWins(t *testing.T) {
	now := time.Now()
	fake := ServerRecord{Protocol: "hotline", Name: "Same", Host: "10.0.0.1", Port: 5500, LastSeen: now, Sources: []string{"tracker-a"}}
	real := ServerRecord{Protocol: "hotline", Name: "Same", Host: "10.0.0.1", Port: 5500, Online: true, Users: 3, UsersKnown: true, Description: "real", LastSeen: now, Sources: []string{"tracker-b"}}
	out := Dedupe([]ServerRecord{fake, real})
	if len(out) != 1 {
		t.Fatalf("expected 1 merged record, got %d", len(out))
	}
	if !out[0].Online || out[0].Users != 3 || out[0].Description != "real" {
		t.Errorf("best entry did not win: %+v", out[0])
	}
	if len(out[0].Sources) != 2 {
		t.Errorf("sources should merge to 2, got %v", out[0].Sources)
	}
}

func TestDedupeFakesKept(t *testing.T) {
	now := time.Now()
	a := ServerRecord{Protocol: "hotline", Name: "Empty", Host: "10.0.0.2", Port: 5500, LastSeen: now, Sources: []string{"tracker-a"}}
	b := ServerRecord{Protocol: "hotline", Name: "Empty", Host: "10.0.0.2", Port: 5500, LastSeen: now.Add(time.Minute), Sources: []string{"tracker-b"}}
	out := Dedupe([]ServerRecord{a, b})
	if len(out) != 1 {
		t.Fatalf("a group of only fakes should keep one entry, got %d", len(out))
	}
	if out[0].Name != "Empty" {
		t.Errorf("fake group lost its entry: %+v", out[0])
	}
}

func TestDedupeDifferentPortsKept(t *testing.T) {
	a := ServerRecord{Protocol: "hotline", Host: "10.0.0.1", Port: 5500}
	b := ServerRecord{Protocol: "hotline", Host: "10.0.0.1", Port: 5501}
	out := Dedupe([]ServerRecord{a, b})
	if len(out) != 2 {
		t.Errorf("different ports are different servers, expected 2, got %d", len(out))
	}
}

func TestMatches(t *testing.T) {
	rec := ServerRecord{Name: "Hotline 2.0", Host: "129.146.246.38", Port: 5500, Address: "129.146.246.38:5500", Description: "Hotline 2.0 server"}
	for _, q := range []string{"hotline", "HOTLINE", "2.0 server", "129.146", "246.38:5500", ""} {
		if !rec.Matches(q) {
			t.Errorf("expected match for query %q", q)
		}
	}
	if rec.Matches("kdx") {
		t.Errorf("expected no match for query %q", "kdx")
	}
}

func TestFilter(t *testing.T) {
	recs := []ServerRecord{
		{Protocol: "hotline", Name: "Alpha", Host: "10.0.0.1", Port: 5500, Online: true, Users: 1, UsersKnown: true},
		{Protocol: "hotline", Name: "Beta", Host: "10.0.0.2", Port: 5500, Online: false, Users: 5, UsersKnown: true},
		{Protocol: "hotline", Name: "Alpha", Host: "10.0.0.1", Port: 5500, Online: false, Sources: []string{"tracker-a"}},
	}
	out := Filter(recs, "", "", true)
	if len(out) != 1 || out[0].Name != "Alpha" {
		t.Errorf("online-only filter should keep only Alpha, got %+v", out)
	}
	out = Filter(recs, "beta", "", false)
	if len(out) != 1 || out[0].Name != "Beta" {
		t.Errorf("search for beta should keep only Beta, got %+v", out)
	}
	out = Filter(recs, "", "kdx", false)
	if len(out) != 0 {
		t.Errorf("protocol filter kdx should keep none, got %+v", out)
	}
}
