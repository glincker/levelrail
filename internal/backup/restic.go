package backup

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// DefaultResticImage is pinned by digest so a moved tag cannot change what reads the repository.
const DefaultResticImage = "restic/restic:0.19.1@sha256:136600b6ff6843d61d355f7f71f460a166429f35de6fd11b568fece3c9a4d510"

// ResticPasswordKey is the secret holding a target's repository password.
const ResticPasswordKey = "restic_password" //nolint:gosec // a secret's name, not its value

var errResticUnavailable = errors.New("backup: incremental backups are not available on this control plane")

const (
	resticKeyPrefix = "restic:"
	resticRepoDir   = "restic-volumes"
	resticDir       = "/lr"
	resticLocalRepo = "/repo"
	resticLockWait  = "5m"
)

// restic's documented exit codes; anything else is a plain failure.
const (
	resticExitPartial = 3
	resticExitNoRepo  = 10
)

// ResticKey is the object key of one volume snapshot.
func ResticKey(service, volume, snapshot string) string {
	// ref: 4be6db24749d
	return resticKeyPrefix + service + "/" + volume + "/" + snapshot
}

// IsResticKey reports whether key names a restic snapshot rather than a stored object.
func IsResticKey(key string) bool { return strings.HasPrefix(key, resticKeyPrefix) }

// resticSnapshotID is false for a backup that never produced a snapshot.
func resticSnapshotID(key string) (string, bool) {
	id := key[strings.LastIndexByte(key, '/')+1:]
	if len(id) < 8 || len(id) > 64 {
		return "", false
	}
	if strings.Trim(id, "0123456789abcdef") != "" {
		return "", false
	}
	return id, true
}

// ResticSupports reports whether a stored target endpoint can hold a restic repository.
func ResticSupports(endpoint string) bool {
	return !strings.HasPrefix(endpoint, AgentEndpointScheme) && !strings.HasPrefix(endpoint, store.WebDAVEndpointScheme)
}

// Restic runs restic in short lived helper containers; nothing stays resident.
type Restic struct {
	// Runtime is this server's, used for restore, download and delete.
	Runtime docker.Runtime
	Secrets SecretsResolver
	// Image returns the helper image; empty or nil means DefaultResticImage.
	Image func(ctx context.Context) string
	// LocalRootFn confines local directory repositories.
	LocalRootFn func() string
	// Shares reads registered network shares for share:// targets.
	Shares ShareReader
}

// ResticSource is the volume one backup reads.
type ResticSource struct {
	Service, Volume, DockerVolume string
	Excludes                      []string
	// MaxBytes rejects a snapshot of more raw data than this; 0 is no limit.
	MaxBytes int64
}

// ResticSnapshot is a finished backup.
type ResticSnapshot struct {
	SnapshotID string
	Bytes      int64
	// Empty is true when restic processed no files.
	Empty bool
}

type resticConfig struct {
	env    map[string]string
	args   []string
	files  []docker.FileMount
	binds  []docker.BindMount
	redact []string
	// repoBind is the local repository bind the Docker guard must be told about.
	repoBind string
	// scan fills known_hosts and checks the pinned fingerprint (sftp only).
	scan []string
	// share is mounted at resticLocalRepo for the life of the helper.
	share *shareMount
}

