package main

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/auditanchor"
	"github.com/glincker/levelrail/internal/auditchain"
)

// auditExportRow is the part of an exported audit record the chain covers.
type auditExportRow struct {
	ID          string `json:"id"`
	Time        string `json:"time"`
	ActorType   string `json:"actor_type"`
	ActorID     string `json:"actor_id"`
	ActorName   string `json:"actor_name"`
	Ability     string `json:"ability"`
	Method      string `json:"method"`
	Path        string `json:"path"`
	Status      int    `json:"status"`
	RemoteAddr  string `json:"remote_addr"`
	ClientKind  string `json:"client_kind"`
	AgentName   string `json:"agent_name"`
	AgentClient string `json:"agent_client"`
	Action      string `json:"action"`
	OnBehalfOf  string `json:"on_behalf_of"`
	ChainSeq    int64  `json:"chain_seq"`
	ChainPrev   string `json:"chain_prev"`
	ChainHash   string `json:"chain_hash"`
	ChainAlg    string `json:"chain_alg"`
	Detail      string `json:"detail"`
	ChainExact  bool   `json:"chain_exact"`
}

type offlineProblem struct {
	Seq    int64  `json:"seq"`
	Reason string `json:"reason"`
}

type offlineAnchorResult struct {
	Seq         int64  `json:"seq"`
	Match       bool   `json:"match"`
	Signed      bool   `json:"signed"`
	SignatureOK *bool  `json:"signature_valid"`
	KeyID       string `json:"key_id,omitempty"`
}

type offlineVerifyResult struct {
	OK         bool `json:"ok"`
	Rows       int  `json:"rows"`
	Recomputed int  `json:"recomputed"`
	LinkedOnly int  `json:"linked_only"`
	// NotRecomputable counts rows whose export is masked or lacks detail, so they are link-checked only.
	NotRecomputable int `json:"not_recomputable"`
	// Unchained counts legacy rows written before the chain existed.
	Unchained int                  `json:"unchained"`
	HeadSeq   int64                `json:"head_seq"`
	HeadHash  string               `json:"head_hash"`
	Anchor    *offlineAnchorResult `json:"anchor,omitempty"`
	Problems  []offlineProblem     `json:"problems"`
}

// auditVerifyMaxBytes reads the export size cap from LEVELRAIL_AUDIT_VERIFY_MAX_MB, default 512.
func auditVerifyMaxBytes() int64 {
	// ref: 01d8d31fa568
	mb := int64(512)
	if v, err := strconv.ParseInt(strings.TrimSpace(os.Getenv("LEVELRAIL_AUDIT_VERIFY_MAX_MB")), 10, 64); err == nil && v > 0 {
		mb = v
	}
	return mb << 20
}

// readCapped reads a local file, refusing one larger than limit.
func readCapped(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // the operator names their own file
	if err != nil {
		return nil, fmt.Errorf("open: %w", err)
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read: %w", err)
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("file is larger than %d MB (raise LEVELRAIL_AUDIT_VERIFY_MAX_MB)", limit>>20)
	}
	return b, nil
}

func runAuditVerifyOffline(prog, file, anchorSrc, keySrc string, allowLinkedOnly bool, of outputFlags, stdout, stderr io.Writer) int {
	if keySrc != "" && anchorSrc == "" {
		_, _ = fmt.Fprintf(stderr, "%s: --key needs --anchor\n", prog)
		return exitUsage
	}
	raw, err := readCapped(file, auditVerifyMaxBytes())
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: read export: %v\n", prog, err)
		return exitUsage
	}
	rows, err := parseAuditExport(raw)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %v\n", prog, err)
		return exitUsage
	}
	res := verifyAuditExport(rows)
	if anchorSrc != "" {
		anchors, aerr := readSignedAnchors(anchorSrc)
		if aerr != nil {
			_, _ = fmt.Fprintf(stderr, "%s: %v\n", prog, aerr)
			return exitUsage
		}
		var pub ed25519.PublicKey
		if keySrc != "" {
			if pub, err = readAnchorPublicKey(keySrc); err != nil {
				_, _ = fmt.Fprintf(stderr, "%s: %v\n", prog, err)
				return exitUsage
			}
		}
		checkExportAnchor(&res, rows, anchors, pub)
	}
	res.OK = len(res.Problems) == 0 && (allowLinkedOnly || res.LinkedOnly+res.NotRecomputable == 0)
	if err := renderResult(stdout, of.Format, of.Query, res, func() { printOfflineResult(stdout, res) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if !res.OK {
		return exitCheckFailed
	}
	return exitOK
}

func parseAuditExport(raw []byte) ([]auditExportRow, error) {
	trimmed := bytes.TrimSpace(raw)
	var rows []auditExportRow
	if bytes.HasPrefix(trimmed, []byte("[")) {
		if err := json.Unmarshal(trimmed, &rows); err != nil {
			return nil, fmt.Errorf("audit export is not valid JSON: %w", err)
		}
	} else {
		sc := bufio.NewScanner(bytes.NewReader(trimmed))
		sc.Buffer(make([]byte, 0, 64*1024), 4<<20)
		for n := 1; sc.Scan(); n++ {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			var r auditExportRow
			if err := json.Unmarshal([]byte(line), &r); err != nil {
				return nil, fmt.Errorf("audit export line %d is not valid JSON: %w", n, err)
			}
			rows = append(rows, r)
		}
		if err := sc.Err(); err != nil {
			return nil, fmt.Errorf("read audit export: %w", err)
		}
	}
	if len(rows) == 0 {
		return nil, errors.New("audit export holds no rows")
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].ChainSeq < rows[j].ChainSeq })
	return rows, nil
}

