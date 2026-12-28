package dbaccess

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const mongoMaxUserLen = 40

// Mongo manages users of one managed MongoDB container. Users live in the
// admin database and get roles on the platform database only.
type Mongo struct {
	Exec        Exec
	ContainerID string
	Database    string
}

// The script arrives on stdin, so no password reaches argv. The root password is read from the environment.
const mongoShell = `f=$(mktemp) || exit 1; trap 'rm -f "$f"' EXIT; cat > "$f"; mongosh --quiet --norc "mongodb://127.0.0.1:27017/admin?directConnection=true" "$f"`

const mongoAuthJS = "db.auth(process.env.MONGO_INITDB_ROOT_USERNAME, process.env.MONGO_INITDB_ROOT_PASSWORD);\n"

const mongoMarker = "LR_JSON:"

func (m Mongo) run(ctx context.Context, js string) (string, error) {
	// ref: da6e955f8cee
	return execScript(ctx, m.Exec, m.ContainerID, mongoShell, mongoAuthJS+js+"\n")
}

// jsValue renders v as a JavaScript literal.
func jsValue(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "null"
	}
	return string(b)
}

type mongoUser struct {
	User         string            `json:"user"`
	Roles        []mongoRole       `json:"roles"`
	Restrictions []json.RawMessage `json:"authenticationRestrictions"`
}

type mongoRole struct {
	Role string `json:"role"`
	DB   string `json:"db"`
}

// ListRoles returns every user defined in the admin database.
func (m Mongo) ListRoles(ctx context.Context) ([]Role, error) {
	out, err := m.run(ctx, `print("`+mongoMarker+`" + JSON.stringify(db.getUsers({showAuthenticationRestrictions: true}).users));`)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	return parseMongoUsers(out, m.Database)
}

func parseMongoUsers(out, owner string) ([]Role, error) {
	_, raw, ok := strings.Cut(out, mongoMarker)
	if !ok {
		return nil, errors.New("dbaccess: the user listing returned nothing")
	}
	raw, _, _ = strings.Cut(raw, "\n")
	var users []mongoUser
	if err := json.Unmarshal([]byte(raw), &users); err != nil {
		return nil, fmt.Errorf("dbaccess: parse users: %w", err)
	}
	roles := make([]Role, 0, len(users))
	for _, u := range users {
		super := u.User == owner
		for _, r := range u.Roles {
			if r.Role == "root" || r.Role == "__system" {
				super = true
			}
		}
		roles = append(roles, Role{Name: u.User, CanLogin: len(u.Restrictions) == 0, Superuser: super})
	}
	return roles, nil
}

func mongoRoles(p Preset, database string) ([]mongoRole, error) {
	switch p {
	case PresetReadOnly:
		return []mongoRole{{Role: "read", DB: database}}, nil
	case PresetReadWrite:
		return []mongoRole{{Role: "readWrite", DB: database}}, nil
	case PresetOwner:
		return []mongoRole{{Role: "dbOwner", DB: database}}, nil
	}
	return nil, ErrPreset
}

// Create makes a user with the preset's role. MongoDB has no per-user
// connection limit or expiry, so temporary users rely on the sweeper.
func (m Mongo) Create(ctx context.Context, in CreateParamsIn) (Credential, error) {
	if err := checkNewRole(in, m.Database, mongoMaxUserLen); err != nil {
		return Credential{}, err
	}
	grant, err := mongoRoles(in.Preset, m.Database)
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
	js := "db.createUser({user: " + jsValue(in.Role) + ", pwd: " + jsValue(password) + ", roles: " + jsValue(grant) + "});"
	if _, err := m.run(ctx, js); err != nil {
		return Credential{}, fmt.Errorf("create user %q: %w", in.Role, err)
	}
	return Credential{Role: in.Role, Password: password}, nil
}

func mongoKill(name string) string {
	return "db.adminCommand({killAllSessions: [{user: " + jsValue(name) + `, db: "admin"}]});`
}

// Rotate sets a new password and ends the user's sessions.
func (m Mongo) Rotate(ctx context.Context, name string) (Credential, error) {
	if err := checkMutable(ctx, m, name, m.Database); err != nil {
		return Credential{}, err
	}
	password, err := GeneratePassword()
	if err != nil {
		return Credential{}, err
	}
	js := "db.updateUser(" + jsValue(name) + ", {pwd: " + jsValue(password) + "});\n" + mongoKill(name)
	if _, err := m.run(ctx, js); err != nil {
		return Credential{}, fmt.Errorf("rotate user %q: %w", name, err)
	}
	return Credential{Role: name, Password: password}, nil
}

// SetLogin blocks a user with a client address no one can have, or lifts it.
func (m Mongo) SetLogin(ctx context.Context, name string, login bool) error {
	if err := checkMutable(ctx, m, name, m.Database); err != nil {
		return err
	}
	restrictions := `[{clientSource: ["0.0.0.0/32"]}]`
	if login {
		restrictions = "[]"
	}
	js := "db.updateUser(" + jsValue(name) + ", {authenticationRestrictions: " + restrictions + "});"
	if !login {
		js += "\n" + mongoKill(name)
	}
	if _, err := m.run(ctx, js); err != nil {
		return fmt.Errorf("set login for user %q: %w", name, err)
	}
	return nil
}

func (m Mongo) drop(ctx context.Context, name string) error {
	js := "if (db.getUser(" + jsValue(name) + ") !== null) { db.dropUser(" + jsValue(name) + "); }\n" + mongoKill(name)
	if _, err := m.run(ctx, js); err != nil {
		return fmt.Errorf("drop user %q: %w", name, err)
	}
	return nil
}

// Drop removes a user; one that is already gone is not an error.
func (m Mongo) Drop(ctx context.Context, name string) error {
	if err := checkMutable(ctx, m, name, m.Database); err != nil {
		if errors.Is(err, ErrRoleNotFound) {
			return nil
		}
		return err
	}
	return m.drop(ctx, name)
}

// DropTemp removes a temporary user.
func (m Mongo) DropTemp(ctx context.Context, name string) error {
	if err := requireTemp(name); err != nil {
		return err
	}
	return m.drop(ctx, name)
}
