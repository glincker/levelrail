package policy

import "strings"

// Signature verdict statuses.
const (
	SigVerified     = "verified"
	SigUnsigned     = "unsigned"
	SigInvalid      = "invalid"
	SigUntrusted    = "untrusted"
	SigUnverifiable = "unverifiable"
)

// Typed reasons a signature could not be verified or was refused.
const (
	ReasonNotChecked          = "not_checked"
	ReasonNoTrustedSigners    = "no_trusted_signers"
	ReasonNotPinned           = "image_not_pinned_by_digest"
	ReasonRegistryUnreachable = "registry_unreachable"
	ReasonTrustRootMissing    = "trust_root_unavailable"
	ReasonTimeout             = "verification_timed_out"
	ReasonNoSignature         = "no_signature"
	ReasonBadSignature        = "signature_invalid"
	ReasonSignerNotTrusted    = "signer_not_trusted"
)

// SignatureVerdict is what verifying an image against the trusted signer
// list found. Signer names who signed when Status is verified.
type SignatureVerdict struct {
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
	Signer string `json:"signer,omitempty"`
	Digest string `json:"digest,omitempty"`
}

func evalSignature(s Subject) []Violation {
	if s.Image == "" {
		return nil
	}
	v := s.Signature
	if v == nil {
		v = &SignatureVerdict{Status: SigUnverifiable, Reason: ReasonNotChecked}
	}
	switch v.Status {
	case SigVerified:
		return nil
	case SigUnsigned, SigInvalid, SigUntrusted:
		return []Violation{{Code: CodeSignatureRequired,
			Message:    "the image has no valid signature from a trusted signer (" + reasonOr(v) + ")",
			NextAction: "Sign the image with a key or identity on the trusted signer list, pin it by digest, then deploy again."}}
	}
	return []Violation{{Code: CodeSignatureUnverified,
		Message:    "the image signature could not be verified (" + reasonOr(v) + "), so it is refused",
		NextAction: unverifiableAction(v.Reason)}}
}

func reasonOr(v *SignatureVerdict) string {
	if strings.TrimSpace(v.Reason) == "" {
		return v.Status
	}
	return v.Reason
}

func unverifiableAction(reason string) string {
	switch reason {
	case ReasonNoTrustedSigners:
		return "Add a trusted signer under the image signature settings, or set the rule to off."
	case ReasonNotPinned:
		return "Reference the image as name@sha256:digest so the verified bytes are the deployed bytes."
	case ReasonTrustRootMissing:
		return "Let the control plane reach its Sigstore trust root, or use key based signers."
	case ReasonRegistryUnreachable, ReasonTimeout:
		return "Check that the registry is reachable and public, then deploy again."
	}
	return "Fix the cause shown, then deploy again."
}