// verifyAuditExport checks links between rows and recomputes plain-hash rows.
// Keyed rows need the server's secret key, so they are linked but not recomputed.
func verifyAuditExport(rows []auditExportRow) offlineVerifyResult {
	res := offlineVerifyResult{Problems: []offlineProblem{}}
	var prev *auditExportRow
	for i := range rows {
		r := &rows[i]
		if r.ChainSeq == 0 && r.ChainHash == "" && r.ChainPrev == "" {
			res.Unchained++
			continue
		}
		if r.ChainSeq == 0 || r.ChainHash == "" {
			res.Problems = append(res.Problems, offlineProblem{Seq: r.ChainSeq, Reason: "row " + r.ID + " carries no chain data"})
			continue
		}
		res.Rows++
		if prev != nil {
			switch {
			case r.ChainSeq == prev.ChainSeq:
				res.Problems = append(res.Problems, offlineProblem{Seq: r.ChainSeq, Reason: "duplicate chain sequence"})
			case r.ChainSeq != prev.ChainSeq+1:
				res.Problems = append(res.Problems, offlineProblem{Seq: r.ChainSeq, Reason: fmt.Sprintf("gap: rows %d to %d are missing", prev.ChainSeq+1, r.ChainSeq-1)})
			case r.ChainPrev != prev.ChainHash:
				res.Problems = append(res.Problems, offlineProblem{Seq: r.ChainSeq, Reason: "previous hash does not match the row before it"})
			}
		}
		if r.ChainAlg == auditchain.AlgKeyed {
			res.LinkedOnly++
		} else {
			want := auditchain.Digest(nil, auditchain.AlgPlain, auditchain.Payload(r.ChainPrev, auditchain.Fields{
				ID: r.ID, ActorType: r.ActorType, ActorID: r.ActorID, ActorName: r.ActorName, Ability: r.Ability,
				Method: r.Method, Path: r.Path, Status: r.Status, RemoteAddr: r.RemoteAddr, CreatedAt: r.Time,
				ClientKind: r.ClientKind, AgentName: r.AgentName, AgentClient: r.AgentClient, Action: r.Action,
				OnBehalfOf: r.OnBehalfOf, Detail: r.Detail,
			}))
			switch {
			case want == r.ChainHash:
				res.Recomputed++
			case !r.ChainExact:
				// A masked or detail-less export cannot tell edits from lost fields.
				res.NotRecomputable++
			default:
				res.Recomputed++
				res.Problems = append(res.Problems, offlineProblem{Seq: r.ChainSeq, Reason: "row content does not match its hash"})
			}
		}
		prev = r
	}
	if prev != nil {
		res.HeadSeq, res.HeadHash = prev.ChainSeq, prev.ChainHash
	}
	return res
}

