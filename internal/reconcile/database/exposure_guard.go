package database

import (
	"net"

	"github.com/glincker/levelrail/internal/bindaddr"
	"github.com/glincker/levelrail/internal/store"
)

// Unauthenticated reports whether a database of engine accepts clients without a password.
// Redis-family engines depend on hasPassword (Dragonfly has one once TLS was switched on).
func Unauthenticated(engine string, hasPassword bool) bool {
	switch {
	case engine == store.EngineDynamoDB:
		return true
	case SupportsRedisPassword(engine):
		return !hasPassword
	}
	return false
}

// RefusesPublicBind reports whether publishing an unauthenticated database on bind would expose it.
func RefusesPublicBind(engine string, hasPassword bool, bind string) bool {
	if !Unauthenticated(engine, hasPassword) {
		return false
	}
	host, err := bindaddr.Resolve(bind)
	if err != nil {
		return true
	}
	ip := net.ParseIP(host)
	return ip == nil || !ip.IsLoopback()
}
