package dbaccess

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
)

const redisMaxUserLen = 40

// ErrRedisNoPassword means logins cannot restrict anything while the server is open.
var ErrRedisNoPassword = errors.New("turn on the Redis password first: without it anyone on the network connects with full access")

// RedisACL is one managed login as persisted by the platform. Only the password hash is kept.
type RedisACL struct {
	Database     string
	Role         string
	PasswordHash string
	Preset       Preset
	Enabled      bool
}

// RedisLedger persists logins, because Redis forgets ACL users when it restarts.
type RedisLedger interface {
	PutRedisACL(ctx context.Context, a RedisACL) error
	ListRedisACLs(ctx context.Context, database string) ([]RedisACL, error)
	DeleteRedisACL(ctx context.Context, database, role string) error
}

// redisLocks serializes ledger read-modify-write per database, so a rotate
// cannot write back a login that was disabled after it was read.
var redisLocks sync.Map

func (r Redis) lock(ctx context.Context) (func(), error) {
	// ref: 74946d3dd939
	v, _ := redisLocks.LoadOrStore(r.Database, make(chan struct{}, 1))
	ch := v.(chan struct{})
	select {
	case ch <- struct{}{}:
		return func() { <-ch }, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("dbaccess: wait for redis users of %q: %w", r.Database, ctx.Err())
	}
}

// Redis manages ACL users of one managed Redis or Valkey container.
type Redis struct {
	Exec        Exec
	ContainerID string
	Database    string
	Ledger      RedisLedger
}

// The default password rides in REDISCLI_AUTH, which the controller sets on the container.
const redisShell = `RTLS=""; [ -f /certs/tls.crt ] && RTLS="--tls --insecure -p 6380"; exec redis-cli $RTLS`

const redisGuardShell = `[ -n "$REDISCLI_AUTH" ] && echo yes || echo no`

func (r Redis) run(ctx context.Context, commands string) (string, error) {
	out, err := execScript(ctx, r.Exec, r.ContainerID, redisShell, commands)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(out, "\n") {
		for _, p := range []string{"ERR ", "NOAUTH", "WRONGPASS", "NOPERM"} {
			if strings.HasPrefix(line, p) {
				return "", &StatementError{Message: line}
			}
		}
	}
	return out, nil
}

func (r Redis) requirePassword(ctx context.Context) error {
	out, err := execScript(ctx, r.Exec, r.ContainerID, redisGuardShell, "")
	if err != nil {
		return err
	}
	if strings.TrimSpace(out) != "yes" {
		return &StatementError{Message: ErrRedisNoPassword.Error()}
	}
	return nil
}

// ListRoles returns the server's ACL users.
func (r Redis) ListRoles(ctx context.Context) ([]Role, error) {
	out, err := r.run(ctx, "ACL LIST\n")
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	return parseRedisACL(out), nil
}

func parseRedisACL(out string) []Role {
	var roles []Role
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 || f[0] != "user" {
			continue
		}
		roles = append(roles, Role{Name: f[1], CanLogin: f[2] == "on", Superuser: f[1] == "default"})
	}
	return roles
}

func redisRules(p Preset) (string, error) {
	switch p {
	case PresetReadOnly:
		return "~* &* -@all +@read +@connection +info", nil
	case PresetReadWrite:
		return "~* &* -@all +@read +@write +@connection +@transaction -@dangerous +info", nil
	case PresetOwner:
		return "~* &* +@all -@admin", nil
	}
	return "", ErrPreset
}

func redisSetUser(a RedisACL) (string, error) {
	rules, err := redisRules(a.Preset)
	if err != nil {
		return "", err
	}
	state := "off"
	if a.Enabled {
		state = "on"
	}
	// Quoted because redis-cli reads stdin with shell-like splitting and # starts the hash.
	return `ACL SETUSER ` + a.Role + ` reset ` + state + ` "#` + a.PasswordHash + `" ` + rules + "\n", nil
}

func (r Redis) apply(ctx context.Context, a RedisACL) error {
	cmd, err := redisSetUser(a)
	if err != nil {
		return err
	}
	_, err = r.run(ctx, cmd)
	return err
}

func (r Redis) newSecret() (string, string, error) {
	password, err := GeneratePassword()
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256([]byte(password))
	return password, hex.EncodeToString(sum[:]), nil
}

func (r Redis) record(ctx context.Context, name string) (RedisACL, error) {
	if err := checkMutable(ctx, r, name, r.Database); err != nil {
		return RedisACL{}, err
	}
	list, err := r.Ledger.ListRedisACLs(ctx, r.Database)
	if err != nil {
		return RedisACL{}, err
	}
	for _, a := range list {
		if a.Role == name {
			return a, nil
		}
	}
	return RedisACL{}, fmt.Errorf("%w: %q was not created here", ErrProtected, name)
}

