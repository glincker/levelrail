package policy

// ProvenanceVerdict is the attested build commit compared with the commit
// being deployed. Applicable is false for image-only apps, which have no
// source commit, and Found is false when the image carries no provenance.
type ProvenanceVerdict struct {
	Applicable bool `json:"applicable"`
	Found      bool `json:"found"`
	// LookupFailed means the registry could not be read; the rule fails closed.
	LookupFailed bool   `json:"lookup_failed,omitempty"`
	Match        bool   `json:"match"`
	Attested     string `json:"attested,omitempty"`
	Deployed     string `json:"deployed,omitempty"`
}

// Note is a one line reading of the verdict for the app event trail.
func (v ProvenanceVerdict) Note() string {
	// ref: 24a33ceb26ec
	switch {
	case v.LookupFailed:
		return "provenance lookup failed"
	case !v.Applicable:
		return "not applicable (image only app)"
	case !v.Found:
		return "no provenance"
	case v.Match:
		return "attested commit matches " + v.Deployed
	}
	return "attested commit " + v.Attested + " differs from deployed commit " + v.Deployed
}

// evalProvenance fails on a proven mismatch or a failed registry lookup. It is
// a consistency check on unsigned attestations, not proof of origin. A missing
// attestation passes unless require is set; an image-only app always passes.
func evalProvenance(s Subject, require bool) []Violation {
	v := s.Provenance
	if v != nil && v.LookupFailed {
		return []Violation{{Code: CodeProvenanceLookupFailed,
			Message:    "provenance lookup failed, so the commit match could not be checked and the deploy is refused",
			NextAction: "Check that the registry is reachable, then deploy again."}}
	}
	if require && v != nil && v.Applicable && !v.Found {
		return []Violation{{Code: CodeProvenanceMissing,
			Message:    "the image carries no provenance attestation and this policy requires one",
			NextAction: "Build the image with provenance attestation enabled, then deploy again."}}
	}
	if v == nil || !v.Applicable || !v.Found || v.Match {
		return nil
	}
	return []Violation{{Code: CodeProvenanceMismatch,
		Message:    "the image provenance names commit " + v.Attested + " but the deploy is for commit " + v.Deployed,
		NextAction: "Rebuild the image from the commit you are deploying, or deploy the commit the image was built from."}}
}
