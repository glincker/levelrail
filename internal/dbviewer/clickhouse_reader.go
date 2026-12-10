package dbviewer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
)

// clickhouseReaderMarker is an empty settings profile named in the definition
// of every user Levelrail creates, so another user of that name is left alone.
const clickhouseReaderMarker = "levelrail_explorer_managed"

// ErrClickHouseForeignUser means someone else owns the explorer's user name.
var ErrClickHouseForeignUser = fmt.Errorf("%w: a ClickHouse user named %s already exists and Levelrail did not create it; rename or drop it so the explorer can create its own", ErrNotAllowed, ExplorerRole)

// SHOW GRANTS must match this exactly. No source privilege and no CREATE
// TEMPORARY TABLE, which every table function needs.
var clickhouseReaderGrants = []string{
	"GRANT SELECT ON *.* TO " + ExplorerRole,
	"REVOKE SELECT ON system.* FROM " + ExplorerRole,
	"GRANT SELECT ON system.columns TO " + ExplorerRole,
	"GRANT SELECT ON system.data_skipping_indices TO " + ExplorerRole,
	"GRANT SELECT ON system.tables TO " + ExplorerRole,
}

// The password arrives on the first stdin line so it is never an argument. An
// account that accepts a wrong password is not ours, so nothing runs as it.
const clickhouseReaderLogin = `IFS= read -r CLICKHOUSE_PASSWORD || exit 1; export CLICKHOUSE_PASSWORD; ` +
	`if CLICKHOUSE_PASSWORD=wrong clickhouse-client --user ` + ExplorerRole + ` --query "SELECT 1" >/dev/null 2>&1; then exit 5; fi; `

const (
	// clickhouseOpenExit is the login script's exit code for such an account.
	clickhouseOpenExit = 5
	clickhouseLoginOK  = "levelrail-login-ok"
)

// The probe prints nothing when the user is absent, else its definition, then
// its grants and a marker line when the stored password logs in.
var clickhouseReaderProbe = []string{"sh", "-c",
	`IFS= read -r p || exit 1; ` +
		`def=$(clickhouse-client --format=TSVRaw --query "SHOW CREATE USER ` + ExplorerRole + `" 2>&1) || ` +
		`{ case "$def" in *UNKNOWN_USER*) exit 0;; esac; printf '%s\n' "$def" >&2; exit 4; }; printf '%s\n' "$def"; ` +
		`CLICKHOUSE_PASSWORD="$p" clickhouse-client --user ` + ExplorerRole + ` --query "SHOW GRANTS" 2>/dev/null && echo ` + clickhouseLoginOK + `; exit 0`}

var clickhouseReaderApply = []string{"sh", "-c", `exec clickhouse-client --multiquery`}

// SHOW CREATE USER writes float settings as "15.", so the dot is dropped before comparing.
var clickhouseFloatDot = regexp.MustCompile(`(\d)\.( |,|$)`)

// clickhouseReaderSettings pins readonly and puts a ceiling on every limit the
// explorer passes. readonly=2 still lets the client send those limits.
func clickhouseReaderSettings(lim Limits) string {
	// ref: 2d78884d5e0b
	parts := []string{"readonly = 2"}
	for _, l := range clickhouseLimits(lim) {
		if l.fixed {
			parts = append(parts, l.name+" = '"+l.value+"' CONST")
			continue
		}
		parts = append(parts, l.name+" = "+l.value+" MIN 1 MAX "+l.value)
	}
	return strings.Join(parts, ", ")
}

