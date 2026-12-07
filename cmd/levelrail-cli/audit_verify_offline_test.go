package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/auditanchor"
	"github.com/glincker/levelrail/internal/auditchain"
)

func offlineFixture(t *testing.T) (dir string, pubB64 string) {
	t.Helper()
	dir = t.TempDir()
	var lines []string
	prev := ""
	var head string
	for i, id := range []string{"a1", "a2", "a3"} {
		r := auditExportRow{ID: id, Time: "2026-01-0" + string(rune('1'+i)) + "T00:00:00.000000000Z", ActorType: "user", ActorID: "u1",
			Method: "POST", Path: "/api/v1/apps", Status: 200, ChainSeq: int64(i + 1), ChainPrev: prev, ChainAlg: auditchain.AlgPlain, ChainExact: true}
		r.ChainHash = auditchain.Digest(nil, auditchain.AlgPlain, auditchain.Payload(prev, auditchain.Fields{
			ID: r.ID, ActorType: r.ActorType, ActorID: r.ActorID, Method: r.Method, Path: r.Path, Status: r.Status, CreatedAt: r.Time,
		}))
		prev, head = r.ChainHash, r.ChainHash
		b, _ := json.Marshal(r)
		lines = append(lines, string(b))
	}
	write(t, filepath.Join(dir, "export.ndjson"), strings.Join(lines, "\n")+"\n")

	_, priv, _ := ed25519.GenerateKey(nil)
	signer := auditanchor.NewSigner(priv, strings.Repeat("ab", 16))
	info := signer.Info()
	at := "2026-01-03T00:00:01Z"
	msg, err := auditanchor.Message(info.InstallID, 3, head, at)
	if err != nil {
		t.Fatal(err)
	}
	// Local shape of the exported anchor line, so the CLI test needs no store import.
	ab, _ := json.Marshal(struct {
		Version   int    `json:"v"`
		Seq       int64  `json:"seq"`
		Hash      string `json:"hash"`
		At        string `json:"at"`
		Sig       string `json:"sig"`
		KeyID     string `json:"key_id"`
		InstallID string `json:"install_id"`
		EdSig     string `json:"ed_sig"`
	}{1, 3, head, at, "", info.KeyID, info.InstallID, base64.StdEncoding.EncodeToString(ed25519.Sign(priv, msg))})
	write(t, filepath.Join(dir, "anchor.ndjson"), string(ab)+"\n")
	return dir, signer.Info().PublicKey
}

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(filepath.Clean(p), []byte(s), 0o600); err != nil { //nolint:gosec // test temp dir
		t.Fatal(err)
	}
}

func runOffline(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := runAuditVerify("levelrail-cli", args, &out, &errb, func(string) (string, bool) { return "", false })
	return code, out.String() + errb.String()
}

func TestAuditVerifyOffline(t *testing.T) {
	dir, pub := offlineFixture(t)
	exp, anc := filepath.Join(dir, "export.ndjson"), filepath.Join(dir, "anchor.ndjson")

	if code, out := runOffline(t, "--file", exp, "--anchor", anc, "--key", pub); code != 0 || !strings.Contains(out, "signature valid: yes") {
		t.Fatalf("valid export: code %d\n%s", code, out)
	}

	_, other, _ := ed25519.GenerateKey(nil)
	wrong := base64.StdEncoding.EncodeToString(other.Public().(ed25519.PublicKey))
	if code, out := runOffline(t, "--file", exp, "--anchor", anc, "--key", wrong); code != exitCheckFailed || !strings.Contains(out, "signature valid: no") {
		t.Fatalf("wrong key: code %d\n%s", code, out)
	}

	raw, _ := os.ReadFile(filepath.Clean(exp))
	tampered := filepath.Join(dir, "tampered.ndjson")
	write(t, tampered, strings.Replace(string(raw), `"/api/v1/apps"`, `"/api/v1/secrets"`, 1))
	if code, out := runOffline(t, "--file", tampered, "--anchor", anc, "--key", pub); code != exitCheckFailed || !strings.Contains(out, "does not match its hash") {
		t.Fatalf("tampered row: code %d\n%s", code, out)
	}
}

func chainRow(seq int64, prev, id, detail string, exact bool) auditExportRow {
	r := auditExportRow{ID: id, Time: "2026-01-01T00:00:00.000000000Z", ActorType: "user", Method: "POST", Path: "/x", Status: 200,
		ChainSeq: seq, ChainPrev: prev, ChainAlg: auditchain.AlgPlain, ChainExact: exact, Detail: detail}
	r.ChainHash = auditchain.Digest(nil, auditchain.AlgPlain, auditchain.Payload(prev, auditchain.Fields{
		ID: id, ActorType: r.ActorType, Method: r.Method, Path: r.Path, Status: r.Status, CreatedAt: r.Time, Detail: detail,
	}))
	return r
}

func TestAuditVerifyOfflineLossyAndLinkedOnly(t *testing.T) {
	dir := t.TempDir()
	a := chainRow(1, "", "a", "{\"k\":1}", true)
	b := chainRow(2, a.ChainHash, "b", "{\"k\":2}", false)
	b.Detail = "" // export dropped the detail: hash cannot be recomputed
	legacy := auditExportRow{ID: "old", Time: "2025-01-01T00:00:00.000000000Z"}
	lines := []string{}
	for _, r := range []auditExportRow{legacy, a, b} {
		j, _ := json.Marshal(r)
		lines = append(lines, string(j))
	}
	f := filepath.Join(dir, "lossy.ndjson")
	write(t, f, strings.Join(lines, "\n")+"\n")

	code, out := runOffline(t, "--file", f)
	if code != exitCheckFailed || !strings.Contains(out, "1 not recomputable") || !strings.Contains(out, "1 legacy unchained") || strings.Contains(out, "does not match its hash") {
		t.Fatalf("lossy export: code %d\n%s", code, out)
	}
	if code, out := runOffline(t, "--file", f, "--allow-linked-only"); code != 0 {
		t.Fatalf("allow-linked-only: code %d\n%s", code, out)
	}

	// An exact row with a changed field is tampering, not loss.
	bad := a
	bad.Path = "/y"
	j, _ := json.Marshal(bad)
	g := filepath.Join(dir, "bad.ndjson")
	write(t, g, string(j)+"\n")
	if code, out := runOffline(t, "--file", g, "--allow-linked-only"); code != exitCheckFailed || !strings.Contains(out, "does not match its hash") {
		t.Fatalf("exact tamper: code %d\n%s", code, out)
	}
}
