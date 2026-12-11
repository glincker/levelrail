package database

import "strings"

// OplogReplicaSet is the single member replica set that gives MongoDB an oplog.
const OplogReplicaSet = "rs0"

// The password is read inside the shell from the environment, so it never reaches argv.
const mongoInitiateJS = `var d = connect("mongodb://127.0.0.1:27017/admin?directConnection=true");
d.auth(process.env.MONGO_INITDB_ROOT_USERNAME, process.env.MONGO_INITDB_ROOT_PASSWORD);
var r; try { r = d.adminCommand({replSetGetStatus: 1}) } catch (e) { r = e }
if (r.codeName === "NotYetInitialized") {
  var i = d.adminCommand({replSetInitiate: {_id: "RS", members: [{_id: 0, host: "HOST"}]}});
  if (i.ok !== 1) { quit(1) }
} else if (r.ok !== 1) { quit(1) }
for (var n = 0; !d.hello().isWritablePrimary; n++) { if (n >= 60) { quit(1) } sleep(500) }`

// The key file only authenticates replica set members to each other, and there is
// one member, so it is generated in the container and never leaves it.
const mongoOplogScript = `set -e
K=/tmp/oplog-keyfile
[ -s "$K" ] || { head -c 756 /dev/urandom | base64 | tr -d '\n' > "$K"; chmod 400 "$K"; chown mongodb:mongodb "$K"; }
JS=$1; RS=$2; shift 2
(until mongosh --quiet --nodb --eval "$JS" >/dev/null 2>&1; do sleep 2; done) &
exec docker-entrypoint.sh mongod --replSet "$RS" --keyFile "$K" "$@"`

// mongoOplogCommand runs mongod as a one member replica set reachable as host.
func mongoOplogCommand(host string, extra []string) []string {
	// ref: 89b100c0a999
	js := strings.NewReplacer("RS", OplogReplicaSet, "HOST", host+":27017").Replace(mongoInitiateJS)
	return append([]string{"bash", "-c", mongoOplogScript, "bash", js, OplogReplicaSet}, extra...)
}