// Create makes an ACL user and remembers it for restarts.
func (r Redis) Create(ctx context.Context, in CreateParamsIn) (Credential, error) {
	if err := checkNewRole(in, "", redisMaxUserLen); err != nil {
		return Credential{}, err
	}
	if err := r.requirePassword(ctx); err != nil {
		return Credential{}, err
	}
	roles, err := r.ListRoles(ctx)
	if err != nil {
		return Credential{}, err
	}
	for _, role := range roles {
		if role.Name == in.Role {
			return Credential{}, ErrRoleExists
		}
	}
	password, hash, err := r.newSecret()
	if err != nil {
		return Credential{}, err
	}
	a := RedisACL{Database: r.Database, Role: in.Role, PasswordHash: hash, Preset: in.Preset, Enabled: true}
	if err := r.apply(ctx, a); err != nil {
		return Credential{}, fmt.Errorf("create user %q: %w", in.Role, err)
	}
	// A temporary user is not persisted: a restart should end it, not bring it back.
	if !in.Temporary {
		if err := r.Ledger.PutRedisACL(ctx, a); err != nil {
			_ = r.del(context.WithoutCancel(ctx), in.Role)
			return Credential{}, fmt.Errorf("remember user %q: %w", in.Role, err)
		}
	}
	return Credential{Role: in.Role, Password: password}, nil
}

// Rotate sets a new password and ends the user's connections.
func (r Redis) Rotate(ctx context.Context, name string) (Credential, error) {
	unlock, err := r.lock(ctx)
	if err != nil {
		return Credential{}, err
	}
	defer unlock()
	a, err := r.record(ctx, name)
	if err != nil {
		return Credential{}, err
	}
	password, hash, err := r.newSecret()
	if err != nil {
		return Credential{}, err
	}
	a.PasswordHash = hash
	if err := r.apply(ctx, a); err != nil {
		return Credential{}, fmt.Errorf("rotate user %q: %w", name, err)
	}
	if err := r.Ledger.PutRedisACL(ctx, a); err != nil {
		return Credential{}, fmt.Errorf("remember user %q: %w", name, err)
	}
	if _, err := r.run(ctx, "CLIENT KILL USER "+name+"\n"); err != nil {
		return Credential{}, fmt.Errorf("end connections of %q: %w", name, err)
	}
	return Credential{Role: name, Password: password}, nil
}

// SetLogin turns a user on or off.
func (r Redis) SetLogin(ctx context.Context, name string, login bool) error {
	unlock, err := r.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	a, err := r.record(ctx, name)
	if err != nil {
		return err
	}
	a.Enabled = login
	if err := r.Ledger.PutRedisACL(ctx, a); err != nil {
		return fmt.Errorf("remember user %q: %w", name, err)
	}
	if err := r.apply(ctx, a); err != nil {
		return fmt.Errorf("set login for user %q: %w", name, err)
	}
	if login {
		return nil
	}
	_, err = r.run(ctx, "CLIENT KILL USER "+name+"\n")
	return err
}

// del removes the user; ACL DELUSER also drops its connections.
func (r Redis) del(ctx context.Context, name string) error {
	if _, err := r.run(ctx, "ACL DELUSER "+name+"\n"); err != nil {
		return fmt.Errorf("drop user %q: %w", name, err)
	}
	return nil
}

// Drop forgets and removes a user; one that is already gone is not an error.
func (r Redis) Drop(ctx context.Context, name string) error {
	unlock, err := r.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	if err := checkMutable(ctx, r, name, r.Database); err != nil && !errors.Is(err, ErrRoleNotFound) {
		return err
	}
	if !roleNamePattern.MatchString(name) {
		return ErrRoleName
	}
	if err := r.Ledger.DeleteRedisACL(ctx, r.Database, name); err != nil {
		return fmt.Errorf("forget user %q: %w", name, err)
	}
	return r.del(ctx, name)
}

// DropTemp removes a temporary user.
func (r Redis) DropTemp(ctx context.Context, name string) error {
	if err := requireTemp(name); err != nil {
		return err
	}
	return r.del(ctx, name)
}

// Restore re-creates remembered users the server no longer has and returns how many.
func (r Redis) Restore(ctx context.Context) (int, error) {
	unlock, err := r.lock(ctx)
	if err != nil {
		return 0, err
	}
	defer unlock()
	want, err := r.Ledger.ListRedisACLs(ctx, r.Database)
	if err != nil || len(want) == 0 {
		return 0, err
	}
	roles, err := r.ListRoles(ctx)
	if err != nil {
		return 0, err
	}
	have := make(map[string]bool, len(roles))
	for _, role := range roles {
		have[role.Name] = true
	}
	n := 0
	for _, a := range want {
		if have[a.Role] {
			continue
		}
		if err := r.apply(ctx, a); err != nil {
			return n, fmt.Errorf("restore user %q: %w", a.Role, err)
		}
		n++
	}
	return n, nil
}
