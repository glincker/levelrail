package dbaccess

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const mysqlMaxUserLen = 32

// MySQL manages accounts in one managed MySQL or MariaDB container. Only
// accounts for host '%' are managed; the platform's owner shares the database name.
type MySQL struct {
	Exec        Exec
	ContainerID string
	Database    string
	MariaDB     bool
}

func (m MySQL) shell() string {
	// ref: e99cf2d9348f
	if m.MariaDB {
		return `MYSQL_PWD="$MARIADB_ROOT_PASSWORD" exec mariadb -uroot --batch --skip-column-names`
	}
	return `MYSQL_PWD="$MYSQL_ROOT_PASSWORD" exec mysql -uroot --batch --skip-column-names`
}

// run pipes SQL over stdin, so no statement or password reaches argv.
func (m MySQL) run(ctx context.Context, sql string) (string, error) {
	return execScript(ctx, m.Exec, m.ContainerID, m.shell(), sql)
}

var mysqlSystemUsers = map[string]bool{"root": true, "mysql.sys": true, "mysql.session": true, "mysql.infoschema": true, "mariadb.sys": true, "healthcheck": true}

func (m MySQL) listSQL() string {
	if m.MariaDB {
		return "SELECT User, IF(JSON_VALUE(Priv, '$.account_locked') = 1, 'Y', 'N'), IFNULL(JSON_VALUE(Priv, '$.max_user_connections'), 0), " +
			"(SELECT COUNT(*) FROM information_schema.processlist p WHERE p.USER = g.User) FROM mysql.global_priv g WHERE Host = '%' ORDER BY User;\n"
	}
	return "SELECT User, account_locked, max_user_connections, " +
		"(SELECT COUNT(*) FROM information_schema.processlist p WHERE p.USER = u.User) FROM mysql.user u WHERE Host = '%' ORDER BY User;\n"
}

// ListRoles returns the accounts that can connect from any host.
func (m MySQL) ListRoles(ctx context.Context) ([]Role, error) {
	out, err := m.run(ctx, m.listSQL())
	if err != nil {
		return nil, fmt.Errorf("list roles: %w", err)
	}
	return parseMySQLRoles(out, m.Database)
}

func parseMySQLRoles(out, owner string) ([]Role, error) {
	var roles []Role
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimRight(line, "\r"), "\t")
		if len(f) != 4 {
			continue
		}
		limit, lerr := strconv.Atoi(f[2])
		conns, cerr := strconv.Atoi(f[3])
		if lerr != nil || cerr != nil {
			return nil, fmt.Errorf("dbaccess: unexpected account row for %q", f[0])
		}
		super := mysqlSystemUsers[f[0]] || f[0] == owner
		roles = append(roles, Role{Name: f[0], CanLogin: f[1] != "Y", Superuser: super, ConnLimit: limit, Connections: conns})
	}
	return roles, nil
}

func mysqlString(s string) string {
	return "'" + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), "'", "''") + "'"
}

// mysqlDatabaseIdent escapes the wildcards GRANT would otherwise read in a database name.
func mysqlDatabaseIdent(db string) string {
	r := strings.NewReplacer("`", "``", "_", `\_`, "%", `\%`)
	return "`" + r.Replace(db) + "`"
}

func mysqlPrivileges(p Preset) (string, error) {
	switch p {
	case PresetReadOnly:
		return "SELECT, SHOW VIEW", nil
	case PresetReadWrite:
		return "SELECT, INSERT, UPDATE, DELETE, SHOW VIEW, CREATE TEMPORARY TABLES, LOCK TABLES, EXECUTE", nil
	case PresetOwner:
		return "ALL PRIVILEGES", nil
	}
	return "", ErrPreset
}

