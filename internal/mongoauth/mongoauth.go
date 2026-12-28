// Package mongoauth signs MongoDB clients in without the password on the command line, where
// every process of the host can read it.
package mongoauth

// ConfigFile is the shell fragment that writes the password in the variable passwordVar to a
// private file for the --config flag of mongodump and mongorestore. Its path is $MONGO_CONF.
// It is removed when the shell exits, so the tool must not be started with exec.
func ConfigFile(passwordVar string) string {
	// ref: efca72c9a71f
	return `MONGO_CONF=$(umask 077; mktemp) || exit 1; trap 'rm -f "$MONGO_CONF"' EXIT
printf "password: '%s'\n" "$(printf %s "$` + passwordVar + `" | sed "s/'/''/g")" > "$MONGO_CONF" || exit 1
`
}

// RootFlags sign mongodump and mongorestore in as the root user of a managed database, after RootConfig.
const RootFlags = `--config "$MONGO_CONF" --username "$MONGO_INITDB_ROOT_USERNAME" --authenticationDatabase admin`

// RootConfig is ConfigFile for the root user of a managed database.
func RootConfig() string { return ConfigFile("MONGO_INITDB_ROOT_PASSWORD") }

// RootJS signs mongosh in as the root user of a managed database.
const RootJS = `db.getSiblingDB("admin").auth(process.env.MONGO_INITDB_ROOT_USERNAME, process.env.MONGO_INITDB_ROOT_PASSWORD); `

// RemoteJS signs mongosh in with the variables <prefix>_USER, _PASSWORD and _AUTHDB. Without a user it does nothing.
func RemoteJS(prefix string) string {
	env := "process.env." + prefix
	return `if (` + env + `_USER) { db.getSiblingDB(` + env + `_AUTHDB || "admin").auth(` + env + `_USER, ` + env + `_PASSWORD); } `
}