func readSignedAnchors(src string) ([]auditanchor.Signed, error) {
	raw, err := readCapped(src, auditVerifyMaxBytes())
	if err != nil {
		return nil, fmt.Errorf("read anchor export: %w", err)
	}
	trimmed := bytes.TrimSpace(raw)
	var out []auditanchor.Signed
	if bytes.HasPrefix(trimmed, []byte("[")) {
		if err := json.Unmarshal(trimmed, &out); err != nil {
			return nil, fmt.Errorf("anchor export is not valid JSON: %w", err)
		}
	} else {
		for n, line := range strings.Split(string(trimmed), "\n") {
			if line = strings.TrimSpace(line); line == "" {
				continue
			}
			var a auditanchor.Signed
			if err := json.Unmarshal([]byte(line), &a); err != nil {
				return nil, fmt.Errorf("anchor export line %d is not valid JSON: %w", n+1, err)
			}
			out = append(out, a)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("anchor export holds no anchors")
	}
	return out, nil
}

// readAnchorPublicKey takes a file or a literal; the content is base64 or the
// JSON the anchor-key endpoint prints.
func readAnchorPublicKey(src string) (ed25519.PublicKey, error) {
	text := strings.TrimSpace(src)
	if b, err := os.ReadFile(src); err == nil { //nolint:gosec // the operator names their own key file
		text = strings.TrimSpace(string(b))
	}
	if strings.HasPrefix(text, "{") {
		var info auditanchor.KeyInfo
		if err := json.Unmarshal([]byte(text), &info); err != nil {
			return nil, fmt.Errorf("public key file is not valid JSON: %w", err)
		}
		text = info.PublicKey
	}
	key, err := base64.StdEncoding.DecodeString(text)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, errors.New("--key must be a base64 Ed25519 public key (or a file holding one)")
	}
	return key, nil
}

// checkExportAnchor picks the newest anchor that lands inside the export.
func checkExportAnchor(res *offlineVerifyResult, rows []auditExportRow, anchors []auditanchor.Signed, pub ed25519.PublicKey) {
	hashAt := map[int64]string{}
	for _, r := range rows {
		hashAt[r.ChainSeq] = r.ChainHash
	}
	var pick *auditanchor.Signed
	for i := range anchors {
		if _, in := hashAt[anchors[i].Seq]; in && (pick == nil || anchors[i].Seq > pick.Seq) {
			pick = &anchors[i]
		}
	}
	if pick == nil {
		res.Anchor = &offlineAnchorResult{}
		res.Problems = append(res.Problems, offlineProblem{Reason: "no anchor covers a row of this export"})
		return
	}
	ar := &offlineAnchorResult{Seq: pick.Seq, Match: hashAt[pick.Seq] == pick.Hash, Signed: pick.EdSig != "", KeyID: pick.KeyID}
	res.Anchor = ar
	if !ar.Match {
		res.Problems = append(res.Problems, offlineProblem{Seq: pick.Seq, Reason: "anchor hash does not match the export"})
	}
	if pub == nil {
		return
	}
	ok := auditanchor.Verify(pub, *pick) == nil
	ar.SignatureOK = &ok
	if !ok {
		res.Problems = append(res.Problems, offlineProblem{Seq: pick.Seq, Reason: "anchor signature does not verify against the given key"})
	}
}

func yesNoWord(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func printOfflineResult(w io.Writer, res offlineVerifyResult) {
	_, _ = fmt.Fprintf(w, "rows verified: %d (%d recomputed, %d linked only, %d not recomputable, %d legacy unchained)\nhead: %d %s\n", res.Rows, res.Recomputed, res.LinkedOnly, res.NotRecomputable, res.Unchained, res.HeadSeq, res.HeadHash)
	if a := res.Anchor; a != nil {
		sig := "not checked (no --key)"
		if a.SignatureOK != nil {
			sig = yesNoWord(*a.SignatureOK)
		}
		key := a.KeyID
		if key == "" {
			key = "none"
		}
		_, _ = fmt.Fprintf(w, "anchor match: %s (seq %d)\nsignature valid: %s\nkey id: %s\n", yesNoWord(a.Match), a.Seq, sig, key)
	}
	if res.OK {
		_, _ = fmt.Fprintln(w, "export intact")
		return
	}
	if len(res.Problems) == 0 {
		_, _ = fmt.Fprintf(w, "export links are intact but %d rows were link-checked only; export with chain=true as root or pass --allow-linked-only\n", res.LinkedOnly+res.NotRecomputable)
		return
	}
	_, _ = fmt.Fprintf(w, "export FAILED verification: %d problems\n", len(res.Problems))
	for _, p := range res.Problems {
		_, _ = fmt.Fprintf(w, "  entry %d: %s\n", p.Seq, p.Reason)
	}
}
