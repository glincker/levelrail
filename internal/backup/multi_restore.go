package backup

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

const (
	multiPeekBytes   = 4096
	multiBufferBytes = 64 << 10
	restoreNameHex   = 16
)

type restoreDatabasesKey struct{}

// restoreScope is what a combined dump may bring back. No scope in the context means everything.
type restoreScope struct {
	all   bool
	names []string // empty without all means the main database only
}

// WithAllDatabases asks a clone for every database and login in the backup, not just the main one.
func WithAllDatabases(ctx context.Context) context.Context {
	return context.WithValue(ctx, restoreDatabasesKey{}, restoreScope{all: true})
}

// withCloneScope keeps other databases and logins out of a copy unless the caller asked for them.
func withCloneScope(ctx context.Context) context.Context {
	if _, asked := ctx.Value(restoreDatabasesKey{}).(restoreScope); asked {
		return ctx
	}
	return context.WithValue(ctx, restoreDatabasesKey{}, restoreScope{})
}

// WithRestoreDatabases limits a restore to the named databases of a backup; none means all.
// A limited restore leaves the server's logins as they are.
func WithRestoreDatabases(ctx context.Context, names []string) context.Context {
	// ref: 02f9e00bf8d1
	if len(names) == 0 {
		return ctx
	}
	return context.WithValue(ctx, restoreDatabasesKey{}, restoreScope{names: slices.Clone(names)})
}

func restoreScopeOf(ctx context.Context) restoreScope {
	if s, ok := ctx.Value(restoreDatabasesKey{}).(restoreScope); ok {
		return s
	}
	return restoreScope{all: true}
}

func (s restoreScope) has(name string, isMain bool) bool {
	return s.all || slices.Contains(s.names, name) || isMain && len(s.names) == 0
}

// stickyReader repeats its first error, so buffering can never turn a failed read into a clean end.
type stickyReader struct {
	r   io.Reader
	err error
}

func (s *stickyReader) Read(p []byte) (int, error) {
	if s.err != nil {
		return 0, s.err
	}
	n, err := s.r.Read(p)
	s.err = err
	return n, err
}

type sectionMark struct{ kind, name string }

// sectionReader yields one section and stops in front of the next marker line.
type sectionReader struct {
	br      *bufio.Reader
	marker  []byte
	midLine bool
	pending []byte
	next    *sectionMark
}

func (s *sectionReader) Read(p []byte) (int, error) {
	for len(s.pending) == 0 {
		if s.next != nil {
			return 0, io.EOF
		}
		chunk, err := s.br.ReadSlice('\n')
		if !s.midLine && bytes.HasPrefix(chunk, s.marker) {
			mark, merr := parseSectionMark(string(chunk[len(s.marker):]))
			if merr != nil {
				return 0, merr
			}
			s.next = &mark
			return 0, io.EOF
		}
		s.midLine = len(chunk) > 0 && chunk[len(chunk)-1] != '\n'
		s.pending = chunk
		if err != nil && !errors.Is(err, bufio.ErrBufferFull) {
			if len(chunk) > 0 {
				break
			}
			// The main section is last, so an end here means the object was cut.
			if errors.Is(err, io.EOF) {
				return 0, io.ErrUnexpectedEOF
			}
			return 0, err
		}
	}
	n := copy(p, s.pending)
	s.pending = s.pending[n:]
	return n, nil
}

func parseSectionMark(line string) (sectionMark, error) {
	kind, encoded, _ := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
	name, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return sectionMark{}, errors.New("unreadable section marker in the backup")
	}
	return sectionMark{kind: kind, name: string(name)}, nil
}

// splitMulti finds the combined dump header on the first or second line. A plain
// dump comes back unchanged with a nil sectionReader.
func splitMulti(src io.Reader) (preamble []byte, br *bufio.Reader, marker []byte) {
	br = bufio.NewReaderSize(&stickyReader{r: src}, multiBufferBytes)
	head, _ := br.Peek(multiPeekBytes)
	off := 0
	if !bytes.HasPrefix(head, []byte(multiHeader)) {
		off = bytes.IndexByte(head, '\n') + 1
		if off == 0 || !bytes.HasPrefix(head[off:], []byte(multiHeader)) {
			return nil, br, nil
		}
	}
	preamble = bytes.Clone(head[:off])
	_, _ = br.Discard(off)
	line, err := br.ReadString('\n')
	if err != nil {
		return preamble, br, []byte(multiMarker)
	}
	nonce := strings.TrimSpace(strings.TrimPrefix(line, multiHeader))
	return preamble, br, []byte(multiMarker + nonce + " ")
}

