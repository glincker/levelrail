package backup

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

// DefaultDocumentDBToolImage carries mongodump, mongorestore and mongosh; the server image has no dump tools.
const DefaultDocumentDBToolImage = "mongo:8.0.13@sha256:cf340b1e5283843c63eb12999922f20c463ae31285f746d30f05dcc21cd1d47c"

const (
	documentDBToolPrefix = "dbtool-"
	documentDBToolLabel  = "db.backup-tool"
	documentDBPwPath     = "/etc/dbtool/pw.yml" //nolint:gosec // G101: a file path, not a credential
	documentDBToolTTL    = "86400"
)

var documentDBToolImageFn atomic.Pointer[func() string]

// SetDocumentDBToolImage wires the live setting naming the helper image.
func SetDocumentDBToolImage(fn func() string) { documentDBToolImageFn.Store(&fn) }

func documentDBToolImage() string {
	// ref: 7e72096a0289
	if fn := documentDBToolImageFn.Load(); fn != nil {
		if v := strings.TrimSpace((*fn)()); v != "" {
			return v
		}
	}
	return DefaultDocumentDBToolImage
}

type restoreSourceKey struct{}

// withRestoreSource records which database a dump was taken from, so a restore elsewhere renames its namespace.
func withRestoreSource(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, restoreSourceKey{}, name)
}

// documentDBTool is a short lived client container sharing the database container's network namespace.
type documentDBTool struct {
	rt       docker.Runtime
	id       string
	user     string
	password string
	untrack  func()
}

func startDocumentDBTool(ctx context.Context, rt docker.Runtime, containerName string) (*documentDBTool, error) {
	st, err := rt.InspectByName(ctx, containerName)
	if err != nil {
		return nil, fmt.Errorf("inspect %q: %w", containerName, err)
	}
	if st == nil {
		return nil, fmt.Errorf("container %q not found", containerName)
	}
	// Read over exec stdout so the password never appears in any argv.
	out, err := documentDBExec(ctx, rt, containerName, []string{"sh", "-c", `printf '%s\n%s' "$USERNAME" "$PASSWORD"`}, nil)
	if err != nil {
		return nil, fmt.Errorf("read credentials of %q: %w", containerName, err)
	}
	user, password, ok := strings.Cut(string(out), "\n")
	if !ok || user == "" || password == "" {
		return nil, fmt.Errorf("container %q has no admin credentials", containerName)
	}
	quoted, err := json.Marshal(password)
	if err != nil {
		return nil, fmt.Errorf("encode tool config: %w", err)
	}
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return nil, fmt.Errorf("generate tool container name: %w", err)
	}
	spec := docker.ContainerSpec{
		Name:        documentDBToolPrefix + hex.EncodeToString(buf),
		Image:       documentDBToolImage(),
		Entrypoint:  []string{"sleep"},
		Command:     []string{documentDBToolTTL},
		Env:         map[string]string{"DB_USER": user, "HOME": "/tmp"},
		Labels:      map[string]string{documentDBToolLabel: containerName},
		NetworkMode: "container:" + st.ID,
		// The image declares these as volumes; tmpfs keeps no anonymous volume behind.
		Tmpfs:       []string{"/data/db:size=1m", "/data/configdb:size=1m"},
		Files:       []docker.FileMount{{Path: documentDBPwPath, Mode: 0o600, Content: []byte("password: " + string(quoted) + "\n")}},
		CapDrop:     []string{"ALL"},
		SecurityOpt: []string{"no-new-privileges"},
		AutoRemove:  true,
	}
	if harden, ok := ctx.Value(helperHardeningKey{}).(func(*docker.ContainerSpec)); ok {
		harden(&spec)
	}
	if drill, ok := ctx.Value(drillToolKey{}).(drillTool); ok {
		drill.harden(&spec)
	}
	untrack := trackTool(spec.Name)
	id, err := rt.Create(ctx, spec)
	if err != nil {
		untrack()
		return nil, fmt.Errorf("create tool container: %w", err)
	}
	t := &documentDBTool{rt: rt, id: id, user: user, password: password, untrack: untrack}
	if err := rt.Start(ctx, id); err != nil {
		t.remove()
		return nil, fmt.Errorf("start tool container: %w", err)
	}
	return t, nil
}

func (t *documentDBTool) remove() {
	_ = docker.RemoveDetached(context.Background(), t.rt, t.id)
	t.untrack()
}

func (t *documentDBTool) scrub(err error) error {
	if err == nil {
		return nil
	}
	msg := redactDocumentValues(err.Error())
	if t.password != "" {
		msg = strings.ReplaceAll(msg, t.password, "***")
	}
	if msg == err.Error() {
		return err
	}
	return errors.New(msg)
}

