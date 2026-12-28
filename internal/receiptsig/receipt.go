// Package receiptsig holds the deploy receipt document and its signed body, with no
// heavy dependencies, so offline verifiers can import it.
package receiptsig

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/edsig"
)

// Approval match kinds.
const (
	MatchedHeldAttempt  = "held_attempt"
	MatchedImageAndTime = "image_and_time"
)

// SchemaVersion is bumped when a field changes meaning or is removed.
const SchemaVersion = 2

// NotRecorded marks a field the control plane has no data for.
const NotRecorded = "not recorded"

// Person names who did something; only what the audit log already shows.
type Person struct {
	Kind string `json:"kind,omitempty"`
	ID   string `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
	At   string `json:"at,omitempty"`
}

// Commit is the source identity of the build.
type Commit struct {
	SHA     string `json:"sha,omitempty"`
	Branch  string `json:"branch,omitempty"`
	Author  string `json:"author,omitempty"`
	Message string `json:"message,omitempty"`
}

// Image is the content identity that ran.
type Image struct {
	Tag          string `json:"tag"`
	Digest       string `json:"digest"`
	DigestSource string `json:"digest_source"`
}

// SBOM summarizes the recorded bill of materials.
type SBOM struct {
	Recorded     bool           `json:"recorded"`
	Note         string         `json:"note,omitempty"`
	Format       string         `json:"format,omitempty"`
	PackageCount int            `json:"package_count,omitempty"`
	Provenance   bool           `json:"provenance,omitempty"`
	GeneratedAt  string         `json:"generated_at,omitempty"`
	ScanStatus   string         `json:"scan_status,omitempty"`
	Scanner      string         `json:"scanner,omitempty"`
	Findings     map[string]int `json:"findings,omitempty"`
}

// Image size states.
const (
	ImageSizeCompared = "compared"
	ImageSizeFirst    = "first"
	ImageSizeUnknown  = "unknown"
)

// ImageSize is the image size beside the previous successful deploy. It is display only and Sig does
// not cover it, so receipts stay verifiable by older verifiers. 0 bytes means unknown.
type ImageSize struct {
	State            string `json:"state"`
	Bytes            int64  `json:"bytes,omitempty"`
	PreviousBytes    int64  `json:"previous_bytes,omitempty"`
	PreviousDeployID string `json:"previous_deploy_id,omitempty"`
	DeltaBytes       int64  `json:"delta_bytes,omitempty"`
	Grew             bool   `json:"grew"`
	WarnPercent      int    `json:"warn_percent"`
	Summary          string `json:"summary"`
}

// GateStep is one pre or post cutover check, in order.
type GateStep struct {
	At      string `json:"at"`
	Phase   string `json:"phase"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
}

// Approval is the approval that released the deploy, when one was needed.
type Approval struct {
	ID             string  `json:"id"`
	Action         string  `json:"action"`
	Status         string  `json:"status"`
	Requester      Person  `json:"requester"`
	Approver       *Person `json:"approver,omitempty"`
	FreezeOverride string  `json:"freeze_override,omitempty"`
	// MatchedBy is "held_attempt" for an exact link or "image_and_time" for a heuristic match.
	MatchedBy string `json:"matched_by"`
}

// Provenance is the builder and source commit a build attestation names. It is
// display only: the attestation signature is not checked and Sig does not cover it.
type Provenance struct {
	Builder   string `json:"builder,omitempty"`
	SourceURI string `json:"source_uri,omitempty"`
	Commit    string `json:"commit,omitempty"`
	// Match is set only when both the attested and the deployed commit are known.
	Match *bool `json:"match,omitempty"`
	// Unsigned is always true on the wire: the attestation is not verified.
	Unsigned bool `json:"unsigned"`
}

// MarshalJSON forces the unsigned marker so no producer can omit it.
func (p Provenance) MarshalJSON() ([]byte, error) {
	type plain Provenance
	q := plain(p)
	q.Unsigned = true
	return json.Marshal(q)
}

