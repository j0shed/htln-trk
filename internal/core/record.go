// Package core is the tracker service aggregator core. It owns the
// normalized server record, dedupe, and search matching. It never parses
// wire bytes itself; that is the adapters' job. One record shape serves
// every protocol, so later adapters (KDX, Carracho, GameSpy, BBS) produce
// the same shape the Hotline adapter produces.
package core

import (
	"sort"
	"strings"
	"time"
)

// ServerRecord is the normalized server record. Every adapter produces
// it, the core dedupes and serves it, and the HTTP API returns it.
type ServerRecord struct {
	Protocol    string    `json:"protocol"`
	Name        string    `json:"name"`
	Host        string    `json:"host"`
	Port        uint16    `json:"port"`
	Address     string    `json:"address"`
	Users       uint16    `json:"users"`
	UsersKnown  bool      `json:"users_known"`
	Description string    `json:"description"`
	Online      bool      `json:"online"`
	TLS         bool      `json:"tls"`
	Software    string    `json:"software,omitempty"`
	Version     string    `json:"version,omitempty"`
	FirstSeen   time.Time `json:"first_seen"`
	LastSeen    time.Time `json:"last_seen"`
	Sources     []string  `json:"sources"`
	Federated   bool      `json:"federated"`
}

// Key is the dedupe key: the same server in several sources shares it.
func (r ServerRecord) Key() string {
	return r.Protocol + "|" + r.Host + "|" + itoa(int(r.Port))
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [6]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// Score ranks a record for dedupe: online first, then a user count
// present, then a non-empty description. A fake entry (offline, no
// count, no description) scores 0 and loses to any real entry.
func (r ServerRecord) Score() int {
	score := 0
	if r.Online {
		score += 4
	}
	if r.UsersKnown {
		score += 2
	}
	if r.Description != "" {
		score += 1
	}
	return score
}

// Matches reports whether the record matches a search query: a
// case-insensitive substring over name, description, host, and address.
func (r ServerRecord) Matches(q string) bool {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return true
	}
	return strings.Contains(strings.ToLower(r.Name), q) ||
		strings.Contains(strings.ToLower(r.Description), q) ||
		strings.Contains(strings.ToLower(r.Host), q) ||
		strings.Contains(strings.ToLower(r.Address), q)
}

// Dedupe merges records by (protocol, host, port). When two records
// describe the same server, the best entry wins by Score, then by
// later LastSeen. FirstSeen is the earliest across sources, LastSeen
// the latest, and Sources is the union, so the merged record keeps its
// provenance. A group of only fakes keeps its single best entry, so a
// real but empty server is never erased.
func Dedupe(records []ServerRecord) []ServerRecord {
	best := make(map[string]*ServerRecord)
	order := make([]string, 0, len(records))
	for _, rec := range records {
		rec := rec
		if rec.Address == "" {
			rec.Address = rec.Host + ":" + itoa(int(rec.Port))
		}
		key := rec.Key()
		cur, ok := best[key]
		if !ok {
			cp := rec
			cp.Sources = append([]string(nil), rec.Sources...)
			best[key] = &cp
			order = append(order, key)
			continue
		}
		merged := *cur
		if rec.FirstSeen.Before(merged.FirstSeen) && !rec.FirstSeen.IsZero() {
			merged.FirstSeen = rec.FirstSeen
		}
		if rec.LastSeen.After(merged.LastSeen) {
			merged.LastSeen = rec.LastSeen
		}
		merged.Sources = unionSources(merged.Sources, rec.Sources)
		if rec.Score() > merged.Score() ||
			(rec.Score() == merged.Score() && rec.LastSeen.After(merged.LastSeen)) {
			winner := rec
			winner.FirstSeen = merged.FirstSeen
			winner.LastSeen = merged.LastSeen
			winner.Sources = merged.Sources
			merged = winner
		}
		*cur = merged
	}
	out := make([]ServerRecord, 0, len(order))
	for _, key := range order {
		out = append(out, *best[key])
	}
	return out
}

func unionSources(a, b []string) []string {
	seen := make(map[string]bool, len(a)+len(b))
	out := append([]string(nil), a...)
	for _, s := range a {
		seen[s] = true
	}
	for _, s := range b {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// SortServers orders records the way the directory shows them: online
// first, then most users, then name ascending.
func SortServers(records []ServerRecord) {
	sort.SliceStable(records, func(i, j int) bool {
		if records[i].Online != records[j].Online {
			return records[i].Online
		}
		if records[i].Users != records[j].Users {
			return records[i].Users > records[j].Users
		}
		return strings.ToLower(records[i].Name) < strings.ToLower(records[j].Name)
	})
}

// Filter returns the records matching the query, protocol, and
// online-only flag, deduped and sorted.
func Filter(records []ServerRecord, q, protocol string, onlineOnly bool) []ServerRecord {
	merged := Dedupe(records)
	out := make([]ServerRecord, 0, len(merged))
	for _, rec := range merged {
		if protocol != "" && protocol != "all" && rec.Protocol != protocol {
			continue
		}
		if onlineOnly && !rec.Online {
			continue
		}
		if !rec.Matches(q) {
			continue
		}
		out = append(out, rec)
	}
	SortServers(out)
	return out
}