// documentDBExec runs cmd and returns the tail of its stdout; a non-zero exit is an error.
func documentDBExec(ctx context.Context, rt docker.Runtime, id string, cmd []string, stdin io.Reader) ([]byte, error) {
	var rc io.ReadCloser
	var err error
	if stdin == nil {
		rc, err = rt.Exec(ctx, id, cmd)
	} else {
		rc, err = rt.ExecWithInput(ctx, id, cmd, stdin)
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	out := &tailCapture{maxBytes: 4 << 20}
	_, err = io.Copy(out, rc)
	return out.bytes(), err
}

// documentDBConnectJS reads the password from the 0600 config file inside mongosh.
const documentDBConnectJS = `const pw=JSON.parse(require("fs").readFileSync("` + documentDBPwPath + `","utf8").slice(10));` +
	`const db0=connect("mongodb://"+encodeURIComponent(process.env.DB_USER)+":"+encodeURIComponent(pw)+"@127.0.0.1:10260/admin?tls=true&tlsAllowInvalidCertificates=true&directConnection=true&serverSelectionTimeoutMS=15000");` +
	`const names=db0.adminCommand({listDatabases:1,nameOnly:true}).databases.map(d=>d.name).filter(n=>!["admin","config","local"].includes(n)).sort();`

const documentDBCountJS = documentDBConnectJS +
	`const out={};for(const n of names){const d=db0.getSiblingDB(n);for(const c of d.getCollectionInfos()){if(c.name.startsWith("system."))continue;const k=n+"."+c.name;` +
	`if(c.type==="view"){out[k+" (view)"]=1;continue}out[k]=Number(d.getCollection(c.name).countDocuments({}));out[k+" (indexes)"]=d.getCollection(c.name).getIndexes().length}}print(JSON.stringify(out))`

// documentDBDropScript drops only the named databases, so ones the archive does not hold survive.
func documentDBDropScript(dbs []string) (string, error) {
	list, err := json.Marshal(dbs)
	if err != nil {
		return "", fmt.Errorf("encode database names: %w", err)
	}
	return documentDBConnectJS + "for(const n of " + string(list) + "){db0.getSiblingDB(n).dropDatabase()}", nil
}

func (t *documentDBTool) mongosh(ctx context.Context, js string) ([]byte, error) {
	out, err := documentDBExec(ctx, t.rt, t.id, []string{"mongosh", "--quiet", "--nodb", "--eval", js}, nil)
	return out, t.scrub(err)
}

// counts maps every collection to its document and index counts.
func (t *documentDBTool) counts(ctx context.Context) (SearchContent, error) {
	out, err := t.mongosh(ctx, documentDBCountJS)
	if err != nil {
		return nil, fmt.Errorf("count documents: %w", err)
	}
	return DecodeSearchContent(lastLine(string(out)))
}

func (t *documentDBTool) clientArgs() []string {
	return []string{"--host=127.0.0.1:10260", "--username=" + t.user, "--authenticationDatabase=admin", "--ssl", "--tlsInsecure", "--config=" + documentDBPwPath}
}

// documentDBDump streams a gzip archive and records the counts only when they did not move during the dump.
type documentDBDump struct {
	io.ReadCloser
	tool *documentDBTool
	// summarize reads the counts again once the stream is consumed.
	summarize func() string
}

// ContentSummary implements contentSummarizer.
func (d *documentDBDump) ContentSummary() string { return d.summarize() }

func (d *documentDBDump) Read(p []byte) (int, error) {
	n, err := d.ReadCloser.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		err = d.tool.scrub(err)
	}
	return n, err
}

// Close removes the helper along with the stream.
func (d *documentDBDump) Close() error {
	err := d.ReadCloser.Close()
	d.tool.remove()
	return err
}

// dumpDocumentDB takes a logical dump: not a point in time across collections, and users are not included.
func (d *ContainerDumper) dumpDocumentDB(ctx context.Context, containerName string) (io.ReadCloser, error) {
	tool, err := startDocumentDBTool(ctx, d.Runtime, containerName)
	if err != nil {
		return nil, fmt.Errorf("backup: dump documentdb %q: %w", containerName, err)
	}
	// Counts only feed the drill comparison, so a failure here leaves the summary empty.
	before, beforeErr := tool.counts(ctx)
	cmd := append([]string{"mongodump"}, tool.clientArgs()...)
	cmd = append(cmd, "--gzip", "--archive")
	rc, err := d.Runtime.Exec(ctx, tool.id, cmd)
	if err != nil {
		tool.remove()
		return nil, fmt.Errorf("backup: dump documentdb %q: %w", containerName, tool.scrub(err))
	}
	summarize := func() string {
		after, err := tool.counts(ctx)
		if beforeErr != nil || err != nil || before.Diff(after) != "" {
			return ""
		}
		return after.Encode()
	}
	return &documentDBDump{ReadCloser: rc, tool: tool, summarize: summarize}, nil
}

// documentDBStageScript keeps a damaged archive from reaching the drop step.
const documentDBStageScript = `cat > /tmp/dump.gz && gzip -t /tmp/dump.gz`

const documentDBRestoreScript = `mongorestore "$@" > /tmp/restore.log 2>&1; rc=$?; tail -n 40 /tmp/restore.log; [ $rc -eq 0 ] || tail -n 5 /tmp/restore.log >&2; exit $rc`

// documentDBNamespaceArgs renames the source database to the target one.
func documentDBNamespaceArgs(source, target string) []string {
	if source == "" || source == target {
		return nil
	}
	return []string{"--nsFrom=" + source + ".*", "--nsTo=" + target + ".*"}
}

