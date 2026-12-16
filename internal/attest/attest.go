// Package attest builds and verifies the signed build attestation: an in-toto
// statement with a SLSA provenance predicate inside a DSSE envelope. It uses
// the standard library and edsig only, so offline verifiers can import it.
package attest

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/edsig"
)

// Wire constants of the in-toto statement and the DSSE envelope.
const (
	PayloadType   = "application/vnd.in-toto+json"
	StatementType = "https://in-toto.io/Statement/v1"
	PredicateType = "https://slsa.dev/provenance/v1"
	// Domain separates attestation signatures from receipts and anchors made with the same key.
	Domain = "levelrail-build-attestation-v1"
)

// Errors a verifier can branch on.
var (
	ErrUnsigned = errors.New("attest: envelope carries no signature")
	ErrPayload  = errors.New("attest: payload is not a valid statement")
)

// Subject names the artifact the statement is about.
type Subject struct {
	Name   string            `json:"name"`
	Digest map[string]string `json:"digest"`
}

// Builder identifies who ran the build.
type Builder struct {
	ID string `json:"id"`
}

// Metadata is the invocation of one build.
type Metadata struct {
	InvocationID string `json:"invocationId"`
	StartedOn    string `json:"startedOn,omitempty"`
	FinishedOn   string `json:"finishedOn,omitempty"`
}

// BuildDefinition says what was built and from which source.
type BuildDefinition struct {
	BuildType          string            `json:"buildType"`
	ExternalParameters map[string]string `json:"externalParameters"`
}

// RunDetails says who built it and when.
type RunDetails struct {
	Builder  Builder  `json:"builder"`
	Metadata Metadata `json:"metadata"`
}

// Provenance is the SLSA provenance v1 predicate.
type Provenance struct {
	BuildDefinition BuildDefinition `json:"buildDefinition"`
	RunDetails      RunDetails      `json:"runDetails"`
}

// Statement is the in-toto statement the envelope carries.
type Statement struct {
	Type          string     `json:"_type"`
	Subject       []Subject  `json:"subject"`
	PredicateType string     `json:"predicateType"`
	Predicate     Provenance `json:"predicate"`
}

// Signature is one DSSE signature; InstallID is an extra field the verifier needs.
type Signature struct {
	KeyID     string `json:"keyid"`
	Sig       string `json:"sig"`
	InstallID string `json:"install_id,omitempty"`
}

// Envelope is the DSSE envelope served and stored for a build.
type Envelope struct {
	PayloadType string      `json:"payloadType"`
	Payload     string      `json:"payload"`
	Signatures  []Signature `json:"signatures"`
}

// Signer is the installation key; auditanchor.Signer satisfies it.
type Signer interface {
	SignDomain(domain string, body []byte) (keyID, installID, sig string, err error)
}

// PAE is the DSSE pre-authentication encoding of a payload.
func PAE(payloadType string, payload []byte) []byte {
	// ref: 45d928371c42
	return []byte("DSSEv1 " + strconv.Itoa(len(payloadType)) + " " + payloadType + " " + strconv.Itoa(len(payload)) + " " + string(payload))
}

// NewStatement builds the statement for an image digest such as "sha256:abc".
func NewStatement(image, digest string, p Provenance) (Statement, error) {
	alg, hexSum, ok := strings.Cut(digest, ":")
	if !ok || alg == "" || hexSum == "" {
		return Statement{}, fmt.Errorf("attest: image digest %q is not algorithm:hex", digest)
	}
	return Statement{
		Type:          StatementType,
		Subject:       []Subject{{Name: image, Digest: map[string]string{alg: hexSum}}},
		PredicateType: PredicateType,
		Predicate:     p,
	}, nil
}

// Sign wraps the statement in a DSSE envelope signed with the installation key.
func Sign(s Signer, st Statement) (Envelope, error) {
	payload, err := json.Marshal(st)
	if err != nil {
		return Envelope{}, fmt.Errorf("attest: encode statement: %w", err)
	}
	keyID, installID, sig, err := s.SignDomain(Domain, PAE(PayloadType, payload))
	if err != nil {
		return Envelope{}, fmt.Errorf("attest: sign: %w", err)
	}
	return Envelope{
		PayloadType: PayloadType,
		Payload:     base64.StdEncoding.EncodeToString(payload),
		Signatures:  []Signature{{KeyID: keyID, Sig: sig, InstallID: installID}},
	}, nil
}

// Verify checks the signature against pub and returns the statement it covers.
func Verify(pub ed25519.PublicKey, env Envelope) (Statement, error) {
	if len(env.Signatures) == 0 {
		return Statement{}, ErrUnsigned
	}
	if env.PayloadType != PayloadType {
		return Statement{}, ErrPayload
	}
	payload, err := base64.StdEncoding.Strict().DecodeString(env.Payload)
	if err != nil {
		return Statement{}, ErrPayload
	}
	sig := env.Signatures[0]
	if err := edsig.VerifyDomain(pub, Domain, sig.KeyID, sig.InstallID, PAE(env.PayloadType, payload), sig.Sig); err != nil {
		return Statement{}, err
	}
	var st Statement
	if err := json.Unmarshal(payload, &st); err != nil || st.Type != StatementType {
		return Statement{}, ErrPayload
	}
	return st, nil
}

// SubjectDigest returns the first subject digest as algorithm:hex, empty when none.
func (s Statement) SubjectDigest() string {
	for _, sub := range s.Subject {
		for alg, v := range sub.Digest {
			return alg + ":" + v
		}
	}
	return ""
}
