package imagelife

import (
	"encoding/base64"
	"testing"

	"github.com/glincker/levelrail/internal/policy"
)

const provFixtureV02 = `{"_type":"https://in-toto.io/Statement/v0.1","predicateType":"https://slsa.dev/provenance/v0.2","subject":[],"predicate":{"builder":{"id":"https://github.com/example/ci/builder@v1"},"materials":[{"uri":"pkg:docker/base@1","digest":{"sha256":"aa"}},{"uri":"https://github.com/example/app.git#refs/heads/main","digest":{"sha1":"0123456789abcdef0123456789abcdef01234567"}}]}}`

const provFixtureV1 = `{"_type":"https://in-toto.io/Statement/v1","predicateType":"https://slsa.dev/provenance/v1","subject":[],"predicate":{"buildDefinition":{"resolvedDependencies":[{"uri":"git+https://github.com/example/app@refs/heads/main","digest":{"gitCommit":"fedcba9876543210fedcba9876543210fedcba98"}}]},"runDetails":{"builder":{"id":"https://example.test/builder"}}}}`

func TestProvenanceParseAndCommitRule(t *testing.T) {
	p, ok, err := ParseProvenance([]byte(provFixtureV02))
	if err != nil || !ok || p.Builder != "https://github.com/example/ci/builder@v1" ||
		p.SourceURI != "https://github.com/example/app.git#refs/heads/main" || p.Commit != "0123456789abcdef0123456789abcdef01234567" {
		t.Fatalf("v0.2 parse = %+v ok=%v err=%v", p, ok, err)
	}
	env := `{"payloadType":"application/vnd.in-toto+json","payload":"` + base64.StdEncoding.EncodeToString([]byte(provFixtureV1)) + `"}`
	q, ok, err := ParseProvenance([]byte(env))
	if err != nil || !ok || q.Builder != "https://example.test/builder" || q.Commit != "fedcba9876543210fedcba9876543210fedcba98" {
		t.Fatalf("v1 envelope parse = %+v ok=%v err=%v", q, ok, err)
	}
	if _, ok, _ := ParseProvenance([]byte(`{"predicateType":"https://spdx.dev/Document"}`)); ok {
		t.Fatal("an SBOM statement must not parse as provenance")
	}

	set := policy.Set{policy.RuleProvenanceCommit: {Mode: policy.ModeEnforce}}
	mismatch := &policy.ProvenanceVerdict{Applicable: true, Found: true, Attested: p.Commit, Deployed: "deadbeef", Match: CommitMatches(p.Commit, "deadbeef")}
	if vs := policy.Blocking(policy.Evaluate(set, policy.Subject{Image: "r/a@sha256:x", Provenance: mismatch})); len(vs) != 1 || vs[0].Code != policy.CodeProvenanceMismatch {
		t.Fatalf("mismatch must block, got %+v", vs)
	}
	if !CommitMatches(p.Commit, "0123456") {
		t.Fatal("an abbreviated deployed commit must match")
	}
	none := &policy.ProvenanceVerdict{Applicable: true, Deployed: "deadbeef"}
	if vs := policy.Evaluate(set, policy.Subject{Image: "r/a", Provenance: none}); len(vs) != 0 || none.Note() != "no provenance" {
		t.Fatalf("missing attestation must pass with a note, got %+v %q", vs, none.Note())
	}
	if vs := policy.Evaluate(set, policy.Subject{Image: "r/a", Provenance: &policy.ProvenanceVerdict{}}); len(vs) != 0 {
		t.Fatalf("image only app must pass, got %+v", vs)
	}
}
