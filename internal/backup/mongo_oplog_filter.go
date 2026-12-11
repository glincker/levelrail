package backup

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
)

// maxOplogDocBytes is above MongoDB's document limit plus the oplog envelope.
const maxOplogDocBytes = 32 << 20

type bsonElement struct {
	kind  byte
	name  string
	value []byte
}

var errBadBSON = errors.New("backup: captured oplog is damaged")

// bsonElements returns the top level elements of one BSON document.
func bsonElements(doc []byte) ([]bsonElement, error) {
	// ref: 86318d450761
	if len(doc) < 5 {
		return nil, errBadBSON
	}
	var out []bsonElement
	b := doc[4 : len(doc)-1]
	for len(b) > 0 {
		kind := b[0]
		end := cstringLen(b[1:])
		if end < 0 {
			return nil, errBadBSON
		}
		name := string(b[1 : end+1])
		b = b[end+2:]
		n := bsonValueLen(kind, b)
		if n < 0 || n > len(b) {
			return nil, errBadBSON
		}
		out = append(out, bsonElement{kind: kind, name: name, value: b[:n]})
		b = b[n:]
	}
	return out, nil
}

func cstringLen(b []byte) int {
	for i, c := range b {
		if c == 0 {
			return i
		}
	}
	return -1
}

// bsonValueLen is the encoded size of a value of kind at the start of b, or -1.
func bsonValueLen(kind byte, b []byte) int {
	prefixed := func(extra int) int {
		if len(b) < 4 {
			return -1
		}
		n := int(binary.LittleEndian.Uint32(b))
		if n < 0 || n > maxOplogDocBytes {
			return -1
		}
		return n + extra
	}
	switch kind {
	case 0x01, 0x09, 0x11, 0x12: // double, date, timestamp, int64
		return 8
	case 0x02, 0x0d, 0x0e: // string, code, symbol
		return prefixed(4)
	case 0x03, 0x04, 0x0f: // document, array, code with scope
		return prefixed(0)
	case 0x05: // binary
		return prefixed(5)
	case 0x06, 0x0a, 0xff, 0x7f: // undefined, null, min, max
		return 0
	case 0x07: // object id
		return 12
	case 0x08: // bool
		return 1
	case 0x0b: // regex
		first := cstringLen(b)
		if first < 0 {
			return -1
		}
		second := cstringLen(b[first+1:])
		if second < 0 {
			return -1
		}
		return first + second + 2
	case 0x0c: // db pointer
		return prefixed(16)
	case 0x10: // int32
		return 4
	case 0x13: // decimal128
		return 16
	}
	return -1
}

func bsonString(v []byte) string {
	if len(v) < 5 {
		return ""
	}
	return string(v[4 : len(v)-1])
}

type oplogEntry struct {
	ts, prev oplogTS
	op, ns   string
	// command is the first field of o; partial marks a piece of a transaction.
	command string
	partial bool
	// multi marks a retryable batch, whose prev is not a transaction link.
	multi bool
	// system is a system namespace found inside an applyOps command.
	system string
}

func bsonTS(v []byte) oplogTS {
	return oplogTS{t: binary.LittleEndian.Uint32(v[4:]), i: binary.LittleEndian.Uint32(v)}
}

// maxApplyOpsDepth bounds nesting; deeper than any real transaction.
const maxApplyOpsDepth = 8

// systemNamespace returns the first admin, config or local namespace written by
// the applyOps array, following nested applyOps.
func systemNamespace(ops []byte, depth int) (string, error) {
	if depth > maxApplyOpsDepth {
		return "", errBadBSON
	}
	items, err := bsonElements(ops)
	if err != nil {
		return "", err
	}
	for _, item := range items {
		if item.kind != 0x03 {
			return "", errBadBSON
		}
		fields, err := bsonElements(item.value)
		if err != nil {
			return "", err
		}
		var ns string
		var nested []byte
		for _, f := range fields {
			switch {
			case f.name == "ns" && f.kind == 0x02:
				ns = bsonString(f.value)
			case f.name == "o" && f.kind == 0x03:
				inner, err := bsonElements(f.value)
				if err != nil {
					return "", err
				}
				for _, in := range inner {
					if in.name == "applyOps" {
						if in.kind != 0x04 {
							return "", errBadBSON
						}
						nested = in.value
					}
				}
			}
		}
		db, _, _ := strings.Cut(ns, ".")
		if (db == "admin" && (ns != "admin.$cmd" || nested == nil)) || db == "config" || db == "local" {
			return ns, nil
		}
		if nested != nil {
			if found, err := systemNamespace(nested, depth+1); err != nil || found != "" {
				return found, err
			}
		}
	}
	return "", nil
}

