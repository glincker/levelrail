package backup

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
)

// mongodump archive framing: a magic number up front and a terminator block between sections.
var (
	mongoArchiveMagic      = []byte{0x6d, 0xe2, 0x99, 0x81}
	mongoArchiveTerminator = []byte{0xff, 0xff, 0xff, 0xff}
)

// maxArchiveDocument is above the server's 16 MB document limit plus its internal overhead.
const maxArchiveDocument = 17 << 20

type archiveNamespace struct {
	db, collection string
	eof            bool
}

// readDocumentDBArchive walks the whole gzip archive and returns the user databases it holds.
func readDocumentDBArchive(r io.Reader) ([]string, error) {
	// ref: 4a7960b189cc
	zr, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("not a gzip archive: %w", err)
	}
	br := bufio.NewReader(zr)
	head := make([]byte, len(mongoArchiveMagic))
	if _, err := io.ReadFull(br, head); err != nil || !bytes.Equal(head, mongoArchiveMagic) {
		return nil, errors.New("mongodump archive header not found")
	}
	dbs, err := readArchivePrelude(br)
	if err == nil {
		err = readArchiveBody(br)
	}
	if err != nil {
		return nil, fmt.Errorf("the archive is truncated or damaged: %w", err)
	}
	return dbs, nil
}

// readArchivePrelude reads the archive header and the collection metadata up to the first terminator.
func readArchivePrelude(r io.Reader) ([]string, error) {
	if _, end, err := readArchiveDoc(r, false); err != nil {
		return nil, err
	} else if end {
		return nil, errors.New("the archive header is missing")
	}
	var dbs []string
	for {
		doc, end, err := readArchiveDoc(r, true)
		if err != nil {
			return nil, err
		}
		if end {
			slices.Sort(dbs)
			return dbs, nil
		}
		ns, err := parseArchiveNamespace(doc)
		if err != nil {
			return nil, err
		}
		if !slices.Contains([]string{"", "admin", "config", "local"}, ns.db) && !slices.Contains(dbs, ns.db) {
			dbs = append(dbs, ns.db)
		}
	}
}

// readArchiveBody checks every segment and that each collection it opens is also closed.
func readArchiveBody(br *bufio.Reader) error {
	unfinished := map[string]bool{}
	for {
		if _, err := br.Peek(1); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return err
		}
		doc, end, err := readArchiveDoc(br, true)
		if err != nil {
			return err
		}
		if end {
			return errors.New("a namespace header was expected")
		}
		ns, err := parseArchiveNamespace(doc)
		if err != nil {
			return err
		}
		if ns.eof {
			delete(unfinished, ns.db+"."+ns.collection)
		} else {
			unfinished[ns.db+"."+ns.collection] = true
		}
		for end = false; !end; {
			if _, end, err = readArchiveDoc(br, false); err != nil {
				return err
			}
		}
	}
	for name := range unfinished {
		return fmt.Errorf("collection %q is not complete", name)
	}
	return nil
}

// readArchiveDoc reads one length framed BSON document or a terminator block.
func readArchiveDoc(r io.Reader, keep bool) (doc []byte, end bool, err error) {
	var size [4]byte
	if _, err := io.ReadFull(r, size[:]); err != nil {
		return nil, false, fmt.Errorf("the archive terminator is missing: %w", io.ErrUnexpectedEOF)
	}
	if bytes.Equal(size[:], mongoArchiveTerminator) {
		return nil, true, nil
	}
	n := int64(binary.LittleEndian.Uint32(size[:]))
	if n < 5 || n > maxArchiveDocument {
		return nil, false, fmt.Errorf("invalid document length %d", n)
	}
	var buf bytes.Buffer
	tail := &tailCapture{maxBytes: 1}
	var w io.Writer = tail
	if keep {
		w = io.MultiWriter(&buf, tail)
	}
	if _, err := io.CopyN(w, r, n-4); err != nil {
		return nil, false, fmt.Errorf("short document: %w", err)
	}
	if b := tail.bytes(); len(b) != 1 || b[0] != 0 {
		return nil, false, errors.New("document is not terminated")
	}
	return buf.Bytes(), false, nil
}

// parseArchiveNamespace reads the db, collection and EOF fields of a header document body.
func parseArchiveNamespace(doc []byte) (archiveNamespace, error) {
	var ns archiveNamespace
	bad := errors.New("unreadable namespace header")
	for i := 0; i < len(doc)-1; {
		kind := doc[i]
		nul := bytes.IndexByte(doc[i+1:], 0)
		if nul < 0 {
			return ns, bad
		}
		key := string(doc[i+1 : i+1+nul])
		i += nul + 2
		var width int
		switch kind {
		case 0x08:
			width = 1
		case 0x10:
			width = 4
		case 0x01, 0x09, 0x11, 0x12:
			width = 8
		case 0x02:
			if i+4 > len(doc) {
				return ns, bad
			}
			width = 4 + int(binary.LittleEndian.Uint32(doc[i:]))
		default:
			return ns, bad
		}
		if width > len(doc)-i || (kind == 0x02 && width < 5) {
			return ns, bad
		}
		switch {
		case kind == 0x02 && key == "db":
			ns.db = string(doc[i+4 : i+width-1])
		case kind == 0x02 && key == "collection":
			ns.collection = string(doc[i+4 : i+width-1])
		case kind == 0x08 && key == "EOF":
			ns.eof = doc[i] != 0
		}
		i += width
	}
	return ns, nil
}

// checkDocumentDBArchive reads the whole gzip archive, so a truncated or damaged one fails.
func checkDocumentDBArchive(r io.Reader) error {
	_, err := readDocumentDBArchive(r)
	return err
}

// documentDBArchiveCheck runs readDocumentDBArchive over a stream written to it.
type documentDBArchiveCheck struct {
	w    *io.PipeWriter
	done chan error
	// dbs is valid once result returned nil.
	dbs []string
}

func newDocumentDBArchiveCheck() *documentDBArchiveCheck {
	pr, pw := io.Pipe()
	c := &documentDBArchiveCheck{w: pw, done: make(chan error, 1)}
	go func() {
		dbs, err := readDocumentDBArchive(pr)
		c.dbs = dbs
		_, _ = io.Copy(io.Discard, pr)
		c.done <- err
	}()
	return c
}

func (c *documentDBArchiveCheck) Write(p []byte) (int, error) { return c.w.Write(p) }

func (c *documentDBArchiveCheck) result() error {
	_ = c.w.Close()
	return <-c.done
}

var documentDBValuePattern = regexp.MustCompile(`(?m)(dup key|keyValue|errInfo|document)(\s*:\s*)\{.*$`)

// redactDocumentValues strips document contents the engine quotes back in write errors.
func redactDocumentValues(s string) string {
	return documentDBValuePattern.ReplaceAllString(s, "$1$2{redacted}")
}
