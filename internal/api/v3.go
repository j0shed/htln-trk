// v3 HTTP API for the tracker service, per TRACKER_SERVICE_SPEC.md.
// The JSON envelope is {data, error}. The server list is the merged,
// deduped directory from every store: static (promoted) entries,
// direct HTRK registrations, and federated servers from upstream
// trackers (BigRedH in v1). A registered or federated server is only
// listed once it has answered a liveness probe. The /api/trackers
// back-compat alias returns the old proxy shape so the web client
// Directory keeps working unchanged.
package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/j0shed/htln-trk/internal/core"
	"github.com/j0shed/htln-trk/internal/db"
)

// Version is the htln-trk version string, set by main.
var Version = "0.1.0"

// Envelope is the v3 HTTP API envelope.
type Envelope struct {
	Data  any    `json:"data"`
	Error string `json:"error,omitempty"`
}

// ServerDocument is one server in the v3 API. It is built from a
// core.ServerRecord, with a metadata object for the v3 shape.
type ServerDocument struct {
	Protocol    string         `json:"protocol"`
	Name        string         `json:"name"`
	Host        string         `json:"host"`
	Address     string         `json:"address"`
	Port        uint16         `json:"port"`
	Users       uint16         `json:"users"`
	UsersKnown  bool           `json:"users_known"`
	Description string         `json:"description"`
	Online      bool           `json:"online"`
	TLS         bool           `json:"tls"`
	Software    string         `json:"software,omitempty"`
	Version     string         `json:"version,omitempty"`
	FirstSeen   time.Time      `json:"first_seen"`
	LastSeen    time.Time      `json:"last_seen"`
	Sources     []string       `json:"sources"`
	Federated   bool           `json:"federated"`
	Metadata    map[string]any `json:"metadata,omitempty"`
}

func serverDocumentFromRecord(rec core.ServerRecord) ServerDocument {
	doc := ServerDocument{
		Protocol:    rec.Protocol,
		Name:        rec.Name,
		Host:        rec.Host,
		Address:     rec.Address,
		Port:        rec.Port,
		Users:       rec.Users,
		UsersKnown:  rec.UsersKnown,
		Description: rec.Description,
		Online:      rec.Online,
		TLS:         rec.TLS,
		Software:    rec.Software,
		Version:     rec.Version,
		FirstSeen:   rec.FirstSeen,
		LastSeen:    rec.LastSeen,
		Sources:     rec.Sources,
		Federated:   rec.Federated,
		Metadata: map[string]any{
			"tls":      rec.TLS,
			"software": rec.Software,
		},
	}
	return doc
}

// ServerListDocument is the GET /api/v1/servers response.
type ServerListDocument struct {
	Servers []ServerDocument `json:"servers"`
	Total   int              `json:"total"`
	Page    int              `json:"page"`
	Limit   int              `json:"limit"`
}

// TrackerDocument is one tracker in the GET /api/v1/trackers response.
type TrackerDocument struct {
	Name        string    `json:"name"`
	Host        string    `json:"host"`
	Port        uint16    `json:"port"`
	Address     string    `json:"address"`
	Protocol    string    `json:"protocol"`
	Description string    `json:"description"`
	Status      string    `json:"status"`
	ServerCount int       `json:"server_count"`
	OnlineCount int       `json:"online_count"`
	LatencyMs   int64     `json:"latency_ms"`
	LastFetch   time.Time `json:"last_fetch"`
	LastSuccess time.Time `json:"last_success"`
	LastError   string    `json:"last_error,omitempty"`
	FirstSeen   time.Time `json:"first_seen"`
}

// TrackerInfoDocument is the GET /api/v1/tracker/info response.
type TrackerInfoDocument struct {
	Name              string   `json:"name"`
	Version           string   `json:"version"`
	ProtocolVersions  []string `json:"protocol_versions"`
	FederationEnabled bool     `json:"federation_enabled"`
}

