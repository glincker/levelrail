package imagelife

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/distribution/reference"
)

const (
	maxProvenanceManifests = 8
	maxProvenanceLayers    = 4
	slsaPredicatePrefix    = "https://slsa.dev/provenance/"
	inTotoLayerMarker      = "in-toto"
	minCommitPrefix        = 7
)

// Provenance is the small part of an SLSA provenance attestation the deploy
// views need. It is read, not verified: the attestation signature is not checked.
type Provenance struct {
	Builder   string `json:"builder,omitempty"`
	SourceURI string `json:"source_uri,omitempty"`
	Commit    string `json:"commit,omitempty"`
}

type provDigest struct {
	GitCommit string `json:"gitCommit"`
	SHA1      string `json:"sha1"`
}

type provMaterial struct {
	URI    string     `json:"uri"`
	Digest provDigest `json:"digest"`
}

type provStatement struct {
	PredicateType string `json:"predicateType"`
	Predicate     struct {
		Builder struct {
			ID string `json:"id"`
		} `json:"builder"`
		Invocation struct {
			ConfigSource provMaterial `json:"configSource"`
		} `json:"invocation"`
		Materials []provMaterial `json:"materials"`
		RunDetail struct {
			Builder struct {
				ID string `json:"id"`
			} `json:"builder"`
		} `json:"runDetails"`
		BuildDefinition struct {
			Resolved []provMaterial `json:"resolvedDependencies"`
		} `json:"buildDefinition"`
	} `json:"predicate"`
}

type dsseEnvelope struct {
	Payload     string `json:"payload"`
	PayloadType string `json:"payloadType"`
}

func (d provDigest) commit() string {
	// ref: 4c069dad2f89
	if d.GitCommit != "" {
		return d.GitCommit
	}
	if len(d.SHA1) == 40 {
		return d.SHA1
	}
	return ""
}

// ParseProvenance reads an in-toto statement (bare or wrapped in a DSSE
// envelope) and returns its SLSA provenance fields. ok is false when the
// statement is not SLSA provenance.
func ParseProvenance(raw []byte) (p Provenance, ok bool, err error) {
	var env dsseEnvelope
	if json.Unmarshal(raw, &env) == nil && env.Payload != "" && env.PayloadType != "" {
		dec, derr := base64.StdEncoding.DecodeString(env.Payload)
		if derr != nil {
			dec, derr = base64.RawURLEncoding.DecodeString(env.Payload)
		}
		if derr != nil {
			return p, false, fmt.Errorf("decode attestation envelope: %w", derr)
		}
		raw = dec
	}
	var st provStatement
	if err := json.Unmarshal(raw, &st); err != nil {
		return p, false, fmt.Errorf("decode attestation statement: %w", err)
	}
	if !strings.HasPrefix(st.PredicateType, slsaPredicatePrefix) {
		return p, false, nil
	}
	pr := st.Predicate
	p.Builder = pr.Builder.ID
	if p.Builder == "" {
		p.Builder = pr.RunDetail.Builder.ID
	}
	candidates := append([]provMaterial{pr.Invocation.ConfigSource}, pr.Materials...)
	candidates = append(candidates, pr.BuildDefinition.Resolved...)
	for _, m := range candidates {
		if m.URI != "" && m.Digest.commit() != "" {
			p.SourceURI, p.Commit = m.URI, m.Digest.commit()
			break
		}
	}
	return p, true, nil
}

// CommitMatches compares an attested commit with the deployed one. Either may
// be abbreviated, but not below minCommitPrefix characters.
func CommitMatches(attested, deployed string) bool {
	a, d := strings.ToLower(strings.TrimSpace(attested)), strings.ToLower(strings.TrimSpace(deployed))
	if len(a) < minCommitPrefix || len(d) < minCommitPrefix {
		return a != "" && a == d
	}
	return strings.HasPrefix(a, d) || strings.HasPrefix(d, a)
}

// ReferrerProvenance reads the SLSA provenance attached to ref through the
// registry referrers API, with the registry client and credentials the
// signature check uses. A nil result with no error means none is attached.
// Manifests, layers and blob size are bounded.
func (v *Verifier) ReferrerProvenance(ctx context.Context, ref string, creds Credentials) (*Provenance, error) {
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil {
		return nil, fmt.Errorf("parse image reference %q: %w", ref, err)
	}
	digested, ok := named.(reference.Digested)
	if !ok {
		return nil, fmt.Errorf("image %q is not pinned to a digest", ref)
	}
	host := reference.Domain(named)
	if host == "docker.io" {
		host = "registry-1.docker.io"
	}
	repo := reference.Path(named)
	c := &regClient{http: v.HTTP, host: host, repo: repo, creds: creds}
	var idx referrerIndex
	if err := c.getJSON(ctx, "/v2/"+repo+"/referrers/"+digested.Digest().String(), "application/vnd.oci.image.index.v1+json", &idx); err != nil {
		if errors.Is(err, ErrNoSignature) {
			return nil, nil
		}
		return nil, registryErr(err)
	}
	read := 0
	for _, m := range idx.Manifests {
		if strings.HasPrefix(m.ArtifactType, sigstoreBundleTypePrefix) {
			continue
		}
		if read >= maxProvenanceManifests {
			break
		}
		read++
		p, err := c.readProvenance(ctx, m.Digest)
		if err != nil {
			return nil, registryErr(err)
		}
		if p != nil {
			return p, nil
		}
	}
	return nil, nil
}

func (c *regClient) readProvenance(ctx context.Context, manifestDigest string) (*Provenance, error) {
	var m struct {
		Layers []struct {
			MediaType string `json:"mediaType"`
			Digest    string `json:"digest"`
		} `json:"layers"`
	}
	if err := c.getJSON(ctx, "/v2/"+c.repo+"/manifests/"+manifestDigest, manifestAccept, &m); err != nil {
		return nil, err
	}
	for i, l := range m.Layers {
		if i >= maxProvenanceLayers {
			break
		}
		if !strings.Contains(l.MediaType, inTotoLayerMarker) && !strings.Contains(l.MediaType, "dsse") {
			continue
		}
		raw, err := c.getBlob(ctx, l.Digest)
		if err != nil {
			return nil, err
		}
		p, ok, perr := ParseProvenance(raw)
		if perr == nil && ok {
			return &p, nil
		}
	}
	return nil, nil
}
