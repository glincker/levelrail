package dbaccess

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
)

// UserManager manages logins inside one managed database, whatever the engine.
type UserManager interface {
	ListRoles(ctx context.Context) ([]Role, error)
	Create(ctx context.Context, in CreateParamsIn) (Credential, error)
	Rotate(ctx context.Context, name string) (Credential, error)
	SetLogin(ctx context.Context, name string, login bool) error
	Drop(ctx context.Context, name string) error
	DropTemp(ctx context.Context, name string) error
}

var (
	_ UserManager = Postgres{}
	_ UserManager = MySQL{}
	_ UserManager = Mongo{}
	_ UserManager = Redis{}
)

// ErrUnsupported is returned for a feature an engine does not have.
var ErrUnsupported = errors.New("not supported by this engine")

// errorQuoteRe drops the statement fragment MySQL echoes, which may hold a password.
var errorQuoteRe = regexp.MustCompile(`(?i)\bnear '.*`)

func execScript(ctx context.Context, x Exec, containerID, shell, stdin string) (string, error) {
	// ref: c89e99e66f7e
	rc, err := x.ExecWithInput(ctx, containerID, []string{"sh", "-c", shell}, strings.NewReader(stdin))
	if err != nil {
		return "", wrapClientExec(err)
	}
	defer func() { _ = rc.Close() }()
	out, err := io.ReadAll(rc)
	if err != nil {
		return "", wrapClientExec(err)
	}
	return string(out), nil
}

func wrapClientExec(err error) error {
	var ee *docker.ExecExitError
	if !errors.As(err, &ee) {
		return fmt.Errorf("dbaccess: exec: %w", err)
	}
	msg := fmt.Sprintf("statement failed (exit %d)", ee.ExitCode)
	for _, line := range strings.Split(ee.Stderr, "\n") {
		if strings.Contains(line, "ERROR") || strings.HasPrefix(line, "MongoServerError") {
			msg = errorQuoteRe.ReplaceAllString(strings.TrimSpace(line), "near (hidden)")
			break
		}
	}
	if len(msg) > 400 {
		msg = msg[:400]
	}
	return &StatementError{Message: msg}
}

// checkNewRole applies the shared name rules plus the engine's length limit.
func checkNewRole(in CreateParamsIn, admin string, maxLen int) error {
	if in.Temporary {
		if !strings.HasPrefix(in.Role, TempRolePrefix) || !roleNamePattern.MatchString(in.Role) {
			return fmt.Errorf("%w: temporary roles must start with %s", ErrRoleName, TempRolePrefix)
		}
	} else if err := ValidateRoleName(in.Role, admin); err != nil {
		return err
	}
	if len(in.Role) > maxLen {
		return fmt.Errorf("%w: this engine allows at most %d characters", ErrRoleName, maxLen)
	}
	if !ValidPreset(in.Preset) {
		return ErrPreset
	}
	return nil
}

// existing returns a mutable role, refusing platform and system logins.
func existing(ctx context.Context, m interface {
	ListRoles(ctx context.Context) ([]Role, error)
}, name, admin string) (Role, error) {
	roles, err := m.ListRoles(ctx)
	if err != nil {
		return Role{}, err
	}
	for _, r := range roles {
		if r.Name != name {
			continue
		}
		if Protected(r, admin) {
			return r, fmt.Errorf("%w: %q is a platform or system role", ErrProtected, name)
		}
		return r, nil
	}
	return Role{}, ErrRoleNotFound
}

func requireTemp(name string) error {
	if !strings.HasPrefix(name, TempRolePrefix) || !roleNamePattern.MatchString(name) {
		return fmt.Errorf("%w: %q is not a temporary role", ErrProtected, name)
	}
	return nil
}