// Receipt is the document served at the receipt endpoint.
type Receipt struct {
	SchemaVersion int         `json:"schema_version"`
	GeneratedAt   string      `json:"generated_at"`
	Signed        bool        `json:"signed"`
	DeployID      string      `json:"deploy_id"`
	App           string      `json:"app"`
	Source        string      `json:"source"`
	Status        string      `json:"status"`
	Verdict       string      `json:"verdict,omitempty"`
	StartedAt     string      `json:"started_at"`
	FinishedAt    string      `json:"finished_at,omitempty"`
	Requester     *Person     `json:"requester,omitempty"`
	Approval      *Approval   `json:"approval,omitempty"`
	Commit        Commit      `json:"commit"`
	Image         Image       `json:"image"`
	SBOM          SBOM        `json:"sbom"`
	ImageSize     *ImageSize  `json:"image_size,omitempty"`
	Provenance    *Provenance `json:"provenance,omitempty"`
	Gate          []GateStep  `json:"gate_timeline"`
	RerunOf       string      `json:"rerun_of,omitempty"`
	// Incomplete is true when a lookup failed, so absent sections mean unknown.
	Incomplete   bool     `json:"incomplete,omitempty"`
	LookupErrors []string `json:"lookup_errors,omitempty"`
	// KeyID is unsigned and only selects the public key; InstallID is covered by Sig.
	KeyID     string `json:"key_id,omitempty"`
	InstallID string `json:"install_id,omitempty"`
	Sig       string `json:"sig,omitempty"`
}

// Domain separates receipt signatures from anchor signatures made with the same key.
const Domain = "levelrail-deploy-receipt-v1"

// ErrBadField is returned for a field that cannot be signed.
var ErrBadField = errors.New("receiptsig: field cannot be signed")

// jsonDigest is the sha256 of the canonical JSON of v, so nested sections are signed without a line format.
func jsonDigest(v any) (string, error) {
	// ref: 5ad85f596760
	raw, err := json.Marshal(v)
	if err != nil {
		return "", ErrBadField
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// SignedBody is the canonical bytes that are signed, documented in docs/deploy-receipts.md.
// A field holding a newline is refused so lines cannot be forged.
func SignedBody(r Receipt) ([]byte, error) {
	var ap, apName, apID, apAt, requester, requesterID string
	if r.Approval != nil {
		ap = r.Approval.ID
		if a := r.Approval.Approver; a != nil {
			apID, apName, apAt = a.ID, a.Name, a.At
		}
	}
	if r.Requester != nil {
		requester, requesterID = r.Requester.Name, r.Requester.ID
	}
	fields := [][2]string{
		{"schema_version", fmt.Sprint(r.SchemaVersion)}, {"deploy_id", r.DeployID}, {"app", r.App},
		{"status", r.Status}, {"started_at", r.StartedAt}, {"finished_at", r.FinishedAt},
		{"commit_sha", r.Commit.SHA}, {"image_digest", r.Image.Digest},
		{"requester_id", requesterID}, {"requester_name", requester},
		{"approval_id", ap}, {"approver_id", apID}, {"approver_name", apName}, {"approved_at", apAt},
		{"generated_at", r.GeneratedAt},
	}
	if r.SchemaVersion >= 2 {
		gate := r.Gate
		if gate == nil {
			gate = []GateStep{}
		}
		gateSum, err := jsonDigest(gate)
		if err != nil {
			return nil, err
		}
		sbomSum, err := jsonDigest(r.SBOM)
		if err != nil {
			return nil, err
		}
		var apStatus, apMatched, apFreeze string
		if r.Approval != nil {
			apStatus, apMatched, apFreeze = r.Approval.Status, r.Approval.MatchedBy, r.Approval.FreezeOverride
		}
		fields = append(fields,
			[2]string{"incomplete", fmt.Sprint(r.Incomplete)}, [2]string{"verdict", r.Verdict},
			[2]string{"source", r.Source}, [2]string{"image_tag", r.Image.Tag}, [2]string{"rerun_of", r.RerunOf},
			[2]string{"approval_status", apStatus}, [2]string{"approval_matched_by", apMatched},
			[2]string{"freeze_override", apFreeze},
			[2]string{"gate_sha256", gateSum}, [2]string{"sbom_sha256", sbomSum})
	}
	var b strings.Builder
	for i, f := range fields {
		if strings.ContainsAny(f[1], "\n\r") {
			return nil, ErrBadField
		}
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(f[0] + "=" + f[1])
	}
	return []byte(b.String()), nil
}

// Verify checks a receipt against a published public key without any server.
func Verify(pub ed25519.PublicKey, r Receipt) error {
	body, err := SignedBody(r)
	if err != nil {
		return err
	}
	return edsig.VerifyDomain(pub, Domain, r.KeyID, r.InstallID, body, r.Sig)
}
