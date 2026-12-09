package application

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

// DatabaseReadCopies finds the read copy near an app, and the login to read with.
type DatabaseReadCopies interface {
	ReadEndpoint(ctx context.Context, appNodeID, dbName string) (host string, port int, ok bool, err error)
	ReadLogin(ctx context.Context, dbName string) (user, password string, ok bool, err error)
}

func isReadField(field string) bool { return strings.HasPrefix(field, "read_") }

// resolveEnvRef resolves one reference. read_* fields point at a read copy in
// the app's zone, else the primary; read_url never carries the owner while a copy exists.
func (c *Controller) resolveEnvRef(ctx context.Context, desired *store.DesiredService, dbName, field, instance string) (string, error) {
	// ref: cf69676b4c3c
	// The primary path also runs every existence, binding and engine check.
	value, err := c.resolveDatabaseField(ctx, desired.NodeID, dbName, field, instance)
	if err != nil || !isReadField(field) || c.meshDB == nil || c.meshDB.Copies == nil {
		return value, err
	}
	var login *url.Userinfo
	if field == "read_url" {
		user, password, ok, err := c.meshDB.Copies.ReadLogin(ctx, dbName)
		if err != nil {
			return "", fmt.Errorf("database %q: %w", dbName, err)
		}
		if ok {
			login = url.UserPassword(user, password)
			if value, err = withLogin(value, login); err != nil {
				return "", fmt.Errorf("database %q: %w", dbName, err)
			}
		}
	}
	allowed, _, err := c.databaseScopeAllows(ctx, desired, dbName)
	if err != nil || !allowed {
		return value, err
	}
	host, port, ok, err := c.meshDB.Copies.ReadEndpoint(ctx, desired.NodeID, dbName)
	if err != nil {
		slog.Warn("reconcile: read copy lookup failed, using the primary", slog.String("database", dbName), slog.String("error", err.Error()))
		return value, nil
	}
	// Without the read login there is no copy to send this url to.
	if !ok || (field == "read_url" && login == nil) {
		return value, nil
	}
	switch field {
	case "read_host":
		return host, nil
	case "read_port":
		return strconv.Itoa(port), nil
	default:
		tlsEnabled, err := c.databaseTLSEnabled(ctx, dbName, store.EnginePostgres)
		if err != nil {
			return "", err
		}
		urlTLS := tlsEnabled && !c.databaseTLSOptional(ctx, dbName)
		u := url.URL{Scheme: database.ClientScheme(store.EnginePostgres), User: login, Host: net.JoinHostPort(host, strconv.Itoa(port)), Path: "/" + dbName}
		if urlTLS {
			u.RawQuery = url.Values{"sslmode": {"require"}}.Encode()
		}
		return u.String(), nil
	}
}

func withLogin(raw string, login *url.Userinfo) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		// The raw url holds a password, so the parse error must not quote it.
		return "", fmt.Errorf("the database url could not be parsed")
	}
	u.User = login
	return u.String(), nil
}