// TrackerStatsDocument is the GET /api/v1/tracker/stats response.
type TrackerStatsDocument struct {
	LocalServers     int   `json:"local_servers"`
	FederatedServers int   `json:"federated_servers"`
	TotalServers     int   `json:"total_servers"`
	Bans             int   `json:"bans"`
	UptimeSeconds    int64 `json:"uptime_seconds"`
}

// LegacyServerDocument is one server in the /api/trackers back-compat
// alias, the same shape the tracker proxy returned.
type LegacyServerDocument struct {
	Name        string `json:"name"`
	Address     string `json:"address"`
	Port        uint16 `json:"port"`
	Description string `json:"description"`
	Users       uint16 `json:"users"`
	Online      bool   `json:"online"`
	Tracker     string `json:"tracker"`
}

// LegacyTrackersDocument is the /api/trackers back-compat alias.
type LegacyTrackersDocument struct {
	Updated string                 `json:"updated"`
	Servers []LegacyServerDocument `json:"servers"`
}

// allServerRecords merges every store into normalized records. Static
// entries are promoted and always listed. Registered and federated
// servers are only listed once verified and online: a server that has
// never answered a probe is never listed.
func (r *RestService) allServerRecords() ([]core.ServerRecord, error) {
	records := make([]core.ServerRecord, 0)
	if servers, err := r.staticServerStore.GetStaticServers(); err != nil {
		return nil, err
	} else {
		for _, srv := range servers {
			records = append(records, recordFromStatic(srv))
		}
	}
	if servers, err := r.registeredServerStore.GetAllRegisteredServers(); err != nil {
		return nil, err
	} else {
		for _, srv := range servers {
			if !srv.Verified || !srv.Online {
				continue
			}
			records = append(records, recordFromRegistered(srv))
		}
	}
	if servers, err := r.federatedServerStore.GetAllFederatedServers(); err != nil {
		return nil, err
	} else {
		for _, srv := range servers {
			if !srv.Verified || !srv.Online {
				continue
			}
			records = append(records, recordFromFederated(srv))
		}
	}
	return records, nil
}

func recordFromStatic(srv db.StaticServer) core.ServerRecord {
	return core.ServerRecord{
		Protocol:    "hotline",
		Name:        srv.Name,
		Host:        srv.Host,
		Port:        srv.Port,
		Address:     fmt.Sprintf("%s:%d", srv.Host, srv.Port),
		Users:       srv.UserCount,
		UsersKnown:  true,
		Description: srv.Description,
		Online:      true,
		FirstSeen:   srv.CreatedAt,
		LastSeen:    srv.CreatedAt,
		Sources:     []string{"static"},
		Federated:   false,
	}
}

func recordFromRegistered(srv db.RegisteredServer) core.ServerRecord {
	return core.ServerRecord{
		Protocol:    "hotline",
		Name:        srv.Name,
		Host:        srv.Host,
		Port:        srv.Port,
		Address:     fmt.Sprintf("%s:%d", srv.Host, srv.Port),
		Users:       srv.UserCount,
		UsersKnown:  true,
		Description: srv.Description,
		Online:      srv.Online,
		TLS:         srv.Reserved != 0,
		FirstSeen:   srv.FirstSeen,
		LastSeen:    srv.LastSeen,
		Sources:     []string{"direct"},
		Federated:   false,
	}
}

func recordFromFederated(srv db.FederatedServer) core.ServerRecord {
	return core.ServerRecord{
		Protocol:    "hotline",
		Name:        srv.Name,
		Host:        srv.Host,
		Port:        srv.Port,
		Address:     fmt.Sprintf("%s:%d", srv.Host, srv.Port),
		Users:       srv.UserCount,
		UsersKnown:  true,
		Description: srv.Description,
		Online:      srv.Online,
		TLS:         srv.Reserved != 0,
		FirstSeen:   srv.FirstSeen,
		LastSeen:    srv.LastSeen,
		Sources:     []string{srv.TrackerHost},
		Federated:   true,
	}
}

