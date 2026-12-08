package registry

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"gorm.io/gorm"
	"log"
	"github.com/j0shed/htln-trk/internal/adapter/hotline"
	"github.com/j0shed/htln-trk/internal/config"
	"github.com/j0shed/htln-trk/internal/core"
	"github.com/j0shed/htln-trk/internal/db"
	"github.com/j0shed/htln-trk/internal/proto/client"
	"github.com/j0shed/htln-trk/internal/proto/server"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Registry struct {
	db                    *gorm.DB
	cfg                   *config.Config
	passwordConfig        *config.PasswordConfig
	federatedTrackerStore *db.FederatedTrackerStore
	federatedServerStore  *db.FederatedServerStore
	staticServerStore     *db.StaticServerStore
	registeredServerStore *db.RegisteredServerStore
	probeSem              chan struct{}
}

const (
	// maxConcurrentProbes bounds how many liveness probes run at once.
	maxConcurrentProbes = 8
	// bigRedHTrackerPort is the port recorded for the BigRedH source tracker.
	bigRedHTrackerPort = 5498
)

var (
	RegistryInstance *Registry
)

func NewRegistry(cfg *config.Config, passwordConfig *config.PasswordConfig) error {
	var database *gorm.DB
	var err error

	if database, err = db.GetDB(); err != nil {
		return fmt.Errorf("error while getting internal DB connection: %s", err)
	}

	federatedTrackerStore, err := db.NewFederatedTrackerStore(database)

	if err != nil {
		return fmt.Errorf("error while initializing federated tracker store: %s", err)
	}

	federatedServerStore, err := db.NewFederatedServerStore(database)

	if err != nil {
		return fmt.Errorf("error while initializing federated server store: %s", err)
	}

	staticServerStore, err := db.NewStaticServerStore(database)

	if err != nil {
		return fmt.Errorf("error while initializing static server store: %s", err)
	}

	registeredServerStore, err := db.NewRegisteredServerStore(database)

	if err != nil {
		return fmt.Errorf("error while initializing registered server store: %s", err)
	}

	newReg := &Registry{
		db:                    database,
		cfg:                   cfg,
		passwordConfig:        passwordConfig,
		federatedTrackerStore: federatedTrackerStore,
		federatedServerStore:  federatedServerStore,
		staticServerStore:     staticServerStore,
		registeredServerStore: registeredServerStore,
		probeSem:              make(chan struct{}, maxConcurrentProbes),
	}

	// Seed the BigRedH source tracker so it shows in the tracker
	// registry even before the first poll. BigRedH is an HTTP JSON
	// source, not an HTRK endpoint.
	if cfg.BigRedH.Enabled {
		if _, err := newReg.federatedTrackerStore.GetFederatedTracker(hotline.BigRedHTrackerHost, bigRedHTrackerPort); err != nil {
			if _, err := newReg.federatedTrackerStore.RegisterFederatedTracker(hotline.BigRedHTrackerHost, bigRedHTrackerPort, "BigRedH", "BigRedH aggregator (HTTP JSON source)", 0, 0); err != nil {
				return err
			}
		}
	}

	for idx, entry := range cfg.TrackerFederation.TrackerEntries {
		trackerHost, err := entry.GetHost()
		if err != nil {
			return err
		}

		trackerPort, err := entry.GetPort()
		if err != nil {
			return err
		}

		if _, err := newReg.federatedTrackerStore.RegisterFederatedTracker(trackerHost, trackerPort, entry.Name, entry.Description, entry.UserCount, uint16(idx)); err != nil {
			return err
		}
	}

	for idx, entry := range cfg.StaticEntries {
		var host string
		var port uint16
		order := uint16(idx)

		if host, err = entry.GetHost(); err != nil {
			return err
		}

		if port, err = entry.GetPort(); err != nil {
			return err
		}

		if _, err := newReg.staticServerStore.RegisterStaticServer(host, port, entry.Name, entry.Description, entry.UserCount, order); err != nil {
			return err
		}

	}

	ticker := time.NewTicker(1 * time.Minute)
	go func() {
		for {
			select {
			case <-ticker.C:
				newReg.registeredServerStore.RemoveExpiredServers(cfg.ServerExpiration)
			}
		}
	}()

	// Liveness probing: probe before first listing, recheck hourly.
	go newReg.livenessLoop()

	// BigRedH JSON source: poll on the configured interval.
	go newReg.bigRedHLoop()

	RegistryInstance = newReg
	return nil

}