func (s *Restic) config(ctx context.Context, d Destination) (resticConfig, error) {
	password, err := s.Secrets.Resolve(ctx, store.BackupTargetSecretsKey(d.TargetID), ResticPasswordKey)
	if err != nil {
		return resticConfig{}, fmt.Errorf("backup: no repository password for target %q (restore it from the recovery export): %w", d.TargetID, err)
	}
	c := resticConfig{
		env:    map[string]string{"RESTIC_PASSWORD_FILE": resticDir + "/password"},
		files:  []docker.FileMount{{Path: resticDir + "/password", Mode: 0o400, Content: []byte(password)}},
		redact: []string{password, d.SecretAccessKey, d.PrivateKey},
	}
	switch {
	case d.IsShare():
		mount, dir, err := s.shareTarget(ctx, d)
		if err != nil {
			return resticConfig{}, err
		}
		c.share = mount
		c.redact = append(c.redact, mount.password)
		c.env["RESTIC_REPOSITORY"] = path.Join(resticLocalRepo, dir, resticRepoDir)
	case d.IsLocal():
		dir, err := Routed{LocalRootFn: s.LocalRootFn}.localPath(d, resticRepoDir)
		if err != nil {
			return resticConfig{}, err
		}
		if err := os.MkdirAll(dir, localDirMode); err != nil {
			return resticConfig{}, fmt.Errorf("backup: repository directory: %w", err)
		}
		c.env["RESTIC_REPOSITORY"] = resticLocalRepo
		c.binds = []docker.BindMount{{HostPath: dir, ContainerPath: resticLocalRepo}}
		c.repoBind = dir
	case d.IsSFTP():
		// ssh dials from the container, so the host rule is applied here, before it starts.
		if err := ValidateSFTPHost(ctx, d.Endpoint); err != nil {
			return resticConfig{}, err
		}
		if err := s.configSFTP(d, &c); err != nil {
			return resticConfig{}, err
		}
	case d.IsWebDAV() || d.IsAgent() || d.IsAzure() || d.IsCloudDrive():
		return resticConfig{}, errors.New("backup: this destination cannot hold an incremental repository")
	default:
		endpoint := strings.TrimSuffix(d.Endpoint, "/")
		if endpoint == "" {
			endpoint = "s3.amazonaws.com"
			if d.Region != "" {
				endpoint = "s3." + url.PathEscape(d.Region) + ".amazonaws.com"
			}
		}
		c.env["RESTIC_REPOSITORY"] = "s3:" + endpoint + "/" + d.Bucket + "/" + resticRepoDir
		c.env["AWS_ACCESS_KEY_ID"] = d.AccessKeyID
		c.env["AWS_SECRET_ACCESS_KEY"] = d.SecretAccessKey
		if d.Region != "" {
			c.env["AWS_DEFAULT_REGION"] = d.Region
		}
	}
	var env strings.Builder
	for k, v := range c.env {
		fmt.Fprintf(&env, "export %s='%s'\n", k, strings.ReplaceAll(v, "'", `'\''`))
	}
	c.files = append(c.files, docker.FileMount{Path: resticDir + "/env", Mode: 0o400, Content: []byte(env.String())})
	return c, nil
}

func (s *Restic) configSFTP(d Destination, c *resticConfig) error {
	if d.PrivateKey == "" || d.KeyPassphrase != "" {
		return errors.New("backup: incremental backups over SFTP need a private key without a passphrase")
	}
	host, port, err := SFTPHostPort(d.Endpoint)
	if err != nil {
		return err
	}
	base, err := SFTPBasePath(d.Bucket)
	if err != nil {
		return err
	}
	algo, fp, err := ParseSFTPHostKey(d.Region)
	if err != nil {
		return err
	}
	user := d.AccessKeyID
	if user == "" || strings.HasPrefix(user, "-") || strings.ContainsAny(user+host, " \t\r\n'\"\\@") {
		return errors.New("backup: the SFTP username or host has characters ssh cannot take safely")
	}
	keyType := "ed25519"
	switch {
	case strings.HasPrefix(algo, "ecdsa"):
		keyType = "ecdsa"
	case strings.Contains(algo, "rsa"):
		keyType = "rsa"
	}
	c.env["RESTIC_REPOSITORY"] = "sftp:" + user + "@" + host + ":" + strings.TrimSuffix(base, "/") + "/" + resticRepoDir
	c.args = []string{"-o", "sftp.command=ssh " + user + "@" + host + " -p " + port + " -i " + resticDir + "/id -o UserKnownHostsFile=" +
		resticDir + "/known_hosts -o StrictHostKeyChecking=yes -o BatchMode=yes -s sftp"}
	c.files = append(c.files, docker.FileMount{Path: resticDir + "/id", Mode: 0o400, Content: []byte(strings.TrimSpace(d.PrivateKey) + "\n")})
	c.scan = []string{"sh", "-c", `ssh-keyscan -p "$1" -t "$2" "$3" > ` + resticDir + `/known_hosts 2>/dev/null; ssh-keygen -lf ` +
		resticDir + `/known_hosts | grep -qF -- "$4" || { echo "server host key does not match the pinned fingerprint" >&2; exit 1; }`,
		"sh", port, keyType, host, fp}
	return nil
}

type resticSession struct {
	rt  docker.Runtime
	id  string
	cfg resticConfig
	// release removes the per-run share volume, after the helper is gone.
	release func()
}

func (s *Restic) open(ctx context.Context, rt docker.Runtime, d Destination, volume string) (*resticSession, error) {
	if rt == nil {
		rt = s.Runtime
	}
	cfg, err := s.config(ctx, d)
	if err != nil {
		return nil, err
	}
	sess, err := s.start(ctx, rt, cfg, volume)
	if err != nil {
		return nil, err
	}
	if cfg.scan != nil {
		if _, err := sess.exec(ctx, cfg.scan); err != nil {
			sess.close()
			return nil, err
		}
	}
	return sess, nil
}

