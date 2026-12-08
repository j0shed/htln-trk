package hotline

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/j0shed/htln-trk/internal/core"
)

// BigRedH is the polling aggregator model this service copies: hourly
// tracker polls, merge, guest login liveness checks, decorative entries
// dropped. Its code has no LICENSE file, so this client studies only
// the public JSON shape at tracker.bigredh.com/data/servers.json and
// /data/live.json. No BigRedH code is copied.

const (
	// DefaultBigRedHServersURL is the BigRedH server directory.
	DefaultBigRedHServersURL = "https://tracker.bigredh.com/data/servers.json"
	// DefaultBigRedHLiveURL is the BigRedH live status directory.
	DefaultBigRedHLiveURL = "https://tracker.bigredh.com/data/live.json"
	// BigRedHUserAgent identifies htln-trk fetches to BigRedH.
	BigRedHUserAgent = "htln-trk/0.1.0"
	// BigRedHTrackerHost is the source name recorded for BigRedH entries.
	BigRedHTrackerHost = "tracker.bigredh.com"
)

// bigRedHServer is one entry of servers.json, keyed by host:port.
type bigRedHServer struct {
	Description       string   `json:"description"`
	FirstSeen         string   `json:"first_seen"`
	Host              string   `json:"host"`
	LastSeen          string   `json:"last_seen"`
	ListedBy          []string `json:"listed_by"`
	Name              string   `json:"name"`
	Port              uint16   `json:"port"`
	PreviousAddresses []string `json:"previous_addresses"`
}

// bigRedHLiveEntry is one entry of the live.json servers map.
type bigRedHLiveEntry struct {
	Listed bool   `json:"listed"`
	Online bool   `json:"online"`
	Users  uint16 `json:"users"`
}

// bigRedHLive is the live.json document.
type bigRedHLive struct {
	CheckedAt string                      `json:"checked_at"`
	Servers   map[string]bigRedHLiveEntry `json:"servers"`
}

// BigRedHClient fetches the BigRedH JSON directory.
type BigRedHClient struct {
	ServersURL string
	LiveURL    string
	HTTPClient *http.Client
}

// NewBigRedHClient builds a client with the default URLs and a 15
// second request timeout.
func NewBigRedHClient() *BigRedHClient {
	return &BigRedHClient{
		ServersURL: DefaultBigRedHServersURL,
		LiveURL:    DefaultBigRedHLiveURL,
		HTTPClient: &http.Client{Timeout: 15 * time.Second},
	}
}

// Fetch downloads servers.json and live.json and converts them to
// normalized server records. Entries with no host are dropped.
// Live status comes from live.json; a server missing from live.json
// is offline with an unknown user count. The returned time is the
// live.json checked_at, or zero when it cannot be parsed.
func (c *BigRedHClient) Fetch() ([]core.ServerRecord, time.Time, error) {
	servers, err := c.fetchServers()
	if err != nil {
		return nil, time.Time{}, err
	}
	live, checkedAt, err := c.fetchLive()
	if err != nil {
		return nil, time.Time{}, err
	}
	records := make([]core.ServerRecord, 0, len(servers))
	for key, srv := range servers {
		if srv.Host == "" {
			continue
		}
		rec := core.ServerRecord{
			Protocol:    "hotline",
			Name:        srv.Name,
			Host:        srv.Host,
			Port:        srv.Port,
			Address:     key,
			Description: srv.Description,
			FirstSeen:   parseBigRedHDate(srv.FirstSeen),
			LastSeen:    parseBigRedHDate(srv.LastSeen),
			Sources:     append([]string(nil), srv.ListedBy...),
			Federated:   true,
		}
		if len(rec.Sources) == 0 {
			rec.Sources = []string{BigRedHTrackerHost}
		}
		if entry, ok := live[key]; ok {
			rec.Online = entry.Online
			rec.Users = entry.Users
			rec.UsersKnown = true
		}
		records = append(records, rec)
	}
	return records, checkedAt, nil
}

func (c *BigRedHClient) fetchServers() (map[string]bigRedHServer, error) {
	req, err := http.NewRequest("GET", c.ServersURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", BigRedHUserAgent)
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("bigredh: fetch servers.json: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("bigredh: servers.json returned %s", resp.Status)
	}
	var servers map[string]bigRedHServer
	if err := json.NewDecoder(resp.Body).Decode(&servers); err != nil {
		return nil, fmt.Errorf("bigredh: parse servers.json: %w", err)
	}
	return servers, nil
}

func (c *BigRedHClient) fetchLive() (map[string]bigRedHLiveEntry, time.Time, error) {
	req, err := http.NewRequest("GET", c.LiveURL, nil)
	if err != nil {
		return nil, time.Time{}, err
	}
	req.Header.Set("User-Agent", BigRedHUserAgent)
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("bigredh: fetch live.json: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, time.Time{}, fmt.Errorf("bigredh: live.json returned %s", resp.Status)
	}
	var live bigRedHLive
	if err := json.NewDecoder(resp.Body).Decode(&live); err != nil {
		return nil, time.Time{}, fmt.Errorf("bigredh: parse live.json: %w", err)
	}
	checkedAt, _ := time.Parse(time.RFC3339, live.CheckedAt)
	return live.Servers, checkedAt, nil
}

// parseBigRedHDate parses the YYYY-MM-DD dates in servers.json.
func parseBigRedHDate(s string) time.Time {
	t, _ := time.Parse("2006-01-02", s)
	return t
}
