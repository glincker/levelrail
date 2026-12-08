package secrets

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func snapshotStore(f *fakeStore) (map[string][]byte, map[string]map[string][]byte) {
	deks := map[string][]byte{}
	for k, v := range f.deks {
		deks[k] = bytes.Clone(v)
	}
	vals := map[string]map[string][]byte{}
	for ns, m := range f.values {
		vals[ns] = map[string][]byte{}
		for k, v := range m {
			vals[ns][k] = bytes.Clone(v)
		}
	}
	return deks, vals
}

func TestKeyDrillAndEscrow(t *testing.T) {
	ctx := context.Background()
	m, fs := testManager(t)
	if err := m.SetValue(ctx, "web", "GOOD", "good-value"); err != nil {
		t.Fatal(err)
	}
	if err := m.SetValue(ctx, "web", "BAD", "to-corrupt"); err != nil {
		t.Fatal(err)
	}
	if err := m.SetValue(ctx, "api", "TOKEN", "api-value"); err != nil {
		t.Fatal(err)
	}
	fs.values["web"]["BAD"] = []byte("corrupted")
	beforeDEKs, beforeVals := snapshotStore(fs)

	other, err := GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	rep, err := m.Drill(ctx, other)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Total != 3 || rep.OK != 2 || rep.Failed != 1 || !reflect.DeepEqual(rep.FailedNames, []string{"web/BAD"}) {
		t.Fatalf("report = %+v", rep)
	}
	if len(rep.Namespaces) != 2 || rep.Namespaces[1].Namespace != "web" || rep.Namespaces[1].Failed != 1 {
		t.Fatalf("namespaces = %+v", rep.Namespaces)
	}
	if c := rep.Candidate; c == nil || c.SameAsActive || c.Unwrapped != 0 || c.RewrapOK != 2 || c.Namespaces != 2 {
		t.Fatalf("candidate = %+v", rep.Candidate)
	}
	if same, _ := m.Drill(ctx, m.ActiveKey()); same.Candidate == nil || !same.Candidate.SameAsActive || same.Candidate.Unwrapped != 2 {
		t.Fatalf("same-key candidate = %+v", same.Candidate)
	}
	afterDEKs, afterVals := snapshotStore(fs)
	if !reflect.DeepEqual(beforeDEKs, afterDEKs) || !reflect.DeepEqual(beforeVals, afterVals) {
		t.Fatal("drill changed the store")
	}

	dir := t.TempDir()
	good := filepath.Join(dir, "master.key")
	if err := os.WriteFile(good, []byte(m.ActiveKey().String()), 0o600); err != nil {
		t.Fatal(err)
	}
	if esc, err := CheckEscrow(good, []string{dir}, nil, m.ActiveKey()); err != nil || !esc.Match || esc.Problem != "" {
		t.Fatalf("escrow = %+v, %v", esc, err)
	}
	bad := filepath.Join(dir, "other.key")
	if err := os.WriteFile(bad, []byte(other.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	esc, err := CheckEscrow(bad, []string{dir}, nil, m.ActiveKey())
	if err != nil || esc.Match || esc.Problem != EscrowProblemMismatch {
		t.Fatalf("mismatch escrow = %+v, %v", esc, err)
	}
	if strings.Contains(esc.Path+esc.Problem+esc.Fingerprint, other.String()) {
		t.Fatal("report leaks key material")
	}
	if esc, _ := CheckEscrow(filepath.Join(dir, "none.key"), []string{dir}, nil, m.ActiveKey()); esc.Problem != EscrowProblemNotFound {
		t.Fatalf("missing escrow = %+v", esc)
	}
	if _, err := CheckEscrow("/etc/hosts", []string{dir}, nil, m.ActiveKey()); !errors.Is(err, ErrKeyPathOutside) {
		t.Fatalf("outside path err = %v", err)
	}
}
