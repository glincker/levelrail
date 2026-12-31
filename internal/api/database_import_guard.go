package api

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
	"github.com/klauspost/compress/zstd"
)

// zstdImportMaxWindow is the zstd CLI's own decompression default, bounding decoder memory.
const zstdImportMaxWindow = 128 << 20

// importHeaderProbeBytes covers the longest marker below (the armored age line).
const importHeaderProbeBytes = 64

var (
	ageBinaryHeader  = []byte("age-encryption.org/")
	ageArmoredHeader = []byte("-----BEGIN AGE ENCRYPTED FILE-----")
	zstdFrameMagic   = []byte{0x28, 0xb5, 0x2f, 0xfd}
	gzipMagic        = []byte{0x1f, 0x8b}
	pgCustomMagic    = []byte("PGDMP")
)

const (
	msgImportEncrypted   = "this file is an encrypted export and cannot be imported as is; import a plain dump instead (for example from pg_dump, mysqldump or mongodump --archive)"
	msgImportKeyMismatch = "this export was sealed with a different instance key; import it on the instance that made it, or import a plain dump"
	msgImportUnsealFail  = "the export could not be decrypted; nothing was restored"
	msgImportCompressed  = "this file is compressed more than once; decompress it and import the plain dump"
	msgImportCorrupt     = "the compressed dump is damaged or cut off, or could not be unpacked; nothing was restored"
	msgImportPGCustom    = "this is a pg_dump custom format archive, which import cannot restore; make a plain dump (pg_dump --format=plain --no-owner --no-privileges) or convert it with pg_restore -f dump.sql <archive>"
)

// sealedImportReason reads the start of the spooled upload and rewinds it.
// The restorers feed bytes straight to the engine client, so a sealed
// object would fail there and echo binary fragments back in stderr.
func sealedImportReason(f io.ReadSeeker, engine string) (string, error) {
	head := make([]byte, importHeaderProbeBytes)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return "", err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	head = bytes.TrimLeft(head[:n], " \t\r\n")
	switch {
	case bytes.HasPrefix(head, ageBinaryHeader), bytes.HasPrefix(head, ageArmoredHeader):
		return msgImportEncrypted, nil
	case (bytes.HasPrefix(head, zstdFrameMagic) || bytes.HasPrefix(head, gzipMagic)) && !store.IsSearchEngine(engine):
		return msgImportCompressed, nil
	case bytes.HasPrefix(head, pgCustomMagic):
		return msgImportPGCustom, nil
	}
	return "", nil
}

// decompressImport unpacks one gzip or zstd layer into a new spool. maxBytes bounds the
// decompressed stream, so a bomb stops at the limit. Plain input is returned unchanged with
// unpacked false; otherwise the input spool is discarded. Search restores take zstd themselves.
func decompressImport(in importSpool, engine string, maxBytes int64) (out importSpool, n int64, unpacked bool, err error) {
	if store.IsSearchEngine(engine) {
		return in, 0, false, nil
	}
	head := make([]byte, len(zstdFrameMagic))
	read, err := in.f.ReadAt(head, 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return in, 0, false, fmt.Errorf("read upload header: %w", err)
	}
	head = head[:read]
	var plain io.Reader
	switch {
	case bytes.HasPrefix(head, gzipMagic):
		zr, zerr := gzip.NewReader(in.f)
		if zerr != nil {
			return in, 0, false, fmt.Errorf("open gzip dump: %w", zerr)
		}
		defer func() { _ = zr.Close() }()
		plain = zr
	case bytes.HasPrefix(head, zstdFrameMagic):
		zr, zerr := zstd.NewReader(in.f, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxWindow(zstdImportMaxWindow))
		if zerr != nil {
			return in, 0, false, fmt.Errorf("open zstd dump: %w", zerr)
		}
		defer zr.Close()
		plain = zr
	default:
		return in, 0, false, nil
	}
	out, n, err = spoolImportBody(io.LimitReader(plain, maxBytes+1))
	if err != nil {
		return in, 0, false, fmt.Errorf("decompress dump: %w", err)
	}
	if n > maxBytes {
		out.discard()
		return in, n, false, errImportTooLarge
	}
	in.discard()
	return out, n, true, nil
}

var errImportTooLarge = errors.New("decompressed dump exceeds the import limit")

