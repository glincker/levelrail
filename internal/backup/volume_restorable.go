package backup

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"path"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// archivePeekBytes covers a first tar entry together with its long-name headers.
const archivePeekBytes = 64 << 10

const tarBlockBytes = 512

var errNotAVolumeArchive = errors.New("the backup is not a volume archive, nothing was changed")

// requireTar refuses a stream that does not start like a tar archive, so nothing is wiped for it.
func requireTar(r io.Reader) (io.Reader, error) {
	// ref: 2154c5475126
	br := bufio.NewReaderSize(r, archivePeekBytes)
	head, err := br.Peek(archivePeekBytes)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("read backup stream, nothing was changed: %w", err)
	}
	var in io.Reader = bytes.NewReader(head)
	if bytes.HasPrefix(head, []byte{0x1f, 0x8b}) {
		if in, err = gzip.NewReader(in); err != nil {
			return nil, errNotAVolumeArchive
		}
	}
	first := bufio.NewReaderSize(in, tarBlockBytes)
	block, err := first.Peek(tarBlockBytes)
	if err != nil {
		return nil, errNotAVolumeArchive
	}
	// An all-zero first block is the end marker of an empty archive.
	if bytes.Count(block, []byte{0}) == tarBlockBytes {
		return br, nil
	}
	if _, err := tar.NewReader(first).Next(); err != nil {
		return nil, errNotAVolumeArchive
	}
	return br, nil
}

type sqlitePathStore interface {
	GetServiceVolumeBackupSchedule(ctx context.Context, serviceName, volumeName string) (store.ServiceVolumeBackupConfig, error)
}

type sqliteFileRestorer interface {
	RestoreSQLite(ctx context.Context, volumeName, relPath string, db io.Reader) error
}

// sqliteTarget finds where a database-only backup belongs before anything is touched.
func sqliteTarget(ctx context.Context, resolver backupResolver, restorer VolumeRestorer, bh store.BackupHistory) (sqliteFileRestorer, string, error) {
	files, canWrite := restorer.(sqliteFileRestorer)
	paths, canLookUp := resolver.(sqlitePathStore)
	if !canWrite || !canLookUp {
		return nil, "", errors.New("restoring a SQLite database backup is not supported here, nothing was changed")
	}
	cfg, err := paths.GetServiceVolumeBackupSchedule(ctx, bh.ServiceName, bh.VolumeName)
	if err != nil {
		return nil, "", fmt.Errorf("look up the database path of %s/%s, nothing was changed: %w", bh.ServiceName, bh.VolumeName, err)
	}
	if cfg.SqlitePath == "" {
		return nil, "", fmt.Errorf("%s/%s has no sqlite_path, set it to the database file this backup was taken from, nothing was changed", bh.ServiceName, bh.VolumeName)
	}
	if err := ValidateSqlitePath(cfg.SqlitePath); err != nil {
		return nil, "", err
	}
	return files, path.Clean(cfg.SqlitePath), nil
}

type readErrRecorder struct {
	r   io.Reader
	err error
}

func (e *readErrRecorder) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		e.err = err
	}
	return n, err
}

// The new file is written beside the old one and renamed over it, keeping its owner and mode.
const (
	sqliteStageScript = `mkdir -p "$(dirname "$1")" && cat > "$2"`
	sqliteSwapScript  = `if [ -e "$1" ]; then like="$1"; chmod "$(stat -c %a "$like")" "$2"; else like="$(dirname "$1")"; fi; ` +
		`chown "$(stat -c %u:%g "$like")" "$2" && rm -f -- "$1-wal" "$1-shm" "$1-journal" && mv -f -- "$2" "$1"`
)

// RestoreSQLite replaces one database file and its journals, leaving the rest of the volume alone.
func (r *ContainerVolumeRestorer) RestoreSQLite(ctx context.Context, volumeName, relPath string, db io.Reader) error {
	br := bufio.NewReader(db)
	if head, err := br.Peek(len(sqliteMagic)); err != nil || !bytes.Equal(head, sqliteMagic) {
		return errors.New("backup: the backup is not a SQLite database, nothing was changed")
	}
	suffix, err := randomHelperSuffix()
	if err != nil {
		return fmt.Errorf("backup: restore database: %w", err)
	}
	id, err := createVolumeHelper(ctx, r.Runtime, volumeName, "volrestore", false)
	if err != nil {
		return fmt.Errorf("backup: restore volume %q: %w", volumeName, err)
	}
	defer func() { _ = docker.RemoveDetached(context.Background(), r.Runtime, id) }()
	if err := refuseHeldVolume(ctx, r.Runtime, id); err != nil {
		return fmt.Errorf("backup: restore volume %q: %w", volumeName, err)
	}

	target := path.Join(volumeMountPath, relPath)
	staged := target + ".restore-" + suffix
	script := func(body string) []string { return []string{"sh", "-c", body, "sh", target, staged} }
	src := &readErrRecorder{r: br}

	err = func() error {
		rc, err := r.Runtime.ExecWithInput(ctx, id, script(sqliteStageScript), src)
		if err != nil {
			return err
		}
		defer func() { _ = rc.Close() }()
		if _, err := io.Copy(io.Discard, rc); err != nil {
			return err
		}
		if src.err != nil {
			return fmt.Errorf("read backup stream: %w", src.err)
		}
		_, err = (&VolumeTransfer{Runtime: r.Runtime}).execOutput(ctx, id, script(sqliteSwapScript))
		return err
	}()
	if err != nil {
		_, _ = (&VolumeTransfer{Runtime: r.Runtime}).execOutput(context.WithoutCancel(ctx), id, script(`rm -f -- "$2"`))
		return fmt.Errorf("backup: restore database %q into volume %q: %w", relPath, volumeName, err)
	}
	return nil
}