// Create makes an account with the preset's privileges on the database.
// MySQL has no per-account expiry, so temporary accounts rely on the sweeper.
func (m MySQL) Create(ctx context.Context, in CreateParamsIn) (Credential, error) {
	if err := checkNewRole(in, m.Database, mysqlMaxUserLen); err != nil {
		return Credential{}, err
	}
	privs, err := mysqlPrivileges(in.Preset)
	if err != nil {
		return Credential{}, err
	}
	roles, err := m.ListRoles(ctx)
	if err != nil {
		return Credential{}, err
	}
	for _, r := range roles {
		if r.Name == in.Role {
			return Credential{}, ErrRoleExists
		}
	}
	password, err := GeneratePassword()
	if err != nil {
		return Credential{}, err
	}
	user := mysqlString(in.Role) + "@'%'"
	sql := "CREATE USER " + user + " IDENTIFIED BY " + mysqlString(password)
	if in.ConnLimit > 0 {
		sql += " WITH MAX_USER_CONNECTIONS " + strconv.Itoa(in.ConnLimit)
	}
	sql += ";\nGRANT " + privs + " ON " + mysqlDatabaseIdent(m.Database) + ".* TO " + user + ";\n"
	if _, err := m.run(ctx, sql); err != nil {
		_, _ = m.run(context.WithoutCancel(ctx), "DROP USER IF EXISTS "+user+";\n")
		return Credential{}, fmt.Errorf("create account %q: %w", in.Role, err)
	}
	return Credential{Role: in.Role, Password: password}, nil
}

// endSessions kills the account's open connections; one that already left is not an error.
func (m MySQL) endSessions(ctx context.Context, name string) error {
	out, err := m.run(ctx, "SELECT ID FROM information_schema.processlist WHERE USER = "+mysqlString(name)+";\n")
	if err != nil {
		return err
	}
	for _, f := range strings.Fields(out) {
		id, perr := strconv.ParseInt(f, 10, 64)
		if perr != nil {
			continue
		}
		var se *StatementError
		if _, err := m.run(ctx, "KILL "+strconv.FormatInt(id, 10)+";\n"); err != nil && !errors.As(err, &se) {
			return err
		}
	}
	return nil
}

// Rotate sets a new password and ends the account's sessions.
func (m MySQL) Rotate(ctx context.Context, name string) (Credential, error) {
	if err := checkMutable(ctx, m, name, m.Database); err != nil {
		return Credential{}, err
	}
	password, err := GeneratePassword()
	if err != nil {
		return Credential{}, err
	}
	if _, err := m.run(ctx, "ALTER USER "+mysqlString(name)+"@'%' IDENTIFIED BY "+mysqlString(password)+";\n"); err != nil {
		return Credential{}, fmt.Errorf("rotate account %q: %w", name, err)
	}
	if err := m.endSessions(ctx, name); err != nil {
		return Credential{}, fmt.Errorf("end sessions of %q: %w", name, err)
	}
	return Credential{Role: name, Password: password}, nil
}

// SetLogin locks or unlocks an account.
func (m MySQL) SetLogin(ctx context.Context, name string, login bool) error {
	if err := checkMutable(ctx, m, name, m.Database); err != nil {
		return err
	}
	lock := "LOCK"
	if login {
		lock = "UNLOCK"
	}
	if _, err := m.run(ctx, "ALTER USER "+mysqlString(name)+"@'%' ACCOUNT "+lock+";\n"); err != nil {
		return fmt.Errorf("set login for %q: %w", name, err)
	}
	if login {
		return nil
	}
	return m.endSessions(ctx, name)
}

func (m MySQL) drop(ctx context.Context, name string) error {
	if _, err := m.run(ctx, "DROP USER IF EXISTS "+mysqlString(name)+"@'%';\n"); err != nil {
		return fmt.Errorf("drop account %q: %w", name, err)
	}
	return m.endSessions(ctx, name)
}

// Drop removes an account; one that is already gone is not an error.
func (m MySQL) Drop(ctx context.Context, name string) error {
	if err := checkMutable(ctx, m, name, m.Database); err != nil {
		if errors.Is(err, ErrRoleNotFound) {
			return nil
		}
		return err
	}
	return m.drop(ctx, name)
}

// DropTemp removes a temporary account.
func (m MySQL) DropTemp(ctx context.Context, name string) error {
	if err := requireTemp(name); err != nil {
		return err
	}
	return m.drop(ctx, name)
}
