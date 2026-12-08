package db

import (
	"fmt"
	"gorm.io/gorm"
	"log"
	"time"
)

type RegisteredServer struct {
	PassID      uint32 `gorm:"primaryKey"`
	CreatedAt   time.Time
	UpdatedAt   time.Time
	DeletedAt   gorm.DeletedAt `gorm:"index"`
	Host        string
	Port        uint16
	Name        string
	Description string
	UserCount   uint16
	Reserved    uint16
	LastSeen    time.Time
	FirstSeen   time.Time
	// Liveness state, owned by the liveness loop. A server that has
	// never answered a probe is never listed. Verified means it
	// answered at least one probe; Online means it answered the last
	// probe and has fewer than MaxFailures consecutive failures.
	Online    bool
	Verified  bool
	Failures  int
	LastProbe time.Time
}

type RegisteredServerStore struct {
	db *gorm.DB
}

func NewRegisteredServerStore(db *gorm.DB) (*RegisteredServerStore, error) {
	if err := db.AutoMigrate(&RegisteredServer{}); err != nil {
		return nil, err
	}

	return &RegisteredServerStore{db}, nil
}

func (r *RegisteredServerStore) RegisterNewServer(passID uint32, host string, port uint16, name string, description string, userCount uint16, reserved uint16) error {

	now := time.Now()
	existing := RegisteredServer{}
	err := r.db.First(&existing, passID).Error
	if err == nil {
		// Heartbeat refresh: keep first seen and liveness state,
		// update only the registration fields and last seen.
		existing.Host = host
		existing.Port = port
		existing.Name = name
		existing.Description = description
		existing.UserCount = userCount
		existing.Reserved = reserved
		existing.LastSeen = now
		if saveErr := r.db.Save(&existing).Error; saveErr != nil {
			return fmt.Errorf("could not refresh server registration because of an internal error: %s", saveErr)
		}
		return nil
	}
	if err != gorm.ErrRecordNotFound {
		return fmt.Errorf("could not look up server registration because of an internal error: %s", err)
	}

	server := RegisteredServer{
		PassID:      passID,
		Host:        host,
		Port:        port,
		Name:        name,
		Description: description,
		UserCount:   userCount,
		Reserved:    reserved,
		LastSeen:    now,
		FirstSeen:   now,
	}

	if createError := r.db.Save(&server).Error; createError != nil {
		return fmt.Errorf("could not register server because of an internal error: %s", createError)
	}
	log.Printf("Registered new server: %s (%s:%d)", name, host, port)
	return nil
}

// GetRegisteredServer returns one registered server by PassID.
func (r *RegisteredServerStore) GetRegisteredServer(passID uint32) (RegisteredServer, error) {
	var server RegisteredServer
	err := r.db.First(&server, passID).Error
	return server, err
}

// SetRegisteredLiveness records a probe result. Only the liveness
// fields change; registration fields and first seen are untouched.
func (r *RegisteredServerStore) SetRegisteredLiveness(passID uint32, online, verified bool, failures int, lastProbe time.Time) error {
	return r.db.Model(&RegisteredServer{}).Where("pass_id = ?", passID).Select("Online", "Verified", "Failures", "LastProbe").Updates(RegisteredServer{
		Online:    online,
		Verified:  verified,
		Failures:  failures,
		LastProbe: lastProbe,
	}).Error
}

func (r *RegisteredServerStore) GetAllRegisteredServers() ([]RegisteredServer, error) {
	var servers []RegisteredServer
	if err := r.db.Find(&servers).Error; err != nil {
		return nil, err
	}

	return servers, nil
}

func (r *RegisteredServerStore) RemoveExpiredServers(expirationTime time.Duration) {
	var registeredServers []RegisteredServer

	r.db.Find(&registeredServers)

	for _, server := range registeredServers {
		if time.Since(server.LastSeen).Minutes() > expirationTime.Minutes() {
			r.db.Delete(&server).Commit()
			log.Printf("Removed expired server %s", server.Name)
		}
	}
}
