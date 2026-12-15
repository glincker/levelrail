package apiclient

import "context"

// AttestationVerification is the server side check of a build attestation.
type AttestationVerification struct {
	Status        string `json:"status"`
	Reason        string `json:"reason,omitempty"`
	KeyID         string `json:"key_id,omitempty"`
	SubjectDigest string `json:"subject_digest,omitempty"`
	ImageDigest   string `json:"image_digest,omitempty"`
	DigestMatch   bool   `json:"digest_match"`
	Running       bool   `json:"running"`
}

// BuildAttestation is the DSSE envelope of a build with its verification.
type BuildAttestation struct {
	BuildID      string                  `json:"build_id"`
	Envelope     map[string]any          `json:"envelope"`
	Verification AttestationVerification `json:"verification"`
}

// GetBuildAttestation calls GET /api/v1/apps/{name}/builds/{id}/attestation?verify=1; id may be "latest".
func (c *Client) GetBuildAttestation(ctx context.Context, name, buildID string) (BuildAttestation, error) {
	// ref: a2036dac9c79
	return getJSON[BuildAttestation](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/builds/"+PathEscape(buildID)+"/attestation?verify=1")
}

// DownloadBuildAttestation returns the bare DSSE envelope bytes.
func (c *Client) DownloadBuildAttestation(ctx context.Context, name, buildID string) ([]byte, error) {
	return c.downloadRaw(ctx, "/api/v1/apps/"+PathEscape(name)+"/builds/"+PathEscape(buildID)+"/attestation")
}