// probeDue reports whether a server is due for a probe. A server that
// has never been probed is due immediately. An unverified server with
// fewer than MaxFailures consecutive failures is probed on the
// unverified interval so a new registration is listed quickly. Every
// other server is probed on the recheck interval.
func (r *Registry) probeDue(verified bool, failures int, lastProbe time.Time) bool {
	if lastProbe.IsZero() {
		return true
	}
	interval := r.cfg.Liveness.RecheckInterval
	if !verified && failures < r.cfg.Liveness.MaxFailures {
		interval = r.cfg.Liveness.UnverifiedInterval
	}
	return time.Since(lastProbe) >= interval
}

// livenessLoop probes due servers once a minute. Probes run in
// goroutines bounded by the semaphore so one slow server cannot stall
// the loop.
func (r *Registry) livenessLoop() {
	ticker := time.NewTicker(1 * time.Minute)
	for range ticker.C {
		r.probeAllServers()
	}
}

func (r *Registry) probeAllServers() {
	if servers, err := r.registeredServerStore.GetAllRegisteredServers(); err == nil {
		for _, srv := range servers {
			if r.probeDue(srv.Verified, srv.Failures, srv.LastProbe) {
				srv := srv
				go r.probeRegistered(srv)
			}
		}
	} else {
		log.Println(err)
	}
	if servers, err := r.federatedServerStore.GetAllFederatedServers(); err == nil {
		for _, srv := range servers {
			if r.probeDue(srv.Verified, srv.Failures, srv.LastProbe) {
				srv := srv
				go r.probeFederated(srv)
			}
		}
	} else {
		log.Println(err)
	}
}

// applyProbeResult folds one probe result into the stored liveness
// state. A success clears failures, marks the server verified and
// online. A failure grows the failure count; the server stays online
// until it hits MaxFailures consecutive failures, then it is delisted
// but kept in the record as last seen, not advertised.
func applyProbeResult(online bool, wasOnline, wasVerified bool, failures int, maxFailures int) (newOnline, newVerified bool, newFailures int) {
	if online {
		return true, true, 0
	}
	failures++
	if failures >= maxFailures {
		return false, wasVerified, failures
	}
	return wasOnline, wasVerified, failures
}

func (r *Registry) probeRegistered(srv db.RegisteredServer) {
	r.probeSem <- struct{}{}
	defer func() { <-r.probeSem }()
	online, err := hotline.Probe(srv.Host, srv.Port, r.cfg.Liveness.ProbeTimeout)
	if err != nil {
		log.Printf("Liveness probe failed for %s (%s:%d): %v", srv.Name, srv.Host, srv.Port, err)
	}
	newOnline, newVerified, newFailures := applyProbeResult(online, srv.Online, srv.Verified, srv.Failures, r.cfg.Liveness.MaxFailures)
	if err := r.registeredServerStore.SetRegisteredLiveness(srv.PassID, newOnline, newVerified, newFailures, time.Now()); err != nil {
		log.Println(err)
	}
	if online && !srv.Verified {
		log.Printf("Liveness probe verified %s (%s:%d)", srv.Name, srv.Host, srv.Port)
	}
}

func (r *Registry) probeFederated(srv db.FederatedServer) {
	r.probeSem <- struct{}{}
	defer func() { <-r.probeSem }()
	online, err := hotline.Probe(srv.Host, srv.Port, r.cfg.Liveness.ProbeTimeout)
	if err != nil {
		log.Printf("Liveness probe failed for %s (%s:%d): %v", srv.Name, srv.Host, srv.Port, err)
	}
	newOnline, newVerified, newFailures := applyProbeResult(online, srv.Online, srv.Verified, srv.Failures, r.cfg.Liveness.MaxFailures)
	if err := r.federatedServerStore.SetFederatedLiveness(srv.TrackerHost, srv.TrackerPort, srv.Host, srv.Port, newOnline, newVerified, newFailures, time.Now()); err != nil {
		log.Println(err)
	}
}

// bigRedHLoop fetches the BigRedH JSON directory on the configured
// interval. BigRedH is a source, not a dependency: a failed poll is
// logged and the last good list stays in SQLite.
func (r *Registry) bigRedHLoop() {
	if !r.cfg.BigRedH.Enabled {
		return
	}
	r.pollBigRedH()
	ticker := time.NewTicker(r.cfg.BigRedH.PollInterval)
	for range ticker.C {
		r.pollBigRedH()
	}
}