// restoreExtraDatabases applies the logins and the other databases of a combined
// dump, and returns what is left for the main restore. skipMain is set when the
// main database was not chosen.
func (r *ContainerRestorer) restoreExtraDatabases(ctx context.Context, engine, containerName string, src io.Reader) (rest io.Reader, skipMain bool, err error) {
	preamble, br, marker := splitMulti(src)
	if marker == nil {
		return br, false, nil
	}
	scope := restoreScopeOf(ctx)
	sec := &sectionReader{br: br, marker: marker}
	// Anything before the first marker is the blank line the writer adds.
	if _, err := io.Copy(io.Discard, sec); err != nil {
		return nil, false, err
	}
	for sec.next != nil {
		mark := *sec.next
		if mark.kind == sectionMain {
			rest = io.MultiReader(bytes.NewReader(preamble), br)
			if scope.has(mark.name, true) {
				return rest, false, nil
			}
			if _, err := io.Copy(io.Discard, rest); err != nil {
				return nil, false, err
			}
			return nil, true, nil
		}
		sec = &sectionReader{br: br, marker: marker}
		switch {
		case mark.kind == sectionGlobals && scope.all:
			err = r.applyGlobals(ctx, engine, containerName, sec)
		case mark.kind == sectionDatabase && scope.has(mark.name, false):
			err = r.applyDatabase(ctx, engine, containerName, mark.name, sec)
		case mark.kind == sectionAfter && scope.has(mark.name, false):
			err = r.applyGlobals(ctx, engine, containerName, sec)
		}
		if err != nil {
			return nil, false, fmt.Errorf("%s %q: %w", mark.kind, mark.name, err)
		}
		if _, err := io.Copy(io.Discard, sec); err != nil {
			return nil, false, err
		}
	}
	return nil, false, io.ErrUnexpectedEOF
}

// execInput runs cmd with stdin and fails when either the command or the dump stream does.
func (r *ContainerRestorer) execInput(ctx context.Context, containerName string, cmd []string, in *guardedReader) error {
	rc, err := r.Runtime.ExecWithInput(ctx, containerName, cmd, in)
	if err == nil {
		_, err = io.Copy(io.Discard, rc)
		_ = rc.Close()
	}
	if err == nil {
		err = in.err
	}
	return err
}

var pgAdminCmd = []string{"sh", "-c", `exec psql --no-password -X -q -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_USER"`}

func mysqlAdminCmd(f mysqlFlavor) []string {
	return []string{"sh", "-c", f.prelude() + `exec ` + f.client + ` -uroot`}
}

func flavorOf(engine string) mysqlFlavor {
	if engine == store.EngineMariaDB {
		return mariadbTools
	}
	return mysqlTools
}

// applyGlobals runs logins, grants and database level statements on the server.
func (r *ContainerRestorer) applyGlobals(ctx context.Context, engine, containerName string, sql io.Reader) error {
	cmd := pgAdminCmd
	if engine != store.EnginePostgres {
		cmd = mysqlAdminCmd(flavorOf(engine))
	}
	return r.execInput(ctx, containerName, cmd, &guardedReader{src: sql})
}

// applyDatabase replaces one database. Postgres loads a new one and swaps it in,
// so a failed load leaves the original as it was.
func (r *ContainerRestorer) applyDatabase(ctx context.Context, engine, containerName, name string, dump io.Reader) error {
	admin := func(cmd []string, sql string) error {
		return r.execInput(ctx, containerName, cmd, &guardedReader{src: strings.NewReader(sql)})
	}
	if engine != store.EnginePostgres {
		f := flavorOf(engine)
		ident := "`" + strings.ReplaceAll(name, "`", "``") + "`"
		if err := admin(mysqlAdminCmd(f), "DROP DATABASE IF EXISTS "+ident+";\nCREATE DATABASE "+ident+";\n"); err != nil {
			return err
		}
		load := []string{"sh", "-c", f.prelude() + `exec ` + f.client + ` -uroot -- "$1"`, "sh", name}
		return r.execInput(ctx, containerName, load, &guardedReader{src: dump})
	}
	if strings.Contains(name, "=") || strings.Contains(name, "://") {
		return errors.New("the database name cannot be restored")
	}
	sum := sha256.Sum256([]byte(name))
	temp := restoreDBPrefix + hex.EncodeToString(sum[:])[:restoreNameHex]
	drop := "DROP DATABASE IF EXISTS " + pgIdent(temp) + " WITH (FORCE);\n"
	if err := admin(pgAdminCmd, drop+"CREATE DATABASE "+pgIdent(temp)+" TEMPLATE template0;\n"); err != nil {
		return err
	}
	load := []string{"sh", "-c", `exec psql --no-password -X -q -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$1"`, "sh", temp}
	if err := r.execInput(ctx, containerName, load, &guardedReader{src: dump, prelude: "BEGIN;\n", suffix: "\nCOMMIT;\n"}); err != nil {
		_ = admin(pgAdminCmd, drop)
		return err
	}
	return admin(pgAdminCmd, "DROP DATABASE IF EXISTS "+pgIdent(name)+" WITH (FORCE);\nALTER DATABASE "+pgIdent(temp)+" RENAME TO "+pgIdent(name)+";\n")
}
