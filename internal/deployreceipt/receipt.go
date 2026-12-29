// Package deployreceipt assembles a one-document record of a deploy from
// data the control plane already holds. It is signed only when the install has a key.
package deployreceipt

import (
	"crypto/ed25519"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/glincker/levelrail/internal/receiptsig"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/supplychain"
)

// Aliases keep the document and signed body in receiptsig so the CLI avoids heavy imports.
const (
	MatchedHeldAttempt  = receiptsig.MatchedHeldAttempt
	MatchedImageAndTime = receiptsig.MatchedImageAndTime
	SchemaVersion       = receiptsig.SchemaVersion
	NotRecorded         = receiptsig.NotRecorded
	Domain              = receiptsig.Domain
)

// Person is the receipt actor or approver.
type Person = receiptsig.Person

// Commit is the source commit a receipt records.
type Commit = receiptsig.Commit

// Image is the deployed image a receipt records.
type Image = receiptsig.Image

// SBOM is the bill of materials reference a receipt records.
type SBOM = receiptsig.SBOM

// Provenance is the attested builder and source commit, unsigned display data.
type Provenance = receiptsig.Provenance

// GateStep is one deploy gate result in a receipt.
type GateStep = receiptsig.GateStep

// Approval is the approval a receipt records.
type Approval = receiptsig.Approval

// Receipt is one deploy receipt.
type Receipt = receiptsig.Receipt

// ErrBadField is returned for a field that cannot be signed.
var ErrBadField = receiptsig.ErrBadField

// SignedBody is the canonical bytes that are signed, documented in docs/deploy-receipts.md.
func SignedBody(r Receipt) ([]byte, error) { return receiptsig.SignedBody(r) }

// Verify checks a receipt against a published public key without any server.
func Verify(pub ed25519.PublicKey, r Receipt) error { return receiptsig.Verify(pub, r) }

// Inputs are the already-loaded records a receipt is derived from.
type Inputs struct {
	Attempt   store.DeployAttempt
	Verdict   string
	Requester Person
	Approval  *store.DeployApproval
	SBOM      *supplychain.Record
	Gate      []store.DeployGateEvent
	// Provenance is the attested build identity, nil when none was found.
	Provenance *Provenance
	ImageSize  *ImageSize
	// ApprovalMatchedBy says how Approval was linked to the attempt.
	ApprovalMatchedBy string
	LookupErrors      []string
	Now               time.Time
}