func (r *Registry) pollBigRedH() {
	client := hotline.NewBigRedHClient()
	client.ServersURL = r.cfg.BigRedH.ServersURL
	client.LiveURL = r.cfg.BigRedH.LiveURL
	start := time.Now()
	records, _, err := client.Fetch()
	latency := time.Since(start).Milliseconds()
	if err != nil {
		log.Printf("BigRedH poll failed: %v", err)
		if herr := r.federatedTrackerStore.UpdateTrackerHealth(hotline.BigRedHTrackerHost, bigRedHTrackerPort, "error", latency, err.Error(), "", false); herr != nil {
			log.Println(herr)
		}
		return
	}
	for _, rec := range records {
		_, err := r.federatedServerStore.GetFederatedServer(hotline.BigRedHTrackerHost, bigRedHTrackerPort, rec.Host, rec.Port)
		if err != nil {
			// New server: trust BigRedH's live status for the first
			// listing, then the liveness loop rechecks it directly.
			if _, err := r.federatedServerStore.RegisterFederatedServer(hotline.BigRedHTrackerHost, bigRedHTrackerPort, rec.Host, rec.Port, rec.Name, rec.Description, rec.Users, 0, 0); err != nil {
				log.Println(err)
				continue
			}
			if err := r.federatedServerStore.SetFederatedLiveness(hotline.BigRedHTrackerHost, bigRedHTrackerPort, rec.Host, rec.Port, rec.Online, true, 0, time.Now()); err != nil {
				log.Println(err)
			}
		} else {
			// Existing server: update descriptive fields only, so a
			// BigRedH poll never overwrites local liveness state.
			if err := r.federatedServerStore.UpdateFederatedServer(hotline.BigRedHTrackerHost, bigRedHTrackerPort, rec.Host, rec.Port, rec.Name, rec.Description, rec.Users, 0, 0); err != nil {
				log.Println(err)
			}
		}
	}
	if err := r.federatedTrackerStore.UpdateTrackerHealth(hotline.BigRedHTrackerHost, bigRedHTrackerPort, "answering", latency, "", listHash(records), true); err != nil {
		log.Println(err)
	}
	log.Printf("BigRedH poll: %d servers in %dms", len(records), latency)
}

// listHash hashes the sorted server addresses of a fetch, so a tracker
// returning the same list for days can be flagged stale.
func listHash(records []core.ServerRecord) string {
	keys := make([]string, 0, len(records))
	for _, rec := range records {
		keys = append(keys, rec.Host+":"+strconv.Itoa(int(rec.Port)))
	}
	sort.Strings(keys)
	sum := sha256.Sum256([]byte(strings.Join(keys, ",")))
	return hex.EncodeToString(sum[:])
}

func (r *Registry) getAllStaticServers() ([]client.ServerMessage, error) {
	var staticServers []db.StaticServer
	staticServers, err := r.staticServerStore.GetStaticServers()

	if err != nil {
		return nil, err
	}

	serverMessages := make([]client.ServerMessage, 0)

	for _, server := range staticServers {
		if serverMessage, err := client.BuildStaticServerMessage(server); err != nil {
			return nil, err
		} else {
			serverMessages = append(serverMessages, *serverMessage)
		}
	}

	return serverMessages, nil
}

func (r *Registry) getAllRegisteredServers() ([]client.ServerMessage, error) {
	var registeredServers []db.RegisteredServer
	registeredServers, err := r.registeredServerStore.GetAllRegisteredServers()

	if err != nil {
		return nil, err
	}

	serverMessages := make([]client.ServerMessage, 0)

	for _, server := range registeredServers {
		// Never list a server that has never answered a probe.
		if !server.Verified || !server.Online {
			continue
		}
		if serverMessage, err := client.BuildRegisteredServerMessage(server); err != nil {
			return nil, err
		} else {
			serverMessages = append(serverMessages, *serverMessage)
		}
	}

	return serverMessages, nil
}

func (r *Registry) getAllFederatedServers() ([]client.ServerMessage, error) {

	serverMessages := make([]client.ServerMessage, 0)

	var federatedTrackers []db.FederatedTracker
	federatedTrackers, err := r.federatedTrackerStore.GetFederatedTrackers()
	if err != nil {
		return nil, err
	}

	for _, tracker := range federatedTrackers {

		if serverMessage, err := client.BuildFederatedTrackerMessage(tracker); err != nil {
			return nil, err
		} else {
			serverMessages = append(serverMessages, *serverMessage)
		}

		federatedServers, err := r.federatedServerStore.GetFederatedServers(tracker.Host, tracker.Port)
		if err != nil {
			return nil, err
		}

		for _, server := range federatedServers {
			// Never list a server that has never answered a probe.
			if !server.Verified || !server.Online {
				continue
			}
			if serverMessage, err := client.BuildFederatedServerMessage(server); err != nil {
				return nil, err
			} else {
				serverMessages = append(serverMessages, *serverMessage)
			}
		}
	}

	return serverMessages, nil
}