// start runs one helper with cfg's files and mounts, plus volume read only when set.
func (s *Restic) start(ctx context.Context, rt docker.Runtime, cfg resticConfig, volume string) (*resticSession, error) {
	suffix, err := randomSuffix()
	if err != nil {
		return nil, err
	}
	image := ""
	if s.Image != nil {
		image = s.Image(ctx)
	}
	if image == "" {
		image = DefaultResticImage
	}
	spec := docker.ContainerSpec{
		Name:       "volrestic-" + suffix,
		Image:      image,
		Entrypoint: []string{"sleep"},
		Command:    []string{"86400"},
		Files:      cfg.files,
		BindMounts: cfg.binds,

		ManagedRepoBind: cfg.repoBind,
	}
	if volume != "" {
		spec.Volumes = []docker.VolumeMount{{Name: volume, ContainerPath: volumeMountPath, ReadOnly: true}}
	}
	release := func() {}
	if cfg.share != nil {
		vol, done, err := cfg.share.mount(ctx, rt)
		if err != nil {
			return nil, err
		}
		release = done
		spec.Volumes = append(spec.Volumes, docker.VolumeMount{Name: vol, ContainerPath: resticLocalRepo, NoCopy: true})
	}
	id, err := rt.Create(ctx, spec)
	if err != nil {
		release()
		return nil, fmt.Errorf("backup: create restic helper: %w", err)
	}
	sess := &resticSession{rt: rt, id: id, cfg: cfg, release: release}
	if err := rt.Start(ctx, id); err != nil {
		sess.close()
		return nil, fmt.Errorf("backup: start restic helper: %w", err)
	}
	return sess, nil
}

func (s *resticSession) close() {
	_ = docker.RemoveDetached(context.Background(), s.rt, s.id)
	if s.release != nil {
		s.release()
	}
}

// command builds the argv; credentials come from files the helper sources, never from it.
func (s *resticSession) command(args ...string) []string {
	cmd := []string{"sh", "-c", ". " + resticDir + `/env && exec restic "$@"`, "restic", "--no-cache", "--retry-lock", resticLockWait}
	return append(append(cmd, s.cfg.args...), args...)
}

type resticError struct {
	msg  string
	code int
}

func (e *resticError) Error() string { return e.msg }

func (s *resticSession) clean(err error) error {
	if err == nil {
		return nil
	}
	e := &resticError{msg: err.Error()}
	var exit *docker.ExecExitError
	if errors.As(err, &exit) {
		e.code = exit.ExitCode
		e.msg = fmt.Sprintf("restic exited with code %d: %s", exit.ExitCode, strings.TrimSpace(exit.Stderr))
	}
	for _, secret := range s.cfg.redact {
		if secret != "" {
			e.msg = strings.ReplaceAll(e.msg, secret, "[redacted]")
		}
	}
	return e
}

func resticExit(err error) int {
	var e *resticError
	if errors.As(err, &e) {
		return e.code
	}
	return 0
}

func (s *resticSession) exec(ctx context.Context, cmd []string) (string, error) {
	rc, err := s.rt.Exec(ctx, s.id, cmd)
	if err != nil {
		return "", s.clean(err)
	}
	defer func() { _ = rc.Close() }()
	out, err := io.ReadAll(rc)
	return string(out), s.clean(err)
}

func (s *resticSession) run(ctx context.Context, args ...string) (string, error) {
	return s.exec(ctx, s.command(args...))
}

func (s *resticSession) ensureRepo(ctx context.Context) error {
	_, err := s.run(ctx, "cat", "config")
	if resticExit(err) != resticExitNoRepo {
		return err
	}
	if _, ierr := s.run(ctx, "init"); ierr != nil {
		// Another backup may have created it in between.
		if _, err := s.run(ctx, "cat", "config"); err != nil {
			return ierr
		}
	}
	return nil
}

type resticSummary struct {
	MessageType         string `json:"message_type"`
	SnapshotID          string `json:"snapshot_id"`
	TotalBytesProcessed int64  `json:"total_bytes_processed"`
	TotalFilesProcessed *int64 `json:"total_files_processed"`
}

func (s *resticSession) backup(ctx context.Context, args []string) (resticSummary, error) {
	var sum resticSummary
	rc, err := s.rt.Exec(ctx, s.id, s.command(args...))
	if err != nil {
		return sum, s.clean(err)
	}
	defer func() { _ = rc.Close() }()
	lines := bufio.NewReader(rc)
	for {
		line, err := lines.ReadString('\n')
		var msg resticSummary
		if json.Unmarshal([]byte(line), &msg) == nil && msg.MessageType == "summary" {
			sum = msg
		}
		if errors.Is(err, io.EOF) {
			return sum, nil
		}
		if err != nil {
			return sum, s.clean(err)
		}
	}
}

// ErrBorrowedKeyRemote refuses to hand a saved connection's key to another server.
var ErrBorrowedKeyRemote = errors.New("backup: this target uses a saved connection's key, which is not sent to another server: give the target its own access key to back up this app incrementally")