func writeEnvelope(w http.ResponseWriter, status int, data any, errMsg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(Envelope{Data: data, Error: errMsg})
}

func writeJSON(w http.ResponseWriter, status int, doc any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(doc)
}

// getServers serves GET /api/v1/servers?q=&page=&limit=&protocol=&online=.
// Search is a case-insensitive substring over name, description,
// hostname, and address. Default 100 per page, max 1000.
func (r *RestService) getServers(w http.ResponseWriter, request *http.Request) {
	records, err := r.allServerRecords()
	if err != nil {
		writeEnvelope(w, http.StatusInternalServerError, nil, err.Error())
		return
	}
	q := request.URL.Query().Get("q")
	protocol := request.URL.Query().Get("protocol")
	onlineOnly := request.URL.Query().Get("online") == "true" || request.URL.Query().Get("online") == "1"
	filtered := core.Filter(records, q, protocol, onlineOnly)

	limit := 100
	if v := request.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	if limit > 1000 {
		limit = 1000
	}
	page := 1
	if v := request.URL.Query().Get("page"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			page = n
		}
	}
	total := len(filtered)
	start := (page - 1) * limit
	if start > total {
		start = total
	}
	end := start + limit
	if end > total {
		end = total
	}
	docs := make([]ServerDocument, 0, end-start)
	for _, rec := range filtered[start:end] {
		docs = append(docs, serverDocumentFromRecord(rec))
	}
	writeEnvelope(w, http.StatusOK, ServerListDocument{
		Servers: docs,
		Total:   total,
		Page:    page,
		Limit:   limit,
	}, "")
}

// getServer serves GET /api/v1/servers/{addr}, one server by address.
func (r *RestService) getServer(w http.ResponseWriter, request *http.Request) {
	addr := request.PathValue("addr")
	records, err := r.allServerRecords()
	if err != nil {
		writeEnvelope(w, http.StatusInternalServerError, nil, err.Error())
		return
	}
	for _, rec := range core.Dedupe(records) {
		if rec.Address == addr {
			writeEnvelope(w, http.StatusOK, serverDocumentFromRecord(rec), "")
			return
		}
	}
	writeEnvelope(w, http.StatusNotFound, nil, "server not found: "+addr)
}

// getServerInfo serves GET /api/v1/servers/{addr}/info. The Info Port
// descriptor is cached, not a live probe. Empty in v1.
func (r *RestService) getServerInfo(w http.ResponseWriter, request *http.Request) {
	addr := request.PathValue("addr")
	records, err := r.allServerRecords()
	if err != nil {
		writeEnvelope(w, http.StatusInternalServerError, nil, err.Error())
		return
	}
	for _, rec := range core.Dedupe(records) {
		if rec.Address == addr {
			writeEnvelope(w, http.StatusOK, map[string]any{
				"address":    addr,
				"descriptor": nil,
			}, "")
			return
		}
	}
	writeEnvelope(w, http.StatusNotFound, nil, "server not found: "+addr)
}

// getTrackers serves GET /api/v1/trackers, the tracker registry.
func (r *RestService) getTrackers(w http.ResponseWriter, request *http.Request) {
	trackers, err := r.federatedTrackerStore.GetFederatedTrackers()
	if err != nil {
		writeEnvelope(w, http.StatusInternalServerError, nil, err.Error())
		return
	}
	docs := make([]TrackerDocument, 0, len(trackers))
	for _, trk := range trackers {
		servers, _ := r.federatedServerStore.GetFederatedServers(trk.Host, trk.Port)
		online := 0
		for _, srv := range servers {
			if srv.Online {
				online++
			}
		}
		status := trk.Status
		if status == "" {
			status = "unknown"
		}
		docs = append(docs, TrackerDocument{
			Name:        trk.Name,
			Host:        trk.Host,
			Port:        trk.Port,
			Address:     fmt.Sprintf("%s:%d", trk.Host, trk.Port),
			Protocol:    "htrk v1",
			Description: trk.Description,
			Status:      status,
			ServerCount: len(servers),
			OnlineCount: online,
			LatencyMs:   trk.LatencyMs,
			LastFetch:   trk.LastFetch,
			LastSuccess: trk.LastSuccess,
			LastError:   trk.LastError,
			FirstSeen:   trk.FirstSeen,
		})
	}
	writeEnvelope(w, http.StatusOK, docs, "")
}