func (r *Registry) serveClients() {
	server, err := net.Listen("tcp", r.cfg.ClientHost)
	if err != nil {
		log.Fatalln(err)
	}
	defer server.Close()

	log.Println("Tracker is accepting client connections on:", r.cfg.ClientHost)

	for {
		conn, err := server.Accept()
		if err != nil {
			log.Println("Failed to accept conn.", err)
			continue
		}

		go func(conn net.Conn) {
			defer func() {
				conn.Close()
			}()
			_, errorMsg := client.ReceiveTrackerHeaderMsg(conn)

			if errorMsg != nil {
				log.Println(errorMsg.ErrorMessage)
			} else {
				log.Printf("Serving hotline client connection from %s", conn.RemoteAddr().String())

				responseHeaderMsg := client.BuildHeaderMessage()
				if msgError := client.SendTrackerHeaderMsg(responseHeaderMsg, conn); msgError != nil {
					log.Println(msgError)
				}

				var staticServerMessages []client.ServerMessage

				if staticServerMessages, err = r.getAllStaticServers(); err != nil {
					log.Println(err)
				}

				var registeredServerMessages []client.ServerMessage

				if registeredServerMessages, err = r.getAllRegisteredServers(); err != nil {
					log.Println(err)
				}

				var federatedServerMessages []client.ServerMessage

				if federatedServerMessages, err = r.getAllFederatedServers(); err != nil {
					log.Println(err)
				}

				var serverMessages []client.ServerMessage

				fedServerHeaderName := []byte(r.cfg.TrackerFederation.Header)

				federatedServerHeader := client.ServerMessage{
					IPAddr:          [4]byte{0, 0, 0, 0},
					Port:            [2]byte{0, 0},
					NumUsers:        [2]byte{0, 0},
					Reserved:        [2]byte{0, 0},
					NameSize:        byte(len(fedServerHeaderName)),
					Name:            fedServerHeaderName,
					DescriptionSize: 0,
					Description:     nil,
				}

				serverMessages = append(serverMessages, staticServerMessages...)
				serverMessages = append(serverMessages, registeredServerMessages...)
				serverMessages = append(serverMessages, federatedServerHeader)
				serverMessages = append(serverMessages, federatedServerMessages...)

				update := client.BuildUpdateMessage(serverMessages)

				if msgError := client.SendUpdateMessage(update, conn); msgError != nil {
					log.Println(msgError)
				}

				for _, staticServerMsg := range serverMessages {
					if msgError := client.SendServerRegistry(staticServerMsg, conn); msgError != nil {
						log.Println(msgError)
					}
				}

				client.ReceiveTrackerHeaderMsg(conn)
			}

		}(conn)
	}
}

func (r *Registry) serveServers() {

	log.Println("Tracker is accepting server connections on:", r.cfg.ServerHost)
	hostAddr, err := net.ResolveUDPAddr("udp4", r.cfg.ServerHost)

	conn, err := net.ListenUDP("udp4", hostAddr)
	if err != nil {
		log.Println(err)
	}

	for true {

		block := make([]byte, 2048)
		n, addr, err := conn.ReadFromUDP(block)
		if err != nil {
			log.Println(err)
			continue
		}

		if serverReg, pError := server.ReadServerRegistration(block[:n]); pError != nil {
			log.Println(pError)
		} else {

			passIdArray := make([]byte, 4)
			passIdArray[0] = serverReg.PassId[0]
			passIdArray[1] = serverReg.PassId[1]
			passIdArray[2] = serverReg.PassId[2]
			passIdArray[3] = serverReg.PassId[3]
			passID := binary.BigEndian.Uint32(passIdArray)

			host := addr.IP.String()

			portArray := make([]byte, 2)
			portArray[0] = serverReg.Port[0]
			portArray[1] = serverReg.Port[1]
			port := binary.BigEndian.Uint16(portArray)

			serverName := string(serverReg.Name)

			description := string(serverReg.Description)

			userCountArray := make([]byte, 2)
			userCountArray[0] = serverReg.NumberOfUsers[0]
			userCountArray[1] = serverReg.NumberOfUsers[1]
			userCount := binary.BigEndian.Uint16(userCountArray)

			reserved := binary.BigEndian.Uint16(serverReg.Reserved[:])

			var validServer = true
			if r.cfg.EnablePasswords == true {

				passwdString := string(serverReg.Password)

				if !CheckPassword(passwdString, *r.passwordConfig) {
					log.Printf("Rejected server %s / %s because of invalid password", serverName, addr.IP.String())
					validServer = false
				}

			}

			if validServer {
				err := r.registeredServerStore.RegisterNewServer(passID, host, port, serverName, description, userCount, reserved)
				if err != nil {
					log.Println(err)
				}
			}

			//log.Printf("Registered server %s / %s", serverName, addr.IP.String())

		}
	}
}