func parseOplogEntry(doc []byte) (oplogEntry, error) {
	var e oplogEntry
	els, err := bsonElements(doc)
	if err != nil {
		return e, err
	}
	var hasTS bool
	for _, el := range els {
		switch {
		case el.name == "ts" && el.kind == 0x11:
			e.ts, hasTS = bsonTS(el.value), true
		case el.name == "prevOpTime" && el.kind == 0x03:
			prev, err := bsonElements(el.value)
			if err != nil {
				return e, err
			}
			for _, p := range prev {
				if p.name == "ts" && p.kind == 0x11 {
					e.prev = bsonTS(p.value)
				}
			}
		case el.name == "multiOpType":
			e.multi = true
		case el.name == "op" && el.kind == 0x02:
			e.op = bsonString(el.value)
		case el.name == "ns" && el.kind == 0x02:
			e.ns = bsonString(el.value)
		case el.name == "o" && el.kind == 0x03:
			inner, err := bsonElements(el.value)
			if err != nil {
				return e, err
			}
			for i, in := range inner {
				if i == 0 {
					e.command = in.name
				}
				if in.name == "partialTxn" || in.name == "prepare" {
					e.partial = true
				}
				if in.name == "applyOps" {
					if in.kind != 0x04 {
						return e, errBadBSON
					}
					if e.system, err = systemNamespace(in.value, 0); err != nil {
						return e, err
					}
				}
			}
		}
	}
	if !hasTS {
		return e, errBadBSON
	}
	return e, nil
}

// replayable drops server bookkeeping and the admin database, which the base
// restore leaves alone too; only transaction commands logged there are kept.
func (e oplogEntry) replayable() bool {
	db, _, _ := strings.Cut(e.ns, ".")
	switch {
	case e.op == "n", db == "local", db == "config":
		return false
	case db == "admin":
		return e.ns == "admin.$cmd" && (e.command == "applyOps" || e.command == "commitTransaction" || e.command == "abortTransaction")
	}
	return true
}

// oplogFilter selects the entries to replay across the chunks of one restore:
// those in [floor, limit) seconds, plus earlier transaction pieces.
type oplogFilter struct {
	floor, limit uint32
	// chain records whether each copied transaction piece has all earlier ones.
	chain map[oplogTS]bool
}

// copy writes the selected entries of one chunk and returns the last position read.
func (f *oplogFilter) copy(w io.Writer, r io.Reader) (kept int, last oplogTS, err error) {
	br := bufio.NewReader(r)
	for {
		var head [4]byte
		if _, err := io.ReadFull(br, head[:]); err != nil {
			if errors.Is(err, io.EOF) {
				return kept, last, nil
			}
			return kept, last, fmt.Errorf("%w: %w", errBadBSON, err)
		}
		n := binary.LittleEndian.Uint32(head[:])
		if n < 5 || n > maxOplogDocBytes {
			return kept, last, errBadBSON
		}
		doc := make([]byte, n)
		copy(doc, head[:])
		if _, err := io.ReadFull(br, doc[4:]); err != nil {
			return kept, last, fmt.Errorf("%w: %w", errBadBSON, err)
		}
		e, err := parseOplogEntry(doc)
		if err != nil {
			return kept, last, err
		}
		last = e.ts
		if e.ts.t >= f.limit || (e.ts.t < f.floor && !e.partial) || !e.replayable() {
			continue
		}
		if err := f.check(e); err != nil {
			return kept, last, err
		}
		if _, err := w.Write(doc); err != nil {
			return kept, last, err
		}
		kept++
	}
}

func (f *oplogFilter) check(e oplogEntry) error {
	if e.system != "" {
		return fmt.Errorf("backup: captured transaction writes to the system namespace %q, refusing to replay it", e.system)
	}
	whole := e.prev == oplogTS{} || f.chain[e.prev]
	if e.partial {
		if f.chain == nil {
			f.chain = map[oplogTS]bool{}
		}
		f.chain[e.ts] = whole
		return nil
	}
	commits := e.op == "c" && !e.multi && (e.command == "applyOps" || e.command == "commitTransaction")
	if commits && !whole {
		return errors.New("backup: a transaction committed in the restored range started before the captured oplog: use an earlier backup or time")
	}
	return nil
}