// getTrackerInfo serves GET /api/v1/tracker/info.
func (r *RestService) getTrackerInfo(w http.ResponseWriter, request *http.Request) {
	writeEnvelope(w, http.StatusOK, TrackerInfoDocument{
		Name:              "htln-trk",
		Version:           Version,
		ProtocolVersions:  []string{"htrk v1"},
		FederationEnabled: false,
	}, "")
}

// getTrackerStats serves GET /api/v1/tracker/stats.
func (r *RestService) getTrackerStats(w http.ResponseWriter, request *http.Request) {
	records, err := r.allServerRecords()
	if err != nil {
		writeEnvelope(w, http.StatusInternalServerError, nil, err.Error())
		return
	}
	merged := core.Dedupe(records)
	local := 0
	federated := 0
	for _, rec := range merged {
		if rec.Federated {
			federated++
		} else {
			local++
		}
	}
	writeEnvelope(w, http.StatusOK, TrackerStatsDocument{
		LocalServers:     local,
		FederatedServers: federated,
		TotalServers:     len(merged),
		Bans:             0,
		UptimeSeconds:    int64(time.Since(r.startedAt).Seconds()),
	}, "")
}

// getHealth serves GET /api/v1/health. No API key required.
func (r *RestService) getHealth(w http.ResponseWriter, request *http.Request) {
	writeEnvelope(w, http.StatusOK, map[string]any{
		"ok":      true,
		"version": Version,
	}, "")
}

// getTrackersLegacy serves GET /api/trackers, the back-compat alias
// returning the old proxy shape: {"updated", "servers": [{name,
// address, port, description, users, online, tracker}]}.
func (r *RestService) getTrackersLegacy(w http.ResponseWriter, request *http.Request) {
	records, err := r.allServerRecords()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	merged := core.Dedupe(records)
	core.SortServers(merged)
	docs := make([]LegacyServerDocument, 0, len(merged))
	for _, rec := range merged {
		tracker := ""
		if len(rec.Sources) > 0 {
			tracker = rec.Sources[0]
			for _, s := range rec.Sources[1:] {
				tracker += ", " + s
			}
		}
		docs = append(docs, LegacyServerDocument{
			Name:        rec.Name,
			Address:     rec.Host,
			Port:        rec.Port,
			Description: rec.Description,
			Users:       rec.Users,
			Online:      rec.Online,
			Tracker:     tracker,
		})
	}
	writeJSON(w, http.StatusOK, LegacyTrackersDocument{
		Updated: time.Now().UTC().Format(time.RFC3339),
		Servers: docs,
	})
}

// registerV3Routes adds the v3 API routes and the back-compat alias.
// Read endpoints are public; the directory is public data.
func (r *RestService) registerV3Routes() {
	http.HandleFunc("GET /api/v1/servers", r.getServers)
	http.HandleFunc("GET /api/v1/servers/{addr}", r.getServer)
	http.HandleFunc("GET /api/v1/servers/{addr}/info", r.getServerInfo)
	http.HandleFunc("GET /api/v1/trackers", r.getTrackers)
	http.HandleFunc("GET /api/v1/tracker/info", r.getTrackerInfo)
	http.HandleFunc("GET /api/v1/tracker/stats", r.getTrackerStats)
	http.HandleFunc("GET /api/v1/health", r.getHealth)
	http.HandleFunc("GET /api/trackers", r.getTrackersLegacy)
}