func ts(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// Assemble builds the receipt. It never reads env values or secret material.
func Assemble(in Inputs) Receipt {
	a := in.Attempt
	r := Receipt{
		SchemaVersion: SchemaVersion,
		GeneratedAt:   ts(in.Now),
		DeployID:      a.ID,
		App:           a.ServiceName,
		Source:        a.Source,
		Status:        a.Status,
		Verdict:       in.Verdict,
		StartedAt:     ts(a.StartedAt),
		Commit:        Commit{SHA: a.CommitSHA, Branch: a.Branch, Author: a.Author, Message: a.CommitMessage},
		Image:         Image{Tag: a.Image, Digest: a.ImageDigest, DigestSource: a.DigestReason},
		RerunOf:       a.RerunOf,
		Gate:          []GateStep{},
	}
	if a.FinishedAt != nil {
		r.FinishedAt = ts(*a.FinishedAt)
	}
	if r.Image.Digest == "" {
		r.Image.Digest, r.Image.DigestSource = NotRecorded, NotRecorded
	} else if r.Image.DigestSource == "" {
		r.Image.DigestSource = NotRecorded
	}
	if in.Requester.Name != "" || in.Requester.ID != "" {
		p := in.Requester
		r.Requester = &p
	}
	if in.Approval != nil {
		r.Approval = approvalOf(*in.Approval)
		r.Approval.MatchedBy = in.ApprovalMatchedBy
	}
	r.SBOM = sbomOf(in.SBOM)
	r.Provenance = in.Provenance
	r.ImageSize = in.ImageSize
	if len(in.LookupErrors) > 0 {
		r.Incomplete, r.LookupErrors = true, in.LookupErrors
	}
	for _, e := range in.Gate {
		r.Gate = append(r.Gate, GateStep{At: ts(e.At), Phase: e.Phase, Status: e.Status, Reason: e.Reason, Message: e.Message})
	}
	return r
}

func approvalOf(ap store.DeployApproval) *Approval {
	out := &Approval{
		ID: ap.ID, Action: ap.Action, Status: ap.Status, FreezeOverride: ap.FreezeOverride,
		Requester: Person{Kind: ap.RequestedByType, ID: ap.RequestedBy, Name: ap.RequestedByName, At: ap.CreatedAt},
	}
	if ap.ApprovedBy != "" || ap.ApprovedByName != "" {
		out.Approver = &Person{Kind: ap.ApprovedByType, ID: ap.ApprovedBy, Name: ap.ApprovedByName, At: ap.DecidedAt}
	}
	return out
}

func sbomOf(rec *supplychain.Record) SBOM {
	if rec == nil {
		return SBOM{Note: NotRecorded}
	}
	s := SBOM{
		Recorded: true, Format: rec.Summary.Format, PackageCount: rec.Summary.PackageCount,
		Provenance: rec.HasProvenance, GeneratedAt: ts(rec.GeneratedAt), ScanStatus: rec.ScanStatus, Scanner: rec.Scanner,
	}
	if rec.Scan != nil {
		c := rec.Scan.Counts
		s.Findings = map[string]int{"critical": c.Critical, "high": c.High, "medium": c.Medium, "low": c.Low, "unknown": c.Unknown}
	}
	return s
}

// Markdown renders the receipt for reading or printing.
func Markdown(r Receipt) string {
	r = sanitized(r)
	var b strings.Builder
	if r.Signed {
		fmt.Fprintf(&b, "# Deploy receipt %s\n\nSigned with key %s. Verify the JSON receipt, this view is not signed.\n\n", r.DeployID, r.KeyID)
	} else {
		fmt.Fprintf(&b, "# Deploy receipt %s\n\nUnsigned record derived from control plane data. Not an attestation.\n\n", r.DeployID)
	}
	fmt.Fprintf(&b, "- App: %s\n- Source: %s\n- Status: %s\n- Started: %s\n", r.App, r.Source, r.Status, r.StartedAt)
	if r.FinishedAt != "" {
		fmt.Fprintf(&b, "- Finished: %s\n", r.FinishedAt)
	}
	if r.Verdict != "" {
		fmt.Fprintf(&b, "- Verdict: %s\n", r.Verdict)
	}
	if r.RerunOf != "" {
		fmt.Fprintf(&b, "- Rerun of: %s\n", r.RerunOf)
	}
	fmt.Fprintf(&b, "\n## Commit\n\n- SHA: %s\n- Branch: %s\n- Author: %s\n", orNone(r.Commit.SHA), orNone(r.Commit.Branch), orNone(r.Commit.Author))
	fmt.Fprintf(&b, "\n## Image\n\n- Tag: %s\n- Digest: %s\n- Digest source: %s\n", r.Image.Tag, r.Image.Digest, r.Image.DigestSource)
	if s := r.ImageSize; s != nil {
		fmt.Fprintf(&b, "- Size (unsigned display): %s", s.Summary)
		if s.Grew {
			fmt.Fprintf(&b, " (over the %d%% warning)", s.WarnPercent)
		}
		b.WriteString("\n")
	}
	b.WriteString("\n## People\n\n")
	if r.Requester != nil {
		fmt.Fprintf(&b, "- Requested by: %s\n", personLine(*r.Requester))
	} else {
		fmt.Fprintf(&b, "- Requested by: %s\n", NotRecorded)
	}
	if r.Approval != nil && r.Approval.Approver != nil {
		fmt.Fprintf(&b, "- Approved by: %s (approval %s, matched by %s)\n", personLine(*r.Approval.Approver), r.Approval.ID, r.Approval.MatchedBy)
	} else if r.Incomplete && hasErr(r.LookupErrors, "approval") {
		b.WriteString("- Approved by: approval lookup failed, unknown\n")
	} else {
		b.WriteString("- Approved by: no approval on record\n")
	}
	if r.Approval != nil && r.Approval.FreezeOverride != "" {
		fmt.Fprintf(&b, "- Freeze override reason: %s\n", r.Approval.FreezeOverride)
	}
	if r.Incomplete {
		fmt.Fprintf(&b, "- Incomplete: %s (unknown, not absent)\n", strings.Join(r.LookupErrors, ", "))
	}
	if p := r.Provenance; p != nil {
		fmt.Fprintf(&b, "\n## Provenance (unsigned display)\n\n- Builder: %s\n- Source: %s\n- Commit: %s\n", orNone(p.Builder), orNone(p.SourceURI), orNone(p.Commit))
	}
	b.WriteString("\n## SBOM\n\n")
	if r.SBOM.Recorded {
		fmt.Fprintf(&b, "- Format: %s\n- Packages: %d\n- Scan: %s\n", r.SBOM.Format, r.SBOM.PackageCount, orNone(r.SBOM.ScanStatus))
	} else {
		fmt.Fprintf(&b, "- %s\n", NotRecorded)
	}
	b.WriteString("\n## Gate timeline\n\n")
	if len(r.Gate) == 0 && r.Incomplete && hasErr(r.LookupErrors, "gate") {
		b.WriteString("- gate events lookup failed, unknown\n")
	} else if len(r.Gate) == 0 {
		b.WriteString("- no gate events recorded\n")
	}
	for _, g := range r.Gate {
		fmt.Fprintf(&b, "- %s %s: %s %s\n", g.At, g.Phase, g.Status, g.Reason)
	}
	return b.String()
}

func personLine(p Person) string {
	name := p.Name
	if name == "" {
		name = p.ID
	}
	if p.At != "" {
		return fmt.Sprintf("%s (%s) at %s", name, p.Kind, p.At)
	}
	return fmt.Sprintf("%s (%s)", name, p.Kind)
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

// maxFieldLen caps any free-text field in the markdown view.
const maxFieldLen = 300

var mdEscaper = strings.NewReplacer("\\", "\\\\", "`", "\\`", "*", "\\*", "_", "\\_", "[", "\\[", "]", "\\]", "<", "\\<", ">", "\\>", "#", "\\#", "|", "\\|")

// clean turns control characters into spaces, caps the length and escapes markdown.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, s)
	if rs := []rune(s); len(rs) > maxFieldLen {
		s = string(rs[:maxFieldLen])
	}
	return mdEscaper.Replace(strings.TrimSpace(s))
}

func sanitized(r Receipt) Receipt {
	r.Commit = Commit{SHA: clean(r.Commit.SHA), Branch: clean(r.Commit.Branch), Author: clean(r.Commit.Author), Message: clean(r.Commit.Message)}
	r.Image = Image{Tag: clean(r.Image.Tag), Digest: clean(r.Image.Digest), DigestSource: clean(r.Image.DigestSource)}
	r.KeyID = clean(r.KeyID)
	r.DeployID, r.App, r.Source, r.Status, r.Verdict, r.RerunOf = clean(r.DeployID), clean(r.App), clean(r.Source), clean(r.Status), clean(r.Verdict), clean(r.RerunOf)
	r.SBOM.Format, r.SBOM.ScanStatus = clean(r.SBOM.Format), clean(r.SBOM.ScanStatus)
	if r.Provenance != nil {
		p := *r.Provenance
		p.Builder, p.SourceURI, p.Commit = clean(p.Builder), clean(p.SourceURI), clean(p.Commit)
		r.Provenance = &p
	}
	if r.ImageSize != nil {
		s := *r.ImageSize
		s.State, s.PreviousDeployID, s.Summary = clean(s.State), clean(s.PreviousDeployID), clean(s.Summary)
		r.ImageSize = &s
	}
	if r.Requester != nil {
		p := cleanPerson(*r.Requester)
		r.Requester = &p
	}
	if r.Approval != nil {
		a := *r.Approval
		a.ID, a.MatchedBy, a.FreezeOverride = clean(a.ID), clean(a.MatchedBy), clean(a.FreezeOverride)
		a.Requester = cleanPerson(a.Requester)
		if a.Approver != nil {
			p := cleanPerson(*a.Approver)
			a.Approver = &p
		}
		r.Approval = &a
	}
	gate := make([]GateStep, len(r.Gate))
	for i, g := range r.Gate {
		gate[i] = GateStep{At: clean(g.At), Phase: clean(g.Phase), Status: clean(g.Status), Reason: clean(g.Reason), Message: clean(g.Message)}
	}
	r.Gate = gate
	errs := make([]string, len(r.LookupErrors))
	for i, e := range r.LookupErrors {
		errs[i] = clean(e)
	}
	r.LookupErrors = errs
	return r
}

func cleanPerson(p Person) Person {
	return Person{Kind: clean(p.Kind), ID: clean(p.ID), Name: clean(p.Name), At: clean(p.At)}
}

func hasErr(errs []string, prefix string) bool {
	for _, e := range errs {
		if strings.HasPrefix(e, prefix) {
			return true
		}
	}
	return false
}

// Signer is the installation key; auditanchor.Signer satisfies it.
type Signer interface {
	SignDomain(domain string, body []byte) (keyID, installID, sig string, err error)
}

// Sign returns the receipt with its signature block filled in.
func Sign(s Signer, r Receipt) (Receipt, error) {
	body, err := SignedBody(r)
	if err != nil {
		return r, err
	}
	keyID, installID, sig, err := s.SignDomain(Domain, body)
	if err != nil {
		return r, err
	}
	r.Signed, r.KeyID, r.InstallID, r.Sig = true, keyID, installID, sig
	return r, nil
}