func (r *Registry) handleFederatedTrackers() {

	if r.cfg.TrackerFederation.Enabled {

		r.pollFederatedTrackers()

		ticker := time.NewTicker(r.cfg.TrackerFederation.PollFrequency)
		go func() {
			for {
				select {
				case <-ticker.C:
					r.pollFederatedTrackers()
				}
			}
		}()
	}

}

func (r *Registry) pollFederatedTrackers() {
	if trackers, err := r.federatedTrackerStore.GetFederatedTrackers(); err != nil {
		log.Println(err)
	} else {
		for _, tracker := range trackers {
			go r.pollFederatedTracker(tracker.Host, tracker.Port)
		}
	}

}

func (r *Registry) pollFederatedTracker(trackerHost string, trackerPort uint16) {
	conn, err := net.Dial("tcp", trackerHost+":"+strconv.Itoa(int(trackerPort)))

	defer func(conn net.Conn) {
		if conn != nil {
			err := conn.Close()
			if err != nil {
				log.Println(err)
			}
		}
	}(conn)

	if err != nil {
		log.Println(err)
		return
	}

	if msgError := client.SendTrackerHeaderMsg(client.BuildHeaderMessage(), conn); msgError != nil {
		log.Println(msgError)
		return
	}

	if _, errorMsg := client.ReceiveTrackerHeaderMsg(conn); errorMsg != nil {
		log.Println(errorMsg)
		return
	}

	if updateMsg, errorMsg := client.ReceiveUpdateMessage(conn); errorMsg != nil {
		log.Println(errorMsg)
		return
	} else {
		log.Println("Received update message from federated tracker with ", binary.BigEndian.Uint16(updateMsg.SrvCount[:]), " servers")
		for i := 0; i < int(binary.BigEndian.Uint16(updateMsg.SrvCount[:])); i++ {
			if serverMsg, errorMsg := client.ReceiveServerRegistry(conn); errorMsg != nil {
				log.Println(errorMsg)
				return
			} else {

				serverIp := net.IPv4(serverMsg.IPAddr[0], serverMsg.IPAddr[1], serverMsg.IPAddr[2], serverMsg.IPAddr[3]).String()

				portArray := make([]byte, 2)
				portArray[0] = serverMsg.Port[0]
				portArray[1] = serverMsg.Port[1]
				port := binary.BigEndian.Uint16(portArray)

				userCountArray := make([]byte, 2)
				userCountArray[0] = serverMsg.NumUsers[0]
				userCountArray[1] = serverMsg.NumUsers[1]
				userCount := binary.BigEndian.Uint16(userCountArray)

				reserved := binary.BigEndian.Uint16(serverMsg.Reserved[:])

				_, err := r.federatedServerStore.GetFederatedServer(trackerHost, trackerPort, serverIp, port)

				if err == nil {
					if updateError := r.federatedServerStore.UpdateFederatedServer(trackerHost, trackerPort, serverIp, port, string(serverMsg.Name), string(serverMsg.Description), userCount, reserved, uint16(i)); updateError != nil {
						log.Println(updateError)
					}
				} else {
					if _, errorMsg := r.federatedServerStore.RegisterFederatedServer(trackerHost, trackerPort, serverIp, port, string(serverMsg.Name), string(serverMsg.Description), userCount, reserved, uint16(i)); errorMsg != nil {
						log.Println(errorMsg)
					}
				}
			}
		}
	}
}

func (r *Registry) Serve() {
	go r.serveClients()
	go r.handleFederatedTrackers()
	r.serveServers()
}