// keyBorrower is how a secrets resolver says a target borrows its key; objectstore.StorageCreds does.
type keyBorrower interface {
	ConnectionRef(ctx context.Context, targetID string) (string, error)
}

// keyMayReach guards rt, nil for this server: a borrowed key can open far more than the backup bucket.
func (s *Restic) keyMayReach(ctx context.Context, rt docker.Runtime, targetID string) error {
	b, ok := s.Secrets.(keyBorrower)
	if !ok || rt == nil {
		return nil
	}
	ref, err := b.ConnectionRef(ctx, targetID)
	if err != nil {
		return fmt.Errorf("backup: check whose key the target uses: %w", err)
	}
	if ref != "" {
		return ErrBorrowedKeyRemote
	}
	return nil
}

// Backup snapshots one volume, creating the repository on first use. rt is the volume's node, nil for this server.
func (s *Restic) Backup(ctx context.Context, rt docker.Runtime, d Destination, src ResticSource) (ResticSnapshot, error) {
	if err := s.keyMayReach(ctx, rt, d.TargetID); err != nil {
		return ResticSnapshot{}, err
	}
	sess, err := s.open(ctx, rt, d, src.DockerVolume)
	if err != nil {
		return ResticSnapshot{}, err
	}
	defer sess.close()
	if err := sess.ensureRepo(ctx); err != nil {
		return ResticSnapshot{}, err
	}
	// Only removes locks whose process is gone, e.g. after a crashed backup.
	if _, err := sess.run(ctx, "unlock"); err != nil {
		return ResticSnapshot{}, err
	}
	args := []string{"backup", volumeMountPath, "--json", "--quiet", "--host", src.Service + "." + src.Volume}
	for _, p := range src.Excludes {
		args = append(args, "--exclude="+p)
	}
	sum, err := sess.backup(ctx, args)
	if err == nil && sum.SnapshotID == "" {
		err = errors.New("backup: restic reported no snapshot")
	}
	if err == nil && src.MaxBytes > 0 && sum.TotalBytesProcessed > src.MaxBytes {
		err = fmt.Errorf("%w (limit %d MB, set by %s)", ErrBackupTooLarge, src.MaxBytes>>20, EnvBackupMaxSizeMB)
	}
	if err != nil {
		// A partial or oversized snapshot must not stay behind as if it were a backup.
		if sum.SnapshotID != "" && (resticExit(err) == resticExitPartial || errors.Is(err, ErrBackupTooLarge)) {
			_, _ = sess.run(context.WithoutCancel(ctx), "forget", sum.SnapshotID)
		}
		return ResticSnapshot{}, err
	}
	empty := sum.TotalFilesProcessed != nil && *sum.TotalFilesProcessed == 0
	return ResticSnapshot{SnapshotID: sum.SnapshotID, Bytes: sum.TotalBytesProcessed, Empty: empty}, nil
}

type resticDump struct {
	io.ReadCloser
	sess *resticSession
}

func (r resticDump) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		err = r.sess.clean(err)
	}
	return n, err
}

func (r resticDump) Close() error {
	err := r.ReadCloser.Close()
	r.sess.close()
	return err
}

// Dump streams a snapshot's volume content as the same kind of tar a full backup stores.
func (s *Restic) Dump(ctx context.Context, d Destination, key string) (io.ReadCloser, error) {
	snapshot, ok := resticSnapshotID(key)
	if !ok {
		return nil, fmt.Errorf("backup: %q has no snapshot", key)
	}
	sess, err := s.open(ctx, nil, d, "")
	if err != nil {
		return nil, err
	}
	rc, err := s.Runtime.Exec(ctx, sess.id, sess.command("dump", snapshot+":"+volumeMountPath, "/"))
	if err != nil {
		sess.close()
		return nil, sess.clean(err)
	}
	return resticDump{ReadCloser: rc, sess: sess}, nil
}

// Forget removes a snapshot and the data only it used.
func (s *Restic) Forget(ctx context.Context, d Destination, key string) error {
	snapshot, ok := resticSnapshotID(key)
	if !ok {
		return nil
	}
	sess, err := s.open(ctx, nil, d, "")
	if err != nil {
		return err
	}
	defer sess.close()
	_, err = sess.run(ctx, "forget", snapshot, "--prune")
	return err
}

// Exists reports whether the snapshot is still in the repository.
func (s *Restic) Exists(ctx context.Context, d Destination, key string) (bool, error) {
	snapshot, ok := resticSnapshotID(key)
	if !ok {
		return false, nil
	}
	sess, err := s.open(ctx, nil, d, "")
	if err != nil {
		return false, err
	}
	defer sess.close()
	out, err := sess.run(ctx, "snapshots", "--json")
	if err != nil {
		return false, err
	}
	return strings.Contains(out, `"id":"`+snapshot), nil
}