// importFailureMessage is a fixed sentence per error class, with no engine output.
func importFailureMessage(class, engine string) string {
	const prefix = "the restore failed: "
	switch class {
	case "dump_not_readable":
		return prefix + "the engine could not read the dump; check that it is a plain dump made for this database engine"
	case "permission":
		if engine == store.EnginePostgres {
			return prefix + "the dump sets owners or privileges this database does not have; make it again with pg_dump --no-owner --no-privileges"
		}
		return prefix + "the dump needs privileges the database user does not have; make it again without users, grants or definer clauses"
	case "auth":
		return prefix + "the database refused the login; check that its stored password still matches the server"
	case "schema_conflict":
		return prefix + "the dump conflicts with objects that exist or are missing; import into an empty database, or make the dump with all the objects it refers to"
	case "runtime":
		return prefix + "the database container could not run the restore; check that the database is running"
	}
	return prefix + "check that the dump matches this database engine"
}

// importErrorLinePattern matches a statement error from psql or the mysql
// client; 2xxx mysql codes are connection errors and stay a server fault.
var importErrorLinePattern = regexp.MustCompile(`(?:\bERROR:|\bERROR [134]\d{3}\b).*`)

// Single-quoted text can be dump data or a password, closed or cut off.
var importQuotedPattern = regexp.MustCompile(`'.*'|'.*$`)

const importErrorLineMax = 300

// importFailureResponse answers 422 with the engine's redacted error line when
// the dump itself was refused, so clients do not advise retrying.
func importFailureResponse(err error, class, engine string) (int, string) {
	msg := importFailureMessage(class, engine)
	var exit *docker.ExecExitError
	if class == "runtime" || class == "auth" || !errors.As(err, &exit) {
		return http.StatusBadGateway, msg
	}
	line := importErrorLinePattern.FindString(exit.Stderr)
	if line == "" {
		return http.StatusBadGateway, msg
	}
	line = secretmask.RedactText(secretmask.Mask(strings.TrimSpace(line)))
	line = importQuotedPattern.ReplaceAllString(line, "'?'")
	if len(line) > importErrorLineMax {
		line = strings.ToValidUTF8(line[:importErrorLineMax], "") + "..."
	}
	return http.StatusUnprocessableEntity, "import failed: " + line + "; " + strings.TrimPrefix(msg, "the restore failed: ")
}

// sealedExportOpener is the optional protection surface that decrypts an export with the instance key.
type sealedExportOpener interface {
	OpenSealedExport(r io.Reader) (io.ReadCloser, error)
}

// isAgeExport reports whether the spool starts with the binary age header the exports carry.
func isAgeExport(f io.ReadSeeker) (bool, error) {
	head := make([]byte, len(ageBinaryHeader))
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return false, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return false, err
	}
	return bytes.Equal(head[:n], ageBinaryHeader), nil
}

// unsealImport decrypts the spooled export into a new spool bounded by maxBytes, so a
// compressed bomb cannot outgrow the import limit. The input spool is discarded.
func (rt *Router) unsealImport(in importSpool, maxBytes int64) (importSpool, int64, string) {
	defer in.discard()
	opener, ok := rt.backupProtection.(sealedExportOpener)
	if !ok || rt.backupProtection == nil {
		return importSpool{}, 0, msgImportEncrypted
	}
	plain, err := opener.OpenSealedExport(in.f)
	if err != nil {
		if errors.Is(err, backup.ErrExportKeyMismatch) {
			return importSpool{}, 0, msgImportKeyMismatch
		}
		return importSpool{}, 0, msgImportUnsealFail
	}
	defer func() { _ = plain.Close() }()
	out, n, err := spoolImportBody(io.LimitReader(plain, maxBytes+1))
	if err != nil {
		return importSpool{}, 0, msgImportUnsealFail
	}
	if n > maxBytes {
		out.discard()
		return importSpool{}, 0, fmt.Sprintf("the decrypted export exceeds the %d MB import limit", maxBytes>>20)
	}
	return out, n, ""
}

// importErrorClass maps a restore failure to a fixed label for the log, so
// engine stderr (which can quote dump lines) never reaches it.
func importErrorClass(err error) (class string, exitStatus int) {
	var exit *docker.ExecExitError
	if !errors.As(err, &exit) {
		return "runtime", -1
	}
	stderr := strings.ToLower(exit.Stderr)
	switch {
	case strings.Contains(stderr, "syntax error"), strings.Contains(stderr, "invalid command"), strings.Contains(stderr, "invalid byte sequence"):
		return "dump_not_readable", exit.ExitCode
	case strings.Contains(stderr, "permission denied"), strings.Contains(stderr, "must be owner"):
		return "permission", exit.ExitCode
	case strings.Contains(stderr, "authentication failed"), strings.Contains(stderr, "access denied"):
		return "auth", exit.ExitCode
	case strings.Contains(stderr, "already exists"), strings.Contains(stderr, "does not exist"):
		return "schema_conflict", exit.ExitCode
	}
	return "engine_exit", exit.ExitCode
}