var documentDBRestoreSummary = regexp.MustCompile(`(\d+) document\(s\) restored successfully\. (\d+) document\(s\) failed to restore`)

// checkDocumentDBRestoreLog requires mongorestore's own summary with nothing failed.
func checkDocumentDBRestoreLog(log []byte) error {
	m := documentDBRestoreSummary.FindAllSubmatch(log, -1)
	if len(m) == 0 {
		return errors.New("mongorestore printed no restore summary")
	}
	failed, err := strconv.ParseInt(string(m[len(m)-1][2]), 10, 64)
	if err != nil || failed != 0 {
		return fmt.Errorf("%s document(s) failed to restore", m[len(m)-1][2])
	}
	return nil
}

// restoreDocumentDB replaces the databases held by the archive; others are left alone.
func (r *ContainerRestorer) restoreDocumentDB(ctx context.Context, containerName string, dump io.Reader) error {
	if err := r.waitEngineReady(ctx, store.EngineDocumentDB, containerName); err != nil {
		return err
	}
	tool, err := startDocumentDBTool(ctx, r.Runtime, containerName)
	if err != nil {
		return err
	}
	defer tool.remove()
	// The whole staged archive is validated before anything is dropped.
	check := newDocumentDBArchiveCheck()
	_, stageErr := documentDBExec(ctx, r.Runtime, tool.id, []string{"sh", "-c", documentDBStageScript}, io.TeeReader(dump, check))
	if err := errors.Join(stageErr, check.result()); err != nil {
		return fmt.Errorf("archive is incomplete or damaged, nothing was changed: %w", tool.scrub(err))
	}
	source, _ := ctx.Value(restoreSourceKey{}).(string)
	target := strings.TrimPrefix(containerName, "db-")
	dbs := make([]string, 0, len(check.dbs))
	for _, name := range check.dbs {
		if source != "" && name == source {
			name = target
		}
		dbs = append(dbs, name)
	}
	if len(dbs) > 0 {
		js, err := documentDBDropScript(dbs)
		if err != nil {
			return err
		}
		if _, err := tool.mongosh(ctx, js); err != nil {
			return fmt.Errorf("drop databases %s before restore: %w", strings.Join(dbs, ", "), err)
		}
	}
	cmd := append([]string{"sh", "-c", documentDBRestoreScript, "sh"}, tool.clientArgs()...)
	cmd = append(cmd, "--gzip", "--archive=/tmp/dump.gz", "--drop", "--stopOnError", "--nsExclude=admin.*", "--nsExclude=config.*")
	cmd = append(cmd, documentDBNamespaceArgs(source, target)...)
	out, err := documentDBExec(ctx, r.Runtime, tool.id, cmd, nil)
	if err == nil {
		err = checkDocumentDBRestoreLog(out)
	}
	if err != nil {
		return fmt.Errorf("mongorestore failed after databases [%s] were dropped, they are incomplete: %w", strings.Join(dbs, ", "), tool.scrub(err))
	}
	return nil
}

// documentDBScratchSpec gives a drill container throwaway credentials.
func documentDBScratchSpec(dbName string, spec *docker.ContainerSpec) error {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Errorf("generate scratch password: %w", err)
	}
	spec.Env = map[string]string{
		"USERNAME": dbName, "PASSWORD": hex.EncodeToString(buf), "TLS_MODE": "requireTLS",
		"ENABLE_TELEMETRY": "false", "DOCUMENTDB_USAGE_TELEMETRY": "false",
	}
	spec.CapDrop = []string{"ALL"}
	spec.SecurityOpt = []string{"no-new-privileges"}
	return nil
}

// checkDocumentDBContent compares the restored collections with the counts recorded at backup time.
// verified is false when the backup recorded no counts to compare against.
func (r *DrillRunner) checkDocumentDBContent(ctx context.Context, containerName, backupID string) (collections int64, verified bool, err error) {
	tool, err := startDocumentDBTool(ctx, r.Runtime, containerName)
	if err != nil {
		return 0, false, err
	}
	defer tool.remove()
	got, err := tool.counts(ctx)
	if err != nil {
		return 0, false, err
	}
	for k := range got {
		if !strings.HasSuffix(k, " (indexes)") {
			collections++
		}
	}
	reader, ok := r.Store.(contentSummaryReader)
	if !ok {
		return collections, false, nil
	}
	recorded, err := reader.GetBackupContentSummary(ctx, backupID)
	if err != nil {
		return 0, false, fmt.Errorf("read recorded content counts: %w", err)
	}
	if recorded == "" {
		return collections, false, nil
	}
	want, err := DecodeSearchContent(recorded)
	if err != nil {
		return 0, false, err
	}
	if diff := want.Diff(got); diff != "" {
		return 0, false, fmt.Errorf("restored content does not match the counts recorded at backup time: %s", diff)
	}
	return collections, true, nil
}

// documentDBReadyCmd is the authenticated in-container ping.
func documentDBReadyCmd() []string { return database.DocumentDBPingCommand("") }