// clickhouseReaderSQL stays HOST NONE until the grants are narrowed, so a partial
// run fails closed. replace drops any extra grant or role from our own user.
func clickhouseReaderSQL(passwordHash string, lim Limits, replace bool) string {
	create := "CREATE USER "
	if replace {
		create += "OR REPLACE "
	}
	var b strings.Builder
	b.WriteString("CREATE SETTINGS PROFILE IF NOT EXISTS " + clickhouseReaderMarker + ";\n")
	b.WriteString(create + ExplorerRole + " IDENTIFIED WITH sha256_hash BY '" + passwordHash + "' HOST NONE SETTINGS PROFILE '" +
		clickhouseReaderMarker + "', " + clickhouseReaderSettings(lim) + ";\n")
	for _, g := range clickhouseReaderGrants {
		b.WriteString(g + ";\n")
	}
	b.WriteString("ALTER USER " + ExplorerRole + " HOST LOCAL;\n")
	return b.String()
}

type clickhouseReader struct {
	exists, ours, matches bool
}

// inspectClickHouseReader treats a user as ours when it names the marker, or
// when our random password is the one it checks.
func inspectClickHouseReader(out string, lim Limits) clickhouseReader {
	var def string
	var grants []string
	login := false
	for line := range strings.Lines(out) {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "CREATE USER "):
			def = line
		case strings.HasPrefix(line, "GRANT "), strings.HasPrefix(line, "REVOKE "):
			grants = append(grants, line)
		case line == clickhouseLoginOK:
			login = true
		}
	}
	if def == "" {
		return clickhouseReader{}
	}
	marked := strings.Contains(def, "PROFILE `"+clickhouseReaderMarker+"`")
	proven := login && strings.Contains(def, " IDENTIFIED WITH sha256_password ")
	want := slices.Clone(clickhouseReaderGrants)
	slices.Sort(want)
	slices.Sort(grants)
	access := " HOST LOCAL SETTINGS PROFILE `" + clickhouseReaderMarker + "`, " + clickhouseReaderSettings(lim)
	return clickhouseReader{
		exists:  true,
		ours:    marked || proven,
		matches: marked && proven && slices.Equal(grants, want) && strings.HasSuffix(clickhouseFloatDot.ReplaceAllString(def, "$1$2"), access),
	}
}

func probeClickHouseReader(ctx context.Context, ex Execer, containerID, password string, lim Limits) (clickhouseReader, error) {
	out, err := execText(ctx, ex, containerID, clickhouseReaderProbe, password+"\n")
	if err != nil {
		return clickhouseReader{}, fmt.Errorf("dbviewer: check clickhouse reader: %w", wrapExecError(ctx, err))
	}
	return inspectClickHouseReader(out, lim), nil
}

// EnsureClickHouseReader creates or repairs the explorer's login inside a
// running container, and reports whether it had to change anything.
func EnsureClickHouseReader(ctx context.Context, ex Execer, containerID, password string, lim Limits) (bool, error) {
	if password == "" || strings.ContainsAny(password, "\r\n") {
		return false, errors.New("dbviewer: clickhouse reader password is unusable")
	}
	state, err := probeClickHouseReader(ctx, ex, containerID, password, lim)
	switch {
	case err != nil:
		return false, err
	case state.matches:
		return false, nil
	case state.exists && !state.ours:
		return false, ErrClickHouseForeignUser
	}
	sum := sha256.Sum256([]byte(password))
	hash := hex.EncodeToString(sum[:])
	if _, err := execText(ctx, ex, containerID, clickhouseReaderApply, clickhouseReaderSQL(hash, lim, state.exists)); err != nil {
		// The client echoes the failing statement, so the hash is cut out.
		return false, errors.New("dbviewer: create clickhouse reader: " + strings.ReplaceAll(wrapExecError(ctx, err).Error(), hash, "[hidden]"))
	}
	return true, nil
}

func execText(ctx context.Context, ex Execer, containerID string, cmd []string, input string) (string, error) {
	rc, err := ex.ExecWithInput(ctx, containerID, cmd, strings.NewReader(input))
	if err != nil {
		return "", fmt.Errorf("dbviewer: exec: %w", err)
	}
	defer func() { _ = rc.Close() }()
	b, err := io.ReadAll(io.LimitReader(rc, 64<<10))
	return string(b), err
}
